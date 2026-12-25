package store

const schemaSQL = `
PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;
PRAGMA busy_timeout = 5000;

-- 1. Polymorphic Actors
CREATE TABLE IF NOT EXISTS actors (
  id                 TEXT PRIMARY KEY,
  kind               TEXT NOT NULL,
  slug               TEXT NOT NULL UNIQUE,
  display_name       TEXT NOT NULL,
  runtime_profile_id TEXT,
  created_at         TEXT NOT NULL
);

-- 2. Rooms
CREATE TABLE IF NOT EXISTS rooms (
  id                 TEXT PRIMARY KEY,
  parent_room_id     TEXT REFERENCES rooms(id) ON DELETE CASCADE,
  batch_order        INTEGER NOT NULL DEFAULT 0,
  playbook_id        TEXT NOT NULL,
  title              TEXT NOT NULL,
  status             TEXT NOT NULL,
  workspace_mode     TEXT NOT NULL DEFAULT 'project_dir',
  repo_path          TEXT,
  base_branch        TEXT DEFAULT 'main',
  branch_name        TEXT,
  worktree_path      TEXT,
  isolated_git_meta  INTEGER NOT NULL DEFAULT 0,
  external_conv_id   TEXT,
  context_meta_json  TEXT NOT NULL DEFAULT '{}',
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL
);

-- 3. Evidence Items
CREATE TABLE IF NOT EXISTS evidence_items (
  id                 TEXT PRIMARY KEY,
  room_id            TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  ev_key             TEXT NOT NULL,
  source_kind        TEXT NOT NULL,
  title              TEXT NOT NULL,
  source_url         TEXT,
  content_text       TEXT NOT NULL,
  sha256             TEXT NOT NULL,
  metadata_json      TEXT NOT NULL DEFAULT '{}',
  created_at         TEXT NOT NULL,
  UNIQUE(room_id, ev_key)
);

-- 4. Runs
CREATE TABLE IF NOT EXISTS runs (
  id                 TEXT PRIMARY KEY,
  room_id            TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  trigger_kind       TEXT NOT NULL,
  trigger_prompt     TEXT,
  status             TEXT NOT NULL,
  current_stage_id   TEXT,
  resume_cursor_json TEXT NOT NULL DEFAULT '{}',
  started_at         TEXT NOT NULL,
  finished_at        TEXT
);

-- 5. Stage Executions
CREATE TABLE IF NOT EXISTS stage_executions (
  id                   TEXT PRIMARY KEY,
  run_id               TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
  room_id              TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  stage_id             TEXT NOT NULL,
  stage_kind           TEXT NOT NULL,
  outer_loop_index     INTEGER NOT NULL DEFAULT 0,
  inner_loop_index     INTEGER NOT NULL DEFAULT 0,
  parent_stage_exec_id TEXT,
  task_summary         TEXT,
  role_id              TEXT,
  actor_id             TEXT REFERENCES actors(id),
  status               TEXT NOT NULL,
  gate_verdict_json    TEXT,
  citations_json       TEXT NOT NULL DEFAULT '[]',
  missing_cites_json   TEXT NOT NULL DEFAULT '[]',
  started_at           TEXT NOT NULL,
  finished_at          TEXT
);

-- 6. Execution Attempts
CREATE TABLE IF NOT EXISTS execution_attempts (
  id                  TEXT PRIMARY KEY,
  stage_exec_id       TEXT NOT NULL REFERENCES stage_executions(id) ON DELETE CASCADE,
  run_id              TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
  room_id             TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  attempt_number      INTEGER NOT NULL,
  profile_id          TEXT NOT NULL,
  executor_type       TEXT NOT NULL,
  model_name          TEXT,
  worker_id           TEXT NOT NULL DEFAULT 'local',
  fallback_reason     TEXT,
  agy_conversation_id TEXT,
  attempt_token_hash  TEXT,
  exit_code           INTEGER,
  status              TEXT NOT NULL,
  raw_output_text     TEXT,
  structured_json     TEXT,
  duration_ms         INTEGER NOT NULL DEFAULT 0,
  input_tokens        INTEGER NOT NULL DEFAULT 0,
  cached_input_tokens INTEGER NOT NULL DEFAULT 0,
  output_tokens       INTEGER NOT NULL DEFAULT 0,
  cost_usd            REAL NOT NULL DEFAULT 0,
  error_message       TEXT,
  started_at          TEXT NOT NULL,
  finished_at         TEXT,
  UNIQUE(stage_exec_id, attempt_number)
);

-- 7. Bounded Agy Pod Tickets
CREATE TABLE IF NOT EXISTS pod_tickets (
  id                  TEXT PRIMARY KEY,
  room_id             TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  run_id              TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
  stage_exec_id       TEXT,
  stage_id            TEXT NOT NULL,
  role_id             TEXT NOT NULL,
  mode                TEXT NOT NULL,
  workspace           TEXT NOT NULL DEFAULT 'inherit',
  model               TEXT,
  effort              TEXT,
  orchestrator_json   TEXT NOT NULL DEFAULT '{}',
  teamwork_integrity  TEXT,
  worker_roles_json   TEXT NOT NULL DEFAULT '[]',
  prompt              TEXT NOT NULL,
  guardrails_json     TEXT NOT NULL DEFAULT '{}',
  agy_conversation_id TEXT,
  child_conv_ids_json TEXT NOT NULL DEFAULT '[]',
  status              TEXT NOT NULL,
  created_at          TEXT NOT NULL,
  finished_at         TEXT
);

-- 8. 4-Layer System 0 Guardrail Reports
CREATE TABLE IF NOT EXISTS guardrail_reports (
  id                 TEXT PRIMARY KEY,
  pod_ticket_id      TEXT NOT NULL REFERENCES pod_tickets(id) ON DELETE CASCADE,
  room_id            TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  run_id             TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
  stage_exec_id      TEXT,
  stage_id           TEXT,
  role_id            TEXT,
  passed             INTEGER NOT NULL DEFAULT 0,
  scope_passed       INTEGER NOT NULL DEFAULT 0,
  changed_paths_json TEXT NOT NULL DEFAULT '[]',
  violating_json     TEXT NOT NULL DEFAULT '[]',
  rolled_back_json   TEXT NOT NULL DEFAULT '[]',
  permission_passed  INTEGER NOT NULL DEFAULT 0,
  budget_passed      INTEGER NOT NULL DEFAULT 0,
  budget_reason      TEXT,
  verify_passed      INTEGER NOT NULL DEFAULT 0,
  verify_outputs_json TEXT NOT NULL DEFAULT '[]',
  hook_summary_json  TEXT NOT NULL DEFAULT '{}',
  summary            TEXT NOT NULL DEFAULT '',
  created_at         TEXT NOT NULL
);

-- 9. Hybrid HITL Checkpoints (45s Wait + Auto-Resume)
CREATE TABLE IF NOT EXISTS hitl_checkpoints (
  id                  TEXT PRIMARY KEY,
  room_id             TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  run_id              TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
  stage_exec_id       TEXT,
  pod_ticket_id       TEXT,
  agy_conversation_id TEXT,
  title               TEXT NOT NULL,
  question_md         TEXT NOT NULL,
  options_json        TEXT NOT NULL DEFAULT '[]',
  status              TEXT NOT NULL,
  decision            TEXT,
  note                TEXT,
  created_at          TEXT NOT NULL,
  resolved_at         TEXT
);

-- 10. System 1 Decision Gate Logs
CREATE TABLE IF NOT EXISTS decision_gate_logs (
  id                 TEXT PRIMARY KEY,
  stage_exec_id      TEXT NOT NULL REFERENCES stage_executions(id) ON DELETE CASCADE,
  room_id            TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  provider           TEXT NOT NULL,
  state_hash         TEXT NOT NULL,
  state_tokens_est   INTEGER NOT NULL DEFAULT 0,
  long_context_used  INTEGER NOT NULL DEFAULT 0,
  questions_json     TEXT NOT NULL,
  answers_json       TEXT NOT NULL,
  chosen_route       TEXT NOT NULL,
  min_confidence     REAL NOT NULL DEFAULT 0,
  latency_ms         INTEGER NOT NULL DEFAULT 0,
  input_tokens       INTEGER NOT NULL DEFAULT 0,
  cost_usd           REAL NOT NULL DEFAULT 0,
  created_at         TEXT NOT NULL
);

-- 11. Room Messages
CREATE TABLE IF NOT EXISTS room_messages (
  id                   INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id              TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  run_id               TEXT,
  stage_exec_id        TEXT,
  parent_stage_exec_id TEXT,
  message_kind         TEXT NOT NULL DEFAULT '',
  actor_id             TEXT NOT NULL REFERENCES actors(id),
  author_badge         TEXT,
  summary_md           TEXT NOT NULL,
  mentions_json        TEXT NOT NULL DEFAULT '[]',
  created_via          TEXT NOT NULL DEFAULT 'runtime',
  created_at           TEXT NOT NULL
);

-- 12. Versioned Artifacts
CREATE TABLE IF NOT EXISTS artifacts (
  id                 TEXT PRIMARY KEY,
  room_id            TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  run_id             TEXT NOT NULL,
  artifact_key       TEXT NOT NULL,
  version            INTEGER NOT NULL,
  title              TEXT NOT NULL,
  format             TEXT NOT NULL DEFAULT 'markdown',
  content_md         TEXT NOT NULL,
  base_ev_key        TEXT,
  git_sha            TEXT,
  produced_by_actor  TEXT NOT NULL REFERENCES actors(id),
  change_note        TEXT,
  created_at         TEXT NOT NULL,
  UNIQUE(room_id, artifact_key, version)
);

-- 13. Debate Findings
CREATE TABLE IF NOT EXISTS debate_findings (
  id                 TEXT PRIMARY KEY,
  room_id            TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  run_id             TEXT NOT NULL,
  artifact_key       TEXT NOT NULL,
  artifact_version   INTEGER NOT NULL,
  raised_by_role     TEXT NOT NULL,
  raised_by_model    TEXT,
  target_role        TEXT NOT NULL,
  target_model       TEXT,
  severity           TEXT NOT NULL,
  title              TEXT NOT NULL,
  critique_md        TEXT NOT NULL,
  evidence_keys_json TEXT NOT NULL DEFAULT '[]',
  option_a_label     TEXT,
  option_b_label     TEXT,
  status             TEXT NOT NULL,
  human_verdict      TEXT,
  resolution_note    TEXT,
  resolved_in_ver    INTEGER,
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL
);

-- 14. HITL Decisions
CREATE TABLE IF NOT EXISTS hitl_decisions (
  id                 INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id            TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  decision_kind      TEXT NOT NULL,
  finding_id         TEXT,
  chosen_option      TEXT,
  note               TEXT,
  sync_result_json   TEXT,
  created_at         TEXT NOT NULL
);

-- 15. Room Shared Contexts (PM Orchestrator)
CREATE TABLE IF NOT EXISTS room_shared_contexts (
  id                 TEXT PRIMARY KEY,
  room_id            TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  run_id             TEXT,
  version            INTEGER NOT NULL,
  updated_by         TEXT NOT NULL,
  trigger_stage      TEXT,
  summary            TEXT NOT NULL DEFAULT '',
  data_json          TEXT NOT NULL DEFAULT '{}',
  rendered_md        TEXT NOT NULL DEFAULT '',
  neutral_md         TEXT NOT NULL DEFAULT '',
  created_at         TEXT NOT NULL,
  UNIQUE(room_id, version)
);

-- 16. Trace Spans
CREATE TABLE IF NOT EXISTS trace_spans (
  id                  TEXT PRIMARY KEY,
  trace_id            TEXT NOT NULL,
  run_id              TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
  room_id             TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  parent_span_id      TEXT,
  stage_exec_id       TEXT,
  attempt_id          TEXT,
  span_kind           TEXT NOT NULL,
  name                TEXT NOT NULL,
  role_id             TEXT,
  profile_id          TEXT,
  executor_type       TEXT,
  model_name          TEXT,
  status              TEXT NOT NULL DEFAULT 'OK',
  started_at          TEXT NOT NULL,
  ended_at            TEXT NOT NULL,
  duration_ms         INTEGER NOT NULL DEFAULT 0,
  ttft_ms             INTEGER NOT NULL DEFAULT 0,
  cold_start_ms       INTEGER NOT NULL DEFAULT 0,
  input_tokens        INTEGER NOT NULL DEFAULT 0,
  cached_input_tokens INTEGER NOT NULL DEFAULT 0,
  output_tokens       INTEGER NOT NULL DEFAULT 0,
  reasoning_tokens    INTEGER NOT NULL DEFAULT 0,
  cost_usd            REAL NOT NULL DEFAULT 0,
  attributes_json     TEXT NOT NULL DEFAULT '{}',
  payload_ref         TEXT,
  error_message       TEXT
);

-- 17. System 0 Watch Polling Cursors (0-token crash-resumable state)
CREATE TABLE IF NOT EXISTS watch_cursors (
  run_id         TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
  stage_id       TEXT NOT NULL,
  room_id        TEXT NOT NULL DEFAULT '',
  poll_count     INTEGER NOT NULL DEFAULT 0,
  max_polls      INTEGER NOT NULL DEFAULT 0,
  last_hash      TEXT,
  last_exit_code INTEGER NOT NULL DEFAULT 0,
  seen_keys_json TEXT NOT NULL DEFAULT '[]',
  delta_artifact TEXT,
  delta_count    INTEGER NOT NULL DEFAULT 0,
  next_poll_at   DATETIME NOT NULL,
  expires_at     DATETIME NOT NULL,
  status         TEXT NOT NULL,
  updated_at     TEXT,
  PRIMARY KEY (run_id, stage_id)
);

-- 18. Auto-Answer & Escalation HITL Audit Trail
CREATE TABLE IF NOT EXISTS hitl_resolutions (
  id                  TEXT PRIMARY KEY,
  run_id              TEXT NOT NULL,
  room_id             TEXT NOT NULL DEFAULT '',
  stage_id            TEXT NOT NULL,
  checkpoint_id       TEXT,
  question            TEXT NOT NULL,
  impact_level        TEXT,
  resolved_by         TEXT NOT NULL,
  confidence          REAL,
  evidence_quote      TEXT,
  risk_reason         TEXT,
  answer              TEXT,
  overridden_by_human INTEGER NOT NULL DEFAULT 0,
  created_at          DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_rooms_parent ON rooms(parent_room_id, batch_order);
CREATE INDEX IF NOT EXISTS idx_watch_cursors_room ON watch_cursors(room_id, updated_at);
CREATE INDEX IF NOT EXISTS idx_hitl_resolutions_room ON hitl_resolutions(room_id, created_at);
CREATE INDEX IF NOT EXISTS idx_hitl_resolutions_run_stage ON hitl_resolutions(run_id, stage_id, resolved_by);
CREATE INDEX IF NOT EXISTS idx_evidence_room ON evidence_items(room_id);
CREATE INDEX IF NOT EXISTS idx_runs_room ON runs(room_id, started_at);
CREATE INDEX IF NOT EXISTS idx_stage_exec_run ON stage_executions(run_id, started_at);
CREATE INDEX IF NOT EXISTS idx_stage_exec_parent ON stage_executions(parent_stage_exec_id);
CREATE INDEX IF NOT EXISTS idx_attempts_stage ON execution_attempts(stage_exec_id, attempt_number);
CREATE INDEX IF NOT EXISTS idx_attempts_token ON execution_attempts(attempt_token_hash);
CREATE INDEX IF NOT EXISTS idx_pods_room ON pod_tickets(room_id, created_at);
CREATE INDEX IF NOT EXISTS idx_guardrails_room ON guardrail_reports(room_id, created_at);
CREATE INDEX IF NOT EXISTS idx_hitl_cp_room ON hitl_checkpoints(room_id, created_at);
CREATE INDEX IF NOT EXISTS idx_messages_room ON room_messages(room_id, id);
CREATE INDEX IF NOT EXISTS idx_messages_parent ON room_messages(parent_stage_exec_id);
CREATE INDEX IF NOT EXISTS idx_artifacts_room_key ON artifacts(room_id, artifact_key, version);
CREATE INDEX IF NOT EXISTS idx_findings_room ON debate_findings(room_id, created_at);
CREATE INDEX IF NOT EXISTS idx_shared_context_room ON room_shared_contexts(room_id, version DESC);
CREATE INDEX IF NOT EXISTS idx_trace_spans_run ON trace_spans(run_id, started_at);
CREATE INDEX IF NOT EXISTS idx_trace_spans_room ON trace_spans(room_id, started_at);

-- 19. System 0 Batch Wave Orchestration
CREATE TABLE IF NOT EXISTS batch_runs (
  id                 TEXT PRIMARY KEY,
  parent_room_id     TEXT,
  playbook_id        TEXT NOT NULL,
  title              TEXT NOT NULL,
  repo_path          TEXT NOT NULL,
  base_branch        TEXT NOT NULL DEFAULT 'main',
  workspace_mode     TEXT NOT NULL DEFAULT 'git_worktree',
  queue_file_path    TEXT,
  max_concurrency    INTEGER NOT NULL DEFAULT 2,
  auto_merge            INTEGER NOT NULL DEFAULT 1,
  avoid_path_overlap    INTEGER NOT NULL DEFAULT 1,
  ignored_overlap_json  TEXT NOT NULL DEFAULT '[]',
  merge_commit_template TEXT,
  post_merge_verify_json TEXT NOT NULL DEFAULT '[]',
  on_merge_conflict     TEXT NOT NULL DEFAULT 'pause_item',
  status             TEXT NOT NULL,
  current_wave       INTEGER NOT NULL DEFAULT 0,
  total_waves        INTEGER NOT NULL DEFAULT 0,
  total_items        INTEGER NOT NULL DEFAULT 0,
  pre_satisfied_json TEXT NOT NULL DEFAULT '[]',
  metadata_json      TEXT NOT NULL DEFAULT '{}',
  started_at         TEXT NOT NULL,
  finished_at        TEXT
);

CREATE TABLE IF NOT EXISTS batch_items (
  id              TEXT PRIMARY KEY,
  batch_id        TEXT NOT NULL REFERENCES batch_runs(id) ON DELETE CASCADE,
  item_key        TEXT NOT NULL,
  title           TEXT NOT NULL,
  source_type     TEXT,
  source_url      TEXT,
  playbook_id     TEXT,
  wave_index      INTEGER NOT NULL,
  batch_order     INTEGER NOT NULL,
  depends_on_json TEXT NOT NULL DEFAULT '[]',
  expected_json   TEXT NOT NULL DEFAULT '[]',
  prompt          TEXT,
  vars_json       TEXT NOT NULL DEFAULT '{}',
  room_id         TEXT,
  run_id          TEXT,
  status          TEXT NOT NULL,
  merge_sha       TEXT,
  conflict_json   TEXT NOT NULL DEFAULT '[]',
  error_message   TEXT,
  created_at      TEXT NOT NULL,
  started_at      TEXT,
  finished_at     TEXT,
  UNIQUE(batch_id, item_key)
);

CREATE INDEX IF NOT EXISTS idx_batch_runs_status ON batch_runs(status, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_batch_items_batch ON batch_items(batch_id, wave_index, batch_order);

DROP VIEW IF EXISTS v_model_friction_roi;
CREATE VIEW v_model_friction_roi AS
WITH room_pair_findings AS (
  SELECT
    df.room_id,
    COALESCE(NULLIF(df.raised_by_model, ''), 'unknown') AS reviewer_model,
    COALESCE(NULLIF(df.target_model, ''), 'unknown')    AS author_model,
    COUNT(*)                                            AS total_findings,
    SUM(CASE WHEN df.severity IN ('HALLUCINATION','MUST_FIX')
              AND COALESCE(df.human_verdict, df.status) IN ('ACCEPTED','FIXED','RESOLVED_BY_HITL')
             THEN 1 ELSE 0 END)                         AS accepted_critical_count,
    SUM(CASE WHEN df.status = 'REJECTED_WITH_REASON' OR df.human_verdict = 'DISMISSED'
             THEN 1 ELSE 0 END)                         AS friction_rejected_count
  FROM debate_findings df
  GROUP BY df.room_id, reviewer_model, author_model
),
reviewer_spend AS (
  SELECT
    se.room_id,
    COALESCE(NULLIF(ea.model_name, ''), ea.executor_type) AS model_key,
    SUM(ea.cost_usd)                                      AS total_cost_usd
  FROM execution_attempts ea
  JOIN stage_executions se ON se.id = ea.stage_exec_id
  GROUP BY se.room_id, model_key
)
SELECT
  rpf.reviewer_model,
  rpf.author_model,
  SUM(rpf.total_findings)                                                   AS total_findings,
  SUM(rpf.accepted_critical_count)                                          AS accepted_critical_count,
  SUM(rpf.friction_rejected_count)                                          AS friction_rejected_count,
  ROUND(1.0 * SUM(rpf.friction_rejected_count) / MAX(SUM(rpf.total_findings), 1), 3) AS friction_rate,
  ROUND(COALESCE(SUM(rs.total_cost_usd), 0), 4)                             AS reviewer_cost_usd,
  ROUND(
    CASE WHEN COALESCE(SUM(rs.total_cost_usd), 0) > 0
         THEN 1.0 * SUM(rpf.accepted_critical_count) / SUM(rs.total_cost_usd)
         ELSE 0 END, 2
  )                                                                         AS accepted_critical_per_usd
FROM room_pair_findings rpf
LEFT JOIN reviewer_spend rs
  ON rs.room_id = rpf.room_id AND rs.model_key = rpf.reviewer_model
GROUP BY rpf.reviewer_model, rpf.author_model;
`
