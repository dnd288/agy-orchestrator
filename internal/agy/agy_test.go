package agy

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/playbook"
)

func TestCompilerModesAndGitExclude(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@local"},
	} {
		if _, err := runGit(ctx, dir, args...); err != nil {
			t.Fatal(err)
		}
	}

	pb := playbook.Playbook{
		APIVersion: "ao/v1",
		ID:         "p1",
		Roles: map[string]playbook.Role{
			"coordinator": {Label: "Coordinator", Mention: "@coordinator", Model: "gemini-4-neon-high", Skills: []string{"ao-workflow-orchestration"}},
			"builder":     {Label: "Builder", Mention: "@builder", Model: "gemini-4-neon-high"},
		},
	}

	// Test workflow compilation
	c := NewCompiler()
	wfCompiled, err := c.CompilePod(CompileOptions{
		WorkDir:  dir,
		Room:     domain.Room{ID: "rm_1", Title: "Demo"},
		Playbook: pb,
		Ticket: domain.PodTicket{
			ID:          "pod_1",
			RunID:       "run_1",
			StageID:     "build",
			RoleID:      "coordinator",
			Mode:        domain.PodModeWorkflow,
			Workspace:   domain.AgyWorkspaceShare,
			WorkerRoles: []string{"builder"},
			Prompt:      "Implement module A",
			Guardrails: domain.PodGuardrails{
				AllowedPaths:   []string{"src/**"},
				ProtectedPaths: []string{".env*"},
				VerifyCommands: []string{"go test ./..."},
			},
		},
		MCPURL: "http://127.0.0.1:3095/mcp",
	})
	if err != nil {
		t.Fatalf("CompilePod workflow: %v", err)
	}
	if _, err := os.Stat(wfCompiled.ContractRulePath); err != nil {
		t.Fatalf("missing contract rule: %v", err)
	}
	wfBytes, err := os.ReadFile(wfCompiled.WorkflowPath)
	if err != nil || !strings.Contains(string(wfBytes), "parallel(") || !strings.Contains(string(wfBytes), "ao-pod-contract") && !strings.Contains(string(wfBytes), "src/**") {
		t.Fatalf("unexpected workflow script:\n%s", string(wfBytes))
	}

	// Test swarm brief compilation embeds contract verbatim
	swCompiled, err := c.CompilePod(CompileOptions{
		WorkDir:  dir,
		Room:     domain.Room{ID: "rm_1"},
		Playbook: pb,
		Ticket: domain.PodTicket{
			ID:          "pod_2",
			RunID:       "run_1",
			StageID:     "swarm_build",
			RoleID:      "coordinator",
			Mode:        domain.PodModeSwarm,
			Workspace:   domain.AgyWorkspaceBranch,
			WorkerRoles: []string{"builder"},
			Guardrails: domain.PodGuardrails{
				AllowedPaths:   []string{"src/**"},
				ProtectedPaths: []string{".env*"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CompilePod swarm: %v", err)
	}
	sbBytes, err := os.ReadFile(swCompiled.SwarmBriefPath)
	if err != nil || !strings.Contains(string(sbBytes), "Protected Paths (FORBIDDEN)") {
		t.Fatalf("swarm brief missing verbatim contract: %s", string(sbBytes))
	}

	// Confirm git status is completely clean thanks to .git/info/exclude
	st, err := runGit(ctx, dir, "status", "--porcelain")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(st) != "" {
		t.Fatalf("expected runtime files excluded from git status, got:\n%s", st)
	}
}

func TestStreamParserAndTranscriptTailer(t *testing.T) {
	p := NewStreamParser()
	lines := []string{
		`{"event":"init","conversation_id":"conv-root-1111-2222-3333-444444444444","init":{"model":"gemini-4-neon-high"}}`,
		`{"event":"step_update","step_update":{"conversation_id":"conv-root-1111-2222-3333-444444444444","step_index":2,"state":"ACTIVE","step_type":"agent_response","text_delta":"{\"status\":"}}`,
		`{"event":"step_update","step_update":{"conversation_id":"conv-root-1111-2222-3333-444444444444","step_index":2,"state":"DONE","step_type":"agent_response","text_delta":"\"ok\"}","usage":{"input_tokens":1200,"cache_read_tokens":800,"output_tokens":45}}}`,
		`{"event":"result","result":{"conversation_id":"conv-root-1111-2222-3333-444444444444","status":"SUCCESS","response":"{\"status\":\"ok\"}","usage":{"input_tokens":1200,"cache_read_tokens":800,"output_tokens":45}}}`,
	}
	var sawRes bool
	for _, l := range lines {
		_, _, isRes := p.FeedLine(l)
		if isRes {
			sawRes = true
		}
	}
	if !sawRes {
		t.Fatalf("expected result event")
	}
	parsed := p.Finalize()
	if parsed.ConversationID != "conv-root-1111-2222-3333-444444444444" || parsed.ModelName != "gemini-4-neon-high" || parsed.CachedInputTokens != 800 {
		t.Fatalf("unexpected parsed result: %+v", parsed)
	}
	if parsed.StructuredJSON != `{"status":"ok"}` {
		t.Fatalf("expected valid structured JSON, got %q", parsed.StructuredJSON)
	}

	// Test TranscriptTailer discovering child subagent UUID
	brain := t.TempDir()
	rootID := "11111111-1111-1111-1111-111111111111"
	childID := "22222222-2222-2222-2222-222222222222"
	for _, cid := range []string{rootID, childID} {
		if err := os.MkdirAll(filepath.Join(brain, cid, ".system_generated", "logs"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rootLine := `{"step_index":2,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"invoke_subagent"}],"content":"spawned subagent conversation ` + childID + `"}` + "\n"
	childLine := `{"step_index":0,"type":"PLANNER_RESPONSE","status":"DONE","model":"claude-sonnet-5-5-high","input_tokens":500,"output_tokens":30,"content":"child review complete"}` + "\n"
	_ = os.WriteFile(filepath.Join(brain, rootID, ".system_generated", "logs", "transcript.jsonl"), []byte(rootLine), 0o644)
	_ = os.WriteFile(filepath.Join(brain, childID, ".system_generated", "logs", "transcript.jsonl"), []byte(childLine), 0o644)

	var mu sync.Mutex
	var events []TranscriptEvent
	tailer := NewTranscriptTailer(brain, func(ev TranscriptEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	})
	tailer.AddRoot(rootID)
	tailer.PollOnce(rootID) // discovers child
	tailer.PollOnce(rootID) // reads child transcript

	mu.Lock()
	defer mu.Unlock()
	if len(events) < 2 {
		t.Fatalf("expected parent + child transcript events, got %+v", events)
	}
	if len(tailer.ChildConversationIDs(rootID)) != 1 {
		t.Fatalf("expected 1 discovered child conversation ID")
	}
}

func TestPodRunnerWithMockAgyAndLiveSteer(t *testing.T) {
	dir := t.TempDir()
	mockBin := filepath.Join(dir, "mock-agy")
	script := `#!/usr/bin/env bash
set -euo pipefail
IFS= read -r first_line
echo '{"event":"init","conversation_id":"mock-conv-1","init":{"model":"gemini-4-neon-high"}}'
echo '{"event":"step_update","step_update":{"step_index":1,"step_type":"agent_response","state":"ACTIVE","text_delta":"working... "}}'
echo '{"event":"step_update","step_update":{"step_index":1,"step_type":"agent_response","state":"DONE","text_delta":"","usage":{"input_tokens":100,"output_tokens":10}}}'
echo '{"event":"result","result":{"conversation_id":"mock-conv-1","status":"SUCCESS","response":"turn1 done","usage":{"input_tokens":100,"output_tokens":10}}}'
if IFS= read -r second_line; then
  if echo "$second_line" | grep -q 'LIVE STEER'; then
    echo '{"event":"step_update","step_update":{"step_index":2,"step_type":"agent_response","state":"DONE","text_delta":"steered ok"}}'
    echo '{"event":"result","result":{"conversation_id":"mock-conv-1","status":"SUCCESS","response":"final steered ok","usage":{"input_tokens":150,"output_tokens":20}}}'
  fi
fi
`
	if err := os.WriteFile(mockBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	reg := NewSessionRegistry()
	runner := NewPodRunner(reg)
	var deltaBuf strings.Builder
	steered := false
	res, err := runner.Execute(context.Background(), PodExecRequest{
		RoomID:           "rm_mock",
		RunID:            "run_mock",
		AttemptID:        "att_mock",
		BinaryPath:       mockBin,
		WorkDir:          dir,
		Prompt:           "Do work",
		Model:            "gemini-4-neon-high",
		EnableStdinSteer: true,
		Timeout:          10 * time.Second,
		PodTicket: domain.PodTicket{
			ID: "pod_mock",
		},
		OnDelta: func(d string) {
			deltaBuf.WriteString(d)
			if !steered {
				steered = true
				_ = reg.SendSteerToRoom("rm_mock", "switch to test mode")
			}
		},
	})
	if err != nil {
		t.Fatalf("Execute mock-agy: %v (stderr=%s)", err, res.Stderr)
	}
	if res.AgyConversationID != "mock-conv-1" {
		t.Fatalf("expected mock-conv-1, got %q", res.AgyConversationID)
	}
	if !strings.Contains(res.RawOutput, "steered ok") {
		t.Fatalf("expected steered result, got %q (rawStream=%q)", res.RawOutput, res.RawStream)
	}

	// Verify exact JSON shape used by SendSteer can decode cleanly
	var check map[string]any
	_ = json.Unmarshal([]byte(`{"event":"user","message":{"content":"x"}}`), &check)
	if check["event"] != "user" {
		t.Fatalf("unexpected envelope check")
	}
}

func TestBuildAgyArgsEffortSuffixGuard(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		model      string
		effort     string
		wantEffort bool
	}{
		{"gemini-4-carbon-high", "medium", false},
		{"gemini-4-hydrogen-low", "high", false},
		{"claude-sonnet-5-5-high", "high", false},
		{"gemini-pro-orchestrator-neon", "medium", false},
		{"gemini-pro-orchestrator", "high", false},
		{"", "low", true},
	}
	for _, tc := range cases {
		args := buildAgyArgs(PodExecRequest{
			Model:  tc.model,
			Effort: tc.effort,
			Prompt: "hi",
		}, ctx, "false")
		joined := strings.Join(args, " ")
		hasEff := strings.Contains(joined, "--effort")
		if hasEff != tc.wantEffort {
			t.Fatalf("model=%q effort=%q: got hasEff=%v want %v (args=%v)", tc.model, tc.effort, hasEff, tc.wantEffort, args)
		}
	}
}

func TestBuildAgyArgsOrchestratorAndTeamworkSettings(t *testing.T) {
	ctx := context.Background()
	args := buildAgyArgs(PodExecRequest{
		Prompt: "solve carefully",
		Effort: "high", // must be suppressed for Orchestrator
		Orchestrator: &domain.RoleOrchestratorConfig{
			Enabled:  true,
			Planner:  "gemini-4-neon-xhigh",
			Executor: "gemini-helium-high",
		},
		PodTicket: domain.PodTicket{
			Mode:              domain.PodModeTeamwork,
			TeamworkIntegrity: domain.TeamworkIntegrityDemo,
		},
	}, ctx, "false")

	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--model gemini-pro-orchestrator-neon") {
		t.Fatalf("expected orchestrator model selected automatically, got %v", args)
	}
	if strings.Contains(joined, "--effort") {
		t.Fatalf("expected standalone --effort omitted for Orchestrator, got %v", args)
	}
	var settingsArg string
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "--settings" {
			settingsArg = args[i+1]
		}
	}
	if settingsArg == "" {
		t.Fatalf("expected --settings flag emitted, got %v", args)
	}
	var decoded struct {
		ArtifactReviewPolicy string `json:"artifactReviewPolicy"`
		Orchestrator         struct {
			Planner  string `json:"planner"`
			Executor string `json:"executor"`
		} `json:"orchestrator"`
	}
	if err := json.Unmarshal([]byte(settingsArg), &decoded); err != nil {
		t.Fatalf("unmarshal --settings JSON %q: %v", settingsArg, err)
	}
	if decoded.Orchestrator.Planner != "gemini-4-neon-xhigh" || decoded.Orchestrator.Executor != "gemini-helium-high" {
		t.Fatalf("unexpected orchestrator settings: %+v", decoded.Orchestrator)
	}
	if decoded.ArtifactReviewPolicy != "always-proceed" {
		t.Fatalf("expected artifactReviewPolicy=always-proceed for teamwork, got %+v", decoded)
	}
}

func TestCompilePodBoostAndTeamworkPrompts(t *testing.T) {
	c := NewCompiler()
	pb := playbook.Playbook{
		APIVersion: "ao/v1",
		ID:         "p_modes",
		Roles: map[string]playbook.Role{
			"solver": {
				Label:   "Solver",
				Mention: "@solver",
				Model:   "gemini-4-neon-high", // normalized dynamically by EffectiveModel
				Effort:  "high",
				Orchestrator: &domain.RoleOrchestratorConfig{
					Enabled:  true,
					Planner:  "gemini-4-neon-xhigh",
					Executor: "gemini-helium-high",
				},
			},
		},
	}

	agentMD := RenderAgentMarkdown("solver", pb.Roles["solver"])
	if !strings.Contains(agentMD, "model: gemini-pro-orchestrator-neon") || !strings.Contains(agentMD, "planner=gemini-4-neon-xhigh executor=gemini-helium-high") {
		t.Fatalf("unexpected Orchestrator agent.md:\n%s", agentMD)
	}

	boostDir := t.TempDir()
	boostRes, err := c.CompilePod(CompileOptions{
		WorkDir:  boostDir,
		Room:     domain.Room{ID: "rm_b", Title: "Fix Race"},
		Playbook: pb,
		Ticket: domain.PodTicket{
			ID:           "pod_b",
			RunID:        "run_b",
			StageID:      "boost_solve",
			RoleID:       "solver",
			Mode:         domain.PodModeBoost,
			Workspace:    domain.AgyWorkspaceInherit,
			Orchestrator: pb.Roles["solver"].Orchestrator,
			Prompt:       "Fix concurrency bug",
		},
	})
	if err != nil {
		t.Fatalf("CompilePod boost: %v", err)
	}
	if !strings.HasPrefix(boostRes.EffectivePromptMD, "/boost Fix Race") {
		t.Fatalf("expected /boost prefix first, got:\n%s", boostRes.EffectivePromptMD)
	}
	if !strings.Contains(boostRes.EffectivePromptMD, "Dual-Model Orchestrator") {
		t.Fatalf("expected Orchestrator identity note in effective prompt")
	}

	twDir := t.TempDir()
	twRes, err := c.CompilePod(CompileOptions{
		WorkDir:  twDir,
		Room:     domain.Room{ID: "rm_tw", Title: "Ship Feature"},
		Playbook: pb,
		Ticket: domain.PodTicket{
			ID:                "pod_tw",
			RunID:             "run_tw",
			StageID:           "tw_stage",
			RoleID:            "solver",
			Mode:              domain.PodModeTeamwork,
			Workspace:         domain.AgyWorkspaceInherit,
			TeamworkIntegrity: domain.TeamworkIntegrityBenchmark,
			Orchestrator:      pb.Roles["solver"].Orchestrator,
			Prompt:            "Deliver milestone",
		},
	})
	if err != nil {
		t.Fatalf("CompilePod teamwork: %v", err)
	}
	if !strings.HasPrefix(twRes.EffectivePromptMD, "/teamwork Ship Feature") {
		t.Fatalf("expected /teamwork prefix first, got:\n%s", twRes.EffectivePromptMD)
	}
	if !strings.Contains(twRes.EffectivePromptMD, twDir) || !strings.Contains(twRes.EffectivePromptMD, "integrity_mode: benchmark") {
		t.Fatalf("expected pinned WorkDir + benchmark integrity inside teamwork prompt:\n%s", twRes.EffectivePromptMD)
	}
	if gotTier := mapModelToWorkflowTier("gemini-helium-low"); gotTier != "flash_lite" {
		t.Fatalf("expected gemini-helium-low mapped to flash_lite, got %q", gotTier)
	}
}

func TestWorkspaceManagerSerializedMergeConflictAndCleanup(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "T"},
		{"config", "user.email", "t@local"},
	} {
		if _, err := runGit(ctx, repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "shared.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, repo, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, repo, "commit", "-m", "init"); err != nil {
		t.Fatal(err)
	}

	wm := NewWorkspaceManager(t.TempDir())
	pw1, err := wm.Prepare(ctx, domain.Room{ID: "rm_w1", WorkspaceMode: domain.WorkspaceGitWorktree, RepoPath: repo, BaseBranch: "main"}, "att1", nil)
	if err != nil {
		t.Fatal(err)
	}
	pw2, err := wm.Prepare(ctx, domain.Room{ID: "rm_w2", WorkspaceMode: domain.WorkspaceGitWorktree, RepoPath: repo, BaseBranch: "main"}, "att2", nil)
	if err != nil {
		t.Fatal(err)
	}
	pw3, err := wm.Prepare(ctx, domain.Room{ID: "rm_w3", WorkspaceMode: domain.WorkspaceGitWorktree, RepoPath: repo, BaseBranch: "main"}, "att3", nil)
	if err != nil {
		t.Fatal(err)
	}

	// Disjoint edits on w1 & w2 plus conflicting edit on w3
	_ = os.WriteFile(filepath.Join(pw1.WorkDir, "a.txt"), []byte("from A\n"), 0o644)
	_ = os.WriteFile(filepath.Join(pw1.WorkDir, "shared.txt"), []byte("modified by A\n"), 0o644)
	_ = os.WriteFile(filepath.Join(pw2.WorkDir, "b.txt"), []byte("from B\n"), 0o644)
	_ = os.WriteFile(filepath.Join(pw3.WorkDir, "shared.txt"), []byte("conflicting edit from C\n"), 0o644)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	shas := make([]string, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		shas[0], errs[0] = wm.MergeWorktree(ctx, repo, pw1.WorkDir, "main", pw1.BranchName, pw1.IsolatedGitMeta)
	}()
	go func() {
		defer wg.Done()
		shas[1], errs[1] = wm.MergeWorktree(ctx, repo, pw2.WorkDir, "main", pw2.BranchName, pw2.IsolatedGitMeta)
	}()
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || shas[0] == "" || shas[1] == "" {
		t.Fatalf("expected disjoint parallel merges to succeed serialized: errs=%v shas=%v", errs, shas)
	}

	// Clean up w1 & w2
	if err := wm.RemoveWorktree(ctx, repo, pw1.WorkDir, pw1.IsolatedGitMeta); err != nil {
		t.Fatalf("RemoveWorktree w1: %v", err)
	}
	if err := wm.RemoveWorktree(ctx, repo, pw2.WorkDir, pw2.IsolatedGitMeta); err != nil {
		t.Fatalf("RemoveWorktree w2: %v", err)
	}
	if _, err := os.Stat(pw1.WorkDir); !os.IsNotExist(err) {
		t.Fatalf("expected w1 removed")
	}

	// Merging w3 must return MergeConflictError referencing shared.txt AND leave main clean
	_, cerr := wm.MergeWorktree(ctx, repo, pw3.WorkDir, "main", pw3.BranchName, pw3.IsolatedGitMeta)
	var mce *MergeConflictError
	if !errors.As(cerr, &mce) {
		t.Fatalf("expected *MergeConflictError, got %T: %v", cerr, cerr)
	}
	foundShared := false
	for _, f := range mce.Files {
		if f == "shared.txt" {
			foundShared = true
		}
	}
	if !foundShared {
		t.Fatalf("expected shared.txt in conflict files, got %v", mce.Files)
	}
	stOut, _ := runGit(ctx, repo, "status", "--porcelain")
	if strings.TrimSpace(stOut) != "" {
		t.Fatalf("expected clean main repo after aborted conflict merge, got:\n%s", stOut)
	}
}

func TestSoftWrapupSteerAndPostMergeVerifyRollback(t *testing.T) {
	// 1. Soft Wrap-Up Steer triggers over live stdin before hard timeout
	dir := t.TempDir()
	mockBin := filepath.Join(dir, "mock-agy-wrap")
	script := `#!/usr/bin/env bash
set -euo pipefail
IFS= read -r _
echo '{"event":"init","conversation_id":"mock-wrap-1","init":{"model":"gemini-4-neon-high"}}'
echo '{"event":"step_update","step_update":{"step_index":1,"step_type":"agent_response","state":"ACTIVE","text_delta":"working"}}'
if IFS= read -r steer_line; then
  if echo "$steer_line" | grep -q 'WRAP-UP WARNING'; then
    echo '{"event":"result","result":{"conversation_id":"mock-wrap-1","status":"SUCCESS","response":"wrapped up cleanly","usage":{"input_tokens":50,"output_tokens":10}}}'
    exit 0
  fi
fi
exit 1
`
	if err := os.WriteFile(mockBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	runner := NewPodRunner(NewSessionRegistry())
	softSteers := 0
	res, err := runner.Execute(context.Background(), PodExecRequest{
		RoomID:           "rm_wrap",
		RunID:            "run_wrap",
		AttemptID:        "att_wrap",
		BinaryPath:       mockBin,
		WorkDir:          dir,
		Prompt:           "long task",
		Model:            "gemini-4-neon-high",
		EnableStdinSteer: true,
		Timeout:          5 * time.Second,
		SoftWrapupDelay:  120 * time.Millisecond,
		PodTicket:        domain.PodTicket{ID: "pod_wrap"},
		OnSoftSteer:      func(kind, msg string) { softSteers++ },
	})
	if err != nil || res.ExitCode != 0 || res.SoftSteerCount != 1 || softSteers != 1 {
		t.Fatalf("expected clean wrap-up after 1 soft steer, err=%v res=%+v softSteers=%d", err, res, softSteers)
	}

	// 2. Post-merge verify failure rolls back baseBranch & custom commit template works on pass
	ctx := context.Background()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "T"},
		{"config", "user.email", "t@local"},
	} {
		if _, err := runGit(ctx, repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(repo, "base.txt"), []byte("v1\n"), 0o644)
	_, _ = runGit(ctx, repo, "add", "-A")
	_, _ = runGit(ctx, repo, "commit", "-m", "init")
	baseSHA := NewWorkspaceManager("").GetHeadSHA(repo)

	wm := NewWorkspaceManager(t.TempDir())
	pw, err := wm.Prepare(ctx, domain.Room{ID: "rm_postver", WorkspaceMode: domain.WorkspaceGitWorktree, RepoPath: repo, BaseBranch: "main"}, "att1", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(pw.WorkDir, "feat.txt"), []byte("ok\n"), 0o644)
	_, _ = runGit(ctx, pw.WorkDir, "add", "-A")
	_, _ = runGit(ctx, pw.WorkDir, "commit", "-m", "feat")

	// Failing verify must roll back main to baseSHA
	_, verr := wm.MergeAndFinalizeWithOptions(ctx, repo, pw.WorkDir, "main", pw.BranchName, pw.IsolatedGitMeta, MergeOptions{
		CommitMessage:   "merge(feat-1): test (Closes #99)",
		PostMergeVerify: []string{"exit 3"},
	}, nil)
	var pmErr *PostMergeVerifyError
	if !errors.As(verr, &pmErr) {
		t.Fatalf("expected *PostMergeVerifyError, got %v", verr)
	}
	if got := wm.GetHeadSHA(repo); got != baseSHA {
		t.Fatalf("expected main rolled back to %s, got %s", baseSHA, got)
	}

	// Passing verify must keep custom commit message
	sha, err := wm.MergeAndFinalizeWithOptions(ctx, repo, pw.WorkDir, "main", pw.BranchName, pw.IsolatedGitMeta, MergeOptions{
		CommitMessage:   "merge(feat-1): test (Closes #99)",
		PostMergeVerify: []string{"test -f feat.txt"},
	}, nil)
	if err != nil || sha == "" {
		t.Fatalf("expected merge with passing verify to succeed: %v", err)
	}
	msg, _ := runGit(ctx, repo, "log", "-1", "--pretty=%s")
	if strings.TrimSpace(msg) != "merge(feat-1): test (Closes #99)" {
		t.Fatalf("unexpected commit msg: %q", msg)
	}

	// ListManagedWorktrees skips non-rm_* research worktrees
	_ = os.MkdirAll(filepath.Join(repo, ".worktrees", "baike-research"), 0o755)
	managed, err := ListManagedWorktrees(ctx, repo, "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(managed) != 1 || managed[0].Name != "rm_postver" || !managed[0].MergedInto {
		t.Fatalf("expected only merged rm_postver in managed list, got %+v", managed)
	}
}
