package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/mcp"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/runtime"
	"agy-orchestrator/internal/server"
	"agy-orchestrator/internal/store"
	"agy-orchestrator/internal/telemetry"
)

func initE2ERepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "E2E"},
		{"config", "user.email", "e2e@local"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "app.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Protected Root Doc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-m", "initial commit"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	return dir
}

func setupTestStack(t *testing.T, agyBin string, extraPlaybooks ...playbook.Playbook) (*httptest.Server, *store.Store, *runtime.Engine) {
	t.Helper()
	tmp := t.TempDir()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := &config.Config{
		Port:         3095,
		DataDir:      tmp,
		SecretsPath:  filepath.Join(tmp, "secrets.env"),
		PlaybooksDir: filepath.Join(tmp, "playbooks"),
		SkillsDir:    filepath.Join(tmp, "skills"),
		AgyBinary:    agyBin,
		AgyBrainDir:  filepath.Join(tmp, "brain"),
	}
	byID, _, err := playbook.LoadCatalog(cfg.PlaybooksDir)
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	for _, pb := range extraPlaybooks {
		playbook.NormalizeDefaults(&pb)
		if err := playbook.SaveFile(filepath.Join(cfg.PlaybooksDir, pb.ID+".yaml"), pb); err != nil {
			t.Fatalf("SaveFile %s: %v", pb.ID, err)
		}
		byID[pb.ID] = pb
	}

	tr := telemetry.NewTracer(telemetry.TracerOpts{Store: st, TracesDir: filepath.Join(tmp, "traces")})
	eng := runtime.NewEngine(runtime.EngineOpts{Store: st, Config: cfg, Playbooks: byID, Tracer: tr})
	mcpSrv := mcp.NewServer(mcp.ServerOptions{Store: st, Engine: eng, Config: cfg})
	srv := server.NewServer(server.Deps{
		Config:    cfg,
		Store:     st,
		Engine:    eng,
		MCPServer: mcpSrv,
		Tracer:    tr,
		Playbooks: byID,
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, st, eng
}

func TestE2EControlledPodGuardrailHITLAndExport(t *testing.T) {
	repoDir := initE2ERepo(t)
	tmp := t.TempDir()
	argsLog := filepath.Join(tmp, "agy-args.log")
	counterFile := filepath.Join(tmp, "attempts.txt")
	mockAgy := filepath.Join(tmp, "mock-agy")

	script := `#!/usr/bin/env bash
set -euo pipefail
echo "$*" >> "` + argsLog + `"
if [[ "$*" == *"--input-format"* ]]; then
  IFS= read -r _stdin_line || true
fi
if [[ "$*" == *"--resume"* ]]; then
  echo '{"event":"init","conversation_id":"conv-hybrid-1","init":{"model":"gemini-4-neon-high"}}'
  echo '{"event":"result","result":{"conversation_id":"conv-hybrid-1","status":"SUCCESS","response":"resumed cleanly after HITL"}}'
  exit 0
fi
if [[ "$*" == *"--sandbox"* ]]; then
  echo '{"event":"init","conversation_id":"conv-review-1","init":{"model":"claude-sonnet-5-5-high"}}'
  echo '{"event":"result","result":{"conversation_id":"conv-review-1","status":"SUCCESS","response":"APPROVE — sandboxed review clean"}}'
  exit 0
fi
cnt=0
if [ -f "` + counterFile + `" ]; then cnt=$(cat "` + counterFile + `"); fi
cnt=$((cnt + 1))
echo "$cnt" > "` + counterFile + `"
echo '{"event":"init","conversation_id":"conv-build-'$cnt'","init":{"model":"gemini-4-neon-high"}}'
if [ "$cnt" -eq 1 ]; then
  echo "unauthorized edit" >> README.md
  echo '{"event":"result","result":{"conversation_id":"conv-build-1","status":"SUCCESS","response":"Attempt 1 edited README.md"}}'
else
  cat > src/feature.go <<'EOF'
package main

func Feature() int { return 42 }
EOF
  echo '{"event":"result","result":{"conversation_id":"conv-build-2","status":"SUCCESS","response":"# Delivery Report\nImplemented src/feature.go safely."}}'
fi
`
	if err := os.WriteFile(mockAgy, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	pb := playbook.Playbook{
		APIVersion:    "ao/v1",
		ID:            "e2e-governed",
		Name:          "E2E Governed Factory",
		WorkspaceMode: domain.WorkspaceProjectDir,
		Roles: map[string]playbook.Role{
			"builder":  {Label: "Builder", Mention: "@builder", Model: "gemini-4-neon-high"},
			"reviewer": {Label: "Reviewer", Mention: "@reviewer", Model: "claude-sonnet-5-5-high", ReadOnly: true},
		},
		Stages: []playbook.Stage{
			{
				ID:               "build",
				Kind:             "pod",
				Title:            "Scoped Build",
				Role:             "builder",
				ProducesArtifact: "delivery_report",
				Pod: &playbook.PodConfig{
					Mode:       domain.PodModeSingle,
					Workspace:  domain.AgyWorkspaceInherit,
					MaxRetries: 2,
					Guardrails: domain.PodGuardrails{
						AllowedPaths:     []string{"src/**"},
						ProtectedPaths:   []string{"README.md"},
						OnScopeViolation: domain.ScopeViolationRollbackAndFail,
						VerifyCommands:   []string{"test -f src/feature.go"},
						TimeoutSec:       30,
					},
				},
				Prompt: "Implement feature in src/feature.go",
			},
			{
				ID:        "review",
				Kind:      "pod",
				Title:     "Isolated Read-Only Review",
				DependsOn: []string{"build"},
				Role:      "reviewer",
				Pod: &playbook.PodConfig{
					Mode:      domain.PodModeSingle,
					Workspace: domain.AgyWorkspaceInherit,
					Guardrails: domain.PodGuardrails{
						ReadOnly:         true,
						OnScopeViolation: domain.ScopeViolationRollbackAndFail,
						TimeoutSec:       30,
					},
				},
				Prompt: "Audit src/feature.go read-only",
			},
			{
				ID:        "approve_gate",
				Kind:      "hitl_gate",
				Title:     "Human Release Gate",
				DependsOn: []string{"review"},
			},
		},
	}

	ts, _, eng := setupTestStack(t, mockAgy, pb)

	// 1. Create room and auto-start run via HTTP REST
	createPayload, _ := json.Marshal(map[string]any{
		"playbookId":    pb.ID,
		"title":         "E2E Feature Delivery",
		"repoPath":      repoDir,
		"workspaceMode": domain.WorkspaceProjectDir,
		"prompt":        "Implement Feature()",
		"autoStart":     true,
	})
	resp, err := http.Post(ts.URL+"/api/rooms", "application/json", bytes.NewReader(createPayload))
	if err != nil {
		t.Fatalf("POST /api/rooms: %v", err)
	}
	var created struct {
		Room domain.Room `json:"room"`
		Run  domain.Run  `json:"run"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&created)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || created.Room.ID == "" {
		t.Fatalf("expected 201 room created, got %d (%+v)", resp.StatusCode, created)
	}

	// 2. Poll until run pauses at WAITING_HITL gate
	var detail domain.RoomDetail
	deadline := time.Now().Add(10 * time.Second)
	paused := false
	for time.Now().Before(deadline) {
		r, err := http.Get(ts.URL + "/api/rooms/" + created.Room.ID)
		if err == nil {
			_ = json.NewDecoder(r.Body).Decode(&detail)
			_ = r.Body.Close()
			if len(detail.Runs) > 0 && detail.Runs[len(detail.Runs)-1].Status == domain.RunWaitingHITL && len(detail.HitlCheckpoints) > 0 {
				paused = true
				break
			}
			if len(detail.Runs) > 0 && detail.Runs[len(detail.Runs)-1].Status == domain.RunFailed {
				t.Fatalf("run failed unexpectedly: %+v", detail.Messages)
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !paused {
		t.Fatalf("run never reached WAITING_HITL (runs=%+v checkpoints=%+v)", detail.Runs, detail.HitlCheckpoints)
	}

	// Verify Scope Guard rolled back attempt 1 (README.md) and passed attempt 2 (src/feature.go)
	if len(detail.GuardrailReports) < 3 {
		t.Fatalf("expected >= 3 guardrail reports (fail build, pass build, pass review), got %d", len(detail.GuardrailReports))
	}
	if detail.GuardrailReports[0].Passed || !strings.Contains(strings.Join(detail.GuardrailReports[0].RolledBackPaths, ","), "README.md") {
		t.Fatalf("expected first guardrail report to roll back README.md, got %+v", detail.GuardrailReports[0])
	}
	if !detail.GuardrailReports[1].Passed || !detail.GuardrailReports[1].VerifyPassed {
		t.Fatalf("expected retry guardrail + Zero-Trust Verify to pass, got %+v", detail.GuardrailReports[1])
	}
	readmeBytes, _ := os.ReadFile(filepath.Join(repoDir, "README.md"))
	if string(readmeBytes) != "# Protected Root Doc\n" {
		t.Fatalf("README.md should be rolled back cleanly, got %q", string(readmeBytes))
	}
	argsText, _ := os.ReadFile(argsLog)
	if !strings.Contains(string(argsText), "--sandbox") {
		t.Fatalf("expected --sandbox flag on isolated reviewer Pod, args: %s", string(argsText))
	}

	// 3. Resolve HITL gate checkpoint via /decisions and wait for COMPLETED
	cpID := detail.HitlCheckpoints[0].ID
	decPayload, _ := json.Marshal(map[string]any{
		"checkpointId": cpID,
		"decision":     "Approve",
		"note":         "Ship E2E",
	})
	decResp, err := http.Post(ts.URL+"/api/rooms/"+created.Room.ID+"/decisions", "application/json", bytes.NewReader(decPayload))
	if err != nil || decResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /decisions failed: err=%v resp=%v", err, decResp)
	}
	_ = decResp.Body.Close()

	completed := false
	deadline = time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		r, err := http.Get(ts.URL + "/api/rooms/" + created.Room.ID)
		if err == nil {
			_ = json.NewDecoder(r.Body).Decode(&detail)
			_ = r.Body.Close()
			if len(detail.Runs) > 0 && detail.Runs[len(detail.Runs)-1].Status == domain.RunCompleted {
				completed = true
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !completed {
		t.Fatalf("expected COMPLETED after resolving HITL gate, got runs=%+v", detail.Runs)
	}

	// 4. Verify Hybrid HITL suspend-timeout -> agy --resume via REST /decisions
	suspRes, err := eng.HITL().RequestHITLWithDuration(context.Background(), runtime.HITLRequest{
		RoomID:            created.Room.ID,
		RunID:             created.Run.ID,
		AgyConversationID: "conv-hybrid-1",
		Title:             "Hybrid Resume Gate",
		QuestionMD:        "Confirm follow-up resume?",
	}, 40*time.Millisecond)
	if err != nil || suspRes.Status != "suspended_waiting_hitl" {
		t.Fatalf("expected suspended_waiting_hitl, got %+v (%v)", suspRes, err)
	}
	resPayload, _ := json.Marshal(map[string]any{
		"checkpointId": suspRes.CheckpointID,
		"decision":     "Approve",
		"note":         "Resume conv-hybrid-1",
	})
	rDec, err := http.Post(ts.URL+"/api/rooms/"+created.Room.ID+"/decisions", "application/json", bytes.NewReader(resPayload))
	if err != nil || rDec.StatusCode != http.StatusOK {
		t.Fatalf("POST hybrid /decisions failed: %v", err)
	}
	_ = rDec.Body.Close()

	resumed := false
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		b, _ := os.ReadFile(argsLog)
		if strings.Contains(string(b), "--resume conv-hybrid-1") {
			resumed = true
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !resumed {
		b, _ := os.ReadFile(argsLog)
		t.Fatalf("expected mock-agy called with --resume conv-hybrid-1, args log:\n%s", string(b))
	}

	// 5. Verify HTML View Report export
	expResp, err := http.Get(ts.URL + "/api/rooms/" + created.Room.ID + "/artifacts/delivery_report/export?format=html")
	if err != nil || expResp.StatusCode != http.StatusOK {
		t.Fatalf("GET export HTML failed: %v", err)
	}
	var htmlBuf bytes.Buffer
	_, _ = htmlBuf.ReadFrom(expResp.Body)
	_ = expResp.Body.Close()
	if !strings.Contains(htmlBuf.String(), "AGY ORCHESTRATOR VIEW REPORT") || !strings.Contains(htmlBuf.String(), "src/feature.go") {
		t.Fatalf("unexpected exported HTML:\n%s", htmlBuf.String())
	}
}

func TestE2EMCPSetupProject(t *testing.T) {
	ts, _, _ := setupTestStack(t, "agy")
	repo := initE2ERepo(t)

	pbYAML := `api_version: ao/v1
id: e2e-repo-pb
name: E2E Repo Playbook
workspace_mode: project_dir
roles:
  builder:
    archetype: scoped-builder
    model: gemini-4-neon-high
    skills: [ao-pod-discipline]
stages:
  - id: build
    kind: pod
    role: builder
    pod:
      mode: single
      guardrails:
        allowed_paths: ["src/**"]
        verify_commands: ["test -f src/app.go"]
    prompt: Build feature
`
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "ao_execute",
			"arguments": map[string]any{
				"scope": "studio",
				"code": `return ao.setupProject({
					repoPath: ` + fmt.Sprintf("%q", repo) + `,
					playbookYaml: ` + fmt.Sprintf("%q", pbYAML) + `,
					customSkills: {
						"e2e-skill": "---\nname: e2e-skill\n---\n# E2E Skill\n"
					}
				});`,
			},
		},
	})
	resp, err := http.Post(ts.URL+"/mcp", "application/json", bytes.NewReader(body))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /mcp ao_setup_project failed: %v", err)
	}
	_ = resp.Body.Close()

	for _, rel := range []string{
		".ao/playbooks/e2e-repo-pb.yaml",
		".agents/agents/builder/agent.md",
		".agents/skills/e2e-skill/SKILL.md",
		".git/info/exclude",
	} {
		if _, err := os.Stat(filepath.Join(repo, rel)); err != nil {
			t.Fatalf("expected %s to exist after ao_setup_project: %v", rel, err)
		}
	}
	excBytes, _ := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	if !strings.Contains(string(excBytes), ".agents/rules/ao-pod-contract.md") {
		t.Fatalf("expected runtime exclude patterns in .git/info/exclude, got:\n%s", string(excBytes))
	}
}

func TestE2EImportRealWorkmeshPlaybook(t *testing.T) {
	var raw []byte
	if wmPath := strings.TrimSpace(os.Getenv("AO_WORKMESH_PLAYBOOK_SAMPLE")); wmPath != "" {
		if b, err := os.ReadFile(wmPath); err == nil {
			raw = b
		}
	}
	if len(raw) == 0 {
		raw = []byte(`id: e2e-workmesh-sample
name: E2E Workmesh Sample
workspace_mode: git_worktree
roles:
  intake:
    label: Intake Analyst
    mention: "@intake"
    profile: codex
  builder:
    label: Builder
    mention: "@builder"
    profile: agy
    can_write_artifacts: [release_notes]
  reviewer:
    label: Reviewer
    mention: "@reviewer"
    profile: claude
    skills: [adversarial-reviewer]
stages:
  - id: audit
    kind: sequential
    role: intake
    prompt: Audit workspace scope.
  - id: implement
    kind: parallel
    depends_on: [audit]
    tasks:
      - role: builder
        produces_artifact: release_notes
        prompt: Implement requested slice.
  - id: review
    kind: review_loop
    depends_on: [implement]
    reviewer_role: reviewer
    author_role: builder
    target_artifact: release_notes
    max_loops: 2
  - id: approve
    kind: hitl_gate
    depends_on: [review]
    requires_explicit_approval_for: [local_merge]
`)
	}
	ts, _, _ := setupTestStack(t, "agy")

	payload, _ := json.Marshal(map[string]any{
		"yaml": string(raw),
		"save": false,
	})
	resp, err := http.Post(ts.URL+"/api/settings/import-workmesh", "application/json", bytes.NewReader(payload))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/settings/import-workmesh failed: err=%v resp=%v", err, resp)
	}
	var out struct {
		Playbook playbook.Playbook `json:"playbook"`
		Notes    []string          `json:"notes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if err := playbook.Validate(out.Playbook); err != nil {
		t.Fatalf("converted playbook failed validation: %v", err)
	}
	if len(out.Playbook.Roles) == 0 || len(out.Playbook.Stages) == 0 {
		t.Fatalf("expected non-empty roles/stages, got %+v", out.Playbook)
	}
}
