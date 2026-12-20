package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"agy-orchestrator/internal/domain"
)

func TestStoreCRUDAndPods(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open memory store: %v", err)
	}
	defer s.Close()

	ctx := context.Background()
	rm := domain.Room{
		PlaybookID:    "controlled-feature-factory",
		Title:         "Test Room",
		Status:        domain.RoomRunning,
		WorkspaceMode: domain.WorkspaceGitWorktree,
		RepoPath:      "/tmp/repo",
	}
	if err := s.CreateRoom(ctx, &rm); err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}

	run := domain.Run{
		RoomID:        rm.ID,
		TriggerKind:   domain.TriggerInitialDAG,
		TriggerPrompt: "Add feature X",
		Status:        domain.RunRunning,
	}
	if err := s.CreateRun(ctx, &run); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}

	pt := domain.PodTicket{
		RoomID:    rm.ID,
		RunID:     run.ID,
		StageID:   "build",
		RoleID:    "builder",
		Mode:      domain.PodModeWorkflow,
		Workspace: domain.AgyWorkspaceShare,
		Model:     "gemini-4-neon-high",
		Effort:    "high",
		Prompt:    "Implement X",
		Guardrails: domain.PodGuardrails{
			AllowedPaths:   []string{"src/**"},
			ProtectedPaths: []string{".env*"},
			TimeoutSec:     300,
			VerifyCommands: []string{"go test ./..."},
		},
	}
	if err := s.CreatePodTicket(ctx, &pt); err != nil {
		t.Fatalf("CreatePodTicket: %v", err)
	}
	pt.AgyConversationID = "conv_123"
	pt.Status = domain.AttemptSucceeded
	if err := s.UpdatePodTicket(ctx, &pt); err != nil {
		t.Fatalf("UpdatePodTicket: %v", err)
	}

	gr := domain.GuardrailReport{
		PodTicketID:      pt.ID,
		RoomID:           rm.ID,
		RunID:            run.ID,
		Passed:           false,
		ScopePassed:      false,
		ViolatingPaths:   []string{".env.local"},
		RolledBackPaths:  []string{".env.local"},
		PermissionPassed: true,
		BudgetPassed:     true,
		VerifyPassed:     true,
		Summary:          "Blocked .env.local mutation",
	}
	if err := s.InsertGuardrailReport(ctx, &gr); err != nil {
		t.Fatalf("InsertGuardrailReport: %v", err)
	}

	cp := domain.HITLCheckpoint{
		RoomID:            rm.ID,
		RunID:             run.ID,
		PodTicketID:       pt.ID,
		AgyConversationID: "conv_123",
		Title:             "Approve Rollout",
		QuestionMD:        "Deploy changes?",
		Options:           []string{"Approve", "Reject"},
	}
	if err := s.CreateHITLCheckpoint(ctx, &cp); err != nil {
		t.Fatalf("CreateHITLCheckpoint: %v", err)
	}
	if err := s.ResolveHITLCheckpoint(ctx, cp.ID, domain.HITLApproved, "Approve", "Ship it"); err != nil {
		t.Fatalf("ResolveHITLCheckpoint: %v", err)
	}

	detail, err := s.GetRoomDetail(ctx, rm.ID)
	if err != nil {
		t.Fatalf("GetRoomDetail: %v", err)
	}
	if len(detail.PodTickets) != 1 || detail.PodTickets[0].AgyConversationID != "conv_123" {
		t.Fatalf("unexpected pod tickets: %+v", detail.PodTickets)
	}
	if len(detail.GuardrailReports) != 1 || len(detail.GuardrailReports[0].RolledBackPaths) != 1 {
		t.Fatalf("unexpected guardrail reports: %+v", detail.GuardrailReports)
	}
	if len(detail.HitlCheckpoints) != 1 || detail.HitlCheckpoints[0].Status != domain.HITLApproved {
		t.Fatalf("unexpected hitl checkpoints: %+v", detail.HitlCheckpoints)
	}

	// WatchCursor upsert/get/list
	wc := domain.WatchCursor{
		RunID:        run.ID,
		StageID:      "wait_pr",
		RoomID:       rm.ID,
		PollCount:    3,
		MaxPolls:     480,
		LastHash:     "abc123",
		LastExitCode: 0,
		SeenKeys:     []string{"k1", "k2"},
		NextPollAt:   time.Now().UTC().Add(30 * time.Second).Format(time.RFC3339Nano),
		ExpiresAt:    time.Now().UTC().Add(4 * time.Hour).Format(time.RFC3339Nano),
		Status:       domain.WatchStatusWatching,
	}
	if err := s.UpsertWatchCursor(ctx, &wc); err != nil {
		t.Fatalf("UpsertWatchCursor: %v", err)
	}
	gotWC, err := s.GetWatchCursor(ctx, run.ID, "wait_pr")
	if err != nil || gotWC == nil || gotWC.PollCount != 3 || len(gotWC.SeenKeys) != 2 {
		t.Fatalf("unexpected watch cursor: %+v (%v)", gotWC, err)
	}

	// HITLResolution insert, count, override
	h1 := domain.HITLResolution{
		RunID:         run.ID,
		RoomID:        rm.ID,
		StageID:       "build",
		Question:      "Use SQLite WAL?",
		ImpactLevel:   domain.ImpactLow,
		ResolvedBy:    domain.HITLResolvedBySystem1Auto,
		Confidence:    0.94,
		EvidenceQuote: "SHARED_CONTEXT.md:L1",
		Answer:        "Yes, SQLite WAL",
	}
	if err := s.InsertHITLResolution(ctx, &h1); err != nil {
		t.Fatalf("InsertHITLResolution: %v", err)
	}
	cnt, err := s.CountAutoAnswersForStage(ctx, run.ID, "build")
	if err != nil || cnt != 1 {
		t.Fatalf("expected auto-answer count 1, got %d (%v)", cnt, err)
	}
	if err := s.MarkHITLResolutionOverridden(ctx, h1.ID, "Use Postgres instead"); err != nil {
		t.Fatalf("MarkHITLResolutionOverridden: %v", err)
	}
	detail2, err := s.GetRoomDetail(ctx, rm.ID)
	if err != nil {
		t.Fatalf("GetRoomDetail after watch/hitl: %v", err)
	}
	if len(detail2.WatchCursors) != 1 || len(detail2.HitlResolutions) != 1 || !detail2.HitlResolutions[0].OverriddenByHuman {
		t.Fatalf("unexpected RoomDetail watch/hitl fields: watch=%+v res=%+v", detail2.WatchCursors, detail2.HitlResolutions)
	}

	// Orchestrator & TeamworkIntegrity persistence on PodTicket
	pt2 := domain.PodTicket{
		RoomID:            rm.ID,
		RunID:             run.ID,
		StageID:           "teamwork_stage",
		RoleID:            "lead",
		Mode:              domain.PodModeTeamwork,
		Workspace:         domain.AgyWorkspaceInherit,
		Model:             "gemini-pro-orchestrator-neon",
		TeamworkIntegrity: domain.TeamworkIntegrityDemo,
		Orchestrator: &domain.RoleOrchestratorConfig{
			Enabled:  true,
			Planner:  "gemini-4-neon-xhigh",
			Executor: "gemini-helium-high",
		},
		Prompt: "Deliver milestone",
	}
	if err := s.CreatePodTicket(ctx, &pt2); err != nil {
		t.Fatalf("CreatePodTicket orch: %v", err)
	}
	tickets, err := s.ListPodTickets(ctx, rm.ID)
	if err != nil || len(tickets) != 2 {
		t.Fatalf("ListPodTickets: %+v (%v)", tickets, err)
	}
	gotOrch := tickets[1]
	if gotOrch.TeamworkIntegrity != domain.TeamworkIntegrityDemo || gotOrch.Orchestrator == nil || gotOrch.Orchestrator.Planner != "gemini-4-neon-xhigh" {
		t.Fatalf("unexpected reloaded Orchestrator/Teamwork PodTicket: %+v", gotOrch)
	}
}

