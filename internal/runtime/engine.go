package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"agy-orchestrator/internal/agy"
	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/debate"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/gate"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/store"
	"agy-orchestrator/internal/telemetry"
)

type EngineOpts struct {
	Store     *store.Store
	Config    *config.Config
	Playbooks map[string]playbook.Playbook
	Tracer    *telemetry.Tracer
	EmitEvent func(domain.SSEEvent)
}

type Engine struct {
	store        *store.Store
	cfg          *config.Config
	playbooks    map[string]playbook.Playbook
	pbMu         sync.RWMutex
	tracer       *telemetry.Tracer
	emitEventFn  func(domain.SSEEvent)
	workspaceMgr *agy.WorkspaceManager
	compiler     *agy.Compiler
	registry     *agy.SessionRegistry
	podRunner    *agy.PodRunner
	hitl         *HITLCoordinator
	pmCurator    *PMCurator

	runsMu        sync.Mutex
	activeRuns    map[string]context.CancelFunc // runID -> cancel
	batchMu       sync.Mutex
	activeBatches map[string]context.CancelFunc // batchID -> cancel
	batchSubs     map[string]chan struct{}       // batchID -> completion signal
	steerMu       sync.Mutex
	steers        map[string][]string // roomID -> pending steer notes
	watchMu       sync.Mutex
	watchTriggers map[string]chan struct{} // roomID:stageID -> trigger now

	cooldowns         *ModelCooldownRegistry
	transientBackoffs []time.Duration
}

func NewEngine(opts EngineOpts) *Engine {
	reg := agy.NewSessionRegistry()
	runner := agy.NewPodRunner(reg)
	e := &Engine{
		store:             opts.Store,
		cfg:               opts.Config,
		playbooks:         make(map[string]playbook.Playbook, len(opts.Playbooks)),
		tracer:            opts.Tracer,
		emitEventFn:       opts.EmitEvent,
		workspaceMgr:      agy.NewWorkspaceManager(opts.Config.DataDir),
		compiler:          agy.NewCompiler(),
		registry:          reg,
		podRunner:         runner,
		activeRuns:        map[string]context.CancelFunc{},
		activeBatches:     map[string]context.CancelFunc{},
		batchSubs:         map[string]chan struct{}{},
		steers:            map[string][]string{},
		watchTriggers:     map[string]chan struct{}{},
		cooldowns:         NewModelCooldownRegistry(),
		transientBackoffs: []time.Duration{10 * time.Second, 25 * time.Second},
	}
	for k, v := range opts.Playbooks {
		e.playbooks[k] = v
	}
	e.hitl = NewHITLCoordinator(opts.Store, e.emitEvent)
	e.hitl.Configure(opts.Config, runner, reg, opts.Tracer, e.GetPlaybook)
	e.pmCurator = NewPMCurator(opts.Store, opts.Config, runner, e.emitEvent)
	e.hitl.SetAutoResumeHandler(e.handleAutoResumeHITL)
	e.hitl.SetOverrideHooks(e.SteerRoom, e.pauseRunForOverride)
	e.hitl.SetRunNotifyHook(e.notifyRunFinished)
	return e
}

func (e *Engine) SetEventCallback(fn func(domain.SSEEvent)) {
	e.emitEventFn = fn
	if e.hitl != nil {
		e.hitl.emitEvent = fn
	}
	if e.pmCurator != nil {
		e.pmCurator.emitEvent = fn
	}
	if e.tracer != nil {
		e.tracer.SetEventSink(fn)
	}
}

func (e *Engine) emitEvent(ev domain.SSEEvent) {
	if e.emitEventFn != nil {
		e.emitEventFn(ev)
	}
}

func (e *Engine) UpdatePlaybooks(pbs map[string]playbook.Playbook) {
	e.pbMu.Lock()
	e.playbooks = make(map[string]playbook.Playbook, len(pbs))
	for k, v := range pbs {
		e.playbooks[k] = v
	}
	e.pbMu.Unlock()
}

func (e *Engine) GetPlaybook(id string) (playbook.Playbook, bool) {
	e.pbMu.RLock()
	defer e.pbMu.RUnlock()
	pb, ok := e.playbooks[id]
	return pb, ok
}

// GetPlaybookForRepo resolves a playbook repo-first (<repo>/.ao/playbooks/*.yaml and legacy <repo>/.ao/playbook.yaml)
// before falling back to the global/embedded catalog. This guarantees project playbooks work directly from the repo
// without copying them into ~/.ao/playbooks/ and avoids cross-repo ID collisions.
func (e *Engine) GetPlaybookForRepo(id, repoPath string) (playbook.Playbook, bool) {
	if strings.TrimSpace(repoPath) != "" {
		if projMap, err := playbook.LoadProjectPlaybooks(repoPath); err == nil {
			if pb, ok := projMap[id]; ok {
				return pb, true
			}
		}
	}
	return e.GetPlaybook(id)
}

func (e *Engine) SnapshotPlaybooks() []playbook.Playbook {
	e.pbMu.RLock()
	defer e.pbMu.RUnlock()
	out := make([]playbook.Playbook, 0, len(e.playbooks))
	for _, pb := range e.playbooks {
		out = append(out, pb)
	}
	return out
}

func (e *Engine) HITL() *HITLCoordinator       { return e.hitl }
func (e *Engine) PodRunner() *agy.PodRunner    { return e.podRunner }
func (e *Engine) Registry() *agy.SessionRegistry { return e.registry }
func (e *Engine) Tracer() *telemetry.Tracer               { return e.tracer }
func (e *Engine) WorkspaceMgr() *agy.WorkspaceManager     { return e.workspaceMgr }
func (e *Engine) Cooldowns() *ModelCooldownRegistry       { return e.cooldowns }
func (e *Engine) SetTransientBackoffs(d []time.Duration)  { e.transientBackoffs = d }

