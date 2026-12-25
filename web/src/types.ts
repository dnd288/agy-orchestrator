export interface PodGuardrails {
  allowedPaths?: string[];
  protectedPaths?: string[];
  onScopeViolation?: string;
  readOnly?: boolean;
  timeoutSec?: number;
  maxTurns?: number;
  maxSubagents?: number;
  maxTokens?: number;
  maxCostUsd?: number;
  verifyCommands?: string[];
  requireCleanGit?: boolean;
}

export interface RoleOrchestratorConfig {
  enabled?: boolean;
  planner?: string;
  executor?: string;
}

export interface PodConfig {
  mode?: "single" | "subagent" | "workflow" | "swarm" | "boost" | "teamwork" | string;
  workspace?: "inherit" | "share" | "branch" | string;
  teamworkIntegrity?: "development" | "demo" | "benchmark" | string;
  workerRoles?: string[];
  maxRetries?: number;
  guardrails?: PodGuardrails;
}

export interface PlaybookRole {
  archetype?: string;
  label: string;
  mention: string;
  model?: string;
  effort?: string;
  orchestrator?: RoleOrchestratorConfig;
  readOnly?: boolean;
  skills?: string[];
  canWriteArtifacts?: string[];
  soul?: string;
}

export interface WatchConfig {
  command: string;
  interval?: string;
  timeout?: string;
  commandTimeout?: string;
  maxPolls?: number;
  itemKeyPath?: string;
  triggerWhen?: string;
  mode?: "once" | "loop" | string;
  onTimeout?: "suspend" | "fail" | "skip" | string;
  onTrigger?: string;
  filterPrompt?: string;
  filterProvider?: string;
}

export interface HITLAutoAnswerConfig {
  enabled?: boolean;
  confidenceThreshold?: number;
  maxAutoAnswersPerStage?: number;
  extraEscalationTerms?: string[];
  provider?: string;
}

export interface PlaybookStage {
  id: string;
  kind: "pod" | "command_gate" | "decision_gate" | "review_loop" | "supervisor" | "hitl_gate" | "loop_group" | "watch" | string;
  title?: string;
  dependsOn?: string[];
  when?: string;
  role?: string;
  pod?: PodConfig;
  producesArtifact?: string;
  prompt?: string;
  tasks?: Array<{ role: string; producesArtifact?: string; prompt: string }>;
  cmd?: string;
  onPass?: string;
  onFail?: string;
  timeoutSec?: number;
  provider?: string;
  maxLoops?: number;
  reviewerRole?: string;
  authorRole?: string;
  targetArtifact?: string;
  leadRole?: string;
  leadHarness?: string;
  allowedWorkers?: string[];
  maxTurns?: number;
  maxDelegations?: number;
  maxParallelWorkers?: number;
  stages?: PlaybookStage[];
  requiresExplicitApprovalFor?: string[];
  watch?: WatchConfig;
}

export interface Playbook {
  apiVersion?: string;
  id: string;
  name: string;
  description?: string;
  workspaceMode: string;
  source?: string;
  projectPath?: string;
  orchestrator?: {
    enabled?: boolean;
    model?: string;
  };
  sharedContext?: {
    enabled?: boolean;
    initialSeedMd?: string;
  };
  hitl?: HITLAutoAnswerConfig;
  roles: Record<string, PlaybookRole>;
  stages: PlaybookStage[];
}

export interface Room {
  id: string;
  parentRoomId?: string;
  batchOrder?: number;
  playbookId: string;
  title: string;
  status: string;
  workspaceMode: string;
  repoPath?: string;
  baseBranch?: string;
  branchName?: string;
  worktreePath?: string;
  externalConvId?: string;
  contextMeta?: Record<string, unknown>;
  createdAt: string;
  updatedAt: string;
}

export interface Actor {
  id: string;
  kind: string;
  slug: string;
  displayName: string;
  runtimeProfileId?: string;
}

