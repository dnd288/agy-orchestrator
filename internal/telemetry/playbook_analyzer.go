package telemetry

import (
	"context"
	"fmt"
	"sort"

	"agy-orchestrator/internal/domain"
)

// PlaybookDataSource abstracts store queries needed to build a cross-run PlaybookEfficiencyReport.
type PlaybookDataSource interface {
	ListRooms(ctx context.Context, status, playbookID, parentRoomID string) ([]domain.Room, error)
	ListRuns(ctx context.Context, roomID string) ([]domain.Run, error)
	ListTraceSpansByRun(ctx context.Context, runID string) ([]domain.TraceSpan, error)
	ListGuardrailReports(ctx context.Context, roomID string) ([]domain.GuardrailReport, error)
	ListWatchCursorsByRun(ctx context.Context, runID string) ([]domain.WatchCursor, error)
	ListHITLResolutions(ctx context.Context, roomID string) ([]domain.HITLResolution, error)
}

// PlaybookRunInput bundles all persisted telemetry for one historical Run inside a Room.
type PlaybookRunInput struct {
	Room             domain.Room
	Run              domain.Run
	Spans            []domain.TraceSpan
	GuardrailReports []domain.GuardrailReport
	WatchCursors     []domain.WatchCursor
	HITLResolutions  []domain.HITLResolution
}

// BuildPlaybookEfficiencyReport loads historical runs for playbookID and synthesizes a cross-run scorecard.
func BuildPlaybookEfficiencyReport(ctx context.Context, src PlaybookDataSource, playbookID string, limit int) (domain.PlaybookEfficiencyReport, error) {
	if limit <= 0 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}

	rooms, err := src.ListRooms(ctx, "", playbookID, "")
	if err != nil {
		return domain.PlaybookEfficiencyReport{PlaybookID: playbookID}, err
	}
	sort.Slice(rooms, func(i, j int) bool {
		if rooms[i].CreatedAt != rooms[j].CreatedAt {
			return rooms[i].CreatedAt > rooms[j].CreatedAt
		}
		return rooms[i].ID > rooms[j].ID
	})
	if len(rooms) > limit {
		rooms = rooms[:limit]
	}

	var inputs []PlaybookRunInput
	for _, rm := range rooms {
		runs, rerr := src.ListRuns(ctx, rm.ID)
		if rerr != nil || len(runs) == 0 {
			continue
		}
		allGuardrails, _ := src.ListGuardrailReports(ctx, rm.ID)
		allResolutions, _ := src.ListHITLResolutions(ctx, rm.ID)

		for _, run := range runs {
			spans, _ := src.ListTraceSpansByRun(ctx, run.ID)
			watches, _ := src.ListWatchCursorsByRun(ctx, run.ID)
			inputs = append(inputs, PlaybookRunInput{
				Room:             rm,
				Run:              run,
				Spans:            spans,
				GuardrailReports: filterGuardrailsByRun(allGuardrails, run.ID),
				WatchCursors:     watches,
				HITLResolutions:  filterResolutionsByRun(allResolutions, run.ID),
			})
		}
	}

	sort.Slice(inputs, func(i, j int) bool {
		if inputs[i].Run.StartedAt != inputs[j].Run.StartedAt {
			return inputs[i].Run.StartedAt > inputs[j].Run.StartedAt
		}
		return inputs[i].Run.ID > inputs[j].Run.ID
	})
	if len(inputs) > limit {
		inputs = inputs[:limit]
	}

	return AnalyzePlaybookEfficiency(playbookID, inputs), nil
}

type roleAgg struct {
	models      map[string]bool
	executions  int
	errors      int
	durationMs  int64
	input       int64
	cached      int64
	output      int64
	wasteTokens int64
	wasteDurMs  int64
	cost        float64
}

