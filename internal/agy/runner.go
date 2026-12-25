package agy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/guardrail"
)

type PodExecRequest struct {
	RoomID            string
	RunID             string
	StageExecID       string
	AttemptID         string
	AttemptToken      string
	PodTicket         domain.PodTicket
	WorkDir           string
	Prompt            string
	Model             string
	Effort            string
	Orchestrator      *domain.RoleOrchestratorConfig
	SettingsJSON      string
	AgentName         string
	ResumeConvID      string
	JSONSchema        string
	EnableStdinSteer  bool
	SharedServerAlive bool
	BinaryPath        string
	BrainDir          string
	MCPURL            string
	HookPolicyFile    string
	HookLogFile       string
	RoleEnvVars       map[string]string
	Timeout           time.Duration
	SoftWrapupDelay   time.Duration // optional override for tests (0 = derive from SoftWrapupPct / default 80%)
	Budget            *guardrail.BudgetTracker
	OnDelta           func(string)
	OnTranscriptEvent func(TranscriptEvent)
	OnSoftSteer       func(kind, message string)
}

type PodExecResult struct {
	AttemptID         string
	AgyConversationID string
	ChildConvIDs      []string
	ModelName         string
	ExitCode          int
	RawOutput         string
	RawStream         string
	Stderr            string
	StructuredJSON    string
	InputTokens       int64
	CachedInputTokens int64
	OutputTokens      int64
	ReasoningTokens   int64
	CostUSD           float64
	DurationMs        int64
	TTFTMs            int64
	TimedOut          bool
	BudgetBreached    bool
	SoftSteerCount    int
	ReapedProcesses   int
	ErrorMessage      string
}

type LiveSessionHandle struct {
	mu           sync.Mutex
	roomID       string
	podTicketID  string
	convID       string
	stdin        io.WriteCloser
	pendingSteer bool
	closed       bool
	cancelFn     context.CancelFunc
}

func (h *LiveSessionHandle) ConversationID() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.convID
}

func (h *LiveSessionHandle) setConversationID(id string) {
	if strings.TrimSpace(id) == "" {
		return
	}
	h.mu.Lock()
	h.convID = strings.TrimSpace(id)
	h.mu.Unlock()
}

// SendSteer writes a live NDJSON user turn using the verified `{"event":"user","message":{"content":...}}` envelope.
func (h *LiveSessionHandle) SendSteer(text string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.stdin == nil {
		return errors.New("live stdin stream unavailable")
	}
	env := map[string]any{
		"event": "user",
		"message": map[string]any{
			"content": "[LIVE STEER]\n" + strings.TrimSpace(text),
		},
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	h.pendingSteer = true
	_, err = h.stdin.Write(append(raw, '\n'))
	return err
}

func (h *LiveSessionHandle) consumeResultAndMaybeClose() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pendingSteer {
		h.pendingSteer = false
		return
	}
	if !h.closed && h.stdin != nil {
		_ = h.stdin.Close()
		h.closed = true
	}
}

func (h *LiveSessionHandle) Cancel() {
	h.mu.Lock()
	fn := h.cancelFn
	h.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// SessionRegistry tracks running Antigravity Pod sessions for instant stdin live steering and cancel.
type SessionRegistry struct {
	mu       sync.RWMutex
	byRoom   map[string]*LiveSessionHandle
	byTicket map[string]*LiveSessionHandle
}

func NewSessionRegistry() *SessionRegistry {
	return &SessionRegistry{
		byRoom:   map[string]*LiveSessionHandle{},
		byTicket: map[string]*LiveSessionHandle{},
	}
}

func (r *SessionRegistry) Register(roomID, ticketID string, h *LiveSessionHandle) {
	if r == nil || h == nil {
		return
	}
	r.mu.Lock()
	if roomID != "" {
		r.byRoom[roomID] = h
	}
	if ticketID != "" {
		r.byTicket[ticketID] = h
	}
	r.mu.Unlock()
}

func (r *SessionRegistry) Unregister(roomID, ticketID string, h *LiveSessionHandle) {
	if r == nil {
		return
	}
	r.mu.Lock()
	if roomID != "" && r.byRoom[roomID] == h {
		delete(r.byRoom, roomID)
	}
	if ticketID != "" && r.byTicket[ticketID] == h {
		delete(r.byTicket, ticketID)
	}
	r.mu.Unlock()
}

func (r *SessionRegistry) SendSteerToRoom(roomID, text string) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	h := r.byRoom[roomID]
	r.mu.RUnlock()
	if h == nil {
		return false
	}
	return h.SendSteer(text) == nil
}