export interface Run {
  id: string;
  roomId: string;
  triggerKind: string;
  triggerPrompt?: string;
  status: string;
  currentStageId?: string;
  startedAt: string;
  finishedAt?: string;
}

export interface StageExecution {
  id: string;
  runId: string;
  roomId: string;
  stageId: string;
  stageKind: string;
  roleId?: string;
  status: string;
  startedAt: string;
  finishedAt?: string;
}

export interface ExecutionAttempt {
  id: string;
  stageExecId: string;
  runId: string;
  roomId: string;
  attemptNumber: number;
  profileId: string;
  executorType: string;
  modelName?: string;
  agyConversationId?: string;
  exitCode?: number;
  status: string;
  rawOutputText?: string;
  durationMs: number;
  inputTokens: number;
  cachedInputTokens?: number;
  outputTokens: number;
  costUsd: number;
  errorMessage?: string;
  startedAt: string;
  finishedAt?: string;
}

export interface PodTicket {
  id: string;
  roomId: string;
  runId: string;
  stageExecId?: string;
  stageId: string;
  roleId: string;
  mode: string;
  workspace: string;
  model?: string;
  effort?: string;
  orchestrator?: RoleOrchestratorConfig;
  teamworkIntegrity?: string;
  workerRoles?: string[];
  guardrails: PodGuardrails;
  agyConversationId?: string;
  childConvIds?: string[];
  status: string;
  createdAt: string;
  finishedAt?: string;
}

export interface VerifyCommandResult {
  command: string;
  exitCode: number;
  passed: boolean;
  durationMs: number;
  output?: string;
}

export interface HookEventSummary {
  timestamp: string;
  event: string;
  action: "deny" | "allow" | "format" | "lint_warn" | "continue" | string;
  toolName?: string;
  target?: string;
  reason?: string;
  durationMs?: number;
}

export interface HookSummary {
  preToolDenies: number;
  postToolFormats: number;
  postToolWarnings: number;
  stopRetries: number;
  events?: HookEventSummary[];
}

export interface GuardrailReport {
  id: string;
  podTicketId: string;
  roomId: string;
  runId: string;
  stageExecId?: string;
  passed: boolean;
  scopePassed: boolean;
  changedPaths?: string[];
  violatingPaths?: string[];
  rolledBackPaths?: string[];
  permissionPassed: boolean;
  budgetPassed: boolean;
  budgetReason?: string;
  verifyPassed: boolean;
  verifyOutputs?: VerifyCommandResult[];
  hookSummary?: HookSummary;
  summary: string;
  createdAt: string;
}

export interface HITLCheckpoint {
  id: string;
  roomId: string;
  runId: string;
  stageExecId?: string;
  podTicketId?: string;
  agyConversationId?: string;
  title: string;
  questionMd: string;
  options?: string[];
  status: string;
  decision?: string;
  note?: string;
  createdAt: string;
  resolvedAt?: string;
}

export interface RoomMessage {
  id: number;
  roomId: string;
  runId?: string;
  stageExecId?: string;
  messageKind?: string;
  actorId: string;
  actorSlug?: string;
  actorName?: string;
  actorKind?: string;
  authorBadge?: string;
  summaryMd: string;
  createdVia: string;
  createdAt: string;
}

export interface Artifact {
  id: string;
  roomId: string;
  runId: string;
  artifactKey: string;
  version: number;
  title: string;
  format: string;
  contentMd: string;
  gitSha?: string;
  changeNote?: string;
  createdAt: string;
}

export interface WorkspaceReportFile {
  path: string;
  name: string;
  dir: string;
  kind: "html" | "markdown" | "json" | "image" | "text" | string;
  sizeBytes: number;
  modTime: string;
  source: "worktree" | "repo" | string;
  matchedRoom: boolean;
  rawUrl: string;
}

export interface DebateFinding {
  id: string;
  roomId: string;
  runId: string;
  artifactKey: string;
  artifactVersion: number;
  raisedByRole: string;
  raisedByModel?: string;
  targetRole: string;
  targetModel?: string;
  severity: string;
  title: string;
  critiqueMd: string;
  optionALabel?: string;
  optionBLabel?: string;
  status: string;
  humanVerdict?: string;
  resolutionNote?: string;
  createdAt: string;
}

