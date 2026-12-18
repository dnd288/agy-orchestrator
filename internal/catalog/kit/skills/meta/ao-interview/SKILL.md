---
name: ao-interview
description: Guides ao-builder through silent repo scanning, zero-jargon 1-question-at-a-time requirements capture, and 2-topology proposal for controlled agy orchestration.
---

# AO Project Setup Interview

Use this playbook-design flow whenever a user wants to set up `ao` for a project:

## Phase 1: Silent Discovery
Call before speaking:
1. `ao_inspect_project` (`repo_path`) — detects language/stack, test/build commands, folder layout, existing `.agents/` and `.ao/playbook.yaml`.
2. `ao_list_models` — sees live Antigravity models on host (`gemini-4-neon-*`, `claude-sonnet-5-5-*`, `claude-opus-5-5-*`, etc.).
3. `ao_list_archetypes` and `ao_list_skills` — loads the 6 Pod Archetypes and 5 Core Governance Skills + host skills.

## Phase 2: One-Question-At-A-Time Interview (Plain Language)
Ask only what `ao_inspect_project` could not infer automatically, max 4–5 crisp questions:
1. **Outcome & Delivery Rhythm**: Feature Factory TDD / Swarm Parallel Studio / PR Cross-Model Audit / Bug Hunt & Fix.
2. **Writable vs Protected Areas**: Which directories agents may modify vs off-limits secrets/infra/docs (maps to Guardrail Layer 1: `allowed_paths` & `protected_paths`).
3. **Objective Truth Checks (Zero-Trust Verify)**: Exact build/test/smoke commands `ao` System 0 must run independently on `HEAD`.
4. **Pod Execution Style & Budget**: Single agent, `run_workflow` parallel splits, or `swarm` isolated worktrees + timeout/budget comfort level.
5. **Human Checkpoints (HITL)**: Approve before code merge only, or after spec + before final delivery.

## Phase 3: Present 2 Topologies + Decision Table
Present **Option A (Lean)** and **Option B (Recommended Cross-Model Audited)** showing:
- Compact Mermaid diagram (`flowchart LR`) marking `System 0 Verify`, `System 1 Router`, `Agy Pods` (`mode`, `workspace`), `Isolated Reviewer`, and `HITL Resume`.
- Clean Markdown table: Role | Archetype | Pod Mode | Model & Effort | Writable Scope | Protected/RO.
- Ask for final go-ahead before calling `ao_setup_project`.
