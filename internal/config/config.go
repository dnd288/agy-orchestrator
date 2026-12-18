package config

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Port        int
	Bind        string
	Tailscale   bool
	TailscaleIP string

	DataDir      string
	DBPath       string
	SecretsPath  string
	AOHome       string
	PlaybooksDir string
	SkillsDir    string
	AgentsDir    string

	AgyBinary   string
	AgyBrainDir string
	HMACSecret  string
	SelfBinPath string

	// Optional Turbo API keys (System 1 / System 2 Direct API boost)
	JevAPIKey        string
	GeminiAPIKey     string
	DeepSeekAPIKey   string
	OpenAIAPIKey     string
	AnthropicAPIKey  string
	OpenRouterAPIKey string
	CustomOpenAIKey  string
	GitHubToken      string
	OtlpEndpoint     string
}

type ToolCheck struct {
	Name      string `json:"name"`
	Required  bool   `json:"required"`
	Available bool   `json:"available"`
	Path      string `json:"path,omitempty"`
	Note      string `json:"note,omitempty"`
}

type HealthReport struct {
	Status          string          `json:"status"`
	Tools           []ToolCheck     `json:"tools"`
	Agy             AgyHostStatus   `json:"agy"`
	System1Backend  string          `json:"system1Backend"`
	System2Backend  string          `json:"system2Backend"`
	EnvFlags        map[string]bool `json:"envFlags"`
	TailscaleIP     string          `json:"tailscaleIp,omitempty"`
	DBWritable      bool            `json:"dbWritable"`
	PlaybooksLoaded int             `json:"playbooksLoaded"`
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	if v == "" {
		return fallback
	}
	return v == "1" || v == "true" || v == "yes"
}

func DefaultAOHome() string {
	if v := strings.TrimSpace(os.Getenv("AO_HOME")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ".ao"
	}
	return filepath.Join(home, ".ao")
}

func DefaultAgyBrainDir() string {
	if v := strings.TrimSpace(os.Getenv("AO_AGY_BRAIN_DIR")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".gemini", "antigravity-cli", "brain")
}

func Load() (*Config, error) {
	dataDir := envOr("AO_DATA_DIR", "data")
	secretsPath := envOr("AO_SECRETS_PATH", filepath.Join(dataDir, "secrets.env"))
	LoadEnvFiles(false, ".env", secretsPath)

	port, err := strconv.Atoi(envOr("AO_PORT", "3095"))
	if err != nil || port <= 0 {
		port = 3095
	}
	aoHome := DefaultAOHome()
	selfBin, _ := os.Executable()

	cfg := &Config{
		Port:         port,
		Bind:         envOr("AO_BIND", "127.0.0.1"),
		Tailscale:    envBool("AO_TAILSCALE", false),
		TailscaleIP:  DetectTailscaleIP(),
		DataDir:      dataDir,
		DBPath:       envOr("AO_DB_PATH", filepath.Join(dataDir, "ao.db")),
		SecretsPath:  secretsPath,
		AOHome:       aoHome,
		PlaybooksDir: envOr("AO_PLAYBOOKS_DIR", filepath.Join(aoHome, "playbooks")),
		SkillsDir:    envOr("AO_SKILLS_DIR", filepath.Join(aoHome, "skills")),
		AgentsDir:    envOr("AO_AGENTS_DIR", filepath.Join(aoHome, "archetypes")),
		AgyBinary:    envOr("AO_AGY_BIN", "agy"),
		AgyBrainDir:  DefaultAgyBrainDir(),
		HMACSecret:   envOr("AO_HMAC_SECRET", "ao-dev-hmac-secret"),
		SelfBinPath:  selfBin,
	}
	cfg.RefreshFromEnv()
	return cfg, nil
}

func (c *Config) RefreshFromEnv() {
	if c == nil {
		return
	}
	c.JevAPIKey = envOr("TYPESAFE_JEV_API_KEY", "")
	c.GeminiAPIKey = envOr("GEMINI_API_KEY", envOr("GOOGLE_API_KEY", ""))
	c.DeepSeekAPIKey = envOr("DEEPSEEK_API_KEY", "")
	c.OpenAIAPIKey = envOr("OPENAI_API_KEY", "")
	c.AnthropicAPIKey = envOr("ANTHROPIC_API_KEY", "")
	c.OpenRouterAPIKey = envOr("OPENROUTER_API_KEY", "")
	c.CustomOpenAIKey = envOr("CUSTOM_OPENAI_API_KEY", "")
	c.GitHubToken = envOr("GITHUB_TOKEN", "")
	c.OtlpEndpoint = envOr("AO_OTLP_ENDPOINT", envOr("OTEL_EXPORTER_OTLP_ENDPOINT", ""))
	if b := strings.TrimSpace(os.Getenv("AO_AGY_BIN")); b != "" {
		c.AgyBinary = b
	}
	if bd := strings.TrimSpace(os.Getenv("AO_AGY_BRAIN_DIR")); bd != "" {
		c.AgyBrainDir = bd
	}
}

