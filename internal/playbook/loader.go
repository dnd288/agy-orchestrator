package playbook

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"agy-orchestrator/internal/catalog"
	"agy-orchestrator/internal/domain"
)

// ArchetypeSpec describes parsed frontmatter + system prompt from an archetype or project .agents agent.md file.
type ArchetypeSpec struct {
	ID                     string                         `json:"id"`
	Description            string                         `json:"description"`
	Model                  string                         `json:"model,omitempty"`
	Orchestrator           *domain.RoleOrchestratorConfig `json:"orchestrator,omitempty"`
	MainAgent              bool                           `json:"mainAgent,omitempty"`
	Subagent               bool                           `json:"subagent,omitempty"`
	CommandExecutionPolicy string                         `json:"commandExecutionPolicy,omitempty"`
	Skills                 []string                       `json:"skills,omitempty"`
	Prompt                 string                         `json:"prompt,omitempty"`
}

// ParseAgentMarkdown splits `--- frontmatter ---` + `# System Prompt` from an agent.md file.
func ParseAgentMarkdown(id, raw string) ArchetypeSpec {
	spec := ArchetypeSpec{ID: id}
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "---") {
		spec.Prompt = trimmed
		return spec
	}
	rest := strings.TrimPrefix(trimmed, "---")
	idx := strings.Index(rest, "\n---")
	if idx < 0 {
		spec.Prompt = trimmed
		return spec
	}
	fm := strings.TrimSpace(rest[:idx])
	body := strings.TrimSpace(rest[idx+4:])

	var meta struct {
		Name                   string                         `yaml:"name"`
		Description            string                         `yaml:"description"`
		MainAgent              bool                           `yaml:"mainAgent"`
		Subagent               bool                           `yaml:"subagent"`
		Model                  string                         `yaml:"model"`
		Orchestrator           *domain.RoleOrchestratorConfig `yaml:"orchestrator"`
		CommandExecutionPolicy string                         `yaml:"commandExecutionPolicy"`
		Skills                 []string                       `yaml:"skills"`
	}
	if yaml.Unmarshal([]byte(fm), &meta) == nil {
		if strings.TrimSpace(meta.Name) != "" {
			spec.ID = strings.TrimSpace(meta.Name)
		}
		spec.Description = strings.TrimSpace(meta.Description)
		spec.MainAgent = meta.MainAgent
		spec.Subagent = meta.Subagent
		spec.Model = strings.TrimSpace(meta.Model)
		if meta.Orchestrator != nil && meta.Orchestrator.IsActive() {
			spec.Orchestrator = meta.Orchestrator
		}
		spec.CommandExecutionPolicy = strings.TrimSpace(meta.CommandExecutionPolicy)
		for _, sk := range meta.Skills {
			s := strings.TrimPrefix(strings.TrimSpace(sk), "//skills/")
			if s != "" {
				spec.Skills = append(spec.Skills, s)
			}
		}
	}
	spec.Prompt = strings.TrimSpace(strings.TrimPrefix(body, "# System Prompt"))
	return spec
}

func LoadArchetypes() (map[string]ArchetypeSpec, error) {
	entries, err := catalog.ListArchetypes()
	if err != nil {
		return nil, err
	}
	out := make(map[string]ArchetypeSpec, len(entries))
	for _, e := range entries {
		out[e.Name] = ParseAgentMarkdown(e.Name, e.Content)
	}
	return out, nil
}

// ResolveRole merges archetype defaults + optional project .agents/agents/<role>/agent.md overlay into r.
func ResolveRole(roleID string, r Role, archetypes map[string]ArchetypeSpec, repoPath string) Role {
	resolved := r
	if archID := strings.TrimSpace(r.Archetype); archID != "" {
		if a, ok := archetypes[archID]; ok {
			if !resolved.UsesOrchestrator() && strings.TrimSpace(resolved.Model) == "" {
				if a.Orchestrator != nil && a.Orchestrator.IsActive() {
					oc := *a.Orchestrator
					resolved.Orchestrator = &oc
				}
				if a.Model != "" {
					resolved.Model = a.Model
				}
			}
			if !resolved.ReadOnly && strings.EqualFold(a.CommandExecutionPolicy, "sandbox") {
				resolved.ReadOnly = true
			}
			if len(resolved.Skills) == 0 && len(a.Skills) > 0 {
				resolved.Skills = append([]string{}, a.Skills...)
			}
			if strings.TrimSpace(resolved.Soul) == "" && a.Prompt != "" {
				resolved.Soul = a.Prompt
			}
		}
	}
	if strings.TrimSpace(repoPath) != "" {
		agentMD := filepath.Join(repoPath, ".agents", "agents", roleID, "agent.md")
		if raw, err := os.ReadFile(agentMD); err == nil {
			spec := ParseAgentMarkdown(roleID, string(raw))
			if strings.TrimSpace(resolved.Soul) == "" && spec.Prompt != "" {
				resolved.Soul = spec.Prompt
			}
			if !resolved.UsesOrchestrator() && strings.TrimSpace(resolved.Model) == "" {
				if spec.Orchestrator != nil && spec.Orchestrator.IsActive() {
					oc := *spec.Orchestrator
					resolved.Orchestrator = &oc
				}
				if spec.Model != "" {
					resolved.Model = spec.Model
				}
			}
			if len(resolved.Skills) == 0 && len(spec.Skills) > 0 {
				resolved.Skills = append([]string{}, spec.Skills...)
			}
			if !resolved.ReadOnly && strings.EqualFold(spec.CommandExecutionPolicy, "sandbox") {
				resolved.ReadOnly = true
			}
		}
	}
	if resolved.UsesOrchestrator() {
		resolved.Effort = ""
	}
	return resolved
}

