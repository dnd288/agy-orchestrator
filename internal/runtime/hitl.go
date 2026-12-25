package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"agy-orchestrator/internal/agy"
	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/gate"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/store"
	"agy-orchestrator/internal/telemetry"
)

type HITLRequest struct {
	RoomID            string
	RunID             string
	StageExecID       string
	StageID           string
	PodTicketID       string
	AgyConversationID string
	Title             string
	QuestionMD        string
	ContextFiles      []string
	ImpactLevel       string
	Options           []string
	WaitSec           int
	DisableAutoAnswer bool
}

type HITLResult struct {
	CheckpointID  string  `json:"checkpointId,omitempty"`
	ResolutionID  string  `json:"resolutionId,omitempty"`
	Status        string  `json:"status"` // auto_answered | approved | rejected | suspended_waiting_hitl
	ResolvedBy    string  `json:"resolvedBy,omitempty"`
	Decision      string  `json:"decision,omitempty"`
	Answer        string  `json:"answer,omitempty"`
	Confidence    float64 `json:"confidence,omitempty"`
	EvidenceQuote string  `json:"evidenceQuote,omitempty"`
	RiskReason    string  `json:"riskReason,omitempty"`
	Note          string  `json:"note,omitempty"`
	Message       string  `json:"message"`
}

type System0PolicyVerdict struct {
	Escalate bool
	Reason   string
}

var hardSubstrEscalationTerms = []string{
	".env",
	"breaking change",
	"out of scope",
	"out-of-scope",
	"protected path",
	"drop table",
	"rm -rf",
	"force push",
	"reset --hard",
	"api_key",
	"private key",
	"private_key",
}

var hardWordEscalationRegex = regexp.MustCompile(`(?i)\b(secrets?|permissions?|scope|delete|truncate|migrations?|migrate|deploy|production|prod|merge|release|publish|rollback|credentials?|passwords?|auth|rbac|billing|payment)\b`)

// HITLCoordinator implements the 3-Tier Auto-Answer Escalation Funnel on top of
// Hybrid Short-Wait (~45s) + Suspend & Auto-Resume via `agy --resume`.
type HITLCoordinator struct {
	store       *store.Store
	cfg         *config.Config
	runner      *agy.PodRunner
	registry    *agy.SessionRegistry
	tracer      *telemetry.Tracer
	getPlaybook func(string) (playbook.Playbook, bool)
	emitEvent   func(domain.SSEEvent)

	triageFn func(ctx context.Context, req gate.HITLTriageRequest) (gate.HITLTriageResult, error)

	mu           sync.Mutex
	waiters      map[string]chan domain.HITLCheckpoint
	onAutoResume func(ctx context.Context, cp domain.HITLCheckpoint)
	onSteer      func(ctx context.Context, roomID, note string) (bool, error)
	onPauseRun   func(ctx context.Context, roomID, runID, checkpointID string)
	onNotifyRun  func()
}

func NewHITLCoordinator(st *store.Store, emit func(domain.SSEEvent)) *HITLCoordinator {
	return &HITLCoordinator{
		store:     st,
		emitEvent: emit,
		waiters:   map[string]chan domain.HITLCheckpoint{},
	}
}

func (h *HITLCoordinator) Configure(
	cfg *config.Config,
	runner *agy.PodRunner,
	reg *agy.SessionRegistry,
	tracer *telemetry.Tracer,
	getPB func(string) (playbook.Playbook, bool),
) {
	h.mu.Lock()
	h.cfg = cfg
	h.runner = runner
	h.registry = reg
	h.tracer = tracer
	h.getPlaybook = getPB
	h.mu.Unlock()
}

func (h *HITLCoordinator) SetAutoResumeHandler(fn func(ctx context.Context, cp domain.HITLCheckpoint)) {
	h.mu.Lock()
	h.onAutoResume = fn
	h.mu.Unlock()
}

func (h *HITLCoordinator) SetOverrideHooks(
	steerFn func(ctx context.Context, roomID, note string) (bool, error),
	pauseFn func(ctx context.Context, roomID, runID, checkpointID string),
) {
	h.mu.Lock()
	h.onSteer = steerFn
	h.onPauseRun = pauseFn
	h.mu.Unlock()
}

func (h *HITLCoordinator) SetRunNotifyHook(fn func()) {
	h.mu.Lock()
	h.onNotifyRun = fn
	h.mu.Unlock()
}

