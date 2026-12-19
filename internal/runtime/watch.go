package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agy-orchestrator/internal/agy"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/gate"
	"agy-orchestrator/internal/playbook"
)

func (e *Engine) registerWatchTrigger(roomID, stageID string) (string, chan struct{}) {
	key := roomID + ":" + stageID
	ch := make(chan struct{}, 1)
	e.watchMu.Lock()
	if e.watchTriggers == nil {
		e.watchTriggers = map[string]chan struct{}{}
	}
	e.watchTriggers[key] = ch
	e.watchMu.Unlock()
	return key, ch
}

func (e *Engine) unregisterWatchTrigger(key string, ch chan struct{}) {
	e.watchMu.Lock()
	if cur, ok := e.watchTriggers[key]; ok && cur == ch {
		delete(e.watchTriggers, key)
	}
	e.watchMu.Unlock()
}

// TriggerWatchNow immediately wakes an active watch stage in roomID (optionally filtered by stageID).
func (e *Engine) TriggerWatchNow(roomID, stageID string) bool {
	e.watchMu.Lock()
	defer e.watchMu.Unlock()
	if stageID != "" {
		if ch, ok := e.watchTriggers[roomID+":"+stageID]; ok {
			select {
			case ch <- struct{}{}:
			default:
			}
			return true
		}
		return false
	}
	triggered := false
	prefix := roomID + ":"
	for k, ch := range e.watchTriggers {
		if strings.HasPrefix(k, prefix) {
			select {
			case ch <- struct{}{}:
			default:
			}
			triggered = true
		}
	}
	return triggered
}

