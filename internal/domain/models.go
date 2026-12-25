package domain

import "strings"

// Actor kinds
const (
	ActorHuman  = "human"
	ActorAgent  = "agent"
	ActorSystem = "system"
)

// Room statuses
const (
	RoomIntake      = "INTAKE"
	RoomRunning     = "RUNNING"
	RoomWaitingHITL = "WAITING_HITL"
	RoomApproved    = "APPROVED"
	RoomMerged      = "MERGED"
	RoomFailed      = "FAILED"
)

// Workspace modes
const (
	WorkspaceScratchRO   = "scratch_ro"
	WorkspaceProjectDir  = "project_dir"
	WorkspaceGitWorktree = "git_worktree"
)

// Pod execution modes and Agy workspaces
const (
	PodModeSingle   = "single"
	PodModeSubagent = "subagent"
	PodModeWorkflow = "workflow"
	PodModeSwarm    = "swarm"
	PodModeBoost    = "boost"
	PodModeTeamwork = "teamwork"

	TeamworkIntegrityDevelopment = "development"
	TeamworkIntegrityDemo        = "demo"
	TeamworkIntegrityBenchmark   = "benchmark"

	AgyWorkspaceInherit = "inherit"
	AgyWorkspaceShare   = "share"
	AgyWorkspaceBranch  = "branch"

	ScopeViolationRollbackAndFail = "rollback_and_fail"
	ScopeViolationFail            = "fail"
)

// Run trigger kinds & statuses
const (
	TriggerInitialDAG      = "INITIAL_DAG"
	TriggerMentionRevision = "MENTION_REVISION"
	TriggerManualStage     = "MANUAL_STAGE"
	TriggerExternalSession = "EXTERNAL_SESSION"
	TriggerResume          = "RESUME"

	RunRunning        = "RUNNING"
	RunWaitingHITL    = "WAITING_HITL"
	RunFinishingEarly = "FINISHING_EARLY"
	RunInterrupted    = "INTERRUPTED"
	RunCompleted      = "COMPLETED"
	RunFailed         = "FAILED"
	RunCancelled      = "CANCELLED"
)

// StageExecution & Watch statuses
const (
	StagePending       = "PENDING"
	StageRunning       = "RUNNING"
	StageWatching      = "WATCHING"
	StageWaitingHITL   = "WAITING_HITL"
	StageSucceeded     = "SUCCEEDED"
	StageFailed        = "FAILED"
	StageSkipped       = "SKIPPED"
	StageEarlyFinished = "EARLY_FINISHED"

	WatchStatusWatching  = "WATCHING"
	WatchStatusTriggered = "TRIGGERED"
	WatchStatusTimedOut  = "TIMED_OUT"
	WatchStatusCancelled = "CANCELLED"
)

// ExecutionAttempt & Pod statuses
const (
	AttemptRunning   = "RUNNING"
	AttemptSucceeded = "SUCCEEDED"
	AttemptFailed    = "FAILED"
	AttemptTimedOut  = "TIMED_OUT"
	AttemptCancelled = "CANCELLED"
	AttemptSuspended = "SUSPENDED_HITL"
)

// HITLCheckpoint statuses & Auto-Answer audit constants
const (
	HITLWaiting  = "WAITING_HITL"
	HITLApproved = "APPROVED"
	HITLRejected = "REJECTED"
	HITLResumed  = "RESUMED"
	HITLExpired  = "EXPIRED"

	ImpactLow          = "low"
	ImpactMedium       = "medium"
	ImpactHigh         = "high"
	ImpactIrreversible = "irreversible"

	HITLResolvedBySystem0Escalated = "SYSTEM0_ESCALATED"
	HITLResolvedBySystem1Auto      = "SYSTEM1_AUTO"
	HITLResolvedByHuman            = "HUMAN"
)

// DebateFinding severities, statuses & verdicts
const (
	SeverityHallucination = "HALLUCINATION"
	SeverityMustFix       = "MUST_FIX"
	SeverityRisk          = "RISK"
	SeverityJudgmentCall  = "JUDGMENT_CALL"

	FindingOpen               = "OPEN"
	FindingFixed              = "FIXED"
	FindingRejectedWithReason = "REJECTED_WITH_REASON"
	FindingNeedsHITL          = "NEEDS_HITL"
	FindingResolvedByHITL     = "RESOLVED_BY_HITL"

	VerdictAccepted   = "ACCEPTED"
	VerdictDismissed  = "DISMISSED"
	VerdictOverridden = "OVERRIDDEN"

	// RoomMessage kinds (Thread vs Worker vs Guardrail vs Gate cards)
	MsgKindHuman        = "human"
	MsgKindSteer        = "steer"
	MsgKindLead         = "lead"
	MsgKindPM           = "pm"
	MsgKindWorkerReport = "worker_report"
	MsgKindGateResult   = "gate_result"
	MsgKindGuardrail    = "guardrail"
	MsgKindHITL         = "hitl"
	MsgKindWatch        = "watch"
	MsgKindSystem       = "system"

	// Trace span kinds & statuses
	SpanKindRun               = "run"
	SpanKindStage             = "stage"
	SpanKindPod               = "pod"
	SpanKindSubagent          = "subagent"
	SpanKindSwarmWorker       = "swarm_worker"
	SpanKindGuardrail         = "guardrail"
	SpanKindLeadRound         = "lead_round"
	SpanKindLeadTool          = "lead_tool"
	SpanKindAttempt           = "attempt"
	SpanKindSystem0Gate       = "system0_gate"
	SpanKindSystem0CodeMode   = "system0_codemode"
	SpanKindSystem0Watch      = "system0_watch"
	SpanKindSystem1Router     = "system1_router"
	SpanKindSystem1HITLTriage = "system1_hitl_triage"
	SpanKindPMCurate          = "pm_curate"
	SpanKindHITLWait          = "hitl_wait"
	SpanKindHumanSteer        = "human_steer"
	SpanKindSoftSteer         = "soft_steer"
	SpanKindModelFallback     = "model_fallback"
	SpanKindHook              = "system0_hook"

	SubagentPolicyHard = "hard"
	SubagentPolicyWarn = "warn"

	SpanStatusOK       = "OK"
	SpanStatusError    = "ERROR"
	SpanStatusFallback = "FALLBACK"
	SpanStatusSkipped  = "SKIPPED"
)

