# Web UI Workbench Guide

`ao serve` embeds the React 19 + TypeScript + Tailwind v4 + `@xyflow/react` SPA directly inside the Go binary (`web/embed.go`) and serves it at **`http://127.0.0.1:3095`**.

---

## 1. Top Navigation & Shell (`web/src/App.tsx`)

The top bar provides three top-level views plus host diagnostics and settings:

- **Live Health Badge**: Shows active System 1 backend (`Sys1:zero-key:agy_decision` or `turbo:*`) and number of loaded playbooks.
- **Navigation Tabs**: `Rooms` | `Playbooks` | `Launchpad`.
- **Settings Button**: Opens the `SettingsModal`.
- **Real-Time SSE Sync**: Subscribes to `/api/rooms/{id}/stream` across all 16 named SSE events, streaming `attempt.delta` tokens live into Pod stdout terminals and debouncing room state refreshes.

---

## 2. Launchpad (`NewChatCanvas.tsx`)

Start a new governed War-Room directly from the browser:
1. Pick a **Playbook** from the embedded, global (`~/.ao/playbooks`), and project-native catalog.
2. Enter a **Room Title** and choose **Workspace Isolation**:
   - `git_worktree`: Isolated feature branch + worktree with rollback & merge gate
   - `project_dir`: Direct repo execution under System 0 Scope Guard rollback
   - `scratch_ro`: Isolated scratch workspace (auto-selected if Target Repository Path is left empty)
3. Enter **Target Repository Path** and **Task Goal / Prompt**, then click **Launch Controlled Run**.

---

## 3. Playbooks Studio (`PlaybooksView.tsx` + `@xyflow/react`)

Inspect every playbook visually before running it:
- **Left Playbook Rail**: Lists all loaded playbooks with source tag (`embedded`, `global`, `project`, or `kit`), stage count, and role count.
- **Dual Interactive Graph Modes (`PlaybookFlowCanvas.tsx`)**:
  - **Workflow DAG**: Visualizes stages (`pod`, `command_gate`, `decision_gate`, `review_loop`, `loop_group`, `supervisor`, `hitl_gate`), dependencies, and loop transitions.
  - **Role Topology**: Visualizes roles, models, archetypes, and cross-stage connections.
- **Read-Only Inspector Sidebar (`PlaybookInspectorSidebar.tsx`)**: Clicking any stage or role card displays:
  - Role mention, archetype, model, effort, and permission badge (`Read-Only (--sandbox)` vs `Scoped Write`)
  - Attached skills, writable artifact keys, and `SOUL` prompt preview
  - System 0 Guardrails (`allowed_paths`, `protected_paths`, `verify_commands`, and budget caps)
  - **Copy ao-builder Edit Prompt**: One-click copies a tailored prompt to update the playbook safely through `ao-builder` instead of hand-editing YAML.
- **Run This Playbook**: Pre-selects the playbook in Launchpad.

---

## 4. War-Room Workbench (`Rooms`)

The War-Room splits into the **Room Rail (`RoomTree.tsx`)** on the left, the slim **`DagStrip.tsx`** stage pipeline bar along the top, and **5 inspection tabs**:

### `Feed` (`RoomFeed.tsx`)
- **`HitlResumeBanner.tsx`**: Appears automatically whenever a checkpoint is `WAITING_HITL`. Displays the `agy --resume <convId>` prefix (when attached to a paused Pod conversation), Markdown prompt, optional steering note input, and dynamic decision buttons (`Approve`, `Reject`, etc.).
- **`WorkerCard.tsx` + `LiveStdoutBox.tsx`**: Displays each `PodTicket` (`stageId`, `@role`, Pod mode, workspace mode, model badge, status, copyable `convId`, child conversation count, token/duration/cost metrics) plus a collapsible live terminal (`Auto-scroll: ON/OFF`) fed by `attempt.delta` SSE frames.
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

- **Antigravity & Setup**: Live readiness check (`Binary / Auth`, `MCP Configured`, `ao-builder Installed`, `Shared CLI Server`), copyable MCP URL, **Reload Playbooks & Secrets**, host `agy models` list (`live probe` vs `fallback catalog`), and the interactive **Import Workmesh Playbook YAML -> ao/v1** converter.
- **Optional Turbo API Keys**: Securely save or clear `TYPESAFE_JEV_API_KEY`, `GEMINI_API_KEY`, `DEEPSEEK_API_KEY`, `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `OPENROUTER_API_KEY`, and `AO_OTLP_ENDPOINT` directly to `data/secrets.env` (`0600`) with masked status badges and instant config reload.
