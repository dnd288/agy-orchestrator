package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agy-orchestrator/internal/agy"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/guardrail"
	"agy-orchestrator/internal/playbook"
)

type podOutcome struct {
	Succeeded       bool
	Ticket          domain.PodTicket
	GuardrailReport domain.GuardrailReport
	Result          agy.PodExecResult
}

func (e *Engine) executePodStage(
	ctx context.Context,
	st *execState,
	stage playbook.Stage,
	stageExecID string,
	roleID string,
	promptOverride string,
	feedback string,
	neutralOnly bool,
) (podOutcome, error) {
	rm := st.getRoom()
	pb := st.playbook
	if roleID == "" {
		roleID = stage.Role
	}
	if roleID == "" && len(stage.Tasks) > 0 {
		roleID = stage.Tasks[0].Role
	}
	role := pb.Roles[roleID]

	guard := playbook.GuardrailsForStage(pb, stage)
	if role.ReadOnly || neutralOnly {
		guard.ReadOnly = true
	}

	mode := domain.PodModeSingle
	wsMode := domain.AgyWorkspaceInherit
	var workerRoles []string
	maxRetries := 1
	if stage.Pod != nil {
		if stage.Pod.Mode != "" {
			mode = stage.Pod.Mode
		}
		if stage.Pod.Workspace != "" {
			wsMode = stage.Pod.Workspace
		}
		workerRoles = append(workerRoles, stage.Pod.WorkerRoles...)
		if stage.Pod.MaxRetries > 0 {
			maxRetries = stage.Pod.MaxRetries
		}
	}
	for _, t := range stage.Tasks {
		if t.Role != "" {
			workerRoles = append(workerRoles, t.Role)
		}
	}

	var outcome podOutcome
	retryFeedback := feedback
	for attemptNum := 1; attemptNum <= maxRetries+1; attemptNum++ {
		if attemptNum > 1 {
			e.postSystemMessage(ctx, rm.ID, st.runID, stageExecID, domain.MsgKindGuardrail, "Guardrail Retry",
				fmt.Sprintf("System 0/1 retrying stage `%s` (attempt %d/%d) after guardrail check.", stage.ID, attemptNum, maxRetries+1))
		}

		res, err := e.runSinglePodAttempt(ctx, st, stage, stageExecID, roleID, role, mode, wsMode, workerRoles, guard, attemptNum, promptOverride, retryFeedback, neutralOnly)
		outcome = res
		if err == nil && res.Succeeded {
			return res, nil
		}

		// Consult System 1 when retries remain to determine whether retry or escalate is appropriate
		if attemptNum <= maxRetries {
			reason := res.GuardrailReport.Summary
			if err != nil && reason == "" {
				reason = err.Error()
			}
			retryFeedback = "Guardrail/verification failure from attempt " + fmt.Sprintf("%d: %s\n", attemptNum, reason)
			for _, vo := range res.GuardrailReport.VerifyOutputs {
				if !vo.Passed {
					retryFeedback += fmt.Sprintf("Failed verify cmd `%s` (exit %d):\n%s\n", vo.Command, vo.ExitCode, vo.Output)
				}
			}
			if len(res.GuardrailReport.ViolatingPaths) > 0 {
				retryFeedback += "Violating paths (ROLLED BACK): " + strings.Join(res.GuardrailReport.ViolatingPaths, ", ") + "\n"
			}
			if len(e.drainSteers(rm.ID)) > 0 {
				retryFeedback += "Incorporate latest human steer notes before continuing.\n"
			}
			// Fast deterministic/LLM check: skip retry if read_only cannot fix a fatal config issue
			if stage.Pod != nil && guard.ReadOnly && res.Result.ExitCode == -1 {
				break
			}
			continue
		}
		if err != nil {
			return res, err
		}
		return res, fmt.Errorf("guardrails failed on stage %s: %s", stage.ID, res.GuardrailReport.Summary)
	}
	return outcome, fmt.Errorf("pod stage %s exhausted retries", stage.ID)
}

