package server

import (
	"net/http"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"agy-orchestrator/internal/catalog"
	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/playbook"
)

func (s *Server) handleGetSettings(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	cfg := s.cfg
	s.mu.RUnlock()
	home, _ := os.UserHomeDir()
	writeJSON(w, http.StatusOK, map[string]any{
		"port":           cfg.Port,
		"mcpUrl":         cfg.MCPURL(),
		"aoHome":         cfg.AOHome,
		"agy":            config.ProbeAgyHost(home, cfg.AgyBinary),
		"system1Backend": cfg.System1BackendLabel(),
		"system2Backend": cfg.System2BackendLabel(),
		"secrets":        config.BuildSettingsStatuses(cfg),
	})
}

func (s *Server) handleListAgyModels(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	cfg := s.cfg
	s.mu.RUnlock()
	models, live := config.DiscoverAgyModels(r.Context(), cfg.AgyBinary)
	archetypes, _ := playbook.LoadArchetypes()
	skills, _ := catalog.ListSkills()
	home, _ := os.UserHomeDir()
	writeJSON(w, http.StatusOK, map[string]any{
		"live":                     live,
		"hostOrchestratorDefaults": config.ProbeAgyOrchestratorDefaults(home),
		"models":                   models,
		"archetypes":               archetypes,
		"skills":                   skills,
	})
}

func (s *Server) handleSaveSecrets(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Updates   map[string]string `json:"updates"`
		ClearKeys []string          `json:"clearKeys"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mu.RLock()
	cfg := s.cfg
	s.mu.RUnlock()
	if err := config.SaveSecretsFile(cfg.SecretsPath, body.Updates, body.ClearKeys); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg.RefreshFromEnv()
	writeJSON(w, http.StatusOK, map[string]any{
		"saved":          true,
		"system1Backend": cfg.System1BackendLabel(),
		"system2Backend": cfg.System2BackendLabel(),
		"secrets":        config.BuildSettingsStatuses(cfg),
	})
}

func (s *Server) handleReloadSettings(w http.ResponseWriter, _ *http.Request) {
	if err := s.ReloadRuntime(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.mu.RLock()
	pbCount := len(s.playbooks)
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"reloaded": true, "playbooksLoaded": pbCount})
}

func (s *Server) handleImportWorkmesh(w http.ResponseWriter, r *http.Request) {
	var body struct {
		YAML     string `json:"yaml"`
		RepoPath string `json:"repoPath"`
		Save     bool   `json:"save"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	pb, notes, err := playbook.ImportWorkmeshPlaybook([]byte(body.YAML))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	outYAML, _ := yaml.Marshal(&pb)
	var savedPath string
	if body.Save {
		s.mu.RLock()
		cfg := s.cfg
		s.mu.RUnlock()
		if body.RepoPath != "" {
			savedPath = filepath.Join(body.RepoPath, ".ao", "playbook.yaml")
		} else {
			savedPath = filepath.Join(cfg.PlaybooksDir, pb.ID+".yaml")
		}
		if err := playbook.SaveFile(savedPath, pb); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_ = s.ReloadRuntime()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"playbook":  pb,
		"yaml":      string(outYAML),
		"notes":     notes,
		"savedPath": savedPath,
	})
}
