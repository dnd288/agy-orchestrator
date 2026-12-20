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

func (s *Server) handleRunGate(ctx context.Context, args map[string]any) toolCallResult {
	st := s.opts.Store
	if st == nil {
		return toolErr("database store unavailable")
	}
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
}

func (s *Server) handleHITL(ctx context.Context, args map[string]any) toolCallResult {
	if s.opts.Engine == nil {
		return toolErr("engine unavailable")
	}
	roomID := strArg(args, "room_id")
	question := firstNonEmpty(strArg(args, "question_md"), strArg(args, "question"))
	if roomID == "" || question == "" {
		return toolErr("room_id and question are required")
	}
	disableAuto, _ := args["disable_auto_answer"].(bool)
	res, err := s.opts.Engine.HITL().ResolveQuestion(ctx, runtime.HITLRequest{
		RoomID:            roomID,
		RunID:             strArg(args, "run_id"),
		StageID:           strArg(args, "stage_id"),
		PodTicketID:       strArg(args, "pod_ticket_id"),
		AgyConversationID: strArg(args, "conversation_id"),
		Title:             deriveHitlTitle(strArg(args, "title"), question),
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
}

func deriveHitlTitle(title, question string) string {
	if t := strings.TrimSpace(title); t != "" {
		return t
	}
	firstLine := strings.TrimSpace(strings.Split(strings.TrimSpace(question), "\n")[0])
	if firstLine == "" {
		return "HITL Request"
	}
	runes := []rune(firstLine)
	if len(runes) > 80 {
		return strings.TrimSpace(string(runes[:77])) + "..."
	}
	return firstLine
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
