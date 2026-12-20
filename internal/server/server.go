package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/mcp"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/runtime"
	"agy-orchestrator/internal/store"
	"agy-orchestrator/internal/telemetry"
	"agy-orchestrator/web"
)

type Deps struct {
	Config    *config.Config
	Store     *store.Store
	Engine    *runtime.Engine
	MCPServer *mcp.Server
	Tracer    *telemetry.Tracer
	Playbooks map[string]playbook.Playbook
}

type Server struct {
	mu        sync.RWMutex
	cfg       *config.Config
	store     *store.Store
	engine    *runtime.Engine
	mcpServer *mcp.Server
	tracer    *telemetry.Tracer
	playbooks map[string]playbook.Playbook
	hub       *SSEHub
	mux       *http.ServeMux
	spaFS     fs.FS
}

func NewServer(deps Deps) *Server {
	subFS, err := fs.Sub(web.DistFS, "dist")
	if err != nil {
		subFS = nil
	}
	s := &Server{
		cfg:       deps.Config,
		store:     deps.Store,
		engine:    deps.Engine,
		mcpServer: deps.MCPServer,
		tracer:    deps.Tracer,
		playbooks: make(map[string]playbook.Playbook, len(deps.Playbooks)),
		hub:       NewSSEHub(),
		mux:       http.NewServeMux(),
		spaFS:     subFS,
	}
	for k, v := range deps.Playbooks {
		s.playbooks[k] = v
	}
	if s.engine != nil {
		s.engine.SetEventCallback(func(ev domain.SSEEvent) {
			s.hub.Broadcast(ev)
		})
	}
	s.registerRoutes()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) Hub() *SSEHub {
	return s.hub
}

func (s *Server) registerRoutes() {
	m := s.mux

	// System, Settings & Catalog
	m.HandleFunc("GET /api/health", s.handleHealth)
	m.HandleFunc("GET /api/playbooks", s.handlePlaybooks)
	m.HandleFunc("GET /api/playbooks/{id}/efficiency", s.handlePlaybookEfficiency)
	m.HandleFunc("POST /api/playbooks", s.handleUpsertPlaybook)
	m.HandleFunc("PUT /api/playbooks/{id}", s.handleUpsertPlaybook)
	m.HandleFunc("DELETE /api/playbooks/{id}", s.handleDeletePlaybook)
	m.HandleFunc("GET /api/settings", s.handleGetSettings)
	m.HandleFunc("GET /api/settings/agy-models", s.handleListAgyModels)
	m.HandleFunc("PUT /api/settings/secrets", s.handleSaveSecrets)
	m.HandleFunc("POST /api/settings/reload", s.handleReloadSettings)
	m.HandleFunc("POST /api/settings/import-workmesh", s.handleImportWorkmesh)

	// Rooms, Runs, Steer, Guardrails & HITL
	m.HandleFunc("GET /api/rooms", s.handleListRooms)
	m.HandleFunc("POST /api/rooms", s.handleCreateRoom)
	m.HandleFunc("GET /api/rooms/{id}", s.handleGetRoom)
	m.HandleFunc("DELETE /api/rooms/{id}", s.handleDeleteRoom)
	m.HandleFunc("POST /api/rooms/{id}/runs", s.handleStartRun)
	m.HandleFunc("POST /api/rooms/{id}/runs/{runId}/resume", s.handleResumeRun)
	m.HandleFunc("POST /api/rooms/{id}/runs/{runId}/cancel", s.handleCancelRun)
	m.HandleFunc("POST /api/rooms/{id}/steer", s.handleSteerRoom)
	m.HandleFunc("GET /api/rooms/{id}/guardrails", s.handleListGuardrails)
	m.HandleFunc("GET /api/rooms/{id}/hitl", s.handleListHITL)
	m.HandleFunc("GET /api/rooms/{id}/hitl/resolutions", s.handleListHITLResolutions)
	m.HandleFunc("POST /api/rooms/{id}/hitl/resolutions/{resId}/override", s.handleOverrideHITLResolution)
	m.HandleFunc("GET /api/rooms/{id}/watch", s.handleListWatchCursors)
	m.HandleFunc("POST /api/rooms/{id}/watch/{stageId}/trigger", s.handleTriggerWatch)
	m.HandleFunc("POST /api/rooms/{id}/messages", s.handlePostMessage)
	m.HandleFunc("POST /api/rooms/{id}/decisions", s.handlePostDecision)
	m.HandleFunc("POST /api/rooms/{id}/approve", s.handleApproveRoom)

	// Batch Waves
	m.HandleFunc("GET /api/batches", s.handleListBatches)
	m.HandleFunc("POST /api/batches", s.handleStartBatch)
	m.HandleFunc("GET /api/batches/{id}", s.handleGetBatch)
	m.HandleFunc("POST /api/batches/{id}/cancel", s.handleCancelBatch)
	m.HandleFunc("POST /api/batches/{id}/resume", s.handleResumeBatch)

	// Debate, Diff, Export & Shared Context
	m.HandleFunc("GET /api/rooms/{id}/diff", s.handleDiff)
	m.HandleFunc("GET /api/rooms/{id}/artifacts/{key}/export", s.handleExportArtifact)
	m.HandleFunc("GET /api/rooms/{id}/reports", s.handleListRoomReports)
	m.HandleFunc("GET /api/rooms/{id}/reports/raw/{path...}", s.handleServeRoomReportFile)
	m.HandleFunc("GET /api/rooms/{id}/shared-context", s.handleGetSharedContext)
	m.HandleFunc("PUT /api/rooms/{id}/shared-context", s.handleUpdateSharedContext)
	m.HandleFunc("GET /api/analytics/model-roi", s.handleModelROI)

	// Traces
	m.HandleFunc("GET /api/rooms/{id}/runs/{runId}/trace", s.handleGetRunTrace)
	m.HandleFunc("GET /api/rooms/{id}/runs/{runId}/trace/payload", s.handleGetTracePayload)
	m.HandleFunc("GET /api/rooms/{id}/runs/{runId}/trace/analyze", s.handleAnalyzeRunTrace)
	m.HandleFunc("GET /api/rooms/{id}/runs/{runId}/trace/export", s.handleExportRunTrace)

	// SSE & MCP
	m.HandleFunc("GET /api/rooms/{id}/stream", s.handleRoomStream)
	if s.mcpServer != nil {
		m.Handle("/mcp", s.mcpServer)
	}

	// SPA static fallback
	m.HandleFunc("/", s.handleSPAFallback)
}