type Actor struct {
	ID               string `json:"id"`
	Kind             string `json:"kind"`
	Slug             string `json:"slug"`
	DisplayName      string `json:"displayName"`
	RuntimeProfileID string `json:"runtimeProfileId,omitempty"`
	CreatedAt        string `json:"createdAt"`
}

type Room struct {
	ID              string         `json:"id"`
	ParentRoomID    string         `json:"parentRoomId,omitempty"`
	BatchOrder      int            `json:"batchOrder"`
	PlaybookID      string         `json:"playbookId"`
	Title           string         `json:"title"`
	Status          string         `json:"status"`
	WorkspaceMode   string         `json:"workspaceMode"`
	RepoPath        string         `json:"repoPath,omitempty"`
	BaseBranch      string         `json:"baseBranch,omitempty"`
	BranchName      string         `json:"branchName,omitempty"`
	WorktreePath    string         `json:"worktreePath,omitempty"`
	IsolatedGitMeta bool           `json:"isolatedGitMeta"`
	ExternalConvID  string         `json:"externalConvId,omitempty"`
	ContextMetaJSON string         `json:"-"`
	ContextMeta     map[string]any `json:"contextMeta"`
	CreatedAt       string         `json:"createdAt"`
	UpdatedAt       string         `json:"updatedAt"`
}

type EvidenceItem struct {
	ID           string         `json:"id"`
	RoomID       string         `json:"roomId"`
	EvKey        string         `json:"evKey"`
	SourceKind   string         `json:"sourceKind"`
	Title        string         `json:"title"`
	SourceURL    string         `json:"sourceUrl,omitempty"`
	ContentText  string         `json:"contentText"`
	SHA256       string         `json:"sha256"`
	MetadataJSON string         `json:"-"`
	Metadata     map[string]any `json:"metadata"`
	CreatedAt    string         `json:"createdAt"`
}

type ResumeCursor struct {
	StageID         string   `json:"stage_id"`
	OuterLoop       int      `json:"outer_loop"`
	InnerLoop       int      `json:"inner_loop"`
	CompletedNodes  []string `json:"completed_nodes"`
	LastFeedback    string   `json:"last_feedback,omitempty"`
	PausedAtHitlID  string   `json:"paused_at_hitl_id,omitempty"`
	PausedConvID    string   `json:"paused_conv_id,omitempty"`
	WatchStageID    string   `json:"watch_stage_id,omitempty"`
}

type Run struct {
	ID               string       `json:"id"`
	RoomID           string       `json:"roomId"`
	TriggerKind      string       `json:"triggerKind"`
	TriggerPrompt    string       `json:"triggerPrompt,omitempty"`
	Status           string       `json:"status"`
	CurrentStageID   string       `json:"currentStageId,omitempty"`
	ResumeCursorJSON string       `json:"-"`
	ResumeCursor     ResumeCursor `json:"resumeCursor"`
	StartedAt        string       `json:"startedAt"`
	FinishedAt       string       `json:"finishedAt,omitempty"`
}

type StageExecution struct {
	ID                string   `json:"id"`
	RunID             string   `json:"runId"`
	RoomID            string   `json:"roomId"`
	StageID           string   `json:"stageId"`
	StageKind         string   `json:"stageKind"`
	OuterLoopIndex    int      `json:"outerLoopIndex"`
	InnerLoopIndex    int      `json:"innerLoopIndex"`
	ParentStageExecID string   `json:"parentStageExecId,omitempty"`
	TaskSummary       string   `json:"taskSummary,omitempty"`
	RoleID            string   `json:"roleId,omitempty"`
	ActorID           string   `json:"actorId,omitempty"`
	Status            string   `json:"status"`
	GateVerdictJSON   string   `json:"gateVerdictJson,omitempty"`
	CitationsJSON     string   `json:"-"`
	Citations         []string `json:"citations"`
	MissingCitesJSON  string   `json:"-"`
	MissingCites      []string `json:"missingCites"`
	StartedAt         string   `json:"startedAt"`
	FinishedAt        string   `json:"finishedAt,omitempty"`
}

