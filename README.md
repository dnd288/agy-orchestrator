<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./docs/assets/ao-logo-on-dark.svg" />
  <source media="(prefers-color-scheme: light)" srcset="./docs/assets/ao-logo-on-light.svg" />
  <img alt="Agy Orchestrator (ao)" src="./docs/assets/ao-logo-on-dark.svg" width="132" />
</picture>

# Agy Orchestrator (`ao`)

> **Go System 0-1-2 Control Plane supervising bounded Antigravity (`agy`) Execution Pods — zero API keys required.**

[![Go Version](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Web UI](https://img.shields.io/badge/Web_UI-React_19_%2B_React_Flow-61DAFB?logo=react&logoColor=black)](./web)
[![SQLite WAL](https://img.shields.io/badge/Storage-SQLite_WAL_%280_CGO%29-003B57?logo=sqlite&logoColor=white)](./internal/store)
[![MCP Server](https://img.shields.io/badge/MCP-4_Tools_Code_Mode_%28HTTP_%2B_Stdio%29-7C3AED)](./docs/MCP_AND_API.md)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](./LICENSE)

**Agy Orchestrator (`ao`)** is a single-binary control plane built specifically for **Antigravity (`agy`)** multi-agent workflows. Instead of letting autonomous agent loops drift out of scope, burn unbounded budgets, or self-grade their own edits, `ao` places a deterministic **Go System 0-1-2 Control Plane** above bounded **Agy Execution Pods** (`single` | `subagent` | `workflow` | `swarm` | `boost` | `teamwork`).

---

## The System 0-1-2 Philosophy

Raw autonomous agent loops fail predictably when probabilistic reasoning is mixed with deterministic governance: an agent trusted to check its own scope, judge its own tests, and pace its own retries will eventually drift out of bounds, rationalize failing checks, or burn frontier tokens on routine control flow.

`ao` separates multi-agent orchestration into **three distinct cognitive tiers**, inspired by Kahneman's System 1 / System 2 model extended with a deterministic **System 0**:

| Tier | Nature | Core Principle | What Runs Here in `ao` |
| :--- | :--- | :--- | :--- |
| **System 0** | **Deterministic Physics (`0` tokens)** | *Never spend LLM tokens—or rely on prompt compliance—for invariants that code can prove and enforce.* | 4-Layer Hard Guardrails (**Scope Guard** diff & rollback across uncommitted + `HEAD` commits, **Permission Isolation** `--sandbox` & destructive/read-only watch allowlists, **Budget Tracker** with PGID `SIGKILL`, **Zero-Trust Verify** on `HEAD`), **Batch Wave Orchestrator** (`batch_runs`/`batch_items`, topological dependency waves, path-overlap guard, serialized auto-merge), **`watch` (0-token event polling)** with SHA-256 deduplication in `watch_cursors`, HITL **Hard Escalation Rules**, multi-step Guarded Chain `ao_run_gate`, and standalone `command_gate` checks. |
| **System 1** | **Fast Structured Triage (Reflexes)** | *Don't wake a frontier reasoning loop just to classify pass/fail, answer obvious parent-context questions, or route a routine retry.* | `decision_gate`, `supervisor` `intake_triage`, and **3-Tier Auto-Answer HITL Context Triage** (`--json-schema` + strict `confidence >= 0.85` & verbatim `evidence_quote`), powered by zero-key `agy_decision` (`gemini-helium-low`) or optional Turbo APIs (`TYPESAFE_JEV_API_KEY`, `GEMINI_API_KEY`). |
| **System 2** | **Deliberate Reasoning & Audit (Bounded Frontier Compute)** | *Reserve frontier models for planning & review inside tight sandboxes, pair fast executors via Antigravity Orchestrator, never self-grade, and gate irreversible actions behind human consent.* | Go DAG Engine, `supervisor`, `@pm` Context Curator (`SHARED_CONTEXT` + bias-stripped `neutral_md`), Dual-Model **Orchestrator Roles** (`Planner + Executor` via per-session `--settings`), Bounded Agy Pods (`single` \| `subagent` \| `workflow` \| `swarm` \| `boost` \| `teamwork`), isolated Cross-Model Reviewers, and Hybrid HITL (`agy --resume`). |

Instead of re-implementing yet another coding harness from scratch, `ao` **supervises `agy`'s native strengths** (`Orchestrator` planner/executor pairs, `/boost`, `/teamwork`, `subagent`, `run_workflow`, `swarm`, and `agy --resume`) from an external Go control plane that the Pods cannot bypass or edit.

---

## Orchestrator Advantages (Why `ao`?)

| Dimension | Unmanaged Loops / Prompt-Only Orchestrators | Agy Orchestrator (`ao`) Control Plane |
| :--- | :--- | :--- |
| **Scope & Safety** | Relies on *"please only edit src/"* system prompts; agents still touch `.env` or unrelated modules. | **System 0 Scope Guard** inspects both uncommitted files and `HEAD` commits after exit and **automatically rolls back** violations. |
| **Verification** | Self-reported *"all tests pass"* summaries without re-execution. | **Zero-Trust Verify** independently runs `verify_commands` on `HEAD` and checks clean git state before accepting stage success. |
| **Token Economics** | Expensive frontier reasoning models run polling loops, minor Q&A, test triage, and status summaries. | **System 0** runs `command_gate` & `watch` polling at `0` tokens; **System 1** triages routes & routine HITL questions via `gemini-helium-low`; **Dual-Model Orchestrator** pairs Neon planners with fast **Gemini Helium** executors. |
| **Review Objectivity** | Same model/context self-reviews its own reasoning trace (sycophancy & blind spots). | **Cross-Model `review_loop`** swaps model families (e.g. Gemini builder -> Claude reviewer) inside an isolated read-only Pod fed with `@pm`'s sanitized `neutral_md`. |
| **Long-Running HITL** | MCP tool calls time out after ~60s while waiting for human review, or interrupt agents on trivial questions already settled in `SHARED_CONTEXT`. | **3-Tier Auto-Answer + Hybrid HITL** blocks sensitive questions in System 0, auto-answers grounded low/medium questions via System 1 (audited in Web UI & overridable via API), or waits `<=55s` inline -> wakes `agy --resume <conversationId>`. |
| **Native `agy` Power** | Generic wrappers strip away native Orchestrator pairs, `/boost`, `/teamwork`, workflows, and swarms. | **Pod Compiler & Runner** emit per-session `--settings` (`orchestrator.planner/executor`, `artifactReviewPolicy`), `/boost` & `/teamwork` worktree constraints, `.ao/workflows/*.py`, `.ao/swarm_brief.md`, and `ao-pod-contract.md`. |
| **Observability & Recovery** | Ephemeral terminal logs lost on crash or Ctrl+C. | Dual `stream-json` + recursive `transcript.jsonl` tailing, SQLite WAL crash-resumable `ResumeCursor`, `TraceInspector` bottleneck analyzer, and live `stdin` NDJSON steering. |
| **Onboarding Friction** | Requires configuring multiple provider API keys before running anything. | **Zero-Key First**: works immediately via your logged-in `agy` CLI; Direct API Turbo keys remain completely optional. |

### Key Architectural Highlights

- **Zero-Key First, Optional Turbo**: Works out of the box using your authenticated `agy` CLI (`~/.gemini/antigravity-cli/`). Adding `TYPESAFE_JEV_API_KEY`, `GEMINI_API_KEY`, `DEEPSEEK_API_KEY`, `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, or `OPENROUTER_API_KEY` automatically upgrades System 1/2 gates and orchestration to direct streaming APIs.
- **Unified `ao-builder` + Project-Native Placement**: `ao setup` installs one front-door `ao-builder` agent and 8 skills cleanly without clobbering existing MCP configs (`~/.gemini/config/mcp_config.json`). Project definitions live cleanly in `<repo>/.ao/playbook.yaml` and `<repo>/.agents/`, while runtime scripts stay hidden via `.git/info/exclude`.
- **Single Self-Contained Binary**: Bundles the Go HTTP/SSE/MCP server, pure-Go SQLite WAL (`modernc.org/sqlite`), embedded kit catalog, and Quiet Graphite React 19 + `@xyflow/react` Web Workbench into `./ao`.

---

## System Architecture

![Agy Orchestrator System Architecture](./docs/assets/ao-architecture.svg)

- *`agy` sessions and `ao-builder` connect over MCP (`/mcp` or `ao mcp`); the embedded Quiet Obsidian React 19 Workbench connects over REST + SSE (`:3095`). The Go System 0-1-2 engine enforces 4-layer guardrails & 0-token `watch` gates around bounded `single`/`subagent`/`workflow`/`swarm`/`boost`/`teamwork` Pods, persists state and redacted traces in SQLite WAL, and handles Auto-Answer + Hybrid HITL.*

See [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md) for deep architectural internals, the 3-tier DAG pipeline diagram, SQLite schema, and telemetry design.

---

## Complete Installation & Setup Guide

### Prerequisites

- **Go `1.26+`**
- **Bun** (to build the React 19 frontend embedded via `//go:embed all:dist`)
- **Git `>= 2.25`** (recommended for isolated `git_worktree` rooms)
- **Antigravity CLI (`agy`)** installed and logged in (`agy login`)
- Optional: `python3` (for `run_workflow` script execution inside workflow Pods), `gh` (GitHub CLI), and optional Direct API keys (`GEMINI_API_KEY`, `DEEPSEEK_API_KEY`, etc.)

### Step 1: Clone & Build the Single Binary

```bash
git clone https://github.com/dnd288/agy-orchestrator.git
cd agy-orchestrator
make build
```

Or build manually without `make`:

```bash
cd web && bun install --frozen-lockfile && bun run build && cd ..
go build -o ao ./cmd/ao
```

This compiles `web/dist` and embeds the entire UI + starter kit into `./ao`.

### Step 2: Configure Antigravity Host Integration (`ao setup`)

Preview what `ao setup` will install without modifying any files:

```bash
./ao setup --dry-run --port 3095
```

Apply the setup:

```bash
./ao setup --yes --port 3095
```

Use `--transport stdio` if you prefer `ao mcp` stdio transport instead of Streamable HTTP (`http://127.0.0.1:3095/mcp`).

**What `ao setup` installs (non-destructively):**
- Safely merges **only** `mcpServers.ao` into `~/.gemini/config/mcp_config.json`, strictly preserving every other MCP entry (such as `workmesh`, `agy-fast`, `context7`, etc.).
- Installs the front-door agent at `~/.gemini/config/agents/ao-builder/agent.md`.
- Installs all **8** embedded skills (3 meta + 5 core) into both `~/.gemini/config/skills/<name>/SKILL.md` and `~/.ao/skills/<category>/<name>/SKILL.md`.
- Seeds the **6** Pod Archetypes into `~/.ao/archetypes/` and the **3** starter playbooks into `~/.ao/playbooks/` (only if absent, preserving custom edits).

### Step 3: Verify Host Readiness (`ao doctor`)

```bash
./ao doctor
```

Example check breakdown:
- **DB Writable**: confirms `data/ao.db` can be opened and written.
- **Playbooks Loaded**: reports catalog playbooks discovered from embedded kit, `~/.ao/playbooks`, and current working directory.
- **System 1 / System 2 Backends**: shows `zero-key:agy_decision` / `zero-key:agy_light` or active `turbo:*` API backends.
- **Agy Ready / ao-builder / MCP Configured**: verifies `agy` binary + credentials (`~/.gemini/antigravity-cli/antigravity-oauth-token` or `credentials.json` or `ANTIGRAVITY_API_KEY`), `ao-builder` installation, and `~/.gemini/config/mcp_config.json`.
- **Tool Checks**: checks `git` (required), `agy` (required), `python3` (optional), and `gh` (optional).

### Step 4: Start the Control Plane Server (`ao serve`)

```bash
./ao serve --port 3095
```

Optional network flags:
- `--bind 127.0.0.1` (default loopback bind)
- `--tailscale` (automatically detects `tailscale0` / `tailscale ip -4` and adds an explicit Tailscale IPv4 listener alongside loopback)

Endpoints once running:
- **Web Workbench**: `http://127.0.0.1:3095`
- **Streamable HTTP MCP**: `http://127.0.0.1:3095/mcp`

---

## Complete Usage Guide

### Workflow 1: Interactive Project Onboarding with `ao-builder`

Inside any project repository, launch Antigravity with the `ao-builder` agent:

```bash
cd /path/to/your-project
agy --agent ao-builder
```

What happens step by step:
1. **Silent Discovery (`ao-interview`)**: `ao-builder` runs a single `ao_execute(scope="read")` scan calling `ao.inspectProject` (including `capabilities`: installed CLIs + auth status, MCP server names, repo CI signals, existing hooks/queues, and secret/env key names only), `ao.listModels` (including `hostOrchestratorDefaults` and planner/executor capability flags), `ao.listArchetypes`, `ao.listSkills`, and `ao.listPlaybooks`, and consults `ao_search(query="playbook_schema")` (or `ao://schema/playbook`) to understand your stack and suggested test commands.
2. **One-Question Interview**: Instead of asking for raw YAML, `ao-builder` asks concise outcome questions one at a time (goal, external tools & missing CLI/MCP setup, writable scope, `gitMode`: `commit` vs `local_excluded`, fast hook checks vs heavy verify commands, Pod execution style including `/boost` & `/teamwork`, Single vs Dual-Model Orchestrator defaulting small/fast tasks & executors to **Gemini Helium**, and HITL checkpoints).
3. **2-Topology Proposal**: `ao-builder` compares **Option A (Lean Controlled Flow)** vs **Option B (2-End Audited Cross-Model Factory / Swarm / Boost)** with a Mermaid flow and Role/Pod Mode/Model (or `Planner -> Executor`)/Guardrail table.
4. **Atomic Project Deployment (`ao_execute(scope="studio")` -> `ao.setupProject`)**: Once you confirm, `ao-builder` writes:
   - `<repo>/.ao/playbooks/<id>.yaml` — System 0-1-2 stages & 4-layer guardrails
   - `<repo>/.ao/hooks.yaml` + `<repo>/.agents/hooks.json` — dual-mode project lifecycle hooks (`ao hook pre-tool|post-tool|stop`)
   - `<repo>/.ao/secrets.env` — optional mode-`0600` always-gitignored secret template (injected only into roles declaring `env_vars`)
   - `<repo>/.agents/agents/<role>/agent.md` — static project role definitions
   - `<repo>/.agents/skills/<name>/SKILL.md` — project-specific & `<tool>-ops` skills for discovered CLIs/MCPs
   - `.git/info/exclude` (plus `.gitignore` entry for `.ao/secrets.env` under `commit` mode) — keeps runtime files hidden (and under `local_excluded`, hides `.ao/` + `.agents/` too while mirroring hooks into linked worktrees)
5. **Work Queues, Launch & Optimize (`ao-operate`)**: For multi-ticket work (PRD, GitHub, Jira, Confluence, Azure DevOps), `ao-builder` writes a Universal Work Queue to `<repo>/.ao/queues/<name>.json` via `ao.writeQueue` for confirmation and runs `ao.startBatch` (supporting `git_worktree`, non-git `project_dir`, and `scratch_ro`); for single tasks it calls `ao.createRoom` + `ao.startRun` directly. It shares `http://127.0.0.1:3095` and inspects finished runs with `ao.analyzeRun`, `ao.getRunTrace`, and `ao.analyzePlaybook`.

---

### Workflow 2: Read-Only Web UI Monitoring Workbench (`http://127.0.0.1:3095`)

Open `http://127.0.0.1:3095` (or your `tailscale serve` HTTPS URL on `:3096`) to monitor runs, traces, and reports without exposing write controls in the browser. All room creation, interviewing, DAG start/cancel, live steering, HITL decisions, playbook edits, and key management happen via `agy` CLI, `ao` MCP, or direct REST calls:

1. **Top Bar & Shell (`Rooms` | `Batches` | `Playbooks` | `Runtime`)**:
   - Displays the **`Monitor`** badge, live System 1 backend + loaded playbooks badge, real-time SSE sync across all **25 named events**, and a read-only **Runtime** modal (`SettingsModal`).
   - Protected by React `ErrorBoundary` wrappers at both root and room-panel levels.
2. **Batch Wave Monitor (`Batches` / `BatchWavesView`)**:
   - Read-only Wave 1..N matrix showing active/historical Batch Wave runs, item status pills (`PENDING`, `RUNNING`, `WAITING_HITL`, `MERGING`, `SUCCEEDED`, `MERGE_CONFLICT`, `FAILED`, `SKIPPED`), upstream `dependsOn` tags, clickable external `sourceUrl` ticket links (`sourceType`), short `mergeSha`, conflict paths, and one-click **Open Room** links.
3. **Playbooks Visualizer & Efficiency (`PlaybooksView`)**:
   - Browse loaded playbooks (`embedded`, `global`, `project`), switch the `@xyflow/react` canvas between **Workflow DAG** (including `WatchNode` cards and `Boost`/`Teamwork`/`Orch` badges) and **Role Topology** views, click any node to open the read-only inspector (`PlaybookInspectorSidebar`) with one-click **Copy `ao-builder` Edit Prompt**, or inspect the **Efficiency** tab (`PlaybookEfficiencyPanel`) for cross-run `Tokens/task (k)`, cache hit rate, waste tokens, per-role breakdown, bypassed LLM calls, and 0-token optimization hints.
4. **Rooms Monitor (`Rooms`)**:
   - **Room Rail (`RoomTree`)** on the left (and mobile slide-over drawer) lists rooms with live status indicators (`INTAKE`, `RUNNING`, `WAITING_HITL`, `APPROVED`, `MERGED`, `FAILED`) and `All | Active | HITL` filters.
   - **`DagStrip`** tracks stage-by-stage progress (`PENDING`, `RUNNING`, `WATCHING`, `SUCCEEDED`, `FAILED`).
   - **5 Room Tabs** (accessible on desktop, tablet, and 4-tab mobile bottom navigation):
     - **Feed**: Unified live timeline with **GFM Markdown** (`react-markdown` + `remark-gfm`), `WatchStatusCard`s (live poll countdown, `0 tokens`), `WorkerCard`s (Orchestrator `Planner → Executor` pair & `teamworkIntegrity` pills + expandable `LiveStdoutBox`), `GuardrailCard`s (Scope, Perm, Budget, Verify + in-flight **Hooks** pills, rolled-back paths, hook event log & verify stdout), `@pm` summaries, **`HitlAutoResolvedPanel`** (`Pending` & `Auto-Resolved` audit trail with confidence + `evidence_quote`), and read-only `HitlResumeBanner` (copyable `agy --resume <id>` command).
     - **Artifacts**: Unified viewer combining **Room Artifacts** (DB versions `v1`, `v2`, ..., inline HTML `View Report` via `goldmark` GFM / raw HTML passthrough, GFM Preview, and line-by-line Diff) and **Scoped Workspace Reports** (`docs/reports`, `.ao/reports`, `.ao/artifacts` — matching room reports sorted first, inline `<iframe>` for standalone HTML reports, GFM Markdown, formatted JSON/Text, and grouped **Screenshots** gallery).
     - **Debate**: Read-only Cross-Model `DebateFinding` cards (`HALLUCINATION`, `MUST_FIX`, `RISK`, `JUDGMENT_CALL`) with critiques and recorded verdicts.
     - **Trace**: Inspect run KPIs (`Wall Time`, `Speedup`, `Cache Hit`, `Tokens`, `Cost`, `Guardrail Blocks`, `Sys0 Gates`, `Bypassed LLM`, `Errors`), zero-token **Detected Bottlenecks**, and the **Span Waterfall**.
     - **Shared Context**: View `@pm`'s latest `SHARED_CONTEXT` snapshot alongside the sanitized `neutral_md` passed to isolated Reviewer Pods.
5. **Host Runtime & Status (`SettingsModal`)**:
   - Read-only diagnostics for `agy` readiness, copyable MCP URL, System 1/2 backends, host models & `hostOrchestratorDefaults`, and masked secret status (`SET` / `unset`).

See [docs/WEB_UI.md](./docs/WEB_UI.md) for full component details.

---

### Workflow 3: Headless CLI Operations

```bash
# Validate one or more ao/v1 playbooks
./ao validate ./internal/catalog/kit/playbooks/controlled-feature-factory.yaml
./ao validate /path/to/repo/.ao/playbook.yaml

# Convert a Workmesh YAML playbook to ao/v1 (stdout or --out file)
./ao import-workmesh --out /path/to/repo/.ao/playbook.yaml /path/to/workmesh-playbook.yaml

# Launch a governed run headless and wait for completion
./ao run \
  --playbook controlled-feature-factory \
  --title "Add rate limiter middleware" \
  --repo /path/to/your-repo \
  --prompt "Protect /api/login with a 10 req/min sliding window and unit tests."

# Print run KPIs & bottleneck summary for a room
./ao trace <roomId>
./ao trace <roomId> --run <runId>

# Analyze cross-run playbook token efficiency & optimization hints
./ao analyze --playbook controlled-feature-factory
./ao analyze --playbook tdah-openspec-tuning --limit 30 --json

# Run stdio MCP server directly (when configured with --transport stdio)
./ao mcp

# Run Hybrid Code Mode JS snippets or search SDK from terminal / swarm workers
./ao exec --search --category pod
./ao exec --scope read '({ playbooks: ao.listPlaybooks().length, rooms: ao.listRooms({limit: 5}).rooms.length })'

# Schedule dependency-ordered parallel Wave rooms from a queue file (0-token System 0 orchestrator)
./ao batch --queue /path/to/repo/openspec/tuning-queue.json --playbook tdah-openspec-tuning --repo /path/to/repo --concurrency 3 --dry-run
./ao batch --queue /path/to/repo/openspec/tuning-queue.json --playbook tdah-openspec-tuning --repo /path/to/repo --concurrency 3 --wait
```

---

### Workflow 4: Two-Way Sync from an Interactive `agy` Session

If you are already chatting inside `agy` and want `ao` governance without starting via `ao run`:

1. Run `ao_execute(scope="studio")` calling `ao.attachSession({repoPath, playbookId, title, conversationId})` — this creates or attaches a War-Room and prints its Web UI link.
2. During your session, use the 4 Hybrid Code Mode MCP tools (`ao_search` to discover the `ao.*` JS SDK on demand):
   - `ao_run_gate`: execute a 0-token shell verification check (or multi-step Guarded Chain `steps`) in the room workspace.
   - `ao_execute(scope="pod", room_id=..., ...)`: run batched synchronous JS calls in one turn (`ao.writeArtifact`, `ao.addFinding`, `ao.resolveFinding`, `ao.postMessage`, `ao.pollSteer`).
   - `ao_execute(scope="read")`: run slim queries & efficiency audits (`ao.getRoom`, `ao.analyzeRun`, `ao.analyzePlaybook`).
   - `ao_hitl`: run questions through the 3-tier Auto-Answer Escalation Funnel (System 0 hard escalation -> System 1 grounded `evidence_quote` triage -> `<= 55s` inline wait or suspend + `agy --resume`).

---

## Built-In Kit: Playbooks, Archetypes & Skills

### Starter Playbooks (`internal/catalog/kit/playbooks/`)

| Playbook ID | Workspace Mode | Pipeline Summary |
| :--- | :--- | :--- |
| **`controlled-feature-factory`** | `git_worktree` | Read-only `@intake` locks `acceptance_contract` -> Orchestrator `@coordinator` (`Neon High -> Helium High`) runs `workflow` Pod (`workspace: share`) with `@builder` -> System 0 `command_gate` -> isolated Claude `@reviewer` `review_loop` -> `@verifier` View Report -> `hitl_gate` (`local_merge`). |
| **`swarm-studio-audited`** | `git_worktree` | Read-only `@auditor` -> System 2 `supervisor` (Orchestrator `@lead`, `Neon High -> Helium High`) with System 1 `decision_router` managing `swarm` Pods (`@backend_builder`, `@frontend_builder` in `workspace: branch`) -> System 1 `decision_gate` -> Claude Opus `@reviewer` `review_loop` -> `@verifier` -> `hitl_gate`. |
| **`deep-boost-orchestrator`** | `git_worktree` | Read-only `@intake` -> Dual-Model Orchestrator `@solver` (`Neon XHigh -> Helium High`) running `pod.mode: boost` (`/boost`) -> System 0 `command_gate` -> Claude Opus `@reviewer` `review_loop` -> conditional 0-token PR `watch` gate (`when: exists(vars.pr_number)`) -> `@verifier` -> `hitl_gate`. |

### 6 Pod Archetypes (`~/.ao/archetypes/`)

| Archetype | Default Model | Policy | Purpose |
| :--- | :--- | :--- | :--- |
| **`intake-auditor`** | `gemini-4-carbon-high` | `sandbox` | Read-only inspection; emits `acceptance_contract` (`AC-01..AC-0N`) and target boundaries. |
| **`pod-coordinator`** | `gemini-4-neon-high` | `auto` | Bounded coordinator orchestrating subagents, `run_workflow`, or `swarm` inside System 0 caps. |
| **`scoped-builder`** | `gemini-4-neon-high` | `auto` | Implementation specialist restricted strictly to declared `allowed_paths`. |
| **`neutral-reviewer`** | `claude-sonnet-5-5-high` | `sandbox` | Cross-model read-only critic receiving sanitized `neutral_md` without builder reasoning. |
| **`final-verifier`** | `claude-sonnet-5-5-high` | `auto` | Re-runs tests & smoke checks on `HEAD` and writes executive `final_delivery_report`. |
| **`domain-researcher`** | `gemini-4-carbon-high` | `sandbox` | Read-only codebase/spec researcher producing grounded reference briefs. |

### 8 Bundled Skills (`~/.gemini/config/skills/` & `~/.ao/skills/`)

- **Meta Skills (`ao-builder`)**: `ao-interview`, `ao-scaffold`, `ao-operate`
- **Core Pod Skills**: `ao-pod-discipline`, `ao-workflow-orchestration`, `ao-swarm-coordination`, `ao-adversarial-review`, `ao-delivery-report`

*(Note: legacy `citation-discipline` (`[ev:...]`) is automatically stripped from roles during playbook normalization and Workmesh import.)*

---

## Configuration & Environment Variables

`ao` reads `.env` and `data/secrets.env` (`0600`) at startup (process environment variables take precedence).

### Runtime & Server Settings

| Variable | Default | Description |
| :--- | :--- | :--- |
| `AO_PORT` | `3095` | HTTP, Web UI, SSE, and `/mcp` port |
| `AO_BIND` | `127.0.0.1` | Primary bind IP address |
| `AO_TAILSCALE` | `false` | Set `true` (or pass `--tailscale`) to also bind detected Tailscale IPv4 |
| `AO_DATA_DIR` | `data` | Runtime directory for SQLite DB, traces, workspaces, and `secrets.env` |
| `AO_DB_PATH` | `data/ao.db` | SQLite WAL database path |
| `AO_SECRETS_PATH` | `data/secrets.env` | Mode-`0600` secrets file edited by Settings UI |
| `AO_HOME` | `~/.ao` | Global core kit & user playbooks root |
| `AO_PLAYBOOKS_DIR` | `~/.ao/playbooks` | Global custom playbooks directory |
| `AO_SKILLS_DIR` | `~/.ao/skills` | Global skills directory |
| `AO_AGENTS_DIR` | `~/.ao/archetypes` | Global archetypes directory |
| `AO_AGY_BIN` | `agy` | Path or binary name for Antigravity CLI |
| `AO_AGY_BRAIN_DIR` | `~/.gemini/antigravity-cli/brain` | Root directory watched by recursive `TranscriptTailer` |
| `AO_HMAC_SECRET` | `ao-dev-hmac-secret` | Internal secret redacted from telemetry payloads |
| `AO_OTLP_ENDPOINT` / `OTEL_EXPORTER_OTLP_ENDPOINT` | *(empty)* | Optional OTLP/HTTP collector base URL for trace span export |

### Optional Direct API Turbo Keys

All Pods always execute through `agy` CLI (`--sandbox` / scoped execution), while System 1 routing and System 2 Lead/@pm completions can optionally upgrade from zero-key `agy` to sub-second Direct API calls:

| Variable | Tier | Role |
| :--- | :--- | :--- |
| `TYPESAFE_JEV_API_KEY` | System 1 Turbo | Primary `jev` decision evaluator (`noul`/`choice`/`score`) when set |
| `GEMINI_API_KEY` / `GOOGLE_API_KEY` | System 1 Turbo | `gemini_decision` evaluator (`gemini-decision-2`) |
| `DEEPSEEK_API_KEY` | System 2 Turbo | Direct OpenAI-compatible completions for System 2 Lead & `@pm` (highest System 2 API priority) |
| `OPENAI_API_KEY` | System 2 Turbo | Direct OpenAI completions (`gpt-4.1`) |
| `ANTHROPIC_API_KEY` | System 2 Turbo | Direct Anthropic Messages completions (`claude-sonnet-4-20250514`) |
| `OPENROUTER_API_KEY` | System 2 Turbo | Direct OpenRouter completions (`anthropic/claude-sonnet-4`) |
| `CUSTOM_OPENAI_API_KEY` | Redaction/Custom | Optional custom API key registered in config & telemetry redactor |
| `GITHUB_TOKEN` | Integration/Redaction | Optional GitHub token registered in config & telemetry redactor |

*(Subprocess `agy` environments automatically strip `DEEPSEEK_API_KEY`, `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `OPENROUTER_API_KEY`, `GEMINI_API_KEY`, `TYPESAFE_JEV_API_KEY`, and `AO_HMAC_SECRET` so Pods stay strictly on your host `agy` auth and never leak control-plane keys.)*

---

## CLI Command Reference

| Command | Flags & Usage | Purpose |
| :--- | :--- | :--- |
| `ao serve` | `[--port 3095] [--bind 127.0.0.1] [--tailscale]` | Start HTTP/REST API, SSE Hub, `/mcp` Streamable HTTP server, and embedded React 19 Web UI. |
| `ao setup` | `[--yes] [--dry-run] [--port 3095] [--transport http\|stdio]` | Merge `mcpServers.ao` into `~/.gemini/config/mcp_config.json`, install `ao-builder` + 8 skills, and seed `~/.ao/`. |
| `ao mcp` | *(no flags)* | Run JSON-RPC 2.0 MCP server over `stdin`/`stdout`. |
| `ao exec` | `[--scope read\|pod\|studio] [--room <id>] [--search] [<code> \| --file \| --stdin]` | Execute `ao.*` Hybrid Code Mode JS (or SDK discovery via `--search`) over `/mcp` with local SQLite fallback for terminal & swarm workers. |
| `ao batch` | `--queue <path> --playbook <id> [--repo <path>] [--concurrency 2] [--dry-run] [--wait] \| list \| status \| cancel \| resume` | Plan & run dependency-ordered parallel War-Room waves (supports `git_worktree`, non-git `project_dir`, `WAITING_HITL` slot release, serialized auto-merge, and queue status sync). |
| `ao hook` | `pre-tool \| post-tool \| stop` | Execute dual-mode project lifecycle hooks configured in `.ao/hooks.yaml` + `.agents/hooks.json` (no-op `{}` outside configured repos). |
| `ao validate` | `<playbook.yaml> [...]` | Validate one or more `ao/v1` playbooks (DAG cycles, roles, stage kinds, budgets, destructive gate commands). |
| `ao import-workmesh` | `[--out <ao-playbook.yaml>] <workmesh-playbook.yaml>` | Convert a legacy Workmesh YAML playbook into Antigravity-native `ao/v1`. |
| `ao run` | `--playbook <id> --title <task> [--repo <path>] [--prompt <text>]` | Create a `git_worktree` room, execute the playbook DAG headlessly, and poll until completion. |
| `ao trace` | `<roomId> [--run <runId>]` | Print wall time, parallel speedup, token counts, bypassed LLM calls, and guardrail block KPIs for a run. |
| `ao analyze` | `--playbook <id> [--limit 30] [--json]` | Print cross-run `Tokens/task (k)`, cache hit rate, waste tokens, per-role breakdown, and optimization hints. |
| `ao doctor` | *(no flags)* | Probe DB writability, playbooks, `agy` login & shared server status, MCP/agent setup, and `git`/`python3`/`gh`. |

---

## Troubleshooting & Known Pitfalls

- **"`agy` not logged in" in `ao doctor`**: Ensure `agy login` has populated `~/.gemini/antigravity-cli/antigravity-oauth-token` or `credentials.json`, or set `ANTIGRAVITY_API_KEY`.
- **`agy --server` vs custom `--model`**: Shared `agy` daemon servers reject custom `--model` overrides. `ao` automatically passes `--server` **only** when `model` is empty and `agy server status` confirms a live shared server (`DEC-05`, `DEC-13`).
- **`--effort` conflicts on tiered or Orchestrator models**: Model IDs ending in `-none`, `-low`, `-medium`, `-high`, `-xhigh`, or `-max` (e.g., `gemini-4-carbon-high`) and **Orchestrator** models (`gemini-pro-orchestrator-*`) do not accept standalone `--effort`. `ao` omits `--effort` automatically in both cases and delivers Planner/Executor variants via `--settings '{"orchestrator":{"planner":...,"executor":...}}'` (`DEC-19`, `DEC-23`).
- **Project-local roles vs `--agent`**: `agy --agent <name>` only resolves agents registered globally under `~/.gemini/config/agents/`. For project-local roles in `<repo>/.agents/agents/`, `ao` injects the full Role Label, Archetype, Skills, and `SOUL` into the compiled prompt (`DEC-18`).
- **Unexpected file rollback**: If a stage finishes and a modified file disappears, inspect the **Guardrail Card** in the Room Feed. `read_only: true` or edits outside `allowed_paths` (or inside `protected_paths`) trigger deterministic System 0 `RollbackPaths`. Also ensure roles writing planning docs (`docs/...`) do **not** use `read_only: true` or `intake-auditor` (`DEC-20`).

---

## Documentation Index

- **[Architecture Guide](./docs/ARCHITECTURE.md)** — Repository layout, System 0-1-2 engine, DAG & supervisor loops, Bounded Agy Pods (`/boost`, `/teamwork`, Dual-Model Orchestrator), workspace modes, SQLite WAL schema, and telemetry.
- **[4-Layer Guardrails & Hybrid HITL](./docs/GUARDRAILS_AND_HITL.md)** — Deep dive into Scope/Permission/Budget/Verify enforcement, Read-Only `watch` Command Guardrails, 3-Tier Auto-Answer HITL, `45s` short-wait + `agy --resume` HITL, and Cross-Model Review.
- **[Playbooks, Archetypes & Skills](./docs/PLAYBOOKS.md)** — Complete `ao/v1` YAML specification, all 8 stage kinds (including `watch`), Dual-Model `orchestrator` roles, `boost`/`teamwork` Pod modes, template variables (`{{vars.*}}`), catalog reference, validation limits, and Workmesh migration.
- **[MCP & HTTP API Reference](./docs/MCP_AND_API.md)** — Setup snippets, the 4 Hybrid Code Mode MCP tools & `ao.*` JS SDK, `ao exec` CLI parity, 3 resources, 1 prompt, 45 REST/SSE endpoints, and 25 SSE event types.
- **[Web UI Workbench Guide](./docs/WEB_UI.md)** — Read-Only Quiet Obsidian monitoring UI (`Rooms`, `Batches`, `Playbooks`), Watch & Auto-Resolved HITL panels, GFM `RichText`, Unified Artifacts & Workspace Reports, Debate Matrix, Trace Inspector, and Host Runtime Status.
- **[Architecture & Engineering Decision Log](./docs/DECISION_LOG.md)** — Chronological design decisions (`DEC-01`..`DEC-38`).