export interface SharedContextSnapshot {
  id: string;
  roomId: string;
  version: number;
  summary: string;
  renderedMd: string;
  neutralMd: string;
  createdAt: string;
}

export interface WatchCursor {
  runId: string;
  stageId: string;
  roomId: string;
  pollCount: number;
  maxPolls: number;
  lastHash?: string;
  lastExitCode: number;
  seenKeys?: string[];
  deltaArtifact?: string;
  deltaCount: number;
  nextPollAt: string;
  expiresAt: string;
  status: string;
  updatedAt?: string;
}

export interface HITLResolution {
  id: string;
  runId: string;
  roomId: string;
  stageId: string;
  checkpointId?: string;
  question: string;
  impactLevel?: string;
  resolvedBy: string;
  confidence: number;
  evidenceQuote?: string;
  riskReason?: string;
  answer?: string;
  overriddenByHuman: boolean;
  createdAt: string;
}

export interface RoomDetail {
  room: Room;
  actors: Actor[];
  runs: Run[];
  executions: StageExecution[];
  attempts: ExecutionAttempt[];
  podTickets: PodTicket[];
  guardrailReports: GuardrailReport[];
  hitlCheckpoints: HITLCheckpoint[];
  hitlResolutions?: HITLResolution[];
  watchCursors?: WatchCursor[];
  messages: RoomMessage[];
  artifacts: Artifact[];
  debateFindings: DebateFinding[];
  sharedContext?: SharedContextSnapshot;
}

export interface TraceSpan {
  id: string;
  runId: string;
  parentSpanId?: string;
  stageExecId?: string;
  attemptId?: string;
  spanKind: string;
  name: string;
  roleId?: string;
  executorType?: string;
  modelName?: string;
  status: string;
  startedAt: string;
  endedAt: string;
  durationMs: number;
  ttftMs?: number;
  inputTokens?: number;
  cachedInputTokens?: number;
  outputTokens?: number;
  costUsd?: number;
  payloadRef?: string;
  errorMessage?: string;
}

export interface TraceKPIs {
  wallTimeMs: number;
  sumSpanDurationMs: number;
  parallelSpeedup: number;
  avgTtftMs: number;
  cacheHitRate: number;
  totalInputTokens: number;
  totalOutputTokens: number;
  totalTokens?: number;
  totalCostUsd: number;
  retryCount: number;
  guardrailBlockCount: number;
  system0GateCount: number;
  system1FastHops: number;
  bypassedLlmCalls?: number;
  errorSpanCount: number;
  spanCount: number;
}

export interface PlaybookRoleEfficiency {
  roleId: string;
  models?: string[];
  executions: number;
  errorCount: number;
  retryRate: number;
  avgDurationMs: number;
  totalDurationMs: number;
  avgInputTokens: number;
  avgCachedTokens: number;
  avgOutputTokens: number;
  avgTotalTokens: number;
  tokenSharePct: number;
  wasteTokens: number;
  wasteDurationMs: number;
  totalCostUsd: number;
}

export interface PlaybookRunSummary {
  roomId: string;
  roomTitle: string;
  runId: string;
  status: string;
  startedAt: string;
  wallTimeMs: number;
  totalTokens: number;
  inputTokens: number;
  cachedTokens: number;
  outputTokens: number;
  cacheHitRate: number;
  wasteTokens: number;
  retries: number;
  guardrailBlocks: number;
  bypassedLlmCalls: number;
  costUsd: number;
}

export interface PlaybookOptimizationHint {
  code: string;
  severity: string;
  title: string;
  detail: string;
  suggestion: string;
  roleId?: string;
  impactPct?: number;
}