func (e *Engine) runSinglePodAttempt(
	ctx context.Context,
	st *execState,
	stage playbook.Stage,
	stageExecID string,
	roleID string,
	role playbook.Role,
	mode string,
	wsMode string,
	workerRoles []string,
	guard domain.PodGuardrails,
	attemptNum int,
	promptOverride string,
	feedback string,
	neutralOnly bool,
) (podOutcome, error) {
	rm := st.getRoom()
	pb := st.playbook

	sharedMD := ""
	if latestSC, err := e.store.GetLatestSharedContext(ctx, rm.ID); err == nil && latestSC != nil {
		if neutralOnly || guard.ReadOnly {
			sharedMD = latestSC.NeutralMD
		} else {
			sharedMD = latestSC.RenderedMD
		}
	}

	rawPrompt := stage.Prompt
	if strings.TrimSpace(promptOverride) != "" {
		rawPrompt = promptOverride
	}

	attemptID := domain.NewID("att")
	rawToken := domain.NewSecretToken()

	evidence, _ := e.store.ListEvidence(ctx, rm.ID)
	prep, err := e.workspaceMgr.Prepare(ctx, rm, attemptID, evidence)
	if err != nil {
		return podOutcome{}, fmt.Errorf("prepare workspace: %w", err)
	}
	if prep.WorktreePath != "" && rm.WorktreePath == "" {
		rm.WorktreePath = prep.WorktreePath
		rm.BranchName = prep.BranchName
		rm.IsolatedGitMeta = prep.IsolatedGitMeta
		st.setRoom(rm)
		_ = e.store.UpdateRoomWorktree(ctx, rm.ID, rm.BranchName, rm.WorktreePath, rm.IsolatedGitMeta)
	}

	// Render template AFTER workspace preparation so {{room.worktree_path}}/branch_name resolve on attempt 1;
	// omit sharedMD here because RenderEffectivePrompt renders opts.SharedContextMD in "## Shared Context".
	renderedPrompt := RenderPromptTemplate(rawPrompt, rm, st.artifactsSnapshot(), "", feedback)

	twIntegrity := ""
	if stage.Pod != nil {
		twIntegrity = strings.TrimSpace(stage.Pod.TeamworkIntegrity)
	}
	effModel := firstNonEmpty(role.EffectiveModel(), "gemini-4-neon-high")
	effEffort := role.EffectiveEffort()

	ticket := domain.PodTicket{
		ID:                domain.NewID("pod"),
		RoomID:            rm.ID,
		RunID:             st.runID,
		StageExecID:       stageExecID,
		StageID:           stage.ID,
		RoleID:            roleID,
		Mode:              mode,
		Workspace:         wsMode,
		Model:             effModel,
		Effort:            effEffort,
		Orchestrator:      role.Orchestrator,
		TeamworkIntegrity: twIntegrity,
		WorkerRoles:       workerRoles,
		Prompt:            renderedPrompt,
		Guardrails:        guard,
		Status:            domain.AttemptRunning,
	}
	_ = e.store.CreatePodTicket(ctx, &ticket)
	e.emitEvent(domain.SSEEvent{Type: "pod.started", RoomID: rm.ID, Payload: ticket})

	actorID := e.ensureRoleActor(ctx, roleID, role)
	ea := domain.ExecutionAttempt{
		ID:               attemptID,
		StageExecID:      stageExecID,
		RunID:            st.runID,
		RoomID:           rm.ID,
		AttemptNumber:    attemptNum,
		ProfileID:        firstNonEmpty(role.Archetype, "agy"),
		ExecutorType:     "agy",
		ModelName:        ticket.Model,
		WorkerID:         "local",
		AttemptTokenHash: domain.SHA256Hex(rawToken),
		Status:           domain.AttemptRunning,
	}
	_ = e.store.CreateAttempt(ctx, &ea)

	// Layer 1 pre-Pod git snapshot
	preSnap := guardrail.CaptureGitSnapshot(ctx, prep.WorkDir)

	// Compile Pod Contract, Agents, Skills, Workflow.py / Swarm_Brief.md
	compiled, err := e.compiler.CompilePod(agy.CompileOptions{
		WorkDir:         prep.WorkDir,
		Room:            rm,
		Playbook:        pb,
		Ticket:          ticket,
		Tasks:           stage.Tasks,
		SharedContextMD: sharedMD,
		SkillsDir:       e.cfg.SkillsDir,
		MCPURL:          e.cfg.MCPURL(),
	})
	if err != nil {
		return podOutcome{}, fmt.Errorf("compile pod: %w", err)
	}

	// Layer 3 hard budget tracker
	budgetCtx, cancelBudget := context.WithCancel(ctx)
	defer cancelBudget()
	tracker := guardrail.NewBudgetTracker(guard, func(reason string) {
		cancelBudget()
	})

	agentFlag := ""
	if !strings.EqualFold(e.cfg.AgyBinary, "") {
		// Pass --agent only when registered in host ~/.gemini/config/agents/ (agy rejects workspace-only agents)
		if home, herr := os.UserHomeDir(); herr == nil && home != "" {
			if _, serr := os.Stat(filepath.Join(home, ".gemini", "config", "agents", roleID, "agent.md")); serr == nil {
				agentFlag = roleID
			}
		}
	}

	podStarted := time.Now()
	childSeen := map[string]bool{}
	podRes, execErr := e.podRunner.Execute(budgetCtx, agy.PodExecRequest{
		RoomID:           rm.ID,
		RunID:            st.runID,
		StageExecID:      stageExecID,
		AttemptID:        attemptID,
		AttemptToken:     rawToken,
		PodTicket:        ticket,
		WorkDir:          prep.WorkDir,
		Prompt:           compiled.EffectivePromptMD,
		Model:            ticket.Model,
		Effort:           ticket.Effort,
		Orchestrator:     ticket.Orchestrator,
		AgentName:        agentFlag,
		JSONSchema:       stage.OutputSchema,
		EnableStdinSteer: stage.Pod == nil || !guard.ReadOnly,
		BinaryPath:       e.cfg.AgyBinary,
		BrainDir:         e.cfg.AgyBrainDir,
		MCPURL:           e.mcpURL(),
		Budget:           tracker,
		OnDelta: func(d string) {
			e.emitEvent(domain.SSEEvent{
				Type:   "attempt.delta",
				RoomID: rm.ID,
				Payload: map[string]any{
					"attemptId": attemptID,
					"podId":     ticket.ID,
					"roleId":    roleID,
					"delta":     d,
				},
			})
		},
		OnTranscriptEvent: func(ev agy.TranscriptEvent) {
			if ev.IsChild && !childSeen[ev.ConversationID] {
				childSeen[ev.ConversationID] = true
				e.tracer.RecordSpan(ctx, domain.TraceSpan{
					RunID:        st.runID,
					RoomID:       rm.ID,
					StageExecID:  stageExecID,
					AttemptID:    attemptID,
					SpanKind:     domain.SpanKindSubagent,
					Name:         fmt.Sprintf("subagent:%s", ev.ConversationID[:8]),
					RoleID:       roleID,
					ExecutorType: "agy",
					ModelName:    firstNonEmpty(ev.Model, ticket.Model),
					Status:       domain.SpanStatusOK,
					InputTokens:  ev.InputTokens,
					CachedInputTokens: ev.CachedTokens,
					OutputTokens: ev.OutputTokens,
				}, nil)
			}
			e.emitEvent(domain.SSEEvent{Type: "transcript.step", RoomID: rm.ID, Payload: ev})
		},
	})
	podEnded := time.Now()

	// Enforce 4-Layer Guardrails immediately after Pod terminates
	scopeRes, scopeErr := guardrail.CheckAndEnforceScope(ctx, prep.WorkDir, preSnap, guard)
	if scopeErr != nil {
		scopeRes.Passed = false
	}
	budOK, budReason := tracker.Check()
	if podRes.BudgetBreached && budReason == "" {
		budOK = false
		budReason = "budget breached"
	}

	verifyOK := true
	var verifyOuts []domain.VerifyCommandResult
	if scopeRes.Passed && budOK {
		verifyOK, verifyOuts = guardrail.RunZeroTrustVerify(ctx, prep.WorkDir, guard)
	}

	permOK := true
	if guard.ReadOnly && !scopeRes.Passed {
		permOK = false
	}

	allPassed := scopeRes.Passed && permOK && budOK && verifyOK && execErr == nil && podRes.ExitCode == 0
	var summaryParts []string
	if !scopeRes.Passed {
		summaryParts = append(summaryParts, fmt.Sprintf("Scope violation: %s (rolled back: %s)", strings.Join(scopeRes.ViolatingPaths, ", "), strings.Join(scopeRes.RolledBackPaths, ", ")))
	}
	if !budOK {
		summaryParts = append(summaryParts, "Budget limit: "+budReason)
	}
	if !verifyOK {
		summaryParts = append(summaryParts, "Zero-Trust Verify failed")
	}
	if execErr != nil && len(summaryParts) == 0 {
		summaryParts = append(summaryParts, "Agy exit error: "+firstNonEmpty(podRes.ErrorMessage, execErr.Error()))
	}
	if allPassed {
		summaryParts = append(summaryParts, fmt.Sprintf("All 4 guardrails passed (changed=%d, verify=%d cmd(s))", len(scopeRes.ChangedPaths), len(verifyOuts)))
	}

	gr := domain.GuardrailReport{
		ID:               domain.NewID("grd"),
		PodTicketID:      ticket.ID,
		RoomID:           rm.ID,
		RunID:            st.runID,
		StageExecID:      stageExecID,
		Passed:           allPassed,
		ScopePassed:      scopeRes.Passed,
		ChangedPaths:     scopeRes.ChangedPaths,
		ViolatingPaths:   scopeRes.ViolatingPaths,
		RolledBackPaths:  scopeRes.RolledBackPaths,
		PermissionPassed: permOK,
		BudgetPassed:     budOK,
		BudgetReason:     budReason,
		VerifyPassed:     verifyOK,
		VerifyOutputs:    verifyOuts,
		Summary:          strings.Join(summaryParts, " | "),
		CreatedAt:        domain.NowRFC3339(),
	}
	_ = e.store.InsertGuardrailReport(ctx, &gr)
	e.emitEvent(domain.SSEEvent{Type: "guardrail.report", RoomID: rm.ID, Payload: gr})

	// Update PodTicket & Attempt
	ticket.AgyConversationID = podRes.AgyConversationID
	ticket.ChildConvIDs = podRes.ChildConvIDs
	if allPassed {
		ticket.Status = domain.AttemptSucceeded
		ea.Status = domain.AttemptSucceeded
	} else {
		ticket.Status = domain.AttemptFailed
		ea.Status = domain.AttemptFailed
	}
	exitCopy := podRes.ExitCode
	ea.AgyConversationID = podRes.AgyConversationID
	ea.ExitCode = &exitCopy
	ea.RawOutputText = podRes.RawOutput
	ea.StructuredJSON = podRes.StructuredJSON
	ea.DurationMs = podRes.DurationMs
	ea.InputTokens = podRes.InputTokens
	ea.CachedInputTokens = podRes.CachedInputTokens
	ea.OutputTokens = podRes.OutputTokens
	ea.CostUSD = podRes.CostUSD
	ea.ErrorMessage = podRes.ErrorMessage
	_ = e.store.UpdatePodTicket(ctx, &ticket)
	_ = e.store.FinishAttempt(ctx, &ea)

	// Record Trace Spans (Pod + Guardrail)
	podSpanStatus := domain.SpanStatusOK
	if !allPassed {
		podSpanStatus = domain.SpanStatusError
	}
	e.tracer.RecordSpan(ctx, domain.TraceSpan{
		RunID:             st.runID,
		RoomID:            rm.ID,
		StageExecID:       stageExecID,
		AttemptID:         attemptID,
		SpanKind:          domain.SpanKindPod,
		Name:              fmt.Sprintf("pod:%s(%s)", stage.ID, mode),
		RoleID:            roleID,
		ExecutorType:      "agy",
		ModelName:         podRes.ModelName,
		Status:            podSpanStatus,
		StartedAt:         podStarted.UTC().Format(time.RFC3339Nano),
		EndedAt:           podEnded.UTC().Format(time.RFC3339Nano),
		DurationMs:        podRes.DurationMs,
		TTFTMs:            podRes.TTFTMs,
		InputTokens:       podRes.InputTokens,
		CachedInputTokens: podRes.CachedInputTokens,
		OutputTokens:      podRes.OutputTokens,
		ReasoningTokens:   podRes.ReasoningTokens,
		ErrorMessage:      gr.Summary,
	}, &domain.TracePayload{
		Prompt: renderedPrompt,
		Output: podRes.RawOutput,
		Stderr: podRes.Stderr,
	})

	gStatus := domain.SpanStatusOK
	if !gr.Passed {
		gStatus = domain.SpanStatusError
	}
	e.tracer.RecordSpan(ctx, domain.TraceSpan{
		RunID:        st.runID,
		RoomID:       rm.ID,
		StageExecID:  stageExecID,
		AttemptID:    attemptID,
		SpanKind:     domain.SpanKindGuardrail,
		Name:         "guardrail:4-layer",
		RoleID:       roleID,
		ExecutorType: "system0",
		Status:       gStatus,
		ErrorMessage: func() string {
			if !gr.Passed {
				return gr.Summary
			}
			return ""
		}(),
	}, nil)

	// Persist artifact fallback if Pod produced text and didn't already write target artifact during THIS Pod execution
	if allPassed && strings.TrimSpace(stage.ProducesArtifact) != "" && strings.TrimSpace(podRes.RawOutput) != "" {
		existingArt, aerr := e.store.GetLatestArtifact(ctx, rm.ID, stage.ProducesArtifact)
		writtenBeforeThisPod := aerr != nil || existingArt.RunID != st.runID || timestampBefore(existingArt.CreatedAt, podStarted)
		if writtenBeforeThisPod {
			art := &domain.Artifact{
				RoomID:          rm.ID,
				RunID:           st.runID,
				ArtifactKey:     stage.ProducesArtifact,
				Title:           firstNonEmpty(stage.Title, stage.ProducesArtifact),
				Format:          "markdown",
				ContentMD:       strings.TrimSpace(podRes.RawOutput),
				GitSHA:          e.workspaceMgr.GetHeadSHA(prep.WorkDir),
				ProducedByActor: actorID,
				ChangeNote:      fmt.Sprintf("Pod %s (%s)", ticket.ID, podRes.ModelName),
			}
			if e.store.SaveArtifactNextVersion(ctx, art) == nil {
				st.setArtifact(*art)
				e.emitEvent(domain.SSEEvent{Type: "artifact.saved", RoomID: rm.ID, Payload: art})
			}
		} else {
			st.setArtifact(existingArt)
		}
	}

	// Post concise Worker + Guardrail messages to feed
	e.postAgentMessage(ctx, rm.ID, st.runID, stageExecID, actorID, role.Label, domain.MsgKindWorkerReport, summarizeOutput(podRes.RawOutput, gr.Summary))
	e.postSystemMessage(ctx, rm.ID, st.runID, stageExecID, domain.MsgKindGuardrail, "4-Layer Guardrail", gr.Summary)

	_, _ = e.pmCurator.Curate(ctx, rm, pb, st.runID, stage.ID, gr.Summary, false)

	return podOutcome{
		Succeeded:       allPassed,
		Ticket:          ticket,
		GuardrailReport: gr,
		Result:          podRes,
	}, nil
}

func summarizeOutput(raw, fallback string) string {
	txt := strings.TrimSpace(raw)
	if txt == "" {
		return fallback
	}
	if len(txt) > 1200 {
		return txt[:1200] + "\n…"
	}
	return txt
}

func (e *Engine) mcpURL() string {
	if e.cfg == nil {
		return ""
	}
	return e.cfg.MCPURL()
}

func timestampBefore(rfc3339Str string, t time.Time) bool {
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(rfc3339Str))
	if err != nil {
		return true
	}
	return parsed.Before(t)
}
