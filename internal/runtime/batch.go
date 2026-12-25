package runtime

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agy-orchestrator/internal/agy"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/store"
)

type BatchItemSpec struct {
	Key           string            `json:"key"`
	Title         string            `json:"title"`
	SourceType    string            `json:"sourceType,omitempty"`
	SourceURL     string            `json:"sourceUrl,omitempty"`
	PlaybookID    string            `json:"playbookId,omitempty"`
	DependsOn     []string          `json:"dependsOn,omitempty"`
	ExpectedPaths []string          `json:"expectedPaths,omitempty"`
	Prompt        string            `json:"prompt,omitempty"`
	Vars          map[string]string `json:"vars,omitempty"`
}

type BatchStartRequest struct {
	PlaybookID          string          `json:"playbookId"`
	Title               string          `json:"title,omitempty"`
	RepoPath            string          `json:"repoPath"`
	BaseBranch          string          `json:"baseBranch,omitempty"`
	WorkspaceMode       string          `json:"workspaceMode,omitempty"`
	QueueFile           string          `json:"queueFile,omitempty"`
	OnlyItems           []string        `json:"onlyItems,omitempty"`
	BatchFilter         string          `json:"batchFilter,omitempty"`
	Limit               int             `json:"limit,omitempty"`
	IncludeDone         bool            `json:"includeDone,omitempty"`
	Items               []BatchItemSpec `json:"items,omitempty"`
	MaxConcurrency      int             `json:"maxConcurrency,omitempty"`
	AutoMerge           *bool           `json:"autoMerge,omitempty"`
	AvoidPathOverlap    *bool           `json:"avoidPathOverlap,omitempty"`
	IgnoredOverlapPaths []string        `json:"ignoredOverlapPaths,omitempty"`
	MergeCommitTemplate string          `json:"mergeCommitTemplate,omitempty"`
	PostMergeVerify     []string        `json:"postMergeVerify,omitempty"`
	OnMergeConflict     string          `json:"onMergeConflict,omitempty"` // pause_item | skip_merge | resolve_pod
	DryRun              bool            `json:"dryRun,omitempty"`
}

// ComputeBatchWaves performs topological wave assignment (Wave 1, Wave 2, ...) and rejects unknown deps or cycles.
func ComputeBatchWaves(specs []BatchItemSpec, preSatisfied []string) ([]domain.BatchItem, int, error) {
	if len(specs) == 0 {
		return nil, 0, fmt.Errorf("at least one batch item is required")
	}
	preSet := map[string]bool{}
	for _, p := range preSatisfied {
		if tr := strings.TrimSpace(p); tr != "" {
			preSet[tr] = true
		}
	}

	byKey := make(map[string]BatchItemSpec, len(specs))
	order := make([]string, 0, len(specs))
	for _, s := range specs {
		k := strings.TrimSpace(s.Key)
		if k == "" {
			return nil, 0, fmt.Errorf("batch item key is required")
		}
		if _, dup := byKey[k]; dup {
			return nil, 0, fmt.Errorf("duplicate batch item key %q", k)
		}
		s.Key = k
		byKey[k] = s
		order = append(order, k)
	}

	for _, k := range order {
		s := byKey[k]
		for _, dep := range s.DependsOn {
			d := strings.TrimSpace(dep)
			if d == k {
				return nil, 0, fmt.Errorf("batch item %q cannot depend on itself", k)
			}
			if _, inBatch := byKey[d]; !inBatch && !preSet[d] {
				return nil, 0, fmt.Errorf("batch item %q depends on unknown item %q", k, d)
			}
		}
	}

	assignedWave := make(map[string]int, len(order))
	waveNum := 0
	for len(assignedWave) < len(order) {
		waveNum++
		var ready []string
		for _, k := range order {
			if assignedWave[k] > 0 {
				continue
			}
			depsOK := true
			for _, dep := range byKey[k].DependsOn {
				d := strings.TrimSpace(dep)
				if !preSet[d] && assignedWave[d] == 0 {
					depsOK = false
					break
				}
			}
			if depsOK {
				ready = append(ready, k)
			}
		}
		if len(ready) == 0 {
			var unresolved []string
			for _, k := range order {
				if assignedWave[k] == 0 {
					unresolved = append(unresolved, k)
				}
			}
			return nil, 0, fmt.Errorf("dependency cycle detected among batch items: %s", strings.Join(unresolved, ", "))
		}
		for _, k := range ready {
			assignedWave[k] = waveNum
		}
	}

	out := make([]domain.BatchItem, 0, len(order))
	for _, k := range order {
		s := byKey[k]
		out = append(out, domain.BatchItem{
			ItemKey:       k,
			Title:         firstNonEmpty(s.Title, k),
			SourceType:    strings.TrimSpace(s.SourceType),
			SourceURL:     strings.TrimSpace(s.SourceURL),
			PlaybookID:    strings.TrimSpace(s.PlaybookID),
			WaveIndex:     assignedWave[k],
			DependsOn:     s.DependsOn,
			ExpectedPaths: s.ExpectedPaths,
			Prompt:        s.Prompt,
			Vars:          s.Vars,
			Status:        domain.BatchItemPending,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].WaveIndex != out[j].WaveIndex {
			return out[i].WaveIndex < out[j].WaveIndex
		}
		return i < j
	})
	for i := range out {
		out[i].BatchOrder = i
	}
	return out, waveNum, nil
}