func (h *HITLCoordinator) SetTriageFunc(fn func(ctx context.Context, req gate.HITLTriageRequest) (gate.HITLTriageResult, error)) {
	h.mu.Lock()
	h.triageFn = fn
	h.mu.Unlock()
}

// ResolveQuestion runs the 3-tier funnel: System0PolicyCheck -> System1ContextTriage -> HybridHumanWait.
func (h *HITLCoordinator) ResolveQuestion(ctx context.Context, req HITLRequest) (HITLResult, error) {
	return h.RequestHITL(ctx, req)
}

func (h *HITLCoordinator) RequestHITL(ctx context.Context, req HITLRequest) (HITLResult, error) {
	if strings.TrimSpace(req.RoomID) == "" || (strings.TrimSpace(req.Title) == "" && strings.TrimSpace(req.QuestionMD) == "") {
		return HITLResult{}, fmt.Errorf("room_id and title or question are required for HITL")
	}
	if strings.TrimSpace(req.Title) == "" {
		req.Title = summarizeSingleLine(req.QuestionMD, 80)
	}
	if strings.TrimSpace(req.QuestionMD) == "" {
		req.QuestionMD = req.Title
	}
	waitSec := req.WaitSec
	if waitSec <= 0 {
		waitSec = 45
	}
	if waitSec > 55 {
		waitSec = 55 // Stay strictly under ~60s MCP client timeouts
	}
	return h.resolveQuestionWithDuration(ctx, req, time.Duration(waitSec)*time.Second)
}

// RequestHITLWithDuration is exported cleanly for millisecond unit tests bypassing the 1s floor.
func (h *HITLCoordinator) RequestHITLWithDuration(ctx context.Context, req HITLRequest, waitDur time.Duration) (HITLResult, error) {
	if strings.TrimSpace(req.RoomID) == "" || (strings.TrimSpace(req.Title) == "" && strings.TrimSpace(req.QuestionMD) == "") {
		return HITLResult{}, fmt.Errorf("room_id and title or question are required for HITL")
	}
	if strings.TrimSpace(req.Title) == "" {
		req.Title = summarizeSingleLine(req.QuestionMD, 80)
	}
	if strings.TrimSpace(req.QuestionMD) == "" {
		req.QuestionMD = req.Title
	}
	if waitDur <= 0 {
		waitDur = 45 * time.Second
	}
	if waitDur > 55*time.Second {
		waitDur = 55 * time.Second
	}
	return h.resolveQuestionWithDuration(ctx, req, waitDur)
}

