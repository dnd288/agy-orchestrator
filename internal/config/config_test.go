package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseAgyModelsOutput(t *testing.T) {
	raw := "\r⠋ Fetching available models...\r\ngemini-4-neon-high            Gemini 4 Neon (High)\nclaude-sonnet-5-5-high         Claude Sonnet 5.5 (High)\ngemini-pro-orchestrator-neon  Orchestrator (Neon)\n"
	models := ParseAgyModelsOutput(raw)
	if len(models) != 3 {
		t.Fatalf("expected 3 models, got %d (%+v)", len(models), models)
	}
	if models[0].ID != "gemini-4-neon-high" || models[0].Tier != "gemini" || !models[0].SupportsPlanner || !models[0].SupportsExecutor {
		t.Fatalf("unexpected model[0]: %+v", models[0])
	}
	if models[1].ID != "claude-sonnet-5-5-high" || models[1].Tier != "claude" || models[1].SupportsPlanner || !models[1].SupportsExecutor {
		t.Fatalf("unexpected model[1]: %+v", models[1])
	}
	if models[2].Tier != "orchestrator" || models[2].SupportsPlanner || models[2].SupportsExecutor {
		t.Fatalf("unexpected model[2] tier/capabilities: %+v", models[2])
	}
}

func TestDefaultModelsAndProbeOrchestratorDefaults(t *testing.T) {
	defaults := DefaultAgyModels()
	hasCarbonOrch := false
	hasHelium := false
	for _, m := range defaults {
		if m.ID == "gemini-pro-orchestrator" && m.Tier == "orchestrator" {
			hasCarbonOrch = true
		}
		if m.ID == "gemini-helium-high" && m.SupportsExecutor && !m.SupportsPlanner {
			hasHelium = true
		}
	}
	if !hasCarbonOrch || !hasHelium {
		t.Fatalf("expected gemini-pro-orchestrator and gemini-helium-high in DefaultAgyModels: %+v", defaults)
	}

	tmp := t.TempDir()
	cliDir := filepath.Join(tmp, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := `{"model":"Orchestrator (Neon)","orchestrator":{"planner":"Gemini Neon (XHigh)","executor":"Gemini Hydrogen (XHigh)"}}`
	if err := os.WriteFile(filepath.Join(cliDir, "settings.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	got := ProbeAgyOrchestratorDefaults(tmp)
	if got.Model != "Orchestrator (Neon)" || got.Planner != "Gemini Neon (XHigh)" || got.Executor != "Gemini Hydrogen (XHigh)" {
		t.Fatalf("unexpected ProbeAgyOrchestratorDefaults: %+v", got)
	}
}

func TestSecretsSaveAndLoad(t *testing.T) {
	tmp := t.TempDir()
	secPath := filepath.Join(tmp, "secrets.env")
	t.Cleanup(func() { _ = os.Unsetenv("DEEPSEEK_API_KEY") })

	if err := SaveSecretsFile(secPath, map[string]string{"DEEPSEEK_API_KEY": "sk-test-123456"}, nil); err != nil {
		t.Fatalf("SaveSecretsFile failed: %v", err)
	}
	entries, err := ParseEnvFile(secPath)
	if err != nil {
		t.Fatalf("ParseEnvFile failed: %v", err)
	}
	if entries["DEEPSEEK_API_KEY"] != "sk-test-123456" {
		t.Fatalf("expected key preserved, got %+v", entries)
	}
	cfg := &Config{SecretsPath: secPath, DeepSeekAPIKey: "sk-test-123456"}
	if got := cfg.System2BackendLabel(); got != "turbo:deepseek_api" {
		t.Fatalf("expected turbo:deepseek_api, got %s", got)
	}
	if err := SaveSecretsFile(secPath, nil, []string{"DEEPSEEK_API_KEY"}); err != nil {
		t.Fatalf("SaveSecretsFile clear failed: %v", err)
	}
	cfg.RefreshFromEnv()
	if got := cfg.System2BackendLabel(); got != "zero-key:agy_light" {
		t.Fatalf("expected zero-key:agy_light after clear, got %s", got)
	}
}

func TestProbeAgyHostTempHome(t *testing.T) {
	tmp := t.TempDir()
	fakeBin := filepath.Join(tmp, "agy")
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\necho 'not running'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	credDir := filepath.Join(tmp, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(credDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(credDir, "antigravity-oauth-token"), []byte("tok_abc"), 0o600); err != nil {
		t.Fatal(err)
	}

	st := ProbeAgyHost(tmp, fakeBin)
	if !st.BinaryFound || !st.Authenticated || !st.Ready {
		t.Fatalf("expected Ready=true, got %+v", st)
	}
	if st.SharedServerAlive {
		t.Fatalf("expected SharedServerAlive=false when script exits 1")
	}
}