func normBatchPathPrefix(p string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	clean = strings.Trim(clean, "/")
	if clean == "" || clean == "." || clean == "**" || clean == "*" {
		return "*"
	}
	for strings.HasSuffix(clean, "/**") || strings.HasSuffix(clean, "/*") {
		if strings.HasSuffix(clean, "/**") {
			clean = strings.TrimSuffix(clean, "/**")
		} else {
			clean = strings.TrimSuffix(clean, "/*")
		}
		clean = strings.Trim(clean, "/")
		if clean == "" {
			return "*"
		}
	}
	return clean
}

func hasPathOverlap(a, b []string, ignored ...[]string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	ignoreSet := map[string]bool{}
	for _, list := range ignored {
		for _, p := range list {
			if n := normBatchPathPrefix(p); n != "" && n != "*" {
				ignoreSet[n] = true
			}
		}
	}
	var pa, pb []string
	for _, p := range a {
		n := normBatchPathPrefix(p)
		if n != "" && !ignoreSet[n] {
			pa = append(pa, n)
		}
	}
	for _, p := range b {
		n := normBatchPathPrefix(p)
		if n != "" && !ignoreSet[n] {
			pb = append(pb, n)
		}
	}
	for _, x := range pa {
		for _, y := range pb {
			if x == "*" || y == "*" || x == y || strings.HasPrefix(x, y+"/") || strings.HasPrefix(y, x+"/") {
				return true
			}
		}
	}
	return false
}

func isGitDir(ctx context.Context, repoPath string) bool {
	if strings.TrimSpace(repoPath) == "" {
		return false
	}
	_, err := runGitCmd(ctx, repoPath, "rev-parse", "--git-dir")
	return err == nil
}

func detectGitBranch(ctx context.Context, repoPath string) string {
	if strings.TrimSpace(repoPath) == "" {
		return "main"
	}
	out, err := runGitCmd(ctx, repoPath, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "main"
	}
	br := strings.TrimSpace(out)
	if br == "" || br == "HEAD" {
		return "main"
	}
	return br
}

func (e *Engine) subscribeBatch(batchID string) chan struct{} {
	ch := make(chan struct{}, 1)
	e.batchMu.Lock()
	if e.batchSubs == nil {
		e.batchSubs = map[string]chan struct{}{}
	}
	e.batchSubs[batchID] = ch
	e.batchMu.Unlock()
	return ch
}

func (e *Engine) unsubscribeBatch(batchID string) {
	e.batchMu.Lock()
	delete(e.batchSubs, batchID)
	e.batchMu.Unlock()
}

func (e *Engine) notifyRunFinished() {
	e.batchMu.Lock()
	for _, ch := range e.batchSubs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	e.batchMu.Unlock()
}