func (s *Server) ReloadRuntime(extraDirs ...string) error {
	s.mu.Lock()
	cfg := s.cfg
	var projectDirs []string
	seen := map[string]bool{}
	addDir := func(d string) {
		d = strings.TrimSpace(d)
		if d != "" && !seen[d] {
			seen[d] = true
			projectDirs = append(projectDirs, d)
		}
	}
	if s.store != nil {
		if rms, err := s.store.ListRooms(context.Background(), "", "", ""); err == nil {
			for _, rm := range rms {
				addDir(rm.RepoPath)
			}
		}
	}
	for _, d := range extraDirs {
		addDir(d)
	}
	if wd, err := os.Getwd(); err == nil {
		addDir(wd)
	}
	s.mu.Unlock()

	if cfg != nil && cfg.SecretsPath != "" {
		config.LoadEnvFiles(true, cfg.SecretsPath)
		cfg.RefreshFromEnv()
	}
	byID, _, err := playbook.LoadCatalog(cfg.PlaybooksDir, projectDirs...)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.playbooks = byID
	s.mu.Unlock()
	if s.engine != nil {
		s.engine.UpdatePlaybooks(byID)
	}
	return nil
}

func (s *Server) handleSPAFallback(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "api endpoint not found")
		return
	}
	if s.spaFS == nil {
		http.NotFound(w, r)
		return
	}
	clean := strings.TrimPrefix(filepath.Clean(r.URL.Path), "/")
	if clean == "" || clean == "." {
		clean = "index.html"
	}
	if data, err := fs.ReadFile(s.spaFS, clean); err == nil {
		http.ServeContent(w, r, clean, time.Time{}, strings.NewReader(string(data)))
		return
	}
	if idx, err := fs.ReadFile(s.spaFS, "index.html"); err == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(idx)
		return
	}
	http.NotFound(w, r)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSONBody(r *http.Request, dst any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20)).Decode(dst)
}
