package playbook

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
)

const (
	MaxAllowedLoops          = 25
	MaxSupervisorTurns       = 10
	MaxSupervisorDelegations = 24
	MaxSupervisorParallel    = 8
)

var validStageKinds = map[string]bool{
	"pod":           true,
	"command_gate":  true,
	"decision_gate": true,
	"review_loop":   true,
	"loop_group":    true,
	"supervisor":    true,
	"hitl_gate":     true,
	"watch":         true,
}

var validEfforts = map[string]bool{
	"":       true,
	"none":   true,
	"low":    true,
	"medium": true,
	"high":   true,
	"xhigh":  true,
	"max":    true,
}

var validPodModes = map[string]bool{
	"":         true,
	"single":   true,
	"subagent": true,
	"workflow": true,
	"swarm":    true,
	"boost":    true,
	"teamwork": true,
}

var validTeamworkIntegrity = map[string]bool{
	"":            true,
	"development": true,
	"demo":        true,
	"benchmark":   true,
}

var validAgyWorkspaces = map[string]bool{
	"":        true,
	"inherit": true,
	"share":   true,
	"branch":  true,
}

// IsDestructiveCommand enforces System 0 shell safety guardrails.
func IsDestructiveCommand(cmd string) bool {
	low := strings.ToLower(strings.TrimSpace(cmd))
	if low == "" {
		return false
	}
	blocked := []string{
		"git push --force",
		"git push -f",
		"rm -rf /",
		"git reset --hard",
	}
	for _, pat := range blocked {
		if strings.Contains(low, pat) {
			return true
		}
	}
	return false
}

func ParseAndValidate(raw []byte) (Playbook, error) {
	var pb Playbook
	if err := yaml.Unmarshal(raw, &pb); err != nil {
		return Playbook{}, fmt.Errorf("parse playbook YAML: %w", err)
	}
	NormalizeDefaults(&pb)
	if err := Validate(pb); err != nil {
		return Playbook{}, err
	}
	return pb, nil
}

func LoadFile(path string) (Playbook, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Playbook{}, fmt.Errorf("read playbook %s: %w", path, err)
	}
	pb, err := ParseAndValidate(raw)
	if err != nil {
		return Playbook{}, fmt.Errorf("validate playbook %s: %w", path, err)
	}
	return pb, nil
}

func SaveFile(path string, pb Playbook) error {
	NormalizeDefaults(&pb)
	if err := Validate(pb); err != nil {
		return err
	}
	out, err := yaml.Marshal(&pb)
	if err != nil {
		return fmt.Errorf("marshal playbook %s: %w", pb.ID, err)
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("mkdir playbooks dir: %w", err)
		}
	}
	tmp, err := os.CreateTemp(dir, ".playbook-*.yaml")
	if err != nil {
		return fmt.Errorf("create temp playbook: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(out); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename playbook: %w", err)
	}
	cleanup = false
	return nil
}

func NormalizeDefaults(pb *Playbook) {
	if strings.TrimSpace(pb.APIVersion) == "" {
		pb.APIVersion = "ao/v1"
	}
	if strings.TrimSpace(pb.WorkspaceMode) == "" {
		pb.WorkspaceMode = domain.WorkspaceProjectDir
	}
	for id, r := range pb.Roles {
		if strings.TrimSpace(r.Mention) == "" {
			r.Mention = "@" + id
		}
		if strings.TrimSpace(r.Label) == "" {
			r.Label = id
		}
		if r.UsesOrchestrator() {
			if r.Orchestrator != nil && r.Orchestrator.IsActive() {
				r.Orchestrator.Enabled = true
				r.Orchestrator.Planner = strings.TrimSpace(r.Orchestrator.Planner)
				r.Orchestrator.Executor = strings.TrimSpace(r.Orchestrator.Executor)
			}
			r.Model = r.EffectiveModel()
			r.Effort = ""
		} else if strings.TrimSpace(r.Model) == "" {
			if r.ReadOnly {
				r.Model = "gemini-4-carbon-high"
			} else {
				r.Model = "gemini-4-neon-high"
			}
		}
		// Anti-fluff hygiene: strip legacy citation-discipline automatically
		var cleanSkills []string
		for _, sk := range r.Skills {
			if strings.TrimSpace(sk) == "" || strings.EqualFold(strings.TrimSpace(sk), "citation-discipline") {
				continue
			}
			cleanSkills = append(cleanSkills, strings.TrimSpace(sk))
		}
		r.Skills = cleanSkills
		if len(r.FallbackModels) > 0 {
			seenFB := map[string]bool{strings.ToLower(strings.TrimSpace(r.EffectiveModel())): true}
			var cleanFB []string
			for _, fb := range r.FallbackModels {
				tr := strings.TrimSpace(fb)
				low := strings.ToLower(tr)
				if tr == "" || seenFB[low] {
					continue
				}
				seenFB[low] = true
				cleanFB = append(cleanFB, tr)
			}
			r.FallbackModels = cleanFB
		}
		pb.Roles[id] = r
	}
	for i := range pb.Stages {
		normalizeStage(&pb.Stages[i])
	}
}

