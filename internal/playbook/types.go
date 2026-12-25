package playbook

import (
	"strings"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
)

type OrchestratorConfig struct {
	Enabled         *bool  `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Model           string `yaml:"model,omitempty" json:"model,omitempty"`
	MaxContextBytes int    `yaml:"max_context_bytes,omitempty" json:"maxContextBytes,omitempty"`
	TimeoutMs       int    `yaml:"timeout_ms,omitempty" json:"timeoutMs,omitempty"`
}

func (c OrchestratorConfig) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

type SharedContextConfig struct {
	Enabled        *bool  `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	MaxBytes       int    `yaml:"max_bytes,omitempty" json:"maxBytes,omitempty"`
	InitialSeedMD  string `yaml:"initial_seed_md,omitempty" json:"initialSeedMd,omitempty"`
	InjectRawHints *bool  `yaml:"inject_raw_hints,omitempty" json:"injectRawHints,omitempty"`
}

func (c *SharedContextConfig) IsEnabled() bool {
	return c == nil || c.Enabled == nil || *c.Enabled
}

type HITLAutoAnswerConfig struct {
	Enabled                *bool    `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	ConfidenceThreshold    float64  `yaml:"confidence_threshold,omitempty" json:"confidenceThreshold,omitempty"`
	MaxAutoAnswersPerStage int      `yaml:"max_auto_answers_per_stage,omitempty" json:"maxAutoAnswersPerStage,omitempty"`
	ExtraEscalationTerms   []string `yaml:"extra_escalation_terms,omitempty" json:"extraEscalationTerms,omitempty"`
	Provider               string   `yaml:"provider,omitempty" json:"provider,omitempty"`
}

func (c *HITLAutoAnswerConfig) IsEnabled() bool {
	return c == nil || c.Enabled == nil || *c.Enabled
}

func (c *HITLAutoAnswerConfig) EffectiveThreshold() float64 {
	if c == nil || c.ConfidenceThreshold <= 0 {
		return 0.85
	}
	return c.ConfidenceThreshold
}

func (c *HITLAutoAnswerConfig) EffectiveMaxPerStage() int {
	if c == nil || c.MaxAutoAnswersPerStage <= 0 {
		return 2
	}
	return c.MaxAutoAnswersPerStage
}

type WatchConfig struct {
	Command        string `yaml:"command" json:"command"`
	Interval       string `yaml:"interval,omitempty" json:"interval,omitempty"`
	Timeout        string `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	CommandTimeout string `yaml:"command_timeout,omitempty" json:"commandTimeout,omitempty"`
	MaxPolls       int    `yaml:"max_polls,omitempty" json:"maxPolls,omitempty"`
	ItemKeyPath    string `yaml:"item_key_path,omitempty" json:"itemKeyPath,omitempty"`
	TriggerWhen    string `yaml:"trigger_when,omitempty" json:"triggerWhen,omitempty"`
	Mode           string `yaml:"mode,omitempty" json:"mode,omitempty"`             // once | loop
	OnTimeout      string `yaml:"on_timeout,omitempty" json:"onTimeout,omitempty"` // suspend | fail | skip
	OnTrigger      string `yaml:"on_trigger,omitempty" json:"onTrigger,omitempty"`
	FilterPrompt   string `yaml:"filter_prompt,omitempty" json:"filterPrompt,omitempty"`
	FilterProvider string `yaml:"filter_provider,omitempty" json:"filterProvider,omitempty"`
}

type BatchPolicyConfig struct {
	IgnoredOverlapPaths []string `yaml:"ignored_overlap_paths,omitempty" json:"ignoredOverlapPaths,omitempty"`
	MergeCommitTemplate string   `yaml:"merge_commit_template,omitempty" json:"mergeCommitTemplate,omitempty"`
	PostMergeVerify     []string `yaml:"post_merge_verify,omitempty" json:"postMergeVerify,omitempty"`
	OnMergeConflict     string   `yaml:"on_merge_conflict,omitempty" json:"onMergeConflict,omitempty"` // pause_item | skip_merge | resolve_pod
	ResolverRole        string   `yaml:"resolver_role,omitempty" json:"resolverRole,omitempty"`
	ResolverModel       string   `yaml:"resolver_model,omitempty" json:"resolverModel,omitempty"`
}

