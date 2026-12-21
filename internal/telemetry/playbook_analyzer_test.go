package telemetry

import (
	"testing"

	"agy-orchestrator/internal/domain"
)

func TestAnalyzeRunTraceCacheRateAndBypassCount(t *testing.T) {
	run := domain.Run{ID: "run_1", RoomID: "rm_1", Status: domain.RunCompleted}
	spans := []domain.TraceSpan{
		{
			ID:                "sp_pod",
			SpanKind:          domain.SpanKindPod,
			RoleID:            "builder",
			Status:            domain.SpanStatusOK,
			InputTokens:       200000,
			CachedInputTokens: 600000,
			OutputTokens:      20000,
			DurationMs:        12000,
		},
		{
			ID:         "sp_chain",
			SpanKind:   domain.SpanKindSystem0Gate,
			Status:     domain.SpanStatusOK,
			DurationMs: 250,
			Attributes: map[string]any{"mode": "guarded_chain", "bypassedLlmCalls": 3},
		},
		{
			ID:       "sp_guard",
			SpanKind: domain.SpanKindGuardrail,
			Status:   domain.SpanStatusOK,
		},
		{
			ID:       "sp_s1",
			SpanKind: domain.SpanKindSystem1HITLTriage,
			Status:   domain.SpanStatusOK,
		},
		{
			ID:       "sp_cm",
			SpanKind: domain.SpanKindSystem0CodeMode,
			Status:   domain.SpanStatusOK,
			Attributes: map[string]any{
				"scope":            "pod",
				"hostCalls":        4,
				"bypassedLlmCalls": 3,
			},
		},
	}

	an := AnalyzeRunTrace(run, "demo-pb", spans)
	if an.KPIs.TotalTokens != 220000 {
		t.Fatalf("expected totalTokens=220000, got %d", an.KPIs.TotalTokens)
	}
	if an.KPIs.CacheHitRate != 0.75 {
		t.Fatalf("expected cacheHitRate=0.75 (600k / (200k+600k)), got %.4f", an.KPIs.CacheHitRate)
	}
	// 1 + 3 (guarded chain) + 1 (guardrail) + 1 (system1 triage) + 3 (codemode) = 9
	if an.KPIs.BypassedLLMCalls != 9 {
		t.Fatalf("expected bypassedLlmCalls=9, got %d", an.KPIs.BypassedLLMCalls)
	}
	if an.KPIs.ToolCallsCount != 1 {
		t.Fatalf("expected toolCallsCount=1, got %d", an.KPIs.ToolCallsCount)
	}
}

