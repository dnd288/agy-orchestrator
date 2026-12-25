<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./assets/ao-logo-on-dark.svg" />
  <source media="(prefers-color-scheme: light)" srcset="./assets/ao-logo-on-light.svg" />
  <img alt="Agy Orchestrator (ao)" src="./assets/ao-logo-on-dark.svg" width="96" />
</picture>

# Architecture Guide

This document explains how **Agy Orchestrator (`ao`)** is organized internally, how the **Go System 0-1-2 Control Plane** supervises **Bounded Agy Execution Pods**, how dual observability and live steering work, and how state and telemetry persist in SQLite WAL.

![Agy Orchestrator System Architecture](./assets/ao-architecture.svg)

*High-level control plane topology: `ao-builder` / `agy` clients talk to MCP (`/mcp` or stdio) while the embedded React 19 Web UI connects via REST and SSE on `:3095`. Go System 0-1-2 supervises bounded `agy` Pods inside isolated worktrees or workspaces backed by SQLite WAL.*

---

## 1. Repository & Package Layout

`ao` compiles into one self-contained Go binary (`./ao`) with an embedded React 19 + `@xyflow/react` SPA (`web/embed.go`), embedded Core Kit (`internal/catalog/embed.go`), and pure-Go SQLite (`modernc.org/sqlite`, zero CGO).

```text
agy-orchestrator/
├── cmd/ao/                      # CLI entrypoints: serve, setup, mcp, exec, batch, hook, worktree, validate, import-workmesh, run, trace, analyze, doctor
├── internal/
│   ├── agy/                     # PodCompiler, PodRunner (--settings Orchestrator/teamwork), StreamParser, TranscriptTailer, WorkspaceManager (serialized MergeAndFinalize & RemoveWorktree)
│   ├── catalog/                 # Embedded Core Kit (ao-builder agent, 6 archetypes, 8 skills, 3 starter playbooks)
│   ├── config/                  # Env/secrets loader (.ao/secrets.env), capabilities.go (host CLI/MCP/CI probe), agy CLI & model probe, Tailscale IP detection, HealthReport
│   ├── debate/                  # Unified artifact diffing & DebateFinding filtering/formatting
│   ├── domain/                  # Core entities: Room, Run, BatchRun/BatchItem, PodTicket, GuardrailReport, WatchCursor, HITLCheckpoint/Resolution, TraceSpan
│   ├── export/                  # Markdown and standalone HTML View Report exporters
│   ├── gate/                    # System 0 CommandRunner & Guarded Chains (chain.go), System 1 (Jev / Gemini / agy_decision / HITL triage / watch JSON), System 2 completer
│   ├── guardrail/               # 4-Layer Guardrails: scope.go, permission.go, budget.go, verify.go
│   ├── hook/                    # Dual-mode project-native lifecycle hooks (`ao hook pre-tool|post-tool|stop`), `ao-hooks/v1` policy merge, and `AO_HOOK_LOG_FILE` telemetry
│   ├── mcp/                     # 4-tool Hybrid Code Mode MCP server (ao_search, ao_execute via pure-Go goja sandbox, ao_run_gate, ao_hitl; Streamable HTTP POST /mcp + stdio JSON-RPC 2.0) + resources
│   ├── playbook/                # ao/v1 YAML parser, validator, read-only watch policy, cycle detector, catalog overlay loader, Workmesh importer
│   ├── runtime/                 # DAG engine (with stage.when & watch), System 0 Batch Wave orchestrator (batch.go, batch_queue.go), Pod/Supervisor stages, 3-tier Hybrid HITL, @pm curator
│   ├── server/                  # net/http REST server (45 REST/SSE endpoints), 25-event SSEHub, hot-reload runtime, SPA fallback
│   ├── setup/                   # Non-destructive ~/.gemini & ~/.ao host installer (`ao setup`)
│   ├── store/                   # SQLite WAL migrations (20 tables + v_model_friction_roi), idempotent column upgrades, repositories, trace spans
│   └── telemetry/               # Tracer (SQLite + 0600 JSONL + SSE + OTLP), secret redactor, 0-token bottleneck & cross-run playbook efficiency analyzer (playbook_analyzer.go)
├── docs/                        # Documentation suite, Decision Log, and Archify SVG diagrams
├── tests/e2e/                   # End-to-end HTTP, SSE, MCP, and Workmesh import tests
└── web/                         # React 19 + TypeScript + Vite 6 + Tailwind v4 + @xyflow/react SPA
```

