<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./assets/ao-logo-on-dark.svg" />
  <source media="(prefers-color-scheme: light)" srcset="./assets/ao-logo-on-light.svg" />
  <img alt="Agy Orchestrator (ao)" src="./assets/ao-logo-on-dark.svg" width="96" />
</picture>

# Web UI Monitoring Workbench Guide

`ao serve` embeds the React 19 + TypeScript + Tailwind v4 + `@xyflow/react` SPA (`web/embed.go`) styled in the **Linear Quiet Obsidian / Graphite** design system and serves it at **`http://127.0.0.1:3095`** (optionally proxied over HTTPS via `tailscale serve` on `:3096`, responsive across desktop, tablet, and `375px–430px` mobile viewports).

The Web UI operates strictly as a **Pure Read-Only Monitoring Workbench** (`web/src/lib/api.ts` contains only `GET` endpoints). All room creation, interviews, DAG starts/cancels, live steering, HITL decisions, playbook edits, and key changes remain in `agy` CLI, `ao` MCP, or direct REST calls.

---

## 1. Top Navigation & Shell (`web/src/App.tsx`)

The responsive shell adapts cleanly across desktop top tabs, slide-over mobile drawers, and a 4-tab mobile bottom navigation bar (`Rooms` | `Batches` | `Playbooks` | `Runtime`):

- **Monitor Badge & Health Pill**: Renders the adaptive **`ao` brand lockup (`AoLogo.tsx` + `/favicon.svg`)** and `Monitor` pill alongside the active System 1 backend (`Sys1:zero-key:agy_decision` or `turbo:*`) and loaded playbooks count.
- **Navigation Tabs**: `Rooms` | `Batches` | `Playbooks`.
- **Runtime Button**: Opens the read-only Host Runtime & Status modal (`SettingsModal`).
- **Real-Time SSE Sync**: Subscribes to `/api/rooms/{id}/stream` across all **25 named SSE events** (`watch.tick`/`triggered`/`timed_out`, `hitl.auto_answered`/`overridden`, `batch.started`/`item_updated`/`wave_advanced`/`completed`, `attempt.delta`, etc.), streaming `attempt.delta` tokens live and refreshing state automatically.
- **Fault Isolation (`ErrorBoundary.tsx`)**: Wraps both the root app and individual room tabs (`Feed`, `Artifacts`, `Debate`, `Trace`, `Context`) so rendering failures are isolated with an inline `Retry` reset instead of crashing the page.

---

## 2. Read-Only Batch Wave Monitor (`BatchWavesView.tsx`)

Inspect dependency-ordered parallel Wave execution read-only:
- **Batch Selector Rail**: Lists active and historical Batch Wave runs with live status dots, wave progress (`W1/3`), item counts, and 3s polling fallback alongside `batch.*` SSE events.
- **Wave Matrix**: Groups `BatchItem` cards into **Wave 1, Wave 2, ...** showing `status` pills (`PENDING`, `RUNNING`, `WAITING_HITL`, `MERGING`, `SUCCEEDED`, `MERGE_CONFLICT`, `FAILED`, `SKIPPED`), upstream `dependsOn` tags, clickable external `sourceUrl` ticket links (`sourceType`), short `mergeSha`, conflict file lists, and one-click **Open Room** navigation directly into any child War-Room's Feed/Artifacts/Trace view.

---

## 3. Read-Only Playbooks Visualizer (`PlaybooksView.tsx` + `@xyflow/react`)

Inspect loaded playbooks, DAG stages, roles, and guardrails visually without modifying files from the browser:

- **Left Playbook Rail (Drawer on Mobile/Tablet)**: Lists embedded, global (`~/.ao/playbooks`), and project-native playbooks with source badges and stage/role counts (`Launch via agy CLI / ao MCP`).
- **Top View Toggle (`DAG & Topology` | `Efficiency`)**:
  - **`DAG & Topology`**: Dual interactive `@xyflow/react` views (**Workflow DAG** with all 8 stage kinds including `WatchNode.tsx` + `Boost`/`Teamwork`/`Orch` badges, and **Role Topology** with `Planner → Executor` labels) paired with the read-only **Inspector** (`PlaybookInspectorSidebar.tsx`, clipboard-only **Copy `ao-builder` Edit Prompt**).
  - **`Efficiency` (`PlaybookEfficiencyPanel.tsx`)**: Cross-run `PlaybookEfficiencyReport` displaying 8 KPI cards (`Tokens / Task`, `Median / Task`, `Success Rate`, `Cache Hit`, `Waste Tokens`, `Bypassed LLM`, `Avg Wall Time`, `Guard Blocks`), 0-token Optimization Hints with **Copy `ao-builder` Tune Prompt**, **Per-Role Token & Latency Breakdown**, and **Recent Runs** ledger.

---

## 4. War-Room Monitoring (`Rooms`)

The War-Room pairs the read-only **Room Rail (`RoomTree.tsx`)** (`All | Active | HITL` filters) and **`DagStrip.tsx`** pipeline bar (`WATCHING · #poll/max · 0 tok` pill when polling) with a clickable external source ticket badge (`sourceUrl` / `sourceType` from `room.contextMeta`, `http(s)://` only), a `LIVE STREAM` / `Read-Only Monitor` status badge, and **5 inspection tabs**:

