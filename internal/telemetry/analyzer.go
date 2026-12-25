package telemetry

import (
	"fmt"
	"math"
	"sort"
	"time"

	"agy-orchestrator/internal/domain"
)

func AnalyzeRunTrace(run domain.Run, playbookID string, spans []domain.TraceSpan) domain.TraceAnalysis {
	analysis := domain.TraceAnalysis{
		RunID:       run.ID,
		RoomID:      run.RoomID,
		PlaybookID:  playbookID,
		RunStatus:   run.Status,
		Bottlenecks: []domain.TraceBottleneck{},
		ByKind:      []domain.TraceBreakdownRow{},
		ByRole:      []domain.TraceBreakdownRow{},
	}

	var kpis domain.TraceKPIs
	kpis.SpanCount = len(spans)

	var minStart, maxEnd time.Time
	var ttftSum, ttftCount int64
	var retrySpanIDs, guardrailSpanIDs, sys01SpanIDs, leafWorkIDs []string
	var leafWorkSpans []domain.TraceSpan

	byKindMap := map[string]*domain.TraceBreakdownRow{}
	byRoleMap := map[string]*domain.TraceBreakdownRow{}

	for _, sp := range spans {
		if st, err := time.Parse(time.RFC3339Nano, sp.StartedAt); err == nil {
			if minStart.IsZero() || st.Before(minStart) {
				minStart = st
			}
		}
		if et, err := time.Parse(time.RFC3339Nano, sp.EndedAt); err == nil {
			if maxEnd.IsZero() || et.After(maxEnd) {
				maxEnd = et
			}
		}

		isWrapper := sp.SpanKind == domain.SpanKindRun || sp.SpanKind == domain.SpanKindStage
		if !isWrapper && sp.SpanKind != domain.SpanKindLeadTool && sp.SpanKind != domain.SpanKindHumanSteer && sp.SpanKind != domain.SpanKindSubagent {
			kpis.TotalInputTokens += sp.InputTokens
			kpis.TotalCachedInputTokens += sp.CachedInputTokens
			kpis.TotalOutputTokens += sp.OutputTokens
			kpis.TotalReasoningTokens += sp.ReasoningTokens
			kpis.TotalCostUSD += sp.CostUSD
		}

		if sp.SpanKind == domain.SpanKindPod || sp.SpanKind == domain.SpanKindAttempt ||
			sp.SpanKind == domain.SpanKindSystem0Gate || sp.SpanKind == domain.SpanKindSystem0Watch ||
			sp.SpanKind == domain.SpanKindSystem1Router || sp.SpanKind == domain.SpanKindSystem1HITLTriage ||
			sp.SpanKind == domain.SpanKindPMCurate || sp.SpanKind == domain.SpanKindGuardrail {
			kpis.SumSpanDurationMs += sp.DurationMs
			leafWorkSpans = append(leafWorkSpans, sp)
			leafWorkIDs = append(leafWorkIDs, sp.ID)
		}

		if sp.TTFTMs > 0 {
			ttftSum += sp.TTFTMs
			ttftCount++
			if sp.TTFTMs > kpis.MaxTTFTMs {
				kpis.MaxTTFTMs = sp.TTFTMs
			}
		}

		switch sp.SpanKind {
		case domain.SpanKindSystem0Gate:
			kpis.System0GateCount++
			kpis.BypassedLLMCalls += 1 + attrInt(sp.Attributes, "bypassedLlmCalls")
			sys01SpanIDs = append(sys01SpanIDs, sp.ID)
		case domain.SpanKindSystem0CodeMode:
			kpis.ToolCallsCount++
			if b := attrInt(sp.Attributes, "bypassedLlmCalls"); b > 0 {
				kpis.BypassedLLMCalls += b
				sys01SpanIDs = append(sys01SpanIDs, sp.ID)
			}
		case domain.SpanKindSystem0Watch:
			kpis.System0GateCount++
			kpis.BypassedLLMCalls++
			sys01SpanIDs = append(sys01SpanIDs, sp.ID)
		case domain.SpanKindSystem1Router, domain.SpanKindSystem1HITLTriage:
			kpis.System1FastHops++
			kpis.BypassedLLMCalls++
			sys01SpanIDs = append(sys01SpanIDs, sp.ID)
		case domain.SpanKindLeadRound:
			kpis.LeadRoundsCount++
		case domain.SpanKindLeadTool:
			kpis.ToolCallsCount++
		case domain.SpanKindGuardrail:
			kpis.System0GateCount++
			kpis.BypassedLLMCalls++
			if sp.Status == domain.SpanStatusError {
				kpis.GuardrailBlockCount++
				guardrailSpanIDs = append(guardrailSpanIDs, sp.ID)
			}
		case domain.SpanKindSoftSteer:
			kpis.System0GateCount++
			kpis.BypassedLLMCalls++
		case domain.SpanKindModelFallback:
			kpis.System0GateCount++
			kpis.FallbackCount++
		case domain.SpanKindHook:
			kpis.System0GateCount++
			kpis.BypassedLLMCalls++
			if sp.Status == domain.SpanStatusError {
				kpis.GuardrailBlockCount++
				guardrailSpanIDs = append(guardrailSpanIDs, sp.ID)
			}
		}

		if sp.SpanKind == domain.SpanKindModelFallback || sp.SpanKind == domain.SpanKindSoftSteer || (sp.SpanKind == domain.SpanKindHook && sp.Status != domain.SpanStatusError) {
			// System 0 resilience actions are tracked separately and should not inflate LLM error/retry waste counts.
		} else {
			if sp.Status == domain.SpanStatusError || sp.Status == domain.SpanStatusFallback {
				kpis.ErrorSpanCount++
			}
			if sp.Status == domain.SpanStatusFallback {
				kpis.FallbackCount++
				kpis.RetryCount++
				kpis.WasteDurationMs += sp.DurationMs
				kpis.WasteCostUSD += sp.CostUSD
				retrySpanIDs = append(retrySpanIDs, sp.ID)
			} else if sp.Status == domain.SpanStatusError && (sp.SpanKind == domain.SpanKindAttempt || sp.SpanKind == domain.SpanKindPod) {
				kpis.RetryCount++
				kpis.WasteDurationMs += sp.DurationMs
				kpis.WasteCostUSD += sp.CostUSD
				retrySpanIDs = append(retrySpanIDs, sp.ID)
			}
		}

		kr := byKindMap[sp.SpanKind]
		if kr == nil {
			kr = &domain.TraceBreakdownRow{Key: sp.SpanKind}
			byKindMap[sp.SpanKind] = kr
		}
		kr.Count++
		kr.DurationMs += sp.DurationMs
		kr.InputTokens += sp.InputTokens
		kr.CachedInputTokens += sp.CachedInputTokens
		kr.OutputTokens += sp.OutputTokens
		kr.CostUSD += sp.CostUSD
		if sp.Status == domain.SpanStatusError || sp.Status == domain.SpanStatusFallback {
			kr.ErrorCount++
		}

		if sp.RoleID != "" && !isWrapper {
			rr := byRoleMap[sp.RoleID]
			if rr == nil {
				rr = &domain.TraceBreakdownRow{Key: sp.RoleID}
				byRoleMap[sp.RoleID] = rr
			}
			rr.Count++
			rr.DurationMs += sp.DurationMs
			rr.InputTokens += sp.InputTokens
			rr.CachedInputTokens += sp.CachedInputTokens
			rr.OutputTokens += sp.OutputTokens
			rr.CostUSD += sp.CostUSD
			if sp.Status == domain.SpanStatusError || sp.Status == domain.SpanStatusFallback {
				rr.ErrorCount++
			}
		}
	}

	_ = leafWorkIDs

	for _, sp := range spans {
		if sp.SpanKind == domain.SpanKindRun && sp.DurationMs > kpis.WallTimeMs {
			kpis.WallTimeMs = sp.DurationMs
		}
	}
	if kpis.WallTimeMs == 0 && !minStart.IsZero() && maxEnd.After(minStart) {
		kpis.WallTimeMs = maxEnd.Sub(minStart).Milliseconds()
	}
	if kpis.WallTimeMs == 0 {
		kpis.WallTimeMs = kpis.SumSpanDurationMs
	}
	if kpis.WallTimeMs > 0 && kpis.SumSpanDurationMs > 0 {
		kpis.ParallelSpeedup = round2(float64(kpis.SumSpanDurationMs) / float64(kpis.WallTimeMs))
	}
	if ttftCount > 0 {
		kpis.AvgTTFTMs = round2(float64(ttftSum) / float64(ttftCount))
	}
	kpis.TotalTokens = kpis.TotalInputTokens + kpis.TotalOutputTokens
	kpis.CacheHitRate = computeCacheHitRate(kpis.TotalInputTokens, kpis.TotalCachedInputTokens)
	kpis.TotalCostUSD = round6(kpis.TotalCostUSD)
	kpis.WasteCostUSD = round6(kpis.WasteCostUSD)
	analysis.KPIs = kpis

	for _, r := range byKindMap {
		r.CostUSD = round6(r.CostUSD)
		analysis.ByKind = append(analysis.ByKind, *r)
	}
	sort.Slice(analysis.ByKind, func(i, j int) bool { return analysis.ByKind[i].DurationMs > analysis.ByKind[j].DurationMs })
	for _, r := range byRoleMap {
		r.CostUSD = round6(r.CostUSD)
		analysis.ByRole = append(analysis.ByRole, *r)
	}
	sort.Slice(analysis.ByRole, func(i, j int) bool { return analysis.ByRole[i].DurationMs > analysis.ByRole[j].DurationMs })

	if kpis.GuardrailBlockCount > 0 {
		analysis.Bottlenecks = append(analysis.Bottlenecks, domain.TraceBottleneck{
			Code:       "GUARDRAIL_BLOCK",
			Severity:   "high",
			Title:      fmt.Sprintf("4-Layer Guardrails blocked %d Pod step(s)", kpis.GuardrailBlockCount),
			Detail:     "Scope violation, budget cap, or Zero-Trust Verify command failed after Pod execution.",
			Suggestion: "Inspect Guardrail Cards and tighten allowed_paths or verify_commands in .ao/playbook.yaml via ao-builder.",
			SpanIDs:    guardrailSpanIDs,
		})
	}
	if kpis.RetryCount > 0 {
		analysis.Bottlenecks = append(analysis.Bottlenecks, domain.TraceBottleneck{
			Code:       "POD_RETRY_WASTE",
			Severity:   "medium",
			Title:      fmt.Sprintf("Pod retry waste (%d retries, %dms)", kpis.RetryCount, kpis.WasteDurationMs),
			Detail:     fmt.Sprintf("Failed Pod execution attempts cost %dms.", kpis.WasteDurationMs),
			Suggestion: "Tighten Role SOUL clarity, split workflow fan-out tasks, or strengthen intake acceptance criteria.",
			SpanIDs:    retrySpanIDs,
			ImpactMs:   kpis.WasteDurationMs,
		})
	}
	if len(leafWorkSpans) > 1 && kpis.WallTimeMs >= 3000 {
		var slowest domain.TraceSpan
		for _, sp := range leafWorkSpans {
			if sp.DurationMs > slowest.DurationMs {
				slowest = sp
			}
		}
		if slowest.ID != "" && float64(slowest.DurationMs)/float64(kpis.WallTimeMs) >= 0.45 {
			analysis.Bottlenecks = append(analysis.Bottlenecks, domain.TraceBottleneck{
				Code:       "SLOW_CRITICAL_POD",
				Severity:   "medium",
				Title:      fmt.Sprintf("Critical path dominated by %s (%dms)", slowest.Name, slowest.DurationMs),
				Detail:     fmt.Sprintf("Span %s accounted for %.0f%% of end-to-end wall time.", slowest.ID, float64(slowest.DurationMs)*100/float64(kpis.WallTimeMs)),
				Suggestion: "Switch Pod mode to workflow/swarm across disjoint directories or pick a faster model tier.",
				SpanIDs:    []string{slowest.ID},
				ImpactMs:   slowest.DurationMs,
			})
		}
	}
	if kpis.System0GateCount > 0 || kpis.System1FastHops > 0 {
		analysis.Bottlenecks = append(analysis.Bottlenecks, domain.TraceBottleneck{
			Code:       "SYSTEM01_SAVINGS",
			Severity:   "info",
			Title:      fmt.Sprintf("System 0/1 enforced %d gates & bypassed %d LLM call(s)", kpis.System0GateCount+kpis.System1FastHops, kpis.BypassedLLMCalls),
			Detail:     "Zero-token deterministic guardrails, guarded chains, and fast System 1 routing governed Pod transitions cleanly.",
			Suggestion: "Keep objective checks inside System 0 verify_commands and multi-step ao_run_gate chains.",
			SpanIDs:    sys01SpanIDs,
		})
	}
	return analysis
}