---

## 2. The 3-Tier Execution Model (`System 0 / System 1 / System 2`)

![System 0-1-2 DAG and Cross-Model Audit Pipeline](./assets/ao-dag-pipeline.svg)

*End-to-end DAG lifecycle: read-only intake locks `acceptance_contract`, `Compiler` builds Pod contracts and workflow/swarm assets, System 0 enforces deterministic scope/budget/verify checks, System 1 routes outcomes, `@pm` sanitizes context into `neutral_md` for isolated Claude review, and Hybrid HITL gates merges.*

### Design Philosophy: Separating Physics, Reflexes, and Reasoning

`ao` draws a strict boundary between **execution** (delegated to bounded `agy` Pods) and **governance** (enforced externally by the Go control plane):

- **System 0 = Deterministic Physics (`0` tokens)**: Hard invariants that never depend on an LLM remembering instructions—file scope diffs & automatic rollbacks, `--sandbox` permission isolation, strict read-only `watch` command allowlists, PGID budget kills, HITL **Hard Escalation Rules**, and independent `HEAD` verification.
- **System 1 = Fast Probabilistic Reflexes**: Low-latency, structured classification (`decision_gate`, `supervisor` `intake_triage`, and 3-tier **Auto-Answer HITL Context Triage**) that resolves routine gating & grounded Q&A using lightweight models (`gemini-helium-low`) without burning expensive frontier turns.
- **System 2 = Bounded Deliberate Reasoning & Neutral Audit**: Dual-Model **Orchestrator** & high-capability `agy` execution (`single`, `subagent`, `workflow`, `swarm`, `boost`, `teamwork`) plus `@pm` Context Curation and Cross-Model `review_loop` critics operating on bias-stripped `neutral_md` before Hybrid HITL approval.

By wrapping `agy`'s native orchestration primitives rather than re-implementing an agent loop from scratch, `ao` delivers deterministic safety, lower token waste, and durable SQLite WAL auditability without sacrificing native `agy` speed or skills.

### Tier Breakdown

1. **System 0 (`guardrail` + `command_gate` + `watch` + `batch` + Guarded Chains + HITL Hard Escalation)** — Deterministic, `0`-LLM-token enforcement implemented in `internal/guardrail/`, `internal/gate/{command,chain}.go`, `internal/playbook/watch_policy.go`, and `internal/runtime/{watch,batch,batch_queue}.go`:
   - Captures pre-Pod git snapshots (`HEAD` + dirty baseline), applies sandbox/permission flags, tracks live turns/subagents/tokens/USD with process-group kill (`Setpgid: true` + `SIGKILL`), enforces post-Pod uncommitted and `HEAD` path scopes with automatic rollback, and runs `verify_commands` independently on `HEAD`.
   - Blocks destructive shell commands (`git push --force`, `git push -f`, `rm -rf /`, `git reset --hard`) via `playbook.IsDestructiveCommand`, and restricts `watch` polling scripts to read-only CLI allowlists (`gh`, `curl` GET/HEAD, read-only `git`, `jq`, etc.) via `playbook.IsReadOnlyWatchCommand`.
   - **`watch` Async Gate (`internal/runtime/watch.go`)**: Polls without opening an `agy` session (`0` tokens), hashes and deduplicates events via SHA-256 against `watch_cursors`, evaluates deterministic `trigger_when` expressions, writes compact `.ao/artifacts/<stage_id>_delta.json` payloads, and resumes cleanly after restarts (`ResumeCursor.WatchStageID`).
   - **In-Flight Project-Native Hooks (`internal/hook/`, `cmd/ao/hook.go`)**: Dual-mode Antigravity lifecycle hooks (`ao hook pre-tool|post-tool|stop`) reading base `<repo>/.ao/hooks.yaml` and stacking tamper-proof stage policy via `AO_HOOK_POLICY_FILE` outside the worktree (protecting `.ao/secrets.env`, `.agents/hooks.json`, and `.ao/hooks.yaml`), logging to `AO_HOOK_LOG_FILE` (`system0_hook` spans).
   - **Batch Wave Orchestrator (`internal/runtime/batch.go`, `batch_queue.go`)**: Computes topological dependency waves across Universal Work Queue items (`ComputeBatchWaves`, supporting `git_worktree`, automatic non-git `project_dir` downgrade, and `scratch_ro`), schedules independent child War-Rooms in parallel up to `max_concurrency` with `avoid_path_overlap` checks, releases concurrency slots when an item pauses at `WAITING_HITL` while dependents wait for approval, serializes merges via `MergeAndFinalize`, and atomically syncs queue JSON (`SyncQueueFileItemDone`) at `0` orchestrator tokens.
   - **Guarded Chains & `goja` Code Mode (`internal/gate/chain.go`, `internal/mcp/codemode_exec.go`)**: Executes multi-step verified shell chains (`ao_run_gate` `steps`) and batched synchronous `ao.*` SDK calls (`ao_execute`), recording `bypassedLlmCalls` in `system0_gate` / `system0_codemode` `TraceSpan`s.
   - Standalone `command_gate` stages prepare worktrees when needed and execute shell commands in the active workspace with `on_pass` and `on_fail` DAG jumps.

