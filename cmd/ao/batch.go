package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/runtime"
)

func runBatch(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub := args[0]
		rest := args[1:]
		switch sub {
		case "list":
			return runBatchList(cfg, rest)
		case "status":
			return runBatchStatus(cfg, rest)
		case "cancel":
			return runBatchAction(cfg, rest, "cancel")
		case "resume":
			return runBatchAction(cfg, rest, "resume")
		default:
			return fmt.Errorf("unknown batch subcommand %q (expected list|status|cancel|resume or flags)", sub)
		}
	}

	fs := flag.NewFlagSet("batch", flag.ContinueOnError)
	queueFile := fs.String("queue", "", "Path to queue JSON (e.g. openspec/tuning-queue.json)")
	pbID := fs.String("playbook", "", "Playbook ID")
	repo := fs.String("repo", ".", "Repository path")
	title := fs.String("title", "", "Batch title")
	baseBranch := fs.String("base", "", "Base branch for auto-merge (defaults to repo HEAD branch)")
	concurrency := fs.Int("concurrency", 2, "Max concurrent parallel rooms (1..8)")
	itemsCSV := fs.String("items", "", "Comma-separated item keys/change_ids to include")
	batchFilter := fs.String("batch-filter", "", "Filter queue items by batch field")
	limit := fs.Int("limit", 0, "Optional max pending items to include")
	includeDone := fs.Bool("include-done", false, "Include already-done queue items")
	autoMerge := fs.Bool("auto-merge", true, "Auto-merge succeeded git_worktree rooms into baseBranch")
	avoidOverlap := fs.Bool("avoid-overlap", true, "Avoid running items with overlapping expected_paths concurrently")
	ignoreOverlapCSV := fs.String("ignore-overlap", "", "Comma-separated path prefixes ignored during overlap detection")
	mergeTemplate := fs.String("merge-template", "", "Commit message template for auto-merge (supports {{item.change_id}}, {{item.github_issue}})")
	postVerifyCSV := fs.String("post-merge-verify", "", "Semicolon-separated commands to run after each auto-merge (rolls back on failure)")
	onConflict := fs.String("on-conflict", "", "Merge conflict policy: pause_item | skip_merge | resolve_pod (defaults to playbook batch policy or pause_item)")
	dryRun := fs.Bool("dry-run", false, "Compute and print topological waves without starting rooms")
	wait := fs.Bool("wait", false, "Poll batch status until completion")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	baseURL := fs.String("url", fmt.Sprintf("http://127.0.0.1:%d", cfg.Port), "ao serve base URL")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if strings.TrimSpace(*queueFile) == "" {
		return fmt.Errorf("--queue is required (or use subcommands: ao batch list|status|cancel|resume)")
	}
	if strings.TrimSpace(*pbID) == "" {
		return fmt.Errorf("--playbook is required")
	}
	absRepo, _ := filepath.Abs(*repo)
	absQueue := strings.TrimSpace(*queueFile)
	if !filepath.IsAbs(absQueue) {
		absQueue = filepath.Join(absRepo, absQueue)
	}
	var onlyItems []string
	for _, part := range strings.Split(*itemsCSV, ",") {
		if tr := strings.TrimSpace(part); tr != "" {
			onlyItems = append(onlyItems, tr)
		}
	}

	var ignoreOverlap []string
	for _, part := range strings.Split(*ignoreOverlapCSV, ",") {
		if tr := strings.TrimSpace(part); tr != "" {
			ignoreOverlap = append(ignoreOverlap, tr)
		}
	}
	var postVerify []string
	for _, part := range strings.Split(*postVerifyCSV, ";") {
		if tr := strings.TrimSpace(part); tr != "" {
			postVerify = append(postVerify, tr)
		}
	}

	req := runtime.BatchStartRequest{
		PlaybookID:          strings.TrimSpace(*pbID),
		Title:               strings.TrimSpace(*title),
		RepoPath:            absRepo,
		BaseBranch:          strings.TrimSpace(*baseBranch),
		QueueFile:           absQueue,
		OnlyItems:           onlyItems,
		BatchFilter:         strings.TrimSpace(*batchFilter),
		Limit:               *limit,
		IncludeDone:         *includeDone,
		MaxConcurrency:      *concurrency,
		AutoMerge:           autoMerge,
		AvoidPathOverlap:    avoidOverlap,
		IgnoredOverlapPaths: ignoreOverlap,
		MergeCommitTemplate: strings.TrimSpace(*mergeTemplate),
		PostMergeVerify:     postVerify,
		OnMergeConflict:     strings.TrimSpace(*onConflict),
		DryRun:              *dryRun,
	}

	if *dryRun {
		byID, _, err := playbook.LoadCatalog(cfg.PlaybooksDir, absRepo)
		if err != nil {
			return err
		}
		eng := runtime.NewEngine(runtime.EngineOpts{Config: cfg, Playbooks: byID})
		detail, err := eng.StartBatch(context.Background(), req)
		if err != nil {
			return err
		}
		if *asJSON {
			b, _ := json.MarshalIndent(detail, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		printBatchDetail(detail, strings.TrimRight(*baseURL, "/"))
		return nil
	}

	body, _ := json.Marshal(req)
	detail, err := doBatchHTTP(http.MethodPost, strings.TrimRight(*baseURL, "/")+"/api/batches", body)
	if err != nil {
		return err
	}
	if !*wait {
		if *asJSON {
			b, _ := json.MarshalIndent(detail, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		printBatchDetail(detail, strings.TrimRight(*baseURL, "/"))
		return nil
	}

	fmt.Printf("Batch %s started (%d waves, %d items, concurrency=%d)\n", detail.Batch.ID, detail.Batch.TotalWaves, detail.Batch.TotalItems, detail.Batch.MaxConcurrency)
	if detail.Batch.ParentRoomID != "" {
		fmt.Printf("UI: %s/?room=%s\n", strings.TrimRight(*baseURL, "/"), detail.Batch.ParentRoomID)
	}
	for {
		cur, err := doBatchHTTP(http.MethodGet, strings.TrimRight(*baseURL, "/")+"/api/batches/"+detail.Batch.ID, nil)
		if err != nil {
			return err
		}
		switch cur.Batch.Status {
		case domain.BatchCompleted, domain.BatchPartialFailed, domain.BatchFailed, domain.BatchCancelled:
			if *asJSON {
				b, _ := json.MarshalIndent(cur, "", "  ")
				fmt.Println(string(b))
				return nil
			}
			printBatchDetail(cur, strings.TrimRight(*baseURL, "/"))
			return nil
		}
		time.Sleep(2 * time.Second)
	}
}

func runBatchList(cfg *config.Config, args []string) error {
	fs := flag.NewFlagSet("batch list", flag.ContinueOnError)
	status := fs.String("status", "", "Optional status filter")
	limit := fs.Int("limit", 20, "Max batches")
	baseURL := fs.String("url", fmt.Sprintf("http://127.0.0.1:%d", cfg.Port), "ao serve base URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	u := fmt.Sprintf("%s/api/batches?limit=%d", strings.TrimRight(*baseURL, "/"), *limit)
	if *status != "" {
		u += "&status=" + *status
	}
	resp, err := http.Get(u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out struct {
		Batches []domain.BatchRun `json:"batches"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return err
	}
	for _, b := range out.Batches {
		fmt.Printf("%s  %-14s  wave %d/%d  items %d/%d (fail=%d)  conc=%d  %s\n", b.ID, b.Status, b.CurrentWave, b.TotalWaves, b.CompletedItems, b.TotalItems, b.FailedItems, b.MaxConcurrency, b.Title)
	}
	return nil
}

func runBatchStatus(cfg *config.Config, args []string) error {
	fs := flag.NewFlagSet("batch status", flag.ContinueOnError)
	baseURL := fs.String("url", fmt.Sprintf("http://127.0.0.1:%d", cfg.Port), "ao serve base URL")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return fmt.Errorf("usage: ao batch status <batchId>")
	}
	detail, err := doBatchHTTP(http.MethodGet, strings.TrimRight(*baseURL, "/")+"/api/batches/"+fs.Arg(0), nil)
	if err != nil {
		return err
	}
	if *asJSON {
		b, _ := json.MarshalIndent(detail, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	printBatchDetail(detail, strings.TrimRight(*baseURL, "/"))
	return nil
}

func runBatchAction(cfg *config.Config, args []string, action string) error {
	fs := flag.NewFlagSet("batch "+action, flag.ContinueOnError)
	baseURL := fs.String("url", fmt.Sprintf("http://127.0.0.1:%d", cfg.Port), "ao serve base URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return fmt.Errorf("usage: ao batch %s <batchId>", action)
	}
	detail, err := doBatchHTTP(http.MethodPost, strings.TrimRight(*baseURL, "/")+"/api/batches/"+fs.Arg(0)+"/"+action, nil)
	if err != nil {
		return err
	}
	printBatchDetail(detail, strings.TrimRight(*baseURL, "/"))
	return nil
}

func doBatchHTTP(method, url string, body []byte) (domain.BatchDetail, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		return domain.BatchDetail{}, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return domain.BatchDetail{}, fmt.Errorf("connect to ao serve (%s): %w", url, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return domain.BatchDetail{}, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var detail domain.BatchDetail
	if err := json.Unmarshal(raw, &detail); err != nil {
		return domain.BatchDetail{}, fmt.Errorf("decode batch response: %w", err)
	}
	return detail, nil
}

func printBatchDetail(d domain.BatchDetail, baseURL string) {
	b := d.Batch
	fmt.Printf("Batch: %s (%s)\n", b.Title, b.Status)
	if b.ID != "" {
		fmt.Printf("  ID: %s | ParentRoom: %s/?room=%s\n", b.ID, baseURL, b.ParentRoomID)
	}
	fmt.Printf("  Playbook: %s | Base: %s | Concurrency: %d | AutoMerge: %v | AvoidOverlap: %v\n",
		b.PlaybookID, b.BaseBranch, b.MaxConcurrency, b.AutoMerge, b.AvoidPathOverlap)
	fmt.Printf("  Waves: %d/%d | Items: %d | PreSatisfied: %d\n", b.CurrentWave, b.TotalWaves, b.TotalItems, len(b.PreSatisfied))
	for _, wave := range d.Waves {
		if len(wave) == 0 {
			continue
		}
		fmt.Printf("\nWave %d (%d item(s)):\n", wave[0].WaveIndex, len(wave))
		for _, it := range wave {
			extra := ""
			if it.RoomID != "" {
				extra += " room=" + it.RoomID
			}
			if it.MergeSHA != "" {
				shortSHA := it.MergeSHA
				if len(shortSHA) > 8 {
					shortSHA = shortSHA[:8]
				}
				extra += " sha=" + shortSHA
			}
			if len(it.DependsOn) > 0 {
				extra += " deps=[" + strings.Join(it.DependsOn, ",") + "]"
			}
			if it.ErrorMessage != "" {
				extra += " err=" + it.ErrorMessage
			}
			fmt.Printf("  - %-10s %-14s %s%s\n", it.ItemKey, it.Status, it.Title, extra)
		}
	}
}