// SteerRoom pushes live guidance both immediately into active `agy` stdin (if running)
// AND into the durable steer queue returned by `ao.pollSteer()`.
func (e *Engine) SteerRoom(ctx context.Context, roomID, note string) (bool, error) {
	clean := strings.TrimSpace(note)
	if clean == "" {
		return false, fmt.Errorf("steer note cannot be empty")
	}
	e.steerMu.Lock()
	e.steers[roomID] = append(e.steers[roomID], clean)
	e.steerMu.Unlock()

	liveDelivered := e.registry.SendSteerToRoom(roomID, clean)
	if e.store != nil {
		msg := &domain.RoomMessage{
			RoomID:      roomID,
			MessageKind: domain.MsgKindSteer,
			ActorID:     "act_human_owner",
			AuthorBadge: "Live Steer",
			SummaryMD:   clean,
			CreatedVia:  "ui",
		}
		_ = e.store.AddMessage(ctx, msg)
		e.emitEvent(domain.SSEEvent{Type: "room.message", RoomID: roomID, Payload: msg})
	}
	return liveDelivered, nil
}

func (e *Engine) PollSteer(roomID string) []string {
	return e.drainSteers(roomID)
}

func (e *Engine) drainSteers(roomID string) []string {
	e.steerMu.Lock()
	defer e.steerMu.Unlock()
	out := e.steers[roomID]
	delete(e.steers, roomID)
	return out
}

// AttachExternalSession connects an active interactive `agy` conversation to an `ao` War-Room (2-way sync).
func (e *Engine) AttachExternalSession(ctx context.Context, roomID, playbookID, repoPath, title, convID string) (domain.Room, domain.Run, error) {
	if strings.TrimSpace(convID) != "" {
		if existing, err := e.store.GetRoomByExternalConvID(ctx, convID); err == nil {
			runs, _ := e.store.ListRuns(ctx, existing.ID)
			var run domain.Run
			if len(runs) > 0 {
				run = runs[len(runs)-1]
			}
			return existing, run, nil
		}
	}
	if strings.TrimSpace(roomID) != "" {
		rm, err := e.store.GetRoom(ctx, roomID)
		if err != nil {
			return domain.Room{}, domain.Run{}, err
		}
		if convID != "" {
			_ = e.store.UpdateRoomExternalConv(ctx, rm.ID, convID)
			rm.ExternalConvID = convID
		}
		latest, _ := e.store.GetLatestRunByRoom(ctx, rm.ID)
		return rm, latest, nil
	}

	if playbookID == "" {
		playbookID = "controlled-feature-factory"
	}
	if title == "" {
		title = "Live Agy Session"
	}
	wsMode := domain.WorkspaceProjectDir
	if strings.TrimSpace(repoPath) == "" {
		wsMode = domain.WorkspaceScratchRO
	}
	rm := domain.Room{
		PlaybookID:     playbookID,
		Title:          title,
		Status:         domain.RoomRunning,
		WorkspaceMode:  wsMode,
		RepoPath:       repoPath,
		ExternalConvID: convID,
	}
	if err := e.store.CreateRoom(ctx, &rm); err != nil {
		return domain.Room{}, domain.Run{}, err
	}
	run := domain.Run{
		RoomID:        rm.ID,
		TriggerKind:   domain.TriggerExternalSession,
		TriggerPrompt: title,
		Status:        domain.RunRunning,
	}
	if err := e.store.CreateRun(ctx, &run); err != nil {
		return domain.Room{}, domain.Run{}, err
	}
	e.postSystemMessage(ctx, rm.ID, run.ID, "", domain.MsgKindSystem, "2-Way Sync", fmt.Sprintf("Attached external `agy` conversation `%s` to War-Room.", firstNonEmpty(convID, "session")))
	return rm, run, nil
}

