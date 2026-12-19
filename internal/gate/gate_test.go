package gate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	defEval := NewAgyDecisionEvaluator(nil, "", "")
	if defEval.Model != "gemini-helium-low" {
		t.Fatalf("expected default AgyDecisionEvaluator model gemini-helium-low, got %q", defEval.Model)
	}
	dir := t.TempDir()
	mockBin := filepath.Join(dir, "mock-agy")
	script := `#!/usr/bin/env bash
echo '{"event":"init","conversation_id":"sys1-conv-1","init":{"model":"gemini-helium-low"}}'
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

func TestWatchJSONDedupeAndTriggerExpressions(t *testing.T) {
	raw1 := `{"reviews":[{"id":"rev_1","body":"nit"}],"statusCheckRollup":{"state":"PENDING"}}`
	p1, ok := ParseWatchPayload(raw1)
	if !ok {
		t.Fatalf("expected JSON parse success")
	}
	entries1, hash1 := ExtractWatchItems(p1, "reviews.#.id")
	new1, seen1, changed1 := DiffWatchEntries(entries1, nil, "", hash1)
	if !changed1 || len(new1) != 1 || len(seen1) != 1 {
		t.Fatalf("poll 1 unexpected diff: new=%d seen=%d changed=%v", len(new1), len(seen1), changed1)
	}
	env1 := BuildWatchEvalEnv(p1, new1, []any{entries1[0].Item}, 1, 0, changed1, raw1)
	trig1, err := EvaluateWatchTrigger("len(new_items) > 0 || statusCheckRollup.state == 'FAILURE'", env1)
	if err != nil || !trig1 {
		t.Fatalf("expected trigger true on poll 1, got trig=%v err=%v", trig1, err)
	}

	// Poll 2 with identical review must dedupe to 0 new items
	entries2, hash2 := ExtractWatchItems(p1, "reviews.#.id")
	new2, seen2, changed2 := DiffWatchEntries(entries2, seen1, hash1, hash2)
	if changed2 || len(new2) != 0 || len(seen2) != 1 {
		t.Fatalf("poll 2 expected dedupe, got new=%d changed=%v", len(new2), changed2)
	}
	env2 := BuildWatchEvalEnv(p1, new2, []any{entries2[0].Item}, 2, 0, changed2, raw1)
	trig2, err := EvaluateWatchTrigger("len(new_items) > 0 || statusCheckRollup.state == 'FAILURE'", env2)
	if err != nil || trig2 {
		t.Fatalf("expected trigger false on duplicate poll 2, got trig=%v err=%v", trig2, err)
	}

	// Poll 3 with CI FAILURE and no new reviews must still trigger via statusCheckRollup.state
	raw3 := `{"reviews":[{"id":"rev_1","body":"nit"}],"statusCheckRollup":{"state":"FAILURE"}}`
	p3, _ := ParseWatchPayload(raw3)
	entries3, hash3 := ExtractWatchItems(p3, "reviews.#.id")
	new3, _, changed3 := DiffWatchEntries(entries3, seen2, hash2, hash3)
	env3 := BuildWatchEvalEnv(p3, new3, []any{entries3[0].Item}, 3, 0, changed3, raw3)
	trig3, err := EvaluateWatchTrigger("len(new_items) > 0 || (exists(reviews.0.id) && statusCheckRollup.state == 'FAILURE')", env3)
	if err != nil || !trig3 {
		t.Fatalf("expected trigger true on FAILURE, got trig=%v err=%v", trig3, err)
	}

	// NDJSON + contains() check
	ndjson := "{\"id\":\"a1\",\"tags\":[\"ci\",\"urgent\"]}\n{\"id\":\"a2\",\"tags\":[\"docs\"]}\n"
	pND, ok := ParseWatchPayload(ndjson)
	if !ok {
		t.Fatalf("expected NDJSON parse success")
	}
	entriesND, _ := ExtractWatchItems(pND, "#.id")
	if len(entriesND) != 2 {
		t.Fatalf("expected 2 NDJSON entries, got %d", len(entriesND))
	}
	envND := BuildWatchEvalEnv(pND, []any{entriesND[0].Item}, nil, 1, 0, true, ndjson)
	okContains, err := EvaluateWatchTrigger("contains(new_items.0.tags, 'urgent')", envND)
	if err != nil || !okContains {
		t.Fatalf("expected contains() true, got %v (%v)", okContains, err)
	}
}

func TestEvaluateHITLTriageZeroKeyAndTurbo(t *testing.T) {
	dir := t.TempDir()
	mockBin := filepath.Join(dir, "mock-agy")
	script := `#!/usr/bin/env bash
echo '{"event":"init","conversation_id":"sys1-hitl-1","init":{"model":"gemini-helium-low"}}'
echo '{"event":"result","result":{"conversation_id":"sys1-hitl-1","status":"SUCCESS","response":"{\"decision\":\"AUTO_ANSWER\",\"confidence\":0.92,\"answer\":\"Use pure-Go SQLite WAL\",\"evidence_quote\":\"SHARED_CONTEXT.md:L14 - All local state must use pure-Go SQLite WAL\",\"risk_reason\":\"\"}","usage":{"input_tokens":80,"output_tokens":24}}}'
`
	if err := os.WriteFile(mockBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := EvaluateHITLTriage(context.Background(), &config.Config{AgyBinary: mockBin}, agy.NewPodRunner(nil), HITLTriageRequest{
		Title:         "Storage backend",
		Question:      "Which SQLite driver should we use?",
		ImpactLevel:   "low",
		ParentContext: "SHARED_CONTEXT.md:L14 - All local state must use pure-Go SQLite WAL",
	})
	if err != nil {
		t.Fatalf("EvaluateHITLTriage failed: %v", err)
	}
	if res.Decision != "AUTO_ANSWER" || res.Confidence < 0.9 || !strings.Contains(res.EvidenceQuote, "SHARED_CONTEXT.md:L14") {
		t.Fatalf("unexpected HITL triage result: %+v", res)
	}
}
