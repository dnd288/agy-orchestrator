# 4-Layer Guardrails, Cross-Model Review & Hybrid HITL

This guide details how `ao` enforces hard deterministic boundaries around every Antigravity Pod (`System 0`), runs isolated Cross-Model Adversarial Reviews, and bridges MCP tool timeouts with Hybrid Human-In-The-Loop approvals.

![4-Layer Pod Guardrails and Hybrid HITL Lifecycle](./assets/ao-guardrails-hitl.svg)

*System 0 snapshots git state and locks sandbox flags before spawning `agy`, enforces live turn/token/cost/subagent limits via PGID kill, audits uncommitted + committed `HEAD` diffs with automatic rollback, re-runs `verify_commands`, and handles <=55s inline HITL or clean suspension with `agy --resume`.*

---

## 1. The 4-Layer Pod Guardrails (`internal/guardrail/`)

Every `pod` or `supervisor` stage carries a `PodGuardrails` contract (`pod.guardrails` in `ao/v1` YAML). `ao` persists every post-Pod evaluation as a `GuardrailReport` in SQLite, broadcasts `guardrail.report` over SSE, and renders a collapsible **GuardrailCard** in the Room Feed.

### Layer 1: Scope Guard (`scope.go`)

- **Pre-Pod Snapshot (`CaptureGitSnapshot`)**: Records `HEAD` SHA and every pre-existing dirty path (`git status --porcelain -uall`) before `agy` starts.
- **Post-Pod Diff (`CheckAndEnforceScope`)**: Inspects **both**:
  1. Uncommitted working tree changes (`git status --porcelain -uall`, excluding pre-existing dirty files and ephemeral `ao` runtime paths like `.ao/runtime/`, `.ao/artifacts/`, `.ao/workflows/`, `.ao/swarm_brief.md`, `.agents/rules/ao-pod-contract.md`), and
  2. Committed changes if the Pod ran `git commit` directly onto `HEAD` (`git diff --name-only <preHEAD>..HEAD`).
- **Rule Enforcement**:
  - If `read_only: true`: **any** modified/added/committed path is flagged as a violation.
  - If a path matches any pattern in `protected_paths` (e.g., `.env*`, `*.pem`, `*.key`, `secrets*`), it is flagged as a violation even if `allowed_paths` includes `**`.
  - If `allowed_paths` is non-empty, any changed path not matching at least one glob pattern (`*`, `**`, `?`, prefix/directory matches) is flagged as a violation.
- **Automatic Rollback**: When `on_scope_violation` is `rollback_and_fail` (the default), `ao` soft-resets unauthorized read-only `HEAD` commits (`git reset --soft <preHEAD>`) and reverts/deletes violating modified or untracked paths (`RollbackPaths`), recording `violatingPaths` and `rolledBackPaths` in the `GuardrailReport`.

### Layer 2: Permission Isolation & Destructive Command Guard (`permission.go`, `validator.go`)

- **Read-Only Pods (`read_only: true`)**:
  - Invokes `agy` with `--sandbox --dangerously-skip-permissions` (deliberately avoiding `--mode plan` so non-interactive Pods do not hang waiting for interactive plan confirmation).
  - Sets `commandExecutionPolicy: sandbox` in generated `agent.md` frontmatter.
- **Writable Pods (`read_only: false`)**:
  - Sets `commandExecutionPolicy: auto` in generated `agent.md` and passes `--dangerously-skip-permissions`, relying on Layer 1 Scope Guard rollback and Layer 4 Zero-Trust Verify for hard enforcement.
- **Destructive Command Blocklist (`playbook.IsDestructiveCommand`)**: Rejects commands containing `git push --force`, `git push -f`, `rm -rf /`, or `git reset --hard` at both playbook validation time (`command_gate`) and runtime (`verify_commands` and `ao_run_gate`).
- **Read-Only `watch` Command Isolation (`playbook.IsReadOnlyWatchCommand`)**: Validated at both parse time and before every runtime poll in `executeWatchStage`. Enforces a strict read-only CLI binary allowlist (`gh`, `curl`, `git`, `jq`, `yq`, `kubectl`, `docker`, standard Unix inspection utilities), blocks shell command/process substitution (`` `...` ``, `$(...)`, `>(...)`, `<(...)`), blocks background `&` and non-`/dev/null` file redirections, rejects mutating HTTP methods/flags (`curl -d`, `--json`, `-X POST`, etc.), rejects mutating `git` subcommands/flags, and blocks write actions on `gh`, `kubectl`, `docker`, `find`, `sed -i`, and `awk system()`.