func (h *HITLCoordinator) resolveQuestionWithDuration(ctx context.Context, req HITLRequest, waitDur time.Duration) (HITLResult, error) {
	if req.RunID == "" && h.store != nil {
		if latest, err := h.store.GetLatestRunByRoom(ctx, req.RoomID); err == nil {
			req.RunID = latest.ID
		}
	}
	if req.RunID == "" && h.store != nil {
		r := domain.Run{
			RoomID:      req.RoomID,
			TriggerKind: domain.TriggerExternalSession,
			Status:      domain.RunRunning,
		}
		_ = h.store.CreateRun(ctx, &r)
		req.RunID = r.ID
	}

	var rm domain.Room
	var hasRoom bool
	if h.store != nil {
		if loaded, err := h.store.GetRoom(ctx, req.RoomID); err == nil {
			rm = loaded
			hasRoom = true
		}
	}
	policy := h.resolveHITLPolicy(rm, hasRoom)
	stageKey := firstNonEmpty(req.StageID, req.StageExecID, "default")
	if req.StageID == "" {
		req.StageID = stageKey
	}

	// Tier 1: System 0 Hard Escalation Guard (0 tokens)
	verdict := h.System0PolicyCheck(ctx, req, policy)
	resolvedBy := domain.HITLResolvedByHuman
	var triageRes gate.HITLTriageResult

	if verdict.Escalate {
		resolvedBy = domain.HITLResolvedBySystem0Escalated
		triageRes.RiskReason = verdict.Reason
	} else {
		// Tier 2: System 1 Context Triage
		var accepted bool
		triageRes, accepted = h.System1ContextTriage(ctx, req, rm, hasRoom, policy)
		if accepted {
			resRecord := domain.HITLResolution{
				ID:            domain.NewID("hres"),
				RunID:         req.RunID,
				RoomID:        req.RoomID,
				StageID:       stageKey,
				Question:      req.QuestionMD,
				ImpactLevel:   normalizeImpactLevel(req.ImpactLevel),
				ResolvedBy:    domain.HITLResolvedBySystem1Auto,
				Confidence:    triageRes.Confidence,
				EvidenceQuote: triageRes.EvidenceQuote,
				RiskReason:    triageRes.RiskReason,
				Answer:        triageRes.Answer,
			}
			if h.store != nil {
				_ = h.store.InsertHITLResolution(ctx, &resRecord)
				msg := &domain.RoomMessage{
					RoomID:      req.RoomID,
					RunID:       req.RunID,
					StageExecID: req.StageExecID,
					MessageKind: domain.MsgKindHITL,
					ActorID:     "act_sys_1",
					AuthorBadge: "Auto-Answered HITL",
					SummaryMD: fmt.Sprintf("**Auto-Answered (%s, conf=%.2f):** %s\n\n> Answer: %s\n> Evidence: `%s`",
						firstNonEmpty(triageRes.Model, "system1"), triageRes.Confidence, req.Title, triageRes.Answer, triageRes.EvidenceQuote),
					CreatedVia: "system1",
				}
				_ = h.store.AddMessage(ctx, msg)
				if h.emitEvent != nil {
					h.emitEvent(domain.SSEEvent{Type: "room.message", RoomID: req.RoomID, Payload: msg})
					h.emitEvent(domain.SSEEvent{Type: "hitl.auto_answered", RoomID: req.RoomID, Payload: resRecord})
				}
			}
			return HITLResult{
				ResolutionID:  resRecord.ID,
				Status:        "auto_answered",
				ResolvedBy:    domain.HITLResolvedBySystem1Auto,
				Decision:      "AUTO_ANSWER",
				Answer:        triageRes.Answer,
				Confidence:    triageRes.Confidence,
				EvidenceQuote: triageRes.EvidenceQuote,
				Message:       fmt.Sprintf("Auto-answered from Parent Context (confidence %.2f, evidence: %s)", triageRes.Confidence, triageRes.EvidenceQuote),
			}, nil
		}
	}

	// Tier 3: Human Hybrid HITL (<=45s inline -> suspend & agy --resume)
	cp := domain.HITLCheckpoint{
		ID:                domain.NewID("hitl"),
		RoomID:            req.RoomID,
		RunID:             req.RunID,
		StageExecID:       req.StageExecID,
		PodTicketID:       req.PodTicketID,
		AgyConversationID: req.AgyConversationID,
		Title:             req.Title,
		QuestionMD:        req.QuestionMD,
		Options:           req.Options,
		Status:            domain.HITLWaiting,
	}
	if len(cp.Options) == 0 {
		cp.Options = []string{"Approve", "Reject"}
	}

	resRecord := domain.HITLResolution{
		ID:            domain.NewID("hres"),
		RunID:         req.RunID,
		RoomID:        req.RoomID,
		StageID:       stageKey,
		CheckpointID:  cp.ID,
		Question:      req.QuestionMD,
		ImpactLevel:   normalizeImpactLevel(req.ImpactLevel),
		ResolvedBy:    resolvedBy,
		Confidence:    triageRes.Confidence,
		EvidenceQuote: triageRes.EvidenceQuote,
		RiskReason:    triageRes.RiskReason,
	}

	ch := make(chan domain.HITLCheckpoint, 1)
	h.mu.Lock()
	h.waiters[cp.ID] = ch
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.waiters, cp.ID)
		h.mu.Unlock()
	}()

	if h.store != nil {
		if err := h.store.CreateHITLCheckpoint(ctx, &cp); err != nil {
			return HITLResult{}, fmt.Errorf("persist HITL checkpoint: %w", err)
		}
		_ = h.store.InsertHITLResolution(ctx, &resRecord)
		_ = h.store.UpdateRoomStatus(ctx, req.RoomID, domain.RoomWaitingHITL)
		escSuffix := ""
		if resRecord.RiskReason != "" {
			escSuffix = "\n\n_Escalation reason: " + resRecord.RiskReason + "_"
		}
		msg := &domain.RoomMessage{
			RoomID:      req.RoomID,
			RunID:       req.RunID,
			StageExecID: req.StageExecID,
			MessageKind: domain.MsgKindHITL,
			ActorID:     "act_sys_ao",
			AuthorBadge: "HITL Checkpoint",
			SummaryMD:   fmt.Sprintf("**HITL Requested:** %s\n\n%s%s", cp.Title, strings.TrimSpace(cp.QuestionMD), escSuffix),
			CreatedVia:  "mcp",
		}
		_ = h.store.AddMessage(ctx, msg)
		if h.emitEvent != nil {
			h.emitEvent(domain.SSEEvent{Type: "room.message", RoomID: req.RoomID, Payload: msg})
			h.emitEvent(domain.SSEEvent{Type: "hitl.requested", RoomID: req.RoomID, Payload: cp})
			h.emitEvent(domain.SSEEvent{Type: "room.status", RoomID: req.RoomID, Payload: map[string]string{"status": domain.RoomWaitingHITL}})
		}
	}

	out := h.waitLoop(ctx, cp, ch, waitDur)
	out.ResolutionID = resRecord.ID
	out.ResolvedBy = resolvedBy
	out.Confidence = triageRes.Confidence
	out.EvidenceQuote = triageRes.EvidenceQuote
	out.RiskReason = triageRes.RiskReason
	return out, nil
}

