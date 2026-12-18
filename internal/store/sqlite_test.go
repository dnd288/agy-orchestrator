package store

import (
	"context"
	"testing"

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
}
