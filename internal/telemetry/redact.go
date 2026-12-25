package telemetry

import (
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"agy-orchestrator/internal/domain"
)

const DefaultMaxPayloadBytes = 64 * 1024

var (
	reBearerToken  = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{8,}`)
	reOpenAIKey    = regexp.MustCompile(`\bsk-(?:proj-|ant-[a-z0-9-]+-)?[A-Za-z0-9_-]{16,}\b`)
	reGoogleKey    = regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{25,}\b`)
	reGitHubToken  = regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9_]{20,}\b`)
	reAOToken      = regexp.MustCompile(`\bao_[0-9a-f]{32,}\b`)
	reHeaderSecret = regexp.MustCompile(`(?i)((?:x-api-key|authorization|api[-_]?key|attempt_token|access_token|secret)\s*[:=]\s*["']?)([A-Za-z0-9._~+/=-]{8,})(["']?)`)
)

type Redactor struct {
	mu       sync.RWMutex
	literals []string
}

func NewRedactor(secrets ...string) *Redactor {
	r := &Redactor{}
	r.AddSecrets(secrets...)
	return r
}

func (r *Redactor) AddSecrets(secrets ...string) {
	if r == nil || len(secrets) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	seen := make(map[string]bool, len(r.literals)+len(secrets))
	for _, s := range r.literals {
		seen[s] = true
	}
	added := false
	for _, s := range secrets {
		t := strings.TrimSpace(s)
		if len(t) < 8 || seen[t] {
			continue
		}
		seen[t] = true
		r.literals = append(r.literals, t)
		added = true
	}
	if added {
		sort.Slice(r.literals, func(i, j int) bool {
			if len(r.literals[i]) == len(r.literals[j]) {
				return r.literals[i] < r.literals[j]
			}
			return len(r.literals[i]) > len(r.literals[j])
		})
	}
}

func (r *Redactor) Redact(s string) string {
	if s == "" {
		return ""
	}
	out := s
	if r != nil {
		r.mu.RLock()
		lits := r.literals
		r.mu.RUnlock()
		for _, lit := range lits {
			if strings.Contains(out, lit) {
				out = strings.ReplaceAll(out, lit, "[REDACTED]")
			}
		}
	}
	out = reBearerToken.ReplaceAllString(out, "Bearer [REDACTED]")
	out = reOpenAIKey.ReplaceAllString(out, "[REDACTED_API_KEY]")
	out = reGoogleKey.ReplaceAllString(out, "[REDACTED_GOOGLE_KEY]")
	out = reGitHubToken.ReplaceAllString(out, "[REDACTED_GITHUB_TOKEN]")
	out = reAOToken.ReplaceAllString(out, "[REDACTED_AO_TOKEN]")
	out = reHeaderSecret.ReplaceAllString(out, `${1}[REDACTED]${3}`)
	return out
}

func (r *Redactor) CapAndRedact(s string, maxBytes int) (string, bool) {
	redacted := r.Redact(s)
	if maxBytes <= 0 || len(redacted) <= maxBytes {
		return redacted, false
	}
	suffix := "\n...[truncated]"
	limit := maxBytes - len(suffix)
	if limit < 0 {
		limit = maxBytes
	}
	if limit > len(redacted) {
		limit = len(redacted)
	}
	for limit > 0 && !utf8.RuneStart(redacted[limit]) {
		limit--
	}
	if limit <= 0 && len(redacted) > 0 {
		return suffix, true
	}
	return redacted[:limit] + suffix, true
}

func (r *Redactor) RedactPayload(p domain.TracePayload, maxBytes int) domain.TracePayload {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxPayloadBytes
	}
	var truncAny bool
	capField := func(v string) string {
		if v == "" {
			return ""
		}
		res, trunc := r.CapAndRedact(v, maxBytes)
		if trunc {
			truncAny = true
		}
		return res
	}
	p.SystemPrompt = capField(p.SystemPrompt)
	p.Prompt = capField(p.Prompt)
	p.ToolArgs = capField(p.ToolArgs)
	p.ToolOutput = capField(p.ToolOutput)
	p.Output = capField(p.Output)
	p.Stderr = capField(p.Stderr)
	p.ErrorBody = capField(p.ErrorBody)
	if len(p.Extra) > 0 {
		cleanExtra := make(map[string]any, len(p.Extra))
		for k, v := range p.Extra {
			if str, ok := v.(string); ok {
				cleanExtra[k] = capField(str)
			} else {
				cleanExtra[k] = v
			}
		}
		p.Extra = cleanExtra
	}
	p.Truncated = p.Truncated || truncAny
	return p
}
