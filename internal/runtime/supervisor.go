package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/gate"
	"agy-orchestrator/internal/playbook"
)

type leadActionEnvelope struct {
	Action   string `json:"action"` // delegate | run_gate | synthesize
	Summary  string `json:"summary,omitempty"`
	Command  string `json:"command,omitempty"`
	Artifact string `json:"artifact,omitempty"`
	Tasks    []struct {
		Role         string   `json:"role"`
		Prompt       string   `json:"prompt"`
		AllowedPaths []string `json:"allowed_paths,omitempty"`
	} `json:"tasks,omitempty"`
}

// executeSupervisorStage runs Go System 2 Native Control Plane issuing bounded Agy Pod Tickets,
// invoking System 0 command_gate checks, and using System 1 fast triage/post-step routing.
func (e *Engine) executeSupervisorStage(ctx context.Context, st *execState, stage playbook.Stage, stageExecID string) error {
	rm := st.getRoom()
	pb := st.playbook
	leadRole := pb.Roles[stage.LeadRole]
	leadActorID := e.ensureRoleActor(ctx, stage.LeadRole, leadRole)

	// 1. Optional System 1 Intake Triage
	strategy := "bounded_parallel_pods"
	if stage.DecisionRouter != nil && stage.DecisionRouter.IsEnabled() && stage.DecisionRouter.UseIntakeTriage() {
		eval := gate.ResolveDecisionEvaluator(e.cfg, e.podRunner, stage.DecisionRouter.Provider)
		resp, err := eval.Evaluate(ctx, gate.EvalRequest{
			State: fmt.Sprintf("Task: %s\nPrompt: %s\nWorkers: %v", rm.Title, stage.Prompt, stage.AllowedWorkers),
			Questions: []playbook.DecisionQuestion{{
				ID:     "strategy",
				Kind:   "choice",
				Prompt: "Choose supervision strategy",
				Options: map[string]string{
					"fast_single":    "Single focused specialist Pod",
					"parallel_pods":  "Parallel worker Pods followed by System 0 verify",
				},
			}},
		})
		if err == nil {
			if v, ok := resp.RouteEnv["strategy"].(string); ok && v != "" {
				strategy = v
			}
			_ = e.store.InsertDecisionGateLog(ctx, &domain.DecisionGateLog{
				StageExecID: stageExecID, RoomID: rm.ID, Provider: resp.Provider, StateHash: resp.StateHash,
				StateTokensEst: resp.StateTokensEst, QuestionsJSON: resp.QuestionsJSON, AnswersJSON: resp.AnswersJSON,
				ChosenRoute: strategy, MinConfidence: resp.MinConfidence, LatencyMs: resp.LatencyMs,
				InputTokens: resp.InputTokens, CostUSD: resp.CostUSD,
			})
			e.tracer.RecordSpan(ctx, domain.TraceSpan{
				RunID: st.runID, RoomID: rm.ID, StageExecID: stageExecID,
				SpanKind: domain.SpanKindSystem1Router, Name: "sys1:intake_triage(" + strategy + ")",
				ModelName: resp.Model, Status: domain.SpanStatusOK, DurationMs: resp.LatencyMs,
			}, nil)
		}
	}

	e.postAgentMessage(ctx, rm.ID, st.runID, stageExecID, leadActorID, leadRole.Label, domain.MsgKindLead,
		fmt.Sprintf("System 2 Orchestrator starting bounded supervision (`strategy=%s`, workers=%v).", strategy, stage.AllowedWorkers))

	// 2. Bounded Turn Loop: Consult System 2 Completer OR run structured worker Pods deterministically
	maxTurns := stage.MaxTurns
	if maxTurns <= 0 {
		maxTurns = 3
	}
	maxParallel := stage.MaxParallelWorkers
	if maxParallel <= 0 {
		maxParallel = 2
	}

	completer := gate.ResolveSystem2Completer(e.cfg, e.podRunner, firstNonEmpty(leadRole.EffectiveModel(), pb.Orchestrator.Model))
	var workerReports []string

	// Always try up to maxTurns bounded coordination cycles; fallback gracefully to issuing worker Pods cleanly
	delegatedOnce := false
	for turn := 1; turn <= maxTurns; turn++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var action leadActionEnvelope

		// Drain any human steers queued mid-run
		steers := e.drainSteers(rm.ID)
		steerText := ""
		if len(steers) > 0 {
			steerText = "\nHuman Steer Notes:\n- " + strings.Join(steers, "\n- ")
		}

		// Turn 1 asks System 2 planner for structured JSON action (unless only 1 worker / simple or fallback)
		sysPrompt := "You are System 2 Lead Orchestrator. Respond strictly in JSON matching {\"action\":\"delegate|run_gate|synthesize\",\"summary\":\"...\",\"command\":\"...\",\"artifact\":\"...\",\"tasks\":[{\"role\":\"...\",\"prompt\":\"...\",\"allowed_paths\":[\"...\"]}]}."
		userPrompt := fmt.Sprintf("Turn %d/%d. Goal: %s\nStage Prompt: %s\nAllowed Workers: %v\nReports so far:\n%s%s",
			turn, maxTurns, rm.Title, stage.Prompt, stage.AllowedWorkers, strings.Join(workerReports, "\n---\n"), steerText)

		if completer != nil && completer.CompleteFn != nil {
			started := time.Now()
			raw, modelUsed, inTok, outTok, cerr := completer.CompleteFn(ctx, sysPrompt, userPrompt, 35*time.Second)
			e.tracer.RecordSpan(ctx, domain.TraceSpan{
				RunID: st.runID, RoomID: rm.ID, StageExecID: stageExecID,
				SpanKind: domain.SpanKindLeadRound, Name: fmt.Sprintf("sys2:turn_%d", turn),
				RoleID: stage.LeadRole, ModelName: modelUsed, Status: func() string {
					if cerr != nil {
						return domain.SpanStatusFallback
					}
					return domain.SpanStatusOK
				}(),
				DurationMs: time.Since(started).Milliseconds(), InputTokens: inTok, OutputTokens: outTok,
			}, nil)
			if cerr == nil {
				cleaned := extractFirstJSONObject(raw)
				_ = json.Unmarshal([]byte(cleaned), &action)
			}
		}

		// Deterministic safe defaults if LLM returned empty or unparseable JSON
		if action.Action == "" {
			if !delegatedOnce && len(stage.AllowedWorkers) > 0 {
				action.Action = "delegate"
				for _, w := range stage.AllowedWorkers {
					action.Tasks = append(action.Tasks, struct {
						Role         string   `json:"role"`
						Prompt       string   `json:"prompt"`
						AllowedPaths []string `json:"allowed_paths,omitempty"`
					}{
						Role:   w,
						Prompt: fmt.Sprintf("Execute assigned responsibility for \"%s\" per playbook stage prompt:\n%s", rm.Title, stage.Prompt),
					})
				}
			} else {
				action.Action = "synthesize"
				action.Summary = strings.Join(workerReports, "\n\n")
			}
		}

		switch action.Action {
		case "delegate":
			delegatedOnce = true
			if len(action.Tasks) == 0 && len(stage.AllowedWorkers) > 0 {
				action.Tasks = append(action.Tasks, struct {
					Role         string   `json:"role"`
					Prompt       string   `json:"prompt"`
					AllowedPaths []string `json:"allowed_paths,omitempty"`
				}{Role: stage.AllowedWorkers[0], Prompt: stage.Prompt})
			}

			// Filter allowed workers strictly & execute in bounded parallel batches
			allowedSet := map[string]bool{}
			for _, w := range stage.AllowedWorkers {
				allowedSet[w] = true
			}
			sem := make(chan struct{}, maxParallel)
			var wg sync.WaitGroup
			var repMu sync.Mutex
			for idx, task := range action.Tasks {
				if !allowedSet[task.Role] {
					continue
				}
				subStage := stage
				subStage.ID = fmt.Sprintf("%s__%s_%d", stage.ID, task.Role, idx+1)
				subStage.Kind = "pod"
				subStage.Role = task.Role
				subStage.ProducesArtifact = ""
				if stage.Pod != nil {
					cpPod := *stage.Pod
					if len(task.AllowedPaths) > 0 {
						cpPod.Guardrails.AllowedPaths = task.AllowedPaths
					}
					subStage.Pod = &cpPod
				}
				wg.Add(1)
				go func(ss playbook.Stage, roleID, tPrompt string) {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					out, perr := e.executePodStage(ctx, st, ss, stageExecID, roleID, tPrompt, "", false)
					repMu.Lock()
					if perr != nil {
						workerReports = append(workerReports, fmt.Sprintf("@%s FAILED: %v", roleID, perr))
					} else {
						workerReports = append(workerReports, fmt.Sprintf("@%s (%s): %s", roleID, out.GuardrailReport.Summary, summarizeOutput(out.Result.RawOutput, "ok")))
					}
					repMu.Unlock()
				}(subStage, task.Role, task.Prompt)
			}
			wg.Wait()

			// Run stage verify commands if defined on supervisor Pod
			if stage.Pod != nil && len(stage.Pod.Guardrails.VerifyCommands) > 0 {
				grRunner := gate.NewCommandGateRunner()
				for _, cmdStr := range stage.Pod.Guardrails.VerifyCommands {
					res := grRunner.Run(ctx, cmdStr, firstNonEmpty(st.getRoom().WorktreePath, st.getRoom().RepoPath), 120*time.Second, nil)
					workerReports = append(workerReports, fmt.Sprintf("System 0 Gate `%s`: exit=%d", cmdStr, res.ExitCode))
				}
			}

		case "run_gate":
			if !playbook.IsDestructiveCommand(action.Command) && strings.TrimSpace(action.Command) != "" {
				res := gate.NewCommandGateRunner().Run(ctx, action.Command, firstNonEmpty(rm.WorktreePath, rm.RepoPath), 90*time.Second, nil)
				workerReports = append(workerReports, fmt.Sprintf("Gate `%s` exit=%d:\n%s", action.Command, res.ExitCode, res.StdoutTail))
				e.tracer.RecordSpan(ctx, domain.TraceSpan{
					RunID: st.runID, RoomID: rm.ID, StageExecID: stageExecID,
					SpanKind: domain.SpanKindSystem0Gate, Name: "sys0:lead_gate",
					DurationMs: res.DurationMs,
					Status: func() string {
						if res.ExitCode == 0 {
							return domain.SpanStatusOK
						}
						return domain.SpanStatusError
					}(),
				}, nil)
			}

		case "synthesize":
			if !delegatedOnce && len(stage.AllowedWorkers) > 0 {
				// Prevent skipping all workers unless prompt had zero tasks
				continue
			}
			artKey := firstNonEmpty(action.Artifact, stage.ProducesArtifact, "release_dossier")
			content := strings.TrimSpace(action.Summary)
			if content == "" {
				content = strings.Join(workerReports, "\n\n")
			}
			art := &domain.Artifact{
				RoomID:          rm.ID,
				RunID:           st.runID,
				ArtifactKey:     artKey,
				Title:           firstNonEmpty(stage.Title, artKey),
				Format:          "markdown",
				ContentMD:       content,
				GitSHA:          e.workspaceMgr.GetHeadSHA(firstNonEmpty(rm.WorktreePath, rm.RepoPath)),
				ProducedByActor: leadActorID,
				ChangeNote:      "System 2 Orchestrator Synthesis",
			}
			_ = e.store.SaveArtifactNextVersion(ctx, art)
			st.setArtifact(*art)
			e.emitEvent(domain.SSEEvent{Type: "artifact.saved", RoomID: rm.ID, Payload: art})
			_, _ = e.pmCurator.Curate(ctx, rm, pb, st.runID, stage.ID, "System 2 synthesized "+artKey, false)
			return nil
		}
	}

	// Auto-synthesize on loop exit so downstream review_loop always receives target artifact
	if artKey := firstNonEmpty(stage.ProducesArtifact, "release_dossier"); artKey != "" {
		content := strings.Join(workerReports, "\n\n")
		if content == "" {
			content = "Supervisor completed bounded rounds for " + rm.Title
		}
		art := &domain.Artifact{
			RoomID:          rm.ID,
			RunID:           st.runID,
			ArtifactKey:     artKey,
			Title:           firstNonEmpty(stage.Title, artKey),
			Format:          "markdown",
			ContentMD:       content,
			ProducedByActor: leadActorID,
			ChangeNote:      "System 2 Auto-Synthesis",
		}
		_ = e.store.SaveArtifactNextVersion(ctx, art)
		st.setArtifact(*art)
		e.emitEvent(domain.SSEEvent{Type: "artifact.saved", RoomID: rm.ID, Payload: art})
	}
	return nil
}

func extractFirstJSONObject(raw string) string {
	start := strings.IndexByte(raw, '{')
	end := strings.LastIndexByte(raw, '}')
	if start >= 0 && end > start {
		return raw[start : end+1]
	}
	return ""
}
