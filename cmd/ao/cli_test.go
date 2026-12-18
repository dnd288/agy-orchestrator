package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIValidateAndImportWorkmesh(t *testing.T) {
	if err := runValidate([]string{"../../internal/catalog/kit/playbooks/controlled-feature-factory.yaml", "../../internal/catalog/kit/playbooks/swarm-studio-audited.yaml"}); err != nil {
		t.Fatalf("runValidate failed: %v", err)
	}
	wmSrc := strings.TrimSpace(os.Getenv("AO_WORKMESH_PLAYBOOK_SAMPLE"))
	if wmSrc == "" {
		wmSrc = filepath.Join(t.TempDir(), "sample-workmesh.yaml")
		sample := `id: cli-sample-workmesh
name: CLI Sample Workmesh
workspace_mode: git_worktree
roles:
  coder:
    label: Coder
    mention: "@coder"
    profile: agy
  reviewer:
    label: Reviewer
    mention: "@reviewer"
    profile: claude
stages:
  - id: build
    kind: sequential
    role: coder
    produces_artifact: notes
    prompt: Build feature.
  - id: audit
    kind: review_loop
    depends_on: [build]
    reviewer_role: reviewer
    author_role: coder
    target_artifact: notes
    max_loops: 2
`
		if err := os.WriteFile(wmSrc, []byte(sample), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), "converted.yaml")
	if err := runImportWorkmesh([]string{"--out", out, wmSrc}); err != nil {
		t.Fatalf("runImportWorkmesh failed: %v", err)
	}
	if err := runValidate([]string{out}); err != nil {
		t.Fatalf("validate converted playbook failed: %v", err)
	}
}