func normalizeStage(s *Stage) {
	if s.Kind == "pod" && s.Pod == nil {
		s.Pod = &PodConfig{Mode: domain.PodModeSingle, Workspace: domain.AgyWorkspaceInherit}
	}
	if s.Pod != nil {
		if s.Pod.Mode == "" {
			s.Pod.Mode = domain.PodModeSingle
		}
		if s.Pod.Workspace == "" {
			if s.Pod.Mode == domain.PodModeWorkflow {
				s.Pod.Workspace = domain.AgyWorkspaceShare
			} else if s.Pod.Mode == domain.PodModeSwarm {
				s.Pod.Workspace = domain.AgyWorkspaceBranch
			} else {
				s.Pod.Workspace = domain.AgyWorkspaceInherit
			}
		}
		if s.Pod.Guardrails.OnScopeViolation == "" {
			s.Pod.Guardrails.OnScopeViolation = domain.ScopeViolationRollbackAndFail
		}
		if s.Pod.Mode == domain.PodModeTeamwork && strings.TrimSpace(s.Pod.TeamworkIntegrity) == "" {
			s.Pod.TeamworkIntegrity = domain.TeamworkIntegrityDevelopment
		}
	}
	if s.Kind == "watch" && s.Watch != nil {
		if strings.TrimSpace(s.Watch.Interval) == "" {
			s.Watch.Interval = "30s"
		}
		if strings.TrimSpace(s.Watch.Timeout) == "" {
			s.Watch.Timeout = "4h"
		}
		if strings.TrimSpace(s.Watch.CommandTimeout) == "" {
			s.Watch.CommandTimeout = "15s"
		}
		if s.Watch.MaxPolls == 0 {
			s.Watch.MaxPolls = 480
		}
		if strings.TrimSpace(s.Watch.TriggerWhen) == "" {
			s.Watch.TriggerWhen = "len(new_items) > 0"
		}
		if strings.TrimSpace(s.Watch.Mode) == "" {
			s.Watch.Mode = "once"
		}
		if strings.TrimSpace(s.Watch.OnTimeout) == "" {
			s.Watch.OnTimeout = "suspend"
		}
	}
	for i := range s.Stages {
		normalizeStage(&s.Stages[i])
	}
}