func (e *Engine) executeWatchStage(ctx context.Context, st *execState, stage playbook.Stage, stageExecID string) (string, string, error) {
	if stage.Watch == nil {
		return domain.StageFailed, "", fmt.Errorf("watch stage %q missing watch config", stage.ID)
	}
	rm := st.getRoom()
	cfg := stage.Watch

	cmdStr := RenderWatchCommand(cfg.Command, rm)
	if ok, reason := playbook.IsReadOnlyWatchCommand(cmdStr); !ok {
		return domain.StageFailed, "", fmt.Errorf("watch stage %q runtime command rejected: %s", stage.ID, reason)
	}

	interval := parseDurationOr(cfg.Interval, 30*time.Second)
	timeout := parseDurationOr(cfg.Timeout, 4*time.Hour)
	cmdTimeout := parseDurationOr(cfg.CommandTimeout, 15*time.Second)
	maxPolls := cfg.MaxPolls
	mode := strings.ToLower(firstNonEmpty(cfg.Mode, "once"))
	onTimeout := strings.ToLower(firstNonEmpty(cfg.OnTimeout, "suspend"))
	cwd := firstNonEmpty(rm.WorktreePath, rm.RepoPath)

	now := time.Now().UTC()
	pollCount := 0
	lastHash := ""
	seenKeys := []string{}
	nextPollAt := now
	expiresAt := now.Add(timeout)

	if e.store != nil {
		if existing, err := e.store.GetWatchCursor(ctx, st.runID, stage.ID); err == nil && existing != nil {
			pollCount = existing.PollCount
			lastHash = existing.LastHash
			seenKeys = append(seenKeys, existing.SeenKeys...)
			if parsedNext, perr := time.Parse(time.RFC3339Nano, existing.NextPollAt); perr == nil {
				nextPollAt = parsedNext
			}
			if parsedExp, perr := time.Parse(time.RFC3339Nano, existing.ExpiresAt); perr == nil {
				expiresAt = parsedExp
			}
			// Resuming after a timeout suspend or starting next loop iteration gets a fresh window
			if existing.Status == domain.WatchStatusTimedOut || existing.Status == domain.WatchStatusTriggered {
				expiresAt = now.Add(timeout)
				nextPollAt = now
				if existing.Status == domain.WatchStatusTimedOut && maxPolls > 0 && pollCount >= maxPolls {
					maxPolls = pollCount + max(1, cfg.MaxPolls)
				}
			}
		}
		_ = e.store.UpdateStageExecutionStatus(ctx, stageExecID, domain.StageWatching)
	}

	trigKey, trigCh := e.registerWatchTrigger(rm.ID, stage.ID)
	defer e.unregisterWatchTrigger(trigKey, trigCh)

	cursor := domain.WatchCursor{
		RunID:        st.runID,
		StageID:      stage.ID,
		RoomID:       rm.ID,
		PollCount:    pollCount,
		MaxPolls:     maxPolls,
		LastHash:     lastHash,
		LastExitCode: 0,
		SeenKeys:     seenKeys,
		NextPollAt:   nextPollAt.Format(time.RFC3339Nano),
		ExpiresAt:    expiresAt.Format(time.RFC3339Nano),
		Status:       domain.WatchStatusWatching,
	}
	e.saveAndEmitWatchCursor(ctx, &cursor, "watch.tick")

	for {
		now = time.Now().UTC()
		if now.Before(nextPollAt) {
			waitDur := nextPollAt.Sub(now)
			timer := time.NewTimer(waitDur)
			select {
			case <-ctx.Done():
				timer.Stop()
				cursor.Status = domain.WatchStatusCancelled
				e.saveAndEmitWatchCursor(context.Background(), &cursor, "watch.tick")
				return domain.StageFailed, "", ctx.Err()
			case <-trigCh:
				timer.Stop()
			case <-timer.C:
			}
		} else {
			select {
			case <-ctx.Done():
				cursor.Status = domain.WatchStatusCancelled
				e.saveAndEmitWatchCursor(context.Background(), &cursor, "watch.tick")
				return domain.StageFailed, "", ctx.Err()
			case <-trigCh:
			default:
			}
		}

		now = time.Now().UTC()
		if !now.Before(expiresAt) || (maxPolls > 0 && pollCount >= maxPolls) {
			cursor.Status = domain.WatchStatusTimedOut
			e.saveAndEmitWatchCursor(ctx, &cursor, "watch.timed_out")
			e.emitEvent(domain.SSEEvent{Type: "watch.tick", RoomID: rm.ID, Payload: cursor})

			switch onTimeout {
			case "fail":
				e.postSystemMessage(ctx, rm.ID, st.runID, stageExecID, domain.MsgKindWatch, "Watch Timed Out",
					fmt.Sprintf("Watch stage `%s` timed out after %d poll(s) (0 tokens).", stage.ID, pollCount))
				return domain.StageFailed, "", fmt.Errorf("watch stage %q timed out after %d poll(s)", stage.ID, pollCount)
			case "skip":
				e.postSystemMessage(ctx, rm.ID, st.runID, stageExecID, domain.MsgKindWatch, "Watch Skipped",
					fmt.Sprintf("Watch stage `%s` timed out after %d poll(s); skipping per `on_timeout: skip`.", stage.ID, pollCount))
				return domain.StageSkipped, "", nil
			default: // suspend
				title := "Watch Timed Out: " + firstNonEmpty(stage.Title, stage.ID)
				cp := domain.HITLCheckpoint{
					ID:          domain.NewID("hitl"),
					RoomID:      rm.ID,
					RunID:       st.runID,
					StageExecID: stageExecID,
					Title:       title,
					QuestionMD:  fmt.Sprintf("Watch stage `%s` expired after %d poll(s) without matching `%s`.", stage.ID, pollCount, cfg.TriggerWhen),
					Options:     []string{"Resume Watch", "Skip & Continue", "Reject"},
					Status:      domain.HITLWaiting,
				}
				if e.store != nil {
					_ = e.store.CreateHITLCheckpoint(ctx, &cp)
				}
				e.emitEvent(domain.SSEEvent{Type: "hitl.requested", RoomID: rm.ID, Payload: cp})
				e.postSystemMessage(ctx, rm.ID, st.runID, stageExecID, domain.MsgKindHITL, "Watch Suspended",
					fmt.Sprintf("Watch stage `%s` suspended after %d poll(s). Resume Watch or Skip & Continue in Web UI.", stage.ID, pollCount))
				return domain.StageWaitingHITL, "", nil
			}
		}

		// System 0 Isolated Poll Runner (0 tokens)
		pollStart := time.Now()
		cmdRes := gate.NewCommandGateRunner().Run(ctx, cmdStr, cwd, cmdTimeout, nil)
		if ctx.Err() != nil {
			cursor.Status = domain.WatchStatusCancelled
			e.saveAndEmitWatchCursor(context.Background(), &cursor, "watch.tick")
			return domain.StageFailed, "", ctx.Err()
		}

		pollCount++
		payload, isJSON := gate.ParseWatchPayload(cmdRes.Stdout)
		var entries []gate.WatchEntry
		var wholeHash string
		if isJSON {
			entries, wholeHash = gate.ExtractWatchItems(payload, cfg.ItemKeyPath)
		} else if strings.TrimSpace(cmdRes.Stdout) != "" {
			entries, wholeHash = gate.ExtractWatchItems(cmdRes.Stdout, "")
		}

		allItems := make([]any, 0, len(entries))
		for _, ent := range entries {
			allItems = append(allItems, ent.Item)
		}

		newItems, updatedSeen, changed := gate.DiffWatchEntries(entries, seenKeys, lastHash, wholeHash)
		env := gate.BuildWatchEvalEnv(payload, newItems, allItems, pollCount, cmdRes.ExitCode, changed, cmdRes.Stdout)

		triggered, evalErr := gate.EvaluateWatchTrigger(cfg.TriggerWhen, env)
		if evalErr != nil {
			return domain.StageFailed, "", fmt.Errorf("watch trigger_when %q: %w", cfg.TriggerWhen, evalErr)
		}

		// Optional System 1 noise filter before waking downstream System 2 Pod
		if triggered && strings.TrimSpace(cfg.FilterPrompt) != "" {
			keep := e.runWatchSystem1Filter(ctx, cfg.FilterProvider, cfg.FilterPrompt, newItems, payload)
			if !keep {
				triggered = false
				seenKeys = updatedSeen
				if wholeHash != "" {
					lastHash = wholeHash
				}
			}
		}

		if triggered {
			seenKeys = updatedSeen
			if wholeHash != "" {
				lastHash = wholeHash
			}
			deltaRelPath, deltaJSON, werr := e.writeWatchDeltaArtifact(ctx, st, stage, pollCount, cmdRes.ExitCode, newItems, payload)
			if werr != nil {
				return domain.StageFailed, "", fmt.Errorf("write watch delta artifact: %w", werr)
			}

			cursor.PollCount = pollCount
			cursor.LastHash = lastHash
			cursor.LastExitCode = cmdRes.ExitCode
			cursor.SeenKeys = seenKeys
			cursor.DeltaArtifact = deltaRelPath
			cursor.DeltaCount = len(newItems)
			cursor.Status = domain.WatchStatusTriggered
			cursor.NextPollAt = time.Now().UTC().Format(time.RFC3339Nano)
			e.saveAndEmitWatchCursor(ctx, &cursor, "watch.tick")

			e.emitEvent(domain.SSEEvent{
				Type:   "watch.triggered",
				RoomID: rm.ID,
				Payload: map[string]any{
					"runId":         st.runID,
					"stageId":       stage.ID,
					"pollCount":     pollCount,
					"deltaCount":    len(newItems),
					"deltaArtifact": deltaRelPath,
					"mode":          mode,
				},
			})

			if e.tracer != nil {
				e.tracer.RecordSpan(ctx, domain.TraceSpan{
					RunID:        st.runID,
					RoomID:       rm.ID,
					StageExecID:  stageExecID,
					SpanKind:     domain.SpanKindSystem0Watch,
					Name:         "watch:" + stage.ID,
					ExecutorType: "system0",
					Status:       domain.SpanStatusOK,
					DurationMs:   time.Since(pollStart).Milliseconds(),
					Attributes: map[string]any{
						"pollCount":     pollCount,
						"deltaCount":    len(newItems),
						"deltaArtifact": deltaRelPath,
					},
				}, &domain.TracePayload{
					Prompt: cmdStr,
					Output: deltaJSON,
				})
			}

			e.postSystemMessage(ctx, rm.ID, st.runID, stageExecID, domain.MsgKindWatch, "Watch Triggered",
				fmt.Sprintf("Watch stage `%s` triggered at poll #%d (delta=%d, 0 tokens). Saved `%s`.", stage.ID, pollCount, len(newItems), deltaRelPath))
			return domain.StageSucceeded, strings.TrimSpace(cfg.OnTrigger), nil
		}

		// Not triggered yet: persist deduplicated cursor and sleep until next interval
		seenKeys = updatedSeen
		if wholeHash != "" {
			lastHash = wholeHash
		}
		nextPollAt = time.Now().UTC().Add(interval)
		cursor.PollCount = pollCount
		cursor.LastHash = lastHash
		cursor.LastExitCode = cmdRes.ExitCode
		cursor.SeenKeys = seenKeys
		cursor.NextPollAt = nextPollAt.Format(time.RFC3339Nano)
		cursor.Status = domain.WatchStatusWatching
		e.saveAndEmitWatchCursor(ctx, &cursor, "watch.tick")
	}
}

