package server

import (
	"bytes"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"agy-orchestrator/internal/debate"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/export"
)

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	cfg := s.cfg
	pbCount := len(s.playbooks)
	s.mu.RUnlock()
	dbWritable := false
	if s.store != nil && s.store.DB() != nil {
		_, err := s.store.DB().Exec(`SELECT 1`)
		dbWritable = err == nil
	}
	writeJSON(w, http.StatusOK, cfg.BuildHealthReport(dbWritable, pbCount))
}

func (s *Server) handlePlaybooks(w http.ResponseWriter, r *http.Request) {
	if repo := strings.TrimSpace(r.URL.Query().Get("repo_path")); repo != "" {
		_ = s.ReloadRuntime(repo)
	}
	s.mu.RLock()
	list := make([]any, 0, len(s.playbooks))
	keys := make([]string, 0, len(s.playbooks))
	for k := range s.playbooks {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		list = append(list, s.playbooks[k])
	}
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"playbooks": list})
}

func (s *Server) handleListRooms(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rooms, err := s.store.ListRooms(r.Context(), q.Get("status"), q.Get("playbook_id"), q.Get("parent_room_id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rooms": rooms})
}

func (s *Server) handleCreateRoom(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PlaybookID    string         `json:"playbookId"`
		Title         string         `json:"title"`
		WorkspaceMode string         `json:"workspaceMode"`
		RepoPath      string         `json:"repoPath"`
		BaseBranch    string         `json:"baseBranch"`
		Prompt        string         `json:"prompt"`
		AutoStart     *bool          `json:"autoStart"`
		Vars          map[string]any `json:"vars"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.PlaybookID) == "" || strings.TrimSpace(body.Title) == "" {
		writeError(w, http.StatusBadRequest, "playbookId and title required")
		return
	}
	if body.WorkspaceMode == "" {
		if body.RepoPath != "" {
			body.WorkspaceMode = domain.WorkspaceGitWorktree
		} else {
			body.WorkspaceMode = domain.WorkspaceScratchRO
		}
	}
	var ctxMeta map[string]any
	if len(body.Vars) > 0 {
		ctxMeta = map[string]any{"vars": body.Vars}
	}
	rm := domain.Room{
		PlaybookID:    strings.TrimSpace(body.PlaybookID),
		Title:         strings.TrimSpace(body.Title),
		Status:        domain.RoomIntake,
		WorkspaceMode: body.WorkspaceMode,
		RepoPath:      strings.TrimSpace(body.RepoPath),
		BaseBranch:    body.BaseBranch,
		ContextMeta:   ctxMeta,
	}
	if err := s.store.CreateRoom(r.Context(), &rm); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rm.RepoPath != "" {
		_ = s.ReloadRuntime(rm.RepoPath)
	}
	auto := body.AutoStart == nil || *body.AutoStart
	var run *domain.Run
	var runErrMsg string
	if auto && s.engine != nil {
		started, rerr := s.engine.StartRun(r.Context(), rm.ID, domain.TriggerInitialDAG, body.Prompt)
		if rerr == nil {
			run = &started
		} else {
			runErrMsg = rerr.Error()
		}
	}
	resp := map[string]any{"room": rm, "run": run}
	if runErrMsg != "" {
		resp["runError"] = runErrMsg
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleGetRoom(w http.ResponseWriter, r *http.Request) {
	detail, err := s.store.GetRoomDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleDeleteRoom(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteRoom(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) handleStartRun(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Prompt string `json:"prompt"`
	}
	_ = decodeJSONBody(r, &body)
	run, err := s.engine.StartRun(r.Context(), r.PathValue("id"), domain.TriggerInitialDAG, body.Prompt)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"run": run})
}

func (s *Server) handleResumeRun(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Note string `json:"note"`
	}
	_ = decodeJSONBody(r, &body)
	run, err := s.engine.ResumeRun(r.Context(), r.PathValue("id"), r.PathValue("runId"), body.Note)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run})
}

func (s *Server) handleCancelRun(w http.ResponseWriter, r *http.Request) {
	if err := s.engine.CancelRun(r.Context(), r.PathValue("id"), r.PathValue("runId")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": true})
}

func (s *Server) handleSteerRoom(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Note string `json:"note"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	live, err := s.engine.SteerRoom(r.Context(), r.PathValue("id"), body.Note)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deliveredLiveStdin": live, "queuedForPoll": true})
}

func (s *Server) handleListGuardrails(w http.ResponseWriter, r *http.Request) {
	reports, err := s.store.ListGuardrailReports(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"guardrailReports": reports})
}

