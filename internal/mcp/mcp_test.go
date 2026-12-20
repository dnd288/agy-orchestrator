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

func TestMCPToolsProjectSetupAndGovernance(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	tmp := t.TempDir()
	cfg := &config.Config{
		Port:         3095,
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

	// 1. initialize & tools/list
	initResp := callMCP(t, srv, 1, "initialize", map[string]any{})
	if initResp["error"] != nil {
		t.Fatalf("initialize error: %+v", initResp)
	}
	listResp := callMCP(t, srv, 2, "tools/list", nil)
	resObj := listResp["result"].(map[string]any)
	tools := resObj["tools"].([]any)
	if len(tools) < 25 {
		t.Fatalf("expected >= 25 tools, got %d", len(tools))
	}

	// 2. ao_setup_project on temp git repo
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
	setupResp := callMCP(t, srv, 3, "tools/call", map[string]any{
		"name": "ao_setup_project",
		"arguments": map[string]any{
			"repo_path":     repo,
			"playbook_yaml": pbYAML,
			"custom_skills": map[string]any{
				"demo-skill": "---\nname: demo-skill\n---\n# Demo\n",
			},
		},
	})
	txt := setupResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(txt, `"valid": true`) || !reloaded {
		t.Fatalf("unexpected ao_setup_project response: %s (reloaded=%v)", txt, reloaded)
	}
	if _, err := os.Stat(filepath.Join(repo, ".ao", "playbook.yaml")); err != nil {
		t.Fatal("missing .ao/playbook.yaml")
	}
	if _, err := os.Stat(filepath.Join(repo, ".agents", "agents", "builder", "agent.md")); err != nil {
		t.Fatal("missing .agents/agents/builder/agent.md")
	}
	if _, err := os.Stat(filepath.Join(repo, ".agents", "skills", "demo-skill", "SKILL.md")); err != nil {
		t.Fatal("missing .agents/skills/demo-skill/SKILL.md")
	}

	// 3. ao_attach_session + ao_run_gate + ao_steer_run + ao_poll_steer
	attachResp := callMCP(t, srv, 4, "tools/call", map[string]any{
		"name": "ao_attach_session",
		"arguments": map[string]any{
			"playbook_id":     "controlled-feature-factory",
			"repo_path":       repo,
			"title":           "Interactive Chat Sync",
			"conversation_id": "conv-ext-99",
		},
	})
	attTxt := attachResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	var attData struct {
		Room struct{ ID string `json:"id"` } `json:"room"`
	}
	_ = json.Unmarshal([]byte(attTxt), &attData)
	if attData.Room.ID == "" {
		t.Fatalf("expected room id from ao_attach_session: %s", attTxt)
	}

	gateResp := callMCP(t, srv, 5, "tools/call", map[string]any{
		"name":      "ao_run_gate",
		"arguments": map[string]any{"room_id": attData.Room.ID, "command": "echo GATE_PASS"},
	})
	gateTxt := gateResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(gateTxt, "GATE_PASS") {
		t.Fatalf("expected GATE_PASS in ao_run_gate output: %s", gateTxt)
	}

	run := domain.Run{RoomID: attData.Room.ID, TriggerKind: domain.TriggerManualStage, Status: domain.RunCompleted}
	_ = st.CreateRun(context.Background(), &run)
	chainResp := callMCP(t, srv, 51, "tools/call", map[string]any{
		"name": "ao_run_gate",
		"arguments": map[string]any{
			"room_id": attData.Room.ID,
			"run_id":  run.ID,
			"steps": []map[string]any{
				{"id": "step_a", "command": `echo '{"ok":true}'`, "guard": map[string]any{"json_equals": map[string]any{"ok": true}}},
				{"id": "step_b", "command": "echo CHAIN_PASS", "guard": map[string]any{"stdout_contains": "CHAIN_PASS"}},
			},
		},
	})
	chainTxt := chainResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(chainTxt, `"bypassedLlmCalls": 1`) || !strings.Contains(chainTxt, `"stepsPassed": 2`) {
		t.Fatalf("expected Guarded Chain bypassedLlmCalls=1 & stepsPassed=2, got: %s", chainTxt)
	}
	spans, _ := st.ListTraceSpansByRun(context.Background(), run.ID)
	foundChainSpan := false
	for _, sp := range spans {
		if sp.Name == "mcp_gate:chain" && sp.SpanKind == domain.SpanKindSystem0Gate {
			foundChainSpan = true
		}
	}
	if !foundChainSpan {
		t.Fatalf("expected persisted mcp_gate:chain TraceSpan, got %+v", spans)
	}

	_, _ = eng.SteerRoom(context.Background(), attData.Room.ID, "focus on tests")
	pollResp := callMCP(t, srv, 6, "tools/call", map[string]any{
		"name":      "ao_poll_steer",
		"arguments": map[string]any{"room_id": attData.Room.ID},
	})
	pollTxt := pollResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(pollTxt, "focus on tests") {
		t.Fatalf("expected steer text in ao_poll_steer: %s", pollTxt)
	}

	// 4. ao_create_room with vars + ao_ask_human System 0 escalation & System 1 auto-answer
	createRoomResp := callMCP(t, srv, 7, "tools/call", map[string]any{
		"name": "ao_create_room",
		"arguments": map[string]any{
			"playbook_id": "controlled-feature-factory",
			"title":       "MCP Watch & Ask Room",
			"vars":        map[string]any{"pr_number": 42},
		},
	})
	crTxt := createRoomResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	var crData struct {
		Room domain.Room `json:"room"`
	}
	_ = json.Unmarshal([]byte(crTxt), &crData)
	if crData.Room.ID == "" || crData.Room.ContextMeta["vars"] == nil {
		t.Fatalf("expected room vars persisted in ao_create_room: %s", crTxt)
	}

	// High impact ao_ask_human escalates immediately via System 0 and suspends in 1s wait
	askHighResp := callMCP(t, srv, 8, "tools/call", map[string]any{
		"name": "ao_ask_human",
		"arguments": map[string]any{
			"room_id":      crData.Room.ID,
			"question":     "Can I run DB migration?",
			"impact_level": "high",
			"wait_sec":     1,
		},
	})
	askHighTxt := askHighResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(askHighTxt, `"resolvedBy": "SYSTEM0_ESCALATED"`) {
		t.Fatalf("expected SYSTEM0_ESCALATED on high impact ao_ask_human: %s", askHighTxt)
	}
}
