# Playbooks (`ao/v1`), Archetypes & Skills

`ao` supports both **chat-first project setup** (`agy --agent ao-builder` calling `ao_execute(scope="studio")` -> `ao.setupProject`) and **declarative `ao/v1` YAML playbooks** validated strictly before execution.

---

## 1. Playbook & Agent Resolution Order

`playbook.LoadCatalog` (`internal/playbook/loader.go`) merges playbooks in three precedence layers (highest wins on matching `id`):

1. **Embedded Core Kit** (`internal/catalog/kit/playbooks/`): `controlled-feature-factory`, `swarm-studio-audited`, `deep-boost-orchestrator`
2. **Global Playbooks** (`~/.ao/playbooks/*.yaml`): custom user playbooks and imported recipes
3. **Project-Native Overlay** (`<repo>/.ao/playbooks/*.yaml` + legacy `<repo>/.ao/playbook.yaml`): project-owned System 0-1-2 orchestration & guardrails (resolved repo-first at runtime by `Engine.GetPlaybookForRepo`; never copy project-specific playbooks into global `~/.ao/playbooks/`)

When resolving roles (`ResolveRole`):
- If a role sets `archetype`, it inherits missing `model`, `orchestrator`, `read_only`, `skills`, and `Soul` from `~/.ao/archetypes/<archetype>/agent.md`.
- If `<repo>/.agents/agents/<role>/agent.md` exists, its `Soul`, `model`, `orchestrator`, and `skills` overlay the role automatically.
- If `orchestrator.enabled` (or `planner`/`executor` or `model: gemini-pro-orchestrator-*`) is set, `NormalizeDefaults` pins `model` to `gemini-pro-orchestrator-neon` (or `gemini-pro-orchestrator`) and clears standalone `effort`.
- Legacy `citation-discipline` (`[ev:...]`) is automatically stripped from `role.Skills` by `NormalizeDefaults`.

### Runtime Git Hygiene

`ao_execute` (`ao.setupProject`) writes static definitions cleanly (`<repo>/.ao/playbook.yaml`, `<repo>/.agents/agents/<role>/agent.md`, `<repo>/.agents/skills/<slug>/SKILL.md`), while `EnsureGitInfoExclude` hides ephemeral runtime artifacts (`.agents/rules/ao-pod-contract.md`, `.ao/workflows/`, `.ao/swarm_brief.md`, `.ao/artifacts/`, `.ao/runtime/`) via `.git/info/exclude`.

---

## 2. `ao/v1` Playbook YAML Schema

### Top-Level Fields

```yaml
api_version: ao/v1                 # Required ("ao/v1")
id: my-controlled-factory          # Unique playbook slug
name: My Controlled Factory
description: Optional summary
workspace_mode: git_worktree       # git_worktree | project_dir | scratch_ro

orchestrator:                      # @pm Context Curator & System 1/2 light model config
  enabled: true                    # default: true
  model: gemini-helium-low         # Preferred over gemini-4-hydrogen-* for light triage/workers
  max_context_bytes: 16384
  timeout_ms: 25000

shared_context:
  enabled: true
  max_bytes: 16384
  initial_seed_md: |
    Keep edits scoped to allowed_paths and verify tests on HEAD.

hitl:                              # Optional 3-tier Auto-Answer HITL overrides
  enabled: true                    # default: true
  confidence_threshold: 0.85       # default: 0.85 (requires non-empty evidence_quote)
  max_auto_answers_per_stage: 2    # default: 2
  extra_escalation_terms: []       # Additional substrings triggering Tier 1 human escalation
  provider: auto                   # auto | agy_decision | jev | gemini_decision

roles:
  coordinator:
    archetype: pod-coordinator
    label: Pod Coordinator (Orchestrator)
    mention: "@coordinator"
    model: gemini-pro-orchestrator-neon
    orchestrator:                  # Optional Dual-Model Orchestrator (--settings per session)
      enabled: true
      planner: gemini-4-neon-high  # Gemini Neon/Carbon or Claude Opus
      executor: gemini-helium-high # Gemini Helium (preferred), Neon, or Claude Sonnet
    skills: [ao-pod-discipline, ao-workflow-orchestration]

  <role_id>:
    archetype: scoped-builder      # intake-auditor | pod-coordinator | scoped-builder | neutral-reviewer | final-verifier | domain-researcher
    label: Scoped Builder
    mention: "@builder"
    model: gemini-helium-high      # Small/fast default: gemini-helium-*; complex single-model: gemini-4-neon-high
    effort: high                   # none | low | medium | high | xhigh | max (single-model without suffix only; omitted on Orchestrator)
    read_only: false
    skills: [ao-pod-discipline]
    can_write_artifacts: [impl_notes]
    soul: |                        # Optional role prompt override
      Focus strictly on internal/ packages.

stages:
  - ...
```