// AnalyzePlaybookEfficiency computes HarnessMM-inspired token accounting and optimization hints across runs.
func AnalyzePlaybookEfficiency(playbookID string, inputs []PlaybookRunInput) domain.PlaybookEfficiencyReport {
	report := domain.PlaybookEfficiencyReport{
		PlaybookID:      playbookID,
		ByRole:          []domain.PlaybookRoleEfficiency{},
		RecentRuns:      []domain.PlaybookRunSummary{},
		Recommendations: []domain.PlaybookOptimizationHint{},
	}
	if len(inputs) == 0 {
		return report
	}

	sorted := append([]PlaybookRunInput(nil), inputs...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Run.StartedAt != sorted[j].Run.StartedAt {
			return sorted[i].Run.StartedAt > sorted[j].Run.StartedAt
		}
		return sorted[i].Run.ID > sorted[j].Run.ID
	})

	roomsSeen := make(map[string]bool)
	roleMap := make(map[string]*roleAgg)
	runTokenTotals := make([]int64, 0, len(sorted))
	var wallTimeSum int64
	var scopeFailures, verifyFailures, budgetFailures int

	for _, in := range sorted {
		roomsSeen[in.Room.ID] = true
		an := AnalyzeRunTrace(in.Run, playbookID, in.Spans)

		switch in.Run.Status {
		case domain.RunCompleted, domain.RoomApproved, domain.RoomMerged:
			report.CompletedRuns++
		case domain.RunFailed, domain.RunCancelled:
			report.FailedRuns++
		}

		var runWasteTokens int64
		var sys1ResSpans int
		for _, sp := range in.Spans {
			isWrapper := sp.SpanKind == domain.SpanKindRun || sp.SpanKind == domain.SpanKindStage
			if sp.SpanKind == domain.SpanKindSystem1HITLTriage {
				sys1ResSpans++
			}
			if sp.SpanKind == domain.SpanKindModelFallback {
				report.TotalModelFallbacks++
				continue
			}
			if sp.SpanKind == domain.SpanKindSoftSteer {
				report.TotalSoftSteers++
				continue
			}

			isFailedLeaf := (sp.Status == domain.SpanStatusError || sp.Status == domain.SpanStatusFallback) &&
				!isWrapper && sp.SpanKind != domain.SpanKindLeadTool && sp.SpanKind != domain.SpanKindHumanSteer && sp.SpanKind != domain.SpanKindSubagent
			if isFailedLeaf {
				runWasteTokens += sp.InputTokens + sp.OutputTokens
			}

			if sp.RoleID == "" || isWrapper || sp.SpanKind == domain.SpanKindLeadTool ||
				sp.SpanKind == domain.SpanKindHumanSteer || sp.SpanKind == domain.SpanKindSubagent ||
				sp.SpanKind == domain.SpanKindGuardrail {
				continue
			}

			ra := roleMap[sp.RoleID]
			if ra == nil {
				ra = &roleAgg{models: map[string]bool{}}
				roleMap[sp.RoleID] = ra
			}
			ra.executions++
			ra.durationMs += sp.DurationMs
			ra.input += sp.InputTokens
			ra.cached += sp.CachedInputTokens
			ra.output += sp.OutputTokens
			ra.cost += sp.CostUSD
			if sp.ModelName != "" {
				ra.models[sp.ModelName] = true
			}
			if sp.Status == domain.SpanStatusError || sp.Status == domain.SpanStatusFallback {
				ra.errors++
				ra.wasteTokens += sp.InputTokens + sp.OutputTokens
				ra.wasteDurMs += sp.DurationMs
			}
		}

		failedGuardReports := 0
		for _, gr := range in.GuardrailReports {
			if !gr.Passed {
				failedGuardReports++
				if !gr.ScopePassed {
					scopeFailures++
				}
				if !gr.VerifyPassed {
					verifyFailures++
				}
				if !gr.BudgetPassed {
					budgetFailures++
				}
			}
		}
		guardBlocks := max(an.KPIs.GuardrailBlockCount, failedGuardReports)

		extraWatchPolls := 0
		for _, wc := range in.WatchCursors {
			if wc.PollCount > 1 {
				extraWatchPolls += wc.PollCount - 1
			}
		}

		sys1AutoCount := 0
		for _, hr := range in.HITLResolutions {
			if hr.ResolvedBy == domain.HITLResolvedBySystem1Auto {
				sys1AutoCount++
			}
		}
		extraHITLBypasses := max(0, sys1AutoCount-sys1ResSpans)

		runBypassed := an.KPIs.BypassedLLMCalls + extraWatchPolls + extraHITLBypasses
		runTotalTokens := an.KPIs.TotalInputTokens + an.KPIs.TotalOutputTokens

		report.RunsAnalyzed++
		report.TotalInputTokens += an.KPIs.TotalInputTokens
		report.TotalCachedTokens += an.KPIs.TotalCachedInputTokens
		report.TotalOutputTokens += an.KPIs.TotalOutputTokens
		report.TotalWasteTokens += runWasteTokens
		report.TotalCostUSD += an.KPIs.TotalCostUSD
		report.TotalRetries += an.KPIs.RetryCount
		report.TotalGuardrailBlocks += guardBlocks
		report.TotalSystem0Gates += an.KPIs.System0GateCount + extraWatchPolls
		report.TotalSystem1Hops += an.KPIs.System1FastHops + extraHITLBypasses
		report.TotalBypassedLLMCalls += runBypassed
		wallTimeSum += an.KPIs.WallTimeMs
		runTokenTotals = append(runTokenTotals, runTotalTokens)

		report.RecentRuns = append(report.RecentRuns, domain.PlaybookRunSummary{
			RoomID:          in.Room.ID,
			RoomTitle:       in.Room.Title,
			RunID:           in.Run.ID,
			Status:          in.Run.Status,
			StartedAt:       in.Run.StartedAt,
			WallTimeMs:      an.KPIs.WallTimeMs,
			TotalTokens:     runTotalTokens,
			InputTokens:     an.KPIs.TotalInputTokens,
			CachedTokens:    an.KPIs.TotalCachedInputTokens,
			OutputTokens:    an.KPIs.TotalOutputTokens,
			CacheHitRate:    an.KPIs.CacheHitRate,
			WasteTokens:     runWasteTokens,
			Retries:         an.KPIs.RetryCount,
			GuardrailBlocks: guardBlocks,
			BypassedLLM:     runBypassed,
			CostUSD:         an.KPIs.TotalCostUSD,
		})
	}

	report.RoomsAnalyzed = len(roomsSeen)
	report.TotalCostUSD = round6(report.TotalCostUSD)

	finishedRuns := report.CompletedRuns + report.FailedRuns
	if finishedRuns > 0 {
		report.SuccessRate = round4(float64(report.CompletedRuns) / float64(finishedRuns))
	}
	totalTokens := report.TotalInputTokens + report.TotalOutputTokens
	if report.RunsAnalyzed > 0 {
		report.AvgTokensPerTask = round2(float64(totalTokens) / float64(report.RunsAnalyzed))
		report.AvgTokensPerTaskK = round2(report.AvgTokensPerTask / 1000.0)
		report.AvgCachedTokensPerTask = round2(float64(report.TotalCachedTokens) / float64(report.RunsAnalyzed))
		report.AvgWallTimeMs = wallTimeSum / int64(report.RunsAnalyzed)
		report.MedianTokensPerTask = medianInt64(runTokenTotals)
	}
	report.AvgCacheHitRate = computeCacheHitRate(report.TotalInputTokens, report.TotalCachedTokens)
	if totalTokens > 0 {
		report.WasteTokenPct = round2(float64(report.TotalWasteTokens) * 100.0 / float64(totalTokens))
	}

	for roleID, ra := range roleMap {
		roleTotal := ra.input + ra.output
		models := make([]string, 0, len(ra.models))
		for m := range ra.models {
			models = append(models, m)
		}
		sort.Strings(models)

		var sharePct float64
		if totalTokens > 0 {
			sharePct = round2(float64(roleTotal) * 100.0 / float64(totalTokens))
		}
		var retryRate float64
		if ra.executions > 0 {
			retryRate = round4(float64(ra.errors) / float64(ra.executions))
		}
		denom := int64(max(1, ra.executions))
		report.ByRole = append(report.ByRole, domain.PlaybookRoleEfficiency{
			RoleID:          roleID,
			Models:          models,
			Executions:      ra.executions,
			ErrorCount:      ra.errors,
			RetryRate:       retryRate,
			AvgDurationMs:   ra.durationMs / denom,
			TotalDurationMs: ra.durationMs,
			AvgInputTokens:  ra.input / denom,
			AvgCachedTokens: ra.cached / denom,
			AvgOutputTokens: ra.output / denom,
			AvgTotalTokens:  roleTotal / denom,
			TokenSharePct:   sharePct,
			WasteTokens:     ra.wasteTokens,
			WasteDurationMs: ra.wasteDurMs,
			TotalCostUSD:    round6(ra.cost),
		})
	}
	sort.Slice(report.ByRole, func(i, j int) bool {
		ti := report.ByRole[i].AvgTotalTokens * int64(report.ByRole[i].Executions)
		tj := report.ByRole[j].AvgTotalTokens * int64(report.ByRole[j].Executions)
		if ti != tj {
			return ti > tj
		}
		return report.ByRole[i].RoleID < report.ByRole[j].RoleID
	})

	report.Recommendations = buildPlaybookHints(report, scopeFailures, verifyFailures, budgetFailures)
	return report
}