type ExecutionAttempt struct {
	ID                string  `json:"id"`
	StageExecID       string  `json:"stageExecId"`
	RunID             string  `json:"runId"`
	RoomID            string  `json:"roomId"`
	AttemptNumber     int     `json:"attemptNumber"`
	ProfileID         string  `json:"profileId"`
	ExecutorType      string  `json:"executorType"`
	ModelName         string  `json:"modelName,omitempty"`
	WorkerID          string  `json:"workerId"`
	FallbackReason    string  `json:"fallbackReason,omitempty"`
	AgyConversationID string  `json:"agyConversationId,omitempty"`
	AttemptTokenHash  string  `json:"-"`
	ExitCode          *int    `json:"exitCode,omitempty"`
	Status            string  `json:"status"`
	RawOutputText     string  `json:"rawOutputText,omitempty"`
	StructuredJSON    string  `json:"structuredJson,omitempty"`
	DurationMs        int64   `json:"durationMs"`
	InputTokens       int64   `json:"inputTokens"`
	CachedInputTokens int64   `json:"cachedInputTokens"`
	OutputTokens      int64   `json:"outputTokens"`
	CostUSD           float64 `json:"costUsd"`
	ErrorMessage      string  `json:"errorMessage,omitempty"`
	StartedAt         string  `json:"startedAt"`
	FinishedAt        string  `json:"finishedAt,omitempty"`
}

// PodGuardrails captures the 4-layer System 0 hard constraints enforced around an Agy Execution Pod.
type PodGuardrails struct {
	AllowedPaths     []string `yaml:"allowed_paths,omitempty" json:"allowedPaths,omitempty"`
	ProtectedPaths   []string `yaml:"protected_paths,omitempty" json:"protectedPaths,omitempty"`
	OnScopeViolation string   `yaml:"on_scope_violation,omitempty" json:"onScopeViolation,omitempty"` // rollback_and_fail | fail
	ReadOnly         bool     `yaml:"read_only,omitempty" json:"readOnly,omitempty"`
	TimeoutSec       int      `yaml:"timeout_sec,omitempty" json:"timeoutSec,omitempty"`
	SoftWrapupPct    int      `yaml:"soft_wrapup_pct,omitempty" json:"softWrapupPct,omitempty"` // 50..95 (0=default 80 when >=120s, -1=disabled)
	MaxTurns         int      `yaml:"max_turns,omitempty" json:"maxTurns,omitempty"`
	MaxSubagents     int      `yaml:"max_subagents,omitempty" json:"maxSubagents,omitempty"`
	SubagentPolicy   string   `yaml:"subagent_policy,omitempty" json:"subagentPolicy,omitempty"` // hard (default) | warn
	MaxTokens        int64    `yaml:"max_tokens,omitempty" json:"maxTokens,omitempty"`
	MaxCostUSD       float64  `yaml:"max_cost_usd,omitempty" json:"maxCostUsd,omitempty"`
	VerifyCommands     []string `yaml:"verify_commands,omitempty" json:"verifyCommands,omitempty"`
	FastVerifyCommands []string `yaml:"fast_verify_commands,omitempty" json:"fastVerifyCommands,omitempty"`
	MaxStopRetries     int      `yaml:"max_stop_retries,omitempty" json:"maxStopRetries,omitempty"`
	RequireCleanGit    bool     `yaml:"require_clean_git,omitempty" json:"requireCleanGit,omitempty"`
}

type HookEventSummary struct {
	Timestamp  string `json:"timestamp"`
	Event      string `json:"event"`
	Action     string `json:"action"` // deny | allow | format | lint_warn | continue
	ToolName   string `json:"toolName,omitempty"`
	Target     string `json:"target,omitempty"`
	Reason     string `json:"reason,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

type HookSummary struct {
	PreToolDenies    int                `json:"preToolDenies"`
	PostToolFormats  int                `json:"postToolFormats"`
	PostToolWarnings int                `json:"postToolWarnings"`
	StopRetries      int                `json:"stopRetries"`
	Events           []HookEventSummary `json:"events,omitempty"`
}

// RoleOrchestratorConfig configures Antigravity's dual-model Orchestrator (Planner + Executor).
type RoleOrchestratorConfig struct {
	Enabled  bool   `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Planner  string `yaml:"planner,omitempty" json:"planner,omitempty"`
	Executor string `yaml:"executor,omitempty" json:"executor,omitempty"`
}

// IsActive reports whether dual-model Orchestrator mode is configured for the role.
func (c *RoleOrchestratorConfig) IsActive() bool {
	if c == nil {
		return false
	}
	return c.Enabled || strings.TrimSpace(c.Planner) != "" || strings.TrimSpace(c.Executor) != ""
}

// PodTicket represents a bounded work order issued by System 2 / DAG Engine to an Agy Execution Pod.
type PodTicket struct {
	ID                string                  `json:"id"`
	RoomID            string                  `json:"roomId"`
	RunID             string                  `json:"runId"`
	StageExecID       string                  `json:"stageExecId,omitempty"`
	StageID           string                  `json:"stageId"`
	RoleID            string                  `json:"roleId"`
	Mode              string                  `json:"mode"`      // single | subagent | workflow | swarm | boost | teamwork
	Workspace         string                  `json:"workspace"` // inherit | share | branch
	Model             string                  `json:"model,omitempty"`
	Effort            string                  `yaml:"effort,omitempty" json:"effort,omitempty"`
	Orchestrator      *RoleOrchestratorConfig `json:"orchestrator,omitempty"`
	TeamworkIntegrity string                  `json:"teamworkIntegrity,omitempty"`
	WorkerRoles       []string                `json:"workerRoles,omitempty"`
	Prompt            string                  `json:"prompt"`
	Guardrails        PodGuardrails           `json:"guardrails"`
	AgyConversationID string                  `json:"agyConversationId,omitempty"`
	ChildConvIDs      []string                `json:"childConvIds,omitempty"`
	Status            string                  `json:"status"`
	CreatedAt         string                  `json:"createdAt"`
	FinishedAt        string                  `json:"finishedAt,omitempty"`
}

