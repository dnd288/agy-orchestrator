# Architecture Guide

This document explains how **Agy Orchestrator (`ao`)** is organized internally, how the **Go System 0-1-2 Control Plane** supervises **Bounded Agy Execution Pods**, how dual observability and live steering work, and how state and telemetry persist in SQLite WAL.

![Agy Orchestrator System Architecture](./assets/ao-architecture.svg)

*High-level control plane topology: `ao-builder` / `agy` clients talk to MCP (`/mcp` or stdio) while the embedded React 19 Web UI connects via REST and SSE on `:3095`. Go System 0-1-2 supervises bounded `agy` Pods inside isolated worktrees or workspaces backed by SQLite WAL.*

---

## 1. Repository & Package Layout

`ao` compiles into one self-contained Go binary (`./ao`) with an embedded React 19 + `@xyflow/react` SPA (`web/embed.go`), embedded Core Kit (`internal/catalog/embed.go`), and pure-Go SQLite (`modernc.org/sqlite`, zero CGO).

```text
agy-orchestrator/
├── cmd/ao/                      # CLI entrypoints: serve, setup, mcp, validate, import-workmesh, run, trace, doctor
├── internal/
│   ├── agy/                     # PodCompiler, PodRunner, StreamParser, TranscriptTailer, WorkspaceManager
│   ├── catalog/                 # Embedded Core Kit (ao-builder agent, 6 archetypes, 8 skills, 2 starter playbooks)
│   ├── config/                  # Env/secrets loader, agy CLI & model probes, Tailscale IP detection, HealthReport
│   ├── debate/                  # Unified artifact diffing & DebateFinding filtering/formatting
│   ├── domain/                  # Core entities: Room, Run, PodTicket, GuardrailReport, HITLCheckpoint, TraceSpan
│   ├── export/                  # Markdown and standalone HTML View Report exporters
│   ├── gate/                    # System 0 CommandRunner, System 1 (Jev / Gemini / agy_decision), System 2 completer
│   ├── guardrail/               # 4-Layer Guardrails: scope.go, permission.go, budget.go, verify.go
│   ├── mcp/                     # 32-tool MCP server (Streamable HTTP POST /mcp + stdio JSON-RPC 2.0) + resources
│   ├── playbook/                # ao/v1 YAML parser, validator, cycle detector, catalog overlay loader, Workmesh importer
│   ├── runtime/                 # DAG engine, executePodStage, executeSupervisorStage, Hybrid HITL, @pm curator
│   ├── server/                  # net/http REST server, 16-event SSEHub, hot-reload runtime, SPA fallback
│   ├── setup/                   # Non-destructive ~/.gemini & ~/.ao host installer (`ao setup`)
│   ├── store/                   # SQLite WAL migrations (16 tables + v_model_friction_roi), repositories, trace spans
│   └── telemetry/               # Tracer (SQLite + 0600 JSONL + SSE + OTLP), secret redactor, 0-token bottleneck analyzer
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

- **System 0 = Deterministic Physics (`0` tokens)**: Hard invariants that never depend on an LLM remembering instructions—file scope diffs & automatic rollbacks, `--sandbox` permission isolation, destructive command blocking, PGID budget kills, and independent `HEAD` verification.
- **System 1 = Fast Probabilistic Reflexes**: Low-latency, structured `noul`/`choice`/`score` routing (`decision_gate` and `supervisor` `intake_triage`) that directs simple tasks or routine retries without burning expensive frontier turns.
- **System 2 = Bounded Deliberate Reasoning & Neutral Audit**: High-capability `agy` execution (`single`, `subagent`, `workflow`, `swarm`) plus `@pm` Context Curation and Cross-Model `review_loop` critics operating on bias-stripped `neutral_md` before Hybrid HITL approval.

By wrapping `agy`'s native orchestration primitives rather than re-implementing an agent loop from scratch, `ao` delivers deterministic safety, lower token waste, and durable SQLite WAL auditability without sacrificing native `agy` speed or skills.

### Tier Breakdown

1. **System 0 (`guardrail` + `command_gate`)** — Deterministic, `0`-LLM-token enforcement implemented in `internal/guardrail/` and `internal/gate/command.go`:
   - Captures pre-Pod git snapshots (`HEAD` + dirty baseline), applies sandbox/permission flags, tracks live turns/subagents/tokens/USD with process-group kill (`Setpgid: true` + `SIGKILL`), enforces post-Pod uncommitted and `HEAD` path scopes with automatic rollback, and runs `verify_commands` independently on `HEAD`.
   - Blocks destructive shell commands (`git push --force`, `git push -f`, `rm -rf /`, `git reset --hard`) via `playbook.IsDestructiveCommand`.
   - Standalone `command_gate` stages execute shell commands in the active workspace with `on_pass` and `on_fail` DAG jumps.

2. **System 1 (`decision_gate` + `supervisor` Intake Triage)** — Fast structured classification (`noul`, `choice`, `score`) via `gate.ResolveDecisionEvaluator`:
   - **Priority order**:
     1. Explicit `provider: jev` or `auto` with `TYPESAFE_JEV_API_KEY` -> TypeSafe Jev API.
     2. Explicit `provider: gemini_decision` or `auto` with `GEMINI_API_KEY` / `GOOGLE_API_KEY` -> Google Gemini Decision API (`gemini-decision-2`).
     3. **Default Zero-Key fallback**: `AgyDecisionEvaluator` (`agy_decision`) invoking lightweight `agy --sandbox --model gemini-4-hydrogen-low --json-schema <schema>` under `ao` host credentials.
   - Evaluates route expressions (`internal/gate/expr.go`) against `answers.<id>` and logs every decision to `decision_gate_logs`.

3. **System 2 (`executeDAG`, `supervisor`, `review_loop`, `PMCurator`)** — High-level planning, delegation, and context curation:
   - **Native DAG Engine (`internal/runtime/engine.go`)**: Executes topological dependencies, backward loop jumps (with `max_loops` cap defaulting to `5`, up to `MaxAllowedLoops = 25`, resetting the full `[targetIdx..curIdx]` stage range cleanly), forward jumps (marking skipped intermediate stages), and nested `loop_group` stages.
   - **Bounded `supervisor` (`internal/runtime/supervisor.go`)**: Optionally runs System 1 `intake_triage`, drains queued Live Steers on every turn, consults `ResolveSystem2Completer` (Direct API Turbo if configured, otherwise zero-key `gemini-4-hydrogen-low`) for structured JSON actions (`delegate | run_gate | synthesize`), enforces `max_turns` / `max_delegations` / `max_parallel_workers`, and dispatches bounded worker Pods concurrently.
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

### Verified `agy` CLI Protocol Choices (`DEC-05`, `DEC-13`, `DEC-18`, `DEC-19`)

`internal/agy/runner.go` (`buildAgyArgs`) handles real `agy` CLI constraints automatically:
- **Live Stdin Steering**: When `EnableStdinSteer` is enabled (non-JSON-schema interactive Pods), passes `--input-format stream-json --output-format stream-json` and delivers prompts/live steers as `{"event":"user","message":{"content":"..."}}` NDJSON lines.
- **No Interactive Plan Stalls**: Read-only Pods pass `--sandbox --dangerously-skip-permissions` (with `commandExecutionPolicy: sandbox` in compiled `agent.md`) instead of `--mode plan`, preventing interactive confirmation hangs.
- **Shared Server & Model Compatibility**: Passes `--server` only when `model` is empty and `ProbeAgySharedServer` (`agy server status`, cached 15s) reports an active shared server.
- **Tiered Model Suffix Handling**: Automatically omits `--effort` whenever `model` already ends in `-none`, `-low`, `-medium`, `-high`, `-xhigh`, or `-max`.
- **Host vs Project Role Injection**: Passes `--agent <name>` only if `~/.gemini/config/agents/<name>/agent.md` exists on the host; project-local roles receive full Role Label, Archetype, Skills, and `SOUL` directly in `EffectivePromptMD`.

---

## 4. Workspace Isolation & Git Hygiene

`internal/agy/workspace.go` supports three room workspace modes:
- **`git_worktree`**: Creates an isolated branch `feat/<room-id>` and worktree under `.worktrees/` (falling back to an isolated clone in `data/worktrees/` if parent `.git/worktrees/` cannot be written), keeping `main` clean until explicit HITL merge (`MergeWorktree`).
- **`project_dir`**: Executes directly in `room.RepoPath` under System 0 Scope Guard rollback protection.
- **`scratch_ro`**: Provisions an isolated directory under `data/workspaces/<roomId>/<attemptId>/` with materialized evidence files (`.ao/runtime/evidence/`) when no target git repository is needed.

For git repositories, `EnsureGitInfoExclude` appends runtime artifact patterns (`.agents/rules/ao-pod-contract.md`, `.ao/workflows/`, `.ao/swarm_brief.md`, `.ao/runtime/`, plus dynamically synthesized `.agents/agents/<role>/` and mirrored `.agents/skills/<skill>/`) into `.git/info/exclude` so ephemeral Pod files never pollute `git diff` or commits.

---

## 5. Dual Observability & Recursive Transcript Tailing

`PodRunner` captures live observability from two synchronized channels:
1. **Stdout `stream-json` Parser (`internal/agy/parser.go`)**: Parses `agy` NDJSON stdout events in real time, tracking conversation ID, model name, TTFT, token/cost usage, turns, and streaming text deltas (`attempt.delta` SSE events to `LiveStdoutBox`).
2. **Recursive `TranscriptTailer` (`internal/agy/transcript.go`)**: Watches `~/.gemini/antigravity-cli/brain/<convId>/.system_generated/logs/transcript.jsonl` every `300ms` (including newly discovered child subagent and swarm conversation IDs) to feed live token usage into `BudgetTracker` and track child conversation IDs (`child_conv_ids_json`).

---

## 6. Durable SQLite WAL Schema & Unified Telemetry

### SQLite WAL Authority (`internal/store/migrations.go`)

`ao` opens SQLite with `journal_mode = WAL`, `foreign_keys = ON`, and `busy_timeout = 5000` across **16 core tables** and **1 analytics view**:

- **Workflow & Execution**: `actors`, `rooms`, `evidence_items`, `runs` (with `resume_cursor_json`), `stage_executions`, `execution_attempts`, `pod_tickets`
- **Governance & Audit**: `guardrail_reports`, `hitl_checkpoints`, `decision_gate_logs`, `debate_findings`, `hitl_decisions`
- **Collaboration & Telemetry**: `room_messages`, `artifacts` (versioned per `(room_id, artifact_key, version)`), `room_shared_contexts`, `trace_spans`
- **Cross-Model ROI View**: `v_model_friction_roi` aggregates `total_findings`, `accepted_critical_count`, `friction_rejected_count`, `friction_rate`, `reviewer_cost_usd`, and `accepted_critical_per_usd` per `(reviewer_model, author_model)`.

On `ao serve` startup, `MarkStaleRunsInterrupted` marks any leftover `RUNNING` runs as `INTERRUPTED` so they can be resumed cleanly from `ResumeCursor`.

### Telemetry, Redaction & Bottleneck Analysis (`internal/telemetry/`)

- **Redaction (`redact.go`)**: Scrubs configured secret keys plus common token patterns (`sk-...`, `AIza...`, Bearer tokens) before persisting `data/traces/<runId>.jsonl` payloads or serving trace endpoints.
- **0-Token Bottleneck Analyzer (`analyzer.go`)**: Computes `TraceKPIs` (`wallTimeMs`, `parallelSpeedup`, `avgTtftMs`, `cacheHitRate`, `totalCostUsd`, `guardrailBlockCount`, `system0GateCount`, `system1FastHops`) and flags `GUARDRAIL_BLOCK`, `POD_RETRY_WASTE`, `SLOW_CRITICAL_POD`, and `SYSTEM01_SAVINGS`.
- **Exports & OTLP**: Supports Chrome Trace JSON (`GET .../trace/export?format=chrome`) and optional OTLP/HTTP span mirroring (`AO_OTLP_ENDPOINT`).