func makeDelta(before, after float64) domain.TraceMetricDelta {
	delta := after - before
	var pct float64
	if math.Abs(before) > 1e-9 {
		pct = round2((delta / math.Abs(before)) * 100)
	}
	return domain.TraceMetricDelta{Before: round4(before), After: round4(after), Delta: round4(delta), DeltaPct: pct}
}

func CompareRunTraces(a, b domain.TraceAnalysis) domain.TraceComparison {
	cmp := domain.TraceComparison{
		RunA:         a,
		RunB:         b,
		WallTimeMs:   makeDelta(float64(a.KPIs.WallTimeMs), float64(b.KPIs.WallTimeMs)),
		AvgTTFTMs:    makeDelta(a.KPIs.AvgTTFTMs, b.KPIs.AvgTTFTMs),
		ColdStartMs:  makeDelta(float64(a.KPIs.TotalColdStartMs), float64(b.KPIs.TotalColdStartMs)),
		CacheHitRate: makeDelta(a.KPIs.CacheHitRate*100, b.KPIs.CacheHitRate*100),
		InputTokens:  makeDelta(float64(a.KPIs.TotalInputTokens), float64(b.KPIs.TotalInputTokens)),
		OutputTokens: makeDelta(float64(a.KPIs.TotalOutputTokens), float64(b.KPIs.TotalOutputTokens)),
		CostUSD:      makeDelta(a.KPIs.TotalCostUSD, b.KPIs.TotalCostUSD),
		RetryCount:   makeDelta(float64(a.KPIs.RetryCount), float64(b.KPIs.RetryCount)),
		ErrorSpans:   makeDelta(float64(a.KPIs.ErrorSpanCount), float64(b.KPIs.ErrorSpanCount)),
		Verdict:      "neutral",
		Highlights:   []string{"Comparison computed across runs."},
	}
	return cmp
}

