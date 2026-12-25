---
name: ao-operate
description: Launch, attach, live-steer, inspect guardrails, resolve HITL checkpoints, and diagnose Trace Waterfall telemetry for agy-orchestrator runs.
---

# AO Run Operation & Telemetry Optimization

## Starting or Attaching Runs
- **Start from AO Control Plane (1 `ao_execute(scope="studio")` call)**: call `const rm = ao.createRoom({playbookId, repoPath, title}); return ao.startRun({roomId: rm.roomId, prompt});` and share `http://127.0.0.1:3095/?room=<roomId>`.
- **Sync Current `agy` Chat Session (2-Way Entrypoint)**: call `ao_execute(scope="studio")` with `ao.attachSession({roomId?, playbookId?, repoPath?, conversationId})` so governance gates (`ao_run_gate`, `ao_hitl`, `ao_execute`) and diff/trace cards stream live to Web UI `:3095`.
- **Universal Work Queues & Parallel Batch Waves (0-Token System 0)**: for multi-ticket work (PRD, GitHub, Jira, Azure DevOps, Confluence), write `<repo>/.ao/queues/<name>.json` via `ao.writeQueue({repoPath, name, queue: { items: [{ id, title, source_type, source_url, playbook_id, prompt, depends_on, expected_paths, vars, status }] }})`, let the user confirm the wave plan, then call `ao.startBatch({playbookId, repoPath, queueFile, maxConcurrency, dryRun})` (works smoothly with `git_worktree`, non-git `project_dir`, and `scratch_ro`). Rooms pausing at `WAITING_HITL` release their concurrency slot so independent branches proceed while dependents wait for approval.

## Live Steering & Hybrid HITL
- Push mid-flight priority corrections via `ao_execute(scope="studio")` calling `ao.steerRun({roomId, note})` (delivered immediately via stdin `--input-format stream-json` or queued for `ao.pollSteer()`).
- Inside `agy` Pods, ask human sign-off via `ao_hitl`. If answered within ~45s it resumes inline; otherwise `ao` suspends cleanly at `WAITING_HITL` and automatically resumes the exact session via `agy --resume <conversationId>` when the user approves in Web UI.

## Post-Run Trace & Guardrail Audit
After any run completes or fails:
1. Call `ao_execute(scope="read")` to fetch `{ analysis: ao.analyzeRun({roomId}), trace: ao.getRunTrace({roomId}), playbookEff: ao.analyzePlaybook({playbookId, limit: 30}) }` (or via CLI `ao analyze --playbook <id>`).
2. Inspect:
   - **Guardrail Blocks**: scope violations rolled back by System 0 or failed Zero-Trust `verify_commands`.
   - **Waste Spans & Retries**: repeated Pod failures or tight timeouts.
   - **Model ROI & Subagent Fan-Out**: check whether parallel splits in `workflow`/`swarm` pods actually reduced wall time, and whether slow multi-command checks can move into `ao_run_gate` Guarded Chains (`steps`).
3. Propose targeted tightening (split disjoint `allowed_paths`, raise/lower `max_subagents`, swap reviewer or Gemini Helium executor model) and update `.ao/playbook.yaml`.