func (h *HITLCoordinator) System0PolicyCheck(ctx context.Context, req HITLRequest, policy *playbook.HITLAutoAnswerConfig) System0PolicyVerdict {
	if req.DisableAutoAnswer {
		return System0PolicyVerdict{Escalate: true, Reason: "auto-answer disabled for this request"}
	}
	if !policy.IsEnabled() {
		return System0PolicyVerdict{Escalate: true, Reason: "playbook hitl auto-answer disabled"}
	}

	impact := strings.ToLower(strings.TrimSpace(req.ImpactLevel))
	switch impact {
	case "", domain.ImpactLow, domain.ImpactMedium:
	case domain.ImpactHigh, domain.ImpactIrreversible:
		return System0PolicyVerdict{Escalate: true, Reason: fmt.Sprintf("impact_level=%s requires mandatory human approval", impact)}
	default:
		return System0PolicyVerdict{Escalate: true, Reason: fmt.Sprintf("unsupported impact_level=%q requires human review", impact)}
	}

	combined := strings.ToLower(req.Title + "\n" + req.QuestionMD + "\n" + strings.Join(req.ContextFiles, " "))
	for _, pat := range hardSubstrEscalationTerms {
		if strings.Contains(combined, pat) {
			return System0PolicyVerdict{Escalate: true, Reason: fmt.Sprintf("question touches protected/sensitive keyword %q", pat)}
		}
	}
	if m := hardWordEscalationRegex.FindString(combined); m != "" {
		return System0PolicyVerdict{Escalate: true, Reason: fmt.Sprintf("question touches sensitive domain keyword %q", strings.ToLower(m))}
	}
	if policy != nil {
		for _, extra := range policy.ExtraEscalationTerms {
			t := strings.ToLower(strings.TrimSpace(extra))
			if t != "" && strings.Contains(combined, t) {
				return System0PolicyVerdict{Escalate: true, Reason: fmt.Sprintf("question matches custom escalation term %q", t)}
			}
		}
	}

	stageKey := firstNonEmpty(req.StageID, req.StageExecID, "default")
	if h.store != nil && req.RunID != "" {
		maxPerStage := policy.EffectiveMaxPerStage()
		if cnt, err := h.store.CountAutoAnswersForStage(ctx, req.RunID, stageKey); err == nil && cnt >= maxPerStage {
			return System0PolicyVerdict{
				Escalate: true,
				Reason:   fmt.Sprintf("max_auto_answers_per_stage (%d/%d) reached for stage %q", cnt, maxPerStage, stageKey),
			}
		}
	}

	return System0PolicyVerdict{Escalate: false}
}

