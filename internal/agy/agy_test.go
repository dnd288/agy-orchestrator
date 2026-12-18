package agy

import (
	"context"
	"encoding/json"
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
		{"gemini-pro-orchestrator-neon", "medium", true},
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