func TestStoreLegacyPodTicketsColumnMigration(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate legacy schema missing orchestrator_json and teamwork_integrity on pod_tickets
	legacyDDL := `
	CREATE TABLE actors (id TEXT PRIMARY KEY, kind TEXT NOT NULL, slug TEXT NOT NULL UNIQUE, display_name TEXT NOT NULL, runtime_profile_id TEXT, created_at TEXT NOT NULL);
	CREATE TABLE rooms (id TEXT PRIMARY KEY, parent_room_id TEXT, batch_order INTEGER DEFAULT 0, playbook_id TEXT NOT NULL, title TEXT NOT NULL, status TEXT NOT NULL, workspace_mode TEXT NOT NULL, repo_path TEXT, base_branch TEXT, branch_name TEXT, worktree_path TEXT, isolated_git_meta TEXT, external_conv_id TEXT, context_meta_json TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
	CREATE TABLE runs (id TEXT PRIMARY KEY, room_id TEXT NOT NULL, trigger_kind TEXT NOT NULL, trigger_prompt TEXT, resume_token TEXT, resume_cursor_json TEXT NOT NULL DEFAULT '{}', status TEXT NOT NULL, current_stage_id TEXT, started_at TEXT NOT NULL, finished_at TEXT);
	CREATE TABLE pod_tickets (
		id TEXT PRIMARY KEY,
		room_id TEXT NOT NULL,
		run_id TEXT NOT NULL,
		stage_exec_id TEXT,
		stage_id TEXT NOT NULL,
		role_id TEXT NOT NULL,
		mode TEXT NOT NULL,
		workspace TEXT NOT NULL DEFAULT 'inherit',
		model TEXT,
		effort TEXT,
		worker_roles_json TEXT NOT NULL DEFAULT '[]',
		prompt TEXT NOT NULL,
		guardrails_json TEXT NOT NULL DEFAULT '{}',
		agy_conversation_id TEXT,
		child_conv_ids_json TEXT NOT NULL DEFAULT '[]',
		status TEXT NOT NULL,
		created_at TEXT NOT NULL,
		finished_at TEXT
	);`
	if _, err := rawDB.Exec(legacyDDL); err != nil {
		t.Fatal(err)
	}
	_ = rawDB.Close()

	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open legacy DB failed: %v", err)
	}
	defer s.Close()

	ctx := context.Background()
	rm := domain.Room{PlaybookID: "p1", Title: "Legacy", WorkspaceMode: domain.WorkspaceScratchRO}
	_ = s.CreateRoom(ctx, &rm)
	run := domain.Run{RoomID: rm.ID, TriggerKind: domain.TriggerInitialDAG, Status: domain.RunRunning}
	_ = s.CreateRun(ctx, &run)
	pt := domain.PodTicket{
		RoomID:            rm.ID,
		RunID:             run.ID,
		StageID:           "s1",
		RoleID:            "solver",
		Mode:              domain.PodModeBoost,
		TeamworkIntegrity: domain.TeamworkIntegrityBenchmark,
		Orchestrator:      &domain.RoleOrchestratorConfig{Enabled: true, Planner: "gemini-4-neon-high", Executor: "gemini-helium-high"},
		Prompt:            "test",
	}
	if err := s.CreatePodTicket(ctx, &pt); err != nil {
		t.Fatalf("CreatePodTicket after legacy migration failed: %v", err)
	}
	list, err := s.ListPodTickets(ctx, rm.ID)
	if err != nil || len(list) != 1 || list[0].Orchestrator == nil || list[0].TeamworkIntegrity != domain.TeamworkIntegrityBenchmark {
		t.Fatalf("unexpected migrated PodTicket: %+v (%v)", list, err)
	}
}