func (e *Engine) StartBatch(ctx context.Context, req BatchStartRequest) (domain.BatchDetail, error) {
	if !req.DryRun && e.store == nil {
		return domain.BatchDetail{}, fmt.Errorf("store unavailable")
	}
	if strings.TrimSpace(req.PlaybookID) == "" && len(req.Items) == 0 {
		return domain.BatchDetail{}, fmt.Errorf("playbookId is required")
	}
	if strings.TrimSpace(req.RepoPath) == "" {
		return domain.BatchDetail{}, fmt.Errorf("repoPath is required")
	}
	if strings.TrimSpace(req.QueueFile) != "" && len(req.Items) > 0 {
		return domain.BatchDetail{}, fmt.Errorf("specify either queueFile or items, not both")
	}

	repoPath := strings.TrimSpace(req.RepoPath)
	if abs, err := filepath.Abs(repoPath); err == nil {
		repoPath = abs
	}

	queuePath := strings.TrimSpace(req.QueueFile)
	specs := req.Items
	var preSatisfied []string
	if queuePath != "" {
		resolvedQueue := queuePath
		if !filepath.IsAbs(resolvedQueue) {
			resolvedQueue = filepath.Join(repoPath, resolvedQueue)
		}
		var err error
		specs, preSatisfied, err = LoadBatchItemsFromQueueFile(resolvedQueue, QueueLoadOptions{
			OnlyItems:   req.OnlyItems,
			BatchFilter: req.BatchFilter,
			Limit:       req.Limit,
			IncludeDone: req.IncludeDone,
		})
		if err != nil {
			return domain.BatchDetail{}, err
		}
		queuePath = resolvedQueue
	}

	for _, it := range specs {
		pbID := firstNonEmpty(it.PlaybookID, req.PlaybookID)
		if pbID == "" {
			return domain.BatchDetail{}, fmt.Errorf("playbookId missing for item %s", it.Key)
		}
		if _, ok := e.GetPlaybookForRepo(pbID, repoPath); !ok {
			return domain.BatchDetail{}, fmt.Errorf("playbook %q not loaded (checked %s/.ao/playbooks and global catalog)", pbID, repoPath)
		}
	}

	items, totalWaves, err := ComputeBatchWaves(specs, preSatisfied)
	if err != nil {
		return domain.BatchDetail{}, err
	}

	maxConc := req.MaxConcurrency
	if maxConc <= 0 {
		maxConc = 2
	}
	if maxConc > 8 {
		maxConc = 8
	}
	autoMerge := true
	if req.AutoMerge != nil {
		autoMerge = *req.AutoMerge
	}
	avoidOverlap := true
	if req.AvoidPathOverlap != nil {
		avoidOverlap = *req.AvoidPathOverlap
	}
	var pbBatch *playbook.BatchPolicyConfig
	pbWSMode := ""
	if pb, ok := e.GetPlaybookForRepo(req.PlaybookID, repoPath); ok {
		pbBatch = pb.Batch
		pbWSMode = strings.TrimSpace(pb.WorkspaceMode)
	}
	wsMode := firstNonEmpty(req.WorkspaceMode, pbWSMode, domain.WorkspaceGitWorktree)
	repoIsGit := isGitDir(ctx, repoPath)
	if wsMode == domain.WorkspaceGitWorktree && !repoIsGit {
		wsMode = domain.WorkspaceProjectDir
		autoMerge = false
	}
	ignoredOverlap := append([]string(nil), req.IgnoredOverlapPaths...)
	if len(ignoredOverlap) == 0 && pbBatch != nil {
		ignoredOverlap = append(ignoredOverlap, pbBatch.IgnoredOverlapPaths...)
	}
	if queuePath != "" {
		if rel, rerr := filepath.Rel(repoPath, queuePath); rerr == nil && !strings.HasPrefix(rel, "..") {
			ignoredOverlap = append(ignoredOverlap, filepath.ToSlash(rel))
		}
	}
	mergeCommitTpl := strings.TrimSpace(req.MergeCommitTemplate)
	if mergeCommitTpl == "" && pbBatch != nil {
		mergeCommitTpl = strings.TrimSpace(pbBatch.MergeCommitTemplate)
	}
	postMergeVerify := append([]string(nil), req.PostMergeVerify...)
	if len(postMergeVerify) == 0 && pbBatch != nil {
		postMergeVerify = append(postMergeVerify, pbBatch.PostMergeVerify...)
	}
	conflictPolicy := strings.TrimSpace(req.OnMergeConflict)
	if conflictPolicy == "" && pbBatch != nil {
		conflictPolicy = strings.TrimSpace(pbBatch.OnMergeConflict)
	}
	conflictPolicy = firstNonEmpty(conflictPolicy, "pause_item")
	switch conflictPolicy {
	case "pause_item", "skip_merge", "resolve_pod":
	default:
		return domain.BatchDetail{}, fmt.Errorf("invalid onMergeConflict %q (expected pause_item|skip_merge|resolve_pod)", conflictPolicy)
	}
	baseBranch := ""
	if repoIsGit {
		baseBranch = firstNonEmpty(req.BaseBranch, detectGitBranch(ctx, repoPath))
	}
	title := firstNonEmpty(req.Title, fmt.Sprintf("%s batch (%d items)", req.PlaybookID, len(items)))

	batch := domain.BatchRun{
		PlaybookID:          req.PlaybookID,
		Title:               title,
		RepoPath:            repoPath,
		BaseBranch:          baseBranch,
		WorkspaceMode:       wsMode,
		QueueFilePath:       queuePath,
		MaxConcurrency:      maxConc,
		AutoMerge:           autoMerge,
		AvoidPathOverlap:    avoidOverlap,
		IgnoredOverlapPaths: ignoredOverlap,
		MergeCommitTemplate: mergeCommitTpl,
		PostMergeVerify:     postMergeVerify,
		OnMergeConflict:     conflictPolicy,
		Status:              domain.BatchRunning,
		CurrentWave:         1,
		TotalWaves:          totalWaves,
		TotalItems:          len(items),
		PreSatisfied:        preSatisfied,
	}

	if req.DryRun {
		batch.Status = "DRY_RUN"
		return domain.BatchDetail{
			Batch: batch,
			Items: items,
			Waves: store.GroupBatchWaves(items),
		}, nil
	}

	parentRM := domain.Room{
		PlaybookID:    batch.PlaybookID,
		Title:         "[Batch] " + batch.Title,
		Status:        domain.RoomRunning,
		WorkspaceMode: domain.WorkspaceScratchRO,
		RepoPath:      batch.RepoPath,
		BaseBranch:    batch.BaseBranch,
		ContextMeta: map[string]any{
			"batchKind": "wave_orchestrator",
			"waves":     totalWaves,
			"items":     len(items),
		},
	}
	if err := e.store.CreateRoom(ctx, &parentRM); err != nil {
		return domain.BatchDetail{}, fmt.Errorf("create batch parent room: %w", err)
	}
	batch.ParentRoomID = parentRM.ID
	if err := e.store.CreateBatchRun(ctx, &batch, items); err != nil {
		return domain.BatchDetail{}, fmt.Errorf("create batch run: %w", err)
	}

	detail, err := e.store.GetBatchDetail(ctx, batch.ID)
	if err != nil {
		return domain.BatchDetail{}, err
	}
	e.emitEvent(domain.SSEEvent{Type: "batch.started", RoomID: batch.ParentRoomID, Payload: detail})

	e.startBatchLoop(batch)
	return detail, nil
}

