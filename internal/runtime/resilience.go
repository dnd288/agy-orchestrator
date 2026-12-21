package runtime

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"agy-orchestrator/internal/domain"
)

type PodErrorClass string

const (
	ErrClassNone      PodErrorClass = "none"
	ErrClassQuota     PodErrorClass = "quota"
	ErrClassTransient PodErrorClass = "transient"
	ErrClassBudget    PodErrorClass = "budget"
	ErrClassGuardrail PodErrorClass = "guardrail"
)

var quotaResetRe = regexp.MustCompile(`(?i)resets?\s+in\s+([0-9]+(?:h|m|s)(?:[0-9]+(?:h|m|s))*)`)

// ClassifyPodFailure categorizes a failed Pod attempt so System 0 chooses the right recovery path:
// quota -> immediate model fallback + circuit breaker; transient -> short backoff retry without burning guardrail budget;
// budget/guardrail -> git-aware retry with feedback.
func ClassifyPodFailure(exitCode int, errMsg string, timedOut bool, budgetReason string, scopePassed, verifyPassed bool) PodErrorClass {
	low := strings.ToLower(strings.TrimSpace(errMsg))
	quotaMarkers := []string{
		"third-party quota",
		"quota reached",
		"quota exceeded",
		"rate limit",
		"rate_limit",
		"too many requests",
		"resource_exhausted",
		"http 429",
		"status 429",
		"overloaded_error",
	}
	for _, m := range quotaMarkers {
		if strings.Contains(low, m) {
			return ErrClassQuota
		}
	}

	transientMarkers := []string{
		"network issue",
		"connecting to the server",
		"authentication failed or timed out",
		"connection reset",
		"connection refused",
		"econnreset",
		"etimedout",
		"temporary failure",
		"tls handshake timeout",
		"bad gateway",
		"service unavailable",
		"gateway timeout",
		"http 502",
		"http 503",
		"http 504",
		"unexpected eof",
	}
	for _, m := range transientMarkers {
		if strings.Contains(low, m) {
			return ErrClassTransient
		}
	}

	if timedOut || strings.TrimSpace(budgetReason) != "" {
		return ErrClassBudget
	}
	if !scopePassed || !verifyPassed || exitCode != 0 {
		return ErrClassGuardrail
	}
	return ErrClassNone
}

// ParseQuotaResetDuration extracts durations like "Resets in 110h2m6s" clamped safely to [5m, 12h].
func ParseQuotaResetDuration(errMsg string) time.Duration {
	const (
		minTTL = 5 * time.Minute
		defTTL = 30 * time.Minute
		maxTTL = 12 * time.Hour
	)
	m := quotaResetRe.FindStringSubmatch(errMsg)
	if len(m) < 2 {
		return defTTL
	}
	d, err := time.ParseDuration(strings.ToLower(strings.TrimSpace(m[1])))
	if err != nil || d <= 0 {
		return defTTL
	}
	if d < minTTL {
		return minTTL
	}
	if d > maxTTL {
		return maxTTL
	}
	return d
}

// ModelProviderFamily maps third-party model prefixes to a shared quota circuit-breaker key.
func ModelProviderFamily(model string) string {
	low := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.HasPrefix(low, "claude-"):
		return "provider:claude"
	case strings.HasPrefix(low, "gpt-"), strings.HasPrefix(low, "o1-"), strings.HasPrefix(low, "o3-"), strings.HasPrefix(low, "o4-"):
		return "provider:openai"
	case strings.HasPrefix(low, "deepseek-"):
		return "provider:deepseek"
	default:
		return ""
	}
}

type cooldownEntry struct {
	until  time.Time
	reason string
}

// ModelCooldownRegistry is an in-memory server-wide circuit breaker preventing parallel Wave rooms
// from repeatedly hammering an exhausted third-party provider/model.
type ModelCooldownRegistry struct {
	mu      sync.RWMutex
	entries map[string]cooldownEntry
	nowFn   func() time.Time
}

func NewModelCooldownRegistry() *ModelCooldownRegistry {
	return &ModelCooldownRegistry{
		entries: map[string]cooldownEntry{},
		nowFn:   time.Now,
	}
}

func (r *ModelCooldownRegistry) now() time.Time {
	if r != nil && r.nowFn != nil {
		return r.nowFn()
	}
	return time.Now()
}

