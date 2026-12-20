---
name: ao-operate
description: Launch, attach, live-steer, inspect guardrails, resolve HITL checkpoints, and diagnose Trace Waterfall telemetry for agy-orchestrator runs.
---

# AO Run Operation & Telemetry Optimization

## Starting or Attaching Runs
- **Start from AO Control Plane**: call `ao_create_room` + `ao_start_run` with `playbook_id`, `repo_path`, and task prompt. Return the live War-Room link `http://127.0.0.1:3095/?room=<roomId>`.
- **Sync Current `agy` Chat Session (2-Way Entrypoint)**: call `ao_attach_session` passing `room_id` (or `playbook_id` + `repo_path`) and `conversation_id` so governance gates (`ao_run_gate`, `ao_request_hitl`, `ao_write_artifact`) and diff/trace cards stream live to Web UI `:3095`.

## Live Steering & Hybrid HITL
- Push mid-flight priority corrections with `ao_steer_run` (delivered immediately via stdin `--input-format stream-json` or queued for `ao_poll_steer`).
- Inside `agy` Pods, ask human sign-off via `ao_request_hitl`. If answered within ~45s it resumes inline; otherwise `ao` suspends cleanly at `WAITING_HITL` and automatically resumes the exact session via `agy --resume <conversationId>` when the user approves in Web UI.

## Post-Run Trace & Guardrail Audit
After any run completes or fails:
1. Call `ao_analyze_run`, `ao_get_run_trace`, and `ao_analyze_playbook` (for cross-run `Tokens/task (k)`, waste tokens, bypassed LLM calls, and role bottleneck trends across rooms).
2. Inspect:
   - **Guardrail Blocks**: scope violations rolled back by System 0 or failed Zero-Trust `verify_commands`.
   - **Waste Spans & Retries**: repeated Pod failures or tight timeouts.
   - **Model ROI & Subagent Fan-Out**: check whether parallel splits in `workflow`/`swarm` pods actually reduced wall time, and whether slow multi-command checks can move into `ao_run_gate` Guarded Chains (`steps`).
3. Propose targeted tightening (split disjoint `allowed_paths`, raise/lower `max_subagents`, swap reviewer or Gemini Helium executor model) and update `.ao/playbook.yaml`.