func TestStoreBatchRunsAndWaves(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()

	b := domain.BatchRun{
		PlaybookID:       "tdah-openspec-tuning",
		Title:            "Batch Wave Test",
		RepoPath:         "/tmp/repo",
		BaseBranch:       "main",
		WorkspaceMode:    domain.WorkspaceGitWorktree,
		MaxConcurrency:   2,
		AutoMerge:        true,
		AvoidPathOverlap: true,
		OnMergeConflict:  "pause_item",
		Status:           domain.BatchRunning,
		CurrentWave:      1,
		TotalWaves:       2,
		TotalItems:       3,
		PreSatisfied:     []string{"TUNE-01"},
	}
	items := []domain.BatchItem{
		{ItemKey: "TUNE-02", Title: "Tune 2", WaveIndex: 1, BatchOrder: 0, DependsOn: []string{"TUNE-01"}, ExpectedPaths: []string{"src/a/**"}, Status: domain.BatchItemPending},
		{ItemKey: "TUNE-03", Title: "Tune 3", WaveIndex: 1, BatchOrder: 1, ExpectedPaths: []string{"src/b/**"}, Status: domain.BatchItemPending},
		{ItemKey: "TUNE-04", Title: "Tune 4", WaveIndex: 2, BatchOrder: 2, DependsOn: []string{"TUNE-02", "TUNE-03"}, Status: domain.BatchItemPending},
	}
	if err := s.CreateBatchRun(ctx, &b, items); err != nil {
		t.Fatalf("CreateBatchRun: %v", err)
	}
	detail, err := s.GetBatchDetail(ctx, b.ID)
	if err != nil {
		t.Fatalf("GetBatchDetail: %v", err)
	}
	if len(detail.Items) != 3 || len(detail.Waves) != 2 || len(detail.Waves[0]) != 2 || len(detail.Waves[1]) != 1 {
		t.Fatalf("unexpected BatchDetail waves: items=%d waves=%+v", len(detail.Items), detail.Waves)
	}

	item0 := detail.Items[0]
	item0.Status = domain.BatchItemSucceeded
	item0.RoomID = "rm_child_1"
	item0.MergeSHA = "abc1234"
	if err := s.UpdateBatchItem(ctx, &item0); err != nil {
		t.Fatalf("UpdateBatchItem: %v", err)
	}
	if err := s.UpdateBatchRunStatus(ctx, b.ID, domain.BatchCompleted, 2, true); err != nil {
		t.Fatalf("UpdateBatchRunStatus: %v", err)
	}
	list, err := s.ListBatchRuns(ctx, "", 10)
	if err != nil || len(list) != 1 || list[0].Status != domain.BatchCompleted {
		t.Fatalf("unexpected ListBatchRuns: %+v err=%v", list, err)
	}
}
