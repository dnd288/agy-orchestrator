# MCP & HTTP API Reference

`ao` exposes a **4-tool Hybrid Code Mode MCP surface** (`ao_search`, `ao_execute`, `ao_run_gate`, `ao_hitl`), **3 MCP resources**, **1 MCP prompt** (over Streamable HTTP `POST /mcp` and `ao mcp` stdio), plus **45 REST/SSE HTTP endpoints** on `:3095` and CLI parity via **`ao exec`**.

---

## 1. Host MCP Integration (`ao setup`)

Running `./ao setup --yes --port 3095` merges `mcpServers.ao` into `~/.gemini/config/mcp_config.json` **without touching any existing MCP server entries**:

- **Streamable HTTP (default):**
  ```json
  {
    "mcpServers": {
      "ao": {
        "url": "http://127.0.0.1:3095/mcp"
      }
    }
  }
  ```
- **Stdio (`--transport stdio`):**
  ```json
  {
    "mcpServers": {
      "ao": {
        "command": "/path/to/ao",
        "args": ["mcp"]
      }
    }
  }
  ```

---

## 2. Hybrid Code Mode MCP Surface (4 Tools)

Instead of loading 30+ flat tool schemas and returning 80–215 KB raw dumps, `ao` follows the **Hybrid Code Mode** architecture:

| Tool | Required Args | Optional Args | Purpose |
| :--- | :--- | :--- | :--- |
| **`ao_search`** | — | `category` (`all\|read\|pod\|studio\|telemetry`), `query`, `include_recipes` | Discover `ao.*` synchronous JS SDK signatures, ready-to-run recipes, and `ao/v1` playbook YAML schema (`query: "playbook_schema"`). |
| **`ao_execute`** | `code` | `scope` (`read\|pod\|studio`, default `read`), `room_id`, `run_id`, `timeout_ms` (`500..60000`, default `20000`), `max_output_bytes` (`1024..32768`, default `12288`) | Run synchronous ES6 JS in a pure-Go `goja` sandbox (**no `async`/`await`**) with up to 30 `ao.*` host calls, slim projection defaults, zero-echo write receipts, and auto-spill to `~/.ao/tmp/`. Multi-op batches log `system0_codemode` spans with `bypassedLlmCalls = hostCalls - 1`. |
| **`ao_run_gate`** | `room_id` | `run_id`, `command`, `steps`, `timeout_sec` | Run a 0-token System 0 shell command or multi-step Guarded Chain (`steps: [{id, command, timeout_sec, continue_on_fail, guard: {exit_code, stdout_contains, stdout_not_contains, stdout_equals, stderr_empty, json_equals}}]`, max 16 steps), emitting SHA-256 receipts & `system0_gate` TraceSpan. |
| **`ao_hitl`** | `room_id`, `question` | `run_id`, `stage_id`, `pod_ticket_id`, `conversation_id`, `title`, `question_md`, `context_files`, `impact_level`, `options`, `wait_sec`, `disable_auto_answer` | Unified 3-Tier Auto-Answer + Hybrid HITL gate (`impact_level: low\|medium\|high\|irreversible`): System 0 escalation -> System 1 grounded triage -> inline wait `<= 55s` or suspend for `agy --resume` (`title` auto-derived from `question` if omitted). |

### `ao.*` Synchronous JS SDK (`ao_execute`)

- **Runtime Guarantees:** Zero OS/filesystem/network escape inside `goja`; readonly `ao.ctx` (`{roomId, runId, scope}`); `console.log(...)` (max 20 lines); context/timeout `vm.Interrupt`; single-pass AST compilation (side-effecting calls never execute twice); output > `max_output_bytes` automatically spills to `~/.ao/tmp/mcp-spill-*.json` with compact preview + `spillPath`.

#### Read & Telemetry Methods (`scope: "read"`, default)