2. **System 1 (`decision_gate` + `supervisor` Intake Triage + Auto-Answer HITL)** — Fast structured classification via `gate.ResolveDecisionEvaluator` & `gate.EvaluateHITLTriage`:
   - **Priority order**:
     1. Explicit `provider: jev` or `auto` with `TYPESAFE_JEV_API_KEY` -> TypeSafe Jev API.
     2. Explicit `provider: gemini_decision` or `auto` with `GEMINI_API_KEY` / `GOOGLE_API_KEY` -> Google Gemini Decision API (`gemini-decision-2`).
     3. **Default Zero-Key fallback**: `AgyDecisionEvaluator` (`agy_decision`) invoking lightweight `agy --sandbox --model gemini-helium-low --json-schema <schema>` under `ao` host credentials.
   - Evaluates route expressions (`internal/gate/expr.go`) against `answers.<id>`, logs decisions to `decision_gate_logs`, and triages eligible Pod questions against `SHARED_CONTEXT` / `ao-pod-contract.md` / parent transcript (requiring `confidence >= 0.85` and non-empty `evidence_quote`).

3. **System 2 (`executeDAG`, `supervisor`, `review_loop`, `PMCurator`)** — High-level planning, delegation, and context curation:
   - **Native DAG Engine (`internal/runtime/engine.go`)**: Evaluates optional `stage.when` conditions (`vars`, `room`, `artifacts`), executes topological dependencies, backward loop jumps (with `max_loops` cap defaulting to `5`, up to `MaxAllowedLoops = 25`, resetting `[targetIdx..curIdx]`), forward skips, `watch` loop iterations (`mode: loop`), and nested `loop_group` stages.
   - **Bounded `supervisor` (`internal/runtime/supervisor.go`)**: Optionally runs System 1 `intake_triage`, drains queued Live Steers on every turn, consults `ResolveSystem2Completer` (Direct API Turbo if configured, otherwise zero-key `gemini-helium-low`) for structured JSON actions (`delegate | run_gate | synthesize`), enforces `max_turns` / `max_delegations` / `max_parallel_workers`, and dispatches bounded worker Pods concurrently.
   - **`@pm` Context Curator (`internal/runtime/pm_curator.go`)**: Maintains versioned `room_shared_contexts` snapshots and broadcasts `shared_context.updated` over SSE. Produces both full `rendered_md` and bias-stripped `neutral_md` (omitting `Progress Timeline` and `Next Handoff`) for isolated Cross-Model Reviewer Pods.

---

## 3. Bounded Agy Execution Pods & Compiler

`internal/agy/compiler.go` compiles each stage's `PodTicket` before launching `agy`:

| Pod Mode | Workspace Option | Generated Runtime Artifacts (Git-Excluded) | Execution Mechanism |
| :--- | :--- | :--- | :--- |
| `single` | `inherit` | `.agents/rules/ao-pod-contract.md` | Single bounded `agy` invocation with injected role persona and contract. |
| `subagent` | `inherit` / `share` | `.agents/rules/ao-pod-contract.md` + compiled `.agents/agents/<worker>/agent.md` | Coordinator delegates via `invoke_subagent` to compiled roles. |
| `workflow` | `share` (default) | `.ao/workflows/<stage>.py` (embeds verbatim `POD_CONTRACT`, `RESULT_SCHEMA`, `parallel(tasks, ...)` / `agent(...)` with `type_name` `research`/`self` and mapped tier `pro`/`flash`/`flash_lite`) | Coordinator executes bounded Python orchestration via `run_workflow`. |
| `swarm` | `branch` (default) or `share` | `.ao/swarm_brief.md` (embeds verbatim `POD_CONTRACT` + model pinning rules since swarm workers do not auto-load `.agents/rules/`) | Lead/coordinator spawns isolated workers via `swarm(action="add", ...)`. |
| `boost` | `inherit` | `.agents/rules/ao-pod-contract.md` + `/boost <goal>` leading prompt | Triggers Antigravity `/boost` iterative implement -> challenge -> verify rounds inside Pod worktree. |
| `teamwork` | `inherit` | `.agents/rules/ao-pod-contract.md` + `/teamwork <goal>` leading prompt (`integrity_mode` + pinned `WorkDir` + skip Phase 1 interview) | Triggers autonomous `/teamwork` pinned to Pod worktree with `--settings '{"artifactReviewPolicy":"always-proceed"}'`. |

### Verified `agy` CLI Protocol Choices (`DEC-05`, `DEC-13`, `DEC-18`, `DEC-19`, `DEC-23`)

`internal/agy/runner.go` (`buildAgyArgs`, `buildAgySettingsJSON`) handles real `agy` CLI constraints automatically:
- **Per-Session Dual-Model Orchestrator (`--settings`)**: When `role.orchestrator` is enabled (`planner` / `executor`), sets `--model gemini-pro-orchestrator-neon` (or `gemini-pro-orchestrator`) and injects `--settings '{"orchestrator":{"planner":"...","executor":"..."}}'` without mutating `~/.gemini/antigravity-cli/settings.json`.
- **Teamwork Non-Interactive Review Policy**: For `mode: teamwork`, merges `"artifactReviewPolicy": "always-proceed"` into `--settings` JSON and keeps `WorkDir` pinned inside `ao`'s worktree.
- **Live Stdin Steering**: When `EnableStdinSteer` is enabled (non-JSON-schema interactive Pods), passes `--input-format stream-json --output-format stream-json` and delivers prompts/live steers as `{"event":"user","message":{"content":"..."}}` NDJSON lines.
- **No Interactive Plan Stalls**: Read-only Pods pass `--sandbox --dangerously-skip-permissions` (with `commandExecutionPolicy: sandbox` in compiled `agent.md`) instead of `--mode plan`, preventing interactive confirmation hangs.
- **Shared Server & Model Compatibility**: Passes `--server` only when `model` is empty and `ProbeAgySharedServer` (`agy server status`, cached 15s) reports an active shared server.
- **Tiered Model Suffix & Orchestrator `--effort` Guard**: Automatically omits `--effort` whenever `model` already ends in `-none`, `-low`, `-medium`, `-high`, `-xhigh`, or `-max`, **or** when an Orchestrator model is active (`IsOrchestratorModel`).
- **Host vs Project Role Injection**: Passes `--agent <name>` only if `~/.gemini/config/agents/<name>/agent.md` exists on the host; project-local roles receive full Role Label, Archetype, Skills, and `SOUL` directly in `EffectivePromptMD`.

---

## 4. Workspace Isolation & Git Hygiene

`internal/agy/workspace.go` supports three room workspace modes:
- **`git_worktree`**: Creates an isolated branch `feat/<room-id>` and worktree under `.worktrees/` (falling back to an isolated clone in `data/worktrees/` if parent `.git/worktrees/` cannot be written), keeping `main` clean until explicit HITL or Batch Wave merge (`MergeWorktree` / serialized per-repo `MergeAndFinalize` using `WithRepoLock`, clean `git merge --abort` -> `*MergeConflictError`, post-merge queue sync callback under lock, and `RemoveWorktree`).
- **`project_dir`**: Executes directly in `room.RepoPath` under System 0 Scope Guard rollback protection.
- **`scratch_ro`**: Provisions an isolated directory under `data/workspaces/<roomId>/<attemptId>/` with materialized evidence files (`.ao/runtime/evidence/`) when no target git repository is needed.

