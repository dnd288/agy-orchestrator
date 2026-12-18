package playbook

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"agy-orchestrator/internal/domain"
)

type wmOrchestrator struct {
	Enabled         *bool  `yaml:"enabled,omitempty"`
	Profile         string `yaml:"profile,omitempty"`
	Model           string `yaml:"model,omitempty"`
	MaxContextBytes int    `yaml:"max_context_bytes,omitempty"`
	TimeoutMs       int    `yaml:"timeout_ms,omitempty"`
}

type wmRole struct {
	Label             string   `yaml:"label"`
	Mention           string   `yaml:"mention"`
	Profile           string   `yaml:"profile"`
	Model             string   `yaml:"model,omitempty"`
	Skills            []string `yaml:"skills,omitempty"`
	CanWriteArtifacts []string `yaml:"can_write_artifacts,omitempty"`
}

type wmStage struct {
	ID                          string                          `yaml:"id"`
	Kind                        string                          `yaml:"kind"`
	Title                       string                          `yaml:"title,omitempty"`
	DependsOn                   []string                        `yaml:"depends_on,omitempty"`
	When                        string                          `yaml:"when,omitempty"`
	Tasks                       []ParallelTask                  `yaml:"tasks,omitempty"`
	Role                        string                          `yaml:"role,omitempty"`
	ProducesArtifact            string                          `yaml:"produces_artifact,omitempty"`
	OutputSchema                string                          `yaml:"output_schema,omitempty"`
	Prompt                      string                          `yaml:"prompt,omitempty"`
	Cmd                         string                          `yaml:"cmd,omitempty"`
	OnPass                      string                          `yaml:"on_pass,omitempty"`
	OnFail                      string                          `yaml:"on_fail,omitempty"`
	TimeoutSec                  int                             `yaml:"timeout_sec,omitempty"`
	Provider                    string                          `yaml:"provider,omitempty"`
	StateFrom                   []string                        `yaml:"state_from,omitempty"`
	AllowLongContext            bool                            `yaml:"allow_long_context,omitempty"`
	Questions                   []DecisionQuestion              `yaml:"questions,omitempty"`
	Routes                      []DecisionRoute                 `yaml:"routes,omitempty"`
	MaxLoops                    int                             `yaml:"max_loops,omitempty"`
	ReviewerRole                string                          `yaml:"reviewer_role,omitempty"`
	AuthorRole                  string                          `yaml:"author_role,omitempty"`
	TargetArtifact              string                          `yaml:"target_artifact,omitempty"`
	ExtraArtifact               string                          `yaml:"extra_artifact,omitempty"`
	ReviewerReceivesRawEvidence bool                            `yaml:"reviewer_receives_raw_evidence,omitempty"`
	TriggerLoopOnSeverities     []string                        `yaml:"trigger_loop_on_severities,omitempty"`
	Stages                      []wmStage                       `yaml:"stages,omitempty"`
	LeadRole                    string                          `yaml:"lead_role,omitempty"`
	LeadHarness                 string                          `yaml:"lead_harness,omitempty"`
	DecisionRouter              *SupervisorDecisionRouterConfig `yaml:"decision_router,omitempty"`
	AllowedWorkers              []string                        `yaml:"allowed_workers,omitempty"`
	MaxTurns                    int                             `yaml:"max_turns,omitempty"`
	MaxDelegations              int                             `yaml:"max_delegations,omitempty"`
	MaxParallelWorkers          int                             `yaml:"max_parallel_workers,omitempty"`
	AutoHITLOnSynthesize        bool                            `yaml:"auto_hitl_on_synthesize,omitempty"`
	AutoVerifyDiffOnMention     bool                            `yaml:"auto_verify_diff_on_mention,omitempty"`
	RequiresExplicitApprovalFor []string                        `yaml:"requires_explicit_approval_for,omitempty"`
}

type wmPlaybook struct {
	ID            string               `yaml:"id"`
	Name          string               `yaml:"name"`
	Description   string               `yaml:"description,omitempty"`
	WorkspaceMode string               `yaml:"workspace_mode"`
	Orchestrator  wmOrchestrator       `yaml:"orchestrator,omitempty"`
	SharedContext *SharedContextConfig `yaml:"shared_context,omitempty"`
	Roles         map[string]wmRole    `yaml:"roles"`
	Stages        []wmStage            `yaml:"stages"`
}