| Method | Signature | Behavior / Returns |
| :--- | :--- | :--- |
| `ao.inspectProject` | `(repoPath)` | Scan stacks (`go`, `node/typescript`, `rust`, `python`, `dotnet`), suggested verify commands, git state, `.agents`/`.ao`, and `capabilities` (host CLIs + auth status, MCP server names, repo CI signals, hooks, queues, secret/env key names only). |
| `ao.listModels` | `()` | Live `agy models`, `hostOrchestratorDefaults`, host status, System 1/2 backends. |
| `ao.listPlaybooks` | `(opts?: string \| {repoPath?, full?})` | **Slim by default** (`id`, `name`, `source`, `workspaceMode`, `roles`, `stages` without full YAML/soul prompts). |
| `ao.getPlaybook` | `(id, repoPath?)` | Complete `ao/v1` `Playbook` object by ID. |
| `ao.listArchetypes` | `(opts?: {full?})` | 6 built-in Pod Archetypes (**slim metadata by default**). |
| `ao.listSkills` | `(opts?: string \| {repoPath?, full?})` | Embedded, global, host, and project skills (**metadata only unless `full: true`**). |
| `ao.getSkill` | `(slug, repoPath?)` | Read full `SKILL.md` for one skill. |
| `ao.listRooms` | `(opts?: {status?, playbookId?, parentRoomId?, limit?})` | Compact room summary list (default `limit: 20`, max `100`). |
| `ao.getRoom` | `(roomId?, opts?: {include?})` | **Slim room summary by default** (`room`, `latestRun`, `counts`, `artifactsMeta`, `openFindings`, `pendingHitl`, `latestGuardrail`). Pass `include: [...]` (`artifacts\|messages\|findings\|tickets\|guardrails\|hitl\|runs\|sharedContext\|all`) for full nested sections in-sandbox. |
| `ao.getArtifact` | `(key \| {roomId?, key\|artifactKey, version?})` | Fetch full latest or versioned `Artifact`. |
| `ao.listFindings` | `({roomId?, status?, severity?, full?})` | Filter findings (`critiqueMd` omitted unless `full: true`). |
| `ao.listMessages` | `({roomId?, kind?, limit?, full?})` | Newest messages (`limit: 20`, `summaryMd` capped at 500 chars unless `full: true`). |
| `ao.getSharedContext` | `({roomId?, neutral?})` | Latest `@pm` Shared Context (`neutral: true` returns `neutralMd` only). |
| `ao.listEvidence` | `(roomId?)` | List evidence items attached to a room. |
| `ao.readEvidence` | `(evKey, roomId?)` | Read a single evidence item. |
| `ao.pollSteer` | `(roomId?)` | Drain pending human steer instructions for `roomId`. |
| `ao.analyzeRun` | `({roomId?, runId?})` | Zero-token Trace KPI & Bottleneck analysis. |
| `ao.analyzePlaybook` | `(playbookId \| {playbookId, limit?})` | Cross-run `Tokens/task (k)`, cache hit rate, waste tokens, bypassed LLM calls, per-role breakdown & hints. |
| `ao.getRunTrace` | `({roomId?, runId?, spanKind?, limit?})` | Filterable `TraceSpan` waterfall rows (default `limit: 200`). |
| `ao.listBatches` | `(opts?: {status?, limit?})` | List System 0 Batch Wave runs. |
| `ao.getBatch` | `(batchId \| {batchId})` | Fetch `BatchDetail` (`batch`, `items`, `waves[][]` with per-item `roomId`, `status`, `mergeSha`). |

#### Pod Mutation Methods (`scope: "pod"`, requires & pins `room_id`)