func (h *HITLCoordinator) System1ContextTriage(
	ctx context.Context,
	req HITLRequest,
	rm domain.Room,
	hasRoom bool,
	policy *playbook.HITLAutoAnswerConfig,
) (gate.HITLTriageResult, bool) {
	parentCtx := h.buildParentContextForHITL(ctx, req, rm, hasRoom)
	if strings.TrimSpace(parentCtx) == "" {
		return gate.HITLTriageResult{
			Decision:   "ESCALATE_TO_HUMAN",
			RiskReason: "no parent context or shared context available",
		}, false
	}

	provider := ""
	if policy != nil {
		provider = policy.Provider
	}
	triageReq := gate.HITLTriageRequest{
		Title:         req.Title,
		Question:      req.QuestionMD,
		ImpactLevel:   normalizeImpactLevel(req.ImpactLevel),
		Options:       req.Options,
		ParentContext: parentCtx,
		Provider:      provider,
		Timeout:       25 * time.Second,
	}

	h.mu.Lock()
	fn := h.triageFn
	cfg := h.cfg
	runner := h.runner
	tracer := h.tracer
	h.mu.Unlock()

	var res gate.HITLTriageResult
	var err error
	if fn != nil {
		res, err = fn(ctx, triageReq)
	} else {
		res, err = gate.EvaluateHITLTriage(ctx, cfg, runner, triageReq)
	}

	if tracer != nil && req.RunID != "" {
		st := domain.SpanStatusOK
		errMsg := ""
		if err != nil {
			st = domain.SpanStatusError
			errMsg = err.Error()
		}
		tracer.RecordSpan(ctx, domain.TraceSpan{
			RunID:        req.RunID,
			RoomID:       req.RoomID,
			StageExecID:  req.StageExecID,
			SpanKind:     domain.SpanKindSystem1HITLTriage,
			Name:         "hitl_triage:" + firstNonEmpty(req.StageID, "ask"),
			ExecutorType: firstNonEmpty(res.Provider, "system1"),
			ModelName:    res.Model,
			Status:       st,
			DurationMs:   res.LatencyMs,
			InputTokens:  res.InputTokens,
			OutputTokens: res.OutputTokens,
			ErrorMessage: errMsg,
		}, nil)
	}

	if err != nil {
		return gate.HITLTriageResult{
			Decision:   "ESCALATE_TO_HUMAN",
			RiskReason: "system1 triage unavailable: " + err.Error(),
		}, false
	}

	threshold := policy.EffectiveThreshold()
	if res.Decision != "AUTO_ANSWER" {
		if res.RiskReason == "" {
			res.RiskReason = "system1 triage escalated to human"
		}
		return res, false
	}
	if res.Confidence < threshold {
		if res.RiskReason == "" {
			res.RiskReason = fmt.Sprintf("confidence %.2f below %.2f threshold", res.Confidence, threshold)
		}
		return res, false
	}
	if !isValidEvidenceQuote(res.EvidenceQuote) {
		res.RiskReason = "missing verifiable evidence_quote"
		return res, false
	}
	if strings.TrimSpace(res.Answer) == "" {
		res.RiskReason = "empty answer returned by system1 triage"
		return res, false
	}
	return res, true
}

func (h *HITLCoordinator) resolveHITLPolicy(rm domain.Room, hasRoom bool) *playbook.HITLAutoAnswerConfig {
	h.mu.Lock()
	getPB := h.getPlaybook
	h.mu.Unlock()
	if hasRoom && getPB != nil && rm.PlaybookID != "" {
		if pb, ok := getPB(rm.PlaybookID); ok && pb.HITL != nil {
			return pb.HITL
		}
	}
	return &playbook.HITLAutoAnswerConfig{}
}