// ImportWorkmeshPlaybook converts a Workmesh YAML playbook into an Antigravity-native ao/v1 Playbook.
func ImportWorkmeshPlaybook(raw []byte) (Playbook, []string, error) {
	var src wmPlaybook
	if err := yaml.Unmarshal(raw, &src); err != nil {
		return Playbook{}, nil, fmt.Errorf("parse workmesh playbook YAML: %w", err)
	}
	if strings.TrimSpace(src.ID) == "" {
		return Playbook{}, nil, fmt.Errorf("workmesh playbook missing id")
	}

	var notes []string
	out := Playbook{
		APIVersion:    "ao/v1",
		ID:            strings.TrimSpace(src.ID),
		Name:          src.Name,
		Description:   src.Description,
		WorkspaceMode: src.WorkspaceMode,
		Orchestrator: OrchestratorConfig{
			Enabled:         src.Orchestrator.Enabled,
			Model:           nonEmpty(src.Orchestrator.Model, "gemini-4-hydrogen-low"),
			MaxContextBytes: src.Orchestrator.MaxContextBytes,
			TimeoutMs:       src.Orchestrator.TimeoutMs,
		},
		SharedContext: src.SharedContext,
		Roles:         make(map[string]Role, len(src.Roles)),
	}
	if out.WorkspaceMode == "" {
		out.WorkspaceMode = domain.WorkspaceGitWorktree
	}

	// Track which roles act as reviewers or intake auditors
	reviewerRoles := map[string]bool{}
	for _, st := range src.Stages {
		if st.ReviewerRole != "" {
			reviewerRoles[st.ReviewerRole] = true
		}
	}

	for rID, wr := range src.Roles {
		archetype, model, readOnly := mapWorkmeshRoleToAgy(rID, wr, reviewerRoles[rID])
		if wr.Profile != "" && wr.Profile != "agy" {
			notes = append(notes, fmt.Sprintf("role %s: migrated profile %q -> agy model %q (%s)", rID, wr.Profile, model, archetype))
		}
		var skills []string
		for _, sk := range wr.Skills {
			if sk == "citation-discipline" {
				notes = append(notes, fmt.Sprintf("role %s: removed legacy citation-discipline skill", rID))
				continue
			}
			skills = append(skills, mapSkillName(sk))
		}
		if len(skills) == 0 {
			skills = []string{"ao-pod-discipline"}
		}
		out.Roles[rID] = Role{
			Archetype:         archetype,
			Label:             wr.Label,
			Mention:           wr.Mention,
			Model:             model,
			Effort:            "high",
			ReadOnly:          readOnly,
			Skills:            skills,
			CanWriteArtifacts: wr.CanWriteArtifacts,
		}
	}

	for _, ws := range src.Stages {
		out.Stages = append(out.Stages, convertWorkmeshStage(ws, out.Roles, &notes))
	}
	NormalizeDefaults(&out)
	if err := Validate(out); err != nil {
		return Playbook{}, notes, fmt.Errorf("validate imported playbook: %w", err)
	}
	return out, notes, nil
}

func mapWorkmeshRoleToAgy(roleID string, wr wmRole, isReviewer bool) (archetype, model string, readOnly bool) {
	low := strings.ToLower(roleID)
	switch {
	case isReviewer || strings.Contains(low, "reviewer"):
		archetype = "neutral-reviewer"
		readOnly = true
		if wr.Model != "" && strings.Contains(strings.ToLower(wr.Model), "claude") {
			model = wr.Model
		} else {
			model = "claude-sonnet-5-5-high"
		}
	case strings.Contains(low, "auditor") || strings.Contains(low, "verifier"):
		archetype = "final-verifier"
		model = nonEmpty(wr.Model, "claude-sonnet-5-5-high")
	case strings.Contains(low, "research") || strings.Contains(low, "ba") || strings.Contains(low, "hr") || strings.Contains(low, "analyst"):
		archetype = "domain-researcher"
		readOnly = true
		model = nonEmpty(wr.Model, "gemini-4-carbon-high")
	case strings.Contains(low, "lead") || strings.Contains(low, "architect"):
		archetype = "pod-coordinator"
		model = nonEmpty(wr.Model, "gemini-pro-orchestrator-neon")
	default:
		archetype = "scoped-builder"
		model = nonEmpty(wr.Model, "gemini-4-neon-high")
	}
	if wr.Model == "" && strings.Contains(strings.ToLower(wr.Profile), "claude") {
		model = "claude-sonnet-5-5-high"
	}
	return archetype, model, readOnly
}

func mapSkillName(sk string) string {
	switch sk {
	case "adversarial-reviewer":
		return "ao-adversarial-review"
	case "delivery-report-vi":
		return "ao-delivery-report"
	default:
		return sk
	}
}