| Method | Signature | Behavior / Returns |
| :--- | :--- | :--- |
| `ao.writeArtifact` | `({roomId?, runId?, key\|artifactKey, title?, format?, contentMd, role?, changeNote?})` | Persist versioned artifact (`markdown\|html\|json\|text`) + SSE; returns **compact receipt** `{ok, id, roomId, runId, key, version, format, bytes, sha256}` (zero echo). |
| `ao.addFinding` | `({roomId?, runId?, artifactKey, severity, title, critiqueMd, ...})` | Record Debate finding + SSE; returns compact receipt `{ok, id, roomId, artifactKey, severity, status, title}`. |
| `ao.resolveFinding` | `({findingId, status, resolvedInVer?, note?})` | Mark finding `FIXED`, `REJECTED_WITH_REASON`, or `NEEDS_HITL`. |
| `ao.postMessage` | `({roomId?, runId?, role?, badge?, messageKind?, summaryMd})` | Post War-Room feed card + SSE; returns compact receipt `{ok, id, roomId, kind, bytes}`. |
| `ao.updateSharedContext` | `({roomId?, summary, agreedDecisions?, nextHandoff?})` | Save next `@pm` snapshot + SSE; returns compact receipt `{ok, roomId, version, summaryBytes}`. |
| `ao.decisionGate` | `({roomId?, provider?, state, questions, routes?})` | Run System 1 classifier (`agy_decision`, `jev`, `gemini_decision`). |

#### Studio & Control-Plane Methods (`scope: "studio"`)

| Method | Signature | Behavior / Returns |
| :--- | :--- | :--- |
| `ao.setupProject` | `({repoPath, playbookYaml, hooksYaml?, gitMode?, requiredSecretKeys?, customSkills?})` | Atomically write `<repo>/.ao/playbooks/<id>.yaml`, optional `.ao/hooks.yaml` + `.agents/hooks.json`, mode-`0600` gitignored `.ao/secrets.env` template, `.agents/agents/*`, custom skills, git ignore/exclude rules (`commit` or `local_excluded`), and reload server. |
| `ao.writeQueue` | `({repoPath, name, queue})` | Validate and atomically save a Universal Work Queue JSON file to `<repo>/.ao/queues/<name>.json`. |
| `ao.upsertPlaybook` | `({yaml, repoPath?})` | Validate & save global or project playbook. |
| `ao.deletePlaybook` | `(id)` | Delete global playbook from `~/.ao/playbooks/`. |
| `ao.upsertSkill` | `({slug, contentMd, repoPath?})` | Write global or project `SKILL.md`. |
| `ao.importHostSkill` | `({slug, repoPath?})` | Copy skill from `~/.gemini/config/skills/<slug>`. |
| `ao.importWorkmesh` | `({yaml, saveGlobal?, repoPath?, includeYaml?})` | Convert legacy Workmesh YAML into `ao/v1`. |
| `ao.createRoom` | `({playbookId, title, repoPath?, workspaceMode?, vars?})` | Create a War-Room (`{roomId, status, playbookId, url, room}`). |
| `ao.attachSession` | `({roomId?, playbookId?, repoPath?, title?, conversationId?})` | Attach interactive `agy` session (`{roomId, runId, url}`). |
| `ao.startRun` | `({roomId, prompt?})` | Start executing a War-Room DAG (`{runId, roomId, status, url}`). |
| `ao.steerRun` | `({roomId, note})` | Send live steer via stdin NDJSON & queue (`{deliveredLiveStdin, queuedForPoll}`). |
| `ao.startBatch` | `({playbookId, repoPath, queueFile?\|items?, maxConcurrency?, baseBranch?, autoMerge?, avoidPathOverlap?, dryRun?})` | Schedule & execute dependency-ordered parallel War-Room waves with serialized auto-merge. |
| `ao.cancelBatch` | `(batchId)` | Cancel a running Batch Wave and its active child rooms. |
| `ao.resumeBatch` | `(batchId)` | Resume an interrupted Batch Wave. |

### CLI & Swarm Worker Parity (`ao exec`)

Antigravity swarm workers do not mount MCP servers directly. Use `ao exec` from any swarm worker or terminal to execute the exact same `ao_search` / `ao_execute` engine (auto-falls back to local SQLite if `ao serve` is unreachable):