func (r *SessionRegistry) CancelRoom(roomID string) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	h := r.byRoom[roomID]
	r.mu.RUnlock()
	if h == nil {
		return false
	}
	h.Cancel()
	return true
}

type PodRunner struct {
	Registry *SessionRegistry
}

func NewPodRunner(reg *SessionRegistry) *PodRunner {
	if reg == nil {
		reg = NewSessionRegistry()
	}
	return &PodRunner{Registry: reg}
}

func (p *PodRunner) Execute(ctx context.Context, req PodExecRequest) (PodExecResult, error) {
	start := time.Now()
	timeout := req.Timeout
	if timeout <= 0 {
		if req.PodTicket.Guardrails.TimeoutSec > 0 {
			timeout = time.Duration(req.PodTicket.Guardrails.TimeoutSec) * time.Second
		} else {
			timeout = 15 * time.Minute
		}
	}

	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	bin := strings.TrimSpace(req.BinaryPath)
	if bin == "" {
		chk := config.CheckBinary("agy", "", false, "")
		if chk.Available {
			bin = chk.Path
		} else {
			bin = "agy"
		}
	} else {
		chk := config.CheckBinary("agy", bin, false, "")
		if chk.Available {
			bin = chk.Path
		}
	}

	args := buildAgyArgs(req, ctx, bin)
	cmd := exec.CommandContext(execCtx, bin, args...)
	if strings.TrimSpace(req.WorkDir) != "" {
		cmd.Dir = req.WorkDir
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.Env = buildSanitizedEnv(req)

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return PodExecResult{AttemptID: req.AttemptID, ErrorMessage: err.Error()}, err
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	var stdinPipe io.WriteCloser
	if req.EnableStdinSteer {
		stdinPipe, err = cmd.StdinPipe()
		if err != nil {
			return PodExecResult{AttemptID: req.AttemptID, ErrorMessage: err.Error()}, err
		}
	}

	handle := &LiveSessionHandle{
		roomID:      req.RoomID,
		podTicketID: req.PodTicket.ID,
		convID:      req.ResumeConvID,
		stdin:       stdinPipe,
		cancelFn:    cancel,
	}
	p.Registry.Register(req.RoomID, req.PodTicket.ID, handle)
	defer p.Registry.Unregister(req.RoomID, req.PodTicket.ID, handle)

	if err := cmd.Start(); err != nil {
		res := PodExecResult{
			AttemptID:    req.AttemptID,
			ExitCode:     -1,
			DurationMs:   time.Since(start).Milliseconds(),
			ErrorMessage: fmt.Sprintf("start agy: %v", err),
		}
		return res, err
	}

	if req.EnableStdinSteer && stdinPipe != nil {
		initEnv := map[string]any{
			"event": "user",
			"message": map[string]any{
				"content": req.Prompt,
			},
		}
		if raw, merr := json.Marshal(initEnv); merr == nil {
			_, _ = stdinPipe.Write(append(raw, '\n'))
		}
	}

	var softSteerMu sync.Mutex
	softSteerCount := 0
	subagentWarnedLive := false
	emitSoftSteer := func(kind, msg string) {
		if handle.SendSteer(msg) == nil {
			softSteerMu.Lock()
			softSteerCount++
			softSteerMu.Unlock()
			if req.OnSoftSteer != nil {
				req.OnSoftSteer(kind, msg)
			}
		}
	}

	// Soft Wrap-Up Steer timer (default at 80% of timeout when >= 120s and stdin steering enabled)
	wrapCtx, wrapCancel := context.WithCancel(execCtx)
	defer wrapCancel()
	var wrapWG sync.WaitGroup
	if req.EnableStdinSteer {
		wrapDelay := req.SoftWrapupDelay
		if wrapDelay <= 0 {
			pct := req.PodTicket.Guardrails.SoftWrapupPct
			if pct == 0 && timeout >= 2*time.Minute {
				pct = 80
			}
			if pct >= 50 && pct <= 95 && timeout > 0 {
				wrapDelay = time.Duration(float64(timeout) * float64(pct) / 100.0)
			}
		}
		if wrapDelay > 0 && wrapDelay < timeout {
			remaining := timeout - wrapDelay
			wrapWG.Add(1)
			go func() {
				defer wrapWG.Done()
				tm := time.NewTimer(wrapDelay)
				defer tm.Stop()
				select {
				case <-wrapCtx.Done():
					return
				case <-tm.C:
					msg := fmt.Sprintf("[AO SYSTEM 0 WRAP-UP WARNING] Approaching stage timeout (%s remaining). Stop extra polish and do NOT spawn new subagents. Run final required checks, commit clean changes, write your target artifact via ao_execute, and exit cleanly.", remaining.Round(time.Second))
					emitSoftSteer("soft_wrapup_timeout", msg)
				}
			}()
		}
	}

	tailCtx, tailCancel := context.WithCancel(execCtx)
	defer tailCancel()
	var tailer *TranscriptTailer
	tailer = NewTranscriptTailer(req.BrainDir, func(ev TranscriptEvent) {
		if req.Budget != nil {
			if ok, _ := req.Budget.UpdateUsage(ev.InputTokens, ev.OutputTokens, 0); !ok {
				cancel()
			}
			rootID := handle.ConversationID()
			if rootID != "" && req.PodTicket.Guardrails.MaxSubagents > 0 {
				liveChildren := len(tailer.ChildConversationIDs(rootID))
				limit := req.PodTicket.Guardrails.MaxSubagents
				if strings.EqualFold(strings.TrimSpace(req.PodTicket.Guardrails.SubagentPolicy), domain.SubagentPolicyWarn) {
					if liveChildren >= limit {
						_, _ = req.Budget.SetSubagents(liveChildren)
						softSteerMu.Lock()
						already := subagentWarnedLive
						if !already {
							subagentWarnedLive = true
						}
						softSteerMu.Unlock()
						if !already && req.EnableStdinSteer {
							msg := fmt.Sprintf("[AO SYSTEM 0 SUBAGENT LIMIT WARNING] Subagent count reached %d/%d. Do NOT spawn additional subagents; complete remaining tasks solo.", liveChildren, limit)
							emitSoftSteer("subagent_warn", msg)
						}
					}
				} else if liveChildren > limit {
					if ok, _ := req.Budget.SetSubagents(liveChildren); !ok {
						cancel()
					}
				}
			}
		}
		if req.OnTranscriptEvent != nil {
			req.OnTranscriptEvent(ev)
		}
	})
	tailerStarted := false
	var tailWG sync.WaitGroup
	startTailer := func(convID string) {
		if tailerStarted || strings.TrimSpace(convID) == "" || strings.TrimSpace(req.BrainDir) == "" {
			return
		}
		tailerStarted = true
		tailer.AddRoot(convID)
		tailWG.Add(1)
		go func() {
			defer tailWG.Done()
			tailer.Run(tailCtx, convID)
		}()
	}
	if req.ResumeConvID != "" {
		startTailer(req.ResumeConvID)
	}

	parser := NewStreamParser()
	var ttftMs int64
	scanner := bufio.NewScanner(stdoutPipe)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		delta, _, isResult := parser.FeedLine(line)
		if cid := parser.ConversationID(); cid != "" {
			handle.setConversationID(cid)
			startTailer(cid)
		}
		if delta != "" {
			if ttftMs == 0 {
				ttftMs = time.Since(start).Milliseconds()
			}
			if req.OnDelta != nil {
				req.OnDelta(delta)
			}
		}
		if isResult {
			if req.Budget != nil {
				if ok, _ := req.Budget.AddTurn(); !ok {
					cancel()
				}
			}
			if req.EnableStdinSteer {
				handle.consumeResultAndMaybeClose()
			}
		}
	}

	waitErr := cmd.Wait()
	wrapCancel()
	wrapWG.Wait()
	tailCancel()
	tailWG.Wait()

	// Always reap process group & stray worktree child servers (e.g. vite/esbuild/dotnet) even on exit 0.
	if cmd.Process != nil {
		ReapProcessGroup(cmd.Process.Pid)
	}
	reaped := ReapWorktreeProcesses(req.WorkDir)

	parsed := parser.Finalize()
	rootConv := firstNonEmptyStr(parsed.ConversationID, req.ResumeConvID)
	var childConvs []string
	if rootConv != "" {
		childConvs = tailer.ChildConversationIDs(rootConv)
		if req.Budget != nil && len(childConvs) > 0 {
			_, _ = req.Budget.SetSubagents(len(childConvs))
		}
	}

	exitCode := 0
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			exitCode = ee.ExitCode()
		} else {
			exitCode = 1
		}
	}

	budgetBreached := false
	errMsg := parsed.ErrorMessage
	if req.Budget != nil {
		if ok, reason := req.Budget.Check(); !ok {
			budgetBreached = true
			if errMsg == "" {
				errMsg = "guardrail budget exceeded: " + reason
			}
		}
	}
	timedOut := errors.Is(execCtx.Err(), context.DeadlineExceeded)
	if timedOut && errMsg == "" {
		errMsg = fmt.Sprintf("pod execution timed out after %s", timeout)
	}
	if errMsg == "" && waitErr != nil && exitCode != 0 {
		if sb := strings.TrimSpace(stderrBuf.String()); sb != "" {
			errMsg = sb
		} else {
			errMsg = waitErr.Error()
		}
	}

	res := PodExecResult{
		AttemptID:         req.AttemptID,
		AgyConversationID: rootConv,
		ChildConvIDs:      childConvs,
		ModelName:         firstNonEmptyStr(parsed.ModelName, req.Model),
		ExitCode:          exitCode,
		RawOutput:         parsed.FinalResult,
		RawStream:         parsed.LogText,
		Stderr:            strings.TrimSpace(stderrBuf.String()),
		StructuredJSON:    parsed.StructuredJSON,
		InputTokens:       parsed.InputTokens,
		CachedInputTokens: parsed.CachedInputTokens,
		OutputTokens:      parsed.OutputTokens,
		ReasoningTokens:   parsed.ReasoningTokens,
		DurationMs:        time.Since(start).Milliseconds(),
		TTFTMs:            ttftMs,
		TimedOut:          timedOut,
		BudgetBreached:    budgetBreached,
		SoftSteerCount:    func() int { softSteerMu.Lock(); defer softSteerMu.Unlock(); return softSteerCount }(),
		ReapedProcesses:   reaped,
		ErrorMessage:      errMsg,
	}
	if waitErr != nil && res.ErrorMessage != "" {
		return res, waitErr
	}
	return res, nil
}

