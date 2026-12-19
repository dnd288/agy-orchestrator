package gate

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"agy-orchestrator/internal/agy"
	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
)

type HITLTriageRequest struct {
	Title         string
	Question      string
	ImpactLevel   string
	Options       []string
	ParentContext string
	Provider      string
	Model         string
	Timeout       time.Duration
}

type HITLTriageResult struct {
	Decision      string  `json:"decision"` // AUTO_ANSWER | ESCALATE_TO_HUMAN
	Confidence    float64 `json:"confidence"`
	Answer        string  `json:"answer"`
	EvidenceQuote string  `json:"evidence_quote"`
	RiskReason    string  `json:"risk_reason"`
	Provider      string  `json:"provider"`
	Model         string  `json:"model"`
	LatencyMs     int64   `json:"latencyMs"`
	InputTokens   int64   `json:"inputTokens"`
	OutputTokens  int64   `json:"outputTokens"`
}

var hitlTriageSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"decision": map[string]any{
			"type": "string",
			"enum": []string{"AUTO_ANSWER", "ESCALATE_TO_HUMAN"},
		},
		"confidence": map[string]any{
			"type":    "number",
			"minimum": 0,
			"maximum": 1,
		},
		"answer":         map[string]any{"type": "string"},
		"evidence_quote": map[string]any{"type": "string"},
		"risk_reason":    map[string]any{"type": "string"},
	},
	"required": []string{"decision", "confidence", "answer", "evidence_quote", "risk_reason"},
}

// EvaluateHITLTriage runs System 1 context triage against read-only Parent Context
// using Direct API Turbo when configured or Zero-Key `agy --sandbox --json-schema`.
func EvaluateHITLTriage(ctx context.Context, cfg *config.Config, runner *agy.PodRunner, req HITLTriageRequest) (HITLTriageResult, error) {
	started := time.Now()
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 25 * time.Second
	}
	trimmedCtx, _ := TrimStateHeadTail(req.ParentContext, 24000)
	sysPrompt, userPrompt := buildHITLTriagePrompts(req, trimmedCtx)

	pref := strings.ToLower(strings.TrimSpace(req.Provider))
	if pref != "agy_decision" && cfg != nil {
		if providerLabel, apiProvider, baseURL, apiKey, model, ok := pickDirectAPIProvider(cfg); ok {
			client := NewDirectAPIClient()
			resp, err := client.Complete(ctx, CompletionRequest{
				Provider:     apiProvider,
				BaseURL:      baseURL,
				APIKey:       apiKey,
				Model:        model,
				SystemPrompt: sysPrompt,
				Prompt:       userPrompt,
				Timeout:      timeout,
			})
			if err != nil {
				return HITLTriageResult{}, fmt.Errorf("system1 hitl triage (%s): %w", providerLabel, err)
			}
			parsed, perr := parseHITLTriageJSON(resp.Text)
			if perr != nil {
				return HITLTriageResult{}, fmt.Errorf("system1 hitl triage (%s) parse JSON: %w", providerLabel, perr)
			}
			parsed.Provider = "turbo:" + providerLabel
			parsed.Model = firstNonEmpty(resp.Model, model)
			parsed.LatencyMs = time.Since(started).Milliseconds()
			parsed.InputTokens = resp.InputTokens
			parsed.OutputTokens = resp.OutputTokens
			return parsed, nil
		}
	}

	if runner == nil {
		runner = agy.NewPodRunner(nil)
	}
	bin := "agy"
	if cfg != nil && strings.TrimSpace(cfg.AgyBinary) != "" {
		bin = cfg.AgyBinary
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = "gemini-helium-low"
	}
	schemaBytes, _ := json.Marshal(hitlTriageSchema)
	res, err := runner.Execute(ctx, agy.PodExecRequest{
		BinaryPath: bin,
		Model:      model,
		Effort:     "low",
		Prompt:     sysPrompt + "\n\n" + userPrompt,
		JSONSchema: string(schemaBytes),
		Timeout:    timeout,
		PodTicket: domain.PodTicket{
			ID:         "sys1_hitl_triage",
			Guardrails: domain.PodGuardrails{ReadOnly: true, TimeoutSec: int(timeout.Seconds())},
		},
	})
	if err != nil {
		return HITLTriageResult{}, fmt.Errorf("agy hitl triage: %w (%s)", err, res.ErrorMessage)
	}
	rawJSON := firstNonEmpty(res.StructuredJSON, res.RawOutput)
	parsed, perr := parseHITLTriageJSON(rawJSON)
	if perr != nil {
		return HITLTriageResult{}, fmt.Errorf("agy hitl triage parse JSON: %w", perr)
	}
	parsed.Provider = "agy_decision"
	parsed.Model = firstNonEmpty(res.ModelName, model)
	parsed.LatencyMs = time.Since(started).Milliseconds()
	parsed.InputTokens = res.InputTokens
	parsed.OutputTokens = res.OutputTokens
	return parsed, nil
}

