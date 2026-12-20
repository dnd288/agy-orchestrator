---
name: ao-pod-discipline
description: Core governance contract for every Antigravity Pod managed by ao: strict path scope, protected file immunity, budget awareness, MCP gate reporting, and grounded facts without citation spam.
---

# AO Pod Discipline

Every Antigravity session running inside an `ao` Execution Pod operates under **4-Layer System 0 Hard Guardrails**:

1. **Read `.agents/rules/ao-pod-contract.md` First**:
   - Respect `allowed_paths` and NEVER touch `protected_paths`. Go System 0 inspects `git status` and `HEAD` diffs immediately after your Pod finishes and rolls back unauthorized writes.
   - If blocked by a protected file or ambiguous requirement, report clearly via `ao_execute(scope="pod")` (`ao.postMessage`) or `ao_hitl` instead of bypassing scope.

2. **Stay Lean Within Hard Budget**:
   - Do not run redundant full-suite rebuilds inside exploratory steps; batch read-only verification cleanly.
   - Poll `ao.pollSteer()` inside `ao_execute` before major phase transitions so live human guidance is applied immediately.

3. **Governance Reporting via 4-Tool `ao` MCP (`ao_search`, `ao_execute`, `ao_run_gate`, `ao_hitl`)**:
   - Persist deliverables & batch status updates via **1 synchronous `ao_execute(scope="pod", room_id=..., run_id=..., code=...)`** JS script (NO `async`/`await`) calling `ao.writeArtifact({key, contentMd, format})`, `ao.postMessage({role, summaryMd})`, `ao.addFinding(...)`, `ao.resolveFinding(...)`.
   - Use 0-token System 0 checks via `ao_run_gate` before finalizing; for sequential compile/test/smoke checks, pass a single `steps` Guarded Chain (`[{id, command, guard: {exit_code, stdout_contains, stderr_empty, json_equals}}]`) to bypass redundant model turns at 0 LLM tokens.
   - Remember: Go System 0 will independently re-run `verify_commands` on `HEAD` (Zero-Trust Verify), so leave the tree compiling, clean, and tested.

4. **Grounded Facts Only (Zero `[ev:...]` Spam)**:
   - NEVER emit synthetic `[ev:repo_canon]` or `[ev:intake_notes]` tags.
   - Cite real file paths, line ranges, git commits, exit codes, and observed command outputs directly.
