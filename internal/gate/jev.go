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
	DefaultJevBaseURL         = "https://api.typesafe.ai/v1"
	DefaultJevModel           = "jev-latest"
	DefaultJevTimeout         = 8 * time.Second
	JevInputCostPerMillionUSD = 0.042
	JevLongContextHeader      = "TypeSafe-Danger-Zone-Long-Context"
)

type JevClient struct {
	BaseURL           string
	APIKey            string
	Model             string
	Timeout           time.Duration
	MaxStateTokens    int
	MaxQuestionTokens int
	AllowLongContext  bool
	HTTPClient        *http.Client
}

func NewJevClient(baseURL, apiKey, model string, timeout time.Duration) *JevClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultJevBaseURL
	}
	if strings.TrimSpace(model) == "" {
		model = DefaultJevModel
	}
	if timeout <= 0 {
		timeout = DefaultJevTimeout
	}
	return &JevClient{
		BaseURL:           strings.TrimRight(baseURL, "/"),
		APIKey:            strings.TrimSpace(apiKey),
		Model:             model,
		Timeout:           timeout,
		MaxStateTokens:    DefaultMaxStateTokens,
		MaxQuestionTokens: DefaultMaxQuestionTokens,
		HTTPClient:        &http.Client{},
	}
}

func (c *JevClient) Name() string { return "jev" }

func (c *JevClient) Evaluate(ctx context.Context, req EvalRequest) (EvalResponse, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return EvalResponse{}, fmt.Errorf("missing TYPESAFE_JEV_API_KEY")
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
	bodyBytes, _ := json.Marshal(map[string]any{"model": model, "state": trimmedState, "questions": qMap})
	reqCtx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()

	endpoint := strings.TrimRight(c.BaseURL, "/") + "/systemone"
	hreq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return EvalResponse{}, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Authorization", "Bearer "+c.APIKey)
	if req.AllowLongContext || c.AllowLongContext {
		hreq.Header.Set(JevLongContextHeader, "true")
	}

	httpResp, err := c.HTTPClient.Do(hreq)
	if err != nil {
		return EvalResponse{}, err
	}
	defer httpResp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(httpResp.Body, 4<<20))
	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return EvalResponse{}, fmt.Errorf("jev http %d: %s", httpResp.StatusCode, tailUTF8(string(respBytes), 400))
	}

	var parsed struct {
		Model   string         `json:"model"`
		Results map[string]any `json:"results"`
		Answers map[string]any `json:"answers"`
		Usage   struct {
			InputTokens  int64 `json:"input_tokens"`
			PromptTokens int64 `json:"prompt_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return EvalResponse{}, err
	}
	rawAns := parsed.Results
	if len(rawAns) == 0 {
		rawAns = parsed.Answers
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
	inTok := parsed.Usage.InputTokens
	if inTok == 0 {
		inTok = parsed.Usage.PromptTokens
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
		CostUSD:        float64(inTok) / 1_000_000.0 * JevInputCostPerMillionUSD,
	}, nil
}
