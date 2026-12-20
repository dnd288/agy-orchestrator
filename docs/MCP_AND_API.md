# MCP & HTTP API Reference

`ao` exposes **34 MCP tools**, **3 MCP resources**, **1 MCP prompt** (over Streamable HTTP `POST /mcp` and `ao mcp` stdio), plus **40 REST/SSE HTTP endpoints** on `:3095`.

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

## 2. MCP Tools Reference (34 Tools)

### Governance & Pod Runtime Tools (13)

| Tool | Required Args | Optional Args | Purpose |
| :--- | :--- | :--- | :--- |
| `ao_run_gate` | `room_id` | `run_id`, `command`, `steps`, `timeout_sec` | Run a 0-token System 0 shell command or multi-step Guarded Chain (`steps: [{id, command, timeout_sec, continue_on_fail, guard: {exit_code, stdout_contains, stdout_not_contains, stdout_equals, stderr_empty, json_equals}}]`, max 16 steps), emitting SHA-256 receipts & `system0_gate` TraceSpan. |
| `ao_decision_gate` | `state`, `questions` | `room_id`, `provider`, `routes` | Run System 1 classifier (`agy_decision`, `jev`, `gemini_decision`) on structured `noul`/`choice`/`score` questions. |
| `ao_write_artifact` | `room_id`, `artifact_key`, `content_md` | `run_id`, `title`, `format`, `role`, `change_note` | Persist a new versioned deliverable artifact (`format: markdown\|html\|json\|text`, `v1`, `v2`, ...) to the War-Room. |
| `ao_add_finding` | `room_id`, `artifact_key`, `severity`, `title`, `critique_md` | `run_id`, `artifact_version`, `raised_by_role`, `raised_by_model`, `target_role`, `option_a_label`, `option_b_label` | Record a Debate finding (`HALLUCINATION`, `MUST_FIX`, `RISK`, `JUDGMENT_CALL`). |
| `ao_resolve_finding` | `finding_id`, `status` | `resolved_in_ver`, `note` | Resolve an open finding (`FIXED`, `REJECTED_WITH_REASON`, `NEEDS_HITL`). |
| `ao_request_hitl` | `room_id`, `title`, `question_md` | `run_id`, `stage_id`, `pod_ticket_id`, `conversation_id`, `context_files`, `impact_level`, `options`, `wait_sec`, `disable_auto_answer` | 3-Tier Auto-Answer + Hybrid HITL gate (`impact_level: low\|medium\|high\|irreversible`): System 0 escalation -> System 1 grounded triage -> inline wait `<= 55s` or suspend for `agy --resume`. |
| `ao_ask_human` | `room_id`, `question` | `run_id`, `stage_id`, `pod_ticket_id`, `conversation_id`, `title`, `question_md`, `context_files`, `impact_level`, `options`, `wait_sec`, `disable_auto_answer` | Context-aware Pod clarification tool wired through the exact 3-Tier Auto-Answer -> Hybrid HITL funnel. |
| `ao_poll_steer` | `room_id` | — | Drain queued human live-steer instructions sent from the Web UI or `ao_steer_run`. |
| `ao_post_message` | `room_id`, `summary_md` | `run_id`, `role`, `badge`, `message_kind` | Post a progress or status card into the War-Room Feed. |
| `ao_get_shared_context` | `room_id` | `neutral` | Read `@pm` Shared Context (`neutral=true` returns `neutral_md` without author framing). |
| `ao_update_shared_context` | `room_id`, `summary` | `agreed_decisions`, `next_handoff` | Update `@pm` Shared Context version and broadcast `shared_context.updated`. |
| `ao_list_evidence` | `room_id` | — | List grounded evidence items attached to a War-Room. |
| `ao_read_evidence` | `room_id`, `ev_key` | — | Read a specific evidence item by `ev_key`. |

### Studio, Discovery & Control-Plane Tools (21)