// handleAutoResumeHITL resumes either a paused stage-level Run OR wakes an exited `agy --resume <convId>` session.
func (e *Engine) handleAutoResumeHITL(ctx context.Context, cp domain.HITLCheckpoint) {
	if e.store == nil {
		return
	}
	_ = e.store.UpdateRoomStatus(ctx, cp.RoomID, domain.RoomRunning)
	if cp.AgyConversationID != "" {
		rm, err := e.store.GetRoom(ctx, cp.RoomID)
		if err != nil {
			return
		}
		workDir := firstNonEmpty(rm.WorktreePath, rm.RepoPath)
		resumePrompt := fmt.Sprintf("[AO HITL RESUME — Checkpoint %s]\nHuman Decision: %s\nNote: %s\nProceed strictly under your Pod Contract.", cp.ID, cp.Decision, cp.Note)
		res, execErr := e.podRunner.Execute(ctx, agy.PodExecRequest{
			RoomID:       rm.ID,
			RunID:        cp.RunID,
			AttemptID:    domain.NewID("att"),
			BinaryPath:   e.cfg.AgyBinary,
			BrainDir:     e.cfg.AgyBrainDir,
			WorkDir:      workDir,
			ResumeConvID: cp.AgyConversationID,
			Prompt:       resumePrompt,
			MCPURL:       e.mcpURL(),
			Timeout:      10 * time.Minute,
			PodTicket: domain.PodTicket{
				ID:     cp.PodTicketID,
				RoomID: cp.RoomID,
				RunID:  cp.RunID,
			},
			OnDelta: func(d string) {
				e.emitEvent(domain.SSEEvent{Type: "attempt.delta", RoomID: rm.ID, Payload: map[string]any{"podId": cp.PodTicketID, "delta": d}})
			},
		})
		_ = e.store.ResolveHITLCheckpoint(ctx, cp.ID, domain.HITLResumed, cp.Decision, cp.Note)
		msg := "Resumed session exited cleanly."
		if execErr != nil {
			msg = "Resume error: " + firstNonEmpty(res.ErrorMessage, execErr.Error())
		} else if strings.TrimSpace(res.RawOutput) != "" {
			msg = summarizeOutput(res.RawOutput, msg)
		}
		e.postSystemMessage(ctx, rm.ID, cp.RunID, cp.StageExecID, domain.MsgKindHITL, "Agy Auto-Resumed", msg)
		e.emitEvent(domain.SSEEvent{Type: "hitl.resumed", RoomID: rm.ID, Payload: map[string]any{"checkpointId": cp.ID, "convId": cp.AgyConversationID}})
	}

	if cp.RunID != "" {
		if run, err := e.store.GetRun(ctx, cp.RunID); err == nil && run.Status == domain.RunWaitingHITL {
			if cp.Status == domain.HITLRejected {
				_ = e.store.UpdateRunState(ctx, run.ID, domain.RunFailed, run.CurrentStageID, run.ResumeCursor, true)
				_ = e.store.UpdateRoomStatus(ctx, cp.RoomID, domain.RoomFailed)
				e.notifyRunFinished()
			} else {
				if strings.EqualFold(strings.TrimSpace(cp.Decision), "Skip & Continue") && run.ResumeCursor.WatchStageID != "" {
					run.ResumeCursor.CompletedNodes = append(run.ResumeCursor.CompletedNodes, run.ResumeCursor.WatchStageID)
					run.ResumeCursor.WatchStageID = ""
					_ = e.store.UpdateRunState(ctx, run.ID, run.Status, run.CurrentStageID, run.ResumeCursor, false)
				}
				_, _ = e.ResumeRun(ctx, cp.RoomID, run.ID, cp.Note)
				e.notifyRunFinished()
			}
		}
	}
}

func (e *Engine) pauseRunForOverride(ctx context.Context, roomID, runID, checkpointID string) {
	if e.store != nil && runID != "" {
		if run, err := e.store.GetRun(ctx, runID); err == nil && run.Status == domain.RunRunning {
			cur := run.ResumeCursor
			cur.PausedAtHitlID = checkpointID
			_ = e.store.UpdateRunState(ctx, runID, domain.RunWaitingHITL, run.CurrentStageID, cur, false)
			e.notifyRunFinished()
		}
	}
	e.runsMu.Lock()
	cancel := e.activeRuns[runID]
	e.runsMu.Unlock()
	if cancel != nil {
		cancel()
	}
	e.registry.CancelRoom(roomID)
}

func (e *Engine) StartRun(ctx context.Context, roomID, triggerKind, prompt string) (domain.Run, error) {
	rm, err := e.store.GetRoom(ctx, roomID)
	if err != nil {
		return domain.Run{}, fmt.Errorf("get room: %w", err)
	}
	pb, ok := e.GetPlaybookForRepo(rm.PlaybookID, rm.RepoPath)
	if !ok {
		return domain.Run{}, fmt.Errorf("playbook %q not loaded (checked %s/.ao/playbooks and global catalog)", rm.PlaybookID, rm.RepoPath)
	}
	if triggerKind == "" {
		triggerKind = domain.TriggerInitialDAG
	}
	run := domain.Run{
		RoomID:        roomID,
		TriggerKind:   triggerKind,
		TriggerPrompt: prompt,
		Status:        domain.RunRunning,
	}
	if err := e.store.CreateRun(ctx, &run); err != nil {
		return domain.Run{}, err
	}
	_ = e.store.UpdateRoomStatus(ctx, roomID, domain.RoomRunning)

	runCtx, cancel := context.WithCancel(context.Background())
	e.runsMu.Lock()
	e.activeRuns[run.ID] = cancel
	e.runsMu.Unlock()

	go func() {
		defer func() {
			e.runsMu.Lock()
			delete(e.activeRuns, run.ID)
			e.runsMu.Unlock()
			cancel()
			e.notifyRunFinished()
		}()
		e.executeDAG(runCtx, rm, pb, run, prompt)
	}()

	return run, nil
}

func (e *Engine) ResumeRun(ctx context.Context, roomID, runID, note string) (domain.Run, error) {
	rm, err := e.store.GetRoom(ctx, roomID)
	if err != nil {
		return domain.Run{}, err
	}
	run, err := e.store.GetRun(ctx, runID)
	if err != nil {
		return domain.Run{}, err
	}
	pb, ok := e.GetPlaybookForRepo(rm.PlaybookID, rm.RepoPath)
	if !ok {
		return domain.Run{}, fmt.Errorf("playbook %q not loaded", rm.PlaybookID)
	}
	run.Status = domain.RunRunning
	if note != "" {
		run.ResumeCursor.LastFeedback = note
	}
	_ = e.store.UpdateRunState(ctx, run.ID, domain.RunRunning, run.CurrentStageID, run.ResumeCursor, false)
	_ = e.store.UpdateRoomStatus(ctx, rm.ID, domain.RoomRunning)

	runCtx, cancel := context.WithCancel(context.Background())
	e.runsMu.Lock()
	e.activeRuns[run.ID] = cancel
	e.runsMu.Unlock()

	go func() {
		defer func() {
			e.runsMu.Lock()
			delete(e.activeRuns, run.ID)
			e.runsMu.Unlock()
			cancel()
			e.notifyRunFinished()
		}()
		e.executeDAG(runCtx, rm, pb, run, note)
	}()
	return run, nil
}

