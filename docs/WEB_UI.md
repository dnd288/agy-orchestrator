# Web UI Workbench Guide

`ao serve` embeds the React 19 + TypeScript + Tailwind v4 + `@xyflow/react` SPA (`web/embed.go`) styled in the **Linear Quiet Obsidian / Graphite** design system and serves it at **`http://127.0.0.1:3095`** (responsive across desktop, tablet, and `375px–430px` mobile viewports).

---

## 1. Top Navigation & Shell (`web/src/App.tsx`)

The responsive shell adapts cleanly across desktop top tabs, slide-over mobile drawers, and a bottom navigation bar (`Rooms` | `Playbooks` | `Launchpad` | `Settings`):

- **Live Health Badge**: Shows active System 1 backend (`Sys1:zero-key:agy_decision` or `turbo:*`) and number of loaded playbooks.
- **Navigation Tabs**: `Rooms` | `Playbooks` | `Launchpad`.
- **Settings Button**: Opens the `SettingsModal`.
- **Real-Time SSE Sync**: Subscribes to `/api/rooms/{id}/stream` across all **21 named SSE events** (`watch.tick`/`triggered`/`timed_out`, `hitl.auto_answered`/`overridden`, `attempt.delta`, etc.), streaming `attempt.delta` tokens live and updating Watch & HITL state in real time.

---

## 2. Launchpad (`NewChatCanvas.tsx`)

Start a new governed War-Room directly from the browser:
1. Pick a **Playbook** from the embedded, global (`~/.ao/playbooks`), and project-native catalog (playbooks with `watch` stages display a **Watch** badge).
2. Enter a **Room Title** and choose **Workspace Isolation**:
   - `git_worktree`: Isolated feature branch + worktree with rollback & merge gate
   - `project_dir`: Direct repo execution under System 0 Scope Guard rollback
   - `scratch_ro`: Isolated scratch workspace (auto-selected if Target Repository Path is left empty)
3. Enter **Target Repository Path** and **Task Goal / Prompt**, optionally add **Template Variables** (`{{vars.*}}` key/value pairs such as `pr_number`), and click **Launch Controlled Run**.

---

## 3. Playbooks & Agent Studio (`PlaybooksView.tsx` + `@xyflow/react`)

Visually inspect, create, and customize playbooks and agents without editing raw YAML:
- **Left Playbook Rail (Drawer on Mobile/Tablet)**: Lists loaded playbooks with source badges (`embedded`, `global`, `project`), stage/role counts, delete icon for custom global overrides, and **`+ New`** (`NewPlaybookModal.tsx`) to clone an existing playbook or start from 3 blueprints (`Dual-Model Orchestrator Factory`, `/boost Deep Reasoning Solver`, `/teamwork Autonomous Studio`).
- **Dual Interactive Graph Modes (`PlaybookFlowCanvas.tsx`)**:
  - **Workflow DAG**: Visualizes all 8 stage kinds (`pod`, `watch` via custom `WatchNode.tsx`, `command_gate`, `decision_gate`, `review_loop`, `loop_group`, `supervisor`, `hitl_gate`), `Boost`/`Teamwork`/`Orch` badges, and loop transitions.
  - **Role Topology**: Visualizes roles, Dual-Model Orchestrator `Planner → Executor` labels, archetypes, and cross-stage handoffs.
- **Inspector & Agent Config (`PlaybookInspectorSidebar.tsx` — Right Rail on Desktop, Bottom Sheet on Mobile)**:
  - Displays Architecture (`Single Model` vs `Dual-Model Orchestrator`), `Planner` & `Executor` pair (or single `Effort`), Permission (`Read-Only (--sandbox)` vs `Scoped Write`), attached skills, artifacts, System 0 Guardrails, and `Watch` config (`interval`, `max_polls`, `trigger_when`).
  - Actions: **Edit Agent**, **Edit Stage**, **Delete Agent** (on unused roles), and **Copy ao-builder Edit Prompt**.
- **`+ New Agent` / `AgentEditorModal.tsx`**:
  - Switch between **Single Model** (with Gemini Helium tip for small/fast tasks and auto-disabled effort when suffix-encoded) and **Orchestrator (2-Model)** with quick presets (`Neon High → Helium High`, `Neon XHigh → Helium XHigh`, `Opus High → Sonnet High`, `Carbon High → Helium High`, `Host Default`) and filtered **Planner** / **Executor** dropdowns.
  - Configure stage Pod modes (`single`, `subagent`, `workflow`, `swarm`, `boost (/boost)`, `teamwork (/teamwork)` + `teamworkIntegrity`: `development | demo | benchmark`), workspace, guardrails, skills, and `SOUL` prompt.
  - Displays **Cross-Model Hygiene** alerts (checking both Planner and Executor against Reviewers) and a **Live `agy` Invocation Preview** (`--model`, `--settings '{"orchestrator":{...}}'`).
  - Saves to Global Catalog (`~/.ao/playbooks/<id>.yaml`) or Project Repo (`<repo>/.ao/playbook.yaml` + optional `<repo>/.agents/agents/<role>/agent.md` sync) and hot-reloads immediately.
