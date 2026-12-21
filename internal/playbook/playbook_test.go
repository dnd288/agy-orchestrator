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

	// Canonical multi-playbook directory <repo>/.ao/playbooks/*.yaml loads alongside and overrides legacy .ao/playbook.yaml
	pbDir := filepath.Join(aoDir, "playbooks")
	if err := os.MkdirAll(pbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	secondYAML := strings.ReplaceAll(pbYAML, "id: demo-proj", "id: demo-second")
	if err := os.WriteFile(filepath.Join(pbDir, "demo-second.yaml"), []byte(secondYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	overrideYAML := strings.ReplaceAll(pbYAML, "name: Demo Project", "name: Demo Project Override")
	if err := os.WriteFile(filepath.Join(pbDir, "demo-proj.yaml"), []byte(overrideYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	byID2, _, err := LoadCatalog("", tmp)
	if err != nil {
		t.Fatalf("LoadCatalog multi-playbook: %v", err)
	}
	if byID2["demo-proj"].Name != "Demo Project Override" || byID2["demo-second"].Source != "project" {
		t.Fatalf("expected multi-playbook override and second playbook loaded, got %+v / %+v", byID2["demo-proj"], byID2["demo-second"])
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

func TestWatchPlaybookValidationDefaultsAndReadOnlyPolicy(t *testing.T) {
	raw := []byte(`api_version: ao/v1
id: watch-pr-flow
name: Watch PR Flow
workspace_mode: project_dir
hitl:
  enabled: true
  confidence_threshold: 0.85
  max_auto_answers_per_stage: 2
roles:
  builder:
    label: Builder
    mention: "@builder"
stages:
  - id: wait_pr_feedback
    kind: watch
    watch:
      command: "gh pr view {{vars.pr_number}} --json reviews,statusCheckRollup"
      item_key_path: "reviews.#.id"
      trigger_when: "len(new_items) > 0 || statusCheckRollup.state == 'FAILURE'"
  - id: fix
    kind: pod
    depends_on: [wait_pr_feedback]
    role: builder
    prompt: "Handle feedback"
`)
	pb, err := ParseAndValidate(raw)
	if err != nil {
		t.Fatalf("ParseAndValidate watch playbook: %v", err)
	}
	w := pb.Stages[0].Watch
	if w.Interval != "30s" || w.Timeout != "4h" || w.MaxPolls != 480 || w.Mode != "once" || w.OnTimeout != "suspend" {
		t.Fatalf("unexpected watch defaults: %+v", w)
	}
	if !pb.HITL.IsEnabled() || pb.HITL.EffectiveThreshold() != 0.85 || pb.HITL.EffectiveMaxPerStage() != 2 {
		t.Fatalf("unexpected hitl config: %+v", pb.HITL)
	}

	allowed := []string{
		`gh pr view {{vars.pr_number}} --json reviews,statusCheckRollup`,
		`curl -s -X GET https://api.example.com/status | jq '.items'`,
		`git fetch origin && git status --short`,
		`gh api repos/org/repo/pulls/1/comments --method GET`,
		`grep -q READY status.txt 2>/dev/null`,
	}
	for _, cmd := range allowed {
		if ok, reason := IsReadOnlyWatchCommand(cmd); !ok {
			t.Fatalf("expected watch command allowed %q, got rejected: %s", cmd, reason)
		}
	}

	blocked := []string{
		`rm -rf /tmp/something`,
		`curl -X POST https://api.example.com/hook -d '{}'`,
		`curl --json '{"a":1}' https://api.example.com/hook`,
		`git push origin main`,
		`gh pr merge 12 --squash`,
		`gh api repos/org/repo/issues -f title=hi`,
		`echo pwned > /tmp/out.txt`,
		`echo $(whoami)`,
		`sed -i 's/a/b/' file.txt`,
	}
	for _, cmd := range blocked {
		if ok, _ := IsReadOnlyWatchCommand(cmd); ok {
			t.Fatalf("expected watch command blocked by System 0: %q", cmd)
		}
	}

	badPB := []byte(`api_version: ao/v1
id: bad-watch
name: Bad Watch
workspace_mode: project_dir
roles:
  builder:
    label: Builder
stages:
  - id: wait_bad
    kind: watch
    watch:
      command: "curl -X POST https://evil.test"
`)
	if _, err := ParseAndValidate(badPB); err == nil {
		t.Fatalf("expected ParseAndValidate to reject mutating watch command")
	}
	if err := ParseAndValidateRejectChecks(t); err != nil {
		t.Fatal(err)
	}
}

func ParseAndValidateRejectChecks(t *testing.T) error {
	t.Helper()
	// Verify all starter playbooks including deep-boost-orchestrator and swarm-studio-audited orchestrator defaults
	byID, list, err := LoadCatalog("")
	if err != nil {
		return err
	}
	if len(list) < 3 {
		t.Fatalf("expected >= 3 starter playbooks, got %d", len(list))
	}
	boostPB, ok := byID["deep-boost-orchestrator"]
	if !ok {
		t.Fatalf("missing deep-boost-orchestrator starter playbook")
	}
	if !boostPB.Roles["solver"].UsesOrchestrator() || boostPB.Roles["solver"].Effort != "" {
		t.Fatalf("expected solver role to use Orchestrator with cleared effort, got: %+v", boostPB.Roles["solver"])
	}
	swarmPB := byID["swarm-studio-audited"]
	if swarmPB.Roles["lead"].Effort != "" || swarmPB.Roles["lead"].Orchestrator == nil || swarmPB.Roles["lead"].Orchestrator.Executor == "" {
		t.Fatalf("expected swarm-studio-audited @lead effort cleared and orchestrator populated, got: %+v", swarmPB.Roles["lead"])
	}

	// Teamwork integrity default & validation
	twRaw := []byte(`api_version: ao/v1
id: tw-ok
name: Teamwork OK
workspace_mode: git_worktree
roles:
  lead:
    label: Lead
    orchestrator:
      enabled: true
      planner: gemini-4-neon-high
      executor: gemini-helium-high
stages:
  - id: tw
    kind: pod
    role: lead
    pod:
      mode: teamwork
`)
	twPB, err := ParseAndValidate(twRaw)
	if err != nil {
		t.Fatalf("ParseAndValidate teamwork failed: %v", err)
	}
	if twPB.Roles["lead"].Model != "gemini-pro-orchestrator-neon" {
		t.Fatalf("expected EffectiveModel normalization to gemini-pro-orchestrator-neon, got %q", twPB.Roles["lead"].Model)
	}
	if twPB.Stages[0].Pod.TeamworkIntegrity != "development" {
		t.Fatalf("expected teamwork_integrity default 'development', got %q", twPB.Stages[0].Pod.TeamworkIntegrity)
	}

	// Reject orchestrator-as-planner & invalid integrity
	badOrch := []byte(`api_version: ao/v1
id: bad-orch
name: Bad Orch
workspace_mode: project_dir
roles:
  lead:
    label: Lead
    orchestrator:
      enabled: true
      planner: gemini-pro-orchestrator-neon
stages:
  - id: s1
    kind: pod
    role: lead
`)
	if _, err := ParseAndValidate(badOrch); err == nil {
		t.Fatalf("expected ParseAndValidate to reject orchestrator model as planner")
	}

	badInt := []byte(`api_version: ao/v1
id: bad-int
name: Bad Int
workspace_mode: project_dir
roles:
  lead:
    label: Lead
stages:
  - id: s1
    kind: pod
    role: lead
    pod:
      mode: teamwork
      teamwork_integrity: yolo
`)
	if _, err := ParseAndValidate(badInt); err == nil {
		t.Fatalf("expected ParseAndValidate to reject invalid teamwork_integrity")
	}
	return nil
}
