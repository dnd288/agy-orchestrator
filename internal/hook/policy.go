package hook

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	PolicyAPIVersion = "ao-hooks/v1"
	GitModeCommit    = "commit"
	GitModeLocalExcl = "local_excluded"
)

const (
	DefaultMaxStopRetries = 2
	MaxAllowedStopRetries = 5
	DefaultFormatTimeout  = 15
)

const (
	PreToolMatcher  = "edit_file|write_file|write_to_file|replace_file_content|multi_replace_file_content|run_command|invoke_subagent|swarm|mcp_agy-fast_fast_apply_edits|mcp_agy-fast_fast_run_checks"
	PostToolMatcher = "edit_file|write_file|write_to_file|replace_file_content|multi_replace_file_content|mcp_agy-fast_fast_apply_edits"
)

var DefaultProtectedPaths = []string{
	".env*",
	".ao/secrets.env",
	"*.pem",
	"*.key",
	".git/**",
}

var PodProtectedPaths = []string{
	".ao/secrets.env",
	".agents/hooks.json",
	".ao/hooks.yaml",
}

type FormatRule struct {
	Glob       string   `yaml:"glob,omitempty" json:"glob,omitempty"`
	Extensions []string `yaml:"extensions,omitempty" json:"extensions,omitempty"`
	Command    string   `yaml:"command" json:"command"`
	TimeoutSec int      `yaml:"timeout_sec,omitempty" json:"timeoutSec,omitempty"`
}

type ExternalToolRule struct {
	Name             string   `yaml:"name,omitempty" json:"name,omitempty"`
	CLI              string   `yaml:"cli,omitempty" json:"cli,omitempty"`
	MutatingPatterns []string `yaml:"mutating_patterns,omitempty" json:"mutatingPatterns,omitempty"`
}

type ProjectHookPolicy struct {
	Version                  string             `yaml:"version,omitempty" json:"version,omitempty"`
	GitMode                  string             `yaml:"git_mode,omitempty" json:"gitMode,omitempty"` // commit | local_excluded
	ProtectedPaths           []string           `yaml:"protected_paths,omitempty" json:"protectedPaths,omitempty"`
	AllowedPaths             []string           `yaml:"allowed_paths,omitempty" json:"allowedPaths,omitempty"`
	BlockDestructiveCommands *bool              `yaml:"block_destructive_commands,omitempty" json:"blockDestructiveCommands,omitempty"`
	ExtraBlockedCommands     []string           `yaml:"extra_blocked_commands,omitempty" json:"extraBlockedCommands,omitempty"`
	PostEditFormatters       []FormatRule       `yaml:"post_edit_formatters,omitempty" json:"postEditFormatters,omitempty"`
	FastVerifyCommands       []string           `yaml:"fast_verify_commands,omitempty" json:"fastVerifyCommands,omitempty"`
	RequireCleanGit          bool               `yaml:"require_clean_git,omitempty" json:"requireCleanGit,omitempty"`
	MaxStopRetries           int                `yaml:"max_stop_retries,omitempty" json:"maxStopRetries,omitempty"`
	ExternalTools            []ExternalToolRule `yaml:"external_tools,omitempty" json:"externalTools,omitempty"`
}

type PodRuntimePolicy struct {
	RoomID             string   `json:"roomId,omitempty"`
	RunID              string   `json:"runId,omitempty"`
	StageID            string   `json:"stageId,omitempty"`
	RoleID             string   `json:"roleId,omitempty"`
	PodTicketID        string   `json:"podTicketId,omitempty"`
	WorkDir            string   `json:"workDir,omitempty"`
	ReadOnly           bool     `json:"readOnly,omitempty"`
	AllowedPaths       []string `json:"allowedPaths,omitempty"`
	ProtectedPaths     []string `json:"protectedPaths,omitempty"`
	MaxSubagents       int      `json:"maxSubagents,omitempty"`
	SubagentPolicy     string   `json:"subagentPolicy,omitempty"` // hard | warn
	FastVerifyCommands []string `json:"fastVerifyCommands,omitempty"`
	RequireCleanGit    bool     `json:"requireCleanGit,omitempty"`
	MaxStopRetries     int      `json:"maxStopRetries,omitempty"`
	LogFile            string   `json:"logFile,omitempty"`
	StateFile          string   `json:"stateFile,omitempty"`
}

