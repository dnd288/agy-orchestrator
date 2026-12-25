package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"agy-orchestrator/internal/domain"
)

// --- Bounded Pod Tickets ---

func (s *Store) CreatePodTicket(ctx context.Context, pt *domain.PodTicket) error {
	if pt.ID == "" {
		pt.ID = domain.NewID("pod")
	}
	if pt.CreatedAt == "" {
		pt.CreatedAt = domain.NowRFC3339()
	}
	if pt.Status == "" {
		pt.Status = domain.AttemptRunning
	}
	if pt.Mode == "" {
		pt.Mode = domain.PodModeSingle
	}
	if pt.Workspace == "" {
		pt.Workspace = domain.AgyWorkspaceInherit
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO pod_tickets (
			id, room_id, run_id, stage_exec_id, stage_id, role_id, mode, workspace,
			model, effort, orchestrator_json, teamwork_integrity, worker_roles_json, prompt, guardrails_json,
			agy_conversation_id, child_conv_ids_json, status, created_at, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		pt.ID, pt.RoomID, pt.RunID, nullStr(pt.StageExecID), pt.StageID, pt.RoleID, pt.Mode, pt.Workspace,
		nullStr(pt.Model), nullStr(pt.Effort), mustJSON(pt.Orchestrator, "{}"), nullStr(pt.TeamworkIntegrity), mustJSON(pt.WorkerRoles, "[]"), pt.Prompt, mustJSON(pt.Guardrails, "{}"),
		nullStr(pt.AgyConversationID), mustJSON(pt.ChildConvIDs, "[]"), pt.Status, pt.CreatedAt, nullStr(pt.FinishedAt))
	return err
}

func (s *Store) UpdatePodTicket(ctx context.Context, pt *domain.PodTicket) error {
	if pt.FinishedAt == "" && pt.Status != domain.AttemptRunning {
		pt.FinishedAt = domain.NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE pod_tickets
		SET agy_conversation_id = COALESCE(NULLIF(?, ''), agy_conversation_id),
			child_conv_ids_json = ?,
			status = ?,
			finished_at = COALESCE(?, finished_at)
		WHERE id = ?`,
		pt.AgyConversationID, mustJSON(pt.ChildConvIDs, "[]"), pt.Status, nullStr(pt.FinishedAt), pt.ID)
	return err
}

func (s *Store) ListPodTickets(ctx context.Context, roomID string) ([]domain.PodTicket, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, room_id, run_id, stage_exec_id, stage_id, role_id, mode, workspace,
			model, effort, orchestrator_json, teamwork_integrity, worker_roles_json, prompt, guardrails_json,
			agy_conversation_id, child_conv_ids_json, status, created_at, finished_at
		FROM pod_tickets WHERE room_id = ? ORDER BY created_at ASC`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.PodTicket{}
	for rows.Next() {
		var pt domain.PodTicket
		var seID, model, effort, orchJSON, twInt, workerJSON, grJSON, convID, childJSON, fin sql.NullString
		if err := rows.Scan(&pt.ID, &pt.RoomID, &pt.RunID, &seID, &pt.StageID, &pt.RoleID, &pt.Mode, &pt.Workspace,
			&model, &effort, &orchJSON, &twInt, &workerJSON, &pt.Prompt, &grJSON,
			&convID, &childJSON, &pt.Status, &pt.CreatedAt, &fin); err != nil {
			return nil, err
		}
		pt.StageExecID = seID.String
		pt.Model = model.String
		pt.Effort = effort.String
		pt.TeamworkIntegrity = twInt.String
		if stringsOrEmpty := orchJSON.String; stringsOrEmpty != "" && stringsOrEmpty != "{}" && stringsOrEmpty != "null" {
			var oc domain.RoleOrchestratorConfig
			if err := json.Unmarshal([]byte(stringsOrEmpty), &oc); err == nil && oc.IsActive() {
				pt.Orchestrator = &oc
			}
		}
		pt.AgyConversationID = convID.String
		pt.FinishedAt = fin.String
		pt.WorkerRoles = []string{}
		pt.ChildConvIDs = []string{}
		_ = json.Unmarshal([]byte(workerJSON.String), &pt.WorkerRoles)
		_ = json.Unmarshal([]byte(grJSON.String), &pt.Guardrails)
		_ = json.Unmarshal([]byte(childJSON.String), &pt.ChildConvIDs)
		out = append(out, pt)
	}
	return out, rows.Err()
}

// --- 4-Layer Guardrail Reports ---

func (s *Store) InsertGuardrailReport(ctx context.Context, gr *domain.GuardrailReport) error {
	if gr.ID == "" {
		gr.ID = domain.NewID("grd")
	}
	if gr.CreatedAt == "" {
		gr.CreatedAt = domain.NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO guardrail_reports (
			id, pod_ticket_id, room_id, run_id, stage_exec_id, stage_id, role_id, passed,
			scope_passed, changed_paths_json, violating_json, rolled_back_json,
			permission_passed, budget_passed, budget_reason,
			verify_passed, verify_outputs_json, hook_summary_json, summary, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		gr.ID, gr.PodTicketID, gr.RoomID, gr.RunID, nullStr(gr.StageExecID), nullStr(gr.StageID), nullStr(gr.RoleID), boolToInt(gr.Passed),
		boolToInt(gr.ScopePassed), mustJSON(gr.ChangedPaths, "[]"), mustJSON(gr.ViolatingPaths, "[]"), mustJSON(gr.RolledBackPaths, "[]"),
		boolToInt(gr.PermissionPassed), boolToInt(gr.BudgetPassed), nullStr(gr.BudgetReason),
		boolToInt(gr.VerifyPassed), mustJSON(gr.VerifyOutputs, "[]"), mustJSON(gr.HookSummary, "{}"), gr.Summary, gr.CreatedAt)
	return err
}

func (s *Store) ListGuardrailReports(ctx context.Context, roomID string) ([]domain.GuardrailReport, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT gr.id, gr.pod_ticket_id, gr.room_id, gr.run_id, gr.stage_exec_id,
			COALESCE(NULLIF(gr.stage_id, ''), pt.stage_id, ''),
			COALESCE(NULLIF(gr.role_id, ''), pt.role_id, ''),
			gr.passed,
			gr.scope_passed, gr.changed_paths_json, gr.violating_json, gr.rolled_back_json,
			gr.permission_passed, gr.budget_passed, gr.budget_reason,
			gr.verify_passed, gr.verify_outputs_json, gr.hook_summary_json, gr.summary, gr.created_at
		FROM guardrail_reports gr
		LEFT JOIN pod_tickets pt ON pt.id = gr.pod_ticket_id
		WHERE gr.room_id = ? ORDER BY gr.created_at ASC`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.GuardrailReport{}
	for rows.Next() {
		var gr domain.GuardrailReport
		var seID, stageID, roleID, chJSON, vJSON, rbJSON, bReason, voJSON, hkJSON sql.NullString
		var passed, scopeP, permP, budP, verP int
		if err := rows.Scan(&gr.ID, &gr.PodTicketID, &gr.RoomID, &gr.RunID, &seID, &stageID, &roleID, &passed,
			&scopeP, &chJSON, &vJSON, &rbJSON,
			&permP, &budP, &bReason,
			&verP, &voJSON, &hkJSON, &gr.Summary, &gr.CreatedAt); err != nil {
			return nil, err
		}
		gr.StageExecID = seID.String
		gr.StageID = stageID.String
		gr.RoleID = roleID.String
		gr.Passed = passed == 1
		gr.ScopePassed = scopeP == 1
		gr.PermissionPassed = permP == 1
		gr.BudgetPassed = budP == 1
		gr.BudgetReason = bReason.String
		gr.VerifyPassed = verP == 1
		gr.ChangedPaths = []string{}
		gr.ViolatingPaths = []string{}
		gr.RolledBackPaths = []string{}
		gr.VerifyOutputs = []domain.VerifyCommandResult{}
		_ = json.Unmarshal([]byte(chJSON.String), &gr.ChangedPaths)
		_ = json.Unmarshal([]byte(vJSON.String), &gr.ViolatingPaths)
		_ = json.Unmarshal([]byte(rbJSON.String), &gr.RolledBackPaths)
		_ = json.Unmarshal([]byte(voJSON.String), &gr.VerifyOutputs)
		if hkRaw := hkJSON.String; hkRaw != "" && hkRaw != "{}" && hkRaw != "null" {
			var hs domain.HookSummary
			if json.Unmarshal([]byte(hkRaw), &hs) == nil && (hs.PreToolDenies > 0 || hs.PostToolFormats > 0 || hs.PostToolWarnings > 0 || hs.StopRetries > 0 || len(hs.Events) > 0) {
				gr.HookSummary = &hs
			}
		}
		out = append(out, gr)
	}
	return out, rows.Err()
}

// --- Hybrid HITL Checkpoints ---

func (s *Store) CreateHITLCheckpoint(ctx context.Context, cp *domain.HITLCheckpoint) error {
	if cp.ID == "" {
		cp.ID = domain.NewID("hitl")
	}
	if cp.CreatedAt == "" {
		cp.CreatedAt = domain.NowRFC3339()
	}
	if cp.Status == "" {
		cp.Status = domain.HITLWaiting
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO hitl_checkpoints (
			id, room_id, run_id, stage_exec_id, pod_ticket_id, agy_conversation_id,
			title, question_md, options_json, status, decision, note, created_at, resolved_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		cp.ID, cp.RoomID, cp.RunID, nullStr(cp.StageExecID), nullStr(cp.PodTicketID), nullStr(cp.AgyConversationID),
		cp.Title, cp.QuestionMD, mustJSON(cp.Options, "[]"), cp.Status, nullStr(cp.Decision), nullStr(cp.Note), cp.CreatedAt, nullStr(cp.ResolvedAt))
	return err
}

func (s *Store) ResolveHITLCheckpoint(ctx context.Context, id, status, decision, note string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE hitl_checkpoints
		SET status = ?, decision = COALESCE(NULLIF(?, ''), decision),
			note = COALESCE(NULLIF(?, ''), note), resolved_at = ?
		WHERE id = ?`, status, decision, note, domain.NowRFC3339(), id)
	return err
}

func (s *Store) GetHITLCheckpoint(ctx context.Context, id string) (domain.HITLCheckpoint, error) {
	var cp domain.HITLCheckpoint
	var seID, podID, convID, optJSON, dec, note, resAt sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT id, room_id, run_id, stage_exec_id, pod_ticket_id, agy_conversation_id,
			title, question_md, options_json, status, decision, note, created_at, resolved_at
		FROM hitl_checkpoints WHERE id = ?`, id).
		Scan(&cp.ID, &cp.RoomID, &cp.RunID, &seID, &podID, &convID,
			&cp.Title, &cp.QuestionMD, &optJSON, &cp.Status, &dec, &note, &cp.CreatedAt, &resAt)
	if err != nil {
		return cp, err
	}
	cp.StageExecID = seID.String
	cp.PodTicketID = podID.String
	cp.AgyConversationID = convID.String
	cp.Decision = dec.String
	cp.Note = note.String
	cp.ResolvedAt = resAt.String
	cp.Options = []string{}
	_ = json.Unmarshal([]byte(optJSON.String), &cp.Options)
	return cp, nil
}

func (s *Store) ListHITLCheckpoints(ctx context.Context, roomID string) ([]domain.HITLCheckpoint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, room_id, run_id, stage_exec_id, pod_ticket_id, agy_conversation_id,
			title, question_md, options_json, status, decision, note, created_at, resolved_at
		FROM hitl_checkpoints WHERE room_id = ? ORDER BY created_at ASC`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.HITLCheckpoint{}
	for rows.Next() {
		var cp domain.HITLCheckpoint
		var seID, podID, convID, optJSON, dec, note, resAt sql.NullString
		if err := rows.Scan(&cp.ID, &cp.RoomID, &cp.RunID, &seID, &podID, &convID,
			&cp.Title, &cp.QuestionMD, &optJSON, &cp.Status, &dec, &note, &cp.CreatedAt, &resAt); err != nil {
			return nil, err
		}
		cp.StageExecID = seID.String
		cp.PodTicketID = podID.String
		cp.AgyConversationID = convID.String
		cp.Decision = dec.String
		cp.Note = note.String
		cp.ResolvedAt = resAt.String
		cp.Options = []string{}
		_ = json.Unmarshal([]byte(optJSON.String), &cp.Options)
		out = append(out, cp)
	}
	return out, rows.Err()
}