type Playbook struct {
	APIVersion    string                `yaml:"api_version,omitempty" json:"apiVersion,omitempty"`
	ID            string                `yaml:"id" json:"id"`
	Name          string                `yaml:"name" json:"name"`
	Description   string                `yaml:"description,omitempty" json:"description,omitempty"`
	WorkspaceMode string                `yaml:"workspace_mode" json:"workspaceMode"`
	Source        string                `yaml:"-" json:"source,omitempty"` // embedded | global | project
	ProjectPath   string                `yaml:"-" json:"projectPath,omitempty"`
	Orchestrator  OrchestratorConfig    `yaml:"orchestrator,omitempty" json:"orchestrator,omitempty"`
	SharedContext *SharedContextConfig  `yaml:"shared_context,omitempty" json:"sharedContext,omitempty"`
	HITL          *HITLAutoAnswerConfig `yaml:"hitl,omitempty" json:"hitl,omitempty"`
	Batch         *BatchPolicyConfig    `yaml:"batch,omitempty" json:"batch,omitempty"`
	RequiredTools []string              `yaml:"required_tools,omitempty" json:"requiredTools,omitempty"`
	Roles         map[string]Role       `yaml:"roles" json:"roles"`
	Stages        []Stage               `yaml:"stages" json:"stages"`
}

type Role struct {
	Archetype         string                         `yaml:"archetype,omitempty" json:"archetype,omitempty"`
	Label             string                         `yaml:"label" json:"label"`
	Mention           string                         `yaml:"mention" json:"mention"`
	Model             string                         `yaml:"model,omitempty" json:"model,omitempty"`
	FallbackModels    []string                       `yaml:"fallback_models,omitempty" json:"fallbackModels,omitempty"`
	Effort            string                         `yaml:"effort,omitempty" json:"effort,omitempty"` // none | low | medium | high | xhigh | max
	Orchestrator      *domain.RoleOrchestratorConfig `yaml:"orchestrator,omitempty" json:"orchestrator,omitempty"`
	ReadOnly          bool                           `yaml:"read_only,omitempty" json:"readOnly,omitempty"`
	Skills            []string                       `yaml:"skills,omitempty" json:"skills,omitempty"`
	EnvVars           []string                       `yaml:"env_vars,omitempty" json:"envVars,omitempty"`
	RequiredTools     []string                       `yaml:"required_tools,omitempty" json:"requiredTools,omitempty"`
	CanWriteArtifacts []string                       `yaml:"can_write_artifacts,omitempty" json:"canWriteArtifacts,omitempty"`
	Soul              string                         `yaml:"soul,omitempty" json:"soul,omitempty"`
}

// UsesOrchestrator returns true if this role uses Antigravity dual-model Orchestrator mode.
func (r Role) UsesOrchestrator() bool {
	return (r.Orchestrator != nil && r.Orchestrator.IsActive()) || config.IsOrchestratorModel(r.Model)
}

// EffectiveModel returns the CLI --model value for this role.
func (r Role) EffectiveModel() string {
	m := strings.TrimSpace(r.Model)
	if !r.UsesOrchestrator() {
		return m
	}
	if config.IsOrchestratorModel(m) {
		return m
	}
	if r.Orchestrator != nil && strings.Contains(strings.ToLower(r.Orchestrator.Planner), "carbon") && strings.TrimSpace(r.Orchestrator.Executor) == "" {
		return "gemini-pro-orchestrator"
	}
	return "gemini-pro-orchestrator-neon"
}

// EffectiveEffort returns standalone --effort when applicable (empty when Orchestrator is active).
func (r Role) EffectiveEffort() string {
	if r.UsesOrchestrator() {
		return ""
	}
	return strings.TrimSpace(r.Effort)
}

