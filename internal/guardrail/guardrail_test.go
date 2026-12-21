package guardrail

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"agy-orchestrator/internal/domain"
)

func initTempGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	ctx := context.Background()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@local"},
	} {
		if _, err := runGit(ctx, dir, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "app.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, dir, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, dir, "commit", "-m", "init"); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestScopeGuardAllowsAndRollsBackViolations(t *testing.T) {
	dir := initTempGitRepo(t)
	ctx := context.Background()
	pre := CaptureGitSnapshot(ctx, dir)

	// Allowed change inside src/** + protected .env violation + outside untracked docs/leak.txt
	if err := os.WriteFile(filepath.Join(dir, "src", "app.go"), []byte("package main\n// updated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=hijacked\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "leak.txt"), []byte("bad"), 0o644); err != nil {
		t.Fatal(err)
	}

	g := domain.PodGuardrails{
		AllowedPaths:     []string{"src/**"},
		ProtectedPaths:   []string{".env*"},
		OnScopeViolation: domain.ScopeViolationRollbackAndFail,
	}
	res, err := CheckAndEnforceScope(ctx, dir, pre, g)
	if err != nil {
		t.Fatalf("CheckAndEnforceScope: %v", err)
	}
	if res.Passed {
		t.Fatalf("expected scope check to fail")
	}
	if len(res.ViolatingPaths) != 2 {
		t.Fatalf("expected 2 violations (.env, docs/leak.txt), got %v", res.ViolatingPaths)
	}
	if len(res.RolledBackPaths) != 2 {
		t.Fatalf("expected 2 rolled-back paths, got %v", res.RolledBackPaths)
	}
	// Verify .env was restored and docs/leak.txt removed while src/app.go remained edited
	envBytes, _ := os.ReadFile(filepath.Join(dir, ".env"))
	if string(envBytes) != "SECRET=keep\n" {
		t.Fatalf("expected .env restored, got %q", string(envBytes))
	}
	if _, err := os.Stat(filepath.Join(dir, "docs", "leak.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected unauthorized untracked docs/leak.txt removed")
	}
	appBytes, _ := os.ReadFile(filepath.Join(dir, "src", "app.go"))
	if string(appBytes) != "package main\n// updated\n" {
		t.Fatalf("expected allowed src/app.go edit preserved")
	}
}

func TestReadOnlyPodRollsBackCommittedAndUncommitted(t *testing.T) {
	dir := initTempGitRepo(t)
	ctx := context.Background()
	pre := CaptureGitSnapshot(ctx, dir)

	if err := os.WriteFile(filepath.Join(dir, "src", "app.go"), []byte("hacked\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, dir, "commit", "-am", "sneaky commit"); err != nil {
		t.Fatal(err)
	}
	res, err := CheckAndEnforceScope(ctx, dir, pre, domain.PodGuardrails{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed || len(res.ViolatingPaths) == 0 {
		t.Fatalf("expected ReadOnly Pod to catch sneaky commit")
	}
	appBytes, _ := os.ReadFile(filepath.Join(dir, "src", "app.go"))
	if string(appBytes) != "package main\n" {
		t.Fatalf("expected sneaky commit rolled back, got %q", string(appBytes))
	}
}

func TestBudgetTrackerAndZeroTrustVerify(t *testing.T) {
	breachedReason := ""
	bt := NewBudgetTracker(domain.PodGuardrails{
		MaxSubagents: 2,
		MaxTokens:    1000,
	}, func(r string) { breachedReason = r })

	if ok, _ := bt.SetSubagents(2); !ok {
		t.Fatalf("subagents=2 should pass")
	}
	if ok, _ := bt.SetSubagents(3); ok || breachedReason == "" {
		t.Fatalf("expected subagents=3 to breach")
	}

	// SubagentPolicyWarn records warning without breaching clean pods
	warnBreached := false
	btWarn := NewBudgetTracker(domain.PodGuardrails{
		MaxSubagents:   2,
		SubagentPolicy: domain.SubagentPolicyWarn,
	}, func(r string) { warnBreached = true })
	if ok, _ := btWarn.SetSubagents(5); !ok || warnBreached {
		t.Fatalf("expected warn policy not to breach")
	}
	if warned, cnt, lim := btWarn.SubagentWarning(); !warned || cnt != 5 || lim != 2 {
		t.Fatalf("expected SubagentWarning=(true,5,2), got (%v,%d,%d)", warned, cnt, lim)
	}

	ok, outs := RunZeroTrustVerify(context.Background(), t.TempDir(), domain.PodGuardrails{
		VerifyCommands: []string{"echo hello && true", "exit 2"},
	})
	if ok || len(outs) != 2 || !outs[0].Passed || outs[1].Passed {
		t.Fatalf("unexpected verify result ok=%v outs=%+v", ok, outs)
	}
}