func ExportChromeTrace(spans []domain.TraceSpan) []map[string]any {
	out := make([]map[string]any, 0, len(spans))
	for _, sp := range spans {
		st, err := time.Parse(time.RFC3339Nano, sp.StartedAt)
		if err != nil {
			continue
		}
		out = append(out, map[string]any{
			"name": sp.Name,
			"cat":  sp.SpanKind,
			"ph":   "X",
			"ts":   st.UnixMicro(),
			"dur":  sp.DurationMs * 1000,
			"pid":  1,
			"tid":  sp.RoleID,
			"args": sp.Attributes,
		})
	}
	return out
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
func round6(v float64) float64 { return math.Round(v*1000000) / 1000000 }

func computeCacheHitRate(inputTokens, cachedTokens int64) float64 {
	if cachedTokens <= 0 {
		return 0
	}
	denom := inputTokens
	if cachedTokens > inputTokens {
		// Handle runtimes (e.g. agy stream-json) reporting cached read tokens separately from uncached input tokens.
		denom = inputTokens + cachedTokens
	}
	if denom <= 0 {
		return 0
	}
	rate := float64(cachedTokens) / float64(denom)
	if rate > 1 {
		rate = 1
	}
	return round4(rate)
}

func attrInt(attrs map[string]any, key string) int {
	if len(attrs) == 0 {
		return 0
	}
	raw, ok := attrs[key]
	if !ok || raw == nil {
		return 0
	}
	switch v := raw.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	default:
		return 0
	}
}
