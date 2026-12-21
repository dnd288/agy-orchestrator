package guardrail

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"agy-orchestrator/internal/domain"
)

// BudgetTracker enforces Layer 3 Hard Budget ceilings (wall-clock, turns, subagents, tokens, USD cost).
type BudgetTracker struct {
	mu             sync.Mutex
	limits         domain.PodGuardrails
	startedAt      time.Time
	turns          int
	subagents      int
	subagentWarned bool
	inTokens       int64
	outTokens      int64
	costUSD        float64
	breached       bool
	reason         string
	onBreachFn     func(reason string)
}

func NewBudgetTracker(limits domain.PodGuardrails, onBreach func(reason string)) *BudgetTracker {
	return &BudgetTracker{
		limits:     limits,
		startedAt:  time.Now(),
		onBreachFn: onBreach,
	}
}

func (b *BudgetTracker) AddTurn() (bool, string) {
	b.mu.Lock()
	b.turns++
	res, reason := b.evaluateLocked()
	b.mu.Unlock()
	if !res && b.onBreachFn != nil {
		b.onBreachFn(reason)
	}
	return res, reason
}

func (b *BudgetTracker) SetSubagents(count int) (bool, string) {
	b.mu.Lock()
	if count > b.subagents {
		b.subagents = count
	}
	res, reason := b.evaluateLocked()
	b.mu.Unlock()
	if !res && b.onBreachFn != nil {
		b.onBreachFn(reason)
	}
	return res, reason
}

func (b *BudgetTracker) UpdateUsage(inTokens, outTokens int64, costUSD float64) (bool, string) {
	b.mu.Lock()
	if inTokens > b.inTokens {
		b.inTokens = inTokens
	}
	if outTokens > b.outTokens {
		b.outTokens = outTokens
	}
	if costUSD > b.costUSD {
		b.costUSD = costUSD
	}
	res, reason := b.evaluateLocked()
	b.mu.Unlock()
	if !res && b.onBreachFn != nil {
		b.onBreachFn(reason)
	}
	return res, reason
}

func (b *BudgetTracker) Check() (bool, string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.evaluateLocked()
}

func (b *BudgetTracker) Snapshot() (turns, subagents int, totalTokens int64, costUSD float64, reason string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.turns, b.subagents, b.inTokens + b.outTokens, b.costUSD, b.reason
}

func (b *BudgetTracker) SubagentWarning() (warned bool, count int, limit int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.subagentWarned, b.subagents, b.limits.MaxSubagents
}

func (b *BudgetTracker) evaluateLocked() (bool, string) {
	if b.breached {
		return false, b.reason
	}
	if b.limits.TimeoutSec > 0 && time.Since(b.startedAt) > time.Duration(b.limits.TimeoutSec)*time.Second {
		b.breached = true
		b.reason = fmt.Sprintf("timeout_sec (%ds) exceeded", b.limits.TimeoutSec)
		return false, b.reason
	}
	if b.limits.MaxTurns > 0 && b.turns > b.limits.MaxTurns {
		b.breached = true
		b.reason = fmt.Sprintf("max_turns exceeded (%d > %d)", b.turns, b.limits.MaxTurns)
		return false, b.reason
	}
	if b.limits.MaxSubagents > 0 && b.subagents > b.limits.MaxSubagents {
		if strings.EqualFold(strings.TrimSpace(b.limits.SubagentPolicy), domain.SubagentPolicyWarn) {
			b.subagentWarned = true
		} else {
			b.breached = true
			b.reason = fmt.Sprintf("max_subagents exceeded (%d > %d)", b.subagents, b.limits.MaxSubagents)
			return false, b.reason
		}
	}
	if b.limits.MaxTokens > 0 && (b.inTokens+b.outTokens) > b.limits.MaxTokens {
		b.breached = true
		b.reason = fmt.Sprintf("max_tokens exceeded (%d > %d)", b.inTokens+b.outTokens, b.limits.MaxTokens)
		return false, b.reason
	}
	if b.limits.MaxCostUSD > 0 && b.costUSD > b.limits.MaxCostUSD {
		b.breached = true
		b.reason = fmt.Sprintf("max_cost_usd exceeded ($%.4f > $%.4f)", b.costUSD, b.limits.MaxCostUSD)
		return false, b.reason
	}
	return true, ""
}
