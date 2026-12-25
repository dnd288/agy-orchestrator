package config

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type SettingSpec struct {
	Key       string `json:"key"`
	Group     string `json:"group"` // system1_turbo | system2_turbo | telemetry
	Label     string `json:"label"`
	Hint      string `json:"hint"`
	IsSecret  bool   `json:"isSecret"`
	InputType string `json:"inputType"` // password | text
}

type SettingStatus struct {
	Key         string `json:"key"`
	Group       string `json:"group"`
	Label       string `json:"label"`
	Hint        string `json:"hint"`
	IsSecret    bool   `json:"isSecret"`
	InputType   string `json:"inputType"`
	IsSet       bool   `json:"isSet"`
	MaskedValue string `json:"maskedValue,omitempty"`
	Value       string `json:"value,omitempty"`
}

var builtinSettingsSpecs = []SettingSpec{
	{
		Key:       "TYPESAFE_JEV_API_KEY",
		Group:     "system1_turbo",
		Label:     "TypeSafe Jev API Key (System 1 Turbo)",
		Hint:      "Optional fast System 1 router via noul/choice/score (~$0.042/1M input). Leave empty for Zero-Key agy_decision.",
		IsSecret:  true,
		InputType: "password",
	},
	{
		Key:       "GEMINI_API_KEY",
		Group:     "system1_turbo",
		Label:     "Google Gemini API Key (System 1 Decision API)",
		Hint:      "Optional System 1 Gemini Decision backend (gemini-decision-2). Leave empty for Zero-Key agy_decision.",
		IsSecret:  true,
		InputType: "password",
	},
	{
		Key:       "DEEPSEEK_API_KEY",
		Group:     "system2_turbo",
		Label:     "DeepSeek API Key (System 2 Turbo)",
		Hint:      "Optional direct streaming API for System 2 Orchestrator & @pm Shared Context curator.",
		IsSecret:  true,
		InputType: "password",
	},
	{
		Key:       "OPENAI_API_KEY",
		Group:     "system2_turbo",
		Label:     "OpenAI API Key (System 2 Turbo)",
		Hint:      "Optional direct OpenAI streaming backend for System 2 Orchestrator.",
		IsSecret:  true,
		InputType: "password",
	},
	{
		Key:       "ANTHROPIC_API_KEY",
		Group:     "system2_turbo",
		Label:     "Anthropic API Key (System 2 Turbo)",
		Hint:      "Optional direct Anthropic backend for System 2 Orchestrator.",
		IsSecret:  true,
		InputType: "password",
	},
	{
		Key:       "OPENROUTER_API_KEY",
		Group:     "system2_turbo",
		Label:     "OpenRouter API Key (System 2 Turbo)",
		Hint:      "Optional OpenRouter streaming backend for System 2 Orchestrator.",
		IsSecret:  true,
		InputType: "password",
	},
	{
		Key:       "AO_OTLP_ENDPOINT",
		Group:     "telemetry",
		Label:     "OTLP Trace Export Endpoint",
		Hint:      "Optional OTLP/HTTP collector URL (e.g. http://127.0.0.1:4318) to mirror ao trace spans.",
		IsSecret:  false,
		InputType: "text",
	},
}

func KnownSettingsSpecs(cfg *Config) []SettingSpec {
	specs := make([]SettingSpec, 0, len(builtinSettingsSpecs)+4)
	seen := make(map[string]bool, len(builtinSettingsSpecs)+4)
	for _, s := range builtinSettingsSpecs {
		specs = append(specs, s)
		seen[s.Key] = true
	}
	if cfg != nil && cfg.SecretsPath != "" {
		if m, err := ParseEnvFile(cfg.SecretsPath); err == nil {
			var extras []string
			for k := range m {
				if !seen[k] && isAllowedSettingKey(k) {
					seen[k] = true
					extras = append(extras, k)
				}
			}
			sort.Strings(extras)
			for _, k := range extras {
				specs = append(specs, SettingSpec{
					Key:       k,
					Group:     "system2_turbo",
					Label:     k,
					Hint:      "Custom key from secrets.env",
					IsSecret:  looksLikeSecretKey(k),
					InputType: inputTypeForKey(k),
				})
			}
		}
	}
	return specs
}

func BuildSettingsStatuses(cfg *Config) []SettingStatus {
	specs := KnownSettingsSpecs(cfg)
	out := make([]SettingStatus, 0, len(specs))
	for _, sp := range specs {
		val := strings.TrimSpace(os.Getenv(sp.Key))
		isSet := val != ""
		st := SettingStatus{
			Key:       sp.Key,
			Group:     sp.Group,
			Label:     sp.Label,
			Hint:      sp.Hint,
			IsSecret:  sp.IsSecret,
			InputType: sp.InputType,
			IsSet:     isSet,
		}
		if isSet {
			if sp.IsSecret {
				st.MaskedValue = MaskSecret(val)
			} else {
				st.Value = val
			}
		}
		out = append(out, st)
	}
	return out
}