---

## 3. All 8 Stage Kinds

| Stage `kind` | Purpose | Key Fields |
| :--- | :--- | :--- |
| **`pod`** | Execute a bounded `agy` Pod (`single`, `subagent`, `workflow`, `swarm`, `boost`, or `teamwork`) | `role` or `tasks`, `when`, `produces_artifact`, `pod` (`mode`, `workspace`, `teamwork_integrity`, `worker_roles`, `max_retries`, `guardrails`), `prompt` |
| **`watch`** | Run a `0`-token System 0 async polling gate (`executeWatchStage`) with SHA-256 deduplication | `when`, `watch` (`command`, `interval`, `timeout`, `command_timeout`, `max_polls`, `item_key_path`, `trigger_when`, `mode`, `on_timeout`, `on_trigger`, `filter_prompt`, `filter_provider`), `max_loops` |
| **`command_gate`** | Run a 0-token System 0 shell command | `when`, `cmd`, `timeout_sec`, `on_pass`, `on_fail` |
| **`decision_gate`** | Classify state via System 1 (`agy_decision`, `jev`, `gemini_decision`) and branch | `when`, `provider`, `state_from`, `allow_long_context`, `questions` (`noul` \| `choice` \| `score`), `routes` (`when`, `goto`, `default`) |
| **`review_loop`** | Isolated Cross-Model Review loop with `neutral_md` + author revision | `when`, `max_loops` (`1..25`), `reviewer_role`, `author_role`, `target_artifact`, `trigger_loop_on_severities` |
| **`loop_group`** | Bounded nested stage group | `when`, `max_loops` (`1..25`), `stages` (`[]Stage`) |
| **`supervisor`** | Go System 2 Lead coordinating bounded worker Pods + optional System 1 `decision_router` | `when`, `lead_role`, `lead_harness` (`auto` \| `native_go` \| `agy`), `allowed_workers`, `max_turns` (`<=10`), `max_delegations` (`<=24`), `max_parallel_workers` (`<=8`), `decision_router`, `pod` |
| **`hitl_gate`** | Pause run for explicit Human-In-The-Loop sign-off / worktree merge | `when`, `auto_verify_diff_on_mention`, `requires_explicit_approval_for` (e.g. `[local_merge]`) |

*(Any stage may declare `when:` using deterministic `gate.EvaluateExpr`, e.g., `when: "exists(vars.pr_number) && vars.pr_number != ''"` — evaluating to `false` cleanly marks the stage `SKIPPED`.)*

### `pod` Block & 4-Layer `guardrails`

```yaml
pod:
  mode: workflow                   # single | subagent | workflow | swarm | boost | teamwork
  workspace: share                 # inherit | share | branch
  teamwork_integrity: development  # development | demo | benchmark (when mode == teamwork)
  worker_roles: [builder]
  max_retries: 2
  guardrails:
    read_only: false
    allowed_paths: ["internal/**", "cmd/**"]
    protected_paths: [".env*", "*.pem", "*.key", "secrets*"]
    on_scope_violation: rollback_and_fail   # rollback_and_fail | fail
    timeout_sec: 900
    max_turns: 8
    max_subagents: 4
    max_tokens: 250000
    max_cost_usd: 2.50
    verify_commands: ["go test ./..."]
    fast_verify_commands: ["go vet ./..."]
    max_stop_retries: 2
    require_clean_git: false
```