func buildPlaybookHints(
	rep domain.PlaybookEfficiencyReport,
	scopeFailures, verifyFailures, budgetFailures int,
) []domain.PlaybookOptimizationHint {
	hints := make([]domain.PlaybookOptimizationHint, 0)

	for _, r := range rep.ByRole {
		if r.ErrorCount >= 2 || (r.Executions >= 3 && r.RetryRate >= 0.15) {
			hints = append(hints, domain.PlaybookOptimizationHint{
				Code:       "HIGH_RETRY_ROLE",
				Severity:   "high",
				RoleID:     r.RoleID,
				ImpactPct:  round2(r.RetryRate * 100),
				Title:      fmt.Sprintf("@%s retried/failed %d/%d times (%.1f%%)", r.RoleID, r.ErrorCount, r.Executions, r.RetryRate*100),
				Detail:     fmt.Sprintf("Failed attempts wasted %d tokens and %dms on @%s.", r.WasteTokens, r.WasteDurationMs, r.RoleID),
				Suggestion: "Clarify allowed_paths & SOUL deliverables, tighten acceptance criteria, or offload repetitive checks into ao_run_gate Guarded Chains.",
			})
		}
		if rep.RunsAnalyzed >= 3 && r.TokenSharePct >= 55.0 {
			hints = append(hints, domain.PlaybookOptimizationHint{
				Code:       "TOKEN_DOMINANT_ROLE",
				Severity:   "medium",
				RoleID:     r.RoleID,
				ImpactPct:  r.TokenSharePct,
				Title:      fmt.Sprintf("@%s consumes %.1f%% of playbook tokens", r.RoleID, r.TokenSharePct),
				Detail:     fmt.Sprintf("Averaging %d tokens/exec across %d executions (%v).", r.AvgTotalTokens, r.Executions, r.Models),
				Suggestion: "Consider Dual-Model Orchestrator with a Gemini Helium executor or split independent slices across parallel workers.",
			})
		}
		if rep.RunsAnalyzed >= 2 && rep.AvgWallTimeMs > 0 && r.TokenSharePct < 25.0 && float64(r.AvgDurationMs)/float64(rep.AvgWallTimeMs) >= 0.35 {
			shareDur := round2(float64(r.AvgDurationMs) * 100.0 / float64(rep.AvgWallTimeMs))
			hints = append(hints, domain.PlaybookOptimizationHint{
				Code:       "SLOW_VERIFIER",
				Severity:   "medium",
				RoleID:     r.RoleID,
				ImpactPct:  shareDur,
				Title:      fmt.Sprintf("@%s takes %.1f%% of avg wall time despite %.1f%% token share", r.RoleID, shareDur, r.TokenSharePct),
				Detail:     fmt.Sprintf("Average duration %dms out of %dms wall time; likely blocked on slow verification commands or tool round-trips.", r.AvgDurationMs, rep.AvgWallTimeMs),
				Suggestion: "Batch compile/test/smoke into one ao_run_gate Guarded Chain call so the Pod does not pay extra LLM turns per command.",
			})
		}
	}

	if rep.TotalGuardrailBlocks >= 2 {
		hints = append(hints, domain.PlaybookOptimizationHint{
			Code:       "GUARDRAIL_FRICTION",
			Severity:   "high",
			Title:      fmt.Sprintf("System 0 Guardrails blocked %d Pod step(s)", rep.TotalGuardrailBlocks),
			Detail:     fmt.Sprintf("Failure breakdown: scope=%d, verify=%d, budget=%d.", scopeFailures, verifyFailures, budgetFailures),
			Suggestion: "Align allowed_paths/protected_paths with real build targets or shift heavy setup work to a pre-stage command_gate.",
		})
	}
	if rep.TotalInputTokens >= 100_000 && rep.AvgCacheHitRate < 0.40 {
		hints = append(hints, domain.PlaybookOptimizationHint{
			Code:       "LOW_CACHE_HIT",
			Severity:   "medium",
			ImpactPct:  round2(rep.AvgCacheHitRate * 100),
			Title:      fmt.Sprintf("Low prompt cache hit rate (%.1f%%)", rep.AvgCacheHitRate*100),
			Detail:     "Frequent prompt mutations or uncached tool loops increase fresh input token consumption.",
			Suggestion: "Keep system SOUL & SHARED_CONTEXT prefix stable and run multi-step verification via deterministic System 0 Guarded Chains.",
		})
	}
	if rep.TotalModelFallbacks > 0 {
		hints = append(hints, domain.PlaybookOptimizationHint{
			Code:       "MODEL_FALLBACK_ACTIVE",
			Severity:   "info",
			Title:      fmt.Sprintf("System 0 circuit-breaker switched to fallback models %d time(s)", rep.TotalModelFallbacks),
			Detail:     "Quota/rate-limit errors were absorbed automatically via role.fallback_models without burning retries.",
			Suggestion: "If fallback triggers continuously, consider promoting the fallback model to primary until third-party quota resets.",
		})
	}
	if rep.TotalSoftSteers > 0 {
		hints = append(hints, domain.PlaybookOptimizationHint{
			Code:       "SOFT_BUDGET_STEER_ACTIVE",
			Severity:   "info",
			Title:      fmt.Sprintf("System 0 delivered %d live soft-budget steer(s)", rep.TotalSoftSteers),
			Detail:     "Pods received 80% timeout wrap-up or subagent ceiling warnings over live stdin before hitting hard kills.",
			Suggestion: "If soft steers fire on most runs for a role, tighten stage scope or raise timeout_sec slightly.",
		})
	}
	if rep.TotalBypassedLLMCalls > 0 {
		hints = append(hints, domain.PlaybookOptimizationHint{
			Code:       "HEALTHY_BYPASS_RATIO",
			Severity:   "info",
			Title:      fmt.Sprintf("System 0/1 bypassed %d LLM reasoning call(s)", rep.TotalBypassedLLMCalls),
			Detail:     fmt.Sprintf("Executed %d System 0 gates/guards and %d fast System 1 decisions without waking frontier models.", rep.TotalSystem0Gates, rep.TotalSystem1Hops),
			Suggestion: "Continue moving deterministic preconditions and build/test checks into Guarded Chains and 0-token watch stages.",
		})
	}

	return hints
}

func filterGuardrailsByRun(list []domain.GuardrailReport, runID string) []domain.GuardrailReport {
	out := make([]domain.GuardrailReport, 0, len(list))
	for _, g := range list {
		if g.RunID == "" || g.RunID == runID {
			out = append(out, g)
		}
	}
	return out
}

func filterResolutionsByRun(list []domain.HITLResolution, runID string) []domain.HITLResolution {
	out := make([]domain.HITLResolution, 0, len(list))
	for _, r := range list {
		if r.RunID == "" || r.RunID == runID {
			out = append(out, r)
		}
	}
	return out
}

func medianInt64(vals []int64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]int64(nil), vals...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return float64(cp[mid])
	}
	return round2(float64(cp[mid-1]+cp[mid]) / 2.0)
}