func Validate(pb Playbook) error {
	if strings.TrimSpace(pb.ID) == "" {
		return fmt.Errorf("playbook id is required")
	}
	if pb.APIVersion != "" && pb.APIVersion != "ao/v1" {
		return fmt.Errorf("playbook %q unsupported api_version %q (expected ao/v1)", pb.ID, pb.APIVersion)
	}
	switch pb.WorkspaceMode {
	case domain.WorkspaceScratchRO, domain.WorkspaceProjectDir, domain.WorkspaceGitWorktree:
	default:
		return fmt.Errorf("playbook %q invalid workspace_mode %q (expected scratch_ro|project_dir|git_worktree)", pb.ID, pb.WorkspaceMode)
	}
	if len(pb.Roles) == 0 {
		return fmt.Errorf("playbook %q: roles cannot be empty", pb.ID)
	}
	for roleID, r := range pb.Roles {
		if !validEfforts[strings.ToLower(strings.TrimSpace(r.Effort))] {
			return fmt.Errorf("role %q has invalid effort %q", roleID, r.Effort)
		}
		if r.Orchestrator != nil {
			if config.IsOrchestratorModel(r.Orchestrator.Planner) {
				return fmt.Errorf("role %q orchestrator.planner %q cannot itself be an orchestrator model", roleID, r.Orchestrator.Planner)
			}
			if config.IsOrchestratorModel(r.Orchestrator.Executor) {
				return fmt.Errorf("role %q orchestrator.executor %q cannot itself be an orchestrator model", roleID, r.Orchestrator.Executor)
			}
		}
	}
	if len(pb.Stages) == 0 {
		return fmt.Errorf("playbook %q: stages cannot be empty", pb.ID)
	}
	if pb.HITL != nil {
		if pb.HITL.ConfidenceThreshold < 0 || pb.HITL.ConfidenceThreshold > 1 {
			return fmt.Errorf("playbook %q hitl.confidence_threshold=%.2f must be in 0..1", pb.ID, pb.HITL.ConfidenceThreshold)
		}
		if pb.HITL.MaxAutoAnswersPerStage < 0 {
			return fmt.Errorf("playbook %q hitl.max_auto_answers_per_stage must be >= 0", pb.ID)
		}
	}
	if pb.Batch != nil {
		switch strings.TrimSpace(pb.Batch.OnMergeConflict) {
		case "", "pause_item", "skip_merge", "resolve_pod":
		default:
			return fmt.Errorf("playbook %q batch.on_merge_conflict %q invalid (expected pause_item|skip_merge|resolve_pod)", pb.ID, pb.Batch.OnMergeConflict)
		}
		if rr := strings.TrimSpace(pb.Batch.ResolverRole); rr != "" {
			if _, ok := pb.Roles[rr]; !ok {
				return fmt.Errorf("playbook %q batch.resolver_role references unknown role %q", pb.ID, rr)
			}
		}
	}
	seenIDs := map[string]bool{}
	if err := validateStageList(pb, pb.Stages, seenIDs); err != nil {
		return err
	}
	return detectStageCycles(pb.Stages)
}