export interface PlaybookEfficiencyReport {
  playbookId: string;
  roomsAnalyzed: number;
  runsAnalyzed: number;
  completedRuns: number;
  failedRuns: number;
  successRate: number;
  avgTokensPerTask: number;
  medianTokensPerTask: number;
  avgTokensPerTaskK: number;
  avgCachedTokensPerTask: number;
  avgCacheHitRate: number;
  avgWallTimeMs: number;
  totalInputTokens: number;
  totalCachedTokens: number;
  totalOutputTokens: number;
  totalWasteTokens: number;
  wasteTokenPct: number;
  totalCostUsd: number;
  totalRetries: number;
  totalGuardrailBlocks: number;
  totalSystem0Gates: number;
  totalSystem1Hops: number;
  totalBypassedLlmCalls: number;
  byRole: PlaybookRoleEfficiency[];
  recentRuns: PlaybookRunSummary[];
  recommendations: PlaybookOptimizationHint[];
}

export interface TraceAnalysis {
  runId: string;
  kpis: TraceKPIs;
  bottlenecks: Array<{
    code: string;
    severity: string;
    title: string;
    detail: string;
    suggestion: string;
  }>;
  byRole: Array<{
    key: string;
    count: number;
    durationMs: number;
    inputTokens: number;
    outputTokens: number;
    errorCount: number;
  }>;
}

export interface DiffResult {
  oldLabel: string;
  newLabel: string;
  rows: Array<{
    type: string;
    leftLine: number;
    rightLine: number;
    leftText: string;
    rightText: string;
  }>;
  unifiedPatch: string;
  addedCount: number;
  removedCount: number;
}

export interface AgyHostStatus {
  binaryFound: boolean;
  binaryPath?: string;
  authenticated: boolean;
  ready: boolean;
  sharedServerAlive: boolean;
  mcpConfigured: boolean;
  builderInstalled: boolean;
  reason: string;
}

export interface AgyModelInfo {
  id: string;
  label: string;
  tier?: string;
  supportsPlanner?: boolean;
  supportsExecutor?: boolean;
}

export interface AgyOrchestratorDefaults {
  model?: string;
  planner?: string;
  executor?: string;
}

export interface ArchetypeSpec {
  id: string;
  description: string;
  model?: string;
  orchestrator?: RoleOrchestratorConfig;
  mainAgent?: boolean;
  subagent?: boolean;
  commandExecutionPolicy?: string;
  skills?: string[];
  prompt?: string;
}

export interface SkillEntry {
  name: string;
  category: string;
  relPath?: string;
}

export interface SettingStatus {
  key: string;
  group: string;
  label: string;
  hint: string;
  isSecret: boolean;
  inputType: string;
  isSet: boolean;
  maskedValue?: string;
  value?: string;
}

export interface SettingsPayload {
  port: number;
  mcpUrl: string;
  aoHome: string;
  agy: AgyHostStatus;
  system1Backend: string;
  system2Backend: string;
  secrets: SettingStatus[];
}

export interface BatchRun {
  id: string;
  parentRoomId?: string;
  playbookId: string;
  title: string;
  repoPath: string;
  baseBranch: string;
  workspaceMode: string;
  queueFilePath?: string;
  maxConcurrency: number;
  autoMerge: boolean;
  avoidPathOverlap: boolean;
  onMergeConflict: string;
  status: string;
  currentWave: number;
  totalWaves: number;
  totalItems: number;
  preSatisfied?: string[];
  startedAt: string;
  finishedAt?: string;
}

export interface BatchItem {
  id: string;
  batchId: string;
  itemKey: string;
  title: string;
  sourceType?: string;
  sourceUrl?: string;
  playbookId?: string;
  waveIndex: number;
  batchOrder: number;
  dependsOn?: string[];
  expectedPaths?: string[];
  roomId?: string;
  runId?: string;
  status: string;
  mergeSha?: string;
  conflictFiles?: string[];
  errorMessage?: string;
  createdAt: string;
  startedAt?: string;
  finishedAt?: string;
}

export interface BatchDetail {
  batch: BatchRun;
  items: BatchItem[];
  waves: BatchItem[][];
}
