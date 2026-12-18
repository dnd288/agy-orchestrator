package gate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"agy-orchestrator/internal/domain"
)

const (
	DefaultGeminiDecisionBaseURL         = "https://generativelanguage.googleapis.com/v1beta"
	DefaultGeminiDecisionModel           = "gemini-decision-2"
	DefaultGeminiDecisionTimeout         = 10 * time.Second
	GeminiDecisionInputCostPerMillionUSD = 0.10
)

type GeminiDecisionClient struct {
	BaseURL           string
	APIKey            string
	Model             string
	Timeout           time.Duration
	MaxStateTokens    int
	MaxQuestionTokens int
	AllowLongContext  bool
	HTTPClient        *http.Client
}

func NewGeminiDecisionClient(baseURL, apiKey, model string, timeout time.Duration) *GeminiDecisionClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultGeminiDecisionBaseURL
	}
	if strings.TrimSpace(model) == "" {
		model = DefaultGeminiDecisionModel
	}
	if timeout <= 0 {
		timeout = DefaultGeminiDecisionTimeout
	}
	return &GeminiDecisionClient{
		BaseURL:           strings.TrimRight(baseURL, "/"),
		APIKey:            strings.TrimSpace(apiKey),
		Model:             model,
		Timeout:           timeout,
		MaxStateTokens:    DefaultMaxStateTokens,
		MaxQuestionTokens: DefaultMaxQuestionTokens,
		AllowLongContext:  true,
		HTTPClient:        &http.Client{},
	}
}

func (c *GeminiDecisionClient) Name() string { return "gemini_decision" }

type geminiDecisionQuestionPayload struct {
	Type         string `json:"type"`
	Instructions string `json:"instructions"`
	Criteria     any    `json:"criteria,omitempty"`
}

func (c *GeminiDecisionClient) Evaluate(ctx context.Context, req EvalRequest) (EvalResponse, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return EvalResponse{}, fmt.Errorf("missing GEMINI_API_KEY")
	}
	start := time.Now()
	stateBudget, questionBudget := resolveTokenBudgets(req, c.MaxStateTokens, c.MaxQuestionTokens)
	trimmedState, stateTokensEst := TrimStateHeadTail(req.State, stateBudget)
	stateHash := domain.SHA256Hex(trimmedState)

	qMap := make(map[string]geminiDecisionQuestionPayload, len(req.Questions))
	for _, q := range req.Questions {
		kind := strings.ToLower(strings.TrimSpace(q.Kind))
		if kind == "" {
			kind = "noul"
		}
		instructions, _ := TrimStateHeadTail(q.Prompt, questionBudget)
		var criteria any
		if kind == "choice" && len(q.Options) > 0 {
			criteria = q.Options
		} else if kind == "score" && len(q.Scale) > 0 {
			criteria = q.Scale
		}
		qMap[q.ID] = geminiDecisionQuestionPayload{Type: kind, Instructions: instructions, Criteria: criteria}
	}

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = c.Model
	}
	bodyBytes, _ := json.Marshal(map[string]any{"model": model, "input": trimmedState, "questions": qMap})
	reqCtx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()

	endpoint := strings.TrimRight(c.BaseURL, "/")
	if !strings.HasSuffix(endpoint, "/decisions") {
		endpoint += "/decisions"
	}
	hreq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return EvalResponse{}, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("x-goog-api-key", c.APIKey)

	httpResp, err := c.HTTPClient.Do(hreq)
	if err != nil {
		return EvalResponse{}, err
	}
	defer httpResp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(httpResp.Body, 4<<20))
	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return EvalResponse{}, fmt.Errorf("gemini decision http %d: %s", httpResp.StatusCode, tailUTF8(string(respBytes), 400))
	}

	var parsed struct {
		Model   string         `json:"model"`
		Answers map[string]any `json:"answers"`
		Results map[string]any `json:"results"`
		Usage   struct {
			InputTokens      int64 `json:"input_tokens"`
			TotalInputTokens int64 `json:"total_input_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return EvalResponse{}, err
	}
	rawAns := parsed.Answers
	if len(rawAns) == 0 {
		rawAns = parsed.Results
	}
	answers, err := DecodeAnswerMap(req.Questions, rawAns, 0)
	if err != nil {
		return EvalResponse{}, err
	}
	routeEnv, minConf := BuildRouteEnv(req.Questions, answers)
	chosenRoute, err := EvaluateRoutes(req.Routes, routeEnv)
	if err != nil {
		return EvalResponse{}, err
	}
	inTok := parsed.Usage.TotalInputTokens
	if inTok == 0 {
		inTok = parsed.Usage.InputTokens
	}
	if inTok == 0 {
		inTok = stateTokensEst
	}
	return EvalResponse{
		Provider:       c.Name(),
		Model:          firstNonEmpty(parsed.Model, model),
		StateHash:      stateHash,
		StateTokensEst: stateTokensEst,
		QuestionsJSON:  mustMarshalJSON(req.Questions, "[]"),
		AnswersJSON:    mustMarshalJSON(answers, "{}"),
		Answers:        answers,
		RouteEnv:       routeEnv,
		ChosenRoute:    chosenRoute,
		MinConfidence:  minConf,
		LatencyMs:      time.Since(start).Milliseconds(),
		InputTokens:    inTok,
		CostUSD:        float64(inTok) / 1_000_000.0 * GeminiDecisionInputCostPerMillionUSD,
	}, nil
}
