package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
)

const (
	defaultExecTimeoutMs  = 20000
	minExecTimeoutMs      = 500
	maxExecTimeoutMs      = 60000
	defaultMaxOutputBytes = 12288
	minMaxOutputBytes     = 1024
	maxMaxOutputBytes     = 32768
	maxExecHostCalls      = 30
	maxExecLogLines       = 20
	execSpillPreviewBytes = 1800
)

var asyncAwaitRe = regexp.MustCompile(`\b(?:async|await)\b`)

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func scopeRank(s string) int {
	switch s {
	case "read":
		return 0
	case "pod":
		return 1
	case "studio":
		return 2
	default:
		return -1
	}
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := s[:maxBytes]
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut + "... [truncated]"
}

func exportCallArgs(call goja.FunctionCall) []any {
	out := make([]any, len(call.Arguments))
	for i, a := range call.Arguments {
		if a == nil || goja.IsUndefined(a) || goja.IsNull(a) {
			continue
		}
		out[i] = a.Export()
	}
	return out
}

func normalizeForJS(v any) (any, bool) {
	if v == nil {
		return nil, false
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	var norm any
	if err := json.Unmarshal(raw, &norm); err != nil {
		return nil, false
	}
	return norm, true
}

func compileCodeModeProgram(code string) (*goja.Program, error) {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return nil, fmt.Errorf("code is required")
	}
	// Try compiling as a single expression first ONLY via AST parse (zero execution).
	// Trim trailing semicolons so single calls like `ao.writeArtifact({...});` preserve their return value.
	// Skip when starting with '{' so block statements aren't parsed as labeled blocks/objects.
	if !strings.HasPrefix(trimmed, "{") {
		expr := strings.TrimRight(trimmed, "; \t\r\n")
		if expr != "" {
			if prog, err := goja.Compile("ao_execute.js", "(\n"+expr+"\n)", false); err == nil {
				return prog, nil
			}
		}
	}
	return goja.Compile("ao_execute.js", "(function() {\n"+code+"\n})()", false)
}

