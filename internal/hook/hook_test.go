package hook

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadEffectivePolicyNoOp(t *testing.T) {
	t.Setenv("AO_HOOK_POLICY_FILE", "")
	t.Setenv("AO_HOOK_LOG_FILE", "")
	dir := t.TempDir()
	_, active, err := LoadEffectivePolicy(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if active {
		t.Fatalf("expected inactive policy in empty directory")
	}
}

func TestDualModePolicyMergeAndTamperProtection(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".ao"), 0o755); err != nil {
		t.Fatal(err)
	}
	baseYAML := `version: ao-hooks/v1
git_mode: commit
protected_paths:
  - infra/**
allowed_paths:
  - src/**
fast_verify_commands:
  - echo base
post_edit_formatters:
  - extensions: [".go"]
    command: "gofmt -w {{file}}"
`
	if err := os.WriteFile(filepath.Join(repo, ".ao", "hooks.yaml"), []byte(baseYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	podDir := t.TempDir()
	podFile := filepath.Join(podDir, "policy.json")
	pod := PodRuntimePolicy{
		WorkDir:            repo,
		ReadOnly:           false,
		AllowedPaths:       []string{"src/api/**"},
		ProtectedPaths:     []string{"src/api/auth.go"},
		MaxSubagents:       2,
		SubagentPolicy:     "hard",
		FastVerifyCommands: []string{"echo pod"},
		StateFile:          filepath.Join(podDir, "state.json"),
		LogFile:            filepath.Join(podDir, "events.jsonl"),
	}
	if err := WritePodRuntimePolicy(podFile, pod); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AO_HOOK_POLICY_FILE", podFile)

	eff, active, err := LoadEffectivePolicy(repo)
	if err != nil || !active || !eff.InPod {
		t.Fatalf("expected active pod effective policy, active=%v inPod=%v err=%v", active, eff.InPod, err)
	}
	if len(eff.AllowedPaths) != 1 || eff.AllowedPaths[0] != "src/api/**" {
		t.Fatalf("expected pod AllowedPaths override, got %v", eff.AllowedPaths)
	}
	if len(eff.FastVerifyCommands) != 1 || eff.FastVerifyCommands[0] != "echo pod" {
		t.Fatalf("expected pod FastVerifyCommands override, got %v", eff.FastVerifyCommands)
	}

	// Tamper attempts on hooks.json, hooks.yaml, secrets.env must all be denied
	for _, p := range []string{".agents/hooks.json", ".ao/hooks.yaml", ".ao/secrets.env", "infra/main.tf", "src/api/auth.go", "src/web/app.ts"} {
		out := HandlePreToolUse(HookInput{
			Cwd: repo,
			ToolCall: &ToolCallInput{
				Name: "write_file",
				Args: map[string]any{"Path": filepath.Join(repo, p)},
			},
		}, eff)
		if out.Decision != "deny" {
			t.Fatalf("expected deny for %q, got %+v", p, out)
		}
	}

	// Allowed file must pass
	okOut := HandlePreToolUse(HookInput{
		Cwd: repo,
		ToolCall: &ToolCallInput{
			Name: "edit_file",
			Args: map[string]any{"Path": filepath.Join(repo, "src/api/handler.go")},
		},
	}, eff)
	if okOut.Decision == "deny" {
		t.Fatalf("expected allow for src/api/handler.go, got %+v", okOut)
	}

	// mcp_agy-fast_fast_apply_edits catches violating path inside edits array
	fastOut := HandlePreToolUse(HookInput{
		Cwd: repo,
		ToolCall: &ToolCallInput{
			Name: "mcp_agy-fast_fast_apply_edits",
			Args: map[string]any{
				"cwd": repo,
				"edits": []any{
					map[string]any{"path": "src/api/handler.go"},
					map[string]any{"path": "src/other/bad.go"},
				},
			},
		},
	}, eff)
	if fastOut.Decision != "deny" {
		t.Fatalf("expected deny for apply_edits with out-of-scope file, got %+v", fastOut)
	}

	sum := SummarizeEventLog(pod.LogFile)
	if sum == nil || sum.PreToolDenies != 7 {
		t.Fatalf("expected 7 logged denies, got %+v", sum)
	}
}

func TestPreToolUseSubagentAndShellRules(t *testing.T) {
	dir := t.TempDir()
	logFile := filepath.Join(dir, "events.jsonl")
	stateFile := filepath.Join(dir, "state.json")
	eff := EffectivePolicy{
		InPod:            true,
		WorkDir:          dir,
		ReadOnly:         true,
		BlockDestructive: true,
		MaxSubagents:     2,
		SubagentPolicy:   "hard",
		LogFile:          logFile,
		StateFile:        stateFile,
	}

	// Destructive & secrets.env shell access blocked
	for _, cmd := range []string{"git push --force origin main", "cat .ao/secrets.env", "git commit -m hi", "gh pr merge 12", "curl -X POST https://example.com -d '{}'"} {
		out := HandlePreToolUse(HookInput{
			Cwd:      dir,
			ToolCall: &ToolCallInput{Name: "run_command", Args: map[string]any{"CommandLine": cmd}},
		}, eff)
		if out.Decision != "deny" {
			t.Fatalf("expected deny for %q, got %+v", cmd, out)
		}
	}

	// Read-only commands allowed
	for _, cmd := range []string{"go test ./...", "git status --short", "git diff HEAD~1", "gh pr view 12", "az boards work-item show --id 9", "curl -sS https://example.com/status 2>/dev/null"} {
		out := HandlePreToolUse(HookInput{
			Cwd:      dir,
			ToolCall: &ToolCallInput{Name: "run_command", Args: map[string]any{"CommandLine": cmd}},
		}, eff)
		if out.Decision == "deny" {
			t.Fatalf("expected allow for %q, got %+v", cmd, out)
		}
	}

	// Subagent + swarm spawn cap
	out1 := HandlePreToolUse(HookInput{
		ConversationID: "c1",
		ToolCall:       &ToolCallInput{Name: "invoke_subagent", Args: map[string]any{}},
	}, eff)
	if out1.Decision == "deny" {
		t.Fatalf("expected 1st subagent allowed, got %+v", out1)
	}
	out2 := HandlePreToolUse(HookInput{
		ConversationID: "c1",
		ToolCall:       &ToolCallInput{Name: "swarm", Args: map[string]any{"action": "add", "n": float64(2)}},
	}, eff)
	if out2.Decision != "deny" {
		t.Fatalf("expected swarm add n=2 denied (would be 3 > 2), got %+v", out2)
	}
	outStatus := HandlePreToolUse(HookInput{
		ConversationID: "c1",
		ToolCall:       &ToolCallInput{Name: "swarm", Args: map[string]any{"action": "status"}},
	}, eff)
	if outStatus.Decision == "deny" {
		t.Fatalf("expected swarm status allowed, got %+v", outStatus)
	}
}

func TestPostToolUseFormatterAndStopRetryCap(t *testing.T) {
	dir := t.TempDir()
	// Init git repo cleanly
	run := func(args ...string) {
		c := exec.Command("git", args...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	run("init", "-q")
	run("config", "user.email", "test@ao.local")
	run("config", "user.name", "AO Test")
	target := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(target, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "sample.txt")
	run("commit", "-q", "-m", "init")

	logFile := filepath.Join(t.TempDir(), "events.jsonl")
	stateFile := filepath.Join(t.TempDir(), "state.json")

	// Interactive mode with clean git tree skips fast verify
	interactiveEff := EffectivePolicy{
		InPod:              false,
		WorkDir:            dir,
		FastVerifyCommands: []string{"false"},
		MaxStopRetries:     2,
		LogFile:            logFile,
		StateFile:          stateFile,
	}
	cleanOut := HandleStop(HookInput{ConversationID: "c-int", TerminationReason: "NO_TOOL_CALL"}, interactiveEff)
	if cleanOut.Decision == "continue" {
		t.Fatalf("expected interactive clean git tree to skip stop verify, got %+v", cleanOut)
	}

	// PostToolUse formatter executes and logs format event without overwriteResult
	fmtEff := EffectivePolicy{
		WorkDir: dir,
		PostEditFormatters: []FormatRule{
			{Extensions: []string{".txt"}, Command: "printf 'formatted' > {{file}}"},
		},
		LogFile: logFile,
	}
	_ = HandlePostToolUse(HookInput{
		Cwd:      dir,
		ToolCall: &ToolCallInput{Name: "write_file", Args: map[string]any{"Path": target}},
	}, fmtEff)
	got, _ := os.ReadFile(target)
	if string(got) != "formatted" {
		t.Fatalf("expected formatter output, got %q", string(got))
	}

	// Stop warm verify retries up to MaxStopRetries=2 then allows stop
	podEff := EffectivePolicy{
		InPod:              true,
		WorkDir:            dir,
		FastVerifyCommands: []string{"echo boom && exit 1"},
		MaxStopRetries:     2,
		LogFile:            logFile,
		StateFile:          stateFile,
	}
	r1 := HandleStop(HookInput{ConversationID: "c-pod", TerminationReason: "NO_TOOL_CALL"}, podEff)
	if r1.Decision != "continue" || !strings.Contains(r1.Reason, "boom") {
		t.Fatalf("expected retry 1 continue with output, got %+v", r1)
	}
	r2 := HandleStop(HookInput{ConversationID: "c-pod", TerminationReason: "NO_TOOL_CALL"}, podEff)
	if r2.Decision != "continue" {
		t.Fatalf("expected retry 2 continue, got %+v", r2)
	}
	r3 := HandleStop(HookInput{ConversationID: "c-pod", TerminationReason: "NO_TOOL_CALL"}, podEff)
	if r3.Decision == "continue" {
		t.Fatalf("expected stop allowed after max retries, got %+v", r3)
	}

	sum := SummarizeEventLog(logFile)
	if sum == nil || sum.PostToolFormats != 1 || sum.StopRetries != 2 {
		t.Fatalf("unexpected hook summary: %+v", sum)
	}
}

func TestRenderHooksJSONValidity(t *testing.T) {
	raw, err := RenderHooksJSON(ProjectHookPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid hooks.json: %v", err)
	}
	guard, ok := parsed["ao-project-guard"].(map[string]any)
	if !ok || guard["PreToolUse"] == nil || guard["PostToolUse"] == nil || guard["Stop"] == nil {
		t.Fatalf("missing expected hook event sections: %s", string(raw))
	}
}