type VerifyCommandResult struct {
	Command    string `json:"command"`
	ExitCode   int    `json:"exitCode"`
	Passed     bool   `json:"passed"`
	DurationMs int64  `json:"durationMs"`
	Output     string `json:"output,omitempty"`
}

type GuardrailReport struct {
	ID               string                `json:"id"`
	PodTicketID      string                `json:"podTicketId"`
	RoomID           string                `json:"roomId"`
	RunID            string                `json:"runId"`
	StageExecID      string                `json:"stageExecId,omitempty"`
	StageID          string                `json:"stageId,omitempty"`
	RoleID           string                `json:"roleId,omitempty"`
	Passed           bool                  `json:"passed"`
	ScopePassed      bool                  `json:"scopePassed"`
	ChangedPaths     []string              `json:"changedPaths,omitempty"`
	ViolatingPaths   []string              `json:"violatingPaths,omitempty"`
	RolledBackPaths  []string              `json:"rolledBackPaths,omitempty"`
	PermissionPassed bool                  `json:"permissionPassed"`
	BudgetPassed     bool                  `json:"budgetPassed"`
	BudgetReason     string                `json:"budgetReason,omitempty"`
	VerifyPassed     bool                  `json:"verifyPassed"`
	VerifyOutputs    []VerifyCommandResult `json:"verifyOutputs,omitempty"`
	HookSummary      *HookSummary          `json:"hookSummary,omitempty"`
	Summary          string                `json:"summary"`
	CreatedAt        string                `json:"createdAt"`
}

type HITLCheckpoint struct {
	ID                string   `json:"id"`
	RoomID            string   `json:"roomId"`
	RunID             string   `json:"runId"`
	StageExecID       string   `json:"stageExecId,omitempty"`
	PodTicketID       string   `json:"podTicketId,omitempty"`
	AgyConversationID string   `json:"agyConversationId,omitempty"`
	Title             string   `json:"title"`
	QuestionMD        string   `json:"questionMd"`
	Options           []string `json:"options,omitempty"`
	Status            string   `json:"status"` // WAITING_HITL | APPROVED | REJECTED | RESUMED | EXPIRED
	Decision          string   `json:"decision,omitempty"`
	Note              string   `json:"note,omitempty"`
	CreatedAt         string   `json:"createdAt"`
	ResolvedAt        string   `json:"resolvedAt,omitempty"`
}

type DecisionGateLog struct {
	ID              string  `json:"id"`
	StageExecID     string  `json:"stageExecId"`
	RoomID          string  `json:"roomId"`
	Provider        string  `json:"provider"`
	StateHash       string  `json:"stateHash"`
	StateTokensEst  int64   `json:"stateTokensEst"`
	LongContextUsed bool    `json:"longContextUsed"`
	QuestionsJSON   string  `json:"questionsJson"`
	AnswersJSON     string  `json:"answersJson"`
	ChosenRoute     string  `json:"chosenRoute"`
	MinConfidence   float64 `json:"minConfidence"`
	LatencyMs       int64   `json:"latencyMs"`
	InputTokens     int64   `json:"inputTokens"`
	CostUSD         float64 `json:"costUsd"`
	CreatedAt       string  `json:"createdAt"`
}

type RoomMessage struct {
	ID                int64    `json:"id"`
	RoomID            string   `json:"roomId"`
	RunID             string   `json:"runId,omitempty"`
	StageExecID       string   `json:"stageExecId,omitempty"`
	ParentStageExecID string   `json:"parentStageExecId,omitempty"`
	MessageKind       string   `json:"messageKind,omitempty"`
	ActorID           string   `json:"actorId"`
	ActorSlug         string   `json:"actorSlug,omitempty"`
	ActorName         string   `json:"actorName,omitempty"`
	ActorKind         string   `json:"actorKind,omitempty"`
	AuthorBadge       string   `json:"authorBadge,omitempty"`
	SummaryMD         string   `json:"summaryMd"`
	MentionsJSON      string   `json:"-"`
	Mentions          []string `json:"mentions"`
	CreatedVia        string   `json:"createdVia"`
	CreatedAt         string   `json:"createdAt"`
}

type Artifact struct {
	ID              string `json:"id"`
	RoomID          string `json:"roomId"`
	RunID           string `json:"runId"`
	ArtifactKey     string `json:"artifactKey"`
	Version         int    `json:"version"`
	Title           string `json:"title"`
	Format          string `json:"format"`
	ContentMD       string `json:"contentMd"`
	BaseEvKey       string `json:"baseEvKey,omitempty"`
	GitSHA          string `json:"gitSha,omitempty"`
	ProducedByActor string `json:"producedByActor"`
	ChangeNote      string `json:"changeNote,omitempty"`
	CreatedAt       string `json:"createdAt"`
}