func (e *Engine) CancelRun(ctx context.Context, roomID, runID string) error {
	e.runsMu.Lock()
	cancel := e.activeRuns[runID]
	e.runsMu.Unlock()
	if cancel != nil {
		cancel()
	}
	e.registry.CancelRoom(roomID)
	if e.store != nil {
		if run, err := e.store.GetRun(ctx, runID); err == nil {
			_ = e.store.UpdateRunState(ctx, runID, domain.RunCancelled, run.CurrentStageID, run.ResumeCursor, true)
		}
		_ = e.store.UpdateRoomStatus(ctx, roomID, domain.RoomFailed)
		e.postSystemMessage(ctx, roomID, runID, "", domain.MsgKindSystem, "Run Cancelled", "Execution cancelled by operator.")
	}
	e.notifyRunFinished()
	return nil
}

type execState struct {
	mu         sync.RWMutex
	room       domain.Room
	playbook   playbook.Playbook
	runID      string
	cursor     domain.ResumeCursor
	artifacts  map[string]domain.Artifact
	completed  map[string]bool
	skipped    map[string]bool
	jumpCounts map[string]int
}

func newExecState(rm domain.Room, pb playbook.Playbook, run domain.Run, existing []domain.Artifact) *execState {
	st := &execState{
		room:       rm,
		playbook:   pb,
		runID:      run.ID,
		cursor:     run.ResumeCursor,
		artifacts:  map[string]domain.Artifact{},
		completed:  map[string]bool{},
		skipped:    map[string]bool{},
		jumpCounts: map[string]int{},
	}
	for _, a := range existing {
		st.artifacts[a.ArtifactKey] = a
	}
	for _, cid := range run.ResumeCursor.CompletedNodes {
		st.completed[cid] = true
	}
	return st
}

func (st *execState) getRoom() domain.Room { st.mu.RLock(); defer st.mu.RUnlock(); return st.room }
func (st *execState) setRoom(r domain.Room) { st.mu.Lock(); st.room = r; st.mu.Unlock() }
func (st *execState) isCompleted(id string) bool { st.mu.RLock(); defer st.mu.RUnlock(); return st.completed[id] || st.skipped[id] }
func (st *execState) markCompleted(id string) {
	st.mu.Lock()
	if !st.completed[id] {
		st.completed[id] = true
		st.cursor.CompletedNodes = append(st.cursor.CompletedNodes, id)
	}
	st.mu.Unlock()
}
func (st *execState) resetStageRange(stages []playbook.Stage, fromIdx, toIdx int) int {
	st.mu.Lock()
	defer st.mu.Unlock()
	if fromIdx < 0 {
		fromIdx = 0
	}
	if toIdx >= len(stages) {
		toIdx = len(stages) - 1
	}
	resetCount := 0
	for k := fromIdx; k <= toIdx; k++ {
		id := stages[k].ID
		if st.completed[id] || st.skipped[id] {
			delete(st.completed, id)
			delete(st.skipped, id)
			resetCount++
		}
	}
	rebuilt := make([]string, 0, len(st.cursor.CompletedNodes))
	for _, cid := range st.cursor.CompletedNodes {
		if st.completed[cid] {
			rebuilt = append(rebuilt, cid)
		}
	}
	st.cursor.CompletedNodes = rebuilt
	return resetCount
}

func (st *execState) markSkipped(id string) {
	st.mu.Lock()
	st.skipped[id] = true
	st.mu.Unlock()
}

func stageIndexByID(stages []playbook.Stage, id string) int {
	for i := range stages {
		if stages[i].ID == id {
			return i
		}
	}
	return -1
}

func (st *execState) setArtifact(a domain.Artifact) { st.mu.Lock(); st.artifacts[a.ArtifactKey] = a; st.mu.Unlock() }
func (st *execState) artifactsSnapshot() map[string]domain.Artifact {
	st.mu.RLock()
	defer st.mu.RUnlock()
	cp := make(map[string]domain.Artifact, len(st.artifacts))
	for k, v := range st.artifacts {
		cp[k] = v
	}
	return cp
}