### Layer 3: Hard Budget Enforcement (`budget.go`)

`BudgetTracker` continuously evaluates five ceilings during Pod execution (`AddTurn`, `SetSubagents`, `UpdateUsage`, and wall-clock deadline):

| Guardrail Field | Unit | Enforcement |
| :--- | :--- | :--- |
| `timeout_sec` | Seconds | Soft wrap-up live steer at `soft_wrapup_pct` (default **80%** when `>=120s`, `-1` to disable) + hard context timeout + process-group `SIGTERM`/`SIGKILL` (`ReapProcessGroup` + `ReapWorktreeProcesses` always run after exit) |
| `max_turns` | Assistant turns | Incremented on stream events; cancels Pod on breach |
| `max_subagents` | Child conversations | Tracked **live** via `TranscriptTailer`; `subagent_policy: hard` (default) cancels early on breach, `subagent_policy: warn` sends a live stdin warning steer without failing clean exit-0 commits |
| `max_tokens` | `input + output` tokens | Fed live by both `stream-json` and `TranscriptTailer`; cancels Pod on breach |
| `max_cost_usd` | USD | Cancels Pod immediately when reported cost exceeds ceiling |

### Resilience: Model Fallback, Quota Circuit-Breaker & Git-Aware Retries (`resilience.go`)

- **Role `fallback_models` + Shared Circuit-Breaker:** When a Pod fails with quota/rate-limit errors (`Third-party quota reached`, `429`, `resource_exhausted`), System 0 trips a server-wide cooldown (exact model + provider family such as `provider:claude`) and immediately switches to the next fallback model without consuming guardrail retries, recording a `model_fallback` span. Concurrent Batch Wave rooms automatically skip the cooled-down model on turn 1.
- **Transient Network/Auth Backoff:** Transient transport/auth errors retry with short backoff (`10s -> 25s`) without burning guardrail retry slots.
- **Git-Aware Retry Context:** Attempts `>= 2` automatically receive `git log --oneline base..HEAD`, `git status --short`, and already-persisted room artifacts so retry Pods resume cleanly from existing commits.

### Layer 4: Zero-Trust Verify (`verify.go`)

Agents cannot pass a stage merely by claiming tests succeeded in prose:
- After Layer 1 Scope Guard confirms all changes are within bounds, `RunZeroTrustVerify` executes every command in `guardrails.verify_commands` directly via `bash -lc` in `workDir` (180s timeout per command, capturing exit code, duration, and up to 8,000 chars of trailing output).
- If `require_clean_git: true`, `ao` additionally asserts `git status --porcelain` is empty.
- If any guardrail layer fails and the stage has `pod.max_retries` remaining, `executePodStage` feeds the exact failed verify command output and rolled-back paths into the next attempt's `Previous Attempt Feedback / Guardrail Rejection` block.

### In-Flight Project-Native Hooks (`ao hook pre-tool|post-tool|stop`)

Alongside post-exit Go System 0 checks, `ao` supports dual-mode Antigravity lifecycle hooks configured per repo in `.ao/hooks.yaml` + `.agents/hooks.json` (`internal/hook/`, `cmd/ao/hook.go`):
- **Interactive `agy`**: enforces the repo's base policy (`protected_paths`, `allowed_paths`, destructive command blocking, `post_edit_formatters`, and `fast_verify_commands` on dirty git trees).
- **AO Pods**: `pod_stage.go` writes a tamper-proof `PodRuntimePolicy` JSON outside the worktree (`AO_HOOK_POLICY_FILE`) so Pods cannot alter `.agents/hooks.json`, `.ao/hooks.yaml`, or `.ao/secrets.env`; `ao hook` merges base + stage policy, catches `mcp_agy-fast_fast_apply_edits` / `fast_run_checks`, enforces `max_subagents` on `invoke_subagent`/`swarm`, runs formatters cleanly without `overwriteResult`, and caps `Stop` fast-verify warm retries (default **`2`**).
- **Git Modes**: `ao.setupProject` supports `gitMode: commit` (with `command -v ao` guard in `.agents/hooks.json` and `.ao/secrets.env` in `.gitignore`) or `gitMode: local_excluded` (hidden via `.git/info/exclude`, auto-mirrored into `.worktrees/rm_*` by `CompilePod`).
- **Telemetry**: Hook actions stream to an append-only `AO_HOOK_LOG_FILE` outside the worktree, summarized into `GuardrailReport.hookSummary` and recorded as `system0_hook` trace spans.
- **Role-Scoped Project Secrets (`.ao/secrets.env`)**: Project-local secrets live in `<repo>/.ao/secrets.env` (mode `0600`, always gitignored/excluded). Values are loaded into the thread-safe telemetry redactor (`Redactor.AddSecrets`) and injected **only** into Pods whose role declares `env_vars: [...]` (never overriding `AO_*` control vars or host AI keys); shell commands referencing `.ao/secrets.env` are denied by `PreToolUse`.

