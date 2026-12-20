package server

import (
	"net/http"
	"strconv"
	"strings"

	"agy-orchestrator/internal/runtime"
)

func (s *Server) handleListBatches(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	limit := 50
	if rawLim := strings.TrimSpace(r.URL.Query().Get("limit")); rawLim != "" {
		if n, err := strconv.Atoi(rawLim); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	list, err := s.store.ListBatchRuns(r.Context(), status, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"batches": list})
}

func (s *Server) handleGetBatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	detail, err := s.store.GetBatchDetail(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleStartBatch(w http.ResponseWriter, r *http.Request) {
	if s.engine == nil {
		writeError(w, http.StatusServiceUnavailable, "engine unavailable")
		return
	}
	var req runtime.BatchStartRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if strings.TrimSpace(req.RepoPath) != "" {
		_ = s.ReloadRuntime(req.RepoPath)
	}
	detail, err := s.engine.StartBatch(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	statusCode := http.StatusCreated
	if req.DryRun {
		statusCode = http.StatusOK
	}
	writeJSON(w, statusCode, detail)
}

func (s *Server) handleCancelBatch(w http.ResponseWriter, r *http.Request) {
	if s.engine == nil {
		writeError(w, http.StatusServiceUnavailable, "engine unavailable")
		return
	}
	id := r.PathValue("id")
	detail, err := s.engine.CancelBatch(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleResumeBatch(w http.ResponseWriter, r *http.Request) {
	if s.engine == nil {
		writeError(w, http.StatusServiceUnavailable, "engine unavailable")
		return
	}
	id := r.PathValue("id")
	if b, err := s.store.GetBatchRun(r.Context(), id); err == nil && strings.TrimSpace(b.RepoPath) != "" {
		_ = s.ReloadRuntime(b.RepoPath)
	}
	detail, err := s.engine.ResumeBatch(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}
