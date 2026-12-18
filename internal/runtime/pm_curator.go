package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"

	"agy-orchestrator/internal/agy"
	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/gate"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/store"
)

// PMCurator maintains room_shared_contexts with both full Shared Context (`rendered_md`)
// and builder-bias-free Neutral Context (`neutral_md`) for isolated Cross-Model Reviewers.
type PMCurator struct {
	store     *store.Store
	cfg       *config.Config
	runner    *agy.PodRunner
	emitEvent func(domain.SSEEvent)
}

func NewPMCurator(st *store.Store, cfg *config.Config, runner *agy.PodRunner, emit func(domain.SSEEvent)) *PMCurator {
	return &PMCurator{store: st, cfg: cfg, runner: runner, emitEvent: emit}
}

func (pm *PMCurator) Curate(ctx context.Context, rm domain.Room, pb playbook.Playbook, runID, stageID, eventSummary string, useLLM bool) (domain.SharedContextSnapshot, error) {
	if pm.store == nil {
		return domain.SharedContextSnapshot{}, nil
	}
	existing, _ := pm.store.GetLatestSharedContext(ctx, rm.ID)
	var data domain.SharedContextData
	if existing != nil {
		data = existing.Data
	} else {
		data.GoalConventions = rm.Title
		if pb.SharedContext != nil && strings.TrimSpace(pb.SharedContext.InitialSeedMD) != "" {
			data.PlaybookSharedMD = strings.TrimSpace(pb.SharedContext.InitialSeedMD)
		}
	}

	if strings.TrimSpace(eventSummary) != "" {
		entry := fmt.Sprintf("[%s] %s", firstNonEmpty(stageID, "update"), strings.TrimSpace(eventSummary))
		data.ProgressTimeline = appendCap(data.ProgressTimeline, entry, 12)
	}

	// Collect factual finding titles without author rationalizations for neutral view
	if findings, err := pm.store.ListFindings(ctx, rm.ID); err == nil && len(findings) > 0 {
		var kfs []string
		for _, f := range findings {
			kfs = append(kfs, fmt.Sprintf("[%s|%s] %s (target=%s)", f.Severity, f.Status, f.Title, f.TargetRole))
		}
		data.KeyFindings = appendCapUnique(data.KeyFindings, kfs, 12)
	}

	summary := firstNonEmpty(eventSummary, "Updated shared context for "+stageID)
	if useLLM && pb.Orchestrator.IsEnabled() && pm.cfg != nil {
		completer := gate.ResolveSystem2Completer(pm.cfg, pm.runner, pb.Orchestrator.Model)
		if completer != nil && completer.CompleteFn != nil {
			to := 20 * time.Second
			if pb.Orchestrator.TimeoutMs > 0 {
				to = time.Duration(pb.Orchestrator.TimeoutMs) * time.Millisecond
			}
			llmOut, _, _, _, lerr := completer.CompleteFn(
				ctx,
				"You are @pm, a neutral shared context curator. Condense the state in 3 crisp factual bullets (no filler, no [ev:...] tags).",
				fmt.Sprintf("Room: %s\nStage: %s\nPrevious Summary: %s\nNew Event: %s", rm.Title, stageID, summary, eventSummary),
				to,
			)
			if lerr == nil && strings.TrimSpace(llmOut) != "" {
				summary = strings.TrimSpace(llmOut)
			}
		}
	}

	rendered := renderSharedMD(data, summary, false)
	neutral := renderSharedMD(data, summary, true)

	snap := domain.SharedContextSnapshot{
		RoomID:       rm.ID,
		RunID:        runID,
		UpdatedBy:    "pm",
		TriggerStage: stageID,
		Summary:      summary,
		Data:         data,
		RenderedMD:   rendered,
		NeutralMD:    neutral,
	}
	if err := pm.store.SaveSharedContextNextVersion(ctx, &snap); err != nil {
		return snap, err
	}
	if pm.emitEvent != nil {
		pm.emitEvent(domain.SSEEvent{Type: "shared_context.updated", RoomID: rm.ID, Payload: snap})
	}
	return snap, nil
}

func renderSharedMD(d domain.SharedContextData, summary string, neutral bool) string {
	var b strings.Builder
	if neutral {
		b.WriteString("# Neutral Reviewer Context (@pm Isolated View)\n\n")
	} else {
		b.WriteString("# Shared Project Context (@pm)\n\n")
	}
	if d.GoalConventions != "" {
		b.WriteString("**Goal:** " + d.GoalConventions + "\n\n")
	}
	if summary != "" {
		b.WriteString("**Current Summary:**\n" + summary + "\n\n")
	}
	if d.PlaybookSharedMD != "" && !neutral {
		b.WriteString("## Playbook Seed\n" + d.PlaybookSharedMD + "\n\n")
	}
	if len(d.AgreedDecisions) > 0 {
		b.WriteString("## Agreed Decisions\n")
		for _, item := range d.AgreedDecisions {
			b.WriteString("- " + item + "\n")
		}
		b.WriteByte('\n')
	}
	if len(d.NotesFromUsers) > 0 {
		b.WriteString("## Human Steer Notes\n")
		for _, n := range d.NotesFromUsers {
			b.WriteString("- " + n + "\n")
		}
		b.WriteByte('\n')
	}
	if len(d.KeyFindings) > 0 {
		b.WriteString("## Open / Recorded Findings\n")
		for _, f := range d.KeyFindings {
			b.WriteString("- " + f + "\n")
		}
		b.WriteByte('\n')
	}
	if !neutral && len(d.ProgressTimeline) > 0 {
		b.WriteString("## Timeline\n")
		for _, t := range d.ProgressTimeline {
			b.WriteString("- " + t + "\n")
		}
	}
	return strings.TrimSpace(b.String()) + "\n"
}

func appendCap(slice []string, item string, maxLen int) []string {
	slice = append(slice, item)
	if len(slice) > maxLen {
		slice = slice[len(slice)-maxLen:]
	}
	return slice
}

func appendCapUnique(base, extra []string, maxLen int) []string {
	seen := map[string]bool{}
	for _, s := range base {
		seen[s] = true
	}
	for _, s := range extra {
		if !seen[s] {
			seen[s] = true
			base = append(base, s)
		}
	}
	if len(base) > maxLen {
		base = base[len(base)-maxLen:]
	}
	return base
}
