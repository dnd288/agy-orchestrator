package gate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agy-orchestrator/internal/agy"
	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/playbook"
)

func TestExprAndRouteEnv(t *testing.T) {
	qs := []playbook.DecisionQuestion{
		{ID: "ready", Kind: "noul"},
		{ID: "tier", Kind: "choice", Options: map[string]string{"fast": "Fast", "deep": "Deep"}},
	}
	ans, err := DecodeAnswerMap(qs, map[string]any{
		"ready": map[string]any{"value": 0.92, "confidence": 0.92},
		"tier":  map[string]any{"value": "deep", "confidence": 0.88},
	}, 0)
	if err != nil {
		t.Fatalf("DecodeAnswerMap: %v", err)
	}
	env, minConf := BuildRouteEnv(qs, ans)
	if minConf < 0.87 {
		t.Fatalf("unexpected minConf %.2f", minConf)
	}
	routes := []playbook.DecisionRoute{
		{When: `answers.ready == "yes" && ready >= 0.7 && answers.tier == "deep"`, Goto: "review_stage"},
		{Default: "retry_stage"},
	}
	chosen, err := EvaluateRoutes(routes, env)
	if err != nil {
		t.Fatalf("EvaluateRoutes: %v", err)
	}
	if chosen != "review_stage" {
		t.Fatalf("expected review_stage, got %s", chosen)
	}
}

func TestZeroKeyAgyDecisionEvaluatorWithMock(t *testing.T) {
	dir := t.TempDir()
	mockBin := filepath.Join(dir, "mock-agy")
	script := `#!/usr/bin/env bash
echo '{"event":"init","conversation_id":"sys1-conv-1","init":{"model":"gemini-4-hydrogen-low"}}'
echo '{"event":"result","result":{"conversation_id":"sys1-conv-1","status":"SUCCESS","response":"{\"answers\":{\"pass\":{\"value\":0.94,\"confidence\":0.94}}}","usage":{"input_tokens":120,"output_tokens":12}}}'
`
	if err := os.WriteFile(mockBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	eval := ResolveDecisionEvaluator(&config.Config{AgyBinary: mockBin}, agy.NewPodRunner(nil), "auto")
	if eval.Name() != "agy_decision" {
		t.Fatalf("expected agy_decision with 0 keys, got %s", eval.Name())
	}
	resp, err := eval.Evaluate(context.Background(), EvalRequest{
		State: "All 12 unit tests passed cleanly on HEAD.",
		Questions: []playbook.DecisionQuestion{
			{ID: "pass", Kind: "noul", Prompt: "Did checks pass?"},
		},
		Routes: []playbook.DecisionRoute{
			{When: `answers.pass == "yes"`, Goto: "proceed"},
			{Default: "retry"},
		},
	})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if resp.ChosenRoute != "proceed" {
		t.Fatalf("expected proceed, got %s", resp.ChosenRoute)
	}
}

func TestTurboSelectionAndDirectAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "deepseek-chat",
			"choices": []map[string]any{
				{"message": map[string]any{"content": "TURBO_OK"}},
			},
			"usage": map[string]any{"prompt_tokens": 20, "completion_tokens": 4},
		})
	}))
	defer srv.Close()

	client := NewDirectAPIClient()
	c := makeDirectCompleter(client, "deepseek_api", "openai_compatible", srv.URL, "sk-test", "deepseek-chat")
	txt, _, _, _, err := c.CompleteFn(context.Background(), "sys", "hi", 5*time.Second)
	if err != nil || txt != "TURBO_OK" {
		t.Fatalf("expected TURBO_OK, got %q (%v)", txt, err)
	}
	ev := ResolveDecisionEvaluator(&config.Config{JevAPIKey: "jev-k"}, nil, "auto")
	if ev.Name() != "jev" {
		t.Fatalf("expected jev when JevAPIKey set, got %s", ev.Name())
	}
}