type DebateFinding struct {
	ID               string   `json:"id"`
	RoomID           string   `json:"roomId"`
	RunID            string   `json:"runId"`
	ArtifactKey      string   `json:"artifactKey"`
	ArtifactVersion  int      `json:"artifactVersion"`
	RaisedByRole     string   `json:"raisedByRole"`
	RaisedByModel    string   `json:"raisedByModel,omitempty"`
	TargetRole       string   `json:"targetRole"`
	TargetModel      string   `json:"targetModel,omitempty"`
	Severity         string   `json:"severity"`
	Title            string   `json:"title"`
	CritiqueMD       string   `json:"critiqueMd"`
	EvidenceKeysJSON string   `json:"-"`
	EvidenceKeys     []string `json:"evidenceKeys"`
	OptionALabel     string   `json:"optionALabel,omitempty"`
	OptionBLabel     string   `json:"optionBLabel,omitempty"`
	Status           string   `json:"status"`
	HumanVerdict     string   `json:"humanVerdict,omitempty"`
	ResolutionNote   string   `json:"resolutionNote,omitempty"`
	ResolvedInVer    *int     `json:"resolvedInVer,omitempty"`
	CreatedAt        string   `json:"createdAt"`
	UpdatedAt        string   `json:"updatedAt"`
}

type HitlDecision struct {
	ID             int64  `json:"id"`
	RoomID         string `json:"roomId"`
	DecisionKind   string `json:"decisionKind"`
	FindingID      string `json:"findingId,omitempty"`
	ChosenOption   string `json:"chosenOption,omitempty"`
	Note           string `json:"note,omitempty"`
	SyncResultJSON string `json:"syncResultJson,omitempty"`
	CreatedAt      string `json:"createdAt"`
}

type ModelROIRow struct {
	ReviewerModel          string  `json:"reviewerModel"`
	AuthorModel            string  `json:"authorModel"`
	TotalFindings          int     `json:"totalFindings"`
	AcceptedCriticalCount  int     `json:"acceptedCriticalCount"`
	FrictionRejectedCount  int     `json:"frictionRejectedCount"`
	FrictionRate           float64 `json:"frictionRate"`
	ReviewerCostUSD        float64 `json:"reviewerCostUsd"`
	AcceptedCriticalPerUSD float64 `json:"acceptedCriticalPerUsd"`
}

type SharedContextData struct {
	GoalConventions  string   `json:"goalConventions"`
	AgreedDecisions  []string `json:"agreedDecisions"`
	ProgressTimeline []string `json:"progressTimeline"`
	KeyFindings      []string `json:"keyFindings"`
	NextHandoff      string   `json:"nextHandoff"`
	PlaybookSharedMD string   `json:"playbookSharedMd,omitempty"`
	NotesFromUsers   []string `json:"notesFromUsers,omitempty"`
}

type SharedContextSnapshot struct {
	ID           string            `json:"id"`
	RoomID       string            `json:"roomId"`
	RunID        string            `json:"runId,omitempty"`
	Version      int               `json:"version"`
	UpdatedBy    string            `json:"updatedBy"`
	TriggerStage string            `json:"triggerStage,omitempty"`
	Summary      string            `json:"summary"`
	Data         SharedContextData `json:"data"`
	RenderedMD   string            `json:"renderedMd"`
	NeutralMD    string            `json:"neutralMd"`
	CreatedAt    string            `json:"createdAt"`
}

type WatchCursor struct {
	RunID         string   `json:"runId"`
	StageID       string   `json:"stageId"`
	RoomID        string   `json:"roomId"`
	PollCount     int      `json:"pollCount"`
	MaxPolls      int      `json:"maxPolls"`
	LastHash      string   `json:"lastHash,omitempty"`
	LastExitCode  int      `json:"lastExitCode"`
	SeenKeysJSON  string   `json:"-"`
	SeenKeys      []string `json:"seenKeys,omitempty"`
	DeltaArtifact string   `json:"deltaArtifact,omitempty"`
	DeltaCount    int      `json:"deltaCount"`
	NextPollAt    string   `json:"nextPollAt"`
	ExpiresAt     string   `json:"expiresAt"`
	Status        string   `json:"status"` // WATCHING | TRIGGERED | TIMED_OUT | CANCELLED
	UpdatedAt     string   `json:"updatedAt,omitempty"`
}

type HITLResolution struct {
	ID                string  `json:"id"`
	RunID             string  `json:"runId"`
	RoomID            string  `json:"roomId"`
	StageID           string  `json:"stageId"`
	CheckpointID      string  `json:"checkpointId,omitempty"`
	Question          string  `json:"question"`
	ImpactLevel       string  `json:"impactLevel,omitempty"`
	ResolvedBy        string  `json:"resolvedBy"` // SYSTEM0_ESCALATED | SYSTEM1_AUTO | HUMAN
	Confidence        float64 `json:"confidence"`
	EvidenceQuote     string  `json:"evidenceQuote,omitempty"`
	RiskReason        string  `json:"riskReason,omitempty"`
	Answer            string  `json:"answer,omitempty"`
	OverriddenByHuman bool    `json:"overriddenByHuman"`
	CreatedAt         string  `json:"createdAt"`
}

type RoomDetail struct {
	Room                 Room                    `json:"room"`
	ChildRooms           []Room                  `json:"childRooms"`
	Actors               []Actor                 `json:"actors"`
	Evidence             []EvidenceItem          `json:"evidence"`
	Runs                 []Run                   `json:"runs"`
	Executions           []StageExecution        `json:"executions"`
	Attempts             []ExecutionAttempt      `json:"attempts"`
	PodTickets           []PodTicket             `json:"podTickets"`
	GuardrailReports     []GuardrailReport       `json:"guardrailReports"`
	HitlCheckpoints      []HITLCheckpoint        `json:"hitlCheckpoints"`
	HitlResolutions      []HITLResolution        `json:"hitlResolutions"`
	WatchCursors         []WatchCursor           `json:"watchCursors"`
	DecisionGateLogs     []DecisionGateLog       `json:"decisionGateLogs"`
	Messages             []RoomMessage           `json:"messages"`
	Artifacts            []Artifact              `json:"artifacts"`
	DebateFindings       []DebateFinding         `json:"debateFindings"`
	HitlDecisions        []HitlDecision          `json:"hitlDecisions"`
	SharedContext        *SharedContextSnapshot  `json:"sharedContext,omitempty"`
	SharedContextHistory []SharedContextSnapshot `json:"sharedContextHistory"`
}