func validateStageList(pb Playbook, stages []Stage, seenIDs map[string]bool) error {
	topIDs := map[string]bool{}
	for _, s := range stages {
		if strings.TrimSpace(s.ID) == "" {
			return fmt.Errorf("stage with empty id")
		}
		if seenIDs[s.ID] {
			return fmt.Errorf("duplicate stage id %q", s.ID)
		}
		seenIDs[s.ID] = true
		topIDs[s.ID] = true
	}

	for _, s := range stages {
		if !validStageKinds[s.Kind] {
			return fmt.Errorf("stage %q has invalid kind %q", s.ID, s.Kind)
		}
		for _, dep := range s.DependsOn {
			if dep == s.ID {
				return fmt.Errorf("stage %q cannot depend on itself", s.ID)
			}
			if !topIDs[dep] && !seenIDs[dep] {
				return fmt.Errorf("stage %q depends_on unknown stage %q", s.ID, dep)
			}
		}

		if s.Pod != nil {
			if !validPodModes[s.Pod.Mode] {
				return fmt.Errorf("stage %q invalid pod.mode %q", s.ID, s.Pod.Mode)
			}
			if !validAgyWorkspaces[s.Pod.Workspace] {
				return fmt.Errorf("stage %q invalid pod.workspace %q", s.ID, s.Pod.Workspace)
			}
			if !validTeamworkIntegrity[strings.ToLower(strings.TrimSpace(s.Pod.TeamworkIntegrity))] {
				return fmt.Errorf("stage %q invalid pod.teamwork_integrity %q", s.ID, s.Pod.TeamworkIntegrity)
			}
			for _, wr := range s.Pod.WorkerRoles {
				if _, ok := pb.Roles[wr]; !ok {
					return fmt.Errorf("stage %q pod.worker_roles references unknown role %q", s.ID, wr)
				}
			}
			if sv := s.Pod.Guardrails.OnScopeViolation; sv != "" && sv != domain.ScopeViolationRollbackAndFail && sv != domain.ScopeViolationFail {
				return fmt.Errorf("stage %q invalid on_scope_violation %q", s.ID, sv)
			}
			if sp := strings.TrimSpace(s.Pod.Guardrails.SubagentPolicy); sp != "" && sp != domain.SubagentPolicyHard && sp != domain.SubagentPolicyWarn {
				return fmt.Errorf("stage %q invalid subagent_policy %q (expected hard|warn)", s.ID, sp)
			}
			if pct := s.Pod.Guardrails.SoftWrapupPct; pct != 0 && pct != -1 && (pct < 50 || pct > 95) {
				return fmt.Errorf("stage %q invalid soft_wrapup_pct %d (expected -1, 0, or 50..95)", s.ID, pct)
			}
		}

		switch s.Kind {
		case "pod":
			if s.Role != "" {
				if _, ok := pb.Roles[s.Role]; !ok {
					return fmt.Errorf("pod stage %q references unknown role %q", s.ID, s.Role)
				}
			} else if len(s.Tasks) == 0 {
				return fmt.Errorf("pod stage %q needs either role or tasks", s.ID)
			}
			for _, t := range s.Tasks {
				if _, ok := pb.Roles[t.Role]; !ok {
					return fmt.Errorf("pod stage %q task references unknown role %q", s.ID, t.Role)
				}
			}
		case "command_gate":
			if strings.TrimSpace(s.Cmd) == "" {
				return fmt.Errorf("command_gate %q missing cmd", s.ID)
			}
			if IsDestructiveCommand(s.Cmd) {
				return fmt.Errorf("command_gate %q violates System 0 destructive guardrail", s.ID)
			}
		case "decision_gate":
			if len(s.Questions) == 0 {
				return fmt.Errorf("decision_gate %q requires >= 1 question", s.ID)
			}
			for _, q := range s.Questions {
				switch q.Kind {
				case "noul":
				case "choice":
					if len(q.Options) < 2 {
						return fmt.Errorf("decision_gate %q choice %q needs >= 2 options", s.ID, q.ID)
					}
				case "score":
					if len(q.Scale) < 2 || len(q.Scale) > 10 {
						return fmt.Errorf("decision_gate %q score %q needs 2..10 entries", s.ID, q.ID)
					}
				default:
					return fmt.Errorf("decision_gate %q question %q invalid kind %q", s.ID, q.ID, q.Kind)
				}
			}
		case "review_loop":
			if s.MaxLoops < 1 || s.MaxLoops > MaxAllowedLoops {
				return fmt.Errorf("review_loop %q max_loops=%d must be 1..%d", s.ID, s.MaxLoops, MaxAllowedLoops)
			}
			if _, ok := pb.Roles[s.ReviewerRole]; !ok {
				return fmt.Errorf("review_loop %q unknown reviewer_role %q", s.ID, s.ReviewerRole)
			}
			if _, ok := pb.Roles[s.AuthorRole]; !ok {
				return fmt.Errorf("review_loop %q unknown author_role %q", s.ID, s.AuthorRole)
			}
		case "loop_group":
			if s.MaxLoops < 1 || s.MaxLoops > MaxAllowedLoops {
				return fmt.Errorf("loop_group %q max_loops=%d must be 1..%d", s.ID, s.MaxLoops, MaxAllowedLoops)
			}
			if len(s.Stages) == 0 {
				return fmt.Errorf("loop_group %q stages cannot be empty", s.ID)
			}
			if err := validateStageList(pb, s.Stages, seenIDs); err != nil {
				return err
			}
			if err := detectStageCycles(s.Stages); err != nil {
				return err
			}
		case "supervisor":
			if strings.TrimSpace(s.LeadRole) == "" {
				return fmt.Errorf("supervisor %q missing lead_role", s.ID)
			}
			if _, ok := pb.Roles[s.LeadRole]; !ok {
				return fmt.Errorf("supervisor %q unknown lead_role %q", s.ID, s.LeadRole)
			}
			if s.MaxTurns < 0 || s.MaxTurns > MaxSupervisorTurns {
				return fmt.Errorf("supervisor %q max_turns=%d out of range 0..%d", s.ID, s.MaxTurns, MaxSupervisorTurns)
			}
			if s.MaxDelegations < 0 || s.MaxDelegations > MaxSupervisorDelegations {
				return fmt.Errorf("supervisor %q max_delegations=%d out of range 0..%d", s.ID, s.MaxDelegations, MaxSupervisorDelegations)
			}
			if s.MaxParallelWorkers < 0 || s.MaxParallelWorkers > MaxSupervisorParallel {
				return fmt.Errorf("supervisor %q max_parallel_workers=%d out of range 0..%d", s.ID, s.MaxParallelWorkers, MaxSupervisorParallel)
			}
			for _, w := range s.AllowedWorkers {
				if w == s.LeadRole {
					return fmt.Errorf("supervisor %q allowed_workers cannot include lead_role %q", s.ID, s.LeadRole)
				}
				if _, ok := pb.Roles[w]; !ok {
					return fmt.Errorf("supervisor %q allowed_workers references unknown role %q", s.ID, w)
				}
			}
		case "hitl_gate":
		case "watch":
			if s.Watch == nil {
				return fmt.Errorf("watch stage %q missing watch configuration", s.ID)
			}
			if ok, reason := IsReadOnlyWatchCommand(s.Watch.Command); !ok {
				return fmt.Errorf("watch stage %q command violates System 0 read-only guardrail: %s", s.ID, reason)
			}
			for field, rawDur := range map[string]string{
				"interval":        s.Watch.Interval,
				"timeout":         s.Watch.Timeout,
				"command_timeout": s.Watch.CommandTimeout,
			} {
				if strings.TrimSpace(rawDur) == "" {
					continue
				}
				d, derr := time.ParseDuration(strings.TrimSpace(rawDur))
				if derr != nil || d <= 0 {
					return fmt.Errorf("watch stage %q invalid %s %q: must be positive duration", s.ID, field, rawDur)
				}
			}
			if s.Watch.MaxPolls < 0 || s.Watch.MaxPolls > 100000 {
				return fmt.Errorf("watch stage %q max_polls=%d out of range 0..100000", s.ID, s.Watch.MaxPolls)
			}
			switch strings.ToLower(strings.TrimSpace(s.Watch.Mode)) {
			case "", "once", "loop":
			default:
				return fmt.Errorf("watch stage %q invalid mode %q (expected once|loop)", s.ID, s.Watch.Mode)
			}
			switch strings.ToLower(strings.TrimSpace(s.Watch.OnTimeout)) {
			case "", "suspend", "fail", "skip":
			default:
				return fmt.Errorf("watch stage %q invalid on_timeout %q (expected suspend|fail|skip)", s.ID, s.Watch.OnTimeout)
			}
			if trig := strings.TrimSpace(s.Watch.OnTrigger); trig != "" {
				if trig == s.ID {
					return fmt.Errorf("watch stage %q on_trigger cannot target itself", s.ID)
				}
				if !topIDs[trig] && !seenIDs[trig] {
					return fmt.Errorf("watch stage %q on_trigger references unknown stage %q", s.ID, trig)
				}
			}
			if strings.TrimSpace(s.Watch.TriggerWhen) == "" {
				return fmt.Errorf("watch stage %q trigger_when cannot be empty", s.ID)
			}
			if s.MaxLoops < 0 || s.MaxLoops > MaxAllowedLoops {
				return fmt.Errorf("watch stage %q max_loops=%d out of range 0..%d", s.ID, s.MaxLoops, MaxAllowedLoops)
			}
		}
	}
	return nil
}

func detectStageCycles(stages []Stage) error {
	adj := map[string][]string{}
	for _, s := range stages {
		adj[s.ID] = s.DependsOn
	}
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := map[string]int{}
	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case visiting:
			return fmt.Errorf("cycle detected in stage depends_on involving %q", id)
		case visited:
			return nil
		}
		state[id] = visiting
		for _, dep := range adj[id] {
			if err := visit(dep); err != nil {
				return err
			}
		}
		state[id] = visited
		return nil
	}
	for _, s := range stages {
		if err := visit(s.ID); err != nil {
			return err
		}
	}
	return nil
}
