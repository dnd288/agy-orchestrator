package runtime

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/store"
)

type HITLRequest struct {
	RoomID            string
	RunID             string
	StageExecID       string
	PodTicketID       string
	AgyConversationID string
	Title             string
	QuestionMD        string
	Options           []string
	WaitSec           int
}

type HITLResult struct {
	CheckpointID string `json:"checkpointId"`
	Status       string `json:"status"` // approved | rejected | suspended_waiting_hitl
	Decision     string `json:"decision,omitempty"`
	Note         string `json:"note,omitempty"`
	Message      string `json:"message"`
}

// HITLCoordinator implements Hybrid Short-Wait (~45s) + Suspend & Auto-Resume via `agy --resume`.
type HITLCoordinator struct {
	store     *store.Store
	emitEvent func(domain.SSEEvent)

	mu      sync.Mutex
	waiters map[string]chan domain.HITLCheckpoint

	onAutoResume func(ctx context.Context, cp domain.HITLCheckpoint)
}

func NewHITLCoordinator(st *store.Store, emit func(domain.SSEEvent)) *HITLCoordinator {
	return &HITLCoordinator{
		store:     st,
		emitEvent: emit,
		waiters:   map[string]chan domain.HITLCheckpoint{},
	}
}

func (h *HITLCoordinator) SetAutoResumeHandler(fn func(ctx context.Context, cp domain.HITLCheckpoint)) {
	h.mu.Lock()
	h.onAutoResume = fn
	h.mu.Unlock()
}

func (h *HITLCoordinator) RequestHITL(ctx context.Context, req HITLRequest) (HITLResult, error) {
	if strings.TrimSpace(req.RoomID) == "" || strings.TrimSpace(req.Title) == "" {
		return HITLResult{}, fmt.Errorf("room_id and title are required for HITL")
	}
	waitSec := req.WaitSec
	if waitSec <= 0 {
		waitSec = 45
	}
	if waitSec > 55 {
		waitSec = 55 // Stay strictly under ~60s MCP client timeouts
	}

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
	if cp.Options == nil {
		cp.Options = []string{"Approve", "Reject"}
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
		_ = h.store.UpdateRoomStatus(ctx, req.RoomID, domain.RoomWaitingHITL)
		msg := &domain.RoomMessage{
			RoomID:      req.RoomID,
			RunID:       req.RunID,
			StageExecID: req.StageExecID,
			MessageKind: domain.MsgKindHITL,
			ActorID:     "act_sys_ao",
			AuthorBadge: "HITL Checkpoint",
			SummaryMD:   fmt.Sprintf("**HITL Requested:** %s\n\n%s", cp.Title, strings.TrimSpace(cp.QuestionMD)),
			CreatedVia:  "mcp",
		}
		_ = h.store.AddMessage(ctx, msg)
		if h.emitEvent != nil {
			h.emitEvent(domain.SSEEvent{Type: "room.message", RoomID: req.RoomID, Payload: msg})
			h.emitEvent(domain.SSEEvent{Type: "hitl.requested", RoomID: req.RoomID, Payload: cp})
			h.emitEvent(domain.SSEEvent{Type: "room.status", RoomID: req.RoomID, Payload: map[string]string{"status": domain.RoomWaitingHITL}})
		}
	}

	return h.waitLoop(ctx, cp, ch, time.Duration(waitSec)*time.Second), nil
}

// WaitDuration is exported cleanly for millisecond unit tests bypassing the 1s floor.
func (h *HITLCoordinator) RequestHITLWithDuration(ctx context.Context, req HITLRequest, waitDur time.Duration) (HITLResult, error) {
	if waitDur <= 0 {
		waitDur = 45 * time.Second
	}
	if waitDur > 55*time.Second {
		waitDur = 55 * time.Second
	}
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
			return HITLResult{}, err
		}
		_ = h.store.UpdateRoomStatus(ctx, req.RoomID, domain.RoomWaitingHITL)
		if h.emitEvent != nil {
			h.emitEvent(domain.SSEEvent{Type: "hitl.requested", RoomID: req.RoomID, Payload: cp})
		}
	}
	return h.waitLoop(ctx, cp, ch, waitDur), nil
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