type SSEEvent struct {
	Type    string `json:"type"`
	RoomID  string `json:"roomId"`
	Payload any    `json:"payload"`
}

type TraceSpan struct {
	ID                string         `json:"id"`
	TraceID           string         `json:"traceId"`
	RunID             string         `json:"runId"`
	RoomID            string         `json:"roomId"`
	ParentSpanID      string         `json:"parentSpanId,omitempty"`
	StageExecID       string         `json:"stageExecId,omitempty"`
	AttemptID         string         `json:"attemptId,omitempty"`
	SpanKind          string         `json:"spanKind"`
	Name              string         `json:"name"`
	RoleID            string         `json:"roleId,omitempty"`
	ProfileID         string         `json:"profileId,omitempty"`
	ExecutorType      string         `json:"executorType,omitempty"`
	ModelName         string         `json:"modelName,omitempty"`
	Status            string         `json:"status"`
	StartedAt         string         `json:"startedAt"`
	EndedAt           string         `json:"endedAt"`
	DurationMs        int64          `json:"durationMs"`
	TTFTMs            int64          `json:"ttftMs,omitempty"`
	ColdStartMs       int64          `json:"coldStartMs,omitempty"`
	InputTokens       int64          `json:"inputTokens,omitempty"`
	CachedInputTokens int64          `json:"cachedInputTokens,omitempty"`
	OutputTokens      int64          `json:"outputTokens,omitempty"`
	ReasoningTokens   int64          `json:"reasoningTokens,omitempty"`
	CostUSD           float64        `json:"costUsd,omitempty"`
	AttributesJSON    string         `json:"-"`
	Attributes        map[string]any `json:"attributes,omitempty"`
	PayloadRef        string         `json:"payloadRef,omitempty"`
	ErrorMessage      string         `json:"errorMessage,omitempty"`
}

type TracePayload struct {
	Ref          string         `json:"ref"`
	SpanID       string         `json:"spanId"`
	RunID        string         `json:"runId"`
	RoomID       string         `json:"roomId"`
	SpanKind     string         `json:"spanKind"`
	Name         string         `json:"name"`
	Timestamp    string         `json:"timestamp"`
	SystemPrompt string         `json:"systemPrompt,omitempty"`
	Prompt       string         `json:"prompt,omitempty"`
	ToolArgs     string         `json:"toolArgs,omitempty"`
	ToolOutput   string         `json:"toolOutput,omitempty"`
	Output       string         `json:"output,omitempty"`
	Stderr       string         `json:"stderr,omitempty"`
	HTTPStatus   int            `json:"httpStatus,omitempty"`
	ErrorBody    string         `json:"errorBody,omitempty"`
	Truncated    bool           `json:"truncated,omitempty"`
	Extra        map[string]any `json:"extra,omitempty"`
}

type TraceKPIs struct {
	WallTimeMs             int64   `json:"wallTimeMs"`
	SumSpanDurationMs      int64   `json:"sumSpanDurationMs"`
	ParallelSpeedup        float64 `json:"parallelSpeedup"`
	AvgTTFTMs              float64 `json:"avgTtftMs"`
	MaxTTFTMs              int64   `json:"maxTtftMs"`
	TotalColdStartMs       int64   `json:"totalColdStartMs"`
	ColdStartPct           float64 `json:"coldStartPct"`
	TotalInputTokens       int64   `json:"totalInputTokens"`
	TotalCachedInputTokens int64   `json:"totalCachedInputTokens"`
	CacheHitRate           float64 `json:"cacheHitRate"`
	TotalOutputTokens      int64   `json:"totalOutputTokens"`
	TotalReasoningTokens   int64   `json:"totalReasoningTokens"`
	TotalTokens            int64   `json:"totalTokens"`
	TotalCostUSD           float64 `json:"totalCostUsd"`
	RetryCount             int     `json:"retryCount"`
	FallbackCount          int     `json:"fallbackCount"`
	GuardrailBlockCount    int     `json:"guardrailBlockCount"`
	WasteDurationMs        int64   `json:"wasteDurationMs"`
	WasteCostUSD           float64 `json:"wasteCostUsd"`
	System0GateCount       int     `json:"system0GateCount"`
	System1FastHops        int     `json:"system1FastHops"`
	BypassedLLMCalls       int     `json:"bypassedLlmCalls"`
	LeadRoundsCount        int     `json:"leadRoundsCount"`
	ToolCallsCount         int     `json:"toolCallsCount"`
	ErrorSpanCount         int     `json:"errorSpanCount"`
	SpanCount              int     `json:"spanCount"`
}

type TraceBreakdownRow struct {
	Key               string  `json:"key"`
	Count             int     `json:"count"`
	DurationMs        int64   `json:"durationMs"`
	InputTokens       int64   `json:"inputTokens"`
	CachedInputTokens int64   `json:"cachedInputTokens"`
	OutputTokens      int64   `json:"outputTokens"`
	CostUSD           float64 `json:"costUsd"`
	ErrorCount        int     `json:"errorCount"`
}

