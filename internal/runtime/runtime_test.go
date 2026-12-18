package runtime

import (
	"context"
	"os"
	"os/exec"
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

func initRuntimeRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@local"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	_ = os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "src", "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, ".env"), []byte("KEEP=1\n"), 0o644)
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	return dir
}

func TestPodScopeViolationRollbackRetryAndZeroTrustVerify(t *testing.T) {
	repoDir := initRuntimeRepo(t)
	tmp := t.TempDir()
	counterFile := filepath.Join(tmp, "attempts.txt")
	mockBin := filepath.Join(tmp, "mock-agy")

	// Attempt 1 writes to forbidden .env (caught by Scope Guard + rolled back)
	// Attempt 2 writes cleanly inside src/main.go and passes Zero-Trust Verify (`grep -q OK src/main.go`)
	script := `#!/usr/bin/env bash
set -euo pipefail
cnt=0
if [ -f "` + counterFile + `" ]; then cnt=$(cat "` + counterFile + `"); fi
cnt=$((cnt + 1))
echo "$cnt" > "` + counterFile + `"
if [[ "$*" == *"--input-format"* ]]; then IFS= read -r _line || true; fi
echo '{"event":"init","conversation_id":"pod-conv-retry-'$cnt'","init":{"model":"gemini-4-neon-high"}}'
if [ "$cnt" -eq 1 ]; then
  echo "BAD=hack" >> .env
  echo '{"event":"result","result":{"conversation_id":"pod-conv-retry-1","status":"SUCCESS","response":"attempted env mutation"}}'
else
  echo '// OK' >> src/main.go
  echo '{"event":"result","result":{"conversation_id":"pod-conv-retry-2","status":"SUCCESS","response":"updated src/main.go safely"}}'
fi
`
	if err := os.WriteFile(mockBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	pb := playbook.Playbook{
		APIVersion:    "ao/v1",
		ID:            "test-guardrail",
		Name:          "Guardrail Test",
		WorkspaceMode: domain.WorkspaceProjectDir,
		Roles: map[string]playbook.Role{
			"builder": {Label: "Builder", Mention: "@builder", Model: "gemini-4-neon-high"},
		},
		Stages: []playbook.Stage{{
			ID:               "build",
			Kind:             "pod",
			Title:            "Build Scoped",
			Role:             "builder",
			ProducesArtifact: "dossier",
			Pod: &playbook.PodConfig{
				Mode:       domain.PodModeSingle,
				Workspace:  domain.AgyWorkspaceInherit,
				MaxRetries: 2,
				Guardrails: domain.PodGuardrails{
					AllowedPaths:     []string{"src/**"},
					ProtectedPaths:   []string{".env*"},
					OnScopeViolation: domain.ScopeViolationRollbackAndFail,
					VerifyCommands:   []string{"grep -q OK src/main.go"},
					TimeoutSec:       30,
				},
			},
			Prompt: "Update src/main.go",
		}},
	}
	playbook.NormalizeDefaults(&pb)

	cfg := &config.Config{DataDir: tmp, AgyBinary: mockBin}
	tr := telemetry.NewTracer(telemetry.TracerOpts{Store: st, TracesDir: filepath.Join(tmp, "traces")})
	eng := NewEngine(EngineOpts{
		Store:     st,
		Config:    cfg,
		Playbooks: map[string]playbook.Playbook{pb.ID: pb},
		Tracer:    tr,
	})

	rm := domain.Room{PlaybookID: pb.ID, Title: "Test Scope Retry", WorkspaceMode: domain.WorkspaceProjectDir, RepoPath: repoDir}
	if err := st.CreateRoom(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	run, err := eng.StartRun(context.Background(), rm.ID, domain.TriggerInitialDAG, "run")
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		r, _ := st.GetRun(context.Background(), run.ID)
		if r.Status == domain.RunCompleted || r.Status == domain.RunFailed {
			if r.Status != domain.RunCompleted {
				t.Fatalf("expected run COMPLETED after retry, got %s", r.Status)
			}
			break
		}
		time.Sleep(40 * time.Millisecond)
	}

	detail, _ := st.GetRoomDetail(context.Background(), rm.ID)
	if len(detail.GuardrailReports) != 2 {
		t.Fatalf("expected 2 guardrail reports (fail then pass), got %d", len(detail.GuardrailReports))
	}
	if detail.GuardrailReports[0].Passed || !detail.GuardrailReports[1].Passed {
		t.Fatalf("unexpected guardrail reports progression: %+v", detail.GuardrailReports)
	}
	envBytes, _ := os.ReadFile(filepath.Join(repoDir, ".env"))
	if string(envBytes) != "KEEP=1\n" {
		t.Fatalf("expected .env rolled back, got %q", string(envBytes))
	}
}

func TestHybridHITLFastAndSuspendResume(t *testing.T) {
	tmp := t.TempDir()
	resumeLog := filepath.Join(tmp, "resume.log")
	mockBin := filepath.Join(tmp, "mock-agy")
	script := `#!/usr/bin/env bash
echo "$@" >> "` + resumeLog + `"
echo '{"event":"init","conversation_id":"conv-hitl-1","init":{"model":"gemini-4-neon-high"}}'
echo '{"event":"result","result":{"conversation_id":"conv-hitl-1","status":"SUCCESS","response":"resumed and finished"}}'
`
	if err := os.WriteFile(mockBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := &config.Config{DataDir: tmp, AgyBinary: mockBin}
	eng := NewEngine(EngineOpts{Store: st, Config: cfg})

	rm := domain.Room{PlaybookID: "controlled-feature-factory", Title: "HITL Test", WorkspaceMode: domain.WorkspaceScratchRO}
	_ = st.CreateRoom(context.Background(), &rm)
	run := domain.Run{RoomID: rm.ID, TriggerKind: domain.TriggerExternalSession, Status: domain.RunRunning}
	_ = st.CreateRun(context.Background(), &run)

	// 1. Fast inline approval test
	doneCh := make(chan HITLResult, 1)
	go func() {
		res, _ := eng.HITL().RequestHITLWithDuration(context.Background(), HITLRequest{
			RoomID:            rm.ID,
			RunID:             run.ID,
			AgyConversationID: "conv-fast-1",
			Title:             "Fast Confirm",
			QuestionMD:        "Proceed?",
		}, 2*time.Second)
		doneCh <- res
	}()
	time.Sleep(40 * time.Millisecond)
	cps, _ := st.ListHITLCheckpoints(context.Background(), rm.ID)
	if len(cps) != 1 {
		t.Fatalf("expected 1 checkpoint")
	}
	_, err = eng.HITL().Resolve(context.Background(), cps[0].ID, "Approve", "go ahead", false)
	if err != nil {
		t.Fatal(err)
	}
	fastRes := <-doneCh
	if fastRes.Status != "approved" {
		t.Fatalf("expected inline approved, got %+v", fastRes)
	}

	// 2. Short wait timeout -> suspend_waiting_hitl -> delayed approval triggers `agy --resume`
	suspRes, err := eng.HITL().RequestHITLWithDuration(context.Background(), HITLRequest{
		RoomID:            rm.ID,
		RunID:             run.ID,
		AgyConversationID: "conv-hitl-1",
		Title:             "Deploy Gate",
		QuestionMD:        "Approve release?",
	}, 60*time.Millisecond)
	if err != nil || suspRes.Status != "suspended_waiting_hitl" {
		t.Fatalf("expected suspended_waiting_hitl, got %+v (%v)", suspRes, err)
	}

	_, err = eng.HITL().Resolve(context.Background(), suspRes.CheckpointID, "Approve", "ship now", false)
	if err != nil {
		t.Fatal(err)
	}
	// Wait briefly for async onAutoResume goroutine to run mock-agy --resume
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(resumeLog); err == nil && strings.Contains(string(b), "--resume conv-hitl-1") {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("expected agy --resume conv-hitl-1 to be invoked on delayed HITL approval")
}

func TestCrossModelIsolatedReviewLoopNeutralContext(t *testing.T) {
	repoDir := initRuntimeRepo(t)
	tmp := t.TempDir()
	revPromptLog := filepath.Join(tmp, "rev_prompt.txt")
	mockBin := filepath.Join(tmp, "mock-agy")
	script := `#!/usr/bin/env bash
set -euo pipefail
all_args="$*"
if [[ "$all_args" == *"--input-format"* ]]; then
  read -r first_line || true
  echo '{"event":"init","conversation_id":"conv-build-1","init":{"model":"gemini-4-neon-high"}}'
  echo '// build done' >> src/main.go
  echo '{"event":"result","result":{"conversation_id":"conv-build-1","status":"SUCCESS","response":"built feature X"}}'
else
  echo "$all_args" >> "` + revPromptLog + `"
  echo '{"event":"init","conversation_id":"conv-rev-1","init":{"model":"claude-sonnet-5-5-high"}}'
  echo '{"event":"result","result":{"conversation_id":"conv-rev-1","status":"SUCCESS","response":"APPROVE — isolated review verified"}}'
fi
`
	if err := os.WriteFile(mockBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	st, _ := store.Open(":memory:")
	defer st.Close()

	pb := playbook.Playbook{
		APIVersion:    "ao/v1",
		ID:            "test-review",
		Name:          "Review Isolation Test",
		WorkspaceMode: domain.WorkspaceProjectDir,
		SharedContext: &playbook.SharedContextConfig{
			InitialSeedMD: "INTERNAL_BUILDER_RATIONALE_ONLY",
		},
		Roles: map[string]playbook.Role{
			"builder":  {Label: "Builder", Mention: "@builder", Model: "gemini-4-neon-high"},
			"reviewer": {Label: "Reviewer", Mention: "@reviewer", Model: "claude-sonnet-5-5-high", ReadOnly: true},
		},
		Stages: []playbook.Stage{
			{
				ID: "build", Kind: "pod", Role: "builder", ProducesArtifact: "impl", Prompt: "Build X",
				Pod: &playbook.PodConfig{Mode: domain.PodModeSingle, Guardrails: domain.PodGuardrails{AllowedPaths: []string{"src/**"}}},
			},
			{
				ID: "review", Kind: "review_loop", DependsOn: []string{"build"}, MaxLoops: 1,
				ReviewerRole: "reviewer", AuthorRole: "builder", TargetArtifact: "impl",
			},
		},
	}
	playbook.NormalizeDefaults(&pb)

	eng := NewEngine(EngineOpts{
		Store:     st,
		Config:    &config.Config{DataDir: tmp, AgyBinary: mockBin},
		Playbooks: map[string]playbook.Playbook{pb.ID: pb},
	})
	rm := domain.Room{PlaybookID: pb.ID, Title: "Isolated Review", WorkspaceMode: domain.WorkspaceProjectDir, RepoPath: repoDir}
	_ = st.CreateRoom(context.Background(), &rm)
	run, err := eng.StartRun(context.Background(), rm.ID, domain.TriggerInitialDAG, "start")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		r, _ := st.GetRun(context.Background(), run.ID)
		if r.Status == domain.RunCompleted || r.Status == domain.RunFailed {
			if r.Status != domain.RunCompleted {
				t.Fatalf("expected COMPLETED, got %s", r.Status)
			}
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	revPromptBytes, _ := os.ReadFile(revPromptLog)
	if !strings.Contains(string(revPromptBytes), "--sandbox") {
		t.Fatalf("expected isolated reviewer to run with --sandbox, got %q", string(revPromptBytes))
	}
	if strings.Contains(string(revPromptBytes), "INTERNAL_BUILDER_RATIONALE_ONLY") {
		t.Fatalf("expected PlaybookSeed/internal builder rationale excluded from neutral reviewer context")
	}
}

func TestAutonomousMultiSliceBackwardLoopAndCap(t *testing.T) {
	runLoopTest := func(t *testing.T, initialSlices int, maxLoops int, wantVersions int, expectUncheckedRemain bool) {
		t.Helper()
		repoDir := initRuntimeRepo(t)
		tmp := t.TempDir()
		mockBin := filepath.Join(tmp, "mock-agy")
		script := `#!/usr/bin/env bash
set -euo pipefail
payload=""
if [[ "$*" == *"--input-format"* ]]; then
  IFS= read -r payload || true
else
  payload="$*"
fi
if [ ! -f ROADMAP.md ]; then
  : > ROADMAP.md
  for i in $(seq 1 ` + fmtInt(initialSlices) + `); do
    echo "- [ ] Slice $i" >> ROADMAP.md
  done
fi
echo '{"event":"init","conversation_id":"conv-loop-'$RANDOM'","init":{"model":"gemini-4-neon-high"}}'
if grep -q "build_slice" .agents/rules/ao-pod-contract.md 2>/dev/null; then
  python3 -c '
p = "ROADMAP.md"
s = open(p).read()
open(p, "w").write(s.replace("- [ ]", "- [x]", 1))
'
  echo '{"event":"result","result":{"conversation_id":"conv-loop-build","status":"SUCCESS","response":"Built and checked off one slice."}}'
elif grep -q "final_report" .agents/rules/ao-pod-contract.md 2>/dev/null; then
  echo '{"event":"result","result":{"conversation_id":"conv-loop-final","status":"SUCCESS","response":"Final delivery report ready."}}'
else
  echo '{"event":"result","result":{"conversation_id":"conv-loop-plan","status":"SUCCESS","response":"Planned next unchecked slice."}}'
fi
`
		if err := os.WriteFile(mockBin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}

		st, err := store.Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()

		pb := playbook.Playbook{
			APIVersion:    "ao/v1",
			ID:            "auto-loop-pb",
			Name:          "Autonomous Loop PB",
			WorkspaceMode: domain.WorkspaceProjectDir,
			Roles: map[string]playbook.Role{
				"planner": {Label: "Planner", Mention: "@planner", Model: "gemini-4-carbon-high"},
				"builder": {Label: "Builder", Mention: "@builder", Model: "gemini-4-neon-high"},
			},
			Stages: []playbook.Stage{
				{
					ID: "plan_slice", Kind: "pod", Role: "planner",
					Pod: &playbook.PodConfig{Mode: domain.PodModeSingle, Guardrails: domain.PodGuardrails{AllowedPaths: []string{"ROADMAP.md"}}},
					Prompt: "Plan next slice",
				},
				{
					ID: "build_slice", Kind: "pod", DependsOn: []string{"plan_slice"}, Role: "builder", ProducesArtifact: "slice_dossier",
					Pod: &playbook.PodConfig{Mode: domain.PodModeSingle, Guardrails: domain.PodGuardrails{AllowedPaths: []string{"ROADMAP.md"}}},
					Prompt: "Build slice",
				},
				{
					ID: "more_slices_gate", Kind: "command_gate", DependsOn: []string{"build_slice"},
					Cmd: "grep -q '^- \\[ \\]' ROADMAP.md", MaxLoops: maxLoops, OnPass: "plan_slice", OnFail: "final_report",
				},
				{
					ID: "final_report", Kind: "pod", DependsOn: []string{"more_slices_gate"}, Role: "planner", ProducesArtifact: "final_report",
					Pod: &playbook.PodConfig{Mode: domain.PodModeSingle, Guardrails: domain.PodGuardrails{ReadOnly: true}},
					Prompt: "Compile final report",
				},
			},
		}
		playbook.NormalizeDefaults(&pb)

		eng := NewEngine(EngineOpts{
			Store:     st,
			Config:    &config.Config{DataDir: tmp, AgyBinary: mockBin},
			Playbooks: map[string]playbook.Playbook{pb.ID: pb},
		})
		rm := domain.Room{PlaybookID: pb.ID, Title: "Loop Room", WorkspaceMode: domain.WorkspaceProjectDir, RepoPath: repoDir}
		_ = st.CreateRoom(context.Background(), &rm)
		run, err := eng.StartRun(context.Background(), rm.ID, domain.TriggerInitialDAG, "run")
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			r, _ := st.GetRun(context.Background(), run.ID)
			if r.Status == domain.RunCompleted || r.Status == domain.RunFailed {
				if r.Status != domain.RunCompleted {
					t.Fatalf("expected COMPLETED, got %s", r.Status)
				}
				break
			}
			time.Sleep(40 * time.Millisecond)
		}

		detail, _ := st.GetRoomDetail(context.Background(), rm.ID)
		dossierCount := 0
		finalCount := 0
		for _, a := range detail.Artifacts {
			if a.ArtifactKey == "slice_dossier" {
				dossierCount++
			}
			if a.ArtifactKey == "final_report" {
				finalCount++
			}
		}
		if dossierCount != wantVersions || finalCount != 1 {
			t.Fatalf("expected %d slice_dossier versions & 1 final_report, got dossier=%d final=%d", wantVersions, dossierCount, finalCount)
		}
		rmBytes, _ := os.ReadFile(filepath.Join(repoDir, "ROADMAP.md"))
		hasUnchecked := strings.Contains(string(rmBytes), "- [ ]")
		if hasUnchecked != expectUncheckedRemain {
			t.Fatalf("ROADMAP.md unchecked mismatch (want=%v, got=%v):\n%s", expectUncheckedRemain, hasUnchecked, string(rmBytes))
		}
	}

	t.Run("exits_cleanly_when_all_slices_done", func(t *testing.T) {
		runLoopTest(t, 2, 5, 2, false)
	})
	t.Run("respects_max_loops_cap", func(t *testing.T) {
		runLoopTest(t, 4, 1, 2, true)
	})
}

func fmtInt(v int) string {
	return string(rune('0' + v))
}