type EffectivePolicy struct {
	InPod                bool
	WorkDir              string
	ReadOnly             bool
	AllowedPaths         []string
	ProtectedPaths       []string
	BlockDestructive     bool
	ExtraBlockedCommands []string
	PostEditFormatters   []FormatRule
	FastVerifyCommands   []string
	RequireCleanGit      bool
	MaxStopRetries       int
	MaxSubagents         int
	SubagentPolicy       string
	ExternalTools        []ExternalToolRule
	LogFile              string
	StateFile            string
}

func (e EffectivePolicy) EffectiveMaxStopRetries() int {
	if e.MaxStopRetries <= 0 {
		return DefaultMaxStopRetries
	}
	if e.MaxStopRetries > MaxAllowedStopRetries {
		return MaxAllowedStopRetries
	}
	return e.MaxStopRetries
}

func ParsePolicyYAML(raw []byte) (ProjectHookPolicy, error) {
	var p ProjectHookPolicy
	if err := yaml.Unmarshal(raw, &p); err != nil {
		return p, fmt.Errorf("parse hooks policy YAML: %w", err)
	}
	if strings.TrimSpace(p.Version) == "" {
		p.Version = PolicyAPIVersion
	}
	if strings.TrimSpace(p.GitMode) == "" {
		p.GitMode = GitModeCommit
	}
	if err := ValidatePolicy(p); err != nil {
		return p, err
	}
	return p, nil
}

func ValidatePolicy(p ProjectHookPolicy) error {
	switch strings.TrimSpace(p.GitMode) {
	case "", GitModeCommit, GitModeLocalExcl:
	default:
		return fmt.Errorf("invalid hooks git_mode %q (expected commit|local_excluded)", p.GitMode)
	}
	if p.MaxStopRetries < 0 || p.MaxStopRetries > MaxAllowedStopRetries {
		return fmt.Errorf("max_stop_retries must be between 0 and %d", MaxAllowedStopRetries)
	}
	for i, r := range p.PostEditFormatters {
		if strings.TrimSpace(r.Command) == "" {
			return fmt.Errorf("post_edit_formatters[%d].command is required", i)
		}
		if r.TimeoutSec < 0 || r.TimeoutSec > 120 {
			return fmt.Errorf("post_edit_formatters[%d].timeout_sec must be between 0 and 120", i)
		}
	}
	return nil
}

func WritePodRuntimePolicy(path string, p PodRuntimePolicy) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