func (h *HITLCoordinator) buildParentContextForHITL(ctx context.Context, req HITLRequest, rm domain.Room, hasRoom bool) string {
	var sections []string
	workDir := ""
	if hasRoom {
		workDir = firstNonEmpty(rm.WorktreePath, rm.RepoPath)
	}

	if h.store != nil {
		if sc, err := h.store.GetLatestSharedContext(ctx, req.RoomID); err == nil && sc != nil {
			raw := firstNonEmpty(sc.RenderedMD, sc.Summary)
			if raw != "" {
				sections = append(sections, "### SHARED_CONTEXT.md\n"+numberLines("SHARED_CONTEXT.md", raw, 120))
			}
		}
		if msgs, err := h.store.ListMessages(ctx, req.RoomID); err == nil && len(msgs) > 0 {
			var lines []string
			for i, m := range msgs {
				if m.MessageKind == domain.MsgKindHuman || m.MessageKind == domain.MsgKindSteer {
					lines = append(lines, fmt.Sprintf("room_messages:L%d - [%s] %s", i+1, firstNonEmpty(m.AuthorBadge, m.MessageKind), strings.TrimSpace(m.SummaryMD)))
				}
			}
			if len(lines) > 12 {
				lines = lines[len(lines)-12:]
			}
			if len(lines) > 0 {
				sections = append(sections, "### Recent Owner Messages & Steers\n"+strings.Join(lines, "\n"))
			}
		}
		if decs, err := h.store.ListHitlDecisions(ctx, req.RoomID); err == nil && len(decs) > 0 {
			var lines []string
			for i, d := range decs {
				lines = append(lines, fmt.Sprintf("hitl_decisions:L%d - %s %s %s", i+1, d.DecisionKind, d.ChosenOption, d.Note))
			}
			if len(lines) > 10 {
				lines = lines[len(lines)-10:]
			}
			sections = append(sections, "### Previous Human Decisions\n"+strings.Join(lines, "\n"))
		}
	}

	if workDir != "" {
		contractPath := filepath.Join(workDir, ".agents", "rules", "ao-pod-contract.md")
		if raw, err := os.ReadFile(contractPath); err == nil && len(raw) > 0 {
			sections = append(sections, "### ao-pod-contract.md\n"+numberLines("ao-pod-contract.md", string(raw), 80))
		}
	}

	h.mu.Lock()
	cfg := h.cfg
	h.mu.Unlock()
	if hasRoom && rm.ExternalConvID != "" && cfg != nil && cfg.AgyBrainDir != "" {
		if tCtx := readParentTranscriptTail(cfg.AgyBrainDir, rm.ExternalConvID, 20); tCtx != "" {
			sections = append(sections, "### Parent Transcript\n"+tCtx)
		}
	}

	if workDir != "" && len(req.ContextFiles) > 0 {
		if absRoot, err := filepath.Abs(workDir); err == nil {
			for _, rel := range req.ContextFiles {
				cleanRel := filepath.Clean(strings.TrimSpace(rel))
				if cleanRel == "" || cleanRel == "." || isSensitiveContextPath(cleanRel) {
					continue
				}
				candidate := cleanRel
				if !filepath.IsAbs(candidate) {
					candidate = filepath.Join(absRoot, cleanRel)
				}
				absFile, err := filepath.Abs(candidate)
				if err != nil || !strings.HasPrefix(absFile, absRoot+string(filepath.Separator)) {
					continue
				}
				if raw, rerr := os.ReadFile(absFile); rerr == nil && len(raw) > 0 {
					dispRel, _ := filepath.Rel(absRoot, absFile)
					dispRel = filepath.ToSlash(dispRel)
					sections = append(sections, fmt.Sprintf("### %s\n%s", dispRel, numberLines(dispRel, string(raw), 80)))
				}
			}
		}
	}

	return strings.Join(sections, "\n\n")
}

func (h *HITLCoordinator) waitLoop(ctx context.Context, cp domain.HITLCheckpoint, ch chan domain.HITLCheckpoint, dur time.Duration) HITLResult {
	timer := time.NewTimer(dur)
	defer timer.Stop()

	select {
	case resolved := <-ch:
		status := "approved"
		if resolved.Status == domain.HITLRejected {
			status = "rejected"
		}
		if h.store != nil && cp.RunID != "" {
			_ = h.store.UpdateRoomStatus(context.Background(), cp.RoomID, domain.RoomRunning)
		}
		return HITLResult{
			CheckpointID: cp.ID,
			Status:       status,
			Decision:     resolved.Decision,
			Answer:       firstNonEmpty(resolved.Note, resolved.Decision),
			Note:         resolved.Note,
			Message:      fmt.Sprintf("HITL checkpoint resolved inline: %s (%s)", resolved.Decision, resolved.Note),
		}
	case <-timer.C:
		if h.store != nil && cp.RunID != "" {
			if run, err := h.store.GetRun(context.Background(), cp.RunID); err == nil {
				cur := run.ResumeCursor
				cur.PausedAtHitlID = cp.ID
				cur.PausedConvID = cp.AgyConversationID
				_ = h.store.UpdateRunState(context.Background(), run.ID, domain.RunWaitingHITL, run.CurrentStageID, cur, false)
				h.mu.Lock()
				notify := h.onNotifyRun
				h.mu.Unlock()
				if notify != nil {
					notify()
				}
			}
		}
		return HITLResult{
			CheckpointID: cp.ID,
			Status:       "suspended_waiting_hitl",
			Message:      fmt.Sprintf("Human did not respond within %s. Session paused at WAITING_HITL (checkpoint %s); exit cleanly so ao can wake `agy --resume %s` on approval.", dur, cp.ID, cp.AgyConversationID),
		}
	case <-ctx.Done():
		return HITLResult{
			CheckpointID: cp.ID,
			Status:       "suspended_waiting_hitl",
			Message:      "Wait cancelled; checkpoint remains WAITING_HITL.",
		}
	}
}

