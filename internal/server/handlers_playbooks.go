package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"agy-orchestrator/internal/agy"
	"agy-orchestrator/internal/playbook"
)

func (s *Server) handleUpsertPlaybook(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Playbook   *playbook.Playbook `json:"playbook"`
		YAML       string             `json:"yaml"`
		RepoPath   string             `json:"repoPath"`
		SyncAgents *bool              `json:"syncAgents"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var pb playbook.Playbook
	if strings.TrimSpace(body.YAML) != "" {
		parsed, err := playbook.ParseAndValidate([]byte(body.YAML))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		pb = parsed
	} else if body.Playbook != nil {
		pb = *body.Playbook
	} else {
		writeError(w, http.StatusBadRequest, "playbook or yaml required")
		return
	}

	if pathID := strings.TrimSpace(r.PathValue("id")); pathID != "" {
		pb.ID = pathID
	}
	playbook.NormalizeDefaults(&pb)
	if err := playbook.Validate(pb); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	repoPath := strings.TrimSpace(body.RepoPath)
	s.mu.RLock()
	cfg := s.cfg
	s.mu.RUnlock()

	dst := playbook.PlaybookPathForSave(cfg.PlaybooksDir, repoPath, pb.ID)
	if err := playbook.SaveFile(dst, pb); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var agentsWritten []string
	shouldSync := body.SyncAgents == nil || *body.SyncAgents
	if repoPath != "" && shouldSync {
		archs, _ := playbook.LoadArchetypes()
		for roleID, role := range pb.Roles {
			resolved := playbook.ResolveRole(roleID, role, archs, repoPath)
			agentPath := filepath.Join(repoPath, ".agents", "agents", roleID, "agent.md")
			if err := os.MkdirAll(filepath.Dir(agentPath), 0o755); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if err := os.WriteFile(agentPath, []byte(agy.RenderAgentMarkdown(roleID, resolved)), 0o644); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			agentsWritten = append(agentsWritten, agentPath)
		}
		_ = agy.EnsureGitInfoExclude(repoPath, agy.DefaultRuntimeExcludePatterns()...)
	}

	_ = s.ReloadRuntime(repoPath)
	s.mu.RLock()
	loadedPB, hasLoaded := s.playbooks[pb.ID]
	s.mu.RUnlock()
	if !hasLoaded {
		loadedPB = pb
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"savedPath":     dst,
		"playbook":      loadedPB,
		"agentsWritten": agentsWritten,
		"reloaded":      true,
	})
}

func (s *Server) handleDeletePlaybook(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || strings.ContainsAny(id, `/\`) || id == "." || id == ".." {
		writeError(w, http.StatusBadRequest, "invalid playbook id")
		return
	}
	s.mu.RLock()
	cfg := s.cfg
	s.mu.RUnlock()

	removed := false
	for _, ext := range []string{".yaml", ".yml"} {
		target := filepath.Join(cfg.PlaybooksDir, id+ext)
		if err := os.Remove(target); err == nil {
			removed = true
		}
	}
	if !removed {
		writeError(w, http.StatusNotFound, "global custom playbook not found (embedded starter playbooks cannot be deleted)")
		return
	}
	_ = s.ReloadRuntime()
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id, "reloaded": true})
}
