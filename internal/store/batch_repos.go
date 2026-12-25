package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"strings"

	"agy-orchestrator/internal/domain"
)

func (s *Store) CreateBatchRun(ctx context.Context, b *domain.BatchRun, items []domain.BatchItem) error {
	now := domain.NowRFC3339()
	if strings.TrimSpace(b.ID) == "" {
		b.ID = domain.NewID("bat")
	}
	if strings.TrimSpace(b.StartedAt) == "" {
		b.StartedAt = now
	}
	if strings.TrimSpace(b.Status) == "" {
		b.Status = domain.BatchRunning
	}
	if b.MaxConcurrency <= 0 {
		b.MaxConcurrency = 2
	}
	if strings.TrimSpace(b.BaseBranch) == "" {
		b.BaseBranch = "main"
	}
	if strings.TrimSpace(b.WorkspaceMode) == "" {
		b.WorkspaceMode = domain.WorkspaceGitWorktree
	}
	if strings.TrimSpace(b.OnMergeConflict) == "" {
		b.OnMergeConflict = "pause_item"
	}
	b.TotalItems = len(items)
	b.IgnoredOverlapPathsJSON = mustJSON(b.IgnoredOverlapPaths, "[]")
	b.PostMergeVerifyJSON = mustJSON(b.PostMergeVerify, "[]")
	b.PreSatisfiedJSON = mustJSON(b.PreSatisfied, "[]")
	b.MetadataJSON = mustJSON(b.Metadata, "{}")

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO batch_runs (
			id, parent_room_id, playbook_id, title, repo_path, base_branch, workspace_mode,
			queue_file_path, max_concurrency, auto_merge, avoid_path_overlap,
			ignored_overlap_json, merge_commit_template, post_merge_verify_json, on_merge_conflict,
			status, current_wave, total_waves, total_items, pre_satisfied_json, metadata_json, started_at, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.ID, nullStr(b.ParentRoomID), b.PlaybookID, b.Title, b.RepoPath, b.BaseBranch, b.WorkspaceMode,
		nullStr(b.QueueFilePath), b.MaxConcurrency, boolToInt(b.AutoMerge), boolToInt(b.AvoidPathOverlap),
		b.IgnoredOverlapPathsJSON, nullStr(b.MergeCommitTemplate), b.PostMergeVerifyJSON, b.OnMergeConflict,
		b.Status, b.CurrentWave, b.TotalWaves, b.TotalItems, b.PreSatisfiedJSON, b.MetadataJSON, b.StartedAt, nullStr(b.FinishedAt),
	)
	if err != nil {
		return err
	}

	for i := range items {
		it := &items[i]
		if strings.TrimSpace(it.ID) == "" {
			it.ID = domain.NewID("bit")
		}
		it.BatchID = b.ID
		if strings.TrimSpace(it.CreatedAt) == "" {
			it.CreatedAt = now
		}
		if strings.TrimSpace(it.Status) == "" {
			it.Status = domain.BatchItemPending
		}
		it.DependsOnJSON = mustJSON(it.DependsOn, "[]")
		it.ExpectedJSON = mustJSON(it.ExpectedPaths, "[]")
		it.VarsJSON = mustJSON(it.Vars, "{}")
		it.ConflictJSON = mustJSON(it.ConflictFiles, "[]")

		_, err = tx.ExecContext(ctx, `
			INSERT INTO batch_items (
				id, batch_id, item_key, title, source_type, source_url, playbook_id, wave_index, batch_order,
				depends_on_json, expected_json, prompt, vars_json, room_id, run_id,
				status, merge_sha, conflict_json, error_message, created_at, started_at, finished_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			it.ID, it.BatchID, it.ItemKey, it.Title, nullStr(it.SourceType), nullStr(it.SourceURL), nullStr(it.PlaybookID), it.WaveIndex, it.BatchOrder,
			it.DependsOnJSON, it.ExpectedJSON, nullStr(it.Prompt), it.VarsJSON, nullStr(it.RoomID), nullStr(it.RunID),
			it.Status, nullStr(it.MergeSHA), it.ConflictJSON, nullStr(it.ErrorMessage), it.CreatedAt, nullStr(it.StartedAt), nullStr(it.FinishedAt),
		)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func scanBatchRun(scan func(dest ...any) error) (domain.BatchRun, error) {
	var b domain.BatchRun
	var parentRoom, queuePath, mergeTpl, finished sql.NullString
	var ignoredJSON, postVerifyJSON sql.NullString
	var autoMerge, avoidOverlap int
	err := scan(
		&b.ID, &parentRoom, &b.PlaybookID, &b.Title, &b.RepoPath, &b.BaseBranch, &b.WorkspaceMode,
		&queuePath, &b.MaxConcurrency, &autoMerge, &avoidOverlap,
		&ignoredJSON, &mergeTpl, &postVerifyJSON, &b.OnMergeConflict,
		&b.Status, &b.CurrentWave, &b.TotalWaves, &b.TotalItems,
		&b.CompletedItems, &b.FailedItems,
		&b.PreSatisfiedJSON, &b.MetadataJSON, &b.StartedAt, &finished,
	)
	if err != nil {
		return b, err
	}
	b.ParentRoomID = parentRoom.String
	b.QueueFilePath = queuePath.String
	b.MergeCommitTemplate = mergeTpl.String
	b.FinishedAt = finished.String
	b.AutoMerge = autoMerge == 1
	b.AvoidPathOverlap = avoidOverlap == 1
	b.IgnoredOverlapPathsJSON = ignoredJSON.String
	b.PostMergeVerifyJSON = postVerifyJSON.String
	_ = json.Unmarshal([]byte(b.IgnoredOverlapPathsJSON), &b.IgnoredOverlapPaths)
	_ = json.Unmarshal([]byte(b.PostMergeVerifyJSON), &b.PostMergeVerify)
	_ = json.Unmarshal([]byte(b.PreSatisfiedJSON), &b.PreSatisfied)
	b.Metadata = map[string]any{}
	_ = json.Unmarshal([]byte(b.MetadataJSON), &b.Metadata)
	return b, nil
}

const batchRunSelectCols = `
		SELECT br.id, br.parent_room_id, br.playbook_id, br.title, br.repo_path, br.base_branch, br.workspace_mode,
			br.queue_file_path, br.max_concurrency, br.auto_merge, br.avoid_path_overlap,
			br.ignored_overlap_json, br.merge_commit_template, br.post_merge_verify_json, br.on_merge_conflict,
			br.status, br.current_wave, br.total_waves, br.total_items,
			COALESCE((SELECT COUNT(*) FROM batch_items bi WHERE bi.batch_id = br.id AND bi.status = 'SUCCEEDED'), 0),
			COALESCE((SELECT COUNT(*) FROM batch_items bi WHERE bi.batch_id = br.id AND bi.status IN ('FAILED', 'MERGE_CONFLICT', 'SKIPPED', 'CANCELLED', 'INTERRUPTED')), 0),
			br.pre_satisfied_json, br.metadata_json, br.started_at, br.finished_at
		FROM batch_runs br`

func (s *Store) GetBatchRun(ctx context.Context, id string) (domain.BatchRun, error) {
	row := s.db.QueryRowContext(ctx, batchRunSelectCols+` WHERE br.id = ?`, id)
	return scanBatchRun(row.Scan)
}

func (s *Store) ListBatchRuns(ctx context.Context, status string, limit int) ([]domain.BatchRun, error) {
	if limit <= 0 {
		limit = 50
	}
	q := batchRunSelectCols
	var args []any
	if strings.TrimSpace(status) != "" {
		q += ` WHERE br.status = ?`
		args = append(args, strings.TrimSpace(status))
	}
	q += ` ORDER BY br.started_at DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.BatchRun{}
	for rows.Next() {
		b, err := scanBatchRun(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) ListBatchItems(ctx context.Context, batchID string) ([]domain.BatchItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, batch_id, item_key, title, source_type, source_url, playbook_id, wave_index, batch_order,
			depends_on_json, expected_json, prompt, vars_json, room_id, run_id,
			status, merge_sha, conflict_json, error_message, created_at, started_at, finished_at
		FROM batch_items WHERE batch_id = ? ORDER BY wave_index ASC, batch_order ASC, created_at ASC`, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.BatchItem{}
	for rows.Next() {
		var it domain.BatchItem
		var srcType, srcURL, pbID, prompt, roomID, runID, mergeSHA, errMsg, started, finished sql.NullString
		if err := rows.Scan(
			&it.ID, &it.BatchID, &it.ItemKey, &it.Title, &srcType, &srcURL, &pbID, &it.WaveIndex, &it.BatchOrder,
			&it.DependsOnJSON, &it.ExpectedJSON, &prompt, &it.VarsJSON, &roomID, &runID,
			&it.Status, &mergeSHA, &it.ConflictJSON, &errMsg, &it.CreatedAt, &started, &finished,
		); err != nil {
			return nil, err
		}
		it.SourceType = srcType.String
		it.SourceURL = srcURL.String
		it.PlaybookID = pbID.String
		it.Prompt = prompt.String
		it.RoomID = roomID.String
		it.RunID = runID.String
		it.MergeSHA = mergeSHA.String
		it.ErrorMessage = errMsg.String
		it.StartedAt = started.String
		it.FinishedAt = finished.String
		_ = json.Unmarshal([]byte(it.DependsOnJSON), &it.DependsOn)
		_ = json.Unmarshal([]byte(it.ExpectedJSON), &it.ExpectedPaths)
		it.Vars = map[string]string{}
		_ = json.Unmarshal([]byte(it.VarsJSON), &it.Vars)
		_ = json.Unmarshal([]byte(it.ConflictJSON), &it.ConflictFiles)
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *Store) GetBatchDetail(ctx context.Context, batchID string) (domain.BatchDetail, error) {
	b, err := s.GetBatchRun(ctx, batchID)
	if err != nil {
		return domain.BatchDetail{}, err
	}
	items, err := s.ListBatchItems(ctx, batchID)
	if err != nil {
		return domain.BatchDetail{}, err
	}
	waves := GroupBatchWaves(items)
	return domain.BatchDetail{Batch: b, Items: items, Waves: waves}, nil
}

func GroupBatchWaves(items []domain.BatchItem) [][]domain.BatchItem {
	byWave := map[int][]domain.BatchItem{}
	var waveNums []int
	for _, it := range items {
		if _, exists := byWave[it.WaveIndex]; !exists {
			waveNums = append(waveNums, it.WaveIndex)
		}
		byWave[it.WaveIndex] = append(byWave[it.WaveIndex], it)
	}
	sort.Ints(waveNums)
	out := make([][]domain.BatchItem, 0, len(waveNums))
	for _, w := range waveNums {
		out = append(out, byWave[w])
	}
	return out
}

func (s *Store) UpdateBatchRunStatus(ctx context.Context, id, status string, currentWave int, finished bool) error {
	var fin any
	if finished {
		fin = domain.NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE batch_runs
		SET status = ?, current_wave = ?, finished_at = COALESCE(?, finished_at)
		WHERE id = ?`, status, currentWave, fin, id)
	return err
}

func (s *Store) UpdateBatchItem(ctx context.Context, it *domain.BatchItem) error {
	it.ConflictJSON = mustJSON(it.ConflictFiles, "[]")
	_, err := s.db.ExecContext(ctx, `
		UPDATE batch_items
		SET room_id = ?, run_id = ?, status = ?, merge_sha = ?, conflict_json = ?, error_message = ?, started_at = ?, finished_at = ?
		WHERE id = ?`,
		nullStr(it.RoomID), nullStr(it.RunID), it.Status, nullStr(it.MergeSHA), it.ConflictJSON, nullStr(it.ErrorMessage), nullStr(it.StartedAt), nullStr(it.FinishedAt), it.ID)
	return err
}

func (s *Store) MarkStaleBatchesInterrupted(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE batch_runs SET status = ? WHERE status IN (?, ?)`,
		domain.BatchInterrupted, domain.BatchRunning, domain.BatchPending)
	if err != nil {
		return 0, err
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE batch_items SET status = ? WHERE status IN (?, ?)`,
		domain.BatchItemInterrupted, domain.BatchItemRunning, domain.BatchItemMerging)
	return res.RowsAffected()
}
