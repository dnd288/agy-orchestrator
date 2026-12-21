package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/store"
	"agy-orchestrator/internal/telemetry"
)

func TestQuotaCircuitBreakerFallbackAndCrossRoomSkip(t *testing.T) {
	ctx := context.Background()
	repoDir := initRuntimeRepo(t)
	tmp := t.TempDir()
	modelLog := filepath.Join(tmp, "models.log")
	mockBin := filepath.Join(tmp, "mock-agy-quota")

	script := `#!/usr/bin/env bash
set -euo pipefail
MODEL=""
PREV=""
for arg in "$@"; do
  if [ "$PREV" = "--model" ]; then
    MODEL="$arg"
    break
  fi
  PREV="$arg"
done
echo "$MODEL" >> "` + modelLog + `"
if [[ "$*" == *"--input-format"* ]]; then
  IFS= read -r _ || true
fi
if [ "$MODEL" = "claude-opus-5-5-high" ]; then
  echo '{"event":"result","result":{"conversation_id":"conv-q","status":"ERROR","error":"Third-party quota reached. Please switch to Gemini models. Resets in 110h2m6s."}}'
  exit 1
fi
echo '{"event":"init","conversation_id":"conv-fb","init":{"model":"'"$MODEL"'"}}'
echo '{"event":"result","result":{"conversation_id":"conv-fb","status":"SUCCESS","response":"Reviewed cleanly on fallback","usage":{"input_tokens":120,"output_tokens":30}}}'
`
	if err := os.WriteFile(mockBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	orchOff := false
	pb := playbook.Playbook{
		APIVersion:    "ao/v1",
		ID:            "quota-fb-test",
		Name:          "Quota Fallback Test",
		WorkspaceMode: domain.WorkspaceProjectDir,
		Orchestrator:  playbook.OrchestratorConfig{Enabled: &orchOff},
		Roles: map[string]playbook.Role{
			"reviewer": {
				Label:          "Reviewer",
				Mention:        "@reviewer",
				Model:          "claude-opus-5-5-high",
				FallbackModels: []string{"gemini-4-carbon-medium", "gemini-4-carbon-low"},
				ReadOnly:       true,
			},
		},
		Stages: []playbook.Stage{
			{
				ID:               "review",
				Kind:             "pod",
				Role:             "reviewer",
				ProducesArtifact: "review_notes",
				Prompt:           "Review repo",
				Pod: &playbook.PodConfig{
					Mode:       domain.PodModeSingle,
					MaxRetries: 0,
					Guardrails: domain.PodGuardrails{ReadOnly: true, TimeoutSec: 60},
				},
			},
		},
	}

	eng := NewEngine(EngineOpts{
		Store:     st,
		Config:    &config.Config{DataDir: tmp, AgyBinary: mockBin},
		Playbooks: map[string]playbook.Playbook{pb.ID: pb},
		Tracer:    telemetry.NewTracer(telemetry.TracerOpts{Store: st}),
	})

	// Room 1 hits quota on claude-opus-5-5-high -> immediately switches to gemini-4-carbon-medium
	rm1 := domain.Room{PlaybookID: pb.ID, Title: "room-1", Status: domain.RoomIntake, WorkspaceMode: domain.WorkspaceProjectDir, RepoPath: repoDir}
	if err := st.CreateRoom(ctx, &rm1); err != nil {
		t.Fatal(err)
	}
	run1, err := eng.StartRun(ctx, rm1.ID, domain.TriggerInitialDAG, "audit 1")
	if err != nil {
		t.Fatal(err)
	}
	waitRunTerminal(t, st, run1.ID, domain.RunCompleted)

	// Room 2 (simulating parallel room in same Wave) must skip claude-opus-5-5-high completely via shared circuit-breaker
	rm2 := domain.Room{PlaybookID: pb.ID, Title: "room-2", Status: domain.RoomIntake, WorkspaceMode: domain.WorkspaceProjectDir, RepoPath: repoDir}
	if err := st.CreateRoom(ctx, &rm2); err != nil {
		t.Fatal(err)
	}
	run2, err := eng.StartRun(ctx, rm2.ID, domain.TriggerInitialDAG, "audit 2")
	if err != nil {
		t.Fatal(err)
	}
	waitRunTerminal(t, st, run2.ID, domain.RunCompleted)

	rawLog, _ := os.ReadFile(modelLog)
	lines := strings.Fields(strings.TrimSpace(string(rawLog)))
	if len(lines) != 3 || lines[0] != "claude-opus-5-5-high" || lines[1] != "gemini-4-carbon-medium" || lines[2] != "gemini-4-carbon-medium" {
		t.Fatalf("expected [claude-opus-5-5-high, gemini-4-carbon-medium, gemini-4-carbon-medium], got %v", lines)
	}

	// Guardrail reports must populate stageId & roleId
	grs, err := st.ListGuardrailReports(ctx, rm1.ID)
	if err != nil || len(grs) == 0 || grs[len(grs)-1].StageID != "review" || grs[len(grs)-1].RoleID != "reviewer" {
		t.Fatalf("expected guardrail report with stageId=review roleId=reviewer, got %+v (err=%v)", grs, err)
	}

	// Fallback span must be recorded
	spans, _ := st.ListTraceSpansByRun(ctx, run1.ID)
	foundFB := false
	for _, sp := range spans {
		if sp.SpanKind == domain.SpanKindModelFallback {
			foundFB = true
		}
	}
	if !foundFB {
		t.Fatalf("expected SpanKindModelFallback span in run1 trace")
	}
}

func TestTransientErrorRetryAndGitAwareContext(t *testing.T) {
	ctx := context.Background()
	repoDir := initRuntimeRepo(t)
	tmp := t.TempDir()
	counterFile := filepath.Join(tmp, "calls.txt")
	promptLog := filepath.Join(tmp, "prompts.log")
	mockBin := filepath.Join(tmp, "mock-agy-trans")

	// Call 1: transient network error (does not burn guardrail retry)
	// Call 2: commits progress.txt but fails verify_command
	// Call 3: receives git-aware retry context showing progress.txt commit and fixes verify_command!
	script := `#!/usr/bin/env bash
set -euo pipefail
COUNT=0
if [ -f "` + counterFile + `" ]; then COUNT=$(cat "` + counterFile + `"); fi
COUNT=$((COUNT + 1))
echo "$COUNT" > "` + counterFile + `"
LINE=""
if [[ "$*" == *"--input-format"* ]]; then
  IFS= read -r LINE || true
fi
printf "=== CALL %s ===\n%s\n" "$COUNT" "$LINE" >> "` + promptLog + `"

if [ "$COUNT" = "1" ]; then
  echo '{"event":"result","result":{"conversation_id":"c1","status":"ERROR","error":"There was a network issue connecting to the server, please try again."}}'
  exit 1
fi
if [ "$COUNT" = "2" ]; then
  echo "step1" > src/progress.txt
  git add src/progress.txt
  git commit -m "feat: partial work before verify" >/dev/null
  echo '{"event":"result","result":{"conversation_id":"c2","status":"SUCCESS","response":"partial","usage":{"input_tokens":100,"output_tokens":20}}}'
  exit 0
fi
echo "ready" > src/ready.flag
git add src/ready.flag
git commit -m "feat: finalize work" >/dev/null
echo '{"event":"result","result":{"conversation_id":"c3","status":"SUCCESS","response":"done","usage":{"input_tokens":100,"output_tokens":20}}}'
`
	if err := os.WriteFile(mockBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	orchOff2 := false
	pb := playbook.Playbook{
		APIVersion:    "ao/v1",
		ID:            "transient-git-test",
		Name:          "Transient + Git Retry",
		WorkspaceMode: domain.WorkspaceGitWorktree,
		Orchestrator:  playbook.OrchestratorConfig{Enabled: &orchOff2},
		Roles: map[string]playbook.Role{
			"builder": {Label: "Builder", Mention: "@builder", Model: "gemini-helium-high"},
		},
		Stages: []playbook.Stage{
			{
				ID:     "build",
				Kind:   "pod",
				Role:   "builder",
				Prompt: "Build feature",
				Pod: &playbook.PodConfig{
					Mode:       domain.PodModeSingle,
					MaxRetries: 1,
					Guardrails: domain.PodGuardrails{
						AllowedPaths:   []string{"src/**"},
						TimeoutSec:     60,
						VerifyCommands: []string{"test -f src/ready.flag"},
					},
				},
			},
		},
	}

	eng := NewEngine(EngineOpts{
		Store:     st,
		Config:    &config.Config{DataDir: tmp, AgyBinary: mockBin},
		Playbooks: map[string]playbook.Playbook{pb.ID: pb},
		Tracer:    telemetry.NewTracer(telemetry.TracerOpts{Store: st}),
	})
	eng.SetTransientBackoffs([]time.Duration{5 * time.Millisecond, 5 * time.Millisecond})

	rm := domain.Room{PlaybookID: pb.ID, Title: "trans-room", Status: domain.RoomIntake, WorkspaceMode: domain.WorkspaceGitWorktree, RepoPath: repoDir, BaseBranch: "main"}
	if err := st.CreateRoom(ctx, &rm); err != nil {
		t.Fatal(err)
	}
	run, err := eng.StartRun(ctx, rm.ID, domain.TriggerInitialDAG, "build")
	if err != nil {
		t.Fatal(err)
	}
	waitRunTerminal(t, st, run.ID, domain.RunCompleted)

	pBytes, _ := os.ReadFile(promptLog)
	if !strings.Contains(string(pBytes), "Git-Aware Retry Context") || !strings.Contains(string(pBytes), "feat: partial work before verify") {
		t.Fatalf("expected git-aware retry prompt with prior commit on call 3, got:\n%s", string(pBytes))
	}
}

func waitRunTerminal(t *testing.T, st *store.Store, runID, wantStatus string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		r, err := st.GetRun(context.Background(), runID)
		if err == nil && (r.Status == domain.RunCompleted || r.Status == domain.RunFailed || r.Status == domain.RunCancelled) {
			if r.Status != wantStatus {
				t.Fatalf("run %s finished with status %s, want %s", runID, r.Status, wantStatus)
			}
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for run %s", runID)
}

func TestRepoNativePlaybookRunsWithoutGlobalCopy(t *testing.T) {
	ctx := context.Background()
	repoDir := initRuntimeRepo(t)
	tmp := t.TempDir()
	mockBin := filepath.Join(tmp, "mock-agy-repo-pb")
	script := `#!/usr/bin/env bash
set -euo pipefail
if [[ "$*" == *"--input-format"* ]]; then
  IFS= read -r _ || true
fi
echo '{"event":"result","result":{"conversation_id":"c-repo","status":"SUCCESS","response":"repo-native ok","usage":{"input_tokens":50,"output_tokens":10}}}'
`
	if err := os.WriteFile(mockBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	// Write playbook ONLY inside <repo>/.ao/playbooks/repo-only-pb.yaml (NOT in global catalog / Engine.playbooks!)
	pbDir := filepath.Join(repoDir, ".ao", "playbooks")
	if err := os.MkdirAll(pbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pbYAML := `api_version: ao/v1
id: repo-only-pb
name: Repo Only Playbook
workspace_mode: project_dir
orchestrator:
  enabled: false
roles:
  worker:
    label: Worker
    mention: "@worker"
    model: gemini-helium-high
stages:
  - id: run_it
    kind: pod
    role: worker
    prompt: Run repo-native check
    pod:
      mode: single
      guardrails:
        timeout_sec: 60
`
	if err := os.WriteFile(filepath.Join(pbDir, "repo-only-pb.yaml"), []byte(pbYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Intentionally pass empty Playbooks map to Engine!
	eng := NewEngine(EngineOpts{
		Store:     st,
		Config:    &config.Config{DataDir: tmp, AgyBinary: mockBin},
		Playbooks: map[string]playbook.Playbook{},
		Tracer:    telemetry.NewTracer(telemetry.TracerOpts{Store: st}),
	})

	rm := domain.Room{PlaybookID: "repo-only-pb", Title: "repo-native-room", Status: domain.RoomIntake, WorkspaceMode: domain.WorkspaceProjectDir, RepoPath: repoDir}
	if err := st.CreateRoom(ctx, &rm); err != nil {
		t.Fatal(err)
	}
	run, err := eng.StartRun(ctx, rm.ID, domain.TriggerInitialDAG, "go")
	if err != nil {
		t.Fatalf("StartRun should resolve repo-native playbook without global copy: %v", err)
	}
	waitRunTerminal(t, st, run.ID, domain.RunCompleted)

	// StartBatch dry-run must also resolve repo-only-pb directly from repoDir/.ao/playbooks/
	detail, err := eng.StartBatch(ctx, BatchStartRequest{
		PlaybookID: "repo-only-pb",
		RepoPath:   repoDir,
		DryRun:     true,
		Items:      []BatchItemSpec{{Key: "K1", Title: "Item 1"}},
	})
	if err != nil || detail.Batch.TotalItems != 1 {
		t.Fatalf("StartBatch dry-run should resolve repo-native playbook directly: detail=%+v err=%v", detail, err)
	}
}