func (e *Engine) executeDAG(ctx context.Context, rm domain.Room, pb playbook.Playbook, run domain.Run, promptNote string) {
	runStarted := time.Now()
	existingArts, _ := e.store.ListArtifacts(ctx, rm.ID)
	st := newExecState(rm, pb, run, existingArts)
	_, _ = e.pmCurator.Curate(ctx, rm, pb, run.ID, "intake", firstNonEmpty(promptNote, rm.Title), false)

	// Sequential-topological pass: pick stages whose dependencies are satisfied until done or paused
	for {
		if ctx.Err() != nil {
			if curRun, rerr := e.store.GetRun(context.Background(), run.ID); rerr == nil && curRun.Status == domain.RunWaitingHITL {
				return
			}
			_ = e.store.UpdateRunState(context.Background(), run.ID, domain.RunCancelled, "", st.cursor, true)
			return
		}
		var nextStage *playbook.Stage
		for i := range pb.Stages {
			cand := &pb.Stages[i]
			if st.isCompleted(cand.ID) {
				continue
			}
			depsOK := true
			for _, dep := range cand.DependsOn {
				if !st.isCompleted(dep) {
					depsOK = false
					break
				}
			}
			if depsOK {
				nextStage = cand
				break
			}
		}
		if nextStage == nil {
			looped := false
			for i := len(pb.Stages) - 1; i >= 0; i-- {
				ws := pb.Stages[i]
				if ws.Kind == "watch" && ws.Watch != nil && strings.EqualFold(ws.Watch.Mode, "loop") && st.completed[ws.ID] && !st.skipped[ws.ID] {
					capLoops := ws.MaxLoops
					if capLoops <= 0 {
						capLoops = 5
					}
					jumpKey := ws.ID + ":watch_loop"
					st.mu.Lock()
					used := st.jumpCounts[jumpKey]
					canLoop := used < capLoops
					if canLoop {
						used++
						st.jumpCounts[jumpKey] = used
						st.cursor.OuterLoop = used
					}
					st.mu.Unlock()
					if canLoop {
						st.resetStageRange(pb.Stages, i, len(pb.Stages)-1)
						e.postSystemMessage(ctx, rm.ID, run.ID, "", domain.MsgKindWatch, "Watch Loop",
							fmt.Sprintf("Watch stage `%s` loop iteration %d/%d: resuming poll for next event batch.", ws.ID, used, capLoops))
						looped = true
						break
					}
				}
			}
			if looped {
				continue
			}
			break
		}

		stageExec := &domain.StageExecution{
			ID:        domain.NewID("stx"),
			RunID:     run.ID,
			RoomID:    rm.ID,
			StageID:   nextStage.ID,
			StageKind: nextStage.Kind,
			RoleID:    nextStage.Role,
			Status:    domain.StageRunning,
		}
		_ = e.store.CreateStageExecution(ctx, stageExec)
		_ = e.store.UpdateRunState(ctx, run.ID, domain.RunRunning, nextStage.ID, st.cursor, false)
		e.emitEvent(domain.SSEEvent{Type: "stage.started", RoomID: rm.ID, Payload: stageExec})

		status, jumpStage, err := e.runStage(ctx, st, *nextStage, stageExec.ID)
		if err != nil {
			if curRun, rerr := e.store.GetRun(context.Background(), run.ID); rerr == nil && curRun.Status == domain.RunWaitingHITL {
				_ = e.store.FinishStageExecution(context.Background(), stageExec.ID, domain.StageWaitingHITL, "", nil, nil)
				return
			}
			_ = e.store.FinishStageExecution(ctx, stageExec.ID, domain.StageFailed, "", nil, nil)
			_ = e.store.UpdateRunState(context.Background(), run.ID, domain.RunFailed, nextStage.ID, st.cursor, true)
			_ = e.store.UpdateRoomStatus(context.Background(), rm.ID, domain.RoomFailed)
			e.postSystemMessage(ctx, rm.ID, run.ID, stageExec.ID, domain.MsgKindSystem, "Stage Failed", fmt.Sprintf("Stage `%s` failed: %v", nextStage.ID, err))
			e.emitEvent(domain.SSEEvent{Type: "run.failed", RoomID: rm.ID, Payload: map[string]any{"runId": run.ID, "error": err.Error()}})
			return
		}

		if status == domain.StageWaitingHITL {
			if nextStage.Kind == "watch" {
				_ = e.store.FinishStageExecution(ctx, stageExec.ID, domain.StageWaitingHITL, "", nil, nil)
				st.cursor.WatchStageID = nextStage.ID
			} else {
				_ = e.store.FinishStageExecution(ctx, stageExec.ID, domain.StageSucceeded, "", nil, nil)
				st.markCompleted(nextStage.ID)
			}
			_ = e.store.UpdateRunState(ctx, run.ID, domain.RunWaitingHITL, nextStage.ID, st.cursor, false)
			_ = e.store.UpdateRoomStatus(ctx, rm.ID, domain.RoomWaitingHITL)
			e.emitEvent(domain.SSEEvent{Type: "run.waiting_hitl", RoomID: rm.ID, Payload: map[string]any{"runId": run.ID, "stageId": nextStage.ID}})
			e.notifyRunFinished()
			return
		}

		if status == domain.StageSkipped {
			_ = e.store.FinishStageExecution(ctx, stageExec.ID, domain.StageSkipped, "", nil, nil)
			st.markSkipped(nextStage.ID)
			e.emitEvent(domain.SSEEvent{Type: "stage.finished", RoomID: rm.ID, Payload: stageExec})
			continue
		}

		_ = e.store.FinishStageExecution(ctx, stageExec.ID, domain.StageSucceeded, "", nil, nil)
		st.markCompleted(nextStage.ID)
		e.emitEvent(domain.SSEEvent{Type: "stage.finished", RoomID: rm.ID, Payload: stageExec})

		if jumpStage != "" {
			curIdx := stageIndexByID(pb.Stages, nextStage.ID)
			targetIdx := stageIndexByID(pb.Stages, jumpStage)
			if targetIdx >= 0 && curIdx >= 0 && targetIdx <= curIdx {
				capLoops := nextStage.MaxLoops
				if capLoops <= 0 {
					capLoops = 5
				}
				jumpKey := nextStage.ID + "->" + jumpStage
				st.mu.Lock()
				used := st.jumpCounts[jumpKey]
				didJump := false
				if used < capLoops {
					used++
					st.jumpCounts[jumpKey] = used
					st.cursor.OuterLoop = used
					didJump = true
				}
				st.mu.Unlock()
				if didJump {
					resetCnt := st.resetStageRange(pb.Stages, targetIdx, curIdx)
					e.postSystemMessage(ctx, rm.ID, run.ID, stageExec.ID, domain.MsgKindSystem, "Autonomous Loop",
						fmt.Sprintf("Autonomous loop iteration %d/%d: jumping back from `%s` to `%s` (reset %d stage(s)).", used, capLoops, nextStage.ID, jumpStage, resetCnt))
				} else {
					e.postSystemMessage(ctx, rm.ID, run.ID, stageExec.ID, domain.MsgKindSystem, "Loop Cap Reached",
						fmt.Sprintf("Autonomous loop cap reached (%d/%d) at `%s`; proceeding to finalization.", capLoops, capLoops, nextStage.ID))
				}
			} else if targetIdx > curIdx+1 && curIdx >= 0 {
				for k := curIdx + 1; k < targetIdx; k++ {
					st.markSkipped(pb.Stages[k].ID)
				}
			}
		}
	}

	_ = e.store.UpdateRunState(ctx, run.ID, domain.RunCompleted, "", st.cursor, true)
	_ = e.store.UpdateRoomStatus(ctx, rm.ID, domain.RoomApproved)
	e.tracer.RecordSpan(ctx, domain.TraceSpan{
		RunID:      run.ID,
		RoomID:     rm.ID,
		SpanKind:   domain.SpanKindRun,
		Name:       "run:" + pb.ID,
		Status:     domain.SpanStatusOK,
		StartedAt:  runStarted.UTC().Format(time.RFC3339Nano),
		EndedAt:    time.Now().UTC().Format(time.RFC3339Nano),
		DurationMs: time.Since(runStarted).Milliseconds(),
	}, nil)
	e.emitEvent(domain.SSEEvent{Type: "run.completed", RoomID: rm.ID, Payload: map[string]any{"runId": run.ID}})
}

