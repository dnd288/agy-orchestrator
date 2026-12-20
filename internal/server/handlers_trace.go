package server

import (
	"net/http"
	"strconv"
	"strings"

	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/telemetry"
)

func (s *Server) handleGetRunTrace(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("runId")
	spans, err := s.store.ListTraceSpansByRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runId": runID, "spans": spans})
}

func (s *Server) handleGetTracePayload(w http.ResponseWriter, r *http.Request) {
	ref := r.URL.Query().Get("ref")
	if s.tracer == nil || s.tracer.FileStore() == nil {
		writeError(w, http.StatusNotFound, "trace payload store unavailable")
		return
	}
	p, err := s.tracer.FileStore().ReadPayload(ref)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleAnalyzeRunTrace(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("id")
	runID := r.PathValue("runId")
	run, err := s.store.GetRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	rm, _ := s.store.GetRoom(r.Context(), roomID)
	spans, _ := s.store.ListTraceSpansByRun(r.Context(), runID)
	writeJSON(w, http.StatusOK, telemetry.AnalyzeRunTrace(run, rm.PlaybookID, spans))
}

func (s *Server) handlePlaybookEfficiency(w http.ResponseWriter, r *http.Request) {
	pbID := strings.TrimSpace(r.PathValue("id"))
	if pbID == "" {
		writeError(w, http.StatusBadRequest, "playbook id required")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	rep, err := telemetry.BuildPlaybookEfficiencyReport(r.Context(), s.store, pbID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleExportRunTrace(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("runId")
	spans, err := s.store.ListTraceSpansByRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	format := r.URL.Query().Get("format")
	if format == "chrome" {
		writeJSON(w, http.StatusOK, telemetry.ExportChromeTrace(spans))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runId": runID, "spans": spans, "traceCount": len(spans)})
}

var _ = domain.TraceSpan{}