func (s *Server) handleExecute(ctx context.Context, args map[string]any) (res toolCallResult) {
	code := strArg(args, "code")
	if strings.TrimSpace(code) == "" {
		return toolErr("code is required")
	}
	execScope := strings.ToLower(firstNonEmpty(strArg(args, "scope"), "read"))
	if scopeRank(execScope) < 0 {
		return toolErr("invalid scope %q (expected read|pod|studio)", execScope)
	}
	boundRoomID := strArg(args, "room_id")
	boundRunID := strArg(args, "run_id")
	timeoutMs := clampInt(intArg(args, "timeout_ms", defaultExecTimeoutMs), minExecTimeoutMs, maxExecTimeoutMs)
	maxOutputBytes := clampInt(intArg(args, "max_output_bytes", defaultMaxOutputBytes), minMaxOutputBytes, maxMaxOutputBytes)

	cfg := s.opts.Config
	if cfg == nil {
		cfg = &config.Config{}
	}

	prog, compErr := compileCodeModeProgram(code)
	if compErr != nil {
		if asyncAwaitRe.MatchString(code) {
			return toolErr("JS compile error: %v (hint: ao.* SDK is synchronous — remove async/await)", compErr)
		}
		return toolErr("JS compile error: %v", compErr)
	}

	vm := goja.New()
	execCtx, cancelExec := context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancelExec()

	doneCh := make(chan struct{})
	defer close(doneCh)
	go func() {
		select {
		case <-execCtx.Done():
			msg := "ao_execute timeout exceeded"
			if errors.Is(execCtx.Err(), context.Canceled) {
				msg = "ao_execute cancelled"
			}
			vm.Interrupt(msg)
		case <-doneCh:
		}
	}()

	var logs []string
	consoleObj := vm.NewObject()
	_ = consoleObj.Set("log", func(call goja.FunctionCall) goja.Value {
		if len(logs) >= maxExecLogLines {
			return goja.Undefined()
		}
		parts := make([]string, len(call.Arguments))
		for i, a := range call.Arguments {
			if a == nil || goja.IsUndefined(a) {
				parts[i] = "undefined"
			} else if goja.IsNull(a) {
				parts[i] = "null"
			} else if obj, ok := a.(*goja.Object); ok && obj.ClassName() != "Function" {
				if b, err := json.Marshal(a.Export()); err == nil {
					parts[i] = string(b)
					continue
				}
				parts[i] = a.String()
			} else {
				parts[i] = a.String()
			}
		}
		logs = append(logs, truncateUTF8Bytes(strings.Join(parts, " "), 200))
		return goja.Undefined()
	})
	_ = vm.Set("console", consoleObj)

	hostCalls := 0
	touchedRoomID := boundRoomID
	touchedRunID := boundRunID
	captureRoomCtx := func(m map[string]any) {
		if len(m) == 0 {
			return
		}
		if touchedRoomID == "" {
			if rid := mapStr(m, "roomId", "room_id"); rid != "" {
				touchedRoomID = rid
			}
		}
		if touchedRunID == "" {
			if rid := mapStr(m, "runId", "run_id"); rid != "" {
				touchedRunID = rid
			}
		}
	}

	aoObj := vm.NewObject()
	ctxObj := vm.NewObject()
	_ = ctxObj.DefineDataProperty("roomId", vm.ToValue(boundRoomID), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = ctxObj.DefineDataProperty("runId", vm.ToValue(boundRunID), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = ctxObj.DefineDataProperty("scope", vm.ToValue(execScope), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = aoObj.DefineDataProperty("ctx", ctxObj, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)

	register := func(name, reqScope string, fn func([]any) (any, error)) {
		_ = aoObj.DefineDataProperty(name, vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if scopeRank(execScope) < scopeRank(reqScope) {
				panic(vm.NewTypeError("%s", fmt.Sprintf("scope %q cannot call ao.%s (requires scope %q)", execScope, name, reqScope)))
			}
			hostCalls++
			if hostCalls > maxExecHostCalls {
				panic(vm.NewTypeError("%s", fmt.Sprintf("ao_execute max host calls (%d) exceeded", maxExecHostCalls)))
			}
			exportedArgs := exportCallArgs(call)
			for _, a := range exportedArgs {
				if m, ok := a.(map[string]any); ok {
					captureRoomCtx(m)
				}
			}
			val, err := fn(exportedArgs)
			if err != nil {
				panic(vm.NewTypeError("%s", fmt.Sprintf("ao.%s: %v", name, err)))
			}
			if val == nil {
				return goja.Null()
			}
			norm, ok := normalizeForJS(val)
			if !ok {
				return vm.ToValue(val)
			}
			if m, isMap := norm.(map[string]any); isMap {
				captureRoomCtx(m)
			}
			return vm.ToValue(norm)
		}), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	}

	// read scope
	register("inspectProject", "read", func(a []any) (any, error) {
		var repo string
		if len(a) > 0 {
			if s0, ok := a[0].(string); ok {
				repo = strings.TrimSpace(s0)
			} else {
				repo = mapStr(asMap(a[0]), "repoPath", "repo_path")
			}
		}
		if repo == "" {
			return nil, fmt.Errorf("repoPath is required")
		}
		return inspectProjectRepo(repo), nil
	})
	register("listModels", "read", func(_ []any) (any, error) {
		return s.sdkListModels(execCtx, cfg), nil
	})
	register("listPlaybooks", "read", func(a []any) (any, error) {
		return s.sdkListPlaybooks(cfg, a)
	})
	register("getPlaybook", "read", func(a []any) (any, error) {
		return s.sdkGetPlaybook(cfg, a)
	})
	register("listArchetypes", "read", func(a []any) (any, error) {
		return s.sdkListArchetypes(a)
	})
	register("listSkills", "read", func(a []any) (any, error) {
		return s.sdkListSkills(cfg, a)
	})
	register("getSkill", "read", func(a []any) (any, error) {
		return s.sdkGetSkill(cfg, a)
	})
	register("listRooms", "read", func(a []any) (any, error) {
		return s.sdkListRooms(execCtx, a)
	})
	register("getRoom", "read", func(a []any) (any, error) {
		return s.sdkGetRoom(execCtx, a, boundRoomID)
	})
	register("getArtifact", "read", func(a []any) (any, error) {
		return s.sdkGetArtifact(execCtx, a, boundRoomID)
	})
	register("listFindings", "read", func(a []any) (any, error) {
		return s.sdkListFindings(execCtx, a, boundRoomID)
	})
	register("listMessages", "read", func(a []any) (any, error) {
		return s.sdkListMessages(execCtx, a, boundRoomID)
	})
	register("getSharedContext", "read", func(a []any) (any, error) {
		return s.sdkGetSharedContext(execCtx, a, boundRoomID)
	})
	register("listEvidence", "read", func(a []any) (any, error) {
		return s.sdkListEvidence(execCtx, a, boundRoomID)
	})
	register("readEvidence", "read", func(a []any) (any, error) {
		return s.sdkReadEvidence(execCtx, a, boundRoomID)
	})
	register("pollSteer", "read", func(a []any) (any, error) {
		return s.sdkPollSteer(a, boundRoomID)
	})
	register("analyzeRun", "read", func(a []any) (any, error) {
		return s.sdkAnalyzeRun(execCtx, a, boundRoomID, boundRunID)
	})
	register("analyzePlaybook", "read", func(a []any) (any, error) {
		return s.sdkAnalyzePlaybook(execCtx, a)
	})
	register("getRunTrace", "read", func(a []any) (any, error) {
		return s.sdkGetRunTrace(execCtx, a, boundRoomID, boundRunID)
	})
	register("listBatches", "read", func(a []any) (any, error) {
		return s.sdkListBatches(execCtx, a)
	})
	register("getBatch", "read", func(a []any) (any, error) {
		return s.sdkGetBatch(execCtx, a)
	})

	// pod scope
	register("writeArtifact", "pod", func(a []any) (any, error) {
		return s.sdkWriteArtifact(execCtx, a, boundRoomID, boundRunID, execScope)
	})
	register("addFinding", "pod", func(a []any) (any, error) {
		return s.sdkAddFinding(execCtx, a, boundRoomID, boundRunID, execScope)
	})
	register("resolveFinding", "pod", func(a []any) (any, error) {
		return s.sdkResolveFinding(execCtx, a)
	})
	register("postMessage", "pod", func(a []any) (any, error) {
		return s.sdkPostMessage(execCtx, a, boundRoomID, boundRunID, execScope)
	})
	register("updateSharedContext", "pod", func(a []any) (any, error) {
		return s.sdkUpdateSharedContext(execCtx, a, boundRoomID, execScope)
	})
	register("decisionGate", "pod", func(a []any) (any, error) {
		return s.sdkDecisionGate(execCtx, a)
	})

	// studio scope
	register("setupProject", "studio", func(a []any) (any, error) {
		return s.sdkSetupProject(cfg, a)
	})
	register("writeQueue", "studio", func(a []any) (any, error) {
		return s.sdkWriteQueue(a)
	})
	register("upsertPlaybook", "studio", func(a []any) (any, error) {
		return s.sdkUpsertPlaybook(cfg, a)
	})
	register("deletePlaybook", "studio", func(a []any) (any, error) {
		return s.sdkDeletePlaybook(cfg, a)
	})
	register("upsertSkill", "studio", func(a []any) (any, error) {
		return s.sdkUpsertSkill(cfg, a)
	})
	register("importHostSkill", "studio", func(a []any) (any, error) {
		return s.sdkImportHostSkill(cfg, a)
	})
	register("importWorkmesh", "studio", func(a []any) (any, error) {
		return s.sdkImportWorkmesh(cfg, a)
	})
	register("createRoom", "studio", func(a []any) (any, error) {
		return s.sdkCreateRoom(execCtx, cfg, a)
	})
	register("attachSession", "studio", func(a []any) (any, error) {
		return s.sdkAttachSession(execCtx, cfg, a)
	})
	register("startRun", "studio", func(a []any) (any, error) {
		return s.sdkStartRun(execCtx, cfg, a)
	})
	register("steerRun", "studio", func(a []any) (any, error) {
		return s.sdkSteerRun(execCtx, a)
	})
	register("startBatch", "studio", func(a []any) (any, error) {
		return s.sdkStartBatch(execCtx, a)
	})
	register("cancelBatch", "studio", func(a []any) (any, error) {
		return s.sdkCancelBatch(execCtx, a)
	})
	register("resumeBatch", "studio", func(a []any) (any, error) {
		return s.sdkResumeBatch(execCtx, a)
	})

	_ = vm.Set("ao", aoObj)

	startedAt := time.Now().UTC()
	var runVal goja.Value
	var runErr error
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				runErr = fmt.Errorf("sandbox panic: %v", rec)
			}
		}()
		runVal, runErr = vm.RunProgram(prog)
	}()
	endedAt := time.Now().UTC()
	elapsedMs := endedAt.Sub(startedAt).Milliseconds()

	recordSpan := func(status, errMsg string, outBytes int, truncated bool) {
		if s.opts.Store == nil || touchedRoomID == "" {
			return
		}
		if execScope == "read" && hostCalls < 2 {
			return
		}
		runID := touchedRunID
		if runID == "" {
			if lr, err := s.opts.Store.GetLatestRunByRoom(ctx, touchedRoomID); err == nil {
				runID = lr.ID
			}
		}
		if runID == "" {
			return
		}
		bypassed := hostCalls - 1
		if bypassed < 0 {
			bypassed = 0
		}
		_ = s.opts.Store.InsertTraceSpan(ctx, &domain.TraceSpan{
			TraceID:    runID,
			RunID:      runID,
			RoomID:     touchedRoomID,
			SpanKind:   domain.SpanKindSystem0CodeMode,
			Name:       "mcp_codemode:" + execScope,
			Status:     status,
			StartedAt:  startedAt.Format(time.RFC3339Nano),
			EndedAt:    endedAt.Format(time.RFC3339Nano),
			DurationMs: elapsedMs,
			Attributes: map[string]any{
				"scope":            execScope,
				"hostCalls":        hostCalls,
				"bypassedLlmCalls": bypassed,
				"outputBytes":      outBytes,
				"truncated":        truncated,
			},
			ErrorMessage: errMsg,
		})
	}

	if runErr != nil {
		errText := runErr.Error()
		if len(logs) > 0 {
			errText += "\nLogs: " + strings.Join(logs, " | ")
		}
		recordSpan(domain.SpanStatusError, errText, 0, false)
		return toolErr("ao_execute error: %s", errText)
	}

	var exported any
	if runVal != nil && !goja.IsUndefined(runVal) && !goja.IsNull(runVal) {
		exported = runVal.Export()
	}

	envelope := map[string]any{
		"ok":         true,
		"scope":      execScope,
		"hostCalls":  hostCalls,
		"durationMs": elapsedMs,
		"result":     exported,
	}
	if len(logs) > 0 {
		envelope["logs"] = logs
	}

	rawCompact, merr := json.Marshal(envelope)
	if merr != nil {
		recordSpan(domain.SpanStatusError, merr.Error(), 0, false)
		return toolErr("encode result: %v", merr)
	}

	if len(rawCompact) <= maxOutputBytes {
		recordSpan(domain.SpanStatusOK, "", len(rawCompact), false)
		if len(rawCompact) <= 2048 {
			pretty, _ := json.MarshalIndent(envelope, "", "  ")
			return toolCallResult{Content: []toolContent{{Type: "text", Text: string(pretty)}}}
		}
		return toolCallResult{Content: []toolContent{{Type: "text", Text: string(rawCompact)}}}
	}

	spillPath, serr := writeSpillOutput(cfg, envelope)
	recordSpan(domain.SpanStatusOK, "", len(rawCompact), true)
	spillResp := map[string]any{
		"ok":             true,
		"truncated":      true,
		"scope":          execScope,
		"hostCalls":      hostCalls,
		"durationMs":     elapsedMs,
		"totalBytes":     len(rawCompact),
		"maxOutputBytes": maxOutputBytes,
		"spillPath":      spillPath,
		"preview":        truncateUTF8Bytes(string(rawCompact), execSpillPreviewBytes),
		"hint":           "Output exceeded max_output_bytes. Filter/project inside ao_execute JS (.map/.filter/.slice) or inspect spillPath with read_file(StartLine, EndLine).",
	}
	if serr != nil {
		spillResp["spillError"] = serr.Error()
	}
	return toolJSON(spillResp)
}

func writeSpillOutput(cfg *config.Config, envelope map[string]any) (string, error) {
	var spillDir string
	if cfg != nil && strings.TrimSpace(cfg.AOHome) != "" {
		spillDir = filepath.Join(cfg.AOHome, "tmp")
	} else if def := config.DefaultAOHome(); strings.TrimSpace(def) != "" {
		spillDir = filepath.Join(def, "tmp")
	} else {
		spillDir = filepath.Join(os.TempDir(), "ao-tmp")
	}
	if err := os.MkdirAll(spillDir, 0o755); err != nil {
		return "", err
	}
	pruneSpillDir(spillDir, 24*time.Hour)

	pretty, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("mcp-spill-%d-%s.json", time.Now().UnixMilli(), domain.NewID("s"))
	dst := filepath.Join(spillDir, name)
	if err := os.WriteFile(dst, pretty, 0o644); err != nil {
		return "", err
	}
	return dst, nil
}

func pruneSpillDir(dir string, maxAge time.Duration) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "mcp-spill-") {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
