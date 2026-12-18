package gate

import (
	"context"
	"strings"
	"time"

	"agy-orchestrator/internal/agy"
	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
)

// System2Completer runs lightweight text completions for System 2 Lead & @pm Shared Context
// using Direct API Turbo when configured, or Zero-Key lightweight `agy` by default.
type System2Completer struct {
	BackendName string
	CompleteFn  func(ctx context.Context, systemPrompt, userPrompt string, timeout time.Duration) (string, string, int64, int64, error)
}

func ResolveDecisionEvaluator(cfg *config.Config, runner *agy.PodRunner, preferred string) EvaluatorProvider {
	pref := strings.ToLower(strings.TrimSpace(preferred))
	if pref == "jev" && cfg != nil && strings.TrimSpace(cfg.JevAPIKey) != "" {
		return NewJevClient("", cfg.JevAPIKey, "", 0)
	}
	if pref == "gemini_decision" && cfg != nil && strings.TrimSpace(cfg.GeminiAPIKey) != "" {
		return NewGeminiDecisionClient("", cfg.GeminiAPIKey, "", 0)
	}
	if pref == "" || pref == "auto" {
		if cfg != nil && strings.TrimSpace(cfg.JevAPIKey) != "" {
			return NewJevClient("", cfg.JevAPIKey, "", 0)
		}
		if cfg != nil && strings.TrimSpace(cfg.GeminiAPIKey) != "" {
			return NewGeminiDecisionClient("", cfg.GeminiAPIKey, "", 0)
		}
	}
	bin := "agy"
	if cfg != nil && strings.TrimSpace(cfg.AgyBinary) != "" {
		bin = cfg.AgyBinary
	}
	return NewAgyDecisionEvaluator(runner, bin, "gemini-4-hydrogen-low")
}

func ResolveSystem2Completer(cfg *config.Config, runner *agy.PodRunner, preferredModel string) *System2Completer {
	apiClient := NewDirectAPIClient()
	if cfg != nil {
		switch {
		case strings.TrimSpace(cfg.DeepSeekAPIKey) != "":
			return makeDirectCompleter(apiClient, "deepseek_api", "openai_compatible", "https://api.deepseek.com/v1", cfg.DeepSeekAPIKey, "deepseek-chat")
		case strings.TrimSpace(cfg.OpenAIAPIKey) != "":
			return makeDirectCompleter(apiClient, "openai_api", "openai_compatible", "https://api.openai.com/v1", cfg.OpenAIAPIKey, "gpt-4.1")
		case strings.TrimSpace(cfg.AnthropicAPIKey) != "":
			return makeDirectCompleter(apiClient, "anthropic_api", "anthropic", "https://api.anthropic.com", cfg.AnthropicAPIKey, "claude-sonnet-4-20250514")
		case strings.TrimSpace(cfg.OpenRouterAPIKey) != "":
			return makeDirectCompleter(apiClient, "openrouter_api", "openai_compatible", "https://openrouter.ai/api/v1", cfg.OpenRouterAPIKey, "anthropic/claude-sonnet-4")
		}
	}

	if runner == nil {
		runner = agy.NewPodRunner(nil)
	}
	bin := "agy"
	if cfg != nil && strings.TrimSpace(cfg.AgyBinary) != "" {
		bin = cfg.AgyBinary
	}
	model := strings.TrimSpace(preferredModel)
	if model == "" {
		model = "gemini-4-hydrogen-low"
	}
	return &System2Completer{
		BackendName: "zero-key:agy",
		CompleteFn: func(ctx context.Context, systemPrompt, userPrompt string, timeout time.Duration) (string, string, int64, int64, error) {
			if timeout <= 0 {
				timeout = 45 * time.Second
			}
			fullPrompt := strings.TrimSpace(systemPrompt) + "\n\n" + strings.TrimSpace(userPrompt)
			res, err := runner.Execute(ctx, agy.PodExecRequest{
				BinaryPath: bin,
				Model:      model,
				Effort:     "low",
				Prompt:     fullPrompt,
				Timeout:    timeout,
				PodTicket: domain.PodTicket{
					ID:         "sys2_complete",
					Guardrails: domain.PodGuardrails{ReadOnly: true, TimeoutSec: int(timeout.Seconds())},
				},
			})
			return res.RawOutput, firstNonEmpty(res.ModelName, model), res.InputTokens, res.OutputTokens, err
		},
	}
}

func makeDirectCompleter(client *DirectAPIClient, label, provider, baseURL, apiKey, model string) *System2Completer {
	return &System2Completer{
		BackendName: "turbo:" + label,
		CompleteFn: func(ctx context.Context, systemPrompt, userPrompt string, timeout time.Duration) (string, string, int64, int64, error) {
			resp, err := client.Complete(ctx, CompletionRequest{
				Provider:     provider,
				BaseURL:      baseURL,
				APIKey:       apiKey,
				Model:        model,
				SystemPrompt: systemPrompt,
				Prompt:       userPrompt,
				Timeout:      timeout,
			})
			return resp.Text, firstNonEmpty(resp.Model, model), resp.InputTokens, resp.OutputTokens, err
		},
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
