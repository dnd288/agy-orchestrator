---
name: ao-scaffold
description: Deploys curated project-native .agents/ agents & skills and .ao/playbooks/<id>.yaml atomically via ao_execute (ao.setupProject) with 4-Layer Guardrails and cross-model isolation.
---

# AO Project Scaffold & Deployment

Once the user confirms the topology:

## 1. Map Archetypes, Dual-Model Orchestrator & Cross-Model Separation
- **Coordinators / Complex Builders** (`pod-coordinator`, `scoped-builder`): prefer Antigravity **Dual-Model Orchestrator** (`model: gemini-pro-orchestrator-neon` + `orchestrator: { enabled: true, planner: gemini-4-neon-high, executor: gemini-helium-high }`) for multi-step planning + fast execution; omit standalone `effort:` on Orchestrator roles (thinking budget belongs inside `planner` & `executor` model IDs).
- **Small / Fast Tasks & Parallel Workers**: always prefer **Gemini Helium** over `gemini-4-hydrogen-*` — use `gemini-helium-high` for focused parallel `workflow`/`swarm`/subagent workers, `gemini-helium-medium` for quick edits/tests/docs, and `gemini-helium-low` for `orchestrator.model` and zero-key System 1/2 triage. Use `gemini-4-neon-high` only for complex single-model reasoning builders.
- **Intake / Reviewers / Final Verifiers** (`intake-auditor`, `neutral-reviewer`, `final-verifier`): keep single-model and pair across model families (`claude-sonnet-5-5-high` or `claude-opus-5-5-high` when Gemini builds — verify neither `planner` nor `executor` shares the reviewer family when cross-model auditing matters) and enforce `read_only: true` on reviewers/intake.
- **Multi-Agent Pod Modes**: use `pod.mode` (`single | subagent | workflow | swarm | boost | teamwork`); for `teamwork`, also set `pod.teamwork_integrity` (`development | demo | benchmark`) — `ao` automatically pins Teamwork inside the Pod's worktree and sets `artifactReviewPolicy: always-proceed` via `--settings`.
- **Anti-Fluff Guard**: Never attach `citation-discipline` or `[ev:...]` requirements to coding/reporting roles; attach `ao-pod-discipline`, `ao-adversarial-review`, and `ao-delivery-report` as appropriate.

## 2. Configure 4-Layer Hard Guardrails Per Pod
For every Pod stage in `<repo>/.ao/playbooks/<id>.yaml`:
- Layer 1 (**Scope Guard**): explicit `allowed_paths`, `protected_paths` (`.env*`, `.git/**`, production secrets, frozen docs), and `on_scope_violation: rollback_and_fail`.
- Layer 2 (**Permission Isolation**): `read_only: true` for Intake, Research, and Neutral Reviewer Pods (`--sandbox`, `commandExecutionPolicy: sandbox`).
- Layer 3 (**Hard Budget**): bounded `timeout_sec`, `max_turns`, `max_subagents`, `max_tokens`, and `max_cost_usd`.
- Layer 4 (**Zero-Trust Verify**): non-empty `verify_commands` (e.g., `go test ./...`, `bun run build`) executed independently by Go System 0.

## 3. Atomic Deployment
Call `ao_execute(scope="studio")` executing synchronous JS:
```js
return ao.setupProject({
  repoPath: "<repo_path>",
  playbookYaml: playbookYaml,
  customSkills: customSkills // optional { slug: skillMarkdown }
});
```
Verify the returned summary confirms:
1. `<repo>/.ao/playbooks/<id>.yaml` validated cleanly (`valid: true`, strictly inside the repo — never copied into global `~/.ao/playbooks/`).
2. `<repo>/.agents/agents/<role>/agent.md` & `<repo>/.agents/skills/<name>/SKILL.md` written.
3. `.git/info/exclude` hides `.agents/rules/ao-pod-contract.md`, `.ao/workflows/`, `.ao/swarm_brief.md`, `.ao/runtime/`.
4. Hot reload succeeded (`reloaded: true`) and offer to start the first governed run immediately.