Roles also support optional `env_vars: [...]` (injecting only declared keys from gitignored mode-`0600` `<repo>/.ao/secrets.env`, auto-redacted across traces/UI) and `required_tools: [...]`.

### `watch` Block (0-Token Polling)

```yaml
- id: wait_pr_feedback
  kind: watch
  when: "exists(vars.pr_number) && vars.pr_number != ''"
  watch:
    command: "gh pr view {{vars.pr_number}} --json reviews,statusCheckRollup"
    interval: 30s                  # default: 30s
    timeout: 4h                    # default: 4h
    command_timeout: 15s           # default: 15s (PGID SIGKILL on hang)
    max_polls: 480                 # default: 480 (0..100000)
    item_key_path: "reviews.#.id"  # gjson-lite array path for SHA-256 item deduplication
    trigger_when: "len(new_items) > 0 || statusCheckRollup.state == 'FAILURE'"
    mode: once                     # once | loop (re-spawns downstream per new event batch)
    on_timeout: suspend            # suspend | fail | skip
    on_trigger: fix_feedback       # optional downstream jump stage id
    filter_prompt: ""              # optional System 1 pre-filter before waking Pod
    filter_provider: auto          # auto | agy_decision | jev | gemini_decision
```

When `trigger_when` returns `true` (using `len()`, `contains()`, `exists()`, and payload keys), `ao` writes the compact new delta into `.ao/artifacts/<stage_id>_delta.json` and checkpoints `watch_cursors` in SQLite WAL for crash-safe resumption.

### Prompt & Watch Template Variables (`internal/runtime/template.go`)

Available inside stage `prompt` and `watch.command` blocks (expanded **after** workspace/worktree preparation):
- `{{room.id}}`, `{{room.title}}`, `{{room.playbook_id}}`
- `{{room.repo_path}}`, `{{room.worktree_path}}`, `{{room.branch_name}}`, `{{room.base_branch}}`
- `{{vars.<key>}}` — template variables provided via `POST /api/rooms` or `ao.createRoom`
- `{{artifact.<artifact_key>}}` — injects the latest stored Markdown for `<artifact_key>` (`prompt` only)

---

## 4. Native Multi-Slice DAG Loops

`executeDAG` supports both backward jumps (`on_pass` / `on_fail` / `decision_gate` `goto` targeting an earlier stage) and forward skips:
- Backward jumps track `stageID->targetID` iterations up to stage `max_loops` (default `5`, validated cap `MaxAllowedLoops = 25`), reset the full `[targetIdx..curIdx]` range + `CompletedNodes`, and persist fresh artifact versions (`v2`, `v3`, ...).
- Forward jumps (`targetIdx > curIdx + 1`) automatically mark skipped intermediate stages so dependent downstream gates unlock cleanly.

---

## 5. Built-In Archetypes & Skills

### 6 Pod Archetypes

| Archetype | Default Model | Policy | Core Role |
| :--- | :--- | :--- | :--- |
| `intake-auditor` | `gemini-4-carbon-high` | `sandbox` | Read-only scope lock & `acceptance_contract` author |
| `pod-coordinator` | `gemini-4-neon-high` | `auto` | Bounded `workflow` / `swarm` / `subagent` coordinator |
| `scoped-builder` | `gemini-4-neon-high` | `auto` | Path-restricted implementation engineer |
| `neutral-reviewer` | `claude-sonnet-5-5-high` | `sandbox` | Bias-isolated Cross-Model adversarial critic |
| `final-verifier` | `claude-sonnet-5-5-high` | `auto` | Final `HEAD` test/smoke verifier & delivery report author |
| `domain-researcher` | `gemini-4-carbon-high` | `sandbox` | Read-only specification & codebase researcher |

### 8 Bundled Skills