### `Feed` (`RoomFeed.tsx`)
- **GFM Markdown (`RichText.tsx`)**: Renders GitHub Flavored Markdown via `react-markdown` + `remark-gfm` (XSS-safe without `rehype-raw`), supporting headings `H1`–`H6`, scrollable tables, nested bold+code, strikethrough, task checkboxes, nested lists, blockquotes, horizontal rules, and fenced code blocks with language badges & Copy buttons.
- **`WatchStatusCard.tsx`**: Live 0-token polling panel for `watch` stages displaying live countdown to `nextPollAt`, `pollCount/maxPolls`, exit code, `0 tokens`, and delta artifact path.
- **`HitlAutoResolvedPanel.tsx` & `HitlResumeBanner.tsx`**: Displays pending `WAITING_HITL` checkpoints (full GFM `questionMd`, declared `options` pills, copyable `agy --resume <convId>` command, `"Respond via agy CLI / ao MCP"`) alongside the 3-tier `HITLResolution` audit log (`SYSTEM0_ESCALATED`, `SYSTEM1_AUTO` with confidence score & verbatim `evidence_quote`, or `HUMAN`).
- **`WorkerCard.tsx` + `LiveStdoutBox.tsx`**: Displays each `PodTicket` (`stageId`, `@role`, Pod mode, workspace mode, model badge, Orchestrator `Planner → Executor` pair pill, `integrity:*` pill, status, copyable `convId`, child conversation count, token/duration/cost metrics) plus a collapsible live stdout viewer (`Auto-scroll: ON/OFF`).
- **`GuardrailCard.tsx`**: Shows System 0 `PASSED` / `BLOCKED` status with four status pills (**Scope**, **Perm**, **Budget**, **Verify**) plus a **Hooks** pill when project hook events fired, automatically expanding on block to inspect `Rolled Back Out-of-Scope Paths`, `Violating Paths`, `Budget` breaches, **Project Hooks (In-Flight)** counts/events (`PreToolUse` denies, `PostToolUse` formats/warnings, `Stop` warm-retries), and `Zero-Trust Verify Commands` stdout.

### `Artifacts` (`ArtifactDiff.tsx` — Unified Artifacts & Workspace Reports)
- **Left Rail (Horizontal Pill Strip on Mobile/Tablet)** combines two sources:
  1. **Room Artifacts**: Versioned deliverables persisted in SQLite (`v1`, `v2`, ...) with **Preview** (`RichText` GFM or inline `<iframe>` for `html` artifacts), **Diff** (line-by-line diff handling `insert`, `delete`, and `replace`), **`.md`** download, and **`View Report`** (inline HTML export via `goldmark` GFM or raw HTML passthrough in a new tab).
  2. **Workspace Reports**: Scoped read-only browser over `docs/reports`, `.ao/reports`, and `.ao/artifacts` (`GET /api/rooms/{id}/reports` & `/reports/raw/{path...}`), prioritizing `worktree` over `repo` and sorting `matchedRoom` files first (with an `All repo reports (+N)` toggle). Previews standalone HTML reports inline in a full-height `<iframe>` (plus `Open Full Tab` & `?download=1` download), renders Markdown reports with `RichText`, pretty-prints JSON/Text (up to 2 MB inline), and groups PNG/JPG/WebP/SVG images into a responsive **Screenshots** gallery.

### `Debate` (`DebateMatrix.tsx`)
- Read-only view of Cross-Model `DebateFinding` cards (`HALLUCINATION`, `MUST_FIX`, `RISK`, `JUDGMENT_CALL`) with severity/verdict badges, model tags, GFM critiques, and resolution notes.

### `Trace` (`TraceInspector.tsx`)
- Run selector across all executions in the room.
- **9 KPI Cards**: `Wall Time`, `Speedup`, `Cache Hit`, `Tokens (in/out)`, `Cost`, `Guardrail Blocks`, `Sys0 Gates`, `Bypassed LLM`, `Errors`.
- **Detected Bottlenecks**: Highlights 0-token findings (`GUARDRAIL_BLOCK`, `POD_RETRY_WASTE`, `SLOW_CRITICAL_POD`, `SYSTEM01_SAVINGS`) with actionable suggestions.
- **Span Waterfall**: Proportional timeline bars across `run`, `stage`, `pod`, `attempt`, `guardrail`, `system0_gate`, `system0_hook`, `system1_router`, `lead_round`, and `pm_curate` spans.

### `Shared Context`
- Renders `@pm`'s latest `SHARED_CONTEXT` snapshot (`vN`) alongside the sanitized `neutral_md` view passed to isolated Cross-Model Reviewer Pods.

---

## 5. Host Runtime & Status Modal (`SettingsModal.tsx`)

Read-only status modal opened via **Runtime**:
- **Antigravity CLI Status**: Binary/Auth readiness, MCP Configured, `ao-builder` Installed, and Shared CLI Server state.
- **Control Plane & MCP**: Copyable MCP URL, active System 1 & System 2 backends, `AO_HOME`, and port.
- **Available Host `agy` Models**: Live/fallback model list highlighting `orchestrator` tier entries plus `Host Orchestrator Defaults` (`active`, `planner`, `executor`) from `~/.gemini/antigravity-cli/settings.json`.
- **Configured Integration Keys (Read-Only)**: Masked `SET (prefix…suffix)` vs `unset` status badges for optional keys configured in host `secrets.env` / CLI.