- **Run This Playbook**: Pre-selects the playbook in Launchpad.

---

## 4. War-Room Workbench (`Rooms`)

The War-Room splits into the **Room Rail (`RoomTree.tsx`)** on the left (slide-over drawer on mobile), the slim **`DagStrip.tsx`** pipeline bar (`WATCHING · #poll/max · 0 tok` pill when polling), and **5 inspection tabs**:

### `Feed` (`RoomFeed.tsx`)
- **`WatchStatusCard.tsx`**: Live 0-token polling panel for `watch` stages displaying live countdown to `nextPollAt`, `pollCount/maxPolls`, SHA-256 `lastHash`, delta artifact path, and manual **Trigger Now** button (`POST /api/rooms/{id}/watch/{stageId}/trigger`).
- **`HitlAutoResolvedPanel.tsx`**: Displays the 3-tier `HITLResolution` audit log (`SYSTEM0_ESCALATED`, `SYSTEM1_AUTO` with confidence badge and verbatim `evidence_quote`, or `HUMAN`) plus an inline **Override & Pause** action.
- **`HitlResumeBanner.tsx`**: Appears whenever a checkpoint is `WAITING_HITL`. Displays the `agy --resume <convId>` prefix (when attached to a paused Pod conversation), Markdown prompt, optional steering note input, and dynamic decision buttons (`Approve`, `Reject`, `Retry Watch`, `Skip & Continue`).
- **`WorkerCard.tsx` + `LiveStdoutBox.tsx`**: Displays each `PodTicket` (`stageId`, `@role`, Pod mode, workspace mode, model badge, Orchestrator `Planner → Executor` pair pill, `integrity:*` pill, status, copyable `convId`, child conversation count, token/duration/cost metrics) plus a collapsible live terminal (`Auto-scroll: ON/OFF`) fed by `attempt.delta` SSE frames.
- **`GuardrailCard.tsx`**: Shows System 0 `PASSED` / `BLOCKED` status with four live status pills (**Scope**, **Perm**, **Budget**, **Verify**). Automatically expands on failure to highlight `Rolled Back Out-of-Scope Paths`, `Violating Paths`, `Budget` breach reason, and exact `Zero-Trust Verify Commands` exit codes and stdout.
- **Bottom Composer & Merge Bar**:
  - While a run is `RUNNING`, submits **Live Steer** directly into `agy`'s stdin `stream-json` (and queues it for `ao_poll_steer`).
  - When idle, posts owner notes to the room feed.
  - Provides **Approve & Merge** (for `git_worktree` rooms) or **Approve** right beside the composer.

### `Artifacts` (`ArtifactDiff.tsx`)
- Lists every produced artifact version (`v1`, `v2`, ...) on the left.
- Switches between **Preview** (GFM Markdown) and **Diff** (line-by-line additions/deletions comparing latest against previous version).
- Direct export buttons for **`.md`** and standalone **`View Report (.html)`**.

### `Debate` (`DebateMatrix.tsx`)
- Displays every cross-model `DebateFinding` with severity icon (`HALLUCINATION`, `MUST_FIX`, `RISK`, `JUDGMENT_CALL`), raised-by vs target model badges, and Markdown critique.
- Lets operators resolve open findings directly (`Accept`, optional `Option B`, or `Dismiss`).

### `Trace` (`TraceInspector.tsx`)
- Run selector across all executions in the room.
- **8 KPI Cards**: `Wall Time`, `Speedup`, `Cache Hit`, `Tokens (in/out)`, `Cost`, `Guardrail Blocks`, `Sys0 Gates`, `Errors`.
- **Detected Bottlenecks**: Highlights 0-token findings (`GUARDRAIL_BLOCK`, `POD_RETRY_WASTE`, `SLOW_CRITICAL_POD`, `SYSTEM01_SAVINGS`) with actionable suggestions.
- **Span Waterfall**: Proportional timeline bars across `run`, `stage`, `pod`, `attempt`, `guardrail`, `system0_gate`, `system1_router`, `lead_round`, and `pm_curate` spans.

### `Shared Context`
- Renders `@pm`'s latest `SHARED_CONTEXT` snapshot (`vN`) and notes when sanitized `neutral_md` is handed to isolated Cross-Model Reviewer Pods.

---

## 5. Settings & Host Runtime (`SettingsModal.tsx`)

- **Antigravity & Setup**: Live readiness check (`Binary / Auth`, `MCP Configured`, `ao-builder Installed`, `Shared CLI Server`), copyable MCP URL, **Reload Playbooks & Secrets**, **Host Orchestrator Defaults** read from `~/.gemini/antigravity-cli/settings.json` (`active`, `planner`, `executor`), host `agy models` list (highlighting `orchestrator` tier pills), and the interactive **Import Workmesh Playbook YAML -> ao/v1** converter.
- **Optional Turbo API Keys**: Securely save or clear `TYPESAFE_JEV_API_KEY`, `GEMINI_API_KEY`, `DEEPSEEK_API_KEY`, `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `OPENROUTER_API_KEY`, and `AO_OTLP_ENDPOINT` directly to `data/secrets.env` (`0600`) with masked status badges and instant config reload.