func buildAgyArgs(req PodExecRequest, ctx context.Context, bin string) []string {
	var args []string
	if strings.TrimSpace(req.ResumeConvID) != "" {
		args = append(args, "--resume", strings.TrimSpace(req.ResumeConvID))
	}
	if req.EnableStdinSteer {
		args = append(args, "--input-format", "stream-json", "--output-format", "stream-json")
	} else {
		args = append(args, "-p", req.Prompt, "--output-format", "stream-json")
	}
	if strings.TrimSpace(req.AgentName) != "" {
		args = append(args, "--agent", strings.TrimSpace(req.AgentName))
	}

	orchCfg := req.Orchestrator
	if orchCfg == nil || !orchCfg.IsActive() {
		orchCfg = req.PodTicket.Orchestrator
	}
	model := strings.TrimSpace(req.Model)
	if orchCfg != nil && orchCfg.IsActive() && !config.IsOrchestratorModel(model) {
		if strings.Contains(strings.ToLower(orchCfg.Planner), "carbon") && strings.TrimSpace(orchCfg.Executor) == "" {
			model = "gemini-pro-orchestrator"
		} else {
			model = "gemini-pro-orchestrator-neon"
		}
	}

	if model != "" {
		args = append(args, "--model", model)
	} else if req.SharedServerAlive || config.ProbeAgySharedServer(ctx, bin) {
		args = append(args, "--server")
	}
	// Standalone --effort never applies when a model suffix encodes effort OR when Orchestrator mode is active.
	if eff := strings.TrimSpace(req.Effort); eff != "" && !modelHasEffortSuffix(model) && !config.IsOrchestratorModel(model) {
		args = append(args, "--effort", eff)
	}
	if settingsArg := buildAgySettingsJSON(req, orchCfg); settingsArg != "" {
		args = append(args, "--settings", settingsArg)
	}
	if schema := strings.TrimSpace(req.JSONSchema); schema != "" {
		args = append(args, "--json-schema", schema)
	}
	args = append(args, guardrail.ResolveAgyPermissionFlags(req.PodTicket.Guardrails)...)
	return args
}