func (e *Engine) startBatchLoop(batch domain.BatchRun) {
	batchCtx, cancel := context.WithCancel(context.Background())
	e.batchMu.Lock()
	if e.activeBatches == nil {
		e.activeBatches = map[string]context.CancelFunc{}
	}
	e.activeBatches[batch.ID] = cancel
	e.batchMu.Unlock()

	go func() {
		defer func() {
			e.batchMu.Lock()
			delete(e.activeBatches, batch.ID)
			e.batchMu.Unlock()
			cancel()
		}()
		e.runBatchLoop(batchCtx, batch)
	}()
}

func (e *Engine) CancelBatch(ctx context.Context, batchID string) (domain.BatchDetail, error) {
	if e.store == nil {
		return domain.BatchDetail{}, fmt.Errorf("store unavailable")
	}
	detail, err := e.store.GetBatchDetail(ctx, batchID)
	if err != nil {
		return domain.BatchDetail{}, err
	}

	e.batchMu.Lock()
	cancel := e.activeBatches[batchID]
	e.batchMu.Unlock()
	if cancel != nil {
		cancel()
	}

	for i := range detail.Items {
		it := &detail.Items[i]
		switch it.Status {
		case domain.BatchItemRunning, domain.BatchItemWaitingHITL:
			if it.RoomID != "" && it.RunID != "" {
				_ = e.CancelRun(ctx, it.RoomID, it.RunID)
			}
			it.Status = domain.BatchItemCancelled
			it.FinishedAt = domain.NowRFC3339()
			_ = e.store.UpdateBatchItem(ctx, it)
		case domain.BatchItemPending, domain.BatchItemInterrupted:
			it.Status = domain.BatchItemCancelled
			it.FinishedAt = domain.NowRFC3339()
			_ = e.store.UpdateBatchItem(ctx, it)
		}
	}
	_ = e.store.UpdateBatchRunStatus(ctx, batchID, domain.BatchCancelled, detail.Batch.CurrentWave, true)
	if detail.Batch.ParentRoomID != "" {
		_ = e.store.UpdateRoomStatus(ctx, detail.Batch.ParentRoomID, domain.RoomFailed)
	}
	updated, _ := e.store.GetBatchDetail(ctx, batchID)
	e.emitEvent(domain.SSEEvent{Type: "batch.completed", RoomID: detail.Batch.ParentRoomID, Payload: updated})
	return updated, nil
}

func (e *Engine) ResumeBatch(ctx context.Context, batchID string) (domain.BatchDetail, error) {
	if e.store == nil {
		return domain.BatchDetail{}, fmt.Errorf("store unavailable")
	}
	e.batchMu.Lock()
	_, alreadyActive := e.activeBatches[batchID]
	e.batchMu.Unlock()
	if alreadyActive {
		return e.store.GetBatchDetail(ctx, batchID)
	}

	detail, err := e.store.GetBatchDetail(ctx, batchID)
	if err != nil {
		return domain.BatchDetail{}, err
	}
	if detail.Batch.Status == domain.BatchCompleted || detail.Batch.Status == domain.BatchCancelled {
		return detail, nil
	}
	for i := range detail.Items {
		it := &detail.Items[i]
		if it.Status == domain.BatchItemInterrupted {
			it.Status = domain.BatchItemPending
			it.RoomID = ""
			it.RunID = ""
			it.StartedAt = ""
			it.FinishedAt = ""
			_ = e.store.UpdateBatchItem(ctx, it)
		}
	}
	_ = e.store.UpdateBatchRunStatus(ctx, batchID, domain.BatchRunning, detail.Batch.CurrentWave, false)
	if detail.Batch.ParentRoomID != "" {
		_ = e.store.UpdateRoomStatus(ctx, detail.Batch.ParentRoomID, domain.RoomRunning)
	}
	updated, err := e.store.GetBatchDetail(ctx, batchID)
	if err != nil {
		return domain.BatchDetail{}, err
	}
	e.startBatchLoop(updated.Batch)
	return updated, nil
}