```bash
ao exec --search --category pod
ao exec --scope read '({ playbooks: ao.listPlaybooks().length, rooms: ao.listRooms({limit: 5}).rooms.length })'
ao exec --scope pod --room rm_... 'ao.writeArtifact({ key: "worker_note", contentMd: "# Done" })'
```

### MCP Resources (3) & Prompts (1)

- **Resources**:
  - `ao://schema/playbook` (`text/markdown`) — `ao/v1` playbook schema guide
  - `ao://catalog/archetypes` (`application/json`) — 6 Pod Archetype definitions
  - `ao://catalog/skills` (`application/json`) — 8 embedded Meta + Core skills
- **Prompt**:
  - `ao-setup-project` (optional arg `repo_path`) — kicks off `ao-builder` discovery & setup workflow

---

## 3. REST HTTP & SSE Endpoints (`internal/server/server.go`)

*(Note: All mutating REST endpoints below remain active for `agy` CLI, `ao` MCP, and automation clients; the embedded Web UI client intentionally restricts itself to read-only GET/SSE monitoring.)*

### System, Settings & Catalog

- `GET /api/health` — `HealthReport` (DB writable, playbooks count, `agy` host status, System 1/2 backends, env flags, Tailscale IP)
- `GET /api/playbooks` — List loaded playbooks (optional `?repo_path=...` triggers project reload)
- `GET /api/playbooks/{id}/efficiency` — Cross-run `PlaybookEfficiencyReport` (optional `?limit=30`, max `100`)
- `POST /api/playbooks` — Validate and save a new global or project-native playbook (`{ playbook | yaml, repoPath, syncAgents }`); optionally writes `<repo>/.agents/agents/<role>/agent.md` and hot-reloads runtime
- `PUT /api/playbooks/{id}` — Validate, update, and optionally sync `.agents/agents/` for playbook `{id}`
- `DELETE /api/playbooks/{id}` — Delete a custom global playbook from `~/.ao/playbooks/` and reload runtime
- `GET /api/settings` — Port, MCP URL, `AO_HOME`, `agy` status, masked secret statuses
- `GET /api/settings/agy-models` — Live `agy models` (`supportsPlanner`/`supportsExecutor`), `hostOrchestratorDefaults` from `settings.json`, archetypes, and skills
- `PUT /api/settings/secrets` — Update or clear `data/secrets.env` (`0600`) keys and refresh config live
- `POST /api/settings/reload` — Reload playbooks from disk & rooms
- `POST /api/settings/import-workmesh` — Convert Workmesh YAML (`{ yaml, repoPath, save }`) into `ao/v1`

### Rooms, Runs, Steer, Watch & HITL

- `GET /api/rooms` — List rooms (optional filters: `?status=`, `?playbook_id=`, `?parent_room_id=`)
- `POST /api/rooms` — Create room (`vars` supported for `{{vars.*}}` templates) and optionally auto-start run (`autoStart` defaults to `true`)
- `GET /api/rooms/{id}` — Full `RoomDetail` state (including `watchCursors` and `hitlResolutions`)
- `DELETE /api/rooms/{id}` — Delete room and cascaded records
- `POST /api/rooms/{id}/runs` — Start a new DAG run (`{ prompt }`)
- `POST /api/rooms/{id}/runs/{runId}/resume` — Resume an interrupted or waiting run (`{ note }`)
- `POST /api/rooms/{id}/runs/{runId}/cancel` — Cancel an active run
- `POST /api/rooms/{id}/steer` — Send Live Steer (`{ note }`); returns `{ deliveredLiveStdin, queuedForPoll }`
- `GET /api/rooms/{id}/guardrails` — List `GuardrailReport`s for room
- `GET /api/rooms/{id}/hitl` — List `HITLCheckpoint`s for room
- `GET /api/rooms/{id}/hitl/resolutions` — List 3-tier Auto-Answer / Escalated `HITLResolution` audit rows for room
- `POST /api/rooms/{id}/hitl/resolutions/{resId}/override` — Human **Override & Pause**: marks resolution overridden, pauses active run (`pause` defaults to `true`), and creates a `WAITING_HITL` checkpoint
- `GET /api/rooms/{id}/watch` — List 0-token `WatchCursor` polling states for room
- `POST /api/rooms/{id}/watch/{stageId}/trigger` — Manually trigger an immediate poll on active watch stage `{stageId}` (`{ roomId, stageId, triggered }`)
- `POST /api/rooms/{id}/messages` — Post a human message (`{ text }`)
- `POST /api/rooms/{id}/decisions` — Resolve an `HITLCheckpoint` (`checkpointId`) or `DebateFinding` (`findingId`)
- `POST /api/rooms/{id}/approve` — Approve room and optionally merge git worktree (`{ note, merge }`)

