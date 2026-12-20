---
name: ao-delivery-report
description: Executes final fresh build/test/live runtime smoke checks and generates crisp Markdown + standalone HTML View Reports before human HITL approval.
---

# AO Delivery & Live Verification Report

Execute this protocol in the **Final Verifier Pod** right before the human `hitl_gate`:

1. **Fresh Head Verification (Never Cite Stale Results)**:
   - Confirm `git status` is clean of scratch/runtime artifacts (no leaked `.ao/runtime/` or untracked debug junk).
   - Execute full build/test suite fresh via shell or `ao_run_gate` and record exact exit codes and counts.
   - If the project exposes an HTTP server / CLI / web UI, run a **brief live smoke test** (boot cleanly in subshell with `trap cleanup EXIT`, hit live health/API routes, verify response).

2. **Dual Executive View Report**:
   - Produce a concise Markdown summary artifact via `ao_execute(scope="pod", ...)` calling `ao.writeArtifact({key: "final_delivery_report", contentMd: ...})` covering:
     - Verdict (`PASS` / `FAIL`) & Acceptance Criteria checklist (`AC-01..AC-0N`)
     - Exact file paths changed (`git diff --stat`)
     - Fresh test & live smoke test results
     - Summary of Cross-Model Reviewer findings resolved vs open
     - 1–2 commands for the user to inspect/run locally
   - When HTML export is desired, write a clean self-contained HTML summary (no external CDN dependencies) alongside the report.
   - Never spam `[ev:...]` tokens.