type TraceBottleneck struct {
	Code       string   `json:"code"`
	Severity   string   `json:"severity"` // high | medium | info
	Title      string   `json:"title"`
	Detail     string   `json:"detail"`
	Suggestion string   `json:"suggestion"`
	SpanIDs    []string `json:"spanIds,omitempty"`
	ImpactMs   int64    `json:"impactMs,omitempty"`
	ImpactUSD  float64  `json:"impactUsd,omitempty"`
}

type TraceAnalysis struct {
	RunID       string              `json:"runId"`
	RoomID      string              `json:"roomId"`
	PlaybookID  string              `json:"playbookId,omitempty"`
	RunStatus   string              `json:"runStatus,omitempty"`
	KPIs        TraceKPIs           `json:"kpis"`
	Bottlenecks []TraceBottleneck   `json:"bottlenecks"`
	ByKind      []TraceBreakdownRow `json:"byKind"`
	ByRole      []TraceBreakdownRow `json:"byRole"`
}

type TraceMetricDelta struct {
	Before   float64 `json:"before"`
	After    float64 `json:"after"`
	Delta    float64 `json:"delta"`
	DeltaPct float64 `json:"deltaPct"`
}

type TraceComparison struct {
	RunA         TraceAnalysis    `json:"runA"`
	RunB         TraceAnalysis    `json:"runB"`
	WallTimeMs   TraceMetricDelta `json:"wallTimeMs"`
	AvgTTFTMs    TraceMetricDelta `json:"avgTtftMs"`
	ColdStartMs  TraceMetricDelta `json:"coldStartMs"`
	CacheHitRate TraceMetricDelta `json:"cacheHitRate"`
	InputTokens  TraceMetricDelta `json:"inputTokens"`
	OutputTokens TraceMetricDelta `json:"outputTokens"`
	CostUSD      TraceMetricDelta `json:"costUsd"`
	RetryCount   TraceMetricDelta `json:"retryCount"`
	ErrorSpans   TraceMetricDelta `json:"errorSpans"`
	Verdict      string           `json:"verdict"`
	Highlights   []string         `json:"highlights"`
}

type PlaybookRoleEfficiency struct {
	RoleID          string   `json:"roleId"`
	Models          []string `json:"models,omitempty"`
	Executions      int      `json:"executions"`
	ErrorCount      int      `json:"errorCount"`
	RetryRate       float64  `json:"retryRate"`
	AvgDurationMs   int64    `json:"avgDurationMs"`
	TotalDurationMs int64    `json:"totalDurationMs"`
	AvgInputTokens  int64    `json:"avgInputTokens"`
	AvgCachedTokens int64    `json:"avgCachedTokens"`
	AvgOutputTokens int64    `json:"avgOutputTokens"`
	AvgTotalTokens  int64    `json:"avgTotalTokens"`
	TokenSharePct   float64  `json:"tokenSharePct"`
	WasteTokens     int64    `json:"wasteTokens"`
	WasteDurationMs int64    `json:"wasteDurationMs"`
	TotalCostUSD    float64  `json:"totalCostUsd"`
}

type PlaybookRunSummary struct {
	RoomID          string  `json:"roomId"`
	RoomTitle       string  `json:"roomTitle"`
	RunID           string  `json:"runId"`
	Status          string  `json:"status"`
	StartedAt       string  `json:"startedAt"`
	WallTimeMs      int64   `json:"wallTimeMs"`
	TotalTokens     int64   `json:"totalTokens"`
	InputTokens     int64   `json:"inputTokens"`
	CachedTokens    int64   `json:"cachedTokens"`
	OutputTokens    int64   `json:"outputTokens"`
	CacheHitRate    float64 `json:"cacheHitRate"`
	WasteTokens     int64   `json:"wasteTokens"`
	Retries         int     `json:"retries"`
	GuardrailBlocks int     `json:"guardrailBlocks"`
	BypassedLLM     int     `json:"bypassedLlmCalls"`
	CostUSD         float64 `json:"costUsd"`
}

type PlaybookOptimizationHint struct {
	Code       string  `json:"code"`
	Severity   string  `json:"severity"` // high | medium | info
	Title      string  `json:"title"`
	Detail     string  `json:"detail"`
	Suggestion string  `json:"suggestion"`
	RoleID     string  `json:"roleId,omitempty"`
	ImpactPct  float64 `json:"impactPct,omitempty"`
}

type PlaybookEfficiencyReport struct {
	PlaybookID             string                     `json:"playbookId"`
	RoomsAnalyzed          int                        `json:"roomsAnalyzed"`
	RunsAnalyzed           int                        `json:"runsAnalyzed"`
	CompletedRuns          int                        `json:"completedRuns"`
	FailedRuns             int                        `json:"failedRuns"`
	SuccessRate            float64                    `json:"successRate"`
	AvgTokensPerTask       float64                    `json:"avgTokensPerTask"`
	MedianTokensPerTask    float64                    `json:"medianTokensPerTask"`
	AvgTokensPerTaskK      float64                    `json:"avgTokensPerTaskK"`
	AvgCachedTokensPerTask float64                    `json:"avgCachedTokensPerTask"`
	AvgCacheHitRate        float64                    `json:"avgCacheHitRate"`
	AvgWallTimeMs          int64                      `json:"avgWallTimeMs"`
	TotalInputTokens       int64                      `json:"totalInputTokens"`
	TotalCachedTokens      int64                      `json:"totalCachedTokens"`
	TotalOutputTokens      int64                      `json:"totalOutputTokens"`
	TotalWasteTokens       int64                      `json:"totalWasteTokens"`
	WasteTokenPct          float64                    `json:"wasteTokenPct"`
	TotalCostUSD           float64                    `json:"totalCostUsd"`
	TotalRetries           int                        `json:"totalRetries"`
	TotalGuardrailBlocks   int                        `json:"totalGuardrailBlocks"`
	TotalSystem0Gates      int                        `json:"totalSystem0Gates"`
	TotalSystem1Hops       int                        `json:"totalSystem1Hops"`
	TotalBypassedLLMCalls  int                        `json:"totalBypassedLlmCalls"`
	TotalModelFallbacks    int                        `json:"totalModelFallbacks"`
	TotalSoftSteers        int                        `json:"totalSoftSteers"`
	ByRole                 []PlaybookRoleEfficiency   `json:"byRole"`
	RecentRuns             []PlaybookRunSummary       `json:"recentRuns"`
	Recommendations        []PlaybookOptimizationHint `json:"recommendations"`
}