type PodConfig struct {
	Mode              string               `yaml:"mode,omitempty" json:"mode,omitempty"`                             // single | subagent | workflow | swarm | boost | teamwork
	Workspace         string               `yaml:"workspace,omitempty" json:"workspace,omitempty"`                   // inherit | share | branch
	TeamworkIntegrity string               `yaml:"teamwork_integrity,omitempty" json:"teamworkIntegrity,omitempty"` // development | demo | benchmark
	WorkerRoles       []string             `yaml:"worker_roles,omitempty" json:"workerRoles,omitempty"`
	MaxRetries        int                  `yaml:"max_retries,omitempty" json:"maxRetries,omitempty"`
	Guardrails        domain.PodGuardrails `yaml:"guardrails,omitempty" json:"guardrails,omitempty"`
}

type ParallelTask struct {
	Role             string `yaml:"role" json:"role"`
	ProducesArtifact string `yaml:"produces_artifact,omitempty" json:"producesArtifact,omitempty"`
	OutputSchema     string `yaml:"output_schema,omitempty" json:"outputSchema,omitempty"`
	Prompt           string `yaml:"prompt" json:"prompt"`
}

type DecisionQuestion struct {
	ID      string            `yaml:"id" json:"id"`
	Kind    string            `yaml:"kind" json:"kind"` // noul | choice | score
	Prompt  string            `yaml:"prompt" json:"prompt"`
	Options map[string]string `yaml:"options,omitempty" json:"options,omitempty"`
	Scale   []string          `yaml:"scale,omitempty" json:"scale,omitempty"`
}

type DecisionRoute struct {
	When    string `yaml:"when,omitempty" json:"when,omitempty"`
	Goto    string `yaml:"goto,omitempty" json:"goto,omitempty"`
	Default string `yaml:"default,omitempty" json:"default,omitempty"`
}