func convertWorkmeshStage(ws wmStage, roles map[string]Role, notes *[]string) Stage {
	st := Stage{
		ID:                          ws.ID,
		Kind:                        ws.Kind,
		Title:                       ws.Title,
		DependsOn:                   ws.DependsOn,
		When:                        ws.When,
		Role:                        ws.Role,
		ProducesArtifact:            ws.ProducesArtifact,
		OutputSchema:                ws.OutputSchema,
		Prompt:                      ws.Prompt,
		Tasks:                       ws.Tasks,
		Cmd:                         ws.Cmd,
		OnPass:                      ws.OnPass,
		OnFail:                      ws.OnFail,
		TimeoutSec:                  ws.TimeoutSec,
		Provider:                    ws.Provider,
		StateFrom:                   ws.StateFrom,
		AllowLongContext:            ws.AllowLongContext,
		Questions:                   ws.Questions,
		Routes:                      ws.Routes,
		MaxLoops:                    ws.MaxLoops,
		ReviewerRole:                ws.ReviewerRole,
		AuthorRole:                  ws.AuthorRole,
		TargetArtifact:              ws.TargetArtifact,
		ExtraArtifact:               ws.ExtraArtifact,
		ReviewerReceivesRawEvidence: ws.ReviewerReceivesRawEvidence,
		TriggerLoopOnSeverities:     ws.TriggerLoopOnSeverities,
		LeadRole:                    ws.LeadRole,
		LeadHarness:                 ws.LeadHarness,
		DecisionRouter:              ws.DecisionRouter,
		AllowedWorkers:              ws.AllowedWorkers,
		MaxTurns:                    ws.MaxTurns,
		MaxDelegations:              ws.MaxDelegations,
		MaxParallelWorkers:          ws.MaxParallelWorkers,
		AutoHITLOnSynthesize:        ws.AutoHITLOnSynthesize,
		AutoVerifyDiffOnMention:     ws.AutoVerifyDiffOnMention,
		RequiresExplicitApprovalFor: ws.RequiresExplicitApprovalFor,
	}

	toSec := ws.TimeoutSec
	if toSec <= 0 {
		toSec = 900
	}

	switch ws.Kind {
	case "sequential":
		st.Kind = "pod"
		isRO := roles[ws.Role].ReadOnly || strings.Contains(strings.ToLower(ws.ID), "intake")
		st.Pod = &PodConfig{
			Mode:      domain.PodModeSingle,
			Workspace: domain.AgyWorkspaceInherit,
			Guardrails: domain.PodGuardrails{
				ReadOnly:         isRO,
				OnScopeViolation: domain.ScopeViolationRollbackAndFail,
				TimeoutSec:       toSec,
				ProtectedPaths:   []string{".env*", "*.pem", "*.key", "secrets*"},
			},
		}
		*notes = append(*notes, fmt.Sprintf("stage %s: converted sequential -> pod(single)", ws.ID))
	case "parallel":
		st.Kind = "pod"
		var workers []string
		for _, t := range ws.Tasks {
			workers = append(workers, t.Role)
		}
		st.Pod = &PodConfig{
			Mode:        domain.PodModeWorkflow,
			Workspace:   domain.AgyWorkspaceShare,
			WorkerRoles: workers,
			Guardrails: domain.PodGuardrails{
				OnScopeViolation: domain.ScopeViolationRollbackAndFail,
				TimeoutSec:       toSec,
				MaxSubagents:     max(len(workers), 4),
				ProtectedPaths:   []string{".env*", "*.pem", "*.key", "secrets*"},
			},
		}
		*notes = append(*notes, fmt.Sprintf("stage %s: converted parallel -> pod(workflow, workspace: share)", ws.ID))
	case "supervisor":
		if st.LeadHarness == "cli" {
			st.LeadHarness = "auto"
		}
		st.Pod = &PodConfig{
			Mode:        domain.PodModeSwarm,
			Workspace:   domain.AgyWorkspaceShare,
			WorkerRoles: ws.AllowedWorkers,
			Guardrails: domain.PodGuardrails{
				OnScopeViolation: domain.ScopeViolationRollbackAndFail,
				TimeoutSec:       toSec,
				MaxTurns:         ws.MaxTurns,
				MaxSubagents:     max(ws.MaxParallelWorkers, 4),
				ProtectedPaths:   []string{".env*", "*.pem", "*.key", "secrets*"},
			},
		}
	case "loop_group":
		for _, child := range ws.Stages {
			st.Stages = append(st.Stages, convertWorkmeshStage(child, roles, notes))
		}
	}
	return st
}

func nonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