func TestAnalyzePlaybookEfficiencyCrossRunAndHints(t *testing.T) {
	inputs := []PlaybookRunInput{
		{
			Room: domain.Room{ID: "rm_1", Title: "task-1"},
			Run:  domain.Run{ID: "run_1", RoomID: "rm_1", Status: domain.RunCompleted, StartedAt: "2026-12-20T01:00:00Z"},
			Spans: []domain.TraceSpan{
				{ID: "r1", SpanKind: domain.SpanKindRun, DurationMs: 10000},
				{ID: "p1", SpanKind: domain.SpanKindPod, RoleID: "builder", ModelName: "neon", Status: domain.SpanStatusOK, InputTokens: 60000, CachedInputTokens: 10000, OutputTokens: 10000, DurationMs: 5000},
				{ID: "p2", SpanKind: domain.SpanKindPod, RoleID: "verifier", ModelName: "sonnet", Status: domain.SpanStatusOK, InputTokens: 10000, CachedInputTokens: 5000, OutputTokens: 5000, DurationMs: 4500},
				{ID: "g1", SpanKind: domain.SpanKindSystem0Gate, Status: domain.SpanStatusOK, Attributes: map[string]any{"bypassedLlmCalls": 2}},
				{ID: "cm1", SpanKind: domain.SpanKindSystem0CodeMode, Status: domain.SpanStatusOK, Attributes: map[string]any{"hostCalls": 3, "bypassedLlmCalls": 2}},
			},
			WatchCursors: []domain.WatchCursor{{StageID: "wait_ci", PollCount: 5}},
		},
		{
			Room: domain.Room{ID: "rm_2", Title: "task-2"},
			Run:  domain.Run{ID: "run_2", RoomID: "rm_2", Status: domain.RunFailed, StartedAt: "2026-12-20T02:00:00Z"},
			Spans: []domain.TraceSpan{
				{ID: "r2", SpanKind: domain.SpanKindRun, DurationMs: 12000},
				{ID: "p3", SpanKind: domain.SpanKindPod, RoleID: "builder", ModelName: "neon", Status: domain.SpanStatusError, InputTokens: 80000, CachedInputTokens: 0, OutputTokens: 10000, DurationMs: 6000},
				{ID: "p4", SpanKind: domain.SpanKindPod, RoleID: "verifier", ModelName: "sonnet", Status: domain.SpanStatusOK, InputTokens: 10000, CachedInputTokens: 5000, OutputTokens: 5000, DurationMs: 5000},
			},
			GuardrailReports: []domain.GuardrailReport{
				{RunID: "run_2", Passed: false, ScopePassed: false, VerifyPassed: true, BudgetPassed: true},
				{RunID: "run_2", Passed: false, ScopePassed: true, VerifyPassed: false, BudgetPassed: true},
			},
		},
		{
			Room: domain.Room{ID: "rm_3", Title: "task-3"},
			Run:  domain.Run{ID: "run_3", RoomID: "rm_3", Status: domain.RunCompleted, StartedAt: "2026-12-20T03:00:00Z"},
			Spans: []domain.TraceSpan{
				{ID: "r3", SpanKind: domain.SpanKindRun, DurationMs: 10000},
				{ID: "p5", SpanKind: domain.SpanKindPod, RoleID: "builder", ModelName: "neon", Status: domain.SpanStatusError, InputTokens: 70000, CachedInputTokens: 10000, OutputTokens: 5000, DurationMs: 4000},
				{ID: "p6", SpanKind: domain.SpanKindPod, RoleID: "builder", ModelName: "neon", Status: domain.SpanStatusOK, InputTokens: 60000, CachedInputTokens: 20000, OutputTokens: 5000, DurationMs: 4000},
				{ID: "p7", SpanKind: domain.SpanKindPod, RoleID: "verifier", ModelName: "sonnet", Status: domain.SpanStatusOK, InputTokens: 10000, CachedInputTokens: 5000, OutputTokens: 5000, DurationMs: 4500},
			},
		},
	}

	rep := AnalyzePlaybookEfficiency("tdah-openspec-tuning", inputs)
	if rep.RoomsAnalyzed != 3 || rep.RunsAnalyzed != 3 || rep.CompletedRuns != 2 || rep.FailedRuns != 1 {
		t.Fatalf("unexpected run totals: %+v", rep)
	}
	if rep.TotalWasteTokens != 165000 { // p3 (80k+10k) + p5 (70k+5k)
		t.Fatalf("expected totalWasteTokens=165000, got %d", rep.TotalWasteTokens)
	}
	if rep.TotalGuardrailBlocks != 2 {
		t.Fatalf("expected totalGuardrailBlocks=2, got %d", rep.TotalGuardrailBlocks)
	}
	// g1 bypassed 1+2=3 + 4 extra watch polls + 2 codemode = 9
	if rep.TotalBypassedLLMCalls != 9 {
		t.Fatalf("expected totalBypassedLlmCalls=9, got %d", rep.TotalBypassedLLMCalls)
	}
	if len(rep.ByRole) != 2 || rep.ByRole[0].RoleID != "builder" {
		t.Fatalf("expected builder dominant role first, got %+v", rep.ByRole)
	}
	codes := map[string]bool{}
	for _, h := range rep.Recommendations {
		codes[h.Code] = true
	}
	for _, wantCode := range []string{"HIGH_RETRY_ROLE", "TOKEN_DOMINANT_ROLE", "SLOW_VERIFIER", "GUARDRAIL_FRICTION", "LOW_CACHE_HIT", "HEALTHY_BYPASS_RATIO"} {
		if !codes[wantCode] {
			t.Fatalf("expected optimization hint %s in %+v", wantCode, rep.Recommendations)
		}
	}
}

func TestAnalyzePlaybookResilienceSpansFallbackAndSoftSteer(t *testing.T) {
	inputs := []PlaybookRunInput{
		{
			Room: domain.Room{ID: "rm_fb", Title: "fb-task"},
			Run:  domain.Run{ID: "run_fb", RoomID: "rm_fb", Status: domain.RunCompleted, StartedAt: "2026-12-21T10:00:00Z"},
			Spans: []domain.TraceSpan{
				{ID: "s1", SpanKind: domain.SpanKindModelFallback, RoleID: "reviewer", ModelName: "gemini-4-carbon-medium", Status: domain.SpanStatusFallback},
				{ID: "s2", SpanKind: domain.SpanKindSoftSteer, RoleID: "builder", ModelName: "gemini-pro-orchestrator-neon", Status: domain.SpanStatusOK},
				{ID: "s3", SpanKind: domain.SpanKindPod, RoleID: "reviewer", ModelName: "gemini-4-carbon-medium", Status: domain.SpanStatusOK, InputTokens: 10000, OutputTokens: 1000, DurationMs: 2000},
			},
		},
	}
	rep := AnalyzePlaybookEfficiency("tdah-openspec-tuning", inputs)
	if rep.TotalModelFallbacks != 1 || rep.TotalSoftSteers != 1 {
		t.Fatalf("expected fallbacks=1 softSteers=1, got %+v", rep)
	}
	if rep.TotalWasteTokens != 0 || rep.TotalRetries != 0 {
		t.Fatalf("expected resilience System 0 spans not to inflate waste/retries, got waste=%d retries=%d", rep.TotalWasteTokens, rep.TotalRetries)
	}
	codes := map[string]bool{}
	for _, h := range rep.Recommendations {
		codes[h.Code] = true
	}
	if !codes["MODEL_FALLBACK_ACTIVE"] || !codes["SOFT_BUDGET_STEER_ACTIVE"] {
		t.Fatalf("expected MODEL_FALLBACK_ACTIVE and SOFT_BUDGET_STEER_ACTIVE hints, got %+v", rep.Recommendations)
	}
}