func (e *Engine) runStage(ctx context.Context, st *execState, stage playbook.Stage, stageExecID string) (string, string, error) {
	rm := st.getRoom()
	pb := st.playbook

	if expr := strings.TrimSpace(stage.When); expr != "" {
		ok, err := gate.EvaluateExpr(expr, buildStageWhenEnv(rm, st.artifactsSnapshot()))
		if err != nil {
			return domain.StageFailed, "", fmt.Errorf("evaluate stage %q when %q: %w", stage.ID, expr, err)
		}
		if !ok {
			e.postSystemMessage(ctx, rm.ID, st.runID, stageExecID, domain.MsgKindSystem, "Stage Skipped",
				fmt.Sprintf("Skipped stage `%s` (`when: %s` evaluated to false).", stage.ID, expr))
			return domain.StageSkipped, "", nil
		}
	}

	switch stage.Kind {
	case "pod":
		_, err := e.executePodStage(ctx, st, stage, stageExecID, stage.Role, "", "", pb.Roles[stage.Role].ReadOnly)
		return domain.StageSucceeded, "", err

	case "supervisor":
		err := e.executeSupervisorStage(ctx, st, stage, stageExecID)
		return domain.StageSucceeded, "", err

	case "watch":
		return e.executeWatchStage(ctx, st, stage, stageExecID)

	case "command_gate":
		if rm.WorktreePath == "" && rm.WorkspaceMode == domain.WorkspaceGitWorktree {
			prep, perr := e.workspaceMgr.Prepare(ctx, rm, domain.NewID("cg"), nil)
			if perr != nil {
				return domain.StageFailed, "", fmt.Errorf("prepare command_gate workspace: %w", perr)
			}
			if prep.WorktreePath != "" {
				rm.WorktreePath = prep.WorktreePath
				rm.BranchName = prep.BranchName
				rm.IsolatedGitMeta = prep.IsolatedGitMeta
				st.setRoom(rm)
				_ = e.store.UpdateRoomWorktree(ctx, rm.ID, rm.BranchName, rm.WorktreePath, rm.IsolatedGitMeta)
			}
		}
		cwd := firstNonEmpty(rm.WorktreePath, rm.RepoPath)
		to := time.Duration(stage.TimeoutSec) * time.Second
		if to <= 0 {
			to = 120 * time.Second
		}
		cmdText := RenderPromptTemplate(stage.Cmd, rm, st.artifactsSnapshot(), "", "")
		cmdRes := gate.NewCommandGateRunner().Run(ctx, cmdText, cwd, to, nil)
		gStatus := domain.SpanStatusOK
		jump := stage.OnPass
		if cmdRes.ExitCode != 0 {
			gStatus = domain.SpanStatusError
			jump = stage.OnFail
		}
		e.tracer.RecordSpan(ctx, domain.TraceSpan{
			RunID: st.runID, RoomID: rm.ID, StageExecID: stageExecID,
			SpanKind: domain.SpanKindSystem0Gate, Name: "cmd_gate:" + stage.ID,
			Status: gStatus, DurationMs: cmdRes.DurationMs,
		}, nil)
		e.postSystemMessage(ctx, rm.ID, st.runID, stageExecID, domain.MsgKindGateResult, "System 0 Gate",
			fmt.Sprintf("Command `%s` exited `%d` (%dms).\n```\n%s\n```", cmdText, cmdRes.ExitCode, cmdRes.DurationMs, cmdRes.StdoutTail))
		if cmdRes.ExitCode != 0 && stage.OnFail == "" {
			return domain.StageFailed, "", fmt.Errorf("command_gate %q exited %d: %s", cmdText, cmdRes.ExitCode, cmdRes.StderrTail)
		}
		return domain.StageSucceeded, jump, nil

	case "decision_gate":
		var sb strings.Builder
		sb.WriteString("Room Goal: " + rm.Title + "\n\n")
		arts := st.artifactsSnapshot()
		for _, k := range stage.StateFrom {
			if a, ok := arts[k]; ok {
				sb.WriteString(fmt.Sprintf("## Artifact `%s` (v%d)\n%s\n\n", k, a.Version, summarizeOutput(a.ContentMD, "")))
			}
		}
		eval := gate.ResolveDecisionEvaluator(e.cfg, e.podRunner, stage.Provider)
		resp, err := eval.Evaluate(ctx, gate.EvalRequest{
			State:            sb.String(),
			Questions:        stage.Questions,
			Routes:           stage.Routes,
			AllowLongContext: stage.AllowLongContext,
		})
		if err != nil {
			return domain.StageFailed, "", err
		}
		_ = e.store.InsertDecisionGateLog(ctx, &domain.DecisionGateLog{
			StageExecID: stageExecID, RoomID: rm.ID, Provider: resp.Provider, StateHash: resp.StateHash,
			StateTokensEst: resp.StateTokensEst, LongContextUsed: resp.LongContextUsed,
			QuestionsJSON: resp.QuestionsJSON, AnswersJSON: resp.AnswersJSON,
			ChosenRoute: resp.ChosenRoute, MinConfidence: resp.MinConfidence, LatencyMs: resp.LatencyMs,
			InputTokens: resp.InputTokens, CostUSD: resp.CostUSD,
		})
		e.tracer.RecordSpan(ctx, domain.TraceSpan{
			RunID: st.runID, RoomID: rm.ID, StageExecID: stageExecID,
			SpanKind: domain.SpanKindSystem1Router, Name: "decision_gate:" + stage.ID,
			ModelName: resp.Model, Status: domain.SpanStatusOK, DurationMs: resp.LatencyMs,
		}, nil)
		e.postSystemMessage(ctx, rm.ID, st.runID, stageExecID, domain.MsgKindGateResult, "System 1 Route",
			fmt.Sprintf("Provider `%s` chose route **`%s`** (minConf=%.2f, %dms).", resp.Provider, resp.ChosenRoute, resp.MinConfidence, resp.LatencyMs))
		return domain.StageSucceeded, resp.ChosenRoute, nil

	case "review_loop":
		return domain.StageSucceeded, "", e.executeReviewLoop(ctx, st, stage, stageExecID)

	case "loop_group":
		maxLoops := stage.MaxLoops
		if maxLoops <= 0 {
			maxLoops = 3
		}
		for iter := 1; iter <= maxLoops; iter++ {
			for _, sub := range stage.Stages {
				subStatus, _, subErr := e.runStage(ctx, st, sub, stageExecID)
				if subErr != nil {
					return domain.StageFailed, "", subErr
				}
				if subStatus == domain.StageWaitingHITL {
					return domain.StageWaitingHITL, "", nil
				}
			}
		}
		return domain.StageSucceeded, "", nil

	case "hitl_gate":
		title := firstNonEmpty(stage.Title, stage.ID)
		qMD := fmt.Sprintf("Stage `%s` awaiting human approval.", title)
		if len(stage.RequiresExplicitApprovalFor) > 0 {
			qMD += "\n\nActions requiring approval: `" + strings.Join(stage.RequiresExplicitApprovalFor, "`, `") + "`"
		}
		cp := domain.HITLCheckpoint{
			ID:          domain.NewID("hitl"),
			RoomID:      rm.ID,
			RunID:       st.runID,
			StageExecID: stageExecID,
			Title:       title,
			QuestionMD:  qMD,
			Options:     []string{"Approve", "Reject"},
			Status:      domain.HITLWaiting,
		}
		_ = e.store.CreateHITLCheckpoint(ctx, &cp)
		e.emitEvent(domain.SSEEvent{Type: "hitl.requested", RoomID: rm.ID, Payload: cp})
		e.postSystemMessage(ctx, rm.ID, st.runID, stageExecID, domain.MsgKindHITL, "Approval Required",
			fmt.Sprintf("Stage `%s` awaiting human approval (`POST /api/rooms/%s/decisions` or `/approve`).", title, rm.ID))
		return domain.StageWaitingHITL, "", nil
	}
	return domain.StageSucceeded, "", nil
}

