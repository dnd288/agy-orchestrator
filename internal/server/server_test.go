package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/mcp"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/runtime"
	"agy-orchestrator/internal/store"
	"agy-orchestrator/internal/telemetry"
)

func TestServerHealthPlaybooksSteerAndMCP(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	tmp := t.TempDir()
	cfg := &config.Config{
		Port:         3095,
		DataDir:      tmp,
		SecretsPath:  filepath.Join(tmp, "secrets.env"),
		PlaybooksDir: filepath.Join(tmp, "playbooks"),
		SkillsDir:    filepath.Join(tmp, "skills"),
		AgyBinary:    "agy",
	}
	byID, _, _ := playbook.LoadCatalog(cfg.PlaybooksDir)
	tr := telemetry.NewTracer(telemetry.TracerOpts{Store: st, TracesDir: filepath.Join(tmp, "traces")})
	eng := runtime.NewEngine(runtime.EngineOpts{Store: st, Config: cfg, Playbooks: byID, Tracer: tr})
	mcpSrv := mcp.NewServer(mcp.ServerOptions{Store: st, Engine: eng, Config: cfg})
	srv := NewServer(Deps{Config: cfg, Store: st, Engine: eng, MCPServer: mcpSrv, Tracer: tr, Playbooks: byID})

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. /api/health
	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/health failed: %v", err)
	}
	_ = resp.Body.Close()

	// 2. /api/playbooks
	pbResp, err := http.Get(ts.URL + "/api/playbooks")
	if err != nil || pbResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/playbooks failed: %v", err)
	}
	var pbData struct {
		Playbooks []playbook.Playbook `json:"playbooks"`
	}
	_ = json.NewDecoder(pbResp.Body).Decode(&pbData)
	_ = pbResp.Body.Close()
	if len(pbData.Playbooks) < 2 {
		t.Fatalf("expected >= 2 starter playbooks")
	}

	// 3. Create room (autoStart=false) & test steer + export html
	rm := domain.Room{PlaybookID: "controlled-feature-factory", Title: "HTTP Test Room", WorkspaceMode: domain.WorkspaceScratchRO}
	_ = st.CreateRoom(context.Background(), &rm)
	run := domain.Run{RoomID: rm.ID, TriggerKind: domain.TriggerInitialDAG, Status: domain.RunCompleted}
	_ = st.CreateRun(context.Background(), &run)
	art := domain.Artifact{RoomID: rm.ID, RunID: run.ID, ArtifactKey: "final_delivery_report", Title: "Final Report", ContentMD: "# Pass\n- Verified `src/main.go`.", ProducedByActor: "act_sys_ao"}
	_ = st.SaveArtifactNextVersion(context.Background(), &art)

	steerResp, err := http.Post(ts.URL+"/api/rooms/"+rm.ID+"/steer", "application/json", strings.NewReader(`{"note":"prioritize edge tests"}`))
	if err != nil || steerResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /steer failed: %v", err)
	}
	_ = steerResp.Body.Close()

	expResp, err := http.Get(ts.URL + "/api/rooms/" + rm.ID + "/artifacts/final_delivery_report/export?format=html")
	if err != nil || expResp.StatusCode != http.StatusOK {
		t.Fatalf("GET export HTML failed: %v", err)
	}
	var htmlBuf bytes.Buffer
	_, _ = htmlBuf.ReadFrom(expResp.Body)
	_ = expResp.Body.Close()
	if !strings.Contains(htmlBuf.String(), "AGY ORCHESTRATOR VIEW REPORT") {
		t.Fatalf("unexpected exported HTML: %s", htmlBuf.String())
	}

	// 4. POST /mcp tools/list
	mcpReq, _ := http.Post(ts.URL+"/mcp", "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if mcpReq.StatusCode != http.StatusOK {
		t.Fatalf("POST /mcp status %d", mcpReq.StatusCode)
	}
	_ = mcpReq.Body.Close()

	// 5. POST /api/settings/reload (with existing room in SQLite)
	reloadResp, err := http.Post(ts.URL+"/api/settings/reload", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /api/settings/reload error: %v", err)
	}
	defer reloadResp.Body.Close()
	if reloadResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/settings/reload status %d", reloadResp.StatusCode)
	}
	var reloadPayload struct {
		Reloaded        bool `json:"reloaded"`
		PlaybooksLoaded int  `json:"playbooksLoaded"`
	}
	if err := json.NewDecoder(reloadResp.Body).Decode(&reloadPayload); err != nil {
		t.Fatalf("decode reload payload: %v", err)
	}
	if !reloadPayload.Reloaded || reloadPayload.PlaybooksLoaded < 2 {
		t.Fatalf("unexpected reload payload: %+v", reloadPayload)
	}
}
