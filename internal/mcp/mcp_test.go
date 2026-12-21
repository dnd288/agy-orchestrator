package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/runtime"
	"agy-orchestrator/internal/store"
)

func callMCP(t *testing.T, srv *Server, id int, method string, params any) map[string]any {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	})
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("MCP HTTP status %d: %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode MCP response: %v", err)
	}
	return out
}

func callMCPTool(t *testing.T, srv *Server, id int, name string, args map[string]any) (string, bool) {
	t.Helper()
	resp := callMCP(t, srv, id, "tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	})
	res, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("expected result object from tools/call %s: %+v", name, resp)
	}
	isErr, _ := res["isError"].(bool)
	content := res["content"].([]any)
	txt := content[0].(map[string]any)["text"].(string)
	return txt, isErr
}

func setupTestMCPServer(t *testing.T) (*Server, *store.Store, *runtime.Engine, *config.Config, *bool) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	tmp := t.TempDir()
	cfg := &config.Config{
		Port:         3095,
		AOHome:       tmp,
		DataDir:      tmp,
		PlaybooksDir: filepath.Join(tmp, "playbooks"),
		SkillsDir:    filepath.Join(tmp, "skills"),
		AgyBinary:    "agy",
	}
	byID, _, _ := playbook.LoadCatalog(cfg.PlaybooksDir)
	eng := runtime.NewEngine(runtime.EngineOpts{Store: st, Config: cfg, Playbooks: byID})
	reloaded := false
	srv := NewServer(ServerOptions{
		Store:          st,
		Engine:         eng,
		Config:         cfg,
		ReloadCallback: func() error { reloaded = true; return nil },
	})
	return srv, st, eng, cfg, &reloaded
}

func TestCodeModeToolSurfaceAndHardCutover(t *testing.T) {
	srv, _, _, _, _ := setupTestMCPServer(t)

	initResp := callMCP(t, srv, 1, "initialize", map[string]any{})
	if initResp["error"] != nil {
		t.Fatalf("initialize error: %+v", initResp)
	}

	listResp := callMCP(t, srv, 2, "tools/list", nil)
	resObj := listResp["result"].(map[string]any)
	tools := resObj["tools"].([]any)
	if len(tools) != 4 {
		t.Fatalf("expected exactly 4 tools in Hybrid Code Mode, got %d", len(tools))
	}
	names := map[string]bool{}
	for _, raw := range tools {
		names[raw.(map[string]any)["name"].(string)] = true
	}
	for _, want := range []string{"ao_search", "ao_execute", "ao_run_gate", "ao_hitl"} {
		if !names[want] {
			t.Fatalf("missing tool %q in tools/list: %+v", want, names)
		}
	}

	// Hard cutover: legacy tool names must fail cleanly with actionable guidance
	for _, legacy := range []string{"ao_write_artifact", "ao_setup_project", "ao_ask_human", "ao_request_hitl"} {
		txt, isErr := callMCPTool(t, srv, 3, legacy, map[string]any{})
		if !isErr || !strings.Contains(txt, "ao_execute") || !strings.Contains(txt, "ao_search") {
			t.Fatalf("expected hard cutover error with ao_execute/ao_search guidance for %s, got (isErr=%v): %s", legacy, isErr, txt)
		}
	}

	// Resources & prompts still work
	promptsResp := callMCP(t, srv, 4, "prompts/get", map[string]any{
		"name":      "ao-setup-project",
		"arguments": map[string]any{"repo_path": "/tmp/demo"},
	})
	if promptsResp["error"] != nil {
		t.Fatalf("prompts/get error: %+v", promptsResp)
	}
}

func TestCodeModeSearchFilteringAndSchema(t *testing.T) {
	srv, _, _, _, _ := setupTestMCPServer(t)

	txt, isErr := callMCPTool(t, srv, 1, "ao_search", map[string]any{
		"category":        "pod",
		"query":           "writeArtifact",
		"include_recipes": false,
	})
	if isErr {
		t.Fatalf("ao_search failed: %s", txt)
	}
	if !strings.Contains(txt, "ao.writeArtifact") || strings.Contains(txt, "ao.setupProject") {
		t.Fatalf("unexpected ao_search pod filter result:\n%s", txt)
	}

	schemaTxt, isErr := callMCPTool(t, srv, 2, "ao_search", map[string]any{
		"query":           "playbook_schema",
		"include_recipes": false,
	})
	if isErr || !strings.Contains(schemaTxt, "api_version: ao/v1") {
		t.Fatalf("expected playbook schema markdown in ao_search(playbook_schema), got:\n%s", schemaTxt)
	}
}

