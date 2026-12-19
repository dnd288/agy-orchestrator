package runtime

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/gate"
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

func TestWatchStageDedupeTriggerNowAndDeltaArtifact(t *testing.T) {
	repoDir := initRuntimeRepo(t)
	statusFile := filepath.Join(repoDir, "status.json")
	_ = os.WriteFile(statusFile, []byte(`{"reviews":[],"statusCheckRollup":{"state":"PENDING"}}`), 0o644)

	tmp := t.TempDir()
	mockBin := filepath.Join(tmp, "mock-agy")
	script := `#!/usr/bin/env bash
set -euo pipefail
if [[ "$*" == *"--input-format"* ]]; then IFS= read -r _line || true; fi
echo '{"event":"init","conversation_id":"pod-after-watch","init":{"model":"gemini-4-neon-high"}}'
echo '// watched' >> src/main.go
echo '{"event":"result","result":{"conversation_id":"pod-after-watch","status":"SUCCESS","response":"Handled delta safely"}}'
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
		ID:            "watch-trigger-pb",
		Name:          "Watch Trigger PB",
		WorkspaceMode: domain.WorkspaceProjectDir,
		Roles: map[string]playbook.Role{
			"builder": {Label: "Builder", Mention: "@builder", Model: "gemini-4-neon-high"},
		},
		Stages: []playbook.Stage{
			{
				ID:   "wait_feedback",
				Kind: "watch",
				Watch: &playbook.WatchConfig{
					Command:     "cat status.json",
					Interval:    "30s",
					Timeout:     "5m",
					MaxPolls:    10,
					ItemKeyPath: "reviews.#.id",
					TriggerWhen: "len(new_items) > 0 || statusCheckRollup.state == 'FAILURE'",
					Mode:        "once",
					OnTimeout:   "fail",
				},
			},
			{
				ID:        "handle_delta",
				Kind:      "pod",
				DependsOn: []string{"wait_feedback"},
				Role:      "builder",
				Pod: &playbook.PodConfig{
					Mode: domain.PodModeSingle,
					Guardrails: domain.PodGuardrails{
						AllowedPaths: []string{"src/**"},
					},
				},
				Prompt: "Process delta:\n{{artifact.wait_feedback_delta}}",
			},
		},
	}
	playbook.NormalizeDefaults(&pb)

	var evMu sync.Mutex
	var evTypes []string
	tr := telemetry.NewTracer(telemetry.TracerOpts{Store: st, TracesDir: filepath.Join(tmp, "traces")})
	eng := NewEngine(EngineOpts{
		Store:     st,
		Config:    &config.Config{DataDir: tmp, AgyBinary: mockBin},
		Playbooks: map[string]playbook.Playbook{pb.ID: pb},
		Tracer:    tr,
		EmitEvent: func(ev domain.SSEEvent) {
			evMu.Lock()
			evTypes = append(evTypes, ev.Type)
			evMu.Unlock()
		},
	})

	rm := domain.Room{PlaybookID: pb.ID, Title: "Watch Test", WorkspaceMode: domain.WorkspaceProjectDir, RepoPath: repoDir}
	_ = st.CreateRoom(context.Background(), &rm)
	run, err := eng.StartRun(context.Background(), rm.ID, domain.TriggerInitialDAG, "start watch")
	if err != nil {
		t.Fatal(err)
	}

	// Wait for poll #1 to record WATCHING cursor
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		wc, _ := st.GetWatchCursor(context.Background(), run.ID, "wait_feedback")
		if wc != nil && wc.PollCount >= 1 && wc.Status == domain.WatchStatusWatching {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Inject new review item and wake immediately via TriggerWatchNow
	_ = os.WriteFile(statusFile, []byte(`{"reviews":[{"id":"rev_1","body":"fix lint"}],"statusCheckRollup":{"state":"SUCCESS"}}`), 0o644)
	if !eng.TriggerWatchNow(rm.ID, "wait_feedback") {
		t.Fatalf("expected TriggerWatchNow to wake active watch stage")
	}

	deadline = time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		r, _ := st.GetRun(context.Background(), run.ID)
		if r.Status == domain.RunCompleted || r.Status == domain.RunFailed {
			if r.Status != domain.RunCompleted {
				t.Fatalf("expected COMPLETED, got %s", r.Status)
			}
			break
		}
		time.Sleep(30 * time.Millisecond)
	}

	wc, err := st.GetWatchCursor(context.Background(), run.ID, "wait_feedback")
	if err != nil || wc == nil || wc.Status != domain.WatchStatusTriggered || wc.PollCount != 2 || wc.DeltaCount != 1 {
		t.Fatalf("unexpected watch cursor after trigger: %+v (%v)", wc, err)
	}
	deltaBytes, err := os.ReadFile(filepath.Join(repoDir, ".ao", "artifacts", "wait_feedback_delta.json"))
	if err != nil || !strings.Contains(string(deltaBytes), "rev_1") {
		t.Fatalf("missing or unexpected delta file: err=%v body=%s", err, string(deltaBytes))
	}
	detail, _ := st.GetRoomDetail(context.Background(), rm.ID)
	if len(detail.GuardrailReports) != 1 || !detail.GuardrailReports[0].Passed {
		t.Fatalf("expected downstream pod guardrail to pass cleanly with .ao/artifacts excluded: %+v", detail.GuardrailReports)
	}
	evMu.Lock()
	joinedEvents := strings.Join(evTypes, ",")
	evMu.Unlock()
	if !strings.Contains(joinedEvents, "watch.tick") || !strings.Contains(joinedEvents, "watch.triggered") {
		t.Fatalf("expected watch.tick and watch.triggered SSE events, got %s", joinedEvents)
	}
}

func TestWatchStageCrashResumeAndTimeouts(t *testing.T) {
	t.Run("crash_recovery_preserves_seen_keys", func(t *testing.T) {
		repoDir := initRuntimeRepo(t)
		statusFile := filepath.Join(repoDir, "status.json")
		_ = os.WriteFile(statusFile, []byte(`{"reviews":[{"id":"rev_old"}]}`), 0o644)

		tmp := t.TempDir()
		mockBin := filepath.Join(tmp, "mock-agy")
		_ = os.WriteFile(mockBin, []byte("#!/usr/bin/env bash\nexit 0\n"), 0o755)

		st, _ := store.Open(":memory:")
		defer st.Close()

		pb := playbook.Playbook{
			APIVersion:    "ao/v1",
			ID:            "watch-resume-pb",
			Name:          "Watch Resume",
			WorkspaceMode: domain.WorkspaceProjectDir,
			Roles:         map[string]playbook.Role{"builder": {Label: "B"}},
			Stages: []playbook.Stage{{
				ID:   "wait_pr",
				Kind: "watch",
				Watch: &playbook.WatchConfig{
					Command:     "cat status.json",
					Interval:    "20s",
					Timeout:     "5m",
					MaxPolls:    20,
					ItemKeyPath: "reviews.#.id",
					TriggerWhen: "len(new_items) > 0",
				},
			}},
		}
		playbook.NormalizeDefaults(&pb)
		eng := NewEngine(EngineOpts{
			Store:     st,
			Config:    &config.Config{DataDir: tmp, AgyBinary: mockBin},
			Playbooks: map[string]playbook.Playbook{pb.ID: pb},
		})
		rm := domain.Room{PlaybookID: pb.ID, Title: "Crash Recovery", WorkspaceMode: domain.WorkspaceProjectDir, RepoPath: repoDir}
		_ = st.CreateRoom(context.Background(), &rm)
		run := domain.Run{RoomID: rm.ID, TriggerKind: domain.TriggerInitialDAG, Status: domain.RunInterrupted}
		_ = st.CreateRun(context.Background(), &run)

		// Pre-seed cursor from before crash with rev_old already seen
		_ = st.UpsertWatchCursor(context.Background(), &domain.WatchCursor{
			RunID:      run.ID,
			StageID:    "wait_pr",
			RoomID:     rm.ID,
			PollCount:  5,
			MaxPolls:   20,
			SeenKeys:   []string{domain.SHA256Hex("rev_old")},
			NextPollAt: time.Now().UTC().Format(time.RFC3339Nano),
			ExpiresAt:  time.Now().UTC().Add(5 * time.Minute).Format(time.RFC3339Nano),
			Status:     domain.WatchStatusWatching,
		})

		if _, err := eng.ResumeRun(context.Background(), rm.ID, run.ID, "resume"); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			wc, _ := st.GetWatchCursor(context.Background(), run.ID, "wait_pr")
			if wc != nil && wc.PollCount >= 6 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		wcMid, _ := st.GetWatchCursor(context.Background(), run.ID, "wait_pr")
		if wcMid == nil || wcMid.Status != domain.WatchStatusWatching {
			t.Fatalf("expected rev_old to be deduped after crash resume, got %+v", wcMid)
		}

		// Add rev_new and trigger
		_ = os.WriteFile(statusFile, []byte(`{"reviews":[{"id":"rev_old"},{"id":"rev_new"}]}`), 0o644)
		eng.TriggerWatchNow(rm.ID, "wait_pr")

		deadline = time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			r, _ := st.GetRun(context.Background(), run.ID)
			if r.Status == domain.RunCompleted {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		wcEnd, _ := st.GetWatchCursor(context.Background(), run.ID, "wait_pr")
		if wcEnd == nil || wcEnd.Status != domain.WatchStatusTriggered || wcEnd.DeltaCount != 1 {
			t.Fatalf("expected deltaCount=1 for rev_new only, got %+v", wcEnd)
		}
	})

	runTimeoutMode := func(t *testing.T, mode string) (*store.Store, *Engine, domain.Room, domain.Run) {
		t.Helper()
		repoDir := initRuntimeRepo(t)
		_ = os.WriteFile(filepath.Join(repoDir, "empty.json"), []byte(`{"items":[]}`), 0o644)
		tmp := t.TempDir()
		mockBin := filepath.Join(tmp, "mock-agy")
		script := `#!/usr/bin/env bash
if [[ "$*" == *"--input-format"* ]]; then IFS= read -r _line || true; fi
echo '{"event":"init","conversation_id":"pod-after-skip","init":{"model":"gemini-4-neon-high"}}'
echo '{"event":"result","result":{"conversation_id":"pod-after-skip","status":"SUCCESS","response":"continued"}}'
`
		_ = os.WriteFile(mockBin, []byte(script), 0o755)
		st, _ := store.Open(":memory:")
		pb := playbook.Playbook{
			APIVersion:    "ao/v1",
			ID:            "watch-to-" + mode,
			Name:          "Timeout " + mode,
			WorkspaceMode: domain.WorkspaceProjectDir,
			Roles:         map[string]playbook.Role{"builder": {Label: "B", ReadOnly: true}},
			Stages: []playbook.Stage{
				{
					ID:   "w1",
					Kind: "watch",
					Watch: &playbook.WatchConfig{
						Command:     "cat empty.json",
						Interval:    "15ms",
						Timeout:     "2s",
						MaxPolls:    1,
						ItemKeyPath: "items.#.id",
						TriggerWhen: "len(new_items) > 0",
						OnTimeout:   mode,
					},
				},
				{
					ID:        "after",
					Kind:      "pod",
					DependsOn: []string{"w1"},
					Role:      "builder",
					Prompt:    "Done",
				},
			},
		}
		playbook.NormalizeDefaults(&pb)
		eng := NewEngine(EngineOpts{Store: st, Config: &config.Config{DataDir: tmp, AgyBinary: mockBin}, Playbooks: map[string]playbook.Playbook{pb.ID: pb}})
		rm := domain.Room{PlaybookID: pb.ID, Title: "Timeout " + mode, WorkspaceMode: domain.WorkspaceProjectDir, RepoPath: repoDir}
		_ = st.CreateRoom(context.Background(), &rm)
		run, err := eng.StartRun(context.Background(), rm.ID, domain.TriggerInitialDAG, "go")
		if err != nil {
			t.Fatal(err)
		}
		return st, eng, rm, run
	}

	t.Run("on_timeout_fail", func(t *testing.T) {
		st, _, _, run := runTimeoutMode(t, "fail")
		defer st.Close()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			r, _ := st.GetRun(context.Background(), run.ID)
			if r.Status == domain.RunFailed {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("expected run FAILED on watch timeout")
	})

	t.Run("on_timeout_skip", func(t *testing.T) {
		st, _, _, run := runTimeoutMode(t, "skip")
		defer st.Close()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			r, _ := st.GetRun(context.Background(), run.ID)
			if r.Status == domain.RunCompleted {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("expected run COMPLETED after watch skip")
	})

	t.Run("on_timeout_suspend_and_skip_continue", func(t *testing.T) {
		st, eng, rm, run := runTimeoutMode(t, "suspend")
		defer st.Close()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			r, _ := st.GetRun(context.Background(), run.ID)
			if r.Status == domain.RunWaitingHITL {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		cps, _ := st.ListHITLCheckpoints(context.Background(), rm.ID)
		if len(cps) != 1 {
			t.Fatalf("expected 1 watch timeout HITL checkpoint, got %d", len(cps))
		}
		if _, err := eng.HITL().Resolve(context.Background(), cps[0].ID, "Skip & Continue", "move on", false); err != nil {
			t.Fatal(err)
		}
		deadline = time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			r, _ := st.GetRun(context.Background(), run.ID)
			if r.Status == domain.RunCompleted {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("expected run COMPLETED after Skip & Continue")
	})
}

func TestWatchStageLoopMode(t *testing.T) {
	repoDir := initRuntimeRepo(t)
	feedFile := filepath.Join(repoDir, "feed.json")
	_ = os.WriteFile(feedFile, []byte(`[{"id":"evt-1"}]`), 0o644)

	tmp := t.TempDir()
	mockBin := filepath.Join(tmp, "mock-agy")
	script := `#!/usr/bin/env bash
set -euo pipefail
if [[ "$*" == *"--input-format"* ]]; then IFS= read -r _line || true; fi
echo '{"event":"init","conversation_id":"pod-loop-'$RANDOM'","init":{"model":"gemini-4-neon-high"}}'
echo '[{"id":"evt-1"},{"id":"evt-2"}]' > feed.json
echo '{"event":"result","result":{"conversation_id":"pod-loop","status":"SUCCESS","response":"processed batch"}}'
`
	_ = os.WriteFile(mockBin, []byte(script), 0o755)
	st, _ := store.Open(":memory:")
	defer st.Close()

	pb := playbook.Playbook{
		APIVersion:    "ao/v1",
		ID:            "watch-loop-pb",
		Name:          "Watch Loop PB",
		WorkspaceMode: domain.WorkspaceProjectDir,
		Roles:         map[string]playbook.Role{"builder": {Label: "B"}},
		Stages: []playbook.Stage{
			{
				ID:       "watch_feed",
				Kind:     "watch",
				MaxLoops: 1,
				Watch: &playbook.WatchConfig{
					Command:     "cat feed.json",
					Interval:    "20ms",
					Timeout:     "2s",
					MaxPolls:    20,
					ItemKeyPath: "#.id",
					TriggerWhen: "len(new_items) > 0",
					Mode:        "loop",
				},
			},
			{
				ID:        "process_batch",
				Kind:      "pod",
				DependsOn: []string{"watch_feed"},
				Role:      "builder",
				Pod: &playbook.PodConfig{
					Mode: domain.PodModeSingle,
					Guardrails: domain.PodGuardrails{
						AllowedPaths: []string{"feed.json"},
					},
				},
				Prompt: "Process feed delta",
			},
		},
	}
	playbook.NormalizeDefaults(&pb)
	eng := NewEngine(EngineOpts{Store: st, Config: &config.Config{DataDir: tmp, AgyBinary: mockBin}, Playbooks: map[string]playbook.Playbook{pb.ID: pb}})
	rm := domain.Room{PlaybookID: pb.ID, Title: "Watch Loop", WorkspaceMode: domain.WorkspaceProjectDir, RepoPath: repoDir}
	_ = st.CreateRoom(context.Background(), &rm)
	run, err := eng.StartRun(context.Background(), rm.ID, domain.TriggerInitialDAG, "loop")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		r, _ := st.GetRun(context.Background(), run.ID)
		if r.Status == domain.RunCompleted || r.Status == domain.RunFailed {
			if r.Status != domain.RunCompleted {
				t.Fatalf("expected COMPLETED, got %s", r.Status)
			}
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	detail, _ := st.GetRoomDetail(context.Background(), rm.ID)
	if len(detail.PodTickets) != 2 {
		t.Fatalf("expected 2 PodTickets across 2 watch loop batches, got %d", len(detail.PodTickets))
	}
	arts, _ := st.ListArtifacts(context.Background(), rm.ID)
	if len(arts) != 2 || arts[1].Version != 2 {
		t.Fatalf("expected 2 versions of watch_feed_delta artifact, got %+v", arts)
	}
}

func TestAutoAnswerHITL3TierFunnelAndOverride(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	tmp := t.TempDir()
	eng := NewEngine(EngineOpts{
		Store:  st,
		Config: &config.Config{DataDir: tmp, AgyBinary: "agy"},
	})
	rm := domain.Room{PlaybookID: "controlled-feature-factory", Title: "Auto HITL Room", WorkspaceMode: domain.WorkspaceScratchRO}
	_ = st.CreateRoom(context.Background(), &rm)
	run := domain.Run{RoomID: rm.ID, TriggerKind: domain.TriggerExternalSession, Status: domain.RunRunning}
	_ = st.CreateRun(context.Background(), &run)

	_ = st.SaveSharedContextNextVersion(context.Background(), &domain.SharedContextSnapshot{
		RoomID:     rm.ID,
		RunID:      run.ID,
		Summary:    "Use SQLite WAL on port 3095.",
		RenderedMD: "All local state must use pure-Go SQLite WAL.\nServer runs on port 3095.",
		NeutralMD:  "All local state must use pure-Go SQLite WAL.",
	})

	triageCalls := 0
	var nextTriage gate.HITLTriageResult
	eng.HITL().SetTriageFunc(func(_ context.Context, _ gate.HITLTriageRequest) (gate.HITLTriageResult, error) {
		triageCalls++
		return nextTriage, nil
	})

	// 1. System 0 Hard Escalation on impact_level=high (0 triage calls)
	rHigh, err := eng.HITL().RequestHITLWithDuration(context.Background(), HITLRequest{
		RoomID:      rm.ID,
		RunID:       run.ID,
		StageID:     "build",
		Title:       "Storage Choice",
		QuestionMD:  "Which DB should we use?",
		ImpactLevel: domain.ImpactHigh,
	}, 20*time.Millisecond)
	if err != nil || rHigh.Status != "suspended_waiting_hitl" || rHigh.ResolvedBy != domain.HITLResolvedBySystem0Escalated {
		t.Fatalf("expected System 0 escalation on high impact, got %+v (%v)", rHigh, err)
	}
	if triageCalls != 0 {
		t.Fatalf("expected 0 System 1 triage calls on System 0 escalation, got %d", triageCalls)
	}

	// 2. System 0 Hard Escalation on sensitive keyword (.env / secret / scope)
	rKeyword, err := eng.HITL().RequestHITLWithDuration(context.Background(), HITLRequest{
		RoomID:      rm.ID,
		RunID:       run.ID,
		StageID:     "build",
		Title:       "Config question",
		QuestionMD:  "Should we update .env with a new secret?",
		ImpactLevel: domain.ImpactLow,
	}, 20*time.Millisecond)
	if err != nil || rKeyword.ResolvedBy != domain.HITLResolvedBySystem0Escalated || triageCalls != 0 {
		t.Fatalf("expected System 0 keyword escalation with 0 triage calls, got %+v (calls=%d)", rKeyword, triageCalls)
	}

	// 3. System 1 Low-confidence fallback (< 0.85) & missing evidence fallback
	nextTriage = gate.HITLTriageResult{
		Decision:      "AUTO_ANSWER",
		Confidence:    0.62,
		Answer:        "Maybe SQLite",
		EvidenceQuote: "SHARED_CONTEXT.md:L1",
	}
	rLowConf, _ := eng.HITL().RequestHITLWithDuration(context.Background(), HITLRequest{
		RoomID:      rm.ID,
		RunID:       run.ID,
		StageID:     "build",
		Title:       "DB Engine",
		QuestionMD:  "Which DB engine?",
		ImpactLevel: domain.ImpactLow,
	}, 20*time.Millisecond)
	if rLowConf.Status != "suspended_waiting_hitl" || rLowConf.ResolvedBy != domain.HITLResolvedByHuman {
		t.Fatalf("expected human escalation on low confidence, got %+v", rLowConf)
	}

	nextTriage = gate.HITLTriageResult{
		Decision:      "AUTO_ANSWER",
		Confidence:    0.96,
		Answer:        "Use port 3095",
		EvidenceQuote: "",
	}
	rNoQuote, _ := eng.HITL().RequestHITLWithDuration(context.Background(), HITLRequest{
		RoomID:      rm.ID,
		RunID:       run.ID,
		StageID:     "build",
		Title:       "Server Port",
		QuestionMD:  "Which HTTP port?",
		ImpactLevel: domain.ImpactLow,
	}, 20*time.Millisecond)
	if rNoQuote.Status != "suspended_waiting_hitl" {
		t.Fatalf("expected human escalation when evidence_quote is empty, got %+v", rNoQuote)
	}

	// 4. Successful System 1 Auto-Answer (2 times for stage "build"), then 3rd hits stage cap (=2)
	nextTriage = gate.HITLTriageResult{
		Decision:      "AUTO_ANSWER",
		Confidence:    0.94,
		Answer:        "Use pure-Go SQLite WAL",
		EvidenceQuote: "SHARED_CONTEXT.md:L1 - All local state must use pure-Go SQLite WAL.",
	}
	rAuto1, err := eng.HITL().RequestHITLWithDuration(context.Background(), HITLRequest{
		RoomID:      rm.ID,
		RunID:       run.ID,
		StageID:     "build",
		Title:       "DB Driver",
		QuestionMD:  "Which storage engine?",
		ImpactLevel: domain.ImpactLow,
	}, 20*time.Millisecond)
	if err != nil || rAuto1.Status != "auto_answered" || rAuto1.ResolvedBy != domain.HITLResolvedBySystem1Auto {
		t.Fatalf("expected auto_answered #1, got %+v (%v)", rAuto1, err)
	}
	rAuto2, err := eng.HITL().RequestHITLWithDuration(context.Background(), HITLRequest{
		RoomID:      rm.ID,
		RunID:       run.ID,
		StageID:     "build",
		Title:       "HTTP Port",
		QuestionMD:  "Which port should we bind?",
		ImpactLevel: domain.ImpactLow,
	}, 20*time.Millisecond)
	if err != nil || rAuto2.Status != "auto_answered" {
		t.Fatalf("expected auto_answered #2, got %+v (%v)", rAuto2, err)
	}

	callsBeforeCap := triageCalls
	rCap, err := eng.HITL().RequestHITLWithDuration(context.Background(), HITLRequest{
		RoomID:      rm.ID,
		RunID:       run.ID,
		StageID:     "build",
		Title:       "Third Question",
		QuestionMD:  "What log format?",
		ImpactLevel: domain.ImpactLow,
	}, 20*time.Millisecond)
	if err != nil || rCap.ResolvedBy != domain.HITLResolvedBySystem0Escalated || triageCalls != callsBeforeCap {
		t.Fatalf("expected System 0 cap escalation without triage call, got %+v", rCap)
	}

	// 5. OverrideResolution marks overridden_by_human=1, steers room, and creates pause checkpoint
	ovRes, ovCP, err := eng.HITL().OverrideResolution(context.Background(), rm.ID, rAuto1.ResolutionID, "Switch to Postgres", true)
	if err != nil || !ovRes.OverriddenByHuman || ovRes.Answer != "Switch to Postgres" || ovCP == nil {
		t.Fatalf("unexpected override result: res=%+v cp=%+v err=%v", ovRes, ovCP, err)
	}
	steers := eng.PollSteer(rm.ID)
	if len(steers) != 1 || !strings.Contains(steers[0], "Switch to Postgres") {
		t.Fatalf("expected steer note queued on override, got %+v", steers)
	}
}
