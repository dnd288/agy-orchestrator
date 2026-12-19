package config

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type AgyModelInfo struct {
	ID               string `json:"id"`
	Label            string `json:"label"`
	Tier             string `json:"tier,omitempty"` // gemini | claude | orchestrator
	SupportsPlanner  bool   `json:"supportsPlanner,omitempty"`
	SupportsExecutor bool   `json:"supportsExecutor,omitempty"`
}

type AgyOrchestratorDefaults struct {
	Model    string `json:"model,omitempty"`
	Planner  string `json:"planner,omitempty"`
	Executor string `json:"executor,omitempty"`
}

type AgyHostStatus struct {
	BinaryFound       bool   `json:"binaryFound"`
	BinaryPath        string `json:"binaryPath,omitempty"`
	Authenticated     bool   `json:"authenticated"`
	Ready             bool   `json:"ready"`
	SharedServerAlive bool   `json:"sharedServerAlive"`
	MCPConfigured     bool   `json:"mcpConfigured"`
	BuilderInstalled  bool   `json:"builderInstalled"`
	Reason            string `json:"reason"`
}

var defaultAgyModels = []AgyModelInfo{
	{ID: "gemini-4-neon-high", Label: "Gemini Neon (High)"},
	{ID: "gemini-4-neon-xhigh", Label: "Gemini Neon (XHigh)"},
	{ID: "gemini-4-neon-medium", Label: "Gemini Neon (Medium)"},
	{ID: "gemini-4-neon-low", Label: "Gemini Neon (Low)"},
	{ID: "gemini-4-carbon-high", Label: "Gemini Carbon (High)"},
	{ID: "gemini-4-carbon-medium", Label: "Gemini Carbon (Medium)"},
	{ID: "gemini-4-carbon-low", Label: "Gemini Carbon (Low)"},
	{ID: "gemini-helium-high", Label: "Gemini Helium (High)"},
	{ID: "gemini-helium-xhigh", Label: "Gemini Helium (XHigh)"},
	{ID: "gemini-helium-medium", Label: "Gemini Helium (Medium)"},
	{ID: "gemini-helium-low", Label: "Gemini Helium (Low)"},
	{ID: "gemini-4-hydrogen-high", Label: "Gemini Hydrogen (High)"},
	{ID: "gemini-4-hydrogen-xhigh", Label: "Gemini Hydrogen (XHigh)"},
	{ID: "gemini-4-hydrogen-medium", Label: "Gemini Hydrogen (Medium)"},
	{ID: "gemini-4-hydrogen-low", Label: "Gemini Hydrogen (Low)"},
	{ID: "gemini-pro-orchestrator-neon", Label: "Orchestrator (Neon)"},
	{ID: "gemini-pro-orchestrator", Label: "Orchestrator (Carbon)"},
	{ID: "claude-opus-5-5-high", Label: "Claude Opus 5.5 (High)"},
	{ID: "claude-opus-5-5-medium", Label: "Claude Opus 5.5 (Medium)"},
	{ID: "claude-opus-5-5-low", Label: "Claude Opus 5.5 (Low)"},
	{ID: "claude-sonnet-5-5-high", Label: "Claude Sonnet 5.5 (High)"},
	{ID: "claude-sonnet-5-5-medium", Label: "Claude Sonnet 5.5 (Medium)"},
	{ID: "claude-sonnet-5-5-low", Label: "Claude Sonnet 5.5 (Low)"},
}

var (
	serverProbeMu     sync.Mutex
	serverProbeAt     time.Time
	serverProbeBin    string
	serverProbeResult bool
)

// IsOrchestratorModel reports whether a model ID or label selects Antigravity Orchestrator mode.
func IsOrchestratorModel(model string) bool {
	return strings.Contains(strings.ToLower(strings.TrimSpace(model)), "orchestrator")
}

func classifyModelCapabilities(id string) (tier string, supportsPlanner bool, supportsExecutor bool) {
	low := strings.ToLower(strings.TrimSpace(id))
	switch {
	case strings.Contains(low, "claude"):
		tier = "claude"
	case strings.Contains(low, "orchestrator"):
		tier = "orchestrator"
	default:
		tier = "gemini"
	}
	if !strings.Contains(low, "orchestrator") {
		supportsPlanner = strings.Contains(low, "neon") || strings.Contains(low, "carbon") || strings.Contains(low, "opus")
		supportsExecutor = strings.Contains(low, "helium") || strings.Contains(low, "hydrogen") || strings.Contains(low, "neon") || strings.Contains(low, "sonnet")
	}
	return tier, supportsPlanner, supportsExecutor
}

// DefaultAgyModels returns the built-in fallback Antigravity model catalog.
func DefaultAgyModels() []AgyModelInfo {
	out := make([]AgyModelInfo, len(defaultAgyModels))
	for i, m := range defaultAgyModels {
		tier, planner, executor := classifyModelCapabilities(m.ID)
		m.Tier = tier
		m.SupportsPlanner = planner
		m.SupportsExecutor = executor
		out[i] = m
	}
	return out
}

