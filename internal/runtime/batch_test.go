package runtime

import (
	"context"
	"encoding/json"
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

func TestComputeBatchWavesAndOverlap(t *testing.T) {
	items := []BatchItemSpec{
		{Key: "A", Title: "A", DependsOn: []string{"DONE_0"}},
		{Key: "B", Title: "B"},
		{Key: "C", Title: "C", DependsOn: []string{"A", "B"}},
		{Key: "D", Title: "D", DependsOn: []string{"C"}},
	}
	res, waves, err := ComputeBatchWaves(items, []string{"DONE_0"})
	if err != nil {
		t.Fatalf("ComputeBatchWaves: %v", err)
	}
	if waves != 3 {
		t.Fatalf("expected 3 waves, got %d", waves)
	}
	waveMap := map[string]int{}
	for _, it := range res {
		waveMap[it.ItemKey] = it.WaveIndex
	}
	if waveMap["A"] != 1 || waveMap["B"] != 1 || waveMap["C"] != 2 || waveMap["D"] != 3 {
		t.Fatalf("unexpected wave assignments: %+v", waveMap)
	}

	// Cycle detection
	_, _, err = ComputeBatchWaves([]BatchItemSpec{
		{Key: "X", DependsOn: []string{"Y"}},
		{Key: "Y", DependsOn: []string{"X"}},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected cycle error, got %v", err)
	}

	// Path overlap ignores explicitly configured shared paths while detecting unignored collisions.
	if !hasPathOverlap([]string{"data/cultivation_rules.json", "src/A/**"}, []string{"data/cultivation_rules.json", "src/B/**"}) {
		t.Fatalf("expected shared path without ignored list to count as overlapping")
	}
	if hasPathOverlap(
		[]string{"openspec/tuning-queue.json", "data/cultivation_rules.json", "src/TDAH.Domain/Alchemy/**"},
		[]string{"openspec/tuning-queue.json", "data/cultivation_rules.json", "src/TDAH.Domain/Forging/**"},
		[]string{"openspec/tuning-queue.json", "data/cultivation_rules.json"},
	) {
		t.Fatalf("expected disjoint domain slices with configured ignored paths not to overlap")
	}
	if !hasPathOverlap([]string{"src/TDAH.Domain/Combat/**"}, []string{"src/TDAH.Domain/Combat/Engine.cs"}) {
		t.Fatalf("expected parent dir glob and child file to overlap")
	}
}

func TestBatchWaveExecutionAutoMergeQueueSyncAndCascadeSkip(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(filepath.Join(repo, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "T"},
		{"config", "user.email", "t@local"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}

	queuePath := filepath.Join(repo, "openspec", "tuning-queue.json")
	queueJSON := `{
  "version": 1,
  "repo": "test/repo",
  "items": [
    {
      "id": "TUNE-00",
      "batch": "b1",
      "change_id": "tune-00-base",
      "title": "Already done",
      "status": "done",
      "depends_on": []
    },
    {
      "id": "TUNE-01",
      "batch": "b1",
      "change_id": "tune-01-alpha",
      "title": "Wave 1 Alpha",
      "status": "pending",
      "depends_on": ["TUNE-00"],
      "expected_paths": ["alpha.txt"],
      "vars": {"file": "alpha.txt", "content": "alpha_ok"}
    },
    {
      "id": "TUNE-02",
      "batch": "b1",
      "change_id": "tune-02-beta",
      "title": "Wave 1 Beta",
      "status": "pending",
      "depends_on": [],
      "expected_paths": ["beta.txt"],
      "vars": {"file": "beta.txt", "content": "beta_ok"}
    },
    {
      "id": "TUNE-03",
      "batch": "b1",
      "change_id": "tune-03-gamma",
      "title": "Wave 2 Gamma (depends on 01+02)",
      "status": "pending",
      "depends_on": ["TUNE-01", "TUNE-02"],
      "expected_paths": ["gamma.txt"],
      "vars": {"file": "gamma.txt", "content": "gamma_ok"}
    },
    {
      "id": "TUNE-04",
      "batch": "b1",
      "change_id": "tune-04-fail",
      "title": "Wave 1 Intentional Fail",
      "status": "pending",
      "depends_on": [],
      "expected_paths": ["fail.txt"],
      "vars": {"fail": "yes"}
    },
    {
      "id": "TUNE-05",
      "batch": "b1",
      "change_id": "tune-05-blocked",
      "title": "Wave 2 Blocked by 04",
      "status": "pending",
      "depends_on": ["TUNE-04"],
      "expected_paths": ["blocked.txt"]
    }
  ]
}
`
	if err := os.WriteFile(queuePath, []byte(queueJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-m", "init repo with queue"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}

	// Playbook with a pure 0-token System 0 command_gate that writes {{vars.file}} or fails if vars.fail==yes,
	// plus verifies Wave 2 sees alpha.txt & beta.txt merged onto main before Wave 2 starts.
	pb := playbook.Playbook{
		APIVersion:    "ao/v1",
		ID:            "batch-gate-pb",
		Name:          "Batch Gate PB",
		WorkspaceMode: domain.WorkspaceGitWorktree,
		Stages: []playbook.Stage{
			{
				ID:   "work",
				Kind: "command_gate",
				Cmd: `if [ "{{vars.fail}}" = "yes" ]; then echo FAIL_INTENTIONAL; exit 1; fi
if [ "{{vars.item_key}}" = "TUNE-03" ]; then test -f alpha.txt && test -f beta.txt || exit 2; fi
echo "{{vars.content}}" > "{{vars.file}}" && git add "{{vars.file}}" && git commit -m "feat: {{vars.item_key}}"`,
				TimeoutSec: 30,
			},
		},
	}

	cfg := &config.Config{DataDir: tmp, PlaybooksDir: filepath.Join(tmp, "playbooks")}
	tr := telemetry.NewTracer(telemetry.TracerOpts{Store: st, TracesDir: filepath.Join(tmp, "traces")})
	eng := NewEngine(EngineOpts{Store: st, Config: cfg, Playbooks: map[string]playbook.Playbook{pb.ID: pb}, Tracer: tr})

	detail, err := eng.StartBatch(ctx, BatchStartRequest{
		PlaybookID:     pb.ID,
		Title:          "Test Wave Run",
		RepoPath:       repo,
		QueueFile:      queuePath,
		MaxConcurrency: 2,
	})
	if err != nil {
		t.Fatalf("StartBatch: %v", err)
	}
	if detail.Batch.TotalWaves != 2 || detail.Batch.TotalItems != 5 {
		t.Fatalf("expected 2 waves & 5 pending items, got waves=%d items=%d", detail.Batch.TotalWaves, detail.Batch.TotalItems)
	}

	deadline := time.Now().Add(20 * time.Second)
	var finalDetail domain.BatchDetail
	for time.Now().Before(deadline) {
		d, gerr := st.GetBatchDetail(ctx, detail.Batch.ID)
		if gerr != nil {
			t.Fatal(gerr)
		}
		finalDetail = d
		if d.Batch.Status == domain.BatchCompleted || d.Batch.Status == domain.BatchPartialFailed || d.Batch.Status == domain.BatchFailed {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	if finalDetail.Batch.Status != domain.BatchPartialFailed {
		t.Fatalf("expected PARTIAL_FAILED (3 ok, 1 fail, 1 skipped), got %s (%+v)", finalDetail.Batch.Status, finalDetail.Items)
	}
	byKey := map[string]domain.BatchItem{}
	for _, it := range finalDetail.Items {
		byKey[it.ItemKey] = it
	}
	for _, okKey := range []string{"TUNE-01", "TUNE-02", "TUNE-03"} {
		it := byKey[okKey]
		if it.Status != domain.BatchItemSucceeded || it.MergeSHA == "" || it.RoomID == "" {
			t.Fatalf("expected %s SUCCEEDED with mergeSHA & roomID, got %+v", okKey, it)
		}
	}
	if byKey["TUNE-04"].Status != domain.BatchItemFailed {
		t.Fatalf("expected TUNE-04 FAILED, got %+v", byKey["TUNE-04"])
	}
	if byKey["TUNE-05"].Status != domain.BatchItemSkipped {
		t.Fatalf("expected TUNE-05 SKIPPED, got %+v", byKey["TUNE-05"])
	}

	// Confirm merged files and queue statuses in main repo
	for _, fname := range []string{"alpha.txt", "beta.txt", "gamma.txt"} {
		if _, err := os.Stat(filepath.Join(repo, fname)); err != nil {
			t.Fatalf("expected merged file %s in repo: %v", fname, err)
		}
	}
	updatedQBytes, _ := os.ReadFile(queuePath)
	var parsedQ struct {
		Items []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Commit string `json:"completed_commit"`
		} `json:"items"`
	}
	if err := json.Unmarshal(updatedQBytes, &parsedQ); err != nil {
		t.Fatal(err)
	}
	qStatus := map[string]string{}
	qCommit := map[string]string{}
	for _, qi := range parsedQ.Items {
		qStatus[qi.ID] = qi.Status
		qCommit[qi.ID] = qi.Commit
	}
	if qStatus["TUNE-01"] != "done" || qStatus["TUNE-02"] != "done" || qStatus["TUNE-03"] != "done" || qStatus["TUNE-04"] != "pending" {
		t.Fatalf("unexpected synced queue statuses: %+v", qStatus)
	}
	if qCommit["TUNE-01"] == "" || qCommit["TUNE-03"] == "" {
		t.Fatalf("expected completed_commit populated in queue, got %+v", qCommit)
	}

	// Verify ListBatchRuns populates completedItems & failedItems
	runsList, err := st.ListBatchRuns(ctx, "", 10)
	if err != nil || len(runsList) != 1 || runsList[0].CompletedItems != 3 || runsList[0].FailedItems != 2 {
		t.Fatalf("expected CompletedItems=3 FailedItems=2 in ListBatchRuns, got %+v (err=%v)", runsList, err)
	}
}

func TestBatchResolvePodHandlesMergeConflictAndCommitTemplate(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "T"},
		{"config", "user.email", "t@local"},
	} {
		if _, err := runGitCmd(ctx, repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(repo, "shared.txt"), []byte("header\n"), 0o644)
	_, _ = runGitCmd(ctx, repo, "add", "-A")
	_, _ = runGitCmd(ctx, repo, "commit", "-m", "init")

	mockBin := filepath.Join(tmp, "mock-agy-resolve")
	script := `#!/usr/bin/env bash
set -euo pipefail
LINE=""
if [[ "$*" == *"--input-format"* ]]; then
  IFS= read -r LINE || true
fi
if echo "$LINE" | grep -q 'Resolve ONLY the git merge conflicts'; then
  printf "header\nfrom-A\nfrom-B\n" > shared.txt
  git add shared.txt
  git commit --no-edit >/dev/null
  echo '{"event":"result","result":{"conversation_id":"c-res","status":"SUCCESS","response":"resolved conflict","usage":{"input_tokens":40,"output_tokens":10}}}'
  exit 0
fi
if echo "$LINE" | grep -q 'ITEM_A'; then
  printf "header\nfrom-A\n" > shared.txt
  git add shared.txt
  git commit -m "feat: A (#101)" >/dev/null
else
  printf "header\nfrom-B\n" > shared.txt
  git add shared.txt
  git commit -m "feat: B (#102)" >/dev/null
fi
echo '{"event":"result","result":{"conversation_id":"c-item","status":"SUCCESS","response":"ok","usage":{"input_tokens":50,"output_tokens":10}}}'
`
	if err := os.WriteFile(mockBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	orchOff := false
	pb := playbook.Playbook{
		APIVersion:    "ao/v1",
		ID:            "resolve-pb",
		Name:          "Resolve Test",
		WorkspaceMode: domain.WorkspaceGitWorktree,
		Orchestrator:  playbook.OrchestratorConfig{Enabled: &orchOff},
		Batch: &playbook.BatchPolicyConfig{
			MergeCommitTemplate: "merge({{item.change_id}}): integrate (Closes #{{item.github_issue}})",
			PostMergeVerify:     []string{"test -f shared.txt"},
			OnMergeConflict:     "resolve_pod",
			ResolverModel:       "gemini-helium-high",
		},
		Roles: map[string]playbook.Role{
			"builder": {Label: "Builder", Mention: "@builder", Model: "gemini-helium-high"},
		},
		Stages: []playbook.Stage{
			{ID: "work", Kind: "pod", Role: "builder", Prompt: "{{room.title}}", Pod: &playbook.PodConfig{Mode: domain.PodModeSingle, Guardrails: domain.PodGuardrails{TimeoutSec: 60}}},
		},
	}

	eng := NewEngine(EngineOpts{
		Store:     st,
		Config:    &config.Config{DataDir: tmp, AgyBinary: mockBin},
		Playbooks: map[string]playbook.Playbook{pb.ID: pb},
		Tracer:    telemetry.NewTracer(telemetry.TracerOpts{Store: st}),
	})
	autoTrue := true
	avoidFalse := false
	detail, err := eng.StartBatch(ctx, BatchStartRequest{
		PlaybookID:       pb.ID,
		RepoPath:         repo,
		BaseBranch:       "main",
		MaxConcurrency:   2,
		AutoMerge:        &autoTrue,
		AvoidPathOverlap: &avoidFalse,
		Items: []BatchItemSpec{
			{Key: "A", Title: "ITEM_A", Prompt: "ITEM_A", Vars: map[string]string{"change_id": "chg-a", "github_issue": "101"}},
			{Key: "B", Title: "ITEM_B", Prompt: "ITEM_B", Vars: map[string]string{"change_id": "chg-b", "github_issue": "102"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(20 * time.Second)
	var final domain.BatchDetail
	for time.Now().Before(deadline) {
		d, _ := st.GetBatchDetail(ctx, detail.Batch.ID)
		final = d
		if d.Batch.Status == domain.BatchCompleted || d.Batch.Status == domain.BatchPartialFailed || d.Batch.Status == domain.BatchFailed {
			break
		}
		time.Sleep(60 * time.Millisecond)
	}
	if final.Batch.Status != domain.BatchCompleted || final.Batch.CompletedItems != 2 || final.Batch.FailedItems != 0 {
		t.Fatalf("expected COMPLETED with resolve_pod merging both conflicting items, got status=%s items=%+v", final.Batch.Status, final.Items)
	}
	content, _ := os.ReadFile(filepath.Join(repo, "shared.txt"))
	if !strings.Contains(string(content), "from-A") || !strings.Contains(string(content), "from-B") {
		t.Fatalf("expected merged shared.txt containing both from-A and from-B, got %q", string(content))
	}
	logOut, _ := runGitCmd(ctx, repo, "log", "--oneline", "-n", "5")
	if !strings.Contains(logOut, "Closes #101") || !strings.Contains(logOut, "Closes #102") {
		t.Fatalf("expected custom merge commit templates in git log, got:\n%s", logOut)
	}
}

func TestUniversalQueueNonGitBatchAndWaitingHITL(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// 1. Universal Queue JSON (PRD / Jira / GitHub / Azure DevOps) + non-git project_dir
	nonGitDir := t.TempDir()
	queueDir := filepath.Join(nonGitDir, ".ao", "queues")
	if err := os.MkdirAll(queueDir, 0o755); err != nil {
		t.Fatal(err)
	}
	queueFile := filepath.Join(queueDir, "prd-work.json")
	queuePayload := map[string]any{
		"items": []map[string]any{
			{
				"id":          "PRD-1",
				"title":       "Draft onboarding PRD",
				"source_type": "confluence",
				"source_url":  "https://wiki.example.com/pages/101",
				"description": "Define onboarding requirements",
				"goal":        "Publish draft spec",
				"status":      "pending",
			},
			{
				"id":          "JIRA-42",
				"title":       "Map auth roles",
				"source_type": "jira",
				"source_url":  "https://jira.example.com/browse/JIRA-42",
				"depends_on":  []string{"PRD-1"},
				"status":      "pending",
			},
		},
	}
	qBytes, _ := json.MarshalIndent(queuePayload, "", "  ")
	if err := os.WriteFile(queueFile, qBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	specs, pre, err := LoadBatchItemsFromQueueFile(queueFile, QueueLoadOptions{})
	if err != nil || len(pre) != 0 || len(specs) != 2 {
		t.Fatalf("LoadBatchItemsFromQueueFile: specs=%d pre=%d err=%v", len(specs), len(pre), err)
	}
	if specs[0].SourceType != "confluence" || specs[0].SourceURL != "https://wiki.example.com/pages/101" {
		t.Fatalf("unexpected source metadata on PRD-1: %+v", specs[0])
	}
	if strings.Contains(specs[0].Prompt, "needs_balancesim") {
		t.Fatalf("expected generic PRD prompt to omit tuning-specific flags, got:\n%s", specs[0].Prompt)
	}
	if !strings.Contains(specs[0].Prompt, "https://wiki.example.com/pages/101") || !strings.Contains(specs[0].Prompt, "Define onboarding requirements") {
		t.Fatalf("expected source URL and description in prompt, got:\n%s", specs[0].Prompt)
	}

	fastPB := playbook.Playbook{
		ID:            "fast_pb",
		Name:          "Fast Check",
		WorkspaceMode: domain.WorkspaceProjectDir,
		Stages: []playbook.Stage{
			{ID: "check", Kind: "command_gate", Cmd: "echo ok", TimeoutSec: 10},
		},
	}
	hitlPB := playbook.Playbook{
		ID:            "hitl_pb",
		Name:          "HITL Gate",
		WorkspaceMode: domain.WorkspaceProjectDir,
		Stages: []playbook.Stage{
			{ID: "approve", Kind: "hitl_gate", Title: "Approve PRD"},
		},
	}
	cfg := &config.Config{DataDir: t.TempDir()}
	tr := telemetry.NewTracer(telemetry.TracerOpts{Store: st})
	eng := NewEngine(EngineOpts{
		Store:     st,
		Config:    cfg,
		Playbooks: map[string]playbook.Playbook{"fast_pb": fastPB, "hitl_pb": hitlPB},
		Tracer:    tr,
	})

	// 2. Non-git Batch auto-downgrades git_worktree -> project_dir and marks queue items done on disk
	ngDetail, err := eng.StartBatch(ctx, BatchStartRequest{
		PlaybookID:     "fast_pb",
		Title:          "Non-git PRD batch",
		RepoPath:       nonGitDir,
		WorkspaceMode:  domain.WorkspaceGitWorktree,
		QueueFile:      queueFile,
		MaxConcurrency: 2,
	})
	if err != nil {
		t.Fatalf("StartBatch non-git: %v", err)
	}
	if ngDetail.Batch.WorkspaceMode != domain.WorkspaceProjectDir || ngDetail.Batch.AutoMerge {
		t.Fatalf("expected non-git downgrade to project_dir with autoMerge=false, got mode=%s autoMerge=%v", ngDetail.Batch.WorkspaceMode, ngDetail.Batch.AutoMerge)
	}
	ngFinal := waitBatchDone(t, st, ngDetail.Batch.ID, 10*time.Second)
	if ngFinal.Batch.Status != domain.BatchCompleted || ngFinal.Batch.CompletedItems != 2 {
		t.Fatalf("expected non-git batch COMPLETED (2 items), got status=%s completed=%d items=%+v", ngFinal.Batch.Status, ngFinal.Batch.CompletedItems, ngFinal.Items)
	}
	updatedQ, _ := os.ReadFile(queueFile)
	if strings.Count(string(updatedQ), `"status": "done"`) != 2 {
		t.Fatalf("expected both queue items marked done on disk, got:\n%s", string(updatedQ))
	}

	// 3. Batch WAITING_HITL releases concurrency=1 slot so B completes while A waits; C waits until A is approved
	hitlDetail, err := eng.StartBatch(ctx, BatchStartRequest{
		PlaybookID:     "fast_pb",
		Title:          "HITL Slot Release Batch",
		RepoPath:       nonGitDir,
		MaxConcurrency: 1,
		Items: []BatchItemSpec{
			{Key: "A", Title: "Needs Approval", SourceType: "jira", SourceURL: "https://jira.example.com/browse/A", PlaybookID: "hitl_pb"},
			{Key: "B", Title: "Independent Fast", SourceType: "github", SourceURL: "https://github.com/org/repo/issues/2", PlaybookID: "fast_pb"},
			{Key: "C", Title: "Depends on A", DependsOn: []string{"A"}, PlaybookID: "fast_pb"},
		},
	})
	if err != nil {
		t.Fatalf("StartBatch HITL: %v", err)
	}

	// Wait until A is WAITING_HITL AND B is SUCCEEDED (proves slot release!)
	deadline := time.Now().Add(10 * time.Second)
	var roomAID string
	for time.Now().Before(deadline) {
		d, _ := st.GetBatchDetail(ctx, hitlDetail.Batch.ID)
		byKey := map[string]domain.BatchItem{}
		for _, it := range d.Items {
			byKey[it.ItemKey] = it
		}
		if byKey["A"].Status == domain.BatchItemWaitingHITL && byKey["B"].Status == domain.BatchItemSucceeded {
			if byKey["C"].Status != domain.BatchItemPending {
				t.Fatalf("expected dependent C to stay PENDING while A waits HITL, got %s", byKey["C"].Status)
			}
			roomAID = byKey["A"].RoomID
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if roomAID == "" {
		d, _ := st.GetBatchDetail(ctx, hitlDetail.Batch.ID)
		t.Fatalf("expected A=WAITING_HITL and B=SUCCEEDED with maxConcurrency=1, got items=%+v", d.Items)
	}
	if d, _ := st.GetBatchRun(ctx, hitlDetail.Batch.ID); d.FailedItems != 0 {
		t.Fatalf("expected WAITING_HITL NOT counted as failed, got failedItems=%d", d.FailedItems)
	}

	// Approve A's checkpoint -> A finishes -> C runs and completes
	cps, err := st.ListHITLCheckpoints(ctx, roomAID)
	if err != nil || len(cps) == 0 {
		t.Fatalf("expected HITL checkpoint on room A, got %v err=%v", cps, err)
	}
	if _, err := eng.HITL().Resolve(ctx, cps[0].ID, "Approved", "ship it", false); err != nil {
		t.Fatalf("resolve HITL: %v", err)
	}

	hitlFinal := waitBatchDone(t, st, hitlDetail.Batch.ID, 10*time.Second)
	if hitlFinal.Batch.Status != domain.BatchCompleted || hitlFinal.Batch.CompletedItems != 3 || hitlFinal.Batch.FailedItems != 0 {
		t.Fatalf("expected HITL batch COMPLETED (3 items), got status=%s items=%+v", hitlFinal.Batch.Status, hitlFinal.Items)
	}
}

func waitBatchDone(t *testing.T, st *store.Store, batchID string, timeout time.Duration) domain.BatchDetail {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(timeout)
	var final domain.BatchDetail
	for time.Now().Before(deadline) {
		d, _ := st.GetBatchDetail(ctx, batchID)
		final = d
		if d.Batch.Status == domain.BatchCompleted || d.Batch.Status == domain.BatchPartialFailed || d.Batch.Status == domain.BatchFailed {
			return d
		}
		time.Sleep(40 * time.Millisecond)
	}
	return final
}
