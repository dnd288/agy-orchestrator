# Agy Orchestrator (`ao`)

> **Go System 0-1-2 Control Plane supervising bounded Antigravity (`agy`) Execution Pods — zero API keys required.**

[![Go Version](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Web UI](https://img.shields.io/badge/Web_UI-React_19_%2B_React_Flow-61DAFB?logo=react&logoColor=black)](./web)
[![SQLite WAL](https://img.shields.io/badge/Storage-SQLite_WAL_%280_CGO%29-003B57?logo=sqlite&logoColor=white)](./internal/store)
[![MCP Server](https://img.shields.io/badge/MCP-32_Tools_%28HTTP_%2B_Stdio%29-7C3AED)](./docs/MCP_AND_API.md)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](./LICENSE)

**Agy Orchestrator (`ao`)** is a single-binary control plane built specifically for **Antigravity (`agy`)** multi-agent workflows. Instead of letting autonomous agent loops drift out of scope, burn unbounded budgets, or self-grade their own edits, `ao` places a deterministic **Go System 0-1-2 Control Plane** above bounded **Agy Execution Pods** (`single` | `subagent` | `workflow` | `swarm`).

---

## The System 0-1-2 Philosophy

Raw autonomous agent loops fail predictably when probabilistic reasoning is mixed with deterministic governance: an agent trusted to check its own scope, judge its own tests, and pace its own retries will eventually drift out of bounds, rationalize failing checks, or burn frontier tokens on routine control flow.

`ao` separates multi-agent orchestration into **three distinct cognitive tiers**, inspired by Kahneman's System 1 / System 2 model extended with a deterministic **System 0**:

| Tier | Nature | Core Principle | What Runs Here in `ao` |
| :--- | :--- | :--- | :--- |
| **System 0** | **Deterministic Physics (`0` tokens)** | *Never spend LLM tokens—or rely on prompt compliance—for invariants that code can prove and enforce.* | 4-Layer Hard Guardrails (**Scope Guard** diff & rollback across uncommitted + `HEAD` commits, **Permission Isolation** `--sandbox` & destructive command blocklist, **Budget Tracker** with PGID `SIGKILL`, **Zero-Trust Verify** on `HEAD`), plus standalone `command_gate` checks. |
| **System 1** | **Fast Structured Triage (Reflexes)** | *Don't wake a frontier reasoning loop just to classify pass/fail, pick single vs parallel execution, or route a routine retry.* | `decision_gate` & `supervisor` `intake_triage` evaluating crisp `noul` / `choice` / `score` schemas via zero-key `agy_decision` (`gemini-4-hydrogen-low --json-schema`) or optional sub-second Turbo APIs (`TYPESAFE_JEV_API_KEY`, `GEMINI_API_KEY`). |
| **System 2** | **Deliberate Reasoning & Audit (Bounded Frontier Compute)** | *Reserve frontier models for creative engineering inside tight sandboxes, never let an author grade its own work, and gate irreversible actions behind human consent.* | Go DAG Engine, `supervisor`, `@pm` Context Curator (`SHARED_CONTEXT` + bias-stripped `neutral_md`), Bounded Agy Execution Pods (`single` \| `subagent` \| `workflow` \| `swarm`), isolated Cross-Model Reviewers, and Hybrid HITL (`agy --resume`). |

Instead of re-implementing yet another coding harness from scratch, `ao` **supervises `agy`'s native strengths** (`subagent`, `run_workflow`, `swarm`, and `agy --resume`) from an external Go control plane that the Pods cannot bypass or edit.

---

## Orchestrator Advantages (Why `ao`?)

| Dimension | Unmanaged Loops / Prompt-Only Orchestrators | Agy Orchestrator (`ao`) Control Plane |
| :--- | :--- | :--- |
| **Scope & Safety** | Relies on *"please only edit src/"* system prompts; agents still touch `.env` or unrelated modules. | **System 0 Scope Guard** inspects both uncommitted files and `HEAD` commits after exit and **automatically rolls back** violations. |
| **Verification** | Self-reported *"all tests pass"* summaries without re-execution. | **Zero-Trust Verify** independently runs `verify_commands` on `HEAD` and checks clean git state before accepting stage success. |
| **Token Economics** | Expensive frontier reasoning models run loops, test triage, and status summaries. | **System 0** handles deterministic gates at `0` tokens; **System 1** handles classification on lightweight models/APIs; **System 2** focuses purely on building and reviewing. |
| **Review Objectivity** | Same model/context self-reviews its own reasoning trace (sycophancy & blind spots). | **Cross-Model `review_loop`** swaps model families (e.g. Gemini builder -> Claude reviewer) inside an isolated read-only Pod fed with `@pm`'s sanitized `neutral_md`. |
| **Long-Running HITL** | MCP tool calls time out after ~60s while waiting for human review, dropping session context. | **Hybrid HITL** waits `<=55s` (default `45s`) inline for quick clicks, or cleanly suspends and wakes the exact `agy --resume <conversationId>` on later Web UI approval. |
| **Native `agy` Power** | Generic wrappers strip away native workflows, swarms, and subagents. | **Pod Compiler** natively compiles `.ao/workflows/*.py` (`run_workflow`), `.ao/swarm_brief.md` (`swarm` with verbatim contract injection), and `ao-pod-contract.md`. |
| **Observability & Recovery** | Ephemeral terminal logs lost on crash or Ctrl+C. | Dual `stream-json` + recursive `transcript.jsonl` tailing, SQLite WAL crash-resumable `ResumeCursor`, `TraceInspector` bottleneck analyzer, and live `stdin` NDJSON steering. |
| **Onboarding Friction** | Requires configuring multiple provider API keys before running anything. | **Zero-Key First**: works immediately via your logged-in `agy` CLI; Direct API Turbo keys remain completely optional. |

### Key Architectural Highlights

- **Zero-Key First, Optional Turbo**: Works out of the box using your authenticated `agy` CLI (`~/.gemini/antigravity-cli/`). Adding `TYPESAFE_JEV_API_KEY`, `GEMINI_API_KEY`, `DEEPSEEK_API_KEY`, `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, or `OPENROUTER_API_KEY` automatically upgrades System 1/2 gates and orchestration to direct streaming APIs.
- **Unified `ao-builder` + Project-Native Placement**: `ao setup` installs one front-door `ao-builder` agent and 8 skills cleanly without clobbering existing MCP configs (`~/.gemini/config/mcp_config.json`). Project definitions live cleanly in `<repo>/.ao/playbook.yaml` and `<repo>/.agents/`, while runtime scripts stay hidden via `.git/info/exclude`.
- **Single Self-Contained Binary**: Bundles the Go HTTP/SSE/MCP server, pure-Go SQLite WAL (`modernc.org/sqlite`), embedded kit catalog, and Quiet Graphite React 19 + `@xyflow/react` Web Workbench into `./ao`.

---

## System Architecture

![Agy Orchestrator System Architecture](./docs/assets/ao-architecture.svg)

*`agy` sessions and `ao-builder` connect over MCP (`/mcp` or `ao mcp`); the embedded React 19 Workbench connects over REST + SSE (`:3095`). The Go System 0-1-2 engine enforces 4-layer guardrails around bounded `single`/`workflow`/`swarm` Pods, persists state and redacted traces in SQLite WAL, and gates merges behind Hybrid HITL.*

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
- Seeds the **6** Pod Archetypes into `~/.ao/archetypes/` and the **2** starter playbooks into `~/.ao/playbooks/` (only if absent, preserving custom edits).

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
1. **Silent Discovery (`ao-interview`)**: `ao-builder` calls `ao_inspect_project`, `ao_list_models`, `ao_list_archetypes`, `ao_list_skills`, and `ao_list_playbooks`, and reads `ao://schema/playbook` to understand your stack (`go`, `node/typescript`, `rust`, `python`, `dotnet`) and suggested test commands.
2. **One-Question Interview**: Instead of asking for raw YAML, `ao-builder` asks concise outcome questions one at a time (goal, writable scope, test/verify commands, review rigor, human approval points).
3. **2-Topology Proposal**: `ao-builder` compares **Option A (Lean Controlled Flow)** vs **Option B (2-End Audited Cross-Model Factory / Swarm)** with a Mermaid flow and Role/Model/Guardrail table.
4. **Atomic Project Deployment (`ao_setup_project`)**: Once you confirm, `ao-builder` writes:
   - `<repo>/.ao/playbook.yaml` — System 0-1-2 stages & 4-layer guardrails
   - `<repo>/.agents/agents/<role>/agent.md` — static project role definitions
   - `<repo>/.agents/skills/<name>/SKILL.md` — optional project-specific skills
   - `<repo>/.git/info/exclude` — keeps runtime files (`.agents/rules/ao-pod-contract.md`, `.ao/workflows/`, `.ao/runtime/`, `.ao/swarm_brief.md`) untracked
5. **Launch & Optimize (`ao-operate`)**: `ao-builder` creates a War-Room via `ao_create_room`, triggers `ao_start_run`, gives you the direct link `http://127.0.0.1:3095`, and can inspect finished runs with `ao_analyze_run` and `ao_get_run_trace` to tune budgets, scopes, or parallel splits.

---

### Workflow 2: Web UI Workbench & Playbooks Studio (`http://127.0.0.1:3095`)

Open `http://127.0.0.1:3095` to operate runs visually across three top-level views plus Settings:

1. **Launchpad (`NewChatCanvas`)**:
   - Select any loaded Playbook (embedded, `~/.ao/playbooks/`, or `<repo>/.ao/playbook.yaml`).
   - Enter a **Room Title**, choose **Workspace Isolation** (`git_worktree`, `project_dir`, or `scratch_ro`), enter the **Target Repository Path** (optional for `scratch_ro`), write the **Task Goal / Prompt**, and click **Launch Controlled Run**.
2. **Playbooks Studio (`PlaybooksView`)**:
   - Browse all loaded playbooks in the left sidebar.
   - Switch the interactive `@xyflow/react` canvas between **Workflow DAG** and **Role Topology** views.
   - Click any stage or role node to open the **Inspector (Read-Only)** sidebar showing model, effort, permission policy (`Read-Only (--sandbox)` vs `Scoped Write`), attached skills, allowed/protected paths, Zero-Trust verify commands, budgets, and **SOUL Prompt Preview**.
   - Click **Copy ao-builder Edit Prompt** to paste a pre-formatted prompt into `agy --agent ao-builder` for safe YAML/skill updates, or click **Run This Playbook** to jump to Launchpad.
3. **Rooms Workbench (`Rooms`)**:
   - **Room Rail (`RoomTree`)** on the left lists all rooms with live status indicators (`INTAKE`, `RUNNING`, `WAITING_HITL`, `APPROVED`, `MERGED`, `FAILED`) and delete actions.
   - **`DagStrip`** along the top tracks stage-by-stage progress (`PENDING`, `RUNNING`, `SUCCEEDED`, `FAILED`).
   - **5 Room Tabs**:
     - **Feed**: Unified live timeline showing `WorkerCard`s (with expandable `LiveStdoutBox` streaming real-time `agy` output, conversation ID copy, token/duration metrics), `GuardrailCard`s (Scope, Perm, Budget, Verify status pills + rolled-back paths + verify stdout), `@pm` summaries, and `HitlResumeBanner` when human approval is needed. Use the bottom composer to send **Live Steer** notes straight to a running Pod's `stdin` (or queue them for `ao_poll_steer`) and click **Approve & Merge** (for `git_worktree`) or **Approve**.
     - **Artifacts**: View versioned Markdown deliverables (`v1`, `v2`, ...) side-by-side in **Preview** or **Diff** mode, or export as `.md` or standalone **View Report (`.html`)**.
     - **Debate**: Inspect Cross-Model `DebateFinding` cards (`HALLUCINATION`, `MUST_FIX`, `RISK`, `JUDGMENT_CALL`) and click **Accept** / **Choose Option B** / **Dismiss** to record human verdicts.
     - **Trace**: Inspect run KPIs (`Wall Time`, `Speedup`, `Cache Hit`, `Tokens`, `Cost`, `Guardrail Blocks`, `Sys0 Gates`, `Errors`), zero-token **Detected Bottlenecks**, and the **Span Waterfall**.
     - **Shared Context**: View `@pm`'s latest `SHARED_CONTEXT` snapshot alongside the reminder that sanitized `neutral_md` is passed to isolated Reviewer Pods.
4. **Settings & Host Runtime (`SettingsModal`)**:
   - **Antigravity & Setup** tab: check live `agy` readiness, copy the MCP URL, view available host `agy` models, **Reload Playbooks & Secrets**, and convert/import legacy **Workmesh YAML** playbooks into `ao/v1`.
   - **Optional Turbo API Keys** tab: configure optional keys persisted atomically to `data/secrets.env` (`0600`).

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

# Run stdio MCP server directly (when configured with --transport stdio)
./ao mcp
```

---

### Workflow 4: Two-Way Sync from an Interactive `agy` Session

If you are already chatting inside `agy` and want `ao` governance without starting from Launchpad:

1. Call `ao_attach_session` (passing `repo_path`, optional `playbook_id`, `title`, and `conversation_id`) — this creates or attaches a War-Room and prints its Web UI link.
2. During your session, use Governance MCP tools directly:
   - `ao_run_gate`: execute a 0-token shell verification check in the room workspace.
   - `ao_write_artifact`: publish versioned Markdown reports to the Artifacts tab.
   - `ao_add_finding` / `ao_resolve_finding`: track review findings in the Debate Matrix.
   - `ao_poll_steer`: read live steering instructions typed by a human in the Web UI.
   - `ao_request_hitl`: pause for human confirmation (`<= 55s` inline wait, or clean suspend + `agy --resume` on approval).

---

## Built-In Kit: Playbooks, Archetypes & Skills

### Starter Playbooks (`internal/catalog/kit/playbooks/`)

| Playbook ID | Workspace Mode | Pipeline Summary |
| :--- | :--- | :--- |
| **`controlled-feature-factory`** | `git_worktree` | Read-only `@intake` locks `acceptance_contract` -> `@coordinator` runs `workflow` Pod (`workspace: share`) with `@builder` -> System 0 `command_gate` -> isolated Claude `@reviewer` `review_loop` -> `@verifier` View Report -> `hitl_gate` (`local_merge`). |
| **`swarm-studio-audited`** | `git_worktree` | Read-only `@auditor` -> System 2 `supervisor` (`@lead`) with System 1 `decision_router` managing `swarm` Pods (`@backend_builder`, `@frontend_builder` in `workspace: branch`) -> System 1 `decision_gate` -> Claude Opus `@reviewer` `review_loop` -> `@verifier` -> `hitl_gate`. |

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
| `ao validate` | `<playbook.yaml> [...]` | Validate one or more `ao/v1` playbooks (DAG cycles, roles, stage kinds, budgets, destructive gate commands). |
| `ao import-workmesh` | `[--out <ao-playbook.yaml>] <workmesh-playbook.yaml>` | Convert a legacy Workmesh YAML playbook into Antigravity-native `ao/v1`. |
| `ao run` | `--playbook <id> --title <task> [--repo <path>] [--prompt <text>]` | Create a `git_worktree` room, execute the playbook DAG headlessly, and poll until completion. |
| `ao trace` | `<roomId> [--run <runId>]` | Print wall time, parallel speedup, token counts, and guardrail block KPIs for a run. |
| `ao doctor` | *(no flags)* | Probe DB writability, playbooks, `agy` login & shared server status, MCP/agent setup, and `git`/`python3`/`gh`. |

---

## Troubleshooting & Known Pitfalls

- **"`agy` not logged in" in `ao doctor`**: Ensure `agy login` has populated `~/.gemini/antigravity-cli/antigravity-oauth-token` or `credentials.json`, or set `ANTIGRAVITY_API_KEY`.
- **`agy --server` vs custom `--model`**: Shared `agy` daemon servers reject custom `--model` overrides. `ao` automatically passes `--server` **only** when `model` is empty and `agy server status` confirms a live shared server (`DEC-05`, `DEC-13`).
- **`--effort` conflicts on tiered model IDs**: Model IDs ending in `-none`, `-low`, `-medium`, `-high`, `-xhigh`, or `-max` (e.g., `gemini-4-carbon-high`) already encode their effort tier. `ao` omits `--effort` automatically in that case (`DEC-19`).
- **Project-local roles vs `--agent`**: `agy --agent <name>` only resolves agents registered globally under `~/.gemini/config/agents/`. For project-local roles in `<repo>/.agents/agents/`, `ao` injects the full Role Label, Archetype, Skills, and `SOUL` into the compiled prompt (`DEC-18`).
- **Unexpected file rollback**: If a stage finishes and a modified file disappears, inspect the **Guardrail Card** in the Room Feed. `read_only: true` or edits outside `allowed_paths` (or inside `protected_paths`) trigger deterministic System 0 `RollbackPaths`. Also ensure roles writing planning docs (`docs/...`) do **not** use `read_only: true` or `intake-auditor` (`DEC-20`).

---

## Documentation Index

- **[Architecture Guide](./docs/ARCHITECTURE.md)** — Repository layout, System 0-1-2 engine, DAG & supervisor loops, Bounded Agy Pods, workspace modes, SQLite WAL schema, and telemetry.
- **[4-Layer Guardrails & Hybrid HITL](./docs/GUARDRAILS_AND_HITL.md)** — Deep dive into Scope/Permission/Budget/Verify enforcement, `GuardrailReport`, `45s` short-wait + `agy --resume` HITL, and Cross-Model Review.
- **[Playbooks, Archetypes & Skills](./docs/PLAYBOOKS.md)** — Complete `ao/v1` YAML specification, all 7 stage kinds, template variables, catalog reference, validation limits, and Workmesh migration.
- **[MCP & HTTP API Reference](./docs/MCP_AND_API.md)** — Setup snippets, all 32 MCP tools, 3 resources, 1 prompt, 30 REST/SSE endpoints, and 16 SSE event types.
- **[Web UI Workbench Guide](./docs/WEB_UI.md)** — Quiet Graphite theme, Playbooks Studio (`@xyflow/react`), Launchpad, War-Room tabs, Live Steer, Artifact Diff, Debate Matrix, Trace Inspector, and Settings.
- **[Architecture & Engineering Decision Log](./docs/DECISION_LOG.md)** — Chronological design decisions (`DEC-01`..`DEC-20`).