type SupervisorDecisionRouterConfig struct {
	Enabled         *bool   `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Provider        string  `yaml:"provider,omitempty" json:"provider,omitempty"`
	MinConfidence   float64 `yaml:"min_confidence,omitempty" json:"minConfidence,omitempty"`
	IntakeTriage    *bool   `yaml:"intake_triage,omitempty" json:"intakeTriage,omitempty"`
	PostStepRoute   *bool   `yaml:"post_step_route,omitempty" json:"postStepRoute,omitempty"`
	PreHITLAudit    *bool   `yaml:"pre_hitl_audit,omitempty" json:"preHitlAudit,omitempty"`
	AllowLongCtx262 bool    `yaml:"allow_long_context,omitempty" json:"allowLongContext,omitempty"`
	FastCoderRole   string  `yaml:"fast_coder_role,omitempty" json:"fastCoderRole,omitempty"`
	ReviewerRole    string  `yaml:"reviewer_role,omitempty" json:"reviewerRole,omitempty"`
}

func (c *SupervisorDecisionRouterConfig) IsEnabled() bool {
	return c == nil || c.Enabled == nil || *c.Enabled
}

func (c *SupervisorDecisionRouterConfig) UseIntakeTriage() bool {
	return c == nil || c.IntakeTriage == nil || *c.IntakeTriage
}

func (c *SupervisorDecisionRouterConfig) UsePostStepRoute() bool {
	return c == nil || c.PostStepRoute == nil || *c.PostStepRoute
}

func (c *SupervisorDecisionRouterConfig) UsePreHITLAudit() bool {
	return c == nil || c.PreHITLAudit == nil || *c.PreHITLAudit
}

func (c *SupervisorDecisionRouterConfig) EffectiveMinConfidence() float64 {
	if c == nil || c.MinConfidence <= 0 {
		return 0.85
	}
	return c.MinConfidence
}

type Stage struct {
	ID        string   `yaml:"id" json:"id"`
	Kind      string   `yaml:"kind" json:"kind"` // pod | command_gate | decision_gate | review_loop | supervisor | hitl_gate | loop_group | watch
	Title     string   `yaml:"title,omitempty" json:"title,omitempty"`
	DependsOn []string `yaml:"depends_on,omitempty" json:"dependsOn,omitempty"`
	When      string   `yaml:"when,omitempty" json:"when,omitempty"`

	// pod / single-stage execution
	Role             string         `yaml:"role,omitempty" json:"role,omitempty"`
	Pod              *PodConfig     `yaml:"pod,omitempty" json:"pod,omitempty"`
	ProducesArtifact string         `yaml:"produces_artifact,omitempty" json:"producesArtifact,omitempty"`
	OutputSchema     string         `yaml:"output_schema,omitempty" json:"outputSchema,omitempty"`
	Prompt           string         `yaml:"prompt,omitempty" json:"prompt,omitempty"`
	Tasks            []ParallelTask `yaml:"tasks,omitempty" json:"tasks,omitempty"` // optional inline subtasks for workflow/swarm pods

	// command_gate (System 0)
	Cmd        string `yaml:"cmd,omitempty" json:"cmd,omitempty"`
	OnPass     string `yaml:"on_pass,omitempty" json:"onPass,omitempty"`
	OnFail     string `yaml:"on_fail,omitempty" json:"onFail,omitempty"`
	TimeoutSec int    `yaml:"timeout_sec,omitempty" json:"timeoutSec,omitempty"`

	// decision_gate (System 1)
	Provider         string             `yaml:"provider,omitempty" json:"provider,omitempty"`
	StateFrom        []string           `yaml:"state_from,omitempty" json:"stateFrom,omitempty"`
	AllowLongContext bool               `yaml:"allow_long_context,omitempty" json:"allowLongContext,omitempty"`
	Questions        []DecisionQuestion `yaml:"questions,omitempty" json:"questions,omitempty"`
	Routes           []DecisionRoute    `yaml:"routes,omitempty" json:"routes,omitempty"`

	// review_loop (Cross-Model Isolated Pod Loop)
	MaxLoops                   int      `yaml:"max_loops,omitempty" json:"maxLoops,omitempty"`
	ReviewerRole               string   `yaml:"reviewer_role,omitempty" json:"reviewerRole,omitempty"`
	AuthorRole                 string   `yaml:"author_role,omitempty" json:"authorRole,omitempty"`
	TargetArtifact             string   `yaml:"target_artifact,omitempty" json:"targetArtifact,omitempty"`
	ExtraArtifact              string   `yaml:"extra_artifact,omitempty" json:"extraArtifact,omitempty"`
	ReviewerReceivesRawEvidence bool    `yaml:"reviewer_receives_raw_evidence,omitempty" json:"reviewerReceivesRawEvidence,omitempty"`
	TriggerLoopOnSeverities    []string `yaml:"trigger_loop_on_severities,omitempty" json:"triggerLoopOnSeverities,omitempty"`

	// loop_group
	Stages []Stage `yaml:"stages,omitempty" json:"stages,omitempty"`

	// supervisor (System 2 Go Native Orchestrator issuing bounded Pod Tickets)
	LeadRole             string                          `yaml:"lead_role,omitempty" json:"leadRole,omitempty"`
	LeadHarness          string                          `yaml:"lead_harness,omitempty" json:"leadHarness,omitempty"` // auto | native_go | agy
	DecisionRouter       *SupervisorDecisionRouterConfig `yaml:"decision_router,omitempty" json:"decisionRouter,omitempty"`
	AllowedWorkers       []string                        `yaml:"allowed_workers,omitempty" json:"allowedWorkers,omitempty"`
	MaxTurns             int                             `yaml:"max_turns,omitempty" json:"maxTurns,omitempty"`
	MaxDelegations       int                             `yaml:"max_delegations,omitempty" json:"maxDelegations,omitempty"`
	MaxParallelWorkers   int                             `yaml:"max_parallel_workers,omitempty" json:"maxParallelWorkers,omitempty"`
	AutoHITLOnSynthesize bool                            `yaml:"auto_hitl_on_synthesize,omitempty" json:"autoHitlOnSynthesize,omitempty"`

	// hitl_gate
	AutoVerifyDiffOnMention     bool     `yaml:"auto_verify_diff_on_mention,omitempty" json:"autoVerifyDiffOnMention,omitempty"`
	RequiresExplicitApprovalFor []string `yaml:"requires_explicit_approval_for,omitempty" json:"requiresExplicitApprovalFor,omitempty"`

	// watch (System 0 0-token polling)
	Watch *WatchConfig `yaml:"watch,omitempty" json:"watch,omitempty"`
}