// Resolve marks a checkpoint resolved and either wakes an inline waiter OR invokes onAutoResume (`agy --resume`).
func (h *HITLCoordinator) Resolve(ctx context.Context, checkpointID, decision, note string, rejected bool) (domain.HITLCheckpoint, error) {
	if h.store == nil {
		return domain.HITLCheckpoint{}, fmt.Errorf("store unavailable")
	}
	cp, err := h.store.GetHITLCheckpoint(ctx, checkpointID)
	if err != nil {
		return domain.HITLCheckpoint{}, fmt.Errorf("get hitl checkpoint %s: %w", checkpointID, err)
	}
	status := domain.HITLApproved
	if rejected {
		status = domain.HITLRejected
	}
	if err := h.store.ResolveHITLCheckpoint(ctx, checkpointID, status, decision, note); err != nil {
		return domain.HITLCheckpoint{}, err
	}
	cp.Status = status
	cp.Decision = decision
	cp.Note = note

	answerTxt := strings.TrimSpace(decision)
	if strings.TrimSpace(note) != "" {
		answerTxt = answerTxt + ": " + strings.TrimSpace(note)
	}
	_ = h.store.UpdateHITLResolutionAnswerByCheckpoint(ctx, checkpointID, answerTxt)

	_ = h.store.AddHitlDecision(ctx, &domain.HitlDecision{
		RoomID:       cp.RoomID,
		DecisionKind: status,
		ChosenOption: decision,
		Note:         note,
	})
	if h.emitEvent != nil {
		h.emitEvent(domain.SSEEvent{Type: "hitl.resolved", RoomID: cp.RoomID, Payload: cp})
	}

	h.mu.Lock()
	ch := h.waiters[checkpointID]
	resumeFn := h.onAutoResume
	h.mu.Unlock()

	if ch != nil {
		select {
		case ch <- cp:
			return cp, nil
		default:
		}
	}

	// Suspend-and-Resume branch: trigger `agy --resume` asynchronously when checkpoint belonged to an exited session
	if resumeFn != nil {
		go resumeFn(context.Background(), cp)
	}
	return cp, nil
}

// OverrideResolution lets the user override an auto-answered HITL resolution, steer live stdin, and optionally pause the run.
func (h *HITLCoordinator) OverrideResolution(ctx context.Context, roomID, resolutionID, note string, pause bool) (domain.HITLResolution, *domain.HITLCheckpoint, error) {
	if h.store == nil {
		return domain.HITLResolution{}, nil, fmt.Errorf("store unavailable")
	}
	res, err := h.store.GetHITLResolution(ctx, resolutionID)
	if err != nil {
		return domain.HITLResolution{}, nil, fmt.Errorf("get hitl resolution %s: %w", resolutionID, err)
	}
	if res.RoomID != roomID {
		return domain.HITLResolution{}, nil, fmt.Errorf("hitl resolution %s does not belong to room %s", resolutionID, roomID)
	}
	cleanNote := strings.TrimSpace(note)
	if err := h.store.MarkHITLResolutionOverridden(ctx, resolutionID, cleanNote); err != nil {
		return domain.HITLResolution{}, nil, err
	}
	updated, err := h.store.GetHITLResolution(ctx, resolutionID)
	if err != nil {
		updated = res
		updated.OverriddenByHuman = true
		if cleanNote != "" {
			updated.Answer = cleanNote
		}
	}

	h.mu.Lock()
	steerFn := h.onSteer
	pauseFn := h.onPauseRun
	reg := h.registry
	h.mu.Unlock()

	steerText := fmt.Sprintf("[HUMAN OVERRIDE for HITL %s (%s)]: %s", updated.ID, summarizeSingleLine(updated.Question, 60), firstNonEmpty(cleanNote, "Paused by human operator for correction"))
	if steerFn != nil {
		_, _ = steerFn(ctx, roomID, steerText)
	} else if reg != nil {
		_ = reg.SendSteerToRoom(roomID, steerText)
	}

	_ = h.store.AddHitlDecision(ctx, &domain.HitlDecision{
		RoomID:       roomID,
		DecisionKind: "OVERRIDE_AUTO_ANSWER",
		ChosenOption: updated.ID,
		Note:         cleanNote,
	})

	msg := &domain.RoomMessage{
		RoomID:      roomID,
		RunID:       updated.RunID,
		MessageKind: domain.MsgKindHITL,
		ActorID:     "act_human_owner",
		AuthorBadge: "Human Override",
		SummaryMD:   fmt.Sprintf("Overrode auto-answer `%s`: %s", updated.ID, firstNonEmpty(cleanNote, "Paused for manual correction")),
		CreatedVia:  "ui",
	}
	_ = h.store.AddMessage(ctx, msg)
	if h.emitEvent != nil {
		h.emitEvent(domain.SSEEvent{Type: "room.message", RoomID: roomID, Payload: msg})
		h.emitEvent(domain.SSEEvent{Type: "hitl.overridden", RoomID: roomID, Payload: updated})
	}

	var cpPtr *domain.HITLCheckpoint
	if pause {
		cp := domain.HITLCheckpoint{
			ID:         domain.NewID("hitl"),
			RoomID:     roomID,
			RunID:      updated.RunID,
			Title:      "Human Override: " + summarizeSingleLine(updated.Question, 60),
			QuestionMD: fmt.Sprintf("Previous auto-answer (`%s`, conf=%.2f): %s\n\nHuman override note: %s", updated.Answer, updated.Confidence, updated.Question, firstNonEmpty(cleanNote, "(awaiting updated instruction)")),
			Options:    []string{"Resume with Note", "Reject"},
			Status:     domain.HITLWaiting,
		}
		if err := h.store.CreateHITLCheckpoint(ctx, &cp); err == nil {
			cpPtr = &cp
			_ = h.store.UpdateRoomStatus(ctx, roomID, domain.RoomWaitingHITL)
			if pauseFn != nil && updated.RunID != "" {
				pauseFn(ctx, roomID, updated.RunID, cp.ID)
			}
			if h.emitEvent != nil {
				h.emitEvent(domain.SSEEvent{Type: "hitl.requested", RoomID: roomID, Payload: cp})
				h.emitEvent(domain.SSEEvent{Type: "room.status", RoomID: roomID, Payload: map[string]string{"status": domain.RoomWaitingHITL}})
			}
		}
	}
	return updated, cpPtr, nil
}