func (r *ModelCooldownRegistry) Trip(model, errMsg string) time.Duration {
	if r == nil {
		return 0
	}
	ttl := ParseQuotaResetDuration(errMsg)
	until := r.now().Add(ttl)
	norm := strings.ToLower(strings.TrimSpace(model))
	if norm == "" {
		return ttl
	}
	r.mu.Lock()
	r.entries[norm] = cooldownEntry{until: until, reason: strings.TrimSpace(errMsg)}
	if fam := ModelProviderFamily(norm); fam != "" && strings.Contains(strings.ToLower(errMsg), "quota") {
		r.entries[fam] = cooldownEntry{until: until, reason: strings.TrimSpace(errMsg)}
	}
	r.mu.Unlock()
	return ttl
}

func (r *ModelCooldownRegistry) IsCooledDown(model string) (bool, string, time.Time) {
	if r == nil {
		return false, "", time.Time{}
	}
	norm := strings.ToLower(strings.TrimSpace(model))
	if norm == "" {
		return false, "", time.Time{}
	}
	now := r.now()
	r.mu.RLock()
	defer r.mu.RUnlock()
	if ent, ok := r.entries[norm]; ok && now.Before(ent.until) {
		return true, ent.reason, ent.until
	}
	if fam := ModelProviderFamily(norm); fam != "" {
		if ent, ok := r.entries[fam]; ok && now.Before(ent.until) {
			return true, ent.reason, ent.until
		}
	}
	return false, "", time.Time{}
}

func (r *ModelCooldownRegistry) SelectModel(primary string, fallbacks []string) (chosen string, fellBack bool, skipped []string) {
	candidates := buildModelChain(primary, fallbacks)
	if len(candidates) == 0 {
		return "", false, nil
	}
	for i, cand := range candidates {
		if cooled, _, _ := r.IsCooledDown(cand); !cooled {
			return cand, i > 0, skipped
		}
		skipped = append(skipped, cand)
	}
	// All candidates cooled down: return last fallback (or primary) so caller still attempts best effort.
	return candidates[len(candidates)-1], len(candidates) > 1, skipped
}

func (r *ModelCooldownRegistry) Clear() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.entries = map[string]cooldownEntry{}
	r.mu.Unlock()
}

func buildModelChain(primary string, fallbacks []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(m string) {
		tr := strings.TrimSpace(m)
		low := strings.ToLower(tr)
		if tr == "" || seen[low] {
			return
		}
		seen[low] = true
		out = append(out, tr)
	}
	add(primary)
	for _, fb := range fallbacks {
		add(fb)
	}
	return out
}

// BuildGitAwareRetryContext inspects commits, dirty files, and saved artifacts in workDir
// so retry attempts continue cleanly from existing progress instead of redoing completed work.
func BuildGitAwareRetryContext(ctx context.Context, workDir, baseBranch string, existingArtifacts map[string]domain.Artifact) string {
	var b strings.Builder
	if strings.TrimSpace(workDir) != "" {
		var logOut string
		var err error
		if strings.TrimSpace(baseBranch) != "" {
			logOut, err = runGitCmd(ctx, workDir, "log", "--oneline", baseBranch+"..HEAD", "-n", "10")
		}
		if err != nil || strings.TrimSpace(logOut) == "" {
			logOut, _ = runGitCmd(ctx, workDir, "log", "--oneline", "-n", "5")
		}
		statusOut, _ := runGitCmd(ctx, workDir, "status", "--short")
		if strings.TrimSpace(logOut) != "" {
			b.WriteString("Recent commits already on HEAD in this worktree (DO NOT redo already-committed work):\n")
			b.WriteString(strings.TrimSpace(logOut) + "\n")
		}
		if strings.TrimSpace(statusOut) != "" {
			st := strings.TrimSpace(statusOut)
			if len(st) > 600 {
				st = st[:600] + "\n..."
			}
			b.WriteString("Uncommitted working tree files:\n" + st + "\n")
		} else if strings.TrimSpace(logOut) != "" {
			b.WriteString("Working tree is clean on HEAD.\n")
		}
	}
	if len(existingArtifacts) > 0 {
		keys := make([]string, 0, len(existingArtifacts))
		for k := range existingArtifacts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var parts []string
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s(v%d)", k, existingArtifacts[k].Version))
		}
		b.WriteString("Artifacts already persisted in this room: " + strings.Join(parts, ", ") + "\n")
	}
	res := strings.TrimSpace(b.String())
	if res == "" {
		return ""
	}
	return "## Existing Worktree Progress (Git-Aware Retry Context)\n" + res + "\n"
}
