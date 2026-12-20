package gate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }

func TestCommandGateRunChainHappyPathAndReceipts(t *testing.T) {
	dir := t.TempDir()
	steps := []GuardedStep{
		{
			ID:      "build",
			Command: `echo '{"status":"ok","counts":{"passed":3}}'`,
			Guard: &StepGuard{
				ExitCode:    intPtr(0),
				StderrEmpty: true,
				JSONEquals:  map[string]any{"status": "ok", "counts.passed": 3},
			},
		},
		{
			ID:      "test",
			Command: `echo "UNIT_TESTS_PASS"; touch step2.ran`,
			Guard: &StepGuard{
				StdoutContains:    "UNIT_TESTS_PASS",
				StdoutNotContains: "FAIL",
			},
		},
		{
			ID:      "smoke",
			Command: `printf "CLEAN\n"`,
			Guard: &StepGuard{
				StdoutEquals: strPtr("CLEAN"),
			},
		},
	}

	res, err := NewCommandGateRunner().RunChain(context.Background(), steps, dir, 10*time.Second, nil, nil)
	if err != nil {
		t.Fatalf("RunChain unexpected err: %v", err)
	}
	if !res.Passed || res.StepsPlanned != 3 || res.StepsExecuted != 3 || res.StepsPassed != 3 {
		t.Fatalf("unexpected ChainResult counts: %+v", res)
	}
	if res.BypassedLLMCalls != 2 {
		t.Fatalf("expected bypassedLlmCalls=2, got %d", res.BypassedLLMCalls)
	}
	if res.ChainSHA256 == "" {
		t.Fatalf("expected non-empty chainSha256")
	}
	for _, r := range res.Receipts {
		if !r.Passed || len(r.ReceiptSHA256) != 64 {
			t.Fatalf("expected valid passing receipt, got %+v", r)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "step2.ran")); err != nil {
		t.Fatalf("expected step2 side effect file: %v", err)
	}
}

func TestCommandGateRunChainFailFastAndGuards(t *testing.T) {
	dir := t.TempDir()
	steps := []GuardedStep{
		{ID: "prep", Command: `echo "READY"`, Guard: &StepGuard{StdoutContains: "READY"}},
		{ID: "lint", Command: `echo "WARNING" >&2; exit 2`},
		{ID: "never", Command: `touch should_not_exist.flag`},
	}

	res, err := NewCommandGateRunner().RunChain(context.Background(), steps, dir, 10*time.Second, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Passed {
		t.Fatalf("expected chain to fail at step 2")
	}
	if res.StepsExecuted != 2 || res.StepsPassed != 1 || res.StoppedAtStep != "lint" {
		t.Fatalf("expected fail-fast at step 2, got %+v", res)
	}
	if res.BypassedLLMCalls != 1 {
		t.Fatalf("expected 1 bypassed call (step 2 skipped LLM after step 1), got %d", res.BypassedLLMCalls)
	}
	if _, err := os.Stat(filepath.Join(dir, "should_not_exist.flag")); !os.IsNotExist(err) {
		t.Fatalf("step 3 must NOT run after step 2 fail-fast")
	}

	// Verify continue_on_fail runs remaining steps
	stepsContinue := []GuardedStep{
		{ID: "s1", Command: "echo one"},
		{ID: "s2", Command: "exit 1", ContinueOnFail: true},
		{ID: "s3", Command: "echo three"},
	}
	contRes, err := NewCommandGateRunner().RunChain(context.Background(), stepsContinue, dir, 10*time.Second, nil, nil)
	if err != nil {
		t.Fatalf("continue_on_fail err: %v", err)
	}
	if contRes.Passed {
		t.Fatalf("expected Passed=false when s2 failed even with ContinueOnFail")
	}
	if contRes.StepsExecuted != 3 || contRes.StepsPassed != 2 || contRes.StoppedAtStep != "" || contRes.BypassedLLMCalls != 2 {
		t.Fatalf("unexpected continue_on_fail result: %+v", contRes)
	}
}

func TestCommandGateRunChainUpfrontDestructiveValidation(t *testing.T) {
	dir := t.TempDir()
	steps := []GuardedStep{
		{ID: "safe_first", Command: "touch ran_first.flag"},
		{ID: "bad_second", Command: "git reset --hard HEAD"},
	}
	_, err := NewCommandGateRunner().RunChain(context.Background(), steps, dir, 5*time.Second, nil, func(cmd string) error {
		if strings.Contains(cmd, "git reset --hard") {
			return fmt.Errorf("destructive blocked")
		}
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "destructive blocked") {
		t.Fatalf("expected upfront validation error, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "ran_first.flag")); !os.IsNotExist(statErr) {
		t.Fatalf("step 1 must not execute when upfront validation rejects step 2")
	}
}

func TestEvaluateStepGuardVariants(t *testing.T) {
	ok, reason := EvaluateStepGuard(CommandResult{ExitCode: 0, Stdout: `{"items":[{"name":"sword"}]}`}, &StepGuard{
		JSONEquals: map[string]any{"items.0.name": "sword"},
	})
	if !ok || reason != "" {
		t.Fatalf("expected nested array path JSONEquals pass, got ok=%v reason=%q", ok, reason)
	}

	ok, reason = EvaluateStepGuard(CommandResult{ExitCode: 0, Stdout: "hello", Stderr: "warn"}, &StepGuard{StderrEmpty: true})
	if ok || !strings.Contains(reason, "stderr") {
		t.Fatalf("expected stderr_empty failure, got ok=%v reason=%q", ok, reason)
	}
}