For git repositories, `EnsureGitInfoExclude` appends runtime artifact patterns (`.agents/rules/ao-pod-contract.md`, `.ao/workflows/`, `.ao/swarm_brief.md`, `.ao/runtime/`, `.ao/secrets.env`, plus dynamically synthesized `.agents/agents/<role>/` and mirrored `.agents/skills/<skill>/`) into `.git/info/exclude` so ephemeral Pod files never pollute `git diff` or commits. Under `gitMode: commit`, `.ao/secrets.env` is also added to `.gitignore`. Under `gitMode: local_excluded`, `CompilePod` mirrors `.agents/hooks.json` and `.ao/hooks.yaml` from the main repo into linked worktrees so project hooks continue to run inside every Pod.

---

## 5. Dual Observability & Recursive Transcript Tailing

`PodRunner` captures live observability from two synchronized channels:
1. **Stdout `stream-json` Parser (`internal/agy/parser.go`)**: Parses `agy` NDJSON stdout events in real time, tracking conversation ID, model name, TTFT, token/cost usage, turns, and streaming text deltas (`attempt.delta` SSE events to `LiveStdoutBox`).
2. **Recursive `TranscriptTailer` (`internal/agy/transcript.go`)**: Watches `~/.gemini/antigravity-cli/brain/<convId>/.system_generated/logs/transcript.jsonl` every `300ms` (including newly discovered child subagent and swarm conversation IDs) to feed live token usage into `BudgetTracker` and track child conversation IDs (`child_conv_ids_json`).

---

## 6. Durable SQLite WAL Schema & Unified Telemetry

### SQLite WAL Authority (`internal/store/migrations.go`)

`ao` opens SQLite with `journal_mode = WAL`, `foreign_keys = ON`, and `busy_timeout = 5000` across **20 core tables** and **1 analytics view** (with idempotent `ensureColumn` upgrades in `internal/store/sqlite.go` for existing databases):

- **Workflow & Execution**: `actors`, `rooms`, `evidence_items`, `runs` (with `resume_cursor_json` including `watchStageId`), `stage_executions`, `execution_attempts`, `pod_tickets` (including `orchestrator_json` and `teamwork_integrity`), `batch_runs`, `batch_items`
- **Governance, Watch & HITL Audit**: `guardrail_reports`, `watch_cursors`, `hitl_checkpoints`, `hitl_resolutions`, `decision_gate_logs`, `debate_findings`, `hitl_decisions`
- **Collaboration & Telemetry**: `room_messages`, `artifacts` (versioned per `(room_id, artifact_key, version)`), `room_shared_contexts`, `trace_spans`
- **Cross-Model ROI View**: `v_model_friction_roi` aggregates `total_findings`, `accepted_critical_count`, `friction_rejected_count`, `friction_rate`, `reviewer_cost_usd`, and `accepted_critical_per_usd` per `(reviewer_model, author_model)`.

On `ao serve` startup, `MarkStaleRunsInterrupted` and `MarkStaleBatchesInterrupted` mark any leftover `RUNNING` runs or active batches as `INTERRUPTED` so they can be resumed cleanly from `ResumeCursor` or `ao batch resume`.

### Telemetry, Redaction & Bottleneck Analysis (`internal/telemetry/`)

- **Redaction (`redact.go`)**: Scrubs configured secret keys plus common token patterns (`sk-...`, `AIza...`, Bearer tokens) before persisting `data/traces/<runId>.jsonl` payloads or serving trace endpoints.
- **0-Token Bottleneck & Playbook Efficiency Analyzer (`analyzer.go`, `playbook_analyzer.go`)**: Computes `TraceKPIs` (`wallTimeMs`, `parallelSpeedup`, `avgTtftMs`, `cacheHitRate`, `totalCostUsd`, `guardrailBlockCount`, `system0GateCount`, `bypassedLlmCalls`, `system1FastHops`), flags `GUARDRAIL_BLOCK`, `POD_RETRY_WASTE`, `SLOW_CRITICAL_POD`, and `SYSTEM01_SAVINGS`, and synthesizes cross-run `PlaybookEfficiencyReport` benchmarks (`Tokens/task (k)`, per-role breakdown, optimization hints).
- **Exports & OTLP**: Supports Chrome Trace JSON (`GET .../trace/export?format=chrome`) and optional OTLP/HTTP span mirroring (`AO_OTLP_ENDPOINT`).
