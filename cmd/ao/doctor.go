package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/runtime"
	"agy-orchestrator/internal/store"
	"agy-orchestrator/internal/telemetry"
)

func runTask(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	pbID := fs.String("playbook", "controlled-feature-factory", "Playbook ID")
	title := fs.String("title", "", "Task title")
	repo := fs.String("repo", ".", "Repository path")
	prompt := fs.String("prompt", "", "Optional prompt override")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *title == "" {
		return fmt.Errorf("--title is required")
	}
	absRepo, _ := filepath.Abs(*repo)
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	byID, _, err := playbook.LoadCatalog(cfg.PlaybooksDir, absRepo)
	if err != nil {
		return err
	}
	tr := telemetry.NewTracer(telemetry.TracerOpts{Store: st, TracesDir: filepath.Join(cfg.DataDir, "traces")})
	eng := runtime.NewEngine(runtime.EngineOpts{Store: st, Config: cfg, Playbooks: byID, Tracer: tr})

	rm := domain.Room{
		PlaybookID:    *pbID,
		Title:         *title,
		WorkspaceMode: domain.WorkspaceGitWorktree,
		RepoPath:      absRepo,
	}
	if err := st.CreateRoom(context.Background(), &rm); err != nil {
		return err
	}
	r, err := eng.StartRun(context.Background(), rm.ID, domain.TriggerInitialDAG, *prompt)
	if err != nil {
		return err
	}
	fmt.Printf("Room: %s\nRun:  %s\nUI:   http://127.0.0.1:%d/?room=%s\n", rm.ID, r.ID, cfg.Port, rm.ID)
	for {
		cur, gerr := st.GetRun(context.Background(), r.ID)
		if gerr != nil {
			return gerr
		}
		if cur.Status != domain.RunRunning {
			fmt.Printf("Finished run status: %s (stage=%s)\n", cur.Status, cur.CurrentStageID)
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func runTrace(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("trace", flag.ContinueOnError)
	runID := fs.String("run", "", "Run ID (defaults to latest)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return fmt.Errorf("usage: ao trace <roomId> [--run runId]")
	}
	roomID := fs.Arg(0)
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	rid := *runID
	var r domain.Run
	if rid == "" {
		r, err = st.GetLatestRunByRoom(context.Background(), roomID)
		if err != nil {
			return err
		}
		rid = r.ID
	} else {
		r, err = st.GetRun(context.Background(), rid)
		if err != nil {
			return err
		}
	}
	rm, _ := st.GetRoom(context.Background(), roomID)
	spans, _ := st.ListTraceSpansByRun(context.Background(), rid)
	an := telemetry.AnalyzeRunTrace(r, rm.PlaybookID, spans)
	fmt.Printf("Run %s (%s) — WallTime=%dms, Speedup=%.2fx, Tokens=%d in / %d out, BypassedLLM=%d, GuardrailBlocks=%d\n",
		an.RunID, an.RunStatus, an.KPIs.WallTimeMs, an.KPIs.ParallelSpeedup, an.KPIs.TotalInputTokens, an.KPIs.TotalOutputTokens, an.KPIs.BypassedLLMCalls, an.KPIs.GuardrailBlockCount)
	return nil
}

func runAnalyze(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("analyze", flag.ContinueOnError)
	pbID := fs.String("playbook", "", "Playbook ID")
	limit := fs.Int("limit", 30, "Max recent runs to analyze")
	jsonOut := fs.Bool("json", false, "Emit JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*pbID) == "" && fs.NArg() > 0 {
		*pbID = fs.Arg(0)
	}
	if strings.TrimSpace(*pbID) == "" {
		return fmt.Errorf("usage: ao analyze --playbook <id> [--limit 30] [--json]")
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	rep, err := telemetry.BuildPlaybookEfficiencyReport(context.Background(), st, strings.TrimSpace(*pbID), *limit)
	if err != nil {
		return err
	}
	if *jsonOut {
		b, _ := json.MarshalIndent(rep, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Printf("Playbook Efficiency: %s\n", rep.PlaybookID)
	fmt.Printf("  Rooms / Runs:     %d rooms / %d runs (%d completed, %d failed, %.1f%% success)\n",
		rep.RoomsAnalyzed, rep.RunsAnalyzed, rep.CompletedRuns, rep.FailedRuns, rep.SuccessRate*100)
	fmt.Printf("  Tokens / Task:    %.2fk avg (median %.2fk, cache hit %.1f%%, waste %.1f%%)\n",
		rep.AvgTokensPerTaskK, rep.MedianTokensPerTask/1000.0, rep.AvgCacheHitRate*100, rep.WasteTokenPct)
	fmt.Printf("  Avg Wall Time:    %dms · Retries=%d · GuardrailBlocks=%d · BypassedLLM=%d\n",
		rep.AvgWallTimeMs, rep.TotalRetries, rep.TotalGuardrailBlocks, rep.TotalBypassedLLMCalls)
	if len(rep.ByRole) > 0 {
		fmt.Println("  By Role:")
		for _, r := range rep.ByRole {
			fmt.Printf("    - @%-18s exec=%-2d err=%-2d share=%5.1f%% avgTok=%-7d avgDur=%dms\n",
				r.RoleID, r.Executions, r.ErrorCount, r.TokenSharePct, r.AvgTotalTokens, r.AvgDurationMs)
		}
	}
	if len(rep.Recommendations) > 0 {
		fmt.Println("  Optimization Hints:")
		for _, h := range rep.Recommendations {
			fmt.Printf("    [%s] %s — %s\n", strings.ToUpper(h.Severity), h.Title, h.Suggestion)
		}
	}
	return nil
}

func runDoctor(_ []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	wd, _ := os.Getwd()
	_, list, _ := playbook.LoadCatalog(cfg.PlaybooksDir, wd)
	st, serr := store.Open(cfg.DBPath)
	dbOK := serr == nil
	if st != nil {
		_ = st.Close()
	}
	rep := cfg.BuildHealthReport(dbOK, len(list))
	fmt.Printf("Agy Orchestrator (`ao`) Doctor\n")
	fmt.Printf("  DB Writable:      %v (%s)\n", rep.DBWritable, cfg.DBPath)
	fmt.Printf("  Playbooks Loaded: %d\n", rep.PlaybooksLoaded)
	fmt.Printf("  System 1 Backend: %s\n", rep.System1Backend)
	fmt.Printf("  System 2 Backend: %s\n", rep.System2Backend)
	fmt.Printf("  Agy Ready:        %v (%s)\n", rep.Agy.Ready, rep.Agy.Reason)
	fmt.Printf("  ao-builder Agent: %v\n", rep.Agy.BuilderInstalled)
	fmt.Printf("  MCP Configured:   %v\n", rep.Agy.MCPConfigured)
	for _, tc := range rep.Tools {
		mark := "MISS"
		if tc.Available {
			mark = "OK  "
		}
		fmt.Printf("  [%s] %-10s %s (%s)\n", mark, tc.Name, tc.Path, tc.Note)
	}
	return nil
}