func (e *Engine) runBatchLoop(ctx context.Context, batch domain.BatchRun) {
	ch := e.subscribeBatch(batch.ID)
	defer e.unsubscribeBatch(batch.ID)

	preSet := map[string]bool{}
	for _, p := range batch.PreSatisfied {
		preSet[p] = true
	}

	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()

	curWave := batch.CurrentWave
	if curWave <= 0 {
		curWave = 1
	}

	for {
		items, err := e.store.ListBatchItems(context.Background(), batch.ID)
		if err != nil {
			return
		}

		// 1. Reconcile running / waiting-HITL items with child Run status
		for i := range items {
			it := &items[i]
			if (it.Status != domain.BatchItemRunning && it.Status != domain.BatchItemWaitingHITL) || it.RunID == "" {
				continue
			}
			run, rerr := e.store.GetRun(context.Background(), it.RunID)
			if rerr != nil {
				continue
			}
			rm, _ := e.store.GetRoom(context.Background(), it.RoomID)

			switch run.Status {
			case domain.RunWaitingHITL:
				if it.Status != domain.BatchItemWaitingHITL {
					it.Status = domain.BatchItemWaitingHITL
					_ = e.store.UpdateBatchItem(context.Background(), it)
					e.emitEvent(domain.SSEEvent{Type: "batch.item_updated", RoomID: batch.ParentRoomID, Payload: it})
				}
			case domain.RunRunning:
				if it.Status == domain.BatchItemWaitingHITL {
					it.Status = domain.BatchItemRunning
					_ = e.store.UpdateBatchItem(context.Background(), it)
					e.emitEvent(domain.SSEEvent{Type: "batch.item_updated", RoomID: batch.ParentRoomID, Payload: it})
				}
			case domain.RunCompleted:
				e.finalizeSucceededBatchItem(ctx, batch, it, rm)
			case domain.RunFailed, domain.RunCancelled, domain.RunInterrupted:
				if run.Status == domain.RunCancelled || ctx.Err() != nil {
					it.Status = domain.BatchItemCancelled
				} else {
					it.Status = domain.BatchItemFailed
				}
				it.ErrorMessage = "child run finished with status " + run.Status
				it.FinishedAt = domain.NowRFC3339()
				_ = e.store.UpdateBatchItem(context.Background(), it)
				e.emitEvent(domain.SSEEvent{Type: "batch.item_updated", RoomID: batch.ParentRoomID, Payload: it})
			}
		}

		// Re-read after reconciliation
		items, _ = e.store.ListBatchItems(context.Background(), batch.ID)
		byKey := make(map[string]domain.BatchItem, len(items))
		for _, it := range items {
			byKey[it.ItemKey] = it
		}

		// 2. Cascade skip pending items whose upstream dependency failed/conflicted/skipped/cancelled
		for i := range items {
			it := &items[i]
			if it.Status != domain.BatchItemPending {
				continue
			}
			blockedBy := ""
			for _, dep := range it.DependsOn {
				if preSet[dep] {
					continue
				}
				up, ok := byKey[dep]
				if !ok {
					blockedBy = dep
					break
				}
				switch up.Status {
				case domain.BatchItemFailed, domain.BatchItemMergeConflict, domain.BatchItemSkipped, domain.BatchItemCancelled, domain.BatchItemInterrupted:
					blockedBy = dep
				}
				if blockedBy != "" {
					break
				}
			}
			if blockedBy != "" {
				it.Status = domain.BatchItemSkipped
				it.ErrorMessage = "blocked by upstream " + blockedBy
				it.FinishedAt = domain.NowRFC3339()
				_ = e.store.UpdateBatchItem(context.Background(), it)
				byKey[it.ItemKey] = *it
				e.emitEvent(domain.SSEEvent{Type: "batch.item_updated", RoomID: batch.ParentRoomID, Payload: it})
			}
		}

		// 3. Launch ready items while concurrency < MaxConcurrency
		activeCount := 0
		var activePaths [][]string
		for _, it := range items {
			if it.Status == domain.BatchItemRunning || it.Status == domain.BatchItemMerging {
				activeCount++
				activePaths = append(activePaths, it.ExpectedPaths)
			}
		}

		if ctx.Err() == nil {
			for i := range items {
				if activeCount >= batch.MaxConcurrency {
					break
				}
				cand := &items[i]
				if cand.Status != domain.BatchItemPending {
					continue
				}
				allDepsOK := true
				for _, dep := range cand.DependsOn {
					if preSet[dep] {
						continue
					}
					if up, ok := byKey[dep]; !ok || up.Status != domain.BatchItemSucceeded {
						allDepsOK = false
						break
					}
				}
				if !allDepsOK {
					continue
				}
				if batch.AvoidPathOverlap && activeCount > 0 {
					conflictActive := false
					for _, ap := range activePaths {
						if hasPathOverlap(cand.ExpectedPaths, ap, batch.IgnoredOverlapPaths) {
							conflictActive = true
							break
						}
					}
					if conflictActive {
						continue
					}
				}

				pbID := firstNonEmpty(cand.PlaybookID, batch.PlaybookID)
				ctxMeta := map[string]any{}
				if len(cand.Vars) > 0 {
					varsMap := make(map[string]any, len(cand.Vars))
					for k, v := range cand.Vars {
						varsMap[k] = v
					}
					ctxMeta["vars"] = varsMap
				}
				if cand.SourceType != "" {
					ctxMeta["sourceType"] = cand.SourceType
				}
				if cand.SourceURL != "" {
					ctxMeta["sourceUrl"] = cand.SourceURL
				}
				if len(ctxMeta) == 0 {
					ctxMeta = nil
				}
				childRM := domain.Room{
					ParentRoomID:  batch.ParentRoomID,
					BatchOrder:    cand.BatchOrder,
					PlaybookID:    pbID,
					Title:         cand.Title,
					Status:        domain.RoomIntake,
					WorkspaceMode: batch.WorkspaceMode,
					RepoPath:      batch.RepoPath,
					BaseBranch:    batch.BaseBranch,
					ContextMeta:   ctxMeta,
				}
				if err := e.store.CreateRoom(context.Background(), &childRM); err != nil {
					cand.Status = domain.BatchItemFailed
					cand.ErrorMessage = "create child room: " + err.Error()
					cand.FinishedAt = domain.NowRFC3339()
					_ = e.store.UpdateBatchItem(context.Background(), cand)
					e.emitEvent(domain.SSEEvent{Type: "batch.item_updated", RoomID: batch.ParentRoomID, Payload: cand})
					continue
				}
				childRun, rerr := e.StartRun(context.Background(), childRM.ID, domain.TriggerInitialDAG, cand.Prompt)
				if rerr != nil {
					cand.RoomID = childRM.ID
					cand.Status = domain.BatchItemFailed
					cand.ErrorMessage = "start child run: " + rerr.Error()
					cand.FinishedAt = domain.NowRFC3339()
					_ = e.store.UpdateBatchItem(context.Background(), cand)
					e.emitEvent(domain.SSEEvent{Type: "batch.item_updated", RoomID: batch.ParentRoomID, Payload: cand})
					continue
				}
				cand.RoomID = childRM.ID
				cand.RunID = childRun.ID
				cand.Status = domain.BatchItemRunning
				cand.StartedAt = domain.NowRFC3339()
				_ = e.store.UpdateBatchItem(context.Background(), cand)
				byKey[cand.ItemKey] = *cand
				activeCount++
				activePaths = append(activePaths, cand.ExpectedPaths)

				if cand.WaveIndex > curWave {
					curWave = cand.WaveIndex
					_ = e.store.UpdateBatchRunStatus(context.Background(), batch.ID, domain.BatchRunning, curWave, false)
					e.emitEvent(domain.SSEEvent{Type: "batch.wave_advanced", RoomID: batch.ParentRoomID, Payload: map[string]any{
						"batchId": batch.ID, "wave": curWave,
					}})
				}
				e.emitEvent(domain.SSEEvent{Type: "batch.item_updated", RoomID: batch.ParentRoomID, Payload: cand})
			}
		}

		// 4. Terminal completion check
		items, _ = e.store.ListBatchItems(context.Background(), batch.ID)
		pendingOrRunning := 0
		succeeded := 0
		failures := 0
		for _, it := range items {
			switch it.Status {
			case domain.BatchItemPending, domain.BatchItemRunning, domain.BatchItemWaitingHITL, domain.BatchItemMerging:
				pendingOrRunning++
			case domain.BatchItemSucceeded:
				succeeded++
			default:
				failures++
			}
		}
		if pendingOrRunning == 0 {
			finalStatus := domain.BatchCompleted
			if ctx.Err() != nil {
				finalStatus = domain.BatchCancelled
			} else if failures > 0 {
				if succeeded > 0 {
					finalStatus = domain.BatchPartialFailed
				} else {
					finalStatus = domain.BatchFailed
				}
			}
			_ = e.store.UpdateBatchRunStatus(context.Background(), batch.ID, finalStatus, curWave, true)
			if batch.ParentRoomID != "" {
				parentStatus := domain.RoomApproved
				if finalStatus != domain.BatchCompleted {
					parentStatus = domain.RoomFailed
				}
				_ = e.store.UpdateRoomStatus(context.Background(), batch.ParentRoomID, parentStatus)
			}
			finalDetail, _ := e.store.GetBatchDetail(context.Background(), batch.ID)
			e.emitEvent(domain.SSEEvent{Type: "batch.completed", RoomID: batch.ParentRoomID, Payload: finalDetail})
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-ch:
		case <-ticker.C:
		}
	}
}