func RenderHooksJSON(_ ProjectHookPolicy) ([]byte, error) {
	doc := map[string]any{
		"ao-project-guard": map[string]any{
			"PreToolUse": []map[string]any{
				{
					"matcher": PreToolMatcher,
					"hooks": []map[string]any{
						{
							"type":    "command",
							"command": "command -v ao >/dev/null 2>&1 && ao hook pre-tool || echo '{}'",
							"timeout": 10,
						},
					},
				},
			},
			"PostToolUse": []map[string]any{
				{
					"matcher": PostToolMatcher,
					"hooks": []map[string]any{
						{
							"type":    "command",
							"command": "command -v ao >/dev/null 2>&1 && ao hook post-tool || echo '{}'",
							"timeout": 20,
						},
					},
				},
			},
			"Stop": []map[string]any{
				{
					"type":    "command",
					"command": "command -v ao >/dev/null 2>&1 && ao hook stop || echo '{}'",
					"timeout": 60,
				},
			},
		},
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func LoadEffectivePolicy(cwd string) (EffectivePolicy, bool, error) {
	baseRoot, basePolicy, hasBase := findProjectHookPolicy(cwd)

	var podPolicy PodRuntimePolicy
	hasPod := false
	if podFile := strings.TrimSpace(os.Getenv("AO_HOOK_POLICY_FILE")); podFile != "" {
		raw, err := os.ReadFile(podFile)
		if err != nil {
			return EffectivePolicy{}, false, fmt.Errorf("read AO_HOOK_POLICY_FILE: %w", err)
		}
		if err := json.Unmarshal(raw, &podPolicy); err != nil {
			return EffectivePolicy{}, false, fmt.Errorf("parse AO_HOOK_POLICY_FILE: %w", err)
		}
		hasPod = true
	}

	if !hasBase && !hasPod {
		return EffectivePolicy{}, false, nil
	}

	workDir := strings.TrimSpace(cwd)
	if hasPod && strings.TrimSpace(podPolicy.WorkDir) != "" {
		workDir = podPolicy.WorkDir
	} else if hasBase && baseRoot != "" {
		workDir = baseRoot
	}
	if abs, err := filepath.Abs(workDir); err == nil {
		workDir = abs
	}

	blockDestructive := true
	if hasBase && basePolicy.BlockDestructiveCommands != nil {
		blockDestructive = *basePolicy.BlockDestructiveCommands
	}

	eff := EffectivePolicy{
		InPod:                hasPod,
		WorkDir:              workDir,
		BlockDestructive:     blockDestructive,
		ExtraBlockedCommands: append([]string(nil), basePolicy.ExtraBlockedCommands...),
		PostEditFormatters:   append([]FormatRule(nil), basePolicy.PostEditFormatters...),
		ExternalTools:        append([]ExternalToolRule(nil), basePolicy.ExternalTools...),
		LogFile:              strings.TrimSpace(os.Getenv("AO_HOOK_LOG_FILE")),
	}

	protSet := map[string]bool{}
	var prot []string
	addProt := func(list []string) {
		for _, p := range list {
			p = strings.TrimSpace(p)
			if p != "" && !protSet[p] {
				protSet[p] = true
				prot = append(prot, p)
			}
		}
	}
	addProt(DefaultProtectedPaths)
	if hasBase {
		addProt(basePolicy.ProtectedPaths)
		eff.AllowedPaths = append([]string(nil), basePolicy.AllowedPaths...)
		eff.FastVerifyCommands = append([]string(nil), basePolicy.FastVerifyCommands...)
		eff.RequireCleanGit = basePolicy.RequireCleanGit
		eff.MaxStopRetries = basePolicy.MaxStopRetries
	}
	if hasPod {
		addProt(PodProtectedPaths)
		addProt(podPolicy.ProtectedPaths)
		eff.ReadOnly = eff.ReadOnly || podPolicy.ReadOnly
		if len(podPolicy.AllowedPaths) > 0 {
			eff.AllowedPaths = append([]string(nil), podPolicy.AllowedPaths...)
		}
		if len(podPolicy.FastVerifyCommands) > 0 {
			eff.FastVerifyCommands = append([]string(nil), podPolicy.FastVerifyCommands...)
		}
		eff.RequireCleanGit = eff.RequireCleanGit || podPolicy.RequireCleanGit
		if podPolicy.MaxStopRetries > 0 {
			eff.MaxStopRetries = podPolicy.MaxStopRetries
		}
		eff.MaxSubagents = podPolicy.MaxSubagents
		eff.SubagentPolicy = strings.TrimSpace(podPolicy.SubagentPolicy)
		if eff.SubagentPolicy == "" {
			eff.SubagentPolicy = "hard"
		}
		if strings.TrimSpace(podPolicy.LogFile) != "" {
			eff.LogFile = strings.TrimSpace(podPolicy.LogFile)
		}
		if strings.TrimSpace(podPolicy.StateFile) != "" {
			eff.StateFile = strings.TrimSpace(podPolicy.StateFile)
		}
		// Inside a Pod, always block destructive commands.
		eff.BlockDestructive = true
	}
	eff.ProtectedPaths = prot
	if eff.MaxStopRetries <= 0 {
		eff.MaxStopRetries = DefaultMaxStopRetries
	} else if eff.MaxStopRetries > MaxAllowedStopRetries {
		eff.MaxStopRetries = MaxAllowedStopRetries
	}
	return eff, true, nil
}

func findProjectHookPolicy(cwd string) (string, ProjectHookPolicy, bool) {
	dir := strings.TrimSpace(cwd)
	if dir == "" {
		dir, _ = os.Getwd()
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}

	cur := dir
	for {
		cand := filepath.Join(cur, ".ao", "hooks.yaml")
		if raw, err := os.ReadFile(cand); err == nil {
			if p, perr := ParsePolicyYAML(raw); perr == nil {
				return cur, p, true
			}
			// Malformed .ao/hooks.yaml -> fail open silently to avoid bricking tools.
			return cur, ProjectHookPolicy{}, false
		}
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return "", ProjectHookPolicy{}, false
}

func isGitWorkingTreeClean(workDir string) bool {
	if strings.TrimSpace(workDir) == "" {
		return true
	}
	if _, err := runGitQuick(workDir, "rev-parse", "--git-dir"); err != nil {
		return false // non-git repo: do not skip stop checks due to git status
	}
	out, err := runGitQuick(workDir, "status", "--porcelain", "-uall")
	if err != nil {
		return false
	}
	return strings.TrimSpace(out) == ""
}

func runGitQuick(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	return string(out), err
}
