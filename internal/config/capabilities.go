package config

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type CLICapability struct {
	Name       string `json:"name"`
	Available  bool   `json:"available"`
	Path       string `json:"path,omitempty"`
	AuthStatus string `json:"authStatus,omitempty"` // authenticated | unauthenticated | unknown
}

type MCPCapability struct {
	Name   string `json:"name"`
	Source string `json:"source"` // global | plugin:<dir> | project
}

type HostCapabilities struct {
	CLIs          []CLICapability `json:"clis"`
	MCPServers    []MCPCapability `json:"mcpServers"`
	RepoSignals   []string        `json:"repoSignals,omitempty"`
	HasHooksYAML  bool            `json:"hasHooksYaml"`
	HasHooksJSON  bool            `json:"hasHooksJson"`
	ExistingQueue []string        `json:"existingQueues,omitempty"`
	SecretKeysSet []string        `json:"secretKeysSet,omitempty"` // names only, never values
	HostEnvSet    []string        `json:"hostEnvSet,omitempty"`    // names only, never values
}

var probedCLIs = []string{
	"gh", "glab", "az", "jira", "acli", "jenkins-cli",
	"kubectl", "docker", "helm", "terraform",
	"curl", "jq", "yq",
	"go", "bun", "npm", "pnpm", "python3", "pytest", "cargo", "dotnet", "mvn", "gradle",
}

var repoSignalPaths = []string{
	"Jenkinsfile",
	".github/workflows",
	"azure-pipelines.yml",
	".gitlab-ci.yml",
	"Makefile",
	"Dockerfile",
	"docker-compose.yml",
	"openspec",
	"docs/prd",
}

var hostEnvPrefixes = []string{
	"GITHUB_TOKEN",
	"GH_TOKEN",
	"JIRA_",
	"CONFLUENCE_",
	"JENKINS_",
	"AZURE_",
}

// ProbeHostCapabilities scans host CLIs, MCP server names, repo CI signals, hooks, queues, and secret key NAMES (never values).
func ProbeHostCapabilities(repoPath string) HostCapabilities {
	caps := HostCapabilities{
		CLIs:       []CLICapability{},
		MCPServers: []MCPCapability{},
	}

	for _, name := range probedCLIs {
		item := CLICapability{Name: name}
		if path, err := exec.LookPath(name); err == nil {
			item.Available = true
			item.Path = path
			switch name {
			case "gh":
				item.AuthStatus = probeCLIAuth(path, "auth", "status")
			case "az":
				item.AuthStatus = probeCLIAuth(path, "account", "show", "-o", "none")
			case "glab":
				item.AuthStatus = probeCLIAuth(path, "auth", "status")
			}
		}
		caps.CLIs = append(caps.CLIs, item)
	}

	home, _ := os.UserHomeDir()
	if home != "" {
		caps.MCPServers = append(caps.MCPServers, readMCPServerNames(filepath.Join(home, ".gemini", "config", "mcp_config.json"), "global")...)
		pluginsDir := filepath.Join(home, ".gemini", "config", "plugins")
		if entries, err := os.ReadDir(pluginsDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				p := filepath.Join(pluginsDir, e.Name(), "mcp_config.json")
				caps.MCPServers = append(caps.MCPServers, readMCPServerNames(p, "plugin:"+e.Name())...)
			}
		}
	}

	if strings.TrimSpace(repoPath) != "" {
		caps.MCPServers = append(caps.MCPServers, readMCPServerNames(filepath.Join(repoPath, ".agents", "mcp_config.json"), "project")...)
		for _, rel := range repoSignalPaths {
			if _, err := os.Stat(filepath.Join(repoPath, filepath.FromSlash(rel))); err == nil {
				caps.RepoSignals = append(caps.RepoSignals, rel)
			}
		}
		if _, err := os.Stat(filepath.Join(repoPath, ".ao", "hooks.yaml")); err == nil {
			caps.HasHooksYAML = true
		}
		if _, err := os.Stat(filepath.Join(repoPath, ".agents", "hooks.json")); err == nil {
			caps.HasHooksJSON = true
		}
		if entries, err := os.ReadDir(filepath.Join(repoPath, ".ao", "queues")); err == nil {
			for _, e := range entries {
				if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
					caps.ExistingQueue = append(caps.ExistingQueue, e.Name())
				}
			}
			sort.Strings(caps.ExistingQueue)
		}
		if m, err := LoadProjectSecrets(repoPath); err == nil && len(m) > 0 {
			for k, v := range m {
				if strings.TrimSpace(v) != "" {
					caps.SecretKeysSet = append(caps.SecretKeysSet, k)
				}
			}
			sort.Strings(caps.SecretKeysSet)
		}
	}

	for _, kv := range os.Environ() {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		k := kv[:eq]
		v := strings.TrimSpace(kv[eq+1:])
		if v == "" {
			continue
		}
		for _, pre := range hostEnvPrefixes {
			if (strings.HasSuffix(pre, "_") && strings.HasPrefix(k, pre)) || k == pre {
				caps.HostEnvSet = append(caps.HostEnvSet, k)
				break
			}
		}
	}
	sort.Strings(caps.HostEnvSet)
	return caps
}

func probeCLIAuth(bin string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Run(); err == nil {
		return "authenticated"
	}
	if ctx.Err() != nil {
		return "unknown"
	}
	return "unauthenticated"
}

func readMCPServerNames(path, source string) []MCPCapability {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var root struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &root); err != nil || len(root.MCPServers) == 0 {
		return nil
	}
	names := make([]string, 0, len(root.MCPServers))
	for name := range root.MCPServers {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]MCPCapability, 0, len(names))
	for _, n := range names {
		out = append(out, MCPCapability{Name: n, Source: source})
	}
	return out
}
