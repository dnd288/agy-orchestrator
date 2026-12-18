package setup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSetupPreservesExistingMCPServers(t *testing.T) {
	home := t.TempDir()
	cfgDir := filepath.Join(home, ".gemini", "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mcpPath := filepath.Join(cfgDir, "mcp_config.json")
	existing := `{
  "mcpServers": {
    "workmesh": {
      "url": "http://127.0.0.1:3090/mcp"
    },
    "agy-fast_fast": {
      "command": "node",
      "args": ["mcp.mjs"]
    }
  }
}`
	if err := os.WriteFile(mcpPath, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := Apply(InstallPlan{
		Home:       home,
		Port:       3095,
		Transport:  "http",
		BinaryPath: "/usr/local/bin/ao",
	})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if res.MCPURL != "http://127.0.0.1:3095/mcp" {
		t.Fatalf("unexpected MCPURL: %s", res.MCPURL)
	}

	rawAfter, err := os.ReadFile(mcpPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(rawAfter, &parsed); err != nil {
		t.Fatal(err)
	}
	servers := parsed["mcpServers"].(map[string]any)
	if _, ok := servers["workmesh"]; !ok {
		t.Fatalf("existing workmesh MCP entry was dropped!")
	}
	if _, ok := servers["agy-fast_fast"]; !ok {
		t.Fatalf("existing agy-fast_fast MCP entry was dropped!")
	}
	aoEntry, ok := servers["ao"].(map[string]any)
	if !ok || aoEntry["url"] != "http://127.0.0.1:3095/mcp" {
		t.Fatalf("unexpected ao MCP entry: %+v", servers["ao"])
	}

	// Verify ao-builder agent & skills installed
	if _, err := os.Stat(filepath.Join(home, ".gemini", "config", "agents", "ao-builder", "agent.md")); err != nil {
		t.Fatalf("missing ao-builder agent.md: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini", "config", "skills", "ao-interview", "SKILL.md")); err != nil {
		t.Fatalf("missing ao-interview SKILL.md: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini", "config", "skills", "ao-pod-discipline", "SKILL.md")); err != nil {
		t.Fatalf("missing ao-pod-discipline SKILL.md: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".ao", "playbooks", "controlled-feature-factory.yaml")); err != nil {
		t.Fatalf("missing ~/.ao starter playbook: %v", err)
	}
}