Example `<repo>/.ao/hooks.yaml` (`ao-hooks/v1`):

```yaml
version: ao-hooks/v1
git_mode: commit              # commit | local_excluded
protected_paths:
  - .env*
  - infra/**
allowed_paths:
  - src/**
  - tests/**
post_edit_formatters:
  - extensions: [".go"]
    command: "gofmt -w {{file}}"
    timeout_sec: 15
fast_verify_commands:
  - "go vet ./..."
require_clean_git: false
max_stop_retries: 2
external_tools:
  - name: jira
    cli: jira
    mutating_patterns: ["issue create", "issue edit", "issue transition"]
```

---

## 2. Isolated Cross-Model Review (`review_loop`)

`executeReviewLoop` (`internal/runtime/engine.go`) pairs different model families (e.g., Gemini Neon/Orchestrator as Author/Lead and Claude Sonnet/Opus as Critic) while preventing builder framing bias:

1. **Sanitized Context (`neutral_md`)**: The reviewer Pod receives `neutralOnly: true` — `@pm`'s `NeutralMD` (keeping Goal & Conventions, Agreed Decisions, and Key Findings while stripping Author `Progress Timeline` and `Next Handoff`) plus the target artifact and read-only repo state (`read_only: true`).
2. **Structured Debate Ledger (`ao_execute(scope="pod")` -> `ao.addFinding` / `ao.resolveFinding`)**: Reviewers record findings with explicit severities:
   - `HALLUCINATION` (blocking by default)
   - `MUST_FIX` (blocking by default)
   - `RISK`
   - `JUDGMENT_CALL` (supports `option_a_label` / `option_b_label` for human resolution)
3. **Bounded Author Fix Loop**: If open findings match `trigger_loop_on_severities` (default `["HALLUCINATION", "MUST_FIX"]`) and `loop < max_loops`, `ao` spawns a revision Pod for `author_role` containing the exact open findings, then re-runs the isolated reviewer up to `max_loops` iterations (cap `MaxAllowedLoops = 25`).
4. **Cross-Model ROI Analytics**: Every resolved finding feeds `v_model_friction_roi` (`GET /api/analytics/model-roi`), tracking acceptance vs false-positive rejection friction rates per `(reviewer_model, author_model)` pair.

---

## 3. 3-Tier Auto-Answer & Hybrid HITL Protocol (`internal/runtime/hitl.go`)

MCP clients typically enforce a ~60s tool-call timeout, while autonomous Pods frequently stall on routine clarifications whose answers already exist in `SHARED_CONTEXT` or parent setup decisions. `ao` funnels every Pod question (`ao_hitl`) through three ordered tiers before surfacing a blocking human prompt:

### Tier 1 — System 0 Hard Escalation Guard (`0` Tokens, Deterministic)

`System0PolicyCheck` runs in Go before any LLM is consulted and forces direct Human HITL if **any** condition matches:
1. `disable_auto_answer: true` (or playbook `hitl.enabled: false`).
2. `impact_level` is `high` or `irreversible`.
3. Question matches sensitive architecture/security/scope patterns (e.g., `.env`, `secret`, `permission`, `scope`, `breaking change`, `delete`, `migration`, `deploy`, `prod`, `merge`, `credentials`, `auth`, `billing`, or playbook `hitl.extra_escalation_terms`).
4. Current stage has already consumed `max_auto_answers_per_stage` auto-answers (default **`2`**), preventing two-model guesswork loops.