func (e *Engine) saveAndEmitWatchCursor(ctx context.Context, wc *domain.WatchCursor, eventType string) {
	wc.UpdatedAt = domain.NowRFC3339()
	if e.store != nil {
		_ = e.store.UpsertWatchCursor(ctx, wc)
	}
	if eventType != "" {
		e.emitEvent(domain.SSEEvent{Type: eventType, RoomID: wc.RoomID, Payload: *wc})
	}
}

func (e *Engine) runWatchSystem1Filter(ctx context.Context, provider, filterPrompt string, newItems []any, payload any) bool {
	eval := gate.ResolveDecisionEvaluator(e.cfg, e.podRunner, provider)
	deltaBytes, _ := json.MarshalIndent(map[string]any{
		"new_items": newItems,
		"payload":   payload,
	}, "", "  ")
	resp, err := eval.Evaluate(ctx, gate.EvalRequest{
		State: string(deltaBytes),
		Questions: []playbook.DecisionQuestion{
			{ID: "relevant", Kind: "noul", Prompt: filterPrompt},
		},
	})
	if err != nil {
		return true // Fail open if System 1 filter errors so real events are not silently lost
	}
	if ans, ok := resp.Answers["relevant"]; ok {
		switch v := ans.Value.(type) {
		case float64:
			return v >= 0.5
		case bool:
			return v
		}
	}
	return true
}