func buildAgySettingsJSON(req PodExecRequest, orchCfg *domain.RoleOrchestratorConfig) string {
	settingsObj := map[string]any{}
	if raw := strings.TrimSpace(req.SettingsJSON); raw != "" {
		_ = json.Unmarshal([]byte(raw), &settingsObj)
	}
	if orchCfg != nil && orchCfg.IsActive() {
		orchMap := map[string]string{}
		if p := strings.TrimSpace(orchCfg.Planner); p != "" {
			orchMap["planner"] = p
		}
		if ex := strings.TrimSpace(orchCfg.Executor); ex != "" {
			orchMap["executor"] = ex
		}
		if len(orchMap) > 0 {
			settingsObj["orchestrator"] = orchMap
		}
	}
	if req.PodTicket.Mode == domain.PodModeTeamwork {
		settingsObj["artifactReviewPolicy"] = "always-proceed"
	}
	if len(settingsObj) == 0 {
		return ""
	}
	encoded, err := json.Marshal(settingsObj)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func modelHasEffortSuffix(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	for _, suf := range []string{"-none", "-low", "-medium", "-high", "-xhigh", "-max"} {
		if strings.HasSuffix(m, suf) {
			return true
		}
	}
	return false
}

func buildSanitizedEnv(req PodExecRequest) []string {
	blockedPrefixes := []string{
		"DEEPSEEK_API_KEY=",
		"OPENAI_API_KEY=",
		"ANTHROPIC_API_KEY=",
		"OPENROUTER_API_KEY=",
		"GEMINI_API_KEY=",
		"TYPESAFE_JEV_API_KEY=",
		"AO_HMAC_SECRET=",
	}
	env := make([]string, 0, len(os.Environ())+6)
	for _, kv := range os.Environ() {
		skip := false
		for _, pre := range blockedPrefixes {
			if strings.HasPrefix(kv, pre) {
				skip = true
				break
			}
		}
		if !skip {
			env = append(env, kv)
		}
	}
	if req.RoomID != "" {
		env = append(env, "AO_ROOM_ID="+req.RoomID)
	}
	if req.RunID != "" {
		env = append(env, "AO_RUN_ID="+req.RunID)
	}
	if req.PodTicket.ID != "" {
		env = append(env, "AO_POD_TICKET_ID="+req.PodTicket.ID)
	}
	if req.AttemptToken != "" {
		env = append(env, "AO_ATTEMPT_TOKEN="+req.AttemptToken)
	}
	if req.MCPURL != "" {
		env = append(env, "AO_MCP_URL="+req.MCPURL)
	}
	if req.WorkDir != "" {
		if abs, err := filepath.Abs(req.WorkDir); err == nil {
			env = append(env, "AO_WORK_DIR="+abs)
		}
	}
	if req.HookPolicyFile != "" {
		env = append(env, "AO_HOOK_POLICY_FILE="+req.HookPolicyFile)
	}
	if req.HookLogFile != "" {
		env = append(env, "AO_HOOK_LOG_FILE="+req.HookLogFile)
	}
	if len(req.RoleEnvVars) > 0 {
		keys := make([]string, 0, len(req.RoleEnvVars))
		for k := range req.RoleEnvVars {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			uk := strings.ToUpper(strings.TrimSpace(k))
			if uk == "" || strings.HasPrefix(uk, "AO_") {
				continue
			}
			blocked := false
			for _, pre := range blockedPrefixes {
				if uk+"=" == pre {
					blocked = true
					break
				}
			}
			if blocked {
				continue
			}
			env = append(env, k+"="+req.RoleEnvVars[k])
		}
	}
	return env
}