### Tier 2 — System 1 Context Triage (`EvaluateHITLTriage`)

If System 0 passes, Go gathers read-only evidence (`SHARED_CONTEXT.md`, `.agents/rules/ao-pod-contract.md`, declared `context_files` within the workspace, and parent `ao-builder` / room context) and calls System 1 (Turbo Direct API or zero-key `agy --sandbox --model gemini-helium-low --json-schema`) enforcing strict JSON output:
- **`AUTO_ANSWER` is accepted ONLY when ALL three invariants hold:**
  1. `decision == "AUTO_ANSWER"`,
  2. `confidence >= confidence_threshold` (default **`0.85`**), and
  3. `evidence_quote` is non-empty (exact grounded citation required; speculation is rejected).
- Otherwise, `ao` escalates smoothly to Human Hybrid HITL.

### Tier 3 — Delivery, Auditability & Human Override

- Every resolution is persisted to **`hitl_resolutions`** (`resolved_by`: `SYSTEM0_ESCALATED | SYSTEM1_AUTO | HUMAN`, `confidence`, `evidence_quote`, `risk_reason`, `overridden_by_human`).
- On `SYSTEM1_AUTO`, `ao` returns `{ status: "auto_answered", answer, confidence, evidenceQuote }` to the Pod and broadcasts **`hitl.auto_answered`** to the Web UI **`HitlAutoResolvedPanel`**.
- The human operator can override an auto-answered decision at any time via `POST /api/rooms/{id}/hitl/resolutions/{resId}/override`, which marks `overridden_by_human = 1`, emits **`hitl.overridden`**, cancels the active Pod run immediately, and creates a `WAITING_HITL` checkpoint for explicit correction.

### Path A: Inline & Suspend MCP Tool (`ao_hitl`)

1. When escalated to human review, `HITLCoordinator` caps `wait_sec` to **`min(wait_sec, 55s)`** (default **`45s`**), creates a `WAITING_HITL` `hitl_checkpoints` row, updates room status to `WAITING_HITL`, and broadcasts `hitl.requested` + `room.status` over SSE.
2. **If you approve within the wait window** (`POST /api/rooms/{id}/decisions`): `waitLoop` unblocks immediately and returns `{ status: "approved" | "rejected", decision, note }` inline to the still-running Pod.
3. **If the wait window expires**: `ao_hitl` updates `Run.ResumeCursor` (`PausedAtHitlID`, `PausedConvID`) and returns:
   ```json
   {
     "checkpointId": "hitl_...",
     "status": "suspended_waiting_hitl",
     "message": "Human did not respond within 45s. Session paused at WAITING_HITL... exit cleanly so ao can wake `agy --resume <convId>` on approval."
   }
   ```
4. **Auto-Resume on Later Approval**: When you click Approve/Reject in the Web UI `HitlResumeBanner` (hours or days later), `HITLCoordinator.Resolve` triggers `Engine.handleAutoResumeHITL`, which spawns:
   ```bash
   agy --resume <agyConversationId> -p "[AO HITL RESUME — Checkpoint ...]\nHuman Decision: ...\nNote: ..."
   ```
   and marks the checkpoint `RESUMED`.

### Path B: Stage-Level `hitl_gate` & `watch` Timeout Suspension

When a playbook reaches a `kind: hitl_gate` stage (e.g., before `local_merge`)—or a `watch` stage expires with `on_timeout: suspend`—`runStage` creates a `WAITING_HITL` `HITLCheckpoint`, emits `hitl.requested` and `run.waiting_hitl`, and pauses the DAG cleanly (`ResumeCursor.WatchStageID` saved for `watch` timeouts, unlocking **Retry Watch** or **Skip & Continue**). Approving via `HitlResumeBanner` (`POST /api/rooms/{id}/decisions`) or the Room Feed **Approve / Approve & Merge** button (`POST /api/rooms/{id}/approve`) resolves pending checkpoints, optionally runs `WorkspaceManager.MergeWorktree` (`--no-ff` merge onto `base_branch`), and resumes remaining downstream stages (`DEC-14`).
