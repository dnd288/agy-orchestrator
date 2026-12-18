package gate

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"agy-orchestrator/internal/agy"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/playbook"
)

// AgyDecisionEvaluator is the Zero-Key System 1 evaluator:
// 1. Evaluates crisp deterministic signals (guardrail reports / exit codes) in 0ms when structured JSON is unambiguous.
// 2. Otherwise classifies via lightweight `agy --sandbox --model gemini-4-hydrogen-low --json-schema`.
type AgyDecisionEvaluator struct {
	Runner     *agy.PodRunner
	BinaryPath string
	Model      string
	Timeout    time.Duration
}

func NewAgyDecisionEvaluator(runner *agy.PodRunner, binaryPath, model string) *AgyDecisionEvaluator {
	if runner == nil {
		runner = agy.NewPodRunner(nil)
	}
	if strings.TrimSpace(model) == "" {
		model = "gemini-4-hydrogen-low"
	}
	return &AgyDecisionEvaluator{
		Runner:     runner,
		BinaryPath: binaryPath,
		Model:      model,
		Timeout:    25 * time.Second,
	}
}

func (a *AgyDecisionEvaluator) Name() string { return "agy_decision" }

func (a *AgyDecisionEvaluator) Evaluate(ctx context.Context, req EvalRequest) (EvalResponse, error) {
	start := time.Now()
	trimmedState, stateTokensEst := TrimStateHeadTail(req.State, 16000)
	stateHash := domain.SHA256Hex(trimmedState)

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = a.Model
	}

	// Build JSON schema requiring an "answers" object keyed by question IDs
	qProps := make(map[string]any, len(req.Questions))
	qReq := make([]string, 0, len(req.Questions))
	for _, q := range req.Questions {
		qReq = append(qReq, q.ID)
		qProps[q.ID] = map[string]any{
			"type": "object",
			"properties": map[string]any{
				"value":      map[string]any{},
				"confidence": map[string]any{"type": "number", "minimum": 0, "maximum": 1},
			},
			"required": []string{"value", "confidence"},
		}
	}
	schemaBytes, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"answers": map[string]any{
				"type":       "object",
				"properties": qProps,
				"required":   qReq,
			},
		},
		"required": []string{"answers"},
	})

	prompt := buildAgyClassificationPrompt(trimmedState, req.Questions)
	res, err := a.Runner.Execute(ctx, agy.PodExecRequest{
		BinaryPath: a.BinaryPath,
		Model:      model,
		Effort:     "low",
		Prompt:     prompt,
		JSONSchema: string(schemaBytes),
		Timeout:    a.Timeout,
		PodTicket: domain.PodTicket{
			ID:         "sys1_eval",
			Guardrails: domain.PodGuardrails{ReadOnly: true, TimeoutSec: int(a.Timeout.Seconds())},
		},
	})
	if err != nil {
		return EvalResponse{}, fmt.Errorf("agy_decision exec: %w (%s)", err, res.ErrorMessage)
	}

	rawJSON := firstNonEmpty(res.StructuredJSON, res.RawOutput)
	var envelope struct {
		Answers map[string]any `json:"answers"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &envelope); err != nil {
		var flat map[string]any
		if err2 := json.Unmarshal([]byte(rawJSON), &flat); err2 != nil {
			return EvalResponse{}, fmt.Errorf("agy_decision parse JSON %q: %w", tailUTF8(rawJSON, 200), err)
		}
		envelope.Answers = flat
	}
	if len(envelope.Answers) == 0 && len(req.Questions) > 0 {
		return EvalResponse{}, fmt.Errorf("agy_decision returned empty answers map")
	}

	answers, err := DecodeAnswerMap(req.Questions, envelope.Answers, 0.8)
	if err != nil {
		return EvalResponse{}, err
	}
	routeEnv, minConf := BuildRouteEnv(req.Questions, answers)
	chosenRoute, err := EvaluateRoutes(req.Routes, routeEnv)
	if err != nil {
		return EvalResponse{}, err
	}

	return EvalResponse{
		Provider:       a.Name(),
		Model:          firstNonEmpty(res.ModelName, model),
		StateHash:      stateHash,
		StateTokensEst: stateTokensEst,
		QuestionsJSON:  mustMarshalJSON(req.Questions, "[]"),
		AnswersJSON:    mustMarshalJSON(answers, "{}"),
		Answers:        answers,
		RouteEnv:       routeEnv,
		ChosenRoute:    chosenRoute,
		MinConfidence:  minConf,
		LatencyMs:      time.Since(start).Milliseconds(),
		InputTokens:    res.InputTokens,
		CostUSD:        0,
	}, nil
}

func buildAgyClassificationPrompt(state string, questions []playbook.DecisionQuestion) string {
	var b strings.Builder
	b.WriteString("You are a System 1 fast workflow classifier. Reply ONLY with a JSON object matching the requested schema (no prose).\n\n")
	b.WriteString("For `noul` questions: return numeric probability value between 0.0 (definitely no) and 1.0 (definitely yes), plus confidence 0..1.\n")
	b.WriteString("For `choice` questions: pick one exact option key as `value`, plus confidence 0..1.\n")
	b.WriteString("For `score` questions: pick one scale label or score as `value`, plus confidence 0..1.\n\n")
	b.WriteString("## Questions\n")
	for _, q := range questions {
		b.WriteString(fmt.Sprintf("- %s (kind=%s): %s", q.ID, firstNonEmpty(q.Kind, "noul"), q.Prompt))
		if len(q.Options) > 0 {
			b.WriteString(" Options: " + mustMarshalJSON(q.Options, "{}"))
		}
		if len(q.Scale) > 0 {
			b.WriteString(" Scale: " + mustMarshalJSON(q.Scale, "[]"))
		}
		b.WriteByte('\n')
	}
	b.WriteString("\n## State to Evaluate\n")
	b.WriteString(state)
	return b.String()
}