func (s *Server) handleListHITL(w http.ResponseWriter, r *http.Request) {
	cps, err := s.store.ListHITLCheckpoints(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"hitlCheckpoints": cps})
}

func (s *Server) handleListHITLResolutions(w http.ResponseWriter, r *http.Request) {
	res, err := s.store.ListHITLResolutions(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"hitlResolutions": res})
}

func (s *Server) handleOverrideHITLResolution(w http.ResponseWriter, r *http.Request) {
	if s.engine == nil {
		writeError(w, http.StatusServiceUnavailable, "engine unavailable")
		return
	}
	roomID := r.PathValue("id")
	resID := r.PathValue("resId")
	var body struct {
		Note  string `json:"note"`
		Pause *bool  `json:"pause"`
	}
	_ = decodeJSONBody(r, &body)
	pause := body.Pause == nil || *body.Pause
	updated, cp, err := s.engine.HITL().OverrideResolution(r.Context(), roomID, resID, body.Note, pause)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"resolution": updated,
		"checkpoint": cp,
		"overridden": true,
	})
}

func (s *Server) handleListWatchCursors(w http.ResponseWriter, r *http.Request) {
	cursors, err := s.store.ListWatchCursorsByRoom(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"watchCursors": cursors})
}

func (s *Server) handleTriggerWatch(w http.ResponseWriter, r *http.Request) {
	if s.engine == nil {
		writeError(w, http.StatusServiceUnavailable, "engine unavailable")
		return
	}
	roomID := r.PathValue("id")
	stageID := r.PathValue("stageId")
	if _, err := s.store.GetRoom(r.Context(), roomID); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	triggered := s.engine.TriggerWatchNow(roomID, stageID)
	writeJSON(w, http.StatusOK, map[string]any{
		"roomId":    roomID,
		"stageId":   stageID,
		"triggered": triggered,
	})
}

func (s *Server) handlePostMessage(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("id")
	var body struct {
		Text string `json:"text"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	m := &domain.RoomMessage{
		RoomID:      roomID,
		MessageKind: domain.MsgKindHuman,
		ActorID:     "act_human_owner",
		AuthorBadge: "Owner",
		SummaryMD:   body.Text,
		CreatedVia:  "ui",
	}
	if err := s.store.AddMessage(r.Context(), m); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.Broadcast(domain.SSEEvent{Type: "room.message", RoomID: roomID, Payload: m})
	writeJSON(w, http.StatusCreated, map[string]any{"message": m})
}

func (s *Server) handlePostDecision(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("id")
	var body struct {
		CheckpointID string `json:"checkpointId"`
		FindingID    string `json:"findingId"`
		Decision     string `json:"decision"`
		Verdict      string `json:"verdict"`
		ChosenOption string `json:"chosenOption"`
		Note         string `json:"note"`
		Rejected     bool   `json:"rejected"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.CheckpointID != "" && s.engine != nil {
		cp, err := s.engine.HITL().Resolve(r.Context(), body.CheckpointID, firstNonEmpty(body.ChosenOption, body.Decision, "Approve"), body.Note, body.Rejected)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"checkpoint": cp})
		return
	}
	if body.FindingID != "" {
		verdict := firstNonEmpty(body.Verdict, domain.VerdictAccepted)
		if err := s.store.SetFindingHumanVerdict(r.Context(), body.FindingID, verdict, body.ChosenOption, body.Note); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_ = s.store.AddHitlDecision(r.Context(), &domain.HitlDecision{
			RoomID: roomID, DecisionKind: verdict, FindingID: body.FindingID, ChosenOption: body.ChosenOption, Note: body.Note,
		})
		writeJSON(w, http.StatusOK, map[string]any{"resolvedFinding": body.FindingID})
		return
	}
	writeError(w, http.StatusBadRequest, "checkpointId or findingId required")
}