func pickDirectAPIProvider(cfg *config.Config) (label, provider, baseURL, apiKey, model string, ok bool) {
	if cfg == nil {
		return "", "", "", "", "", false
	}
	switch {
	case strings.TrimSpace(cfg.DeepSeekAPIKey) != "":
		return "deepseek_api", "openai_compatible", "https://api.deepseek.com/v1", cfg.DeepSeekAPIKey, "deepseek-chat", true
	case strings.TrimSpace(cfg.OpenAIAPIKey) != "":
		return "openai_api", "openai_compatible", "https://api.openai.com/v1", cfg.OpenAIAPIKey, "gpt-4.1-mini", true
	case strings.TrimSpace(cfg.AnthropicAPIKey) != "":
		return "anthropic_api", "anthropic", "https://api.anthropic.com", cfg.AnthropicAPIKey, "claude-haiku-4-5-20251001", true
	case strings.TrimSpace(cfg.OpenRouterAPIKey) != "":
		return "openrouter_api", "openai_compatible", "https://openrouter.ai/api/v1", cfg.OpenRouterAPIKey, "google/gemini-2.5-flash", true
	default:
		return "", "", "", "", "", false
	}
}

func buildHITLTriagePrompts(req HITLTriageRequest, trimmedContext string) (string, string) {
	schemaJSON, _ := json.Marshal(hitlTriageSchema)
	sys := "You are System 1 Context Triage for agy-orchestrator (ao). " +
		"Determine whether a Pod question can be answered strictly and directly from the provided Parent Context without guessing or extrapolating. " +
		"Return ONLY a single JSON object matching this schema:\n" + string(schemaJSON) + "\n\n" +
		"Rules:\n" +
		"1. Set decision=\"AUTO_ANSWER\" ONLY if the exact answer is explicitly grounded in the Parent Context.\n" +
		"2. Copy a verbatim citation with file/line marker (e.g. \"SHARED_CONTEXT.md:L14 - ...\") into evidence_quote.\n" +
		"3. If there is any ambiguity, missing constraint, or risk, set decision=\"ESCALATE_TO_HUMAN\", confidence < 0.7, and explain in risk_reason."

	var b strings.Builder
	b.WriteString("## Pod Question\n")
	if strings.TrimSpace(req.Title) != "" {
		b.WriteString("Title: " + strings.TrimSpace(req.Title) + "\n")
	}
	if strings.TrimSpace(req.ImpactLevel) != "" {
		b.WriteString("Impact Level: " + strings.TrimSpace(req.ImpactLevel) + "\n")
	}
	if len(req.Options) > 0 {
		b.WriteString("Options: " + strings.Join(req.Options, " | ") + "\n")
	}
	b.WriteString("Question:\n" + strings.TrimSpace(req.Question) + "\n\n")
	b.WriteString("## Parent Context (Read-Only Evidence)\n")
	b.WriteString(trimmedContext)
	return sys, b.String()
}

func parseHITLTriageJSON(raw string) (HITLTriageResult, error) {
	clean := extractJSONBlock(raw)
	var res HITLTriageResult
	if err := json.Unmarshal([]byte(clean), &res); err != nil {
		return HITLTriageResult{}, err
	}
	res.Decision = strings.ToUpper(strings.TrimSpace(res.Decision))
	if res.Decision != "AUTO_ANSWER" && res.Decision != "ESCALATE_TO_HUMAN" {
		return HITLTriageResult{}, fmt.Errorf("invalid decision %q", res.Decision)
	}
	res.Confidence = clamp01(res.Confidence)
	res.Answer = strings.TrimSpace(res.Answer)
	res.EvidenceQuote = strings.TrimSpace(res.EvidenceQuote)
	res.RiskReason = strings.TrimSpace(res.RiskReason)
	return res, nil
}

func extractJSONBlock(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if idx := strings.IndexByte(s, '\n'); idx >= 0 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
		s = strings.TrimSpace(s)
	}
	if start := strings.IndexByte(s, '{'); start >= 0 {
		if end := strings.LastIndexByte(s, '}'); end > start {
			return s[start : end+1]
		}
	}
	return s
}