func isAllowedSettingKey(k string) bool {
	if k == "" {
		return false
	}
	for _, r := range k {
		if !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
			return false
		}
	}
	return true
}

func looksLikeSecretKey(k string) bool {
	u := strings.ToUpper(k)
	return strings.Contains(u, "KEY") || strings.Contains(u, "TOKEN") || strings.Contains(u, "SECRET") || strings.Contains(u, "PASSWORD")
}

func inputTypeForKey(k string) string {
	if looksLikeSecretKey(k) {
		return "password"
	}
	return "text"
}

func MaskSecret(val string) string {
	v := strings.TrimSpace(val)
	if v == "" {
		return ""
	}
	runes := []rune(v)
	if len(runes) <= 8 {
		return "••••"
	}
	return string(runes[:4]) + "…" + string(runes[len(runes)-4:])
}

func ParseEnvFile(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	out := make(map[string]string)
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if key != "" {
			out[key] = val
		}
	}
	return out, scanner.Err()
}

func LoadEnvFiles(overrideExisting bool, paths ...string) map[string]string {
	merged := make(map[string]string)
	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			continue
		}
		entries, err := ParseEnvFile(p)
		if err != nil {
			continue
		}
		for k, v := range entries {
			merged[k] = v
		}
	}
	for k, v := range merged {
		if !overrideExisting && strings.TrimSpace(os.Getenv(k)) != "" {
			continue
		}
		_ = os.Setenv(k, v)
	}
	return merged
}

func SaveSecretsFile(path string, updates map[string]string, clearKeys []string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("secrets path cannot be empty")
	}
	existing, err := ParseEnvFile(path)
	if err != nil {
		return fmt.Errorf("read existing secrets %s: %w", path, err)
	}
	for _, k := range clearKeys {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		delete(existing, k)
		_ = os.Unsetenv(k)
	}
	for k, v := range updates {
		k = strings.TrimSpace(k)
		if !isAllowedSettingKey(k) {
			return fmt.Errorf("invalid setting key %q (allowed: A-Z, 0-9, _)", k)
		}
		clean := strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(v), "\r", ""), "\n", "")
		if clean == "" {
			continue
		}
		existing[k] = clean
		_ = os.Setenv(k, clean)
	}

	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("mkdir secrets dir: %w", err)
		}
	}
	keys := make([]string, 0, len(existing))
	for k := range existing {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var buf strings.Builder
	buf.WriteString("# agy-orchestrator (ao) optional Turbo API & telemetry keys (mode 0600)\n")
	for _, k := range keys {
		val := strings.ReplaceAll(existing[k], `"`, `\"`)
		if strings.ContainsAny(val, " \t#\"'") {
			buf.WriteString(fmt.Sprintf("%s=\"%s\"\n", k, val))
		} else {
			buf.WriteString(fmt.Sprintf("%s=%s\n", k, val))
		}
	}

	tmp, err := os.CreateTemp(dir, ".secrets-*.env")
	if err != nil {
		return fmt.Errorf("create temp secrets file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.WriteString(buf.String()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename secrets file: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	cleanup = false
	return nil
}

// LoadProjectSecrets reads project-local <repoPath>/.ao/secrets.env without mutating process env.
func LoadProjectSecrets(repoPath string) (map[string]string, error) {
	repoPath = strings.TrimSpace(repoPath)
	if repoPath == "" {
		return map[string]string{}, nil
	}
	path := filepath.Join(repoPath, ".ao", "secrets.env")
	return ParseEnvFile(path)
}

// EnsureProjectSecretsTemplate creates a mode-0600 <repoPath>/.ao/secrets.env placeholder file only if absent.
func EnsureProjectSecretsTemplate(repoPath string, keys []string) (string, bool, error) {
	repoPath = strings.TrimSpace(repoPath)
	if repoPath == "" {
		return "", false, nil
	}
	path := filepath.Join(repoPath, ".ao", "secrets.env")
	if _, err := os.Stat(path); err == nil {
		return path, false, nil
	} else if !os.IsNotExist(err) {
		return path, false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return path, false, err
	}
	var buf strings.Builder
	buf.WriteString("# Project-local secrets for agy-orchestrator (ao) — ALWAYS gitignored (mode 0600)\n")
	buf.WriteString("# Values listed here are auto-redacted from traces/UI and injected ONLY into roles declaring env_vars.\n")
	seen := map[string]bool{}
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k == "" || seen[k] || !isAllowedSettingKey(k) {
			continue
		}
		seen[k] = true
		buf.WriteString("# " + k + "=\n")
	}
	if err := os.WriteFile(path, []byte(buf.String()), 0o600); err != nil {
		return path, false, err
	}
	return path, true, nil
}
