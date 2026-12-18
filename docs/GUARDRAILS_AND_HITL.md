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
  1. Uncommitted working tree changes (`git status --porcelain -uall`, excluding pre-existing dirty files and ephemeral `ao` runtime paths like `.ao/runtime/`, `.ao/workflows/`, `.ao/swarm_brief.md`, `.agents/rules/ao-pod-contract.md`), and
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

### Layer 3: Hard Budget Enforcement (`budget.go`)

`BudgetTracker` continuously evaluates five ceilings during Pod execution (`AddTurn`, `SetSubagents`, `UpdateUsage`, and wall-clock deadline):

| Guardrail Field | Unit | Enforcement |
| :--- | :--- | :--- |
| `timeout_sec` | Seconds | Context timeout + process-group `SIGKILL` (`syscall.Kill(-pid, SIGKILL)`) |
| `max_turns` | Assistant turns | Incremented on stream events; cancels Pod on breach |
| `max_subagents` | Child conversations | Cancels Pod if subagent/swarm count exceeds limit |
| `max_tokens` | `input + output` tokens | Fed live by both `stream-json` and `TranscriptTailer`; cancels Pod on breach |
| `max_cost_usd` | USD | Cancels Pod immediately when reported cost exceeds ceiling |

### Layer 4: Zero-Trust Verify (`verify.go`)

Agents cannot pass a stage merely by claiming tests succeeded in prose:
- After Layer 1 Scope Guard confirms all changes are within bounds, `RunZeroTrustVerify` executes every command in `guardrails.verify_commands` directly via `bash -lc` in `workDir` (180s timeout per command, capturing exit code, duration, and up to 8,000 chars of trailing output).
- If `require_clean_git: true`, `ao` additionally asserts `git status --porcelain` is empty.
- If any guardrail layer fails and the stage has `pod.max_retries` remaining, `executePodStage` feeds the exact failed verify command output and rolled-back paths into the next attempt's `Previous Attempt Feedback / Guardrail Rejection` block.

---

## 2. Isolated Cross-Model Review (`review_loop`)

`executeReviewLoop` (`internal/runtime/engine.go`) pairs different model families (e.g., Gemini Neon/Orchestrator as Author/Lead and Claude Sonnet/Opus as Critic) while preventing builder framing bias:

1. **Sanitized Context (`neutral_md`)**: The reviewer Pod receives `neutralOnly: true` — `@pm`'s `NeutralMD` (keeping Goal & Conventions, Agreed Decisions, and Key Findings while stripping Author `Progress Timeline` and `Next Handoff`) plus the target artifact and read-only repo state (`read_only: true`).
2. **Structured Debate Ledger (`ao_add_finding` / `ao_resolve_finding`)**: Reviewers record findings with explicit severities:
   - `HALLUCINATION` (blocking by default)
   - `MUST_FIX` (blocking by default)
   - `RISK`
   - `JUDGMENT_CALL` (supports `option_a_label` / `option_b_label` for human resolution)
3. **Bounded Author Fix Loop**: If open findings match `trigger_loop_on_severities` (default `["HALLUCINATION", "MUST_FIX"]`) and `loop < max_loops`, `ao` spawns a revision Pod for `author_role` containing the exact open findings, then re-runs the isolated reviewer up to `max_loops` iterations (cap `MaxAllowedLoops = 25`).
4. **Cross-Model ROI Analytics**: Every resolved finding feeds `v_model_friction_roi` (`GET /api/analytics/model-roi`), tracking acceptance vs false-positive rejection friction rates per `(reviewer_model, author_model)` pair.

---

## 3. Hybrid HITL Protocol (`internal/runtime/hitl.go`)

MCP clients typically enforce a ~60s tool-call timeout. `ao` prevents dropped approvals across both interactive MCP sessions and multi-stage DAGs:

### Path A: Inline & Suspend MCP Tool (`ao_request_hitl`)

1. A running `agy` session or Pod calls `ao_request_hitl(room_id, title, question_md, options, wait_sec)`.
2. `HITLCoordinator` caps `wait_sec` to **`min(wait_sec, 55s)`** (default **`45s`**), creates a `WAITING_HITL` `hitl_checkpoints` row, updates room status to `WAITING_HITL`, and broadcasts `hitl.requested` + `room.status` over SSE.
3. **If you approve within the wait window** in the Web UI (`POST /api/rooms/{id}/decisions`): `waitLoop` unblocks immediately and returns `{ status: "approved" | "rejected", decision, note }` inline to the still-running Pod.
4. **If the wait window expires**: `ao_request_hitl` updates `Run.ResumeCursor` (`PausedAtHitlID`, `PausedConvID`) and returns:
   ```json
   {
     "checkpointId": "hitl_...",
     "status": "suspended_waiting_hitl",
     "message": "Human did not respond within 45s. Session paused at WAITING_HITL... exit cleanly so ao can wake `agy --resume <convId>` on approval."
   }
   ```
5. **Auto-Resume on Later Approval**: When you click Approve/Reject in the Web UI `HitlResumeBanner` (hours or days later), `HITLCoordinator.Resolve` triggers `Engine.handleAutoResumeHITL`, which spawns:
   ```bash
   agy --resume <agyConversationId> -p "[AO HITL RESUME — Checkpoint ...]\nHuman Decision: ...\nNote: ..."
   ```
   and marks the checkpoint `RESUMED`.

### Path B: Stage-Level `hitl_gate`

When a playbook reaches a `kind: hitl_gate` stage (e.g., before `local_merge`), `runStage` creates a `WAITING_HITL` `HITLCheckpoint`, emits `hitl.requested` and `run.waiting_hitl`, and pauses the DAG cleanly. Approving either via the `HitlResumeBanner` (`POST /api/rooms/{id}/decisions`) or the Room Feed **Approve / Approve & Merge** button (`POST /api/rooms/{id}/approve`) marks pending checkpoints approved, optionally runs `WorkspaceManager.MergeWorktree` (`--no-ff` merge onto `base_branch`), and resumes any remaining downstream stages in the DAG (`DEC-14`).
