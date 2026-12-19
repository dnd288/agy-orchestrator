package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"agy-orchestrator/internal/domain"
)

// --- System 0 Watch Polling Cursors ---

func (s *Store) UpsertWatchCursor(ctx context.Context, wc *domain.WatchCursor) error {
	if wc.SeenKeys == nil {
		wc.SeenKeys = []string{}
	}
	wc.SeenKeysJSON = mustJSON(wc.SeenKeys, "[]")
	if wc.UpdatedAt == "" {
		wc.UpdatedAt = domain.NowRFC3339()
	}
	if wc.Status == "" {
		wc.Status = domain.WatchStatusWatching
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO watch_cursors (
			run_id, stage_id, room_id, poll_count, max_polls, last_hash, last_exit_code,
			seen_keys_json, delta_artifact, delta_count, next_poll_at, expires_at, status, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(run_id, stage_id) DO UPDATE SET
			room_id = excluded.room_id,
			poll_count = excluded.poll_count,
			max_polls = excluded.max_polls,
			last_hash = excluded.last_hash,
			last_exit_code = excluded.last_exit_code,
			seen_keys_json = excluded.seen_keys_json,
			delta_artifact = excluded.delta_artifact,
			delta_count = excluded.delta_count,
			next_poll_at = excluded.next_poll_at,
			expires_at = excluded.expires_at,
			status = excluded.status,
			updated_at = excluded.updated_at`,
		wc.RunID, wc.StageID, wc.RoomID, wc.PollCount, wc.MaxPolls, nullStr(wc.LastHash), wc.LastExitCode,
		wc.SeenKeysJSON, nullStr(wc.DeltaArtifact), wc.DeltaCount, wc.NextPollAt, wc.ExpiresAt, wc.Status, wc.UpdatedAt)
	return err
}

func scanWatchCursor(scan func(dest ...any) error) (domain.WatchCursor, error) {
	var wc domain.WatchCursor
	var lastHash, seenJSON, deltaArt, updatedAt sql.NullString
	err := scan(
		&wc.RunID, &wc.StageID, &wc.RoomID, &wc.PollCount, &wc.MaxPolls,
		&lastHash, &wc.LastExitCode, &seenJSON, &deltaArt, &wc.DeltaCount,
		&wc.NextPollAt, &wc.ExpiresAt, &wc.Status, &updatedAt,
	)
	if err != nil {
		return wc, err
	}
	wc.LastHash = lastHash.String
	wc.DeltaArtifact = deltaArt.String
	wc.UpdatedAt = updatedAt.String
	wc.SeenKeysJSON = seenJSON.String
	wc.SeenKeys = []string{}
	if wc.SeenKeysJSON != "" {
		_ = json.Unmarshal([]byte(wc.SeenKeysJSON), &wc.SeenKeys)
	}
	return wc, nil
}

const watchCursorCols = `run_id, stage_id, room_id, poll_count, max_polls, last_hash, last_exit_code,
	seen_keys_json, delta_artifact, delta_count, next_poll_at, expires_at, status, updated_at`

func (s *Store) GetWatchCursor(ctx context.Context, runID, stageID string) (*domain.WatchCursor, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+watchCursorCols+` FROM watch_cursors WHERE run_id = ? AND stage_id = ?`, runID, stageID)
	wc, err := scanWatchCursor(row.Scan)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &wc, nil
}

func (s *Store) ListWatchCursorsByRoom(ctx context.Context, roomID string) ([]domain.WatchCursor, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+watchCursorCols+` FROM watch_cursors WHERE room_id = ? ORDER BY updated_at DESC, stage_id ASC`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WatchCursor{}
	for rows.Next() {
		wc, err := scanWatchCursor(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, wc)
	}
	return out, rows.Err()
}

func (s *Store) ListWatchCursorsByRun(ctx context.Context, runID string) ([]domain.WatchCursor, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+watchCursorCols+` FROM watch_cursors WHERE run_id = ? ORDER BY updated_at DESC, stage_id ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WatchCursor{}
	for rows.Next() {
		wc, err := scanWatchCursor(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, wc)
	}
	return out, rows.Err()
}

// --- Auto-Answer & Escalated HITL Resolutions ---

func (s *Store) InsertHITLResolution(ctx context.Context, r *domain.HITLResolution) error {
	if r.ID == "" {
		r.ID = domain.NewID("hres")
	}
	if r.CreatedAt == "" {
		r.CreatedAt = domain.NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO hitl_resolutions (
			id, run_id, room_id, stage_id, checkpoint_id, question, impact_level,
			resolved_by, confidence, evidence_quote, risk_reason, answer, overridden_by_human, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.RunID, r.RoomID, r.StageID, nullStr(r.CheckpointID), r.Question, nullStr(r.ImpactLevel),
		r.ResolvedBy, r.Confidence, nullStr(r.EvidenceQuote), nullStr(r.RiskReason), nullStr(r.Answer),
		boolToInt(r.OverriddenByHuman), r.CreatedAt)
	return err
}

func scanHITLResolution(scan func(dest ...any) error) (domain.HITLResolution, error) {
	var r domain.HITLResolution
	var cpID, impact, evQuote, riskReason, answer sql.NullString
	var conf sql.NullFloat64
	var overridden int
	err := scan(
		&r.ID, &r.RunID, &r.RoomID, &r.StageID, &cpID, &r.Question, &impact,
		&r.ResolvedBy, &conf, &evQuote, &riskReason, &answer, &overridden, &r.CreatedAt,
	)
	if err != nil {
		return r, err
	}
	r.CheckpointID = cpID.String
	r.ImpactLevel = impact.String
	r.Confidence = conf.Float64
	r.EvidenceQuote = evQuote.String
	r.RiskReason = riskReason.String
	r.Answer = answer.String
	r.OverriddenByHuman = overridden == 1
	return r, nil
}

const hitlResolutionCols = `id, run_id, room_id, stage_id, checkpoint_id, question, impact_level,
	resolved_by, confidence, evidence_quote, risk_reason, answer, overridden_by_human, created_at`

func (s *Store) GetHITLResolution(ctx context.Context, id string) (domain.HITLResolution, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+hitlResolutionCols+` FROM hitl_resolutions WHERE id = ?`, id)
	return scanHITLResolution(row.Scan)
}

func (s *Store) ListHITLResolutions(ctx context.Context, roomID string) ([]domain.HITLResolution, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+hitlResolutionCols+` FROM hitl_resolutions WHERE room_id = ? ORDER BY created_at ASC`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.HITLResolution{}
	for rows.Next() {
		r, err := scanHITLResolution(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CountAutoAnswersForStage(ctx context.Context, runID, stageID string) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM hitl_resolutions
		WHERE run_id = ? AND stage_id = ? AND resolved_by = ?`,
		runID, stageID, domain.HITLResolvedBySystem1Auto).Scan(&count)
	return count, err
}

func (s *Store) UpdateHITLResolutionAnswerByCheckpoint(ctx context.Context, checkpointID, answer string) error {
	if checkpointID == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE hitl_resolutions
		SET answer = COALESCE(NULLIF(?, ''), answer)
		WHERE checkpoint_id = ?`, answer, checkpointID)
	return err
}

func (s *Store) MarkHITLResolutionOverridden(ctx context.Context, id, humanNote string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE hitl_resolutions
		SET overridden_by_human = 1,
			answer = CASE WHEN ? != '' THEN ? ELSE answer END
		WHERE id = ?`, humanNote, humanNote, id)
	return err
}

func (s *Store) UpdateStageExecutionStatus(ctx context.Context, id, status string) error {
	if id == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `UPDATE stage_executions SET status = ? WHERE id = ?`, status, id)
	return err
}
