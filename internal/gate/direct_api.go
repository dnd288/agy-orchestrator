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
)

type CompletionRequest struct {
	Provider     string // openai_compatible | anthropic
	BaseURL      string
	APIKey       string
	Model        string
	SystemPrompt string
	Prompt       string
	Timeout      time.Duration
}

type CompletionResponse struct {
	Text         string
	Model        string
	InputTokens  int64
	OutputTokens int64
	DurationMs   int64
}

type DirectAPIClient struct {
	HTTPClient *http.Client
}

func NewDirectAPIClient() *DirectAPIClient {
	return &DirectAPIClient{HTTPClient: &http.Client{}}
}

func (c *DirectAPIClient) Complete(ctx context.Context, req CompletionRequest) (CompletionResponse, error) {
	started := time.Now()
	to := req.Timeout
	if to <= 0 {
		to = 60 * time.Second
	}
	rCtx, cancel := context.WithTimeout(ctx, to)
	defer cancel()

	client := c.HTTPClient
	if client == nil {
		client = &http.Client{}
	}

	if strings.EqualFold(req.Provider, "anthropic") || strings.Contains(strings.ToLower(req.BaseURL), "anthropic") {
		endpoint := strings.TrimRight(req.BaseURL, "/") + "/v1/messages"
		payload := map[string]any{
			"model":      req.Model,
			"max_tokens": 4096,
			"system":     req.SystemPrompt,
			"messages":   []map[string]string{{"role": "user", "content": req.Prompt}},
		}
		b, _ := json.Marshal(payload)
		hreq, err := http.NewRequestWithContext(rCtx, http.MethodPost, endpoint, bytes.NewReader(b))
		if err != nil {
			return CompletionResponse{}, err
		}
		hreq.Header.Set("Content-Type", "application/json")
		hreq.Header.Set("x-api-key", req.APIKey)
		hreq.Header.Set("anthropic-version", "2023-06-01")
		resp, err := client.Do(hreq)
		if err != nil {
			return CompletionResponse{}, err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return CompletionResponse{}, fmt.Errorf("anthropic http %d: %s", resp.StatusCode, tailUTF8(string(raw), 400))
		}
		var out struct {
			Model   string `json:"model"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			Usage struct {
				InputTokens  int64 `json:"input_tokens"`
				OutputTokens int64 `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return CompletionResponse{}, err
		}
		var sb strings.Builder
		for _, part := range out.Content {
			if part.Type == "text" {
				sb.WriteString(part.Text)
			}
		}
		return CompletionResponse{
			Text:         sb.String(),
			Model:        out.Model,
			InputTokens:  out.Usage.InputTokens,
			OutputTokens: out.Usage.OutputTokens,
			DurationMs:   time.Since(started).Milliseconds(),
		}, nil
	}

	// OpenAI-compatible (/chat/completions)
	endpoint := strings.TrimRight(req.BaseURL, "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	msgs := make([]map[string]string, 0, 2)
	if strings.TrimSpace(req.SystemPrompt) != "" {
		msgs = append(msgs, map[string]string{"role": "system", "content": req.SystemPrompt})
	}
	msgs = append(msgs, map[string]string{"role": "user", "content": req.Prompt})
	b, _ := json.Marshal(map[string]any{"model": req.Model, "messages": msgs})
	hreq, err := http.NewRequestWithContext(rCtx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return CompletionResponse{}, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	if req.APIKey != "" {
		hreq.Header.Set("Authorization", "Bearer "+req.APIKey)
	}
	resp, err := client.Do(hreq)
	if err != nil {
		return CompletionResponse{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return CompletionResponse{}, fmt.Errorf("openai-compat http %d: %s", resp.StatusCode, tailUTF8(string(raw), 400))
	}
	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return CompletionResponse{}, err
	}
	txt := ""
	if len(out.Choices) > 0 {
		txt = out.Choices[0].Message.Content
	}
	return CompletionResponse{
		Text:         txt,
		Model:        out.Model,
		InputTokens:  out.Usage.PromptTokens,
		OutputTokens: out.Usage.CompletionTokens,
		DurationMs:   time.Since(started).Milliseconds(),
	}, nil
}