func (e *Engine) writeWatchDeltaArtifact(
	ctx context.Context,
	st *execState,
	stage playbook.Stage,
	pollCount int,
	exitCode int,
	newItems []any,
	payload any,
) (string, string, error) {
	rm := st.getRoom()
	deltaObj := map[string]any{
		"stage_id":     stage.ID,
		"run_id":       st.runID,
		"poll_count":   pollCount,
		"delta_count":  len(newItems),
		"exit_code":    exitCode,
		"new_items":    newItems,
		"payload":      payload,
		"triggered_at": domain.NowRFC3339(),
	}
	b, err := json.MarshalIndent(deltaObj, "", "  ")
	if err != nil {
		return "", "", err
	}

	fileName := safeArtifactFileSegment(stage.ID) + "_delta.json"
	relPath := filepath.ToSlash(filepath.Join(".ao", "artifacts", fileName))
	workDir := firstNonEmpty(rm.WorktreePath, rm.RepoPath)
	var absPath string
	if workDir != "" {
		absPath = filepath.Join(workDir, ".ao", "artifacts", fileName)
		_ = agy.EnsureGitInfoExclude(workDir, ".ao/artifacts/")
	} else {
		dataDir := "data"
		if e.cfg != nil && strings.TrimSpace(e.cfg.DataDir) != "" {
			dataDir = e.cfg.DataDir
		}
		absPath = filepath.Join(dataDir, "rooms", rm.ID, "artifacts", fileName)
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(absPath, append(b, '\n'), 0o644); err != nil {
		return "", "", err
	}

	artKey := stage.ID + "_delta"
	if e.store != nil {
		art := &domain.Artifact{
			RoomID:          rm.ID,
			RunID:           st.runID,
			ArtifactKey:     artKey,
			Title:           firstNonEmpty(stage.Title, stage.ID) + " Delta",
			Format:          "json",
			ContentMD:       string(b),
			ProducedByActor: "act_sys_0",
			ChangeNote:      fmt.Sprintf("Watch poll #%d (%d new item(s))", pollCount, len(newItems)),
		}
		if e.store.SaveArtifactNextVersion(ctx, art) == nil {
			st.setArtifact(*art)
			e.emitEvent(domain.SSEEvent{Type: "artifact.saved", RoomID: rm.ID, Payload: art})
		}
	}
	return relPath, string(b), nil
}

func parseDurationOr(raw string, def time.Duration) time.Duration {
	if strings.TrimSpace(raw) == "" {
		return def
	}
	d, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil || d <= 0 {
		return def
	}
	return d
}

func safeArtifactFileSegment(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "watch"
	}
	return out
}
