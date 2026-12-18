package setup

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agy-orchestrator/internal/catalog"
)

type InstallPlan struct {
	Home       string `json:"home"`
	AOHome     string `json:"aoHome"`
	Port       int    `json:"port"`
	Transport  string `json:"transport"` // http | stdio
	BinaryPath string `json:"binaryPath"`
	DryRun     bool   `json:"dryRun"`
}

type ActionResult struct {
	Target string `json:"target"`
	Action string `json:"action"`
	Detail string `json:"detail"`
	DryRun bool   `json:"dryRun"`
}

type ApplyResult struct {
	MCPURL  string         `json:"mcpUrl"`
	Actions []ActionResult `json:"actions"`
}

func (p InstallPlan) MCPURL() string {
	port := p.Port
	if port <= 0 {
		port = 3095
	}
	return fmt.Sprintf("http://127.0.0.1:%d/mcp", port)
}

func Apply(plan InstallPlan) (ApplyResult, error) {
	if strings.TrimSpace(plan.Home) == "" {
		plan.Home, _ = os.UserHomeDir()
	}
	if strings.TrimSpace(plan.AOHome) == "" {
		plan.AOHome = filepath.Join(plan.Home, ".ao")
	}
	if plan.Port <= 0 {
		plan.Port = 3095
	}
	if strings.TrimSpace(plan.Transport) == "" {
		plan.Transport = "http"
	}
	if strings.TrimSpace(plan.BinaryPath) == "" {
		if exe, err := os.Executable(); err == nil {
			plan.BinaryPath = exe
		} else {
			plan.BinaryPath = "ao"
		}
	}

	res := ApplyResult{MCPURL: plan.MCPURL()}

	// 1. Safely merge `mcpServers.ao` into ~/.gemini/config/mcp_config.json WITHOUT touching other entries
	mcpPath := filepath.Join(plan.Home, ".gemini", "config", "mcp_config.json")
	mcpAct, err := upsertAgyMCP(mcpPath, plan)
	if err != nil {
		return res, err
	}
	res.Actions = append(res.Actions, mcpAct)

	// 2. Install ~/.gemini/config/agents/ao-builder/agent.md
	builderMD, err := catalog.ReadText("agents/ao-builder/agent.md")
	if err != nil {
		return res, err
	}
	agentDst := filepath.Join(plan.Home, ".gemini", "config", "agents", "ao-builder", "agent.md")
	res.Actions = append(res.Actions, writeManagedFile(agentDst, "Install ao-builder agent", []byte(builderMD), 0o644, plan.DryRun))
	if !plan.DryRun {
		_ = os.WriteFile(agentDst, []byte(builderMD), 0o644)
	}

	// 3. Install embedded meta + core skills into ~/.gemini/config/skills/ and ~/.ao/skills/
	skills, err := catalog.ListSkills()
	if err != nil {
		return res, err
	}
	for _, sk := range skills {
		hostSkillDst := filepath.Join(plan.Home, ".gemini", "config", "skills", sk.Name, "SKILL.md")
		res.Actions = append(res.Actions, ActionResult{
			Target: hostSkillDst,
			Action: "Install host skill (" + sk.Category + ")",
			Detail: sk.Name,
			DryRun: plan.DryRun,
		})
		aoSkillDst := filepath.Join(plan.AOHome, "skills", sk.Category, sk.Name, "SKILL.md")
		if !plan.DryRun {
			if err := atomicWriteFile(hostSkillDst, []byte(sk.Content), 0o644); err != nil {
				return res, err
			}
			if err := atomicWriteFile(aoSkillDst, []byte(sk.Content), 0o644); err != nil {
				return res, err
			}
		}
	}

	// 4. Seed ~/.ao/archetypes/ and ~/.ao/playbooks/ (only write starter playbooks if absent so user customizations persist)
	archs, _ := catalog.ListArchetypes()
	for _, a := range archs {
		dst := filepath.Join(plan.AOHome, "archetypes", a.Name, "agent.md")
		if !plan.DryRun {
			if err := atomicWriteFile(dst, []byte(a.Content), 0o644); err != nil {
				return res, err
			}
		}
	}
	res.Actions = append(res.Actions, ActionResult{
		Target: filepath.Join(plan.AOHome, "archetypes"),
		Action: "Seed Pod Archetypes",
		Detail: fmt.Sprintf("%d archetypes", len(archs)),
		DryRun: plan.DryRun,
	})

	pbs, _ := catalog.ListPlaybooks()
	for name, raw := range pbs {
		dst := filepath.Join(plan.AOHome, "playbooks", name)
		if !plan.DryRun {
			if _, statErr := os.Stat(dst); os.IsNotExist(statErr) {
				if err := atomicWriteFile(dst, raw, 0o644); err != nil {
					return res, err
				}
			}
		}
	}
	res.Actions = append(res.Actions, ActionResult{
		Target: filepath.Join(plan.AOHome, "playbooks"),
		Action: "Seed Starter Playbooks",
		Detail: fmt.Sprintf("%d starter playbooks checked/seeded", len(pbs)),
		DryRun: plan.DryRun,
	})

	return res, nil
}

func upsertAgyMCP(mcpPath string, plan InstallPlan) (ActionResult, error) {
	act := ActionResult{Target: mcpPath, Action: "Configure Antigravity MCP", DryRun: plan.DryRun}
	root := map[string]any{}
	mode := os.FileMode(0o644)

	if raw, err := os.ReadFile(mcpPath); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		if info, serr := os.Stat(mcpPath); serr == nil {
			mode = info.Mode().Perm()
		}
		if err := json.Unmarshal(raw, &root); err != nil {
			return act, fmt.Errorf("parse existing %s: %w (refusing to overwrite malformed JSON)", mcpPath, err)
		}
	} else if err != nil && !os.IsNotExist(err) {
		return act, err
	}

	servers, ok := root["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		servers = map[string]any{}
		root["mcpServers"] = servers
	}

	if plan.Transport == "stdio" {
		servers["ao"] = map[string]any{
			"command": plan.BinaryPath,
			"args":    []string{"mcp"},
		}
		act.Detail = "merged mcpServers.ao (stdio)"
	} else {
		servers["ao"] = map[string]any{
			"url": plan.MCPURL(),
		}
		act.Detail = "merged mcpServers.ao (" + plan.MCPURL() + ")"
	}

	if plan.DryRun {
		return act, nil
	}
	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return act, err
	}
	encoded = append(encoded, '\n')
	if err := atomicWriteFile(mcpPath, encoded, mode); err != nil {
		return act, err
	}
	return act, nil
}

func writeManagedFile(path, action string, content []byte, perm os.FileMode, dryRun bool) ActionResult {
	if !dryRun {
		_ = atomicWriteFile(path, content, perm)
	}
	return ActionResult{Target: path, Action: action, Detail: fmt.Sprintf("%d bytes", len(content)), DryRun: dryRun}
}

func atomicWriteFile(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".ao-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
