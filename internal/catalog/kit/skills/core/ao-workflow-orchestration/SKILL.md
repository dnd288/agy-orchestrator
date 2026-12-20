---
name: ao-workflow-orchestration
description: Guides ao workflow pods executing or authoring bounded Python run_workflow scripts with phase/parallel/pipeline/agent primitives and ao MCP governance checks.
---

# AO Workflow Pod Orchestration

When a Pod runs with `mode: workflow`, Go System 2 generates a bounded workflow script (`.ao/workflows/<stage>.py`) and compiles subagent definitions in `.agents/agents/`.

## Safe Parallelism & Staged Pipelines
1. **Use `run_workflow` for Fan-Out / Multi-Step DAGs**:
   - Check `.ao/workflows/<stage>.py` when provided; execute or extend it cleanly.
   - Only run `parallel(...)` subagents (`workspace="share"`) when tasks target **strictly disjoint directories** (e.g., `backend/` vs `frontend/` vs `docs/`).
   - Keep dependent handoffs sequential via `pipeline(...)` or ordered `phase(...)` blocks.

2. **Pass Pod Contract Boundaries to Every Child Agent**:
   - Every `agent(...)` call in `run_workflow` MUST state its exact sub-scope (within the parent Pod's `allowed_paths`) and remind the child never to touch `protected_paths`.

3. **Aggregate & Verify Before Exit**:
   - Integrate or inspect changes from isolated workspaces cleanly, run `ao_run_gate` or targeted tests once after integration, and persist the consolidated output via `ao_execute(scope="pod", ...)` calling `ao.writeArtifact(...)`.