func TestCodeModeExecuteScopesSinglePassAndTelemetry(t *testing.T) {
	srv, st, eng, _, reloaded := setupTestMCPServer(t)

	// Setup temp git repo
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"config", "user.name", "T"}, {"config", "user.email", "t@local"}} {
		c := exec.Command("git", args...)
		c.Dir = repo
		_ = c.Run()
	}
	_ = os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module demo\n"), 0o644)

	pbYAML := `api_version: ao/v1
id: repo-custom
name: Repo Custom
workspace_mode: project_dir
roles:
  builder:
    archetype: scoped-builder
    model: gemini-4-neon-high
    skills: [ao-pod-discipline]
    soul: Very long custom soul that should be omitted from slim listPlaybooks output
stages:
  - id: build
    kind: pod
    role: builder
    pod:
      mode: single
      guardrails:
        allowed_paths: ["internal/**"]
        verify_commands: ["go test ./..."]
    prompt: Build demo
`

	// 1. studio scope setupProject
	txt, isErr := callMCPTool(t, srv, 10, "ao_execute", map[string]any{
		"scope": "studio",
		"code": `return ao.setupProject({
			repoPath: ` + jsonQuote(repo) + `,
			playbookYaml: ` + jsonQuote(pbYAML) + `,
			customSkills: { "demo-skill": "---\nname: demo-skill\n---\n# Demo body should not appear in slim listSkills\n" }
		});`,
	})
	if isErr || !strings.Contains(txt, `"valid": true`) || !*reloaded {
		t.Fatalf("studio setupProject failed (isErr=%v, reloaded=%v): %s", isErr, *reloaded, txt)
	}
	if _, err := os.Stat(filepath.Join(repo, ".ao", "playbooks", "repo-custom.yaml")); err != nil {
		t.Fatal("missing .ao/playbooks/repo-custom.yaml")
	}

	// 2. read scope: bare expression + slim payload verification (no soul/SKILL body leak)
	slimTxt, isErr := callMCPTool(t, srv, 11, "ao_execute", map[string]any{
		"scope": "read",
		"code":  `({ playbooks: ao.listPlaybooks(` + jsonQuote(repo) + `), skills: ao.listSkills(` + jsonQuote(repo) + `), archetypes: ao.listArchetypes() })`,
	})
	if isErr {
		t.Fatalf("read discovery failed: %s", slimTxt)
	}
	if strings.Contains(slimTxt, "Very long custom soul") {
		t.Fatalf("expected slim listPlaybooks to omit role soul, got: %s", slimTxt)
	}
	if strings.Contains(slimTxt, "# Demo body") || strings.Contains(slimTxt, "# AO Pod Discipline") {
		t.Fatalf("expected slim listSkills to omit SKILL.md bodies, got: %s", slimTxt)
	}

	// 3. Create / attach rooms via studio scope
	crTxt, isErr := callMCPTool(t, srv, 12, "ao_execute", map[string]any{
		"scope": "studio",
		"code": `
			const a1 = ao.attachSession({ playbookId: "controlled-feature-factory", repoPath: ` + jsonQuote(repo) + `, title: "Room One", conversationId: "conv-ext-99" });
			const r2 = ao.createRoom({ playbookId: "controlled-feature-factory", repoPath: ` + jsonQuote(repo) + `, title: "Room Two", vars: { pr_number: 42 } });
			return { r1: a1.roomId, r2: r2.roomId, runId: a1.runId };
		`,
	})
	if isErr {
		t.Fatalf("studio batch createRoom/attachSession failed: %s", crTxt)
	}
	var crParsed struct {
		Result struct {
			R1    string `json:"r1"`
			R2    string `json:"r2"`
			RunID string `json:"runId"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(crTxt), &crParsed); err != nil {
		t.Fatalf("decode studio result: %v\n%s", err, crTxt)
	}
	room1 := crParsed.Result.R1
	room2 := crParsed.Result.R2
	run1 := crParsed.Result.RunID

	// 4. Scope enforcement: read blocks writeArtifact & setupProject
	readDenyTxt, readDenyErr := callMCPTool(t, srv, 13, "ao_execute", map[string]any{
		"scope":   "read",
		"room_id": room1,
		"code":    `ao.writeArtifact({ key: "x", contentMd: "nope" })`,
	})
	if !readDenyErr || !strings.Contains(readDenyTxt, "cannot call ao.writeArtifact") {
		t.Fatalf("expected read scope to block ao.writeArtifact, got (err=%v): %s", readDenyErr, readDenyTxt)
	}

	// pod scope blocks studio tools
	podDenyTxt, podDenyErr := callMCPTool(t, srv, 14, "ao_execute", map[string]any{
		"scope":   "pod",
		"room_id": room1,
		"code":    `ao.deletePlaybook("repo-custom")`,
	})
	if !podDenyErr || !strings.Contains(podDenyTxt, "cannot call ao.deletePlaybook") {
		t.Fatalf("expected pod scope to block ao.deletePlaybook, got (err=%v): %s", podDenyErr, podDenyTxt)
	}

	// pod scope room pinning
	pinDenyTxt, pinDenyErr := callMCPTool(t, srv, 15, "ao_execute", map[string]any{
		"scope":   "pod",
		"room_id": room1,
		"code":    `ao.writeArtifact({ roomId: ` + jsonQuote(room2) + `, key: "evil", contentMd: "cross-room" })`,
	})
	if !pinDenyErr || !strings.Contains(pinDenyTxt, "pinned to room_id") {
		t.Fatalf("expected pod scope pinning error, got (err=%v): %s", pinDenyErr, pinDenyTxt)
	}

	// 5. Single-pass side-effect guarantee + zero-echo receipt + Code Mode telemetry span
	secretMarker := "UNIQUE_PAYLOAD_MARKER_NO_ECHO_12345; return 1"
	podTxt, podErr := callMCPTool(t, srv, 16, "ao_execute", map[string]any{
		"scope":   "pod",
		"room_id": room1,
		"run_id":  run1,
		"code":    `ao.writeArtifact({ key: "single_pass", contentMd: ` + jsonQuote(secretMarker) + ` })`,
	})
	if podErr {
		t.Fatalf("single-pass writeArtifact failed: %s", podTxt)
	}
	if strings.Contains(podTxt, secretMarker) {
		t.Fatalf("expected zero-echo receipt from writeArtifact, got echoed content: %s", podTxt)
	}
	if !strings.Contains(podTxt, `"version": 1`) {
		t.Fatalf("expected version 1 (executed strictly once!), got: %s", podTxt)
	}

	// Multi-op pod batch -> records bypassedLlmCalls = hostCalls - 1
	batchTxt, batchErr := callMCPTool(t, srv, 17, "ao_execute", map[string]any{
		"scope":   "pod",
		"room_id": room1,
		"run_id":  run1,
		"code": `
			const a = ao.writeArtifact({ key: "batch_doc", contentMd: "# Batch\nbody" });
			const f = ao.addFinding({ artifactKey: "batch_doc", severity: "MUST_FIX", title: "Issue 1", critiqueMd: "Detail critique omitted in slim list" });
			const rf = ao.resolveFinding({ findingId: f.id, status: "FIXED", note: "fixed now" });
			const m = ao.postMessage({ role: "builder", summaryMd: "done" });
			return { a, f, rf, m };
		`,
	})
	if batchErr {
		t.Fatalf("pod multi-op batch failed: %s", batchTxt)
	}

	spans, err := st.ListTraceSpansByRun(context.Background(), run1)
	if err != nil {
		t.Fatal(err)
	}
	foundBatchSpan := false
	for _, sp := range spans {
		if sp.SpanKind == domain.SpanKindSystem0CodeMode && sp.Name == "mcp_codemode:pod" {
			if b, _ := sp.Attributes["bypassedLlmCalls"].(float64); int(b) == 3 {
				foundBatchSpan = true
			}
		}
	}
	if !foundBatchSpan {
		t.Fatalf("expected SpanKindSystem0CodeMode with bypassedLlmCalls=3, got spans: %+v", spans)
	}

	// 6. Slim getRoom omits artifact body, full content accessible via getArtifact
	rmSlimTxt, rmSlimErr := callMCPTool(t, srv, 18, "ao_execute", map[string]any{
		"scope":   "read",
		"room_id": room1,
		"code":    `({ room: ao.getRoom(), art: ao.getArtifact("single_pass") })`,
	})
	if rmSlimErr {
		t.Fatalf("getRoom + getArtifact failed: %s", rmSlimTxt)
	}
	if !strings.Contains(rmSlimTxt, secretMarker) || !strings.Contains(rmSlimTxt, "artifactsMeta") {
		t.Fatalf("expected getRoom+getArtifact payload, got: %s", rmSlimTxt)
	}

	// 7. pollSteer inside JS
	_, _ = eng.SteerRoom(context.Background(), room1, "focus on tests")
	steerTxt, steerErr := callMCPTool(t, srv, 19, "ao_execute", map[string]any{
		"scope":   "read",
		"room_id": room1,
		"code":    `ao.pollSteer()`,
	})
	if steerErr || !strings.Contains(steerTxt, "focus on tests") {
		t.Fatalf("expected pollSteer note, got (err=%v): %s", steerErr, steerTxt)
	}

	// 8. Trailing semicolon single-expression preserves return value + captures touchedRoomID telemetry without top-level room_id
	semiTxt, semiErr := callMCPTool(t, srv, 20, "ao_execute", map[string]any{
		"scope": "pod",
		"code":  `ao.writeArtifact({ roomId: ` + jsonQuote(room1) + `, key: "semi_doc", contentMd: "semicolon test" });`,
	})
	if semiErr || !strings.Contains(semiTxt, `"version": 1`) || !strings.Contains(semiTxt, `"key": "semi_doc"`) {
		t.Fatalf("expected trailing semicolon expression to return receipt, got (err=%v): %s", semiErr, semiTxt)
	}
	spansAfter, _ := st.ListTraceSpansByRun(context.Background(), run1)
	codeModeCount := 0
	for _, sp := range spansAfter {
		if sp.SpanKind == domain.SpanKindSystem0CodeMode {
			codeModeCount++
		}
	}
	if codeModeCount < 2 {
		t.Fatalf("expected touchedRoomID to persist telemetry span even without top-level room_id, got %d spans", codeModeCount)
	}

	// 9. Actionable async/await hint on compile error
	awaitTxt, awaitErr := callMCPTool(t, srv, 21, "ao_execute", map[string]any{
		"code": `await ao.listModels()`,
	})
	if !awaitErr || !strings.Contains(awaitTxt, "synchronous") || !strings.Contains(awaitTxt, "remove async/await") {
		t.Fatalf("expected synchronous hint on await syntax, got (err=%v): %s", awaitErr, awaitTxt)
	}

	// 10. Batch Wave SDK: read denies startBatch; studio dryRun computes waves cleanly
	batchDenyTxt, batchDenyErr := callMCPTool(t, srv, 22, "ao_execute", map[string]any{
		"scope": "read",
		"code":  `ao.startBatch({ playbookId: "controlled-feature-factory", repoPath: ` + jsonQuote(repo) + `, dryRun: true, items: [{ key: "A", title: "A" }] })`,
	})
	if !batchDenyErr || !strings.Contains(batchDenyTxt, "cannot call ao.startBatch") {
		t.Fatalf("expected read scope to block ao.startBatch, got (err=%v): %s", batchDenyErr, batchDenyTxt)
	}
	batchTxt2, batchErr2 := callMCPTool(t, srv, 23, "ao_execute", map[string]any{
		"scope": "studio",
		"code": `return ao.startBatch({
			playbookId: "controlled-feature-factory",
			repoPath: ` + jsonQuote(repo) + `,
			dryRun: true,
			items: [
				{ key: "W1", title: "One" },
				{ key: "W2", title: "Two" },
				{ key: "W3", title: "Three", dependsOn: ["W1", "W2"] }
			]
		});`,
	})
	if batchErr2 || !strings.Contains(batchTxt2, `"totalWaves": 2`) || !strings.Contains(batchTxt2, `"DRY_RUN"`) {
		t.Fatalf("expected studio startBatch dryRun waves=2, got (err=%v): %s", batchErr2, batchTxt2)
	}
}

func TestCodeModeSandboxGuardsTimeoutCallCapAndSpill(t *testing.T) {
	srv, _, _, _, _ := setupTestMCPServer(t)

	// 1. Timeout interrupts infinite loop
	toTxt, toErr := callMCPTool(t, srv, 1, "ao_execute", map[string]any{
		"timeout_ms": 500,
		"code":       `while (true) {}`,
	})
	if !toErr || !strings.Contains(toTxt, "timeout") {
		t.Fatalf("expected timeout error on infinite loop, got (err=%v): %s", toErr, toTxt)
	}

	// 2. Host call limit (30) enforced cleanly
	capTxt, capErr := callMCPTool(t, srv, 2, "ao_execute", map[string]any{
		"code": `for (let i = 0; i < 31; i++) { ao.listArchetypes(); } return "done";`,
	})
	if !capErr || !strings.Contains(capTxt, "max host calls (30) exceeded") {
		t.Fatalf("expected max host calls error, got (err=%v): %s", capErr, capTxt)
	}

	// 3. Oversized output spills cleanly to temp file
	spillTxt, spillErr := callMCPTool(t, srv, 3, "ao_execute", map[string]any{
		"max_output_bytes": 1024,
		"code":             `return "x".repeat(5000);`,
	})
	if spillErr {
		t.Fatalf("expected spill response instead of error: %s", spillTxt)
	}
	var spillResp struct {
		Truncated  bool   `json:"truncated"`
		SpillPath  string `json:"spillPath"`
		TotalBytes int    `json:"totalBytes"`
		Hint       string `json:"hint"`
	}
	if err := json.Unmarshal([]byte(spillTxt), &spillResp); err != nil {
		t.Fatalf("decode spill response: %v\n%s", err, spillTxt)
	}
	if !spillResp.Truncated || spillResp.SpillPath == "" || spillResp.TotalBytes <= 1024 {
		t.Fatalf("unexpected spill response: %+v", spillResp)
	}
	spilledBytes, err := os.ReadFile(spillResp.SpillPath)
	if err != nil {
		t.Fatalf("expected spill file at %s: %v", spillResp.SpillPath, err)
	}
	var fullParsed map[string]any
	if err := json.Unmarshal(spilledBytes, &fullParsed); err != nil {
		t.Fatalf("spilled file is not valid JSON: %v", err)
	}
}

func TestRunGateAndUnifiedHITL(t *testing.T) {
	srv, st, _, _, _ := setupTestMCPServer(t)

	// Create room via studio scope
	crTxt, isErr := callMCPTool(t, srv, 1, "ao_execute", map[string]any{
		"scope": "studio",
		"code":  `ao.createRoom({ playbookId: "controlled-feature-factory", title: "Gate & HITL Room", vars: { pr_number: 42 } })`,
	})
	if isErr {
		t.Fatalf("createRoom failed: %s", crTxt)
	}
	var cr struct {
		Result struct {
			RoomID string `json:"roomId"`
		} `json:"result"`
	}
	_ = json.Unmarshal([]byte(crTxt), &cr)
	roomID := cr.Result.RoomID

	gateTxt, gateErr := callMCPTool(t, srv, 2, "ao_run_gate", map[string]any{
		"room_id": roomID,
		"command": "echo GATE_PASS",
	})
	if gateErr || !strings.Contains(gateTxt, "GATE_PASS") {
		t.Fatalf("expected GATE_PASS in ao_run_gate output: %s", gateTxt)
	}

	run := domain.Run{RoomID: roomID, TriggerKind: domain.TriggerManualStage, Status: domain.RunCompleted}
	_ = st.CreateRun(context.Background(), &run)
	chainTxt, chainErr := callMCPTool(t, srv, 3, "ao_run_gate", map[string]any{
		"room_id": roomID,
		"run_id":  run.ID,
		"steps": []map[string]any{
			{"id": "step_a", "command": `echo '{"ok":true}'`, "guard": map[string]any{"json_equals": map[string]any{"ok": true}}},
			{"id": "step_b", "command": "echo CHAIN_PASS", "guard": map[string]any{"stdout_contains": "CHAIN_PASS"}},
		},
	})
	if chainErr || !strings.Contains(chainTxt, `"bypassedLlmCalls": 1`) || !strings.Contains(chainTxt, `"stepsPassed": 2`) {
		t.Fatalf("expected Guarded Chain bypassedLlmCalls=1 & stepsPassed=2, got: %s", chainTxt)
	}

	hitlTxt, hitlErr := callMCPTool(t, srv, 4, "ao_hitl", map[string]any{
		"room_id":      roomID,
		"question":     "Can I run DB migration on prod?",
		"impact_level": "high",
		"wait_sec":     1,
	})
	if hitlErr || !strings.Contains(hitlTxt, `"resolvedBy": "SYSTEM0_ESCALATED"`) {
		t.Fatalf("expected SYSTEM0_ESCALATED on high impact ao_hitl, got (err=%v): %s", hitlErr, hitlTxt)
	}
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
