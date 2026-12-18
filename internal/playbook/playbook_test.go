package playbook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStarterPlaybooksAndCatalog(t *testing.T) {
	byID, list, err := LoadCatalog("")
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	if len(list) < 2 {
		t.Fatalf("expected >= 2 starter playbooks, got %d", len(list))
	}
	ff, ok := byID["controlled-feature-factory"]
	if !ok {
		t.Fatalf("missing controlled-feature-factory starter playbook")
	}
	if ff.APIVersion != "ao/v1" {
		t.Fatalf("expected ao/v1, got %s", ff.APIVersion)
	}
	if ff.Roles["reviewer"].Soul == "" {
		t.Fatalf("expected archetype inheritance to populate reviewer Soul")
	}
	if !ff.Roles["intake"].ReadOnly {
		t.Fatalf("expected intake role to be read_only")
	}
}

func TestImportAllWorkmeshPlaybooksReadOnly(t *testing.T) {
	wmDir := "/home/mrdnd/src/workmesh/playbooks"
	entries, err := os.ReadDir(wmDir)
	if err != nil {
		t.Skipf("workmesh playbooks dir unavailable (%v)", err)
		return
	}
	importedCount := 0
	for _, e := range entries {
		if e.IsDir() || (!strings.HasSuffix(e.Name(), ".yaml") && !strings.HasSuffix(e.Name(), ".yml")) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(wmDir, e.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		pb, notes, err := ImportWorkmeshPlaybook(raw)
		if err != nil {
			t.Fatalf("ImportWorkmeshPlaybook(%s) failed: %v", e.Name(), err)
		}
		if pb.APIVersion != "ao/v1" {
			t.Fatalf("%s: expected ao/v1", e.Name())
		}
		if len(notes) == 0 && e.Name() == "lead-team-supervisor.yaml" {
			t.Fatalf("expected migration notes for %s", e.Name())
		}
		importedCount++
	}
	if importedCount < 5 {
		t.Fatalf("expected to import at least 5 workmesh playbooks, got %d", importedCount)
	}
}

func TestLoadProjectNativeOverlay(t *testing.T) {
	tmp := t.TempDir()
	aoDir := filepath.Join(tmp, ".ao")
	agDir := filepath.Join(tmp, ".agents", "agents", "custom_dev")
	if err := os.MkdirAll(aoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(agDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agDir, "agent.md"), []byte("---\nname: custom_dev\nmodel: gemini-4-neon-high\nskills:\n  - //skills/ao-pod-discipline\n---\n# System Prompt\n\nBuild strictly inside internal/.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pbYAML := `api_version: ao/v1
id: demo-proj
name: Demo Project
workspace_mode: project_dir
roles:
  custom_dev:
    label: Custom Dev
stages:
  - id: code
    kind: pod
    role: custom_dev
    pod:
      mode: single
      workspace: inherit
      guardrails:
        allowed_paths: ["internal/**"]
`
	if err := os.WriteFile(filepath.Join(aoDir, "playbook.yaml"), []byte(pbYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	byID, _, err := LoadCatalog("", tmp)
	if err != nil {
		t.Fatalf("LoadCatalog with project overlay: %v", err)
	}
	pb, ok := byID["demo-proj"]
	if !ok {
		t.Fatalf("expected demo-proj to load")
	}
	if pb.Source != "project" || !strings.Contains(pb.Roles["custom_dev"].Soul, "Build strictly inside internal/") {
		t.Fatalf("expected project-native agent.md Soul overlay, got: %+v", pb.Roles["custom_dev"])
	}
}