func (c *Config) CollectSecrets() []string {
	if c == nil {
		return nil
	}
	return []string{
		c.JevAPIKey,
		c.GeminiAPIKey,
		c.DeepSeekAPIKey,
		c.OpenAIAPIKey,
		c.AnthropicAPIKey,
		c.OpenRouterAPIKey,
		c.CustomOpenAIKey,
		c.GitHubToken,
		c.HMACSecret,
	}
}

func (c *Config) System1BackendLabel() string {
	switch {
	case strings.TrimSpace(c.JevAPIKey) != "":
		return "turbo:jev_api"
	case strings.TrimSpace(c.GeminiAPIKey) != "":
		return "turbo:gemini_decision"
	case strings.TrimSpace(c.DeepSeekAPIKey) != "":
		return "turbo:deepseek_api"
	default:
		return "zero-key:agy_decision"
	}
}

func (c *Config) System2BackendLabel() string {
	switch {
	case strings.TrimSpace(c.DeepSeekAPIKey) != "":
		return "turbo:deepseek_api"
	case strings.TrimSpace(c.OpenAIAPIKey) != "":
		return "turbo:openai_api"
	case strings.TrimSpace(c.AnthropicAPIKey) != "":
		return "turbo:anthropic_api"
	case strings.TrimSpace(c.OpenRouterAPIKey) != "":
		return "turbo:openrouter_api"
	default:
		return "zero-key:agy_light"
	}
}

func (c *Config) BuildHealthReport(dbWritable bool, playbooksCount int) HealthReport {
	home, _ := os.UserHomeDir()
	agySt := ProbeAgyHost(home, c.AgyBinary)
	checks := []ToolCheck{
		CheckBinary("git", "", true, "Core VCS & worktree scope guardrails"),
		{
			Name:      "agy",
			Required:  true,
			Available: agySt.Ready,
			Path:      agySt.BinaryPath,
			Note:      agySt.Reason,
		},
		CheckBinary("python3", "", false, "Python runtime for run_workflow helpers"),
		CheckBinary("gh", "", false, "GitHub CLI integration"),
	}
	envFlags := map[string]bool{
		"TYPESAFE_JEV_API_KEY":  strings.TrimSpace(c.JevAPIKey) != "",
		"GEMINI_API_KEY":        strings.TrimSpace(c.GeminiAPIKey) != "",
		"DEEPSEEK_API_KEY":      strings.TrimSpace(c.DeepSeekAPIKey) != "",
		"OPENAI_API_KEY":        strings.TrimSpace(c.OpenAIAPIKey) != "",
		"ANTHROPIC_API_KEY":     strings.TrimSpace(c.AnthropicAPIKey) != "",
		"OPENROUTER_API_KEY":    strings.TrimSpace(c.OpenRouterAPIKey) != "",
		"CUSTOM_OPENAI_API_KEY": strings.TrimSpace(c.CustomOpenAIKey) != "",
		"OTLP_CONFIGURED":       strings.TrimSpace(c.OtlpEndpoint) != "",
	}
	return HealthReport{
		Status:          "ok",
		Tools:           checks,
		Agy:             agySt,
		System1Backend:  c.System1BackendLabel(),
		System2Backend:  c.System2BackendLabel(),
		EnvFlags:        envFlags,
		TailscaleIP:     c.TailscaleIP,
		DBWritable:      dbWritable,
		PlaybooksLoaded: playbooksCount,
	}
}

func DetectTailscaleIP() string {
	if iface, err := net.InterfaceByName("tailscale0"); err == nil {
		if addrs, err := iface.Addrs(); err == nil {
			for _, a := range addrs {
				if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil {
					return ipnet.IP.To4().String()
				}
			}
		}
	}
	out, err := exec.Command("tailscale", "ip", "-4").Output()
	if err == nil {
		ip := strings.TrimSpace(strings.Split(string(out), "\n")[0])
		if net.ParseIP(ip) != nil {
			return ip
		}
	}
	return ""
}

func CheckBinary(name, explicitPath string, required bool, note string) ToolCheck {
	tc := ToolCheck{Name: name, Required: required, Note: note}
	if explicitPath != "" {
		if info, err := os.Stat(explicitPath); err == nil && !info.IsDir() {
			tc.Available = true
			tc.Path = explicitPath
			return tc
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		tc.Available = true
		tc.Path = p
		return tc
	}
	if home, herr := os.UserHomeDir(); herr == nil && strings.TrimSpace(home) != "" {
		candidates := []string{
			filepath.Join(home, ".local", "bin", name),
			filepath.Join(home, ".local", "share", "mise", "shims", name),
			filepath.Join(home, ".local", "state", "omarchy", "agent-accounts", "bin", name),
		}
		for _, cand := range candidates {
			if info, err := os.Stat(cand); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
				tc.Available = true
				tc.Path = cand
				return tc
			}
		}
	}
	tc.Available = false
	return tc
}

func (c *Config) MCPURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/mcp", c.Port)
}