func (e *Engine) executeReviewLoop(ctx context.Context, st *execState, stage playbook.Stage, stageExecID string) error {
	rm := st.getRoom()
	pb := st.playbook
	maxLoops := stage.MaxLoops
	if maxLoops <= 0 {
		maxLoops = 2
	}

	// Honor playbook-configured guardrails on review_loop instead of hardcoding 360s/480s.
	revTimeout := 600
	revRetries := 1
	fixTimeout := 900
	fixSubagentPolicy := ""
	var fixAllowed, fixProtected []string
	if stage.Pod != nil {
		if stage.Pod.Guardrails.TimeoutSec > 0 {
			revTimeout = stage.Pod.Guardrails.TimeoutSec
			if stage.Pod.Guardrails.TimeoutSec > fixTimeout {
				fixTimeout = stage.Pod.Guardrails.TimeoutSec
			}
		}
		if stage.Pod.MaxRetries > 0 {
			revRetries = stage.Pod.MaxRetries
		}
		fixAllowed = append(fixAllowed, stage.Pod.Guardrails.AllowedPaths...)
		fixProtected = append(fixProtected, stage.Pod.Guardrails.ProtectedPaths...)
		fixSubagentPolicy = stage.Pod.Guardrails.SubagentPolicy
	}
	// Inherit author stage scope/protected paths when review_loop didn't override them.
	if len(fixAllowed) == 0 && len(fixProtected) == 0 {
		for _, s := range pb.Stages {
			if s.Pod != nil && (s.ProducesArtifact == stage.TargetArtifact || s.Role == stage.AuthorRole) {
				fixAllowed = append(fixAllowed, s.Pod.Guardrails.AllowedPaths...)
				fixProtected = append(fixProtected, s.Pod.Guardrails.ProtectedPaths...)
				if fixSubagentPolicy == "" {
					fixSubagentPolicy = s.Pod.Guardrails.SubagentPolicy
				}
				break
			}
		}
	}
	if len(fixProtected) == 0 {
		fixProtected = []string{".env*", "*.pem", "*.key", "secrets*"}
	}

	for loop := 1; loop <= maxLoops; loop++ {
		arts := st.artifactsSnapshot()
		targetArt := arts[stage.TargetArtifact]
		revPrompt := fmt.Sprintf("Audit artifact `%s` (v%d) in isolated read-only mode.\nReport blocking issues via `ao_execute(scope=\"pod\", ...)` calling `ao.addFinding(...)` with severities `MUST_FIX` or `HALLUCINATION`, or respond cleanly that checks pass.\n\n## Artifact Under Review\n%s",
			stage.TargetArtifact, targetArt.Version, summarizeOutput(targetArt.ContentMD, "(no artifact text)"))

		revStage := playbook.Stage{
			ID:     fmt.Sprintf("%s_rev_%d", stage.ID, loop),
			Kind:   "pod",
			Title:  fmt.Sprintf("Isolated Cross-Model Review (loop %d/%d)", loop, maxLoops),
			Role:   stage.ReviewerRole,
			Prompt: revPrompt,
			Pod: &playbook.PodConfig{
				Mode:       domain.PodModeSingle,
				Workspace:  domain.AgyWorkspaceInherit,
				MaxRetries: revRetries,
				Guardrails: domain.PodGuardrails{
					ReadOnly:         true,
					OnScopeViolation: domain.ScopeViolationRollbackAndFail,
					TimeoutSec:       revTimeout,
				},
			},
		}
		_, err := e.executePodStage(ctx, st, revStage, stageExecID, stage.ReviewerRole, revPrompt, "", true /* neutralOnly */)
		if err != nil {
			return err
		}

		findings, _ := e.store.ListFindings(ctx, rm.ID)
		if !debate.HasOpenBlockingFindings(findings, stage.TriggerLoopOnSeverities) {
			return nil
		}
		if loop == maxLoops {
			break
		}

		// Author revision Pod fixing open blocking findings
		fixPrompt := fmt.Sprintf("Fix all open MUST_FIX / HALLUCINATION findings for `%s`:\n\n%s",
			stage.TargetArtifact, debate.FormatFindingsPrompt(findings))
		fixStage := playbook.Stage{
			ID:               fmt.Sprintf("%s_fix_%d", stage.ID, loop),
			Kind:             "pod",
			Title:            fmt.Sprintf("Author Revision (loop %d/%d)", loop, maxLoops),
			Role:             stage.AuthorRole,
			ProducesArtifact: stage.TargetArtifact,
			Prompt:           fixPrompt,
			Pod: &playbook.PodConfig{
				Mode:       domain.PodModeSingle,
				Workspace:  domain.AgyWorkspaceInherit,
				MaxRetries: revRetries,
				Guardrails: domain.PodGuardrails{
					AllowedPaths:     fixAllowed,
					ProtectedPaths:   fixProtected,
					OnScopeViolation: domain.ScopeViolationRollbackAndFail,
					TimeoutSec:       fixTimeout,
					SubagentPolicy:   fixSubagentPolicy,
				},
			},
		}
		if _, err := e.executePodStage(ctx, st, fixStage, stageExecID, stage.AuthorRole, fixPrompt, "", false); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) ensureRoleActor(ctx context.Context, slug string, r playbook.Role) string {
	if e.store == nil || slug == "" {
		return "act_sys_ao"
	}
	if existing, err := e.store.GetActorBySlug(ctx, slug); err == nil {
		return existing.ID
	}
	a := domain.Actor{
		ID:               domain.NewID("act"),
		Kind:             domain.ActorAgent,
		Slug:             slug,
		DisplayName:      firstNonEmpty(r.Label, slug),
		RuntimeProfileID: firstNonEmpty(r.Model, "agy"),
	}
	_ = e.store.UpsertActor(ctx, a)
	return a.ID
}

func (e *Engine) postAgentMessage(ctx context.Context, roomID, runID, stageExecID, actorID, badge, kind, body string) {
	if e.store == nil || strings.TrimSpace(body) == "" {
		return
	}
	m := &domain.RoomMessage{
		RoomID:      roomID,
		RunID:       runID,
		StageExecID: stageExecID,
		MessageKind: kind,
		ActorID:     actorID,
		AuthorBadge: badge,
		SummaryMD:   body,
		CreatedVia:  "runtime",
	}
	_ = e.store.AddMessage(ctx, m)
	e.emitEvent(domain.SSEEvent{Type: "room.message", RoomID: roomID, Payload: m})
}

func (e *Engine) postSystemMessage(ctx context.Context, roomID, runID, stageExecID, kind, badge, body string) {
	actorID := "act_sys_ao"
	if kind == domain.MsgKindGuardrail || kind == domain.MsgKindGateResult {
		actorID = "act_sys_0"
	}
	e.postAgentMessage(ctx, roomID, runID, stageExecID, actorID, badge, kind, body)
}

func PrettyJSON(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}
