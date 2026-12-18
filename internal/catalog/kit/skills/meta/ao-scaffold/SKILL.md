---
name: ao-scaffold
description: Deploys curated project-native .agents/ agents & skills and .ao/playbook.yaml atomically via ao_setup_project with 4-Layer Guardrails and cross-model isolation.
---

# AO Project Scaffold & Deployment

Once the user confirms the topology:

## 1. Map Archetypes & Cross-Model Separation
- **Builders / Coordinators** (`pod-coordinator`, `scoped-builder`): pair with Gemini family (`gemini-4-neon-high` or `gemini-4-neon-xhigh`).
- **Intake / Reviewers / Final Verifiers** (`intake-auditor`, `neutral-reviewer`, `final-verifier`): pair across model families (`claude-sonnet-5-5-high` or `claude-opus-5-5-high` when Gemini builds) and enforce `read_only: true` on reviewers/intake.
- **Anti-Fluff Guard**: Never attach `citation-discipline` or `[ev:...]` requirements to coding/reporting roles; attach `ao-pod-discipline`, `ao-adversarial-review`, and `ao-delivery-report` as appropriate.

## 2. Configure 4-Layer Hard Guardrails Per Pod
For every Pod stage in `<repo>/.ao/playbook.yaml`:
- Layer 1 (**Scope Guard**): explicit `allowed_paths`, `protected_paths` (`.env*`, `.git/**`, production secrets, frozen docs), and `on_scope_violation: rollback_and_fail`.
- Layer 2 (**Permission Isolation**): `read_only: true` for Intake, Research, and Neutral Reviewer Pods (`--mode plan --sandbox`).
- Layer 3 (**Hard Budget**): bounded `timeout_sec`, `max_turns`, `max_subagents`, `max_tokens`, and `max_cost_usd`.
- Layer 4 (**Zero-Trust Verify**): non-empty `verify_commands` (e.g., `go test ./...`, `bun run build`) executed independently by Go System 0.

## 3. Atomic Deployment
Call `ao_setup_project` with:
- `repo_path`, `playbook` (`ao/v1` YAML/JSON), `roles` (custom SOUL instructions + archetype inheritance + model/effort/skills), and `custom_skills` (any repo-specific `SKILL.md`).
Verify the returned summary confirms:
1. `<repo>/.ao/playbook.yaml` validated cleanly (`valid: true`).
2. `<repo>/.agents/agents/<role>/agent.md` & `<repo>/.agents/skills/<name>/SKILL.md` written.
3. `.git/info/exclude` hides `.agents/rules/ao-pod-contract.md`, `.ao/workflows/`, `.ao/swarm_brief.md`, `.ao/runtime/`.
4. Hot reload succeeded (`reloaded: true`) and offer to start the first governed run immediately.
