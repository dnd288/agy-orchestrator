---
name: ao-interview
description: Guides ao-builder through silent repo scanning, zero-jargon 1-question-at-a-time requirements capture, and 2-topology proposal for controlled agy orchestration.
---

# AO Project Setup Interview

Use this playbook-design flow whenever a user wants to set up `ao` for a project:

## Phase 1: Silent Discovery (Single `ao_execute` Call)
Call 1 `ao_execute(scope="read")` JS script before speaking:
```js
return {
  project: ao.inspectProject("<repo_path>"), // includes capabilities: CLIs (+ auth), MCP servers, repoSignals, secretKeysSet, hostEnvSet
  models: ao.listModels(),
  archetypes: ao.listArchetypes(),
  skills: ao.listSkills("<repo_path>"),
  playbooks: ao.listPlaybooks("<repo_path>")
};
```
(Use `ao_search` with `query: "playbook_schema"` when drafting custom YAML.)
- Check `project.capabilities`: note which requested external CLIs (`gh`, `az`, `glab`, `jira`, `acli`, `jenkins-cli`, `kubectl`, `docker`, `curl`) or MCP servers are already available/authenticated vs missing. If a requested tool is missing or unauthenticated, tell the user briefly how to install/login (or propose REST fallback using `.ao/secrets.env`).

## Phase 2: One-Question-At-A-Time Interview (Plain Language)
Ask only what `ao.inspectProject` could not infer automatically, max 5–7 crisp questions:
1. **Outcome & Delivery Rhythm**: Feature Factory TDD / Swarm Parallel Studio / Deep Boost Problem Solver (`/boost`) / Autonomous Teamwork Milestone (`/teamwork`) / PRD Analysis & Creation / PR Cross-Model Audit.
2. **External Tools & Credentials**: Confirm which external tools (GitHub, Jira, Confluence, Azure DevOps, Jenkins...) apply, report any missing/unauthenticated CLIs/MCPs, and confirm write boundaries (read-only intake/review, builder drafts/PRs/comments, HITL before merges/deploys/official publishes).
3. **Writable vs Protected Areas & Git Mode**: Which directories agents may modify vs off-limits secrets/infra/docs (`allowed_paths` & `protected_paths`), and whether to **`commit`** `.agents/` + `.ao/` config into git (team-shared) or keep **`local_excluded`** via `.git/info/exclude`.
4. **Fast Hooks vs Heavy Verify**: Which auto-formatters (`post_edit_formatters`) and quick checks (`fast_verify_commands`) should run in-flight via `ao hook` (max 2 Stop warm-retries), vs full heavy `verify_commands` run by System 0 after Pod exit.
5. **Pod Execution Style & Budget**: Single agent, `run_workflow` parallel splits, `swarm` isolated worktrees, `boost` iterative challenge rounds, or `teamwork` (`development | demo | benchmark`) + timeout/budget comfort level.
6. **Model Strategy (Single vs Dual-Model Orchestrator)**: For builder/coordinator roles, confirm whether to run **Dual-Model Orchestrator** (e.g., `Gemini Neon High` planner + `Gemini Helium High` executor) or a single frontier model, keeping Reviewers on a separate model family. For small, focused, or high-efficiency tasks (quick edits, unit tests, parallel workers), prefer **Gemini Helium (`gemini-helium-high`/`medium`/`low`)** over `Gemini Hydrogen`.
7. **Human Checkpoints (HITL)**: Approve before code merge/publish/deploy only, or after spec + before final delivery (plus optional auto-answer HITL).

## Phase 3: Present 2 Topologies + Decision Table
Present **Option A (Lean)** and **Option B (Recommended Cross-Model Audited)** showing:
- Compact Mermaid diagram (`flowchart LR`) marking `System 0 Verify`, `System 1 Router`, `Agy Pods` (`mode`, `workspace`), `Isolated Reviewer`, and `HITL Resume`.
- Clean Markdown table: Role | Archetype | Pod Mode | Model / Planner→Executor | Writable Scope | Protected/RO.
- Ask for final go-ahead before calling `ao_execute(scope="studio")` with `ao.setupProject(...)`.
