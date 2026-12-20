package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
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

	// 6. Watch & HITL Resolution HTTP endpoints
	watchResp, err := http.Get(ts.URL + "/api/rooms/" + rm.ID + "/watch")
	if err != nil || watchResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /watch failed: %v", err)
	}
	_ = watchResp.Body.Close()

	trigResp, err := http.Post(ts.URL+"/api/rooms/"+rm.ID+"/watch/wait_pr/trigger", "application/json", nil)
	if err != nil || trigResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /watch/wait_pr/trigger failed: %v", err)
	}
	_ = trigResp.Body.Close()

	hres := domain.HITLResolution{
		ID:            "hres_srv_1",
		RunID:         run.ID,
		RoomID:        rm.ID,
		StageID:       "build",
		Question:      "Use port 3095?",
		ImpactLevel:   domain.ImpactLow,
		ResolvedBy:    domain.HITLResolvedBySystem1Auto,
		Confidence:    0.91,
		EvidenceQuote: "SHARED_CONTEXT.md:L2",
		Answer:        "Yes, port 3095",
	}
	if err := st.InsertHITLResolution(context.Background(), &hres); err != nil {
		t.Fatal(err)
	}
	resListResp, err := http.Get(ts.URL + "/api/rooms/" + rm.ID + "/hitl/resolutions")
	if err != nil || resListResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /hitl/resolutions failed: %v", err)
	}
	_ = resListResp.Body.Close()

	ovResp, err := http.Post(ts.URL+"/api/rooms/"+rm.ID+"/hitl/resolutions/"+hres.ID+"/override", "application/json", strings.NewReader(`{"note":"Use port 4000","pause":true}`))
	if err != nil || ovResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /hitl/resolutions/override failed: err=%v resp=%v", err, ovResp)
	}
	var ovData struct {
		Overridden bool                  `json:"overridden"`
		Resolution domain.HITLResolution `json:"resolution"`
		Checkpoint *domain.HITLCheckpoint `json:"checkpoint"`
	}
	_ = json.NewDecoder(ovResp.Body).Decode(&ovData)
	_ = ovResp.Body.Close()
	if !ovData.Overridden || !ovData.Resolution.OverriddenByHuman || ovData.Checkpoint == nil {
		t.Fatalf("unexpected override response: %+v", ovData)
	}

	// 7. GET /api/settings/agy-models + Playbooks CRUD API
	modelsResp, err := http.Get(ts.URL + "/api/settings/agy-models")
	if err != nil || modelsResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/settings/agy-models failed: %v", err)
	}
	var modelsPayload struct {
		Models []config.AgyModelInfo `json:"models"`
	}
	_ = json.NewDecoder(modelsResp.Body).Decode(&modelsPayload)
	_ = modelsResp.Body.Close()
	if len(modelsPayload.Models) == 0 {
		t.Fatalf("expected models list from /api/settings/agy-models")
	}

	// Save new global playbook via POST /api/playbooks
	createPayload := map[string]any{
		"playbook": map[string]any{
			"apiVersion":    "ao/v1",
			"id":            "srv-custom-orch",
			"name":          "Server Custom Orch",
			"workspaceMode": "git_worktree",
			"roles": map[string]any{
				"orch_solver": map[string]any{
					"label":   "Orch Solver",
					"mention": "@solver",
					"orchestrator": map[string]any{
						"enabled":  true,
						"planner":  "gemini-4-neon-xhigh",
						"executor": "gemini-helium-high",
					},
				},
			},
			"stages": []any{
				map[string]any{
					"id":   "boost_run",
					"kind": "pod",
					"role": "orch_solver",
					"pod": map[string]any{
						"mode":      "boost",
						"workspace": "inherit",
					},
					"prompt": "Solve task",
				},
			},
		},
	}
	pbBytes, _ := json.Marshal(createPayload)
	postPBResp, err := http.Post(ts.URL+"/api/playbooks", "application/json", bytes.NewReader(pbBytes))
	if err != nil || postPBResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/playbooks failed: err=%v resp=%+v", err, postPBResp)
	}
	_ = postPBResp.Body.Close()

	// Update + sync .agents/agents/<role>/agent.md into temp repo via PUT /api/playbooks/{id}
	projDir := t.TempDir()
	putPayload, _ := json.Marshal(map[string]any{
		"repoPath":   projDir,
		"syncAgents": true,
		"playbook":   createPayload["playbook"],
	})
	putReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/playbooks/srv-custom-orch", bytes.NewReader(putPayload))
	putReq.Header.Set("Content-Type", "application/json")
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil || putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/playbooks failed: err=%v resp=%+v", err, putResp)
	}
	_ = putResp.Body.Close()

	agentRaw, err := os.ReadFile(filepath.Join(projDir, ".agents", "agents", "orch_solver", "agent.md"))
	if err != nil || !strings.Contains(string(agentRaw), "gemini-pro-orchestrator-neon") {
		t.Fatalf("expected synced Orchestrator agent.md, got err=%v content=%q", err, string(agentRaw))
	}

	// Delete global playbook via DELETE /api/playbooks/{id}
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/playbooks/srv-custom-orch", nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil || delResp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/playbooks failed: err=%v resp=%+v", err, delResp)
	}
	_ = delResp.Body.Close()

	// 8. Cross-run Playbook Efficiency endpoint
	effResp, err := http.Get(ts.URL + "/api/playbooks/controlled-feature-factory/efficiency?limit=10")
	if err != nil || effResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/playbooks/{id}/efficiency failed: err=%v resp=%+v", err, effResp)
	}
	var effPayload domain.PlaybookEfficiencyReport
	if err := json.NewDecoder(effResp.Body).Decode(&effPayload); err != nil {
		_ = effResp.Body.Close()
		t.Fatalf("decode /efficiency: %v", err)
	}
	_ = effResp.Body.Close()
	if effPayload.PlaybookID != "controlled-feature-factory" || effPayload.RoomsAnalyzed < 1 {
		t.Fatalf("unexpected playbook efficiency report: %+v", effPayload)
	}

	// 9. Batch Waves REST endpoints (dry-run + list)
	batchReqBody, _ := json.Marshal(map[string]any{
		"playbookId": "controlled-feature-factory",
		"repoPath":   projDir,
		"dryRun":     true,
		"items": []map[string]any{
			{"key": "T1", "title": "First"},
			{"key": "T2", "title": "Second", "dependsOn": []string{"T1"}},
		},
	})
	batResp, err := http.Post(ts.URL+"/api/batches", "application/json", bytes.NewReader(batchReqBody))
	if err != nil || batResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/batches dry-run failed: err=%v resp=%+v", err, batResp)
	}
	var batDetail domain.BatchDetail
	if err := json.NewDecoder(batResp.Body).Decode(&batDetail); err != nil {
		_ = batResp.Body.Close()
		t.Fatal(err)
	}
	_ = batResp.Body.Close()
	if batDetail.Batch.Status != "DRY_RUN" || len(batDetail.Waves) != 2 {
		t.Fatalf("unexpected /api/batches dryRun response: %+v", batDetail)
	}
	listBatResp, err := http.Get(ts.URL + "/api/batches")
	if err != nil || listBatResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/batches failed: err=%v resp=%+v", err, listBatResp)
	}
	_ = listBatResp.Body.Close()
}