func renderMergeCommitTemplate(tpl string, batch domain.BatchRun, it *domain.BatchItem, branchName string) string {
	t := strings.TrimSpace(tpl)
	if t == "" {
		return ""
	}
	changeID := ""
	issue := ""
	if it != nil && it.Vars != nil {
		changeID = strings.TrimSpace(it.Vars["change_id"])
		issue = strings.TrimSpace(it.Vars["github_issue"])
	}
	if changeID == "" && it != nil {
		changeID = it.ItemKey
	}
	repl := strings.NewReplacer(
		"{{item.key}}", it.ItemKey,
		"{{item.title}}", it.Title,
		"{{item.change_id}}", changeID,
		"{{item.github_issue}}", issue,
		"{{branch}}", branchName,
		"{{base}}", batch.BaseBranch,
	)
	out := strings.TrimSpace(repl.Replace(t))
	// Clean empty issue suffix like "(Closes #)" if github_issue was empty
	out = strings.ReplaceAll(out, " (Closes #)", "")
	out = strings.ReplaceAll(out, "(Closes #)", "")
	return strings.TrimSpace(out)
}

func (e *Engine) finalizeSucceededBatchItem(ctx context.Context, batch domain.BatchRun, it *domain.BatchItem, rm domain.Room) {
	if batch.AutoMerge && batch.WorkspaceMode == domain.WorkspaceGitWorktree && rm.WorktreePath != "" {
		it.Status = domain.BatchItemMerging
		_ = e.store.UpdateBatchItem(context.Background(), it)
		e.emitEvent(domain.SSEEvent{Type: "batch.item_updated", RoomID: batch.ParentRoomID, Payload: it})

		mergeOpts := agy.MergeOptions{
			CommitMessage:   renderMergeCommitTemplate(batch.MergeCommitTemplate, batch, it, rm.BranchName),
			PostMergeVerify: batch.PostMergeVerify,
		}
		afterMerge := func(mergeSHA string) error {
			if batch.QueueFilePath != "" {
				return SyncQueueFileItemDone(ctx, rm.RepoPath, batch.QueueFilePath, it.ItemKey, mergeSHA)
			}
			return nil
		}

		sha, merr := e.workspaceMgr.MergeAndFinalizeWithOptions(
			ctx, rm.RepoPath, rm.WorktreePath, batch.BaseBranch, rm.BranchName, rm.IsolatedGitMeta, mergeOpts, afterMerge,
		)
		if merr != nil {
			var mce *agy.MergeConflictError
			if errors.As(merr, &mce) && batch.OnMergeConflict == "resolve_pod" {
				if rerr := e.resolveBatchMergeConflict(ctx, batch, it, rm, mce); rerr == nil {
					sha, merr = e.workspaceMgr.MergeAndFinalizeWithOptions(
						ctx, rm.RepoPath, rm.WorktreePath, batch.BaseBranch, rm.BranchName, rm.IsolatedGitMeta, mergeOpts, afterMerge,
					)
				} else {
					merr = fmt.Errorf("%v (resolve_pod failed: %v)", merr, rerr)
				}
			}
		}
		if merr != nil {
			var mce *agy.MergeConflictError
			var conflictFiles []string
			if errors.As(merr, &mce) {
				conflictFiles = mce.Files
			}
			it.ConflictFiles = conflictFiles
			it.ErrorMessage = merr.Error()
			it.FinishedAt = domain.NowRFC3339()
			if batch.OnMergeConflict == "skip_merge" {
				it.Status = domain.BatchItemSucceeded
			} else {
				it.Status = domain.BatchItemMergeConflict
			}
			_ = e.store.UpdateBatchItem(context.Background(), it)
			e.emitEvent(domain.SSEEvent{Type: "batch.item_updated", RoomID: batch.ParentRoomID, Payload: it})
			return
		}

		_ = e.store.UpdateRoomStatus(context.Background(), rm.ID, domain.RoomMerged)
		e.emitEvent(domain.SSEEvent{Type: "room.status", RoomID: rm.ID, Payload: map[string]string{"status": domain.RoomMerged}})
		_ = e.workspaceMgr.RemoveWorktree(context.Background(), rm.RepoPath, rm.WorktreePath, rm.IsolatedGitMeta)
		_ = agy.DeleteManagedBranch(context.Background(), rm.RepoPath, rm.BranchName, false)
		it.MergeSHA = sha
	} else if batch.QueueFilePath != "" {
		_ = SyncQueueFileItemDone(ctx, rm.RepoPath, batch.QueueFilePath, it.ItemKey, "")
	}

	it.Status = domain.BatchItemSucceeded
	it.FinishedAt = domain.NowRFC3339()
	_ = e.store.UpdateBatchItem(context.Background(), it)
	e.emitEvent(domain.SSEEvent{Type: "batch.item_updated", RoomID: batch.ParentRoomID, Payload: it})
}

