package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/gate"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/runtime"
)

func (s *Server) isGovernanceTool(name string) bool {
	switch name {
	case "ao_run_gate", "ao_decision_gate", "ao_write_artifact", "ao_add_finding", "ao_resolve_finding",
		"ao_request_hitl", "ao_ask_human", "ao_poll_steer", "ao_post_message", "ao_get_shared_context",
		"ao_update_shared_context", "ao_list_evidence", "ao_read_evidence":
		return true
	default:
		return false
	}
}

func (s *Server) governanceToolSpecs() []toolSpec {
	return []toolSpec{
		{
			Name:        "ao_run_gate",
			Description: "Execute a 0-token System 0 shell verification command or a Guarded Chain of steps inside a Room workspace.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"room_id"},
				"properties": map[string]any{
					"room_id":     map[string]any{"type": "string"},
					"run_id":      map[string]any{"type": "string"},
					"command":     map[string]any{"type": "string"},
					"timeout_sec": map[string]any{"type": "integer"},
					"steps": map[string]any{
						"type":        "array",
						"description": "Optional multi-step Guarded Chain evaluated deterministically at 0 tokens (stops on first guard failure unless continue_on_fail=true).",
						"items": map[string]any{
							"type":     "object",
							"required": []string{"command"},
							"properties": map[string]any{
								"id":               map[string]any{"type": "string"},
								"command":          map[string]any{"type": "string"},
								"timeout_sec":      map[string]any{"type": "integer"},
								"continue_on_fail": map[string]any{"type": "boolean"},
								"guard": map[string]any{
									"type": "object",
									"properties": map[string]any{
										"exit_code":           map[string]any{"type": "integer"},
										"stdout_contains":     map[string]any{"type": "string"},
										"stdout_not_contains": map[string]any{"type": "string"},
										"stdout_equals":       map[string]any{"type": "string"},
										"stderr_empty":        map[string]any{"type": "boolean"},
										"json_equals":         map[string]any{"type": "object"},
									},
								},
							},
						},
					},
				},
			},
		},
		{
			Name:        "ao_decision_gate",
			Description: "Invoke System 1 classifier (Zero-Key agy_decision or Direct API Turbo) on structured questions.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"state", "questions"},
				"properties": map[string]any{
					"room_id":   map[string]any{"type": "string"},
					"provider":  map[string]any{"type": "string"},
					"state":     map[string]any{"type": "string"},
					"questions": map[string]any{"type": "array"},
					"routes":    map[string]any{"type": "array"},
				},
			},
		},
		{
			Name:        "ao_write_artifact",
			Description: "Persist a new versioned artifact (e.g., acceptance_contract, release_dossier, final_delivery_report) to a War-Room.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"room_id", "artifact_key", "content_md"},
				"properties": map[string]any{
					"room_id":      map[string]any{"type": "string"},
					"run_id":       map[string]any{"type": "string"},
					"artifact_key": map[string]any{"type": "string"},
					"title":        map[string]any{"type": "string"},
					"format":       map[string]any{"type": "string", "enum": []string{"markdown", "html", "json", "text"}},
					"content_md":   map[string]any{"type": "string"},
					"role":         map[string]any{"type": "string"},
					"change_note":  map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "ao_add_finding",
			Description: "Record a structured review finding in the room's Cross-Model Debate Ledger.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"room_id", "artifact_key", "severity", "title", "critique_md"},
				"properties": map[string]any{
					"room_id":          map[string]any{"type": "string"},
					"run_id":           map[string]any{"type": "string"},
					"artifact_key":     map[string]any{"type": "string"},
					"artifact_version": map[string]any{"type": "integer"},
					"raised_by_role":   map[string]any{"type": "string"},
					"raised_by_model":  map[string]any{"type": "string"},
					"target_role":      map[string]any{"type": "string"},
					"severity":         map[string]any{"type": "string", "enum": []string{"HALLUCINATION", "MUST_FIX", "RISK", "JUDGMENT_CALL"}},
					"title":            map[string]any{"type": "string"},
					"critique_md":      map[string]any{"type": "string"},
					"option_a_label":   map[string]any{"type": "string"},
					"option_b_label":   map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "ao_resolve_finding",
			Description: "Resolve an existing DebateFinding (FIXED or REJECTED_WITH_REASON).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"finding_id", "status"},
				"properties": map[string]any{
					"finding_id":      map[string]any{"type": "string"},
					"status":          map[string]any{"type": "string", "enum": []string{"FIXED", "REJECTED_WITH_REASON", "NEEDS_HITL"}},
					"resolved_in_ver": map[string]any{"type": "integer"},
					"note":            map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "ao_request_hitl",
			Description: "Request Human-In-The-Loop approval (3-tier escalation funnel: System 0 policy -> System 1 auto-answer from Parent Context -> Hybrid <=45s wait & agy --resume).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"room_id", "title", "question_md"},
				"properties": map[string]any{
					"room_id":             map[string]any{"type": "string"},
					"run_id":              map[string]any{"type": "string"},
					"stage_id":            map[string]any{"type": "string"},
					"pod_ticket_id":       map[string]any{"type": "string"},
					"conversation_id":     map[string]any{"type": "string"},
					"title":               map[string]any{"type": "string"},
					"question_md":         map[string]any{"type": "string"},
					"context_files":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"impact_level":        map[string]any{"type": "string", "enum": []string{"low", "medium", "high", "irreversible"}},
					"options":             map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"wait_sec":            map[string]any{"type": "integer"},
					"disable_auto_answer": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "ao_ask_human",
			Description: "Ask a clarifying or approval question through ao's 3-Tier Auto-Answer Escalation Funnel (System 0 hard guardrails -> System 1 Parent Context triage with evidence quote -> Hybrid Human HITL).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"room_id", "question"},
				"properties": map[string]any{
					"room_id":             map[string]any{"type": "string"},
					"run_id":              map[string]any{"type": "string"},
					"stage_id":            map[string]any{"type": "string"},
					"pod_ticket_id":       map[string]any{"type": "string"},
					"conversation_id":     map[string]any{"type": "string"},
					"title":               map[string]any{"type": "string"},
					"question":            map[string]any{"type": "string"},
					"question_md":         map[string]any{"type": "string"},
					"context_files":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"impact_level":        map[string]any{"type": "string", "enum": []string{"low", "medium", "high", "irreversible"}},
					"options":             map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"wait_sec":            map[string]any{"type": "integer"},
					"disable_auto_answer": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "ao_poll_steer",
			Description: "Poll and consume pending live human steer instructions sent from Web UI or CLI for room_id.",
			InputSchema: map[string]any{
				"type":       "object",
				"required":   []string{"room_id"},
				"properties": map[string]any{"room_id": map[string]any{"type": "string"}},
			},
		},
		{
			Name:        "ao_post_message",
			Description: "Post a status or progress message from an Antigravity session or Pod to the War-Room chat.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"room_id", "summary_md"},
				"properties": map[string]any{
					"room_id":      map[string]any{"type": "string"},
					"run_id":       map[string]any{"type": "string"},
					"role":         map[string]any{"type": "string"},
					"badge":        map[string]any{"type": "string"},
					"message_kind": map[string]any{"type": "string"},
					"summary_md":   map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "ao_get_shared_context",
			Description: "Read @pm Shared Context (set neutral=true for sanitized Reviewer view).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"room_id"},
				"properties": map[string]any{
					"room_id": map[string]any{"type": "string"},
					"neutral": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "ao_update_shared_context",
			Description: "Update @pm Shared Context with progress summary and agreed decisions.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"room_id", "summary"},
				"properties": map[string]any{
					"room_id":          map[string]any{"type": "string"},
					"summary":          map[string]any{"type": "string"},
					"agreed_decisions": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"next_handoff":     map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "ao_list_evidence",
			Description: "List grounded evidence items attached to a War-Room.",
			InputSchema: map[string]any{"type": "object", "required": []string{"room_id"}, "properties": map[string]any{"room_id": map[string]any{"type": "string"}}},
		},
		{
			Name:        "ao_read_evidence",
			Description: "Read a specific evidence item by room_id and ev_key.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"room_id", "ev_key"},
				"properties": map[string]any{
					"room_id": map[string]any{"type": "string"},
					"ev_key":  map[string]any{"type": "string"},
				},
			},
		},
	}
}

func (s *Server) dispatchGovernanceTool(ctx context.Context, name string, args map[string]any) toolCallResult {
	st := s.opts.Store
	if st == nil {
		return toolErr("database store unavailable")
	}

	switch name {
	case "ao_run_gate":
		roomID := strArg(args, "room_id")
		if roomID == "" {
			return toolErr("room_id is required")
		}
		rm, err := st.GetRoom(ctx, roomID)
		if err != nil {
			return toolErr("get room %s: %v", roomID, err)
		}
		runID := strArg(args, "run_id")
		if runID == "" {
			if lr, lerr := st.GetLatestRunByRoom(ctx, roomID); lerr == nil {
				runID = lr.ID
			}
		}
		cwd := rm.WorktreePath
		if cwd == "" {
			cwd = rm.RepoPath
		}
		to := time.Duration(intArg(args, "timeout_sec", 120)) * time.Second

		if rawSteps, hasSteps := args["steps"]; hasSteps && rawSteps != nil {
			rawBytes, merr := json.Marshal(rawSteps)
			if merr != nil {
				return toolErr("encode steps: %v", merr)
			}
			var steps []gate.GuardedStep
			if uerr := json.Unmarshal(rawBytes, &steps); uerr != nil {
				return toolErr("decode steps: %v", uerr)
			}
			if len(steps) == 0 {
				return toolErr("steps cannot be empty; provide steps or command")
			}
			startedAt := time.Now().UTC()
			res, cerr := gate.NewCommandGateRunner().RunChain(ctx, steps, cwd, to, nil, func(c string) error {
				if playbook.IsDestructiveCommand(c) {
					return fmt.Errorf("blocked by System 0 destructive command guardrail: %s", c)
				}
				return nil
			})
			if cerr != nil {
				return toolErr("%v", cerr)
			}
			endedAt := time.Now().UTC()
			if runID != "" {
				status := domain.SpanStatusOK
				if !res.Passed {
					status = domain.SpanStatusError
				}
				_ = st.InsertTraceSpan(ctx, &domain.TraceSpan{
					TraceID:    runID,
					RunID:      runID,
					RoomID:     roomID,
					SpanKind:   domain.SpanKindSystem0Gate,
					Name:       "mcp_gate:chain",
					Status:     status,
					StartedAt:  startedAt.Format(time.RFC3339Nano),
					EndedAt:    endedAt.Format(time.RFC3339Nano),
					DurationMs: res.TotalDurationMs,
					Attributes: map[string]any{
						"mode":             "guarded_chain",
						"stepsPlanned":     res.StepsPlanned,
						"stepsExecuted":    res.StepsExecuted,
						"stepsPassed":      res.StepsPassed,
						"bypassedLlmCalls": res.BypassedLLMCalls,
						"chainSha256":      res.ChainSHA256,
						"stoppedAtStep":    res.StoppedAtStep,
					},
					ErrorMessage: res.StopReason,
				})
			}

			var sb strings.Builder
			fmt.Fprintf(&sb, "System 0 Guarded Chain (%d/%d passed, bypassed %d LLM calls, %dms):\n\n",
				res.StepsPassed, res.StepsPlanned, res.BypassedLLMCalls, res.TotalDurationMs)
			sb.WriteString("| Step | Exit | Status | Duration | Notes |\n| :--- | ---: | :--- | ---: | :--- |\n")
			for _, rc := range res.Receipts {
				stLabel := "PASS"
				if !rc.Passed {
					stLabel = "FAIL"
				}
				note := rc.GuardReason
				if note == "" {
					note = "`" + rc.ReceiptSHA256[:12] + "`"
				}
				fmt.Fprintf(&sb, "| `%s` | %d | %s | %dms | %s |\n", rc.StepID, rc.ExitCode, stLabel, rc.DurationMs, note)
			}
			msg := &domain.RoomMessage{
				RoomID: roomID, RunID: runID, MessageKind: domain.MsgKindGateResult, ActorID: "act_sys_0",
				AuthorBadge: "MCP Gate Chain",
				SummaryMD:   sb.String(),
				CreatedVia:  "mcp",
			}
			_ = st.AddMessage(ctx, msg)
			s.emitSSE(domain.SSEEvent{Type: "room.message", RoomID: roomID, Payload: msg})
			return toolJSON(res)
		}

		cmdStr := strArg(args, "command")
		if cmdStr == "" {
			return toolErr("command or steps is required")
		}
		if playbook.IsDestructiveCommand(cmdStr) {
			return toolErr("blocked by System 0 destructive command guardrail")
		}
		startedAt := time.Now().UTC()
		res := gate.NewCommandGateRunner().Run(ctx, cmdStr, cwd, to, nil)
		endedAt := time.Now().UTC()
		if runID != "" {
			status := domain.SpanStatusOK
			errMsg := ""
			if res.ExitCode != 0 || res.TimedOut {
				status = domain.SpanStatusError
				errMsg = fmt.Sprintf("exit=%d", res.ExitCode)
			}
			_ = st.InsertTraceSpan(ctx, &domain.TraceSpan{
				TraceID:      runID,
				RunID:        runID,
				RoomID:       roomID,
				SpanKind:     domain.SpanKindSystem0Gate,
				Name:         "mcp_gate:single",
				Status:       status,
				StartedAt:    startedAt.Format(time.RFC3339Nano),
				EndedAt:      endedAt.Format(time.RFC3339Nano),
				DurationMs:   res.DurationMs,
				Attributes:   map[string]any{"mode": "single", "command": cmdStr},
				ErrorMessage: errMsg,
			})
		}
		msg := &domain.RoomMessage{
			RoomID: roomID, RunID: runID, MessageKind: domain.MsgKindGateResult, ActorID: "act_sys_0",
			AuthorBadge: "MCP Gate",
			SummaryMD:   fmt.Sprintf("System 0 Gate `%s` exit=%d (%dms)", cmdStr, res.ExitCode, res.DurationMs),
			CreatedVia:  "mcp",
		}
		_ = st.AddMessage(ctx, msg)
		s.emitSSE(domain.SSEEvent{Type: "room.message", RoomID: roomID, Payload: msg})
		return toolJSON(res)

	case "ao_decision_gate":
		stateTxt := strArg(args, "state")
		rawQ, _ := json.Marshal(args["questions"])
		rawR, _ := json.Marshal(args["routes"])
		var qs []playbook.DecisionQuestion
		var rts []playbook.DecisionRoute
		_ = json.Unmarshal(rawQ, &qs)
		_ = json.Unmarshal(rawR, &rts)
		var runner = s.opts.Engine.PodRunner()
		eval := gate.ResolveDecisionEvaluator(s.opts.Config, runner, strArg(args, "provider"))
		resp, err := eval.Evaluate(ctx, gate.EvalRequest{State: stateTxt, Questions: qs, Routes: rts})
		if err != nil {
			return toolErr("decision_gate failed: %v", err)
		}
		return toolJSON(resp)

	case "ao_write_artifact":
		roomID := strArg(args, "room_id")
		key := strArg(args, "artifact_key")
		content := strArg(args, "content_md")
		if roomID == "" || key == "" || content == "" {
			return toolErr("room_id, artifact_key, content_md are required")
		}
		runID := strArg(args, "run_id")
		if runID == "" {
			if lr, err := st.GetLatestRunByRoom(ctx, roomID); err == nil {
				runID = lr.ID
			}
		}
		roleSlug := strArg(args, "role")
		actorID := "act_sys_ao"
		if roleSlug != "" {
			if a, err := st.GetActorBySlug(ctx, roleSlug); err == nil {
				actorID = a.ID
			}
		}
		format := strings.ToLower(strings.TrimSpace(strArg(args, "format")))
		if format == "" {
			format = "markdown"
		}
		switch format {
		case "markdown", "html", "json", "text":
		default:
			return toolErr("unsupported format %q (expected markdown, html, json, or text)", format)
		}
		art := &domain.Artifact{
			RoomID:          roomID,
			RunID:           runID,
			ArtifactKey:     key,
			Title:           firstNonEmpty(strArg(args, "title"), key),
			Format:          format,
			ContentMD:       content,
			ProducedByActor: actorID,
			ChangeNote:      firstNonEmpty(strArg(args, "change_note"), "MCP write"),
		}
		if err := st.SaveArtifactNextVersion(ctx, art); err != nil {
			return toolErr("save artifact: %v", err)
		}
		s.emitSSE(domain.SSEEvent{Type: "artifact.saved", RoomID: roomID, Payload: art})
		return toolJSON(art)

	case "ao_add_finding":
		roomID := strArg(args, "room_id")
		key := strArg(args, "artifact_key")
		sev := strings.ToUpper(strArg(args, "severity"))
		title := strArg(args, "title")
		critique := strArg(args, "critique_md")
		if roomID == "" || key == "" || title == "" || critique == "" {
			return toolErr("room_id, artifact_key, title, critique_md required")
		}
		if sev == "" {
			sev = domain.SeverityMustFix
		}
		runID := strArg(args, "run_id")
		if runID == "" {
			if lr, err := st.GetLatestRunByRoom(ctx, roomID); err == nil {
				runID = lr.ID
			}
		}
		f := &domain.DebateFinding{
			RoomID:          roomID,
			RunID:           runID,
			ArtifactKey:     key,
			ArtifactVersion: intArg(args, "artifact_version", 1),
			RaisedByRole:    firstNonEmpty(strArg(args, "raised_by_role"), "reviewer"),
			RaisedByModel:   strArg(args, "raised_by_model"),
			TargetRole:      firstNonEmpty(strArg(args, "target_role"), "builder"),
			Severity:        sev,
			Title:           title,
			CritiqueMD:      critique,
			OptionALabel:    strArg(args, "option_a_label"),
			OptionBLabel:    strArg(args, "option_b_label"),
			Status:          domain.FindingOpen,
		}
		if err := st.AddFinding(ctx, f); err != nil {
			return toolErr("add finding: %v", err)
		}
		s.emitSSE(domain.SSEEvent{Type: "debate.finding_added", RoomID: roomID, Payload: f})
		return toolJSON(f)

	case "ao_resolve_finding":
		fid := strArg(args, "finding_id")
		status := strings.ToUpper(strArg(args, "status"))
		var verPtr *int
		if v := intArg(args, "resolved_in_ver", 0); v > 0 {
			verPtr = &v
		}
		if err := st.ResolveFinding(ctx, fid, status, verPtr, strArg(args, "note")); err != nil {
			return toolErr("resolve finding: %v", err)
		}
		return toolJSON(map[string]any{"findingId": fid, "status": status})

	case "ao_request_hitl", "ao_ask_human":
		if s.opts.Engine == nil {
			return toolErr("engine unavailable")
		}
		disableAuto, _ := args["disable_auto_answer"].(bool)
		question := firstNonEmpty(strArg(args, "question_md"), strArg(args, "question"))
		res, err := s.opts.Engine.HITL().ResolveQuestion(ctx, runtime.HITLRequest{
			RoomID:            strArg(args, "room_id"),
			RunID:             strArg(args, "run_id"),
			StageID:           strArg(args, "stage_id"),
			PodTicketID:       strArg(args, "pod_ticket_id"),
			AgyConversationID: strArg(args, "conversation_id"),
			Title:             strArg(args, "title"),
			QuestionMD:        question,
			ContextFiles:      strSliceArg(args, "context_files"),
			ImpactLevel:       strArg(args, "impact_level"),
			Options:           strSliceArg(args, "options"),
			WaitSec:           intArg(args, "wait_sec", 45),
			DisableAutoAnswer: disableAuto,
		})
		if err != nil {
			return toolErr("request HITL: %v", err)
		}
		return toolJSON(res)

	case "ao_poll_steer":
		if s.opts.Engine == nil {
			return toolErr("engine unavailable")
		}
		roomID := strArg(args, "room_id")
		notes := s.opts.Engine.PollSteer(roomID)
		return toolJSON(map[string]any{"roomId": roomID, "steers": notes, "count": len(notes)})

	case "ao_post_message":
		roomID := strArg(args, "room_id")
		summary := strArg(args, "summary_md")
		if roomID == "" || summary == "" {
			return toolErr("room_id and summary_md required")
		}
		actorID := "act_sys_ao"
		if role := strArg(args, "role"); role != "" {
			if a, err := st.GetActorBySlug(ctx, role); err == nil {
				actorID = a.ID
			}
		}
		m := &domain.RoomMessage{
			RoomID:      roomID,
			RunID:       strArg(args, "run_id"),
			MessageKind: firstNonEmpty(strArg(args, "message_kind"), domain.MsgKindWorkerReport),
			ActorID:     actorID,
			AuthorBadge: firstNonEmpty(strArg(args, "badge"), strArg(args, "role"), "Agy Session"),
			SummaryMD:   summary,
			CreatedVia:  "mcp",
		}
		if err := st.AddMessage(ctx, m); err != nil {
			return toolErr("post message: %v", err)
		}
		s.emitSSE(domain.SSEEvent{Type: "room.message", RoomID: roomID, Payload: m})
		return toolJSON(m)

	case "ao_get_shared_context":
		roomID := strArg(args, "room_id")
		sc, err := st.GetLatestSharedContext(ctx, roomID)
		if err != nil {
			return toolErr("get shared context: %v", err)
		}
		if sc == nil {
			return toolJSON(map[string]any{"roomId": roomID, "version": 0, "renderedMd": "", "neutralMd": ""})
		}
		neutralOnly, _ := args["neutral"].(bool)
		if neutralOnly {
			return toolJSON(map[string]any{"roomId": roomID, "version": sc.Version, "neutralMd": sc.NeutralMD})
		}
		return toolJSON(sc)

	case "ao_update_shared_context":
		roomID := strArg(args, "room_id")
		summary := strArg(args, "summary")
		scExisting, _ := st.GetLatestSharedContext(ctx, roomID)
		var data domain.SharedContextData
		if scExisting != nil {
			data = scExisting.Data
		}
		if decs := strSliceArg(args, "agreed_decisions"); len(decs) > 0 {
			data.AgreedDecisions = append(data.AgreedDecisions, decs...)
		}
		if nh := strArg(args, "next_handoff"); nh != "" {
			data.NextHandoff = nh
		}
		snap := domain.SharedContextSnapshot{
			RoomID:     roomID,
			UpdatedBy:  "mcp",
			Summary:    summary,
			Data:       data,
			RenderedMD: "# Shared Context\n\n" + summary,
			NeutralMD:  "# Neutral Context\n\n" + summary,
		}
		if err := st.SaveSharedContextNextVersion(ctx, &snap); err != nil {
			return toolErr("update shared context: %v", err)
		}
		s.emitSSE(domain.SSEEvent{Type: "shared_context.updated", RoomID: roomID, Payload: snap})
		return toolJSON(snap)

	case "ao_list_evidence":
		items, err := st.ListEvidence(ctx, strArg(args, "room_id"))
		if err != nil {
			return toolErr("list evidence: %v", err)
		}
		return toolJSON(map[string]any{"evidence": items})

	case "ao_read_evidence":
		items, err := st.ListEvidence(ctx, strArg(args, "room_id"))
		if err != nil {
			return toolErr("read evidence: %v", err)
		}
		key := strArg(args, "ev_key")
		for _, it := range items {
			if it.EvKey == key {
				return toolJSON(it)
			}
		}
		return toolErr("evidence key %q not found", key)
	}
	return toolErr("unknown governance tool %s", name)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