// ProbeAgyOrchestratorDefaults reads read-only Orchestrator defaults from ~/.gemini/antigravity-cli/settings.json.
func ProbeAgyOrchestratorDefaults(home string) AgyOrchestratorDefaults {
	if strings.TrimSpace(home) == "" {
		home, _ = os.UserHomeDir()
	}
	if strings.TrimSpace(home) == "" {
		return AgyOrchestratorDefaults{}
	}
	settingsPath := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		return AgyOrchestratorDefaults{}
	}
	var parsed struct {
		Model        string `json:"model"`
		Orchestrator struct {
			Planner  string `json:"planner"`
			Executor string `json:"executor"`
		} `json:"orchestrator"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return AgyOrchestratorDefaults{}
	}
	return AgyOrchestratorDefaults{
		Model:    strings.TrimSpace(parsed.Model),
		Planner:  strings.TrimSpace(parsed.Orchestrator.Planner),
		Executor: strings.TrimSpace(parsed.Orchestrator.Executor),
	}
}

// ProbeAgySharedServer checks whether `agy server status` reports a running shared server, caching for 15s.
func ProbeAgySharedServer(ctx context.Context, binaryPath string) bool {
	if strings.TrimSpace(binaryPath) == "" {
		return false
	}
	serverProbeMu.Lock()
	if serverProbeBin == binaryPath && time.Since(serverProbeAt) < 15*time.Second {
		res := serverProbeResult
		serverProbeMu.Unlock()
		return res
	}
	serverProbeMu.Unlock()

	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, binaryPath, "server", "status")
	out, err := cmd.CombinedOutput()
	low := strings.ToLower(string(out))
	alive := err == nil && (strings.Contains(low, "running") || strings.Contains(low, "pid") || strings.Contains(low, "listening") || !strings.Contains(low, "not running"))

	serverProbeMu.Lock()
	serverProbeBin = binaryPath
	serverProbeAt = time.Now()
	serverProbeResult = alive
	serverProbeMu.Unlock()
	return alive
}

// ProbeAgyHost inspects `agy` installation, credentials, shared server, MCP config, and `ao-builder` presence.
func ProbeAgyHost(home, binHint string) AgyHostStatus {
	if strings.TrimSpace(home) == "" {
		home, _ = os.UserHomeDir()
	}
	if strings.TrimSpace(binHint) == "" {
		binHint = "agy"
	}
	chk := CheckBinary("agy", binHint, true, "Antigravity CLI")
	if !chk.Available && binHint != "agy" {
		chk = CheckBinary("agy", "", true, "Antigravity CLI")
	}

	st := AgyHostStatus{
		BinaryFound: chk.Available,
		BinaryPath:  chk.Path,
	}

	mcpPath := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	if raw, err := os.ReadFile(mcpPath); err == nil {
		st.MCPConfigured = strings.Contains(string(raw), `"ao"`)
	}
	builderPath := filepath.Join(home, ".gemini", "config", "agents", "ao-builder", "agent.md")
	if nonEmptyFile(builderPath) {
		st.BuilderInstalled = true
	}

	if !st.BinaryFound {
		st.Reason = "agy binary not found in PATH"
		return st
	}

	for _, rel := range []string{
		filepath.Join(".gemini", "antigravity-cli", "antigravity-oauth-token"),
		filepath.Join(".gemini", "antigravity-cli", "credentials.json"),
	} {
		if nonEmptyFile(filepath.Join(home, rel)) {
			st.Authenticated = true
			st.Reason = fmt.Sprintf("authenticated (~/%s)", rel)
			break
		}
	}
	if !st.Authenticated && strings.TrimSpace(os.Getenv("ANTIGRAVITY_API_KEY")) != "" {
		st.Authenticated = true
		st.Reason = "authenticated (ANTIGRAVITY_API_KEY)"
	}
	if !st.Authenticated {
		st.Reason = "not logged in (run `agy login`)"
	}
	st.Ready = st.BinaryFound && st.Authenticated
	if st.Ready {
		st.SharedServerAlive = ProbeAgySharedServer(context.Background(), st.BinaryPath)
	}
	return st
}

// ParseAgyModelsOutput parses stdout lines from `agy models`, ignoring terminal spinner lines.
func ParseAgyModelsOutput(raw string) []AgyModelInfo {
	var out []AgyModelInfo
	seen := map[string]bool{}
	normalized := strings.ReplaceAll(raw, "\r", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		clean := strings.TrimSpace(line)
		fields := strings.Fields(clean)
		if len(fields) == 0 {
			continue
		}
		id := strings.TrimSpace(fields[0])
		if !isLikelyModelID(id) {
			continue
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		label := strings.TrimSpace(strings.TrimPrefix(clean, id))
		if label == "" {
			label = id
		}
		tier, planner, executor := classifyModelCapabilities(id)
		out = append(out, AgyModelInfo{
			ID:               id,
			Label:            label,
			Tier:             tier,
			SupportsPlanner:  planner,
			SupportsExecutor: executor,
		})
	}
	return out
}

func isLikelyModelID(s string) bool {
	if s == "" {
		return false
	}
	low := strings.ToLower(s)
	if low == "fetching" || low == "available" || low == "models" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i == 0 && !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return false
		}
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == ':') {
			return false
		}
	}
	return strings.ContainsAny(s, "-_.")
}

// DiscoverAgyModels queries live `agy models` on host and falls back to built-in catalog on error.
func DiscoverAgyModels(ctx context.Context, binHint string) ([]AgyModelInfo, bool) {
	if strings.TrimSpace(binHint) == "" {
		binHint = "agy"
	}
	chk := CheckBinary("agy", binHint, false, "")
	if !chk.Available {
		return DefaultAgyModels(), false
	}
	qCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	out, err := exec.CommandContext(qCtx, chk.Path, "models").Output()
	if err != nil {
		return DefaultAgyModels(), false
	}
	parsed := ParseAgyModelsOutput(string(out))
	if len(parsed) == 0 {
		return DefaultAgyModels(), false
	}
	return parsed, true
}

func nonEmptyFile(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}