### Batch Waves

- `GET /api/batches` — List Batch Wave runs (optional `?status=` and `?limit=`)
- `POST /api/batches` — Schedule & launch a Batch Wave run from `queueFile` or inline `items[]` (supports `maxConcurrency`, `autoMerge`, `avoidPathOverlap`, `onMergeConflict`, `dryRun`)
- `GET /api/batches/{id}` — Fetch `BatchDetail` (`batch`, `items`, grouped `waves[][]`)
- `POST /api/batches/{id}/cancel` — Cancel active Batch Wave and running child rooms
- `POST /api/batches/{id}/resume` — Resume an interrupted Batch Wave

### Debate, Artifacts, Traces & Analytics

- `GET /api/rooms/{id}/diff` — Compute line diff between the latest two artifact versions (optional `?artifact=<key>`)
- `GET /api/rooms/{id}/artifacts/{key}/export` — Render/export artifact (`?format=md` download, or `?format=html` GFM/raw-HTML with `Content-Disposition: inline` by default and `?download=1` for attachment; optional `&version=N`)
- `GET /api/rooms/{id}/reports` — List scoped workspace report files (`docs/reports`, `.ao/reports`, `.ao/artifacts`; worktree-first with repo fallback, sorted by `matchedRoom`, kind, and modTime)
- `GET /api/rooms/{id}/reports/raw/{path...}` — Serve allowlisted workspace HTML, Markdown, JSON, Text, or Image report inline (`?download=1` for attachment) with `X-Content-Type-Options: nosniff` and strict traversal/symlink isolation
- `GET /api/rooms/{id}/shared-context` — Latest `@pm` Shared Context snapshot
- `PUT /api/rooms/{id}/shared-context` — Update room Shared Context manually (`{ summary }`)
- `GET /api/analytics/model-roi` — Query `v_model_friction_roi` cross-model critique effectiveness
- `GET /api/rooms/{id}/runs/{runId}/trace` — List `TraceSpan`s for a run
- `GET /api/rooms/{id}/runs/{runId}/trace/payload` — Read redacted trace payload by `?ref=...`
- `GET /api/rooms/{id}/runs/{runId}/trace/analyze` — Run `telemetry.AnalyzeRunTrace` KPIs & Bottlenecks
- `GET /api/rooms/{id}/runs/{runId}/trace/export` — Export spans (`?format=chrome` emits Chrome Trace JSON events)

### Real-Time Streams & MCP

- `GET /api/rooms/{id}/stream` — Server-Sent Events (`15s` keepalive, named `event:` frames)
- `POST /mcp` (and `OPTIONS`/`DELETE`) — Streamable HTTP MCP endpoint (`4 MiB` max request size, `Mcp-Session-Id` header)

### Named SSE Events (25)

`room.message`, `room.status`, `shared_context.updated`, `attempt.delta`, `transcript.step`, `pod.started`, `guardrail.report`, `artifact.saved`, `stage.started`, `stage.finished`, `watch.tick`, `watch.triggered`, `watch.timed_out`, `run.completed`, `run.failed`, `run.waiting_hitl`, `hitl.requested`, `hitl.resolved`, `hitl.resumed`, `hitl.auto_answered`, `hitl.overridden`, `batch.started`, `batch.item_updated`, `batch.wave_advanced`, `batch.completed`.