func (e *Engine) resolveBatchMergeConflict(ctx context.Context, batch domain.BatchRun, it *domain.BatchItem, rm domain.Room, mce *agy.MergeConflictError) error {
	conflictFiles, err := e.workspaceMgr.StartWorktreeConflictMerge(ctx, rm.RepoPath, rm.WorktreePath, batch.BaseBranch, rm.IsolatedGitMeta)
	if err != nil {
		return err
	}
	if len(conflictFiles) == 0 {
		return nil // clean merge into worktree!
	}

	resolverModel := "gemini-helium-high"
	if pb, ok := e.GetPlaybookForRepo(firstNonEmpty(it.PlaybookID, batch.PlaybookID), rm.RepoPath); ok && pb.Batch != nil {
		if strings.TrimSpace(pb.Batch.ResolverModel) != "" {
			resolverModel = strings.TrimSpace(pb.Batch.ResolverModel)
		} else if rr := strings.TrimSpace(pb.Batch.ResolverRole); rr != "" {
			if r, rok := pb.Roles[rr]; rok && r.EffectiveModel() != "" {
				resolverModel = r.EffectiveModel()
			}
		}
	}

	e.postSystemMessage(ctx, rm.ID, it.RunID, "", domain.MsgKindGuardrail, "Conflict Resolver Pod",
		fmt.Sprintf("Spawning scoped Helium conflict-resolver Pod (`%s`) on %d file(s): `%s`.", resolverModel, len(conflictFiles), strings.Join(conflictFiles, "`, `")))

	prompt := fmt.Sprintf(
		"Resolve ONLY the git merge conflicts in `%s` after merging `%s` into this worktree branch `%s`.\n"+
			"Conflicting files (ALLOWED SCOPE ONLY): `%s`.\n"+
			"Rules:\n"+
			"1. Preserve BOTH sides' verified changes cleanly (never drop features or tests from `%s` or from item `%s`).\n"+
			"2. Remove all conflict markers (`<<<<<<<`, `=======`, `>>>>>>>`).\n"+
			"3. Run verification checks if applicable, then stage resolved files and run `git commit --no-edit`.\n"+
			"4. Do NOT touch any file outside the conflict list.",
		rm.WorktreePath, batch.BaseBranch, rm.BranchName, strings.Join(conflictFiles, "`, `"), batch.BaseBranch, it.ItemKey,
	)

	guard := domain.PodGuardrails{
		AllowedPaths:     conflictFiles,
		ProtectedPaths:   []string{".env*", "*.pem", "*.key", ".git/**"},
		OnScopeViolation: domain.ScopeViolationRollbackAndFail,
		TimeoutSec:       480,
		MaxTurns:         8,
		VerifyCommands:   batch.PostMergeVerify,
	}
	ticket := domain.PodTicket{
		ID:         domain.NewID("pod"),
		RoomID:     rm.ID,
		RunID:      it.RunID,
		StageID:    "batch_conflict_resolve",
		RoleID:     "merge_resolver",
		Mode:       domain.PodModeSingle,
		Workspace:  domain.AgyWorkspaceInherit,
		Model:      resolverModel,
		Prompt:     prompt,
		Guardrails: guard,
		Status:     domain.AttemptRunning,
	}
	res, execErr := e.podRunner.Execute(ctx, agy.PodExecRequest{
		RoomID:           rm.ID,
		RunID:            it.RunID,
		AttemptID:        domain.NewID("att"),
		PodTicket:        ticket,
		WorkDir:          rm.WorktreePath,
		Prompt:           prompt,
		Model:            resolverModel,
		EnableStdinSteer: true,
		BinaryPath:       e.cfg.AgyBinary,
		BrainDir:         e.cfg.AgyBrainDir,
		MCPURL:           e.mcpURL(),
		Timeout:          8 * time.Minute,
	})
	if execErr != nil || res.ExitCode != 0 {
		e.workspaceMgr.AbortWorktreeMerge(ctx, rm.WorktreePath)
		return fmt.Errorf("resolver pod exited %d: %s", res.ExitCode, firstNonEmpty(res.ErrorMessage, fmt.Sprint(execErr)))
	}
	// Verify no unmerged files remain
	if unmerged, _ := runGitCmd(ctx, rm.WorktreePath, "diff", "--name-only", "--diff-filter=U"); strings.TrimSpace(unmerged) != "" {
		e.workspaceMgr.AbortWorktreeMerge(ctx, rm.WorktreePath)
		return fmt.Errorf("unresolved conflict markers remain: %s", strings.TrimSpace(unmerged))
	}
	// Ensure merge commit was finalized
	if stOut, _ := runGitCmd(ctx, rm.WorktreePath, "status", "--porcelain"); strings.TrimSpace(stOut) != "" {
		_, _ = runGitCmd(ctx, rm.WorktreePath, "add", "-A")
		if _, cerr := runGitCmd(ctx, rm.WorktreePath, "commit", "--no-edit"); cerr != nil {
			e.workspaceMgr.AbortWorktreeMerge(ctx, rm.WorktreePath)
			return fmt.Errorf("commit resolved merge: %w", cerr)
		}
	}
	return nil
}