// LoadProjectPlaybooks discovers all project-native playbooks in <repo>/.ao/playbook.yaml (legacy single-file)
// and <repo>/.ao/playbooks/*.yaml|*.yml (canonical multi-playbook directory). Files in .ao/playbooks/ override
// .ao/playbook.yaml when both declare the same id.
func LoadProjectPlaybooks(repoPath string) (map[string]Playbook, error) {
	repo := strings.TrimSpace(repoPath)
	out := map[string]Playbook{}
	if repo == "" {
		return out, nil
	}
	archs, _ := LoadArchetypes()
	loadOne := func(p string) {
		pb, err := LoadFile(p)
		if err != nil {
			return
		}
		pb.Source = "project"
		pb.ProjectPath = repo
		for rID, role := range pb.Roles {
			pb.Roles[rID] = ResolveRole(rID, role, archs, repo)
		}
		out[pb.ID] = pb
	}

	// 1. Backward-compatible single-file overlay: <repo>/.ao/playbook.yaml
	loadOne(filepath.Join(repo, ".ao", "playbook.yaml"))

	// 2. Canonical multi-playbook directory: <repo>/.ao/playbooks/*.yaml|*.yml
	pbDir := filepath.Join(repo, ".ao", "playbooks")
	if entries, err := os.ReadDir(pbDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext != ".yaml" && ext != ".yml" {
				continue
			}
			loadOne(filepath.Join(pbDir, e.Name()))
		}
	}
	return out, nil
}

// LoadCatalog merges embedded starter playbooks, global playbooksDir, and optional project-native
// <repo>/.ao/playbooks/*.yaml (+ legacy <repo>/.ao/playbook.yaml) overlays.
func LoadCatalog(globalDir string, projectDirs ...string) (map[string]Playbook, []Playbook, error) {
	byID := map[string]Playbook{}

	// 1. Embedded starter playbooks
	emb, err := catalog.ListPlaybooks()
	if err != nil {
		return nil, nil, err
	}
	for name, raw := range emb {
		pb, perr := ParseAndValidate(raw)
		if perr != nil {
			return nil, nil, fmt.Errorf("embedded playbook %s: %w", name, perr)
		}
		pb.Source = "embedded"
		byID[pb.ID] = pb
	}

	// 2. Global user directory overrides/additions (reusable cross-repo templates)
	if strings.TrimSpace(globalDir) != "" {
		if entries, err := os.ReadDir(globalDir); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				ext := strings.ToLower(filepath.Ext(e.Name()))
				if ext != ".yaml" && ext != ".yml" {
					continue
				}
				p := filepath.Join(globalDir, e.Name())
				pb, lerr := LoadFile(p)
				if lerr != nil {
					continue
				}
				pb.Source = "global"
				byID[pb.ID] = pb
			}
		}
	}

	// 3. Project-native <repo>/.ao/playbook.yaml & <repo>/.ao/playbooks/*.yaml overlays
	for _, repo := range projectDirs {
		if strings.TrimSpace(repo) == "" {
			continue
		}
		projMap, _ := LoadProjectPlaybooks(repo)
		for id, pb := range projMap {
			byID[id] = pb
		}
	}

	keys := make([]string, 0, len(byID))
	for k := range byID {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	archs, _ := LoadArchetypes()
	list := make([]Playbook, 0, len(keys))
	for _, k := range keys {
		pb := byID[k]
		if len(pb.Roles) > 0 && pb.Source != "project" {
			for rID, role := range pb.Roles {
				pb.Roles[rID] = ResolveRole(rID, role, archs, pb.ProjectPath)
			}
			byID[k] = pb
		}
		list = append(list, pb)
	}
	return byID, list, nil
}

// PlaybookPathForSave resolves the YAML path when saving a global or project playbook.
// Project-native playbooks live inside <repo>/.ao/playbooks/<id>.yaml (never polluting global ~/.ao/playbooks/).
func PlaybookPathForSave(globalDir, repoPath, playbookID string) string {
	id := strings.TrimSpace(playbookID)
	if strings.TrimSpace(repoPath) != "" {
		return filepath.Join(repoPath, ".ao", "playbooks", id+".yaml")
	}
	return filepath.Join(globalDir, id+".yaml")
}

// GuardrailsForStage merges playbook defaults + stage pod guardrails + role read-only lock.
func GuardrailsForStage(pb Playbook, st Stage) domain.PodGuardrails {
	var g domain.PodGuardrails
	if st.Pod != nil {
		g = st.Pod.Guardrails
	}
	if r, ok := pb.Roles[st.Role]; ok && r.ReadOnly {
		g.ReadOnly = true
	}
	if g.TimeoutSec <= 0 {
		if st.TimeoutSec > 0 {
			g.TimeoutSec = st.TimeoutSec
		} else {
			g.TimeoutSec = 900
		}
	}
	if g.OnScopeViolation == "" {
		g.OnScopeViolation = domain.ScopeViolationRollbackAndFail
	}
	if len(g.ProtectedPaths) == 0 && !g.ReadOnly {
		g.ProtectedPaths = []string{".env*", "*.pem", "*.key", "secrets*"}
	}
	return g
}