// Batch Wave statuses & item statuses
const (
	BatchPending       = "PENDING"
	BatchRunning       = "RUNNING"
	BatchCompleted     = "COMPLETED"
	BatchPartialFailed = "PARTIAL_FAILED"
	BatchFailed        = "FAILED"
	BatchCancelled     = "CANCELLED"
	BatchInterrupted   = "INTERRUPTED"

	BatchItemPending       = "PENDING"
	BatchItemRunning       = "RUNNING"
	BatchItemWaitingHITL   = "WAITING_HITL"
	BatchItemMerging       = "MERGING"
	BatchItemSucceeded     = "SUCCEEDED"
	BatchItemMergeConflict = "MERGE_CONFLICT"
	BatchItemFailed        = "FAILED"
	BatchItemSkipped       = "SKIPPED"
	BatchItemCancelled     = "CANCELLED"
	BatchItemInterrupted   = "INTERRUPTED"
)

type BatchRun struct {
	ID               string         `json:"id"`
	ParentRoomID     string         `json:"parentRoomId,omitempty"`
	PlaybookID       string         `json:"playbookId"`
	Title            string         `json:"title"`
	RepoPath         string         `json:"repoPath"`
	BaseBranch       string         `json:"baseBranch"`
	WorkspaceMode    string         `json:"workspaceMode"`
	QueueFilePath    string         `json:"queueFilePath,omitempty"`
	MaxConcurrency   int            `json:"maxConcurrency"`
	AutoMerge               bool           `json:"autoMerge"`
	AvoidPathOverlap        bool           `json:"avoidPathOverlap"`
	IgnoredOverlapPathsJSON string         `json:"-"`
	IgnoredOverlapPaths     []string       `json:"ignoredOverlapPaths,omitempty"`
	MergeCommitTemplate     string         `json:"mergeCommitTemplate,omitempty"`
	PostMergeVerifyJSON     string         `json:"-"`
	PostMergeVerify         []string       `json:"postMergeVerify,omitempty"`
	OnMergeConflict         string         `json:"onMergeConflict"` // pause_item | skip_merge | resolve_pod
	Status                  string         `json:"status"`
	CurrentWave             int            `json:"currentWave"`
	TotalWaves              int            `json:"totalWaves"`
	TotalItems              int            `json:"totalItems"`
	CompletedItems          int            `json:"completedItems"`
	FailedItems             int            `json:"failedItems"`
	PreSatisfiedJSON        string         `json:"-"`
	PreSatisfied     []string       `json:"preSatisfied,omitempty"`
	MetadataJSON     string         `json:"-"`
	Metadata         map[string]any `json:"metadata,omitempty"`
	StartedAt        string         `json:"startedAt"`
	FinishedAt       string         `json:"finishedAt,omitempty"`
}

type BatchItem struct {
	ID            string            `json:"id"`
	BatchID       string            `json:"batchId"`
	ItemKey       string            `json:"itemKey"`
	Title         string            `json:"title"`
	SourceType    string            `json:"sourceType,omitempty"`
	SourceURL     string            `json:"sourceUrl,omitempty"`
	PlaybookID    string            `json:"playbookId,omitempty"`
	WaveIndex     int               `json:"waveIndex"`
	BatchOrder    int               `json:"batchOrder"`
	DependsOnJSON string            `json:"-"`
	DependsOn     []string          `json:"dependsOn,omitempty"`
	ExpectedJSON  string            `json:"-"`
	ExpectedPaths []string          `json:"expectedPaths,omitempty"`
	Prompt        string            `json:"prompt,omitempty"`
	VarsJSON      string            `json:"-"`
	Vars          map[string]string `json:"vars,omitempty"`
	RoomID        string            `json:"roomId,omitempty"`
	RunID         string            `json:"runId,omitempty"`
	Status        string            `json:"status"`
	MergeSHA      string            `json:"mergeSha,omitempty"`
	ConflictJSON  string            `json:"-"`
	ConflictFiles []string          `json:"conflictFiles,omitempty"`
	ErrorMessage  string            `json:"errorMessage,omitempty"`
	CreatedAt     string            `json:"createdAt"`
	StartedAt     string            `json:"startedAt,omitempty"`
	FinishedAt    string            `json:"finishedAt,omitempty"`
}

type BatchDetail struct {
	Batch BatchRun      `json:"batch"`
	Items []BatchItem   `json:"items"`
	Waves [][]BatchItem `json:"waves"`
}