func normalizeImpactLevel(raw string) string {
	low := strings.ToLower(strings.TrimSpace(raw))
	if low == "" {
		return domain.ImpactMedium
	}
	return low
}

func isValidEvidenceQuote(q string) bool {
	trimmed := strings.TrimSpace(q)
	if trimmed == "" {
		return false
	}
	switch strings.ToLower(trimmed) {
	case "none", "n/a", "na", "null", "unknown":
		return false
	}
	return true
}

func isSensitiveContextPath(p string) bool {
	base := strings.ToLower(filepath.Base(p))
	slash := strings.ToLower(filepath.ToSlash(p))
	return strings.HasPrefix(base, ".env") ||
		strings.HasSuffix(base, ".pem") ||
		strings.HasSuffix(base, ".key") ||
		strings.Contains(slash, "secret") ||
		strings.Contains(slash, "credential") ||
		strings.Contains(base, "id_rsa") ||
		strings.Contains(base, "id_ed25519")
}

func numberLines(label, content string, maxLines int) string {
	lines := strings.Split(strings.TrimSpace(content), "\n")
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		out = append(out, fmt.Sprintf("%s:L%d - %s", label, i+1, line))
	}
	return strings.Join(out, "\n")
}

func readParentTranscriptTail(brainDir, convID string, maxEntries int) string {
	p := filepath.Join(brainDir, convID, ".system_generated", "logs", "transcript.jsonl")
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		raw := strings.TrimSpace(sc.Text())
		if raw == "" {
			continue
		}
		var step map[string]any
		if json.Unmarshal([]byte(raw), &step) != nil {
			continue
		}
		txt := firstNonEmpty(
			strField(step, "summary"),
			strField(step, "content"),
			strField(step, "text"),
			strField(step, "user_message"),
		)
		if txt != "" {
			lines = append(lines, fmt.Sprintf("parent_transcript.jsonl:L%d - [%s] %s", lineNo, firstNonEmpty(strField(step, "type"), "step"), summarizeSingleLine(txt, 240)))
		}
	}
	if maxEntries > 0 && len(lines) > maxEntries {
		lines = lines[len(lines)-maxEntries:]
	}
	return strings.Join(lines, "\n")
}

func strField(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return strings.TrimSpace(v)
}

func summarizeSingleLine(s string, maxRunes int) string {
	one := strings.Join(strings.Fields(s), " ")
	if maxRunes > 0 && len(one) > maxRunes {
		return one[:maxRunes] + "..."
	}
	return one
}
