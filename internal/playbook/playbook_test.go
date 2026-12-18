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
	wmDir := strings.TrimSpace(os.Getenv("AO_WORKMESH_PLAYBOOKS_DIR"))
	if wmDir == "" {
		t.Skip("AO_WORKMESH_PLAYBOOKS_DIR not set; skipping host Workmesh directory sweep")
		return
	}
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

func TestImportWorkmeshPlaybookInlineFixture(t *testing.T) {
	raw := []byte(`id: sample-workmesh-flow
name: Sample Workmesh Flow
workspace_mode: git_worktree
roles:
  researcher:
    label: Researcher
    mention: "@researcher"
    profile: codex
    skills: [citation-discipline]
  coder:
    label: Coder
    mention: "@coder"
    profile: agy
    skills: [openspec-tdd-worker]
    can_write_artifacts: [impl_notes]
  reviewer:
    label: Reviewer
    mention: "@reviewer"
    profile: claude
    skills: [adversarial-reviewer]
  lead:
    label: Lead
    mention: "@lead"
    profile: agy
    can_write_artifacts: [release_dossier]
stages:
  - id: discover
    kind: parallel
    tasks:
      - role: researcher
        prompt: Inspect repository architecture.
      - role: coder
        produces_artifact: impl_notes
        prompt: Draft implementation plan.
  - id: lead_exec
    kind: supervisor
    depends_on: [discover]
    lead_role: lead
    lead_harness: cli
    allowed_workers: [coder]
    max_turns: 4
    max_delegations: 6
    max_parallel_workers: 2
    produces_artifact: release_dossier
  - id: review
    kind: review_loop
    depends_on: [lead_exec]
    reviewer_role: reviewer
    author_role: lead
    target_artifact: release_dossier
    max_loops: 2
  - id: build_step
    kind: sequential
    depends_on: [review]
    role: coder
    prompt: Finalize build notes.
  - id: gate_merge
    kind: hitl_gate
    depends_on: [build_step]
    requires_explicit_approval_for: [local_merge]
`)
	pb, notes, err := ImportWorkmeshPlaybook(raw)
	if err != nil {
		t.Fatalf("ImportWorkmeshPlaybook inline fixture failed: %v", err)
	}
	if pb.APIVersion != "ao/v1" {
		t.Fatalf("expected api_version ao/v1, got %q", pb.APIVersion)
	}
	if err := Validate(pb); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if len(notes) == 0 {
		t.Fatalf("expected non-empty migration notes")
	}
}