| Tool | Required Args | Optional Args | Purpose |
| :--- | :--- | :--- | :--- |
| `ao_list_models` | — | — | Probe live `agy models` (with `supportsPlanner`/`supportsExecutor` capabilities), `hostOrchestratorDefaults`, host status, and System 1/2 backends. |
| `ao_list_playbooks` | — | `repo_path` | List embedded, global (`~/.ao/playbooks`), and project-native playbooks. |
| `ao_get_playbook` | `id` | `repo_path` | Fetch full `ao/v1` playbook JSON by ID. |
| `ao_list_archetypes` | — | — | List the 6 built-in Pod Archetypes and their prompts/defaults. |
| `ao_list_skills` | — | `repo_path` | List embedded, global (`~/.ao/skills`), host (`~/.gemini/config/skills`), and project (`.agents/skills`) skills. |
| `ao_inspect_project` | `repo_path` | — | Scan repo stack (`go`, `node/typescript`, `rust`, `python`, `dotnet`), suggested verify commands, git state, and existing `.agents/`/`.ao/`. |
| `ao_setup_project` | `repo_path`, `playbook_yaml` | `custom_skills` | Atomically write `<repo>/.ao/playbook.yaml`, `<repo>/.agents/agents/<role>/agent.md`, custom skills, update `.git/info/exclude`, and hot-reload server. |
| `ao_upsert_playbook` | `yaml` | `repo_path` | Validate and save a global or `<repo>/.ao/playbook.yaml` playbook. |
| `ao_delete_playbook` | `id` | — | Delete a custom global playbook from `~/.ao/playbooks/`. |
| `ao_upsert_skill` | `slug`, `content_md` | `repo_path` | Write `SKILL.md` globally or into `<repo>/.agents/skills/<slug>/SKILL.md`. |
| `ao_import_host_skill` | `slug` | `repo_path` | Copy a skill from `~/.gemini/config/skills/<slug>` into `~/.ao/skills` or `<repo>/.agents/skills`. |
| `ao_import_workmesh` | `yaml` | `save_global`, `repo_path` | Convert a Workmesh YAML playbook into `ao/v1` and optionally save it. |
| `ao_create_room` | `playbook_id`, `title` | `repo_path`, `workspace_mode`, `vars` | Create a new War-Room linked to a playbook, repository, and optional template `vars` (`{{vars.*}}`). |
| `ao_attach_session` | — | `room_id`, `playbook_id`, `repo_path`, `title`, `conversation_id` | Attach an active interactive `agy` conversation to a War-Room (2-way sync). |
| `ao_start_run` | `room_id` | `prompt` | Start executing a War-Room DAG under System 0-1-2 supervision. |
| `ao_steer_run` | `room_id`, `note` | — | Inject live steer into active `agy` stdin `stream-json` (and queue for `ao_poll_steer`). |
| `ao_get_room` | `room_id` | — | Fetch complete `RoomDetail` (tickets, guardrails, HITL checkpoints, messages, artifacts, findings). |
| `ao_list_rooms` | — | — | List all War-Rooms. |
| `ao_analyze_run` | `room_id` | `run_id` | Run 0-token Trace KPI & Bottleneck analysis (`wallTimeMs`, `parallelSpeedup`, `bypassedLlmCalls`, `guardrailBlockCount`, bottlenecks). |
| `ao_analyze_playbook` | `playbook_id` | `limit` | Aggregate cross-run `Tokens/task (k)`, cache hit rate, waste tokens, bypassed LLM calls, per-role breakdown, and tuning hints for a playbook. |
| `ao_get_run_trace` | `room_id` | `run_id` | Fetch raw `TraceSpan` waterfall rows for a room run. |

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

### Named SSE Events (21)

`room.message`, `room.status`, `shared_context.updated`, `attempt.delta`, `transcript.step`, `pod.started`, `guardrail.report`, `artifact.saved`, `stage.started`, `stage.finished`, `watch.tick`, `watch.triggered`, `watch.timed_out`, `run.completed`, `run.failed`, `run.waiting_hitl`, `hitl.requested`, `hitl.resolved`, `hitl.resumed`, `hitl.auto_answered`, `hitl.overridden`.