| Category | Skill | Purpose |
| :--- | :--- | :--- |
| Meta | `ao-interview` | Silent 1-call `ao_execute` repo/catalog scan + zero-jargon 1-question interview + 2-topology proposal |
| Meta | `ao-scaffold` | Atomic `<repo>/.ao/` & `<repo>/.agents/` deployment via `ao_execute(scope="studio")` (`ao.setupProject`) |
| Meta | `ao-operate` | Room launch, live steer, guardrail diagnosis, HITL handling, and `ao.analyzeRun`/`ao.analyzePlaybook` tuning |
| Core | `ao-pod-discipline` | Scope discipline, protected paths, budget awareness, 4-tool Code Mode MCP reporting, anti-fluff factual citations |
| Core | `ao-workflow-orchestration` | Bounded Python `run_workflow` scripts (`phase`, `parallel`, `agent`, `type_name`) |
| Core | `ao-swarm-coordination` | `share`/`branch` swarm isolation, model pinning, verbatim contract injection, `ao exec` parity, merge-before-kill |
| Core | `ao-adversarial-review` | Neutral diff inspection and structured `ao.addFinding` verdicts via `ao_execute(scope="pod")` |
| Core | `ao-delivery-report` | Fresh test/smoke verification and executive delivery summaries before HITL |

---

## 6. Validation Rules (`internal/playbook/validator.go`)

`ao validate` (and `ParseAndValidate`) strictly enforces:
- `api_version` empty or `"ao/v1"`; `workspace_mode` in `scratch_ro | project_dir | git_worktree`
- No duplicate stage IDs; all `depends_on` references exist and form an **acyclic** dependency graph
- `role.orchestrator.planner` and `role.orchestrator.executor` must NOT themselves be orchestrator models
- `role.fallback_models` normalized & deduplicated (auto-fallback chain used by System 0 Quota Circuit-Breaker)
- `pod.guardrails.subagent_policy` in `hard | warn`; `soft_wrapup_pct` in `-1`, `0` (default `80`), or `50..95`
- `batch.on_merge_conflict` in `pause_item | skip_merge | resolve_pod`; `batch.resolver_role` must reference a defined role; supports `ignored_overlap_paths`, `merge_commit_template`, and `post_merge_verify`
- `pod.mode` in `single | subagent | workflow | swarm | boost | teamwork`, and `pod.teamwork_integrity` in `development | demo | benchmark`
- `command_gate.cmd` non-empty and free of destructive commands (`git push --force`, `git push -f`, `rm -rf /`, `git reset --hard`)
- `watch` validation: `watch.command` passes `IsReadOnlyWatchCommand`, positive `interval`/`timeout`/`command_timeout`, `max_polls` in `0..100000`, `mode` in `once | loop`, `on_timeout` in `suspend | fail | skip`, valid non-self `on_trigger`, and non-empty `trigger_when`
- `hitl` bounds: `confidence_threshold` in `0..1`, `max_auto_answers_per_stage >= 0`
- `review_loop` and `loop_group` `max_loops` in `1..25`
- `supervisor` bounds: `max_turns` `0..10`, `max_delegations` `0..24`, `max_parallel_workers` `0..8`, `lead_role` not inside `allowed_workers`
- Valid `decision_gate` questions (`noul`, `choice` with >=2 options, `score` with 2..10 items)

---

## 7. Importing Workmesh Playbooks (`import-workmesh`)

Convert legacy Workmesh YAML playbooks into Antigravity-native `ao/v1` via CLI (`ao import-workmesh`), MCP (`ao_execute(scope="studio")` -> `ao.importWorkmesh`), or `POST /api/settings/import-workmesh`:
- Maps `sequential` stages -> `pod (mode: single, workspace: inherit)` with `ProtectedPaths` and `rollback_and_fail`
- Maps `parallel` stages -> `pod (mode: workflow, workspace: share)` with `WorkerRoles`
- Maps `supervisor` stages (`lead_harness: cli` -> `auto`) -> `supervisor` with `pod (mode: swarm, workspace: share)`
- Rebinds legacy role profiles (`codex`, `claude`, etc.) onto `agy` models and archetypes, renames `adversarial-reviewer` / `delivery-report-vi` -> `ao-adversarial-review` / `ao-delivery-report`, and strips `citation-discipline`