func (s *Server) handleApproveRoom(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("id")
	var body struct {
		Note  string `json:"note"`
		Merge bool   `json:"merge"`
	}
	_ = decodeJSONBody(r, &body)

	rm, err := s.store.GetRoom(r.Context(), roomID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	var mergeSHA string
	if body.Merge && rm.WorkspaceMode == domain.WorkspaceGitWorktree && rm.WorktreePath != "" {
		sha, merr := s.engine.WorkspaceMgr().MergeWorktree(r.Context(), rm.RepoPath, rm.WorktreePath, rm.BaseBranch, rm.BranchName, rm.IsolatedGitMeta)
		if merr != nil {
			writeError(w, http.StatusConflict, merr.Error())
			return
		}
		mergeSHA = sha
		_ = s.store.UpdateRoomStatus(r.Context(), roomID, domain.RoomMerged)
	} else {
		_ = s.store.UpdateRoomStatus(r.Context(), roomID, domain.RoomApproved)
	}
	if cps, err := s.store.ListHITLCheckpoints(r.Context(), roomID); err == nil {
		for _, cp := range cps {
			if cp.Status == domain.HITLWaiting {
				_ = s.store.ResolveHITLCheckpoint(r.Context(), cp.ID, domain.HITLApproved, "Approve", body.Note)
			}
		}
	}
	if lr, lerr := s.store.GetLatestRunByRoom(r.Context(), roomID); lerr == nil && lr.Status == domain.RunWaitingHITL {
		_, _ = s.engine.ResumeRun(r.Context(), roomID, lr.ID, firstNonEmpty(body.Note, "Approved"))
	}
	_ = s.store.AddHitlDecision(r.Context(), &domain.HitlDecision{
		RoomID: roomID, DecisionKind: "APPROVE", Note: body.Note,
	})
	s.hub.Broadcast(domain.SSEEvent{Type: "room.status", RoomID: roomID, Payload: map[string]string{"status": domain.RoomApproved}})
	writeJSON(w, http.StatusOK, map[string]any{"approved": true, "mergeSha": mergeSHA})
}

func (s *Server) handleDiff(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("id")
	key := r.URL.Query().Get("artifact")
	arts, err := s.store.ListArtifacts(r.Context(), roomID)
	if err != nil || len(arts) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"rows": []any{}, "unifiedPatch": ""})
		return
	}
	var filtered []domain.Artifact
	for _, a := range arts {
		if key == "" || a.ArtifactKey == key {
			filtered = append(filtered, a)
		}
	}
	if len(filtered) == 0 {
		filtered = arts
	}
	latest := filtered[len(filtered)-1]
	oldText := ""
	oldLabel := "empty"
	if len(filtered) >= 2 {
		prev := filtered[len(filtered)-2]
		oldText = prev.ContentMD
		oldLabel = fmt.Sprintf("%s v%d", prev.ArtifactKey, prev.Version)
	}
	diff := debate.ComputeDiff(oldText, latest.ContentMD, oldLabel, fmt.Sprintf("%s v%d", latest.ArtifactKey, latest.Version))
	writeJSON(w, http.StatusOK, diff)
}

func (s *Server) handleExportArtifact(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("id")
	key := r.PathValue("key")
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	download := strings.TrimSpace(r.URL.Query().Get("download")) == "1"
	ver, _ := strconv.Atoi(r.URL.Query().Get("version"))
	var art domain.Artifact
	var err error
	if ver > 0 {
		art, err = s.store.GetArtifactVersion(r.Context(), roomID, key, ver)
	} else {
		art, err = s.store.GetLatestArtifact(r.Context(), roomID, key)
	}
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	safeKey := sanitizeDownloadName(key, "artifact")
	switch format {
	case "html":
		out := export.ExportHTMLWithFormat(art.Title, art.Format, art.ContentMD)
		disp := "inline"
		if download {
			disp = "attachment"
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s-v%d.html"`, disp, safeKey, art.Version))
		http.ServeContent(w, r, safeKey+".html", time.Now(), bytes.NewReader(out))
	default:
		out := export.ExportMarkdown(art.Title, art.ContentMD)
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-v%d.md"`, safeKey, art.Version))
		_, _ = w.Write(out)
	}
}

func (s *Server) handleGetSharedContext(w http.ResponseWriter, r *http.Request) {
	sc, err := s.store.GetLatestSharedContext(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sharedContext": sc})
}

func (s *Server) handleUpdateSharedContext(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("id")
	var body struct {
		Summary string `json:"summary"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	snap := domain.SharedContextSnapshot{
		RoomID:     roomID,
		UpdatedBy:  "human",
		Summary:    body.Summary,
		RenderedMD: "# Shared Context\n\n" + body.Summary,
		NeutralMD:  "# Neutral Context\n\n" + body.Summary,
	}
	if err := s.store.SaveSharedContextNextVersion(r.Context(), &snap); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.Broadcast(domain.SSEEvent{Type: "shared_context.updated", RoomID: roomID, Payload: snap})
	writeJSON(w, http.StatusOK, map[string]any{"sharedContext": snap})
}

func (s *Server) handleModelROI(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.QueryModelROI(r.Context(), r.URL.Query().Get("playbook"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
