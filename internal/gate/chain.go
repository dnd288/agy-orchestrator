package gate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	MaxChainSteps      = 16
	DefaultStepTimeout = 120 * time.Second
)

// StepGuard defines deterministic System 0 assertions evaluated on a step's native receipt.
type StepGuard struct {
	ExitCode          *int           `json:"exit_code,omitempty"`
	StdoutContains    string         `json:"stdout_contains,omitempty"`
	StdoutNotContains string         `json:"stdout_not_contains,omitempty"`
	StdoutEquals      *string        `json:"stdout_equals,omitempty"`
	StderrEmpty       bool           `json:"stderr_empty,omitempty"`
	JSONEquals        map[string]any `json:"json_equals,omitempty"`
}

// GuardedStep represents one literal command in a 0-token Guarded Decision Chain.
type GuardedStep struct {
	ID             string     `json:"id"`
	Command        string     `json:"command"`
	TimeoutSec     int        `json:"timeout_sec,omitempty"`
	Guard          *StepGuard `json:"guard,omitempty"`
	ContinueOnFail bool       `json:"continue_on_fail,omitempty"`
}

// StepReceipt records the execution outcome and receipt hash of one GuardedStep.
type StepReceipt struct {
	StepID        string `json:"stepId"`
	Command       string `json:"command"`
	ExitCode      int    `json:"exitCode"`
	Passed        bool   `json:"passed"`
	GuardReason   string `json:"guardReason,omitempty"`
	StdoutTail    string `json:"stdoutTail,omitempty"`
	StderrTail    string `json:"stderrTail,omitempty"`
	DurationMs    int64  `json:"durationMs"`
	TimedOut      bool   `json:"timedOut,omitempty"`
	ReceiptSHA256 string `json:"receiptSha256"`
}

// ChainResult captures the full receipt trail and bypassed LLM reasoning turns for a Guarded Chain.
type ChainResult struct {
	Passed           bool          `json:"passed"`
	StepsPlanned     int           `json:"stepsPlanned"`
	StepsExecuted    int           `json:"stepsExecuted"`
	StepsPassed      int           `json:"stepsPassed"`
	BypassedLLMCalls int           `json:"bypassedLlmCalls"`
	StoppedAtStep    string        `json:"stoppedAtStep,omitempty"`
	StopReason       string        `json:"stopReason,omitempty"`
	TotalDurationMs  int64         `json:"totalDurationMs"`
	ChainSHA256      string        `json:"chainSha256"`
	Receipts         []StepReceipt `json:"receipts"`
}

// EvaluateStepGuard validates one CommandResult against an optional StepGuard deterministically.
func EvaluateStepGuard(res CommandResult, guard *StepGuard) (bool, string) {
	if res.TimedOut {
		return false, fmt.Sprintf("command timed out after %dms", res.DurationMs)
	}
	wantExit := 0
	if guard != nil && guard.ExitCode != nil {
		wantExit = *guard.ExitCode
	}
	if res.ExitCode != wantExit {
		return false, fmt.Sprintf("exit code %d != expected %d", res.ExitCode, wantExit)
	}
	if guard == nil {
		return true, ""
	}
	if guard.StdoutContains != "" && !strings.Contains(res.Stdout, guard.StdoutContains) {
		return false, fmt.Sprintf("stdout missing substring %q", guard.StdoutContains)
	}
	if guard.StdoutNotContains != "" && strings.Contains(res.Stdout, guard.StdoutNotContains) {
		return false, fmt.Sprintf("stdout contained forbidden substring %q", guard.StdoutNotContains)
	}
	if guard.StdoutEquals != nil && strings.TrimSpace(res.Stdout) != strings.TrimSpace(*guard.StdoutEquals) {
		return false, fmt.Sprintf("trimmed stdout did not equal %q", strings.TrimSpace(*guard.StdoutEquals))
	}
	if guard.StderrEmpty && strings.TrimSpace(res.Stderr) != "" {
		return false, "expected empty stderr"
	}
	if len(guard.JSONEquals) > 0 {
		var parsed any
		if err := json.Unmarshal([]byte(strings.TrimSpace(res.Stdout)), &parsed); err != nil {
			return false, fmt.Sprintf("stdout is not valid JSON for json_equals: %v", err)
		}
		keys := make([]string, 0, len(guard.JSONEquals))
		for k := range guard.JSONEquals {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, pathExpr := range keys {
			actual, ok := lookupJSONDotPath(parsed, pathExpr)
			if !ok {
				return false, fmt.Sprintf("json path %q not found in stdout", pathExpr)
			}
			expected := guard.JSONEquals[pathExpr]
			if !jsonValuesEqual(actual, expected) {
				return false, fmt.Sprintf("json path %q = %v != expected %v", pathExpr, actual, expected)
			}
		}
	}
	return true, ""
}

// RunChain executes a bounded sequence of literal System 0 steps in a single round-trip,
// stopping immediately when a step violates its guard (unless ContinueOnFail is true).
func (r *CommandGateRunner) RunChain(
	ctx context.Context,
	steps []GuardedStep,
	cwd string,
	defaultTimeout time.Duration,
	extraEnv map[string]string,
	validateCmd func(string) error,
) (ChainResult, error) {
	res := ChainResult{
		StepsPlanned: len(steps),
		Receipts:     make([]StepReceipt, 0, len(steps)),
	}
	if len(steps) == 0 {
		return res, fmt.Errorf("guarded chain requires at least 1 step")
	}
	if len(steps) > MaxChainSteps {
		return res, fmt.Errorf("guarded chain exceeds maximum of %d steps (got %d)", MaxChainSteps, len(steps))
	}
	if defaultTimeout <= 0 {
		defaultTimeout = DefaultStepTimeout
	}

	normalized := make([]GuardedStep, len(steps))
	seenIDs := make(map[string]bool, len(steps))
	for i, st := range steps {
		st.Command = strings.TrimSpace(st.Command)
		if st.Command == "" {
			return res, fmt.Errorf("step %d has empty command", i+1)
		}
		st.ID = strings.TrimSpace(st.ID)
		if st.ID == "" {
			st.ID = fmt.Sprintf("step_%d", i+1)
		}
		if seenIDs[st.ID] {
			return res, fmt.Errorf("duplicate step id %q", st.ID)
		}
		seenIDs[st.ID] = true
		if validateCmd != nil {
			if err := validateCmd(st.Command); err != nil {
				return res, err
			}
		}
		normalized[i] = st
	}

	startAll := time.Now()
	chainHasher := sha256.New()
	for i, st := range normalized {
		if ctx != nil && ctx.Err() != nil {
			res.StoppedAtStep = st.ID
			res.StopReason = ctx.Err().Error()
			break
		}
		stepTimeout := defaultTimeout
		if st.TimeoutSec > 0 {
			stepTimeout = time.Duration(st.TimeoutSec) * time.Second
		}
		cmdRes := r.Run(ctx, st.Command, cwd, stepTimeout, extraEnv)
		passed, reason := EvaluateStepGuard(cmdRes, st.Guard)
		receipt := StepReceipt{
			StepID:        st.ID,
			Command:       st.Command,
			ExitCode:      cmdRes.ExitCode,
			Passed:        passed,
			GuardReason:   reason,
			StdoutTail:    cmdRes.StdoutTail,
			StderrTail:    cmdRes.StderrTail,
			DurationMs:    cmdRes.DurationMs,
			TimedOut:      cmdRes.TimedOut,
			ReceiptSHA256: computeReceiptSHA256(st.ID, st.Command, cmdRes.ExitCode, cmdRes.StdoutTail, cmdRes.StderrTail),
		}
		res.Receipts = append(res.Receipts, receipt)
		res.StepsExecuted++
		if passed {
			res.StepsPassed++
		}
		_, _ = fmt.Fprintf(chainHasher, "%d:%s:%s\n", i, st.ID, receipt.ReceiptSHA256)

		if !passed && !st.ContinueOnFail {
			res.StoppedAtStep = st.ID
			res.StopReason = reason
			break
		}
	}

	res.TotalDurationMs = time.Since(startAll).Milliseconds()
	if res.StepsExecuted > 1 {
		res.BypassedLLMCalls = res.StepsExecuted - 1
	}
	res.ChainSHA256 = hex.EncodeToString(chainHasher.Sum(nil))
	res.Passed = res.StepsPassed == res.StepsPlanned
	return res, nil
}

func computeReceiptSHA256(stepID, command string, exitCode int, stdoutTail, stderrTail string) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\x00%s\x00%d\x00%s\x00%s", stepID, command, exitCode, stdoutTail, stderrTail)
	return hex.EncodeToString(h.Sum(nil))
}

func lookupJSONDotPath(root any, expr string) (any, bool) {
	curr := root
	for _, seg := range strings.Split(strings.TrimSpace(expr), ".") {
		if seg == "" {
			continue
		}
		switch typed := curr.(type) {
		case map[string]any:
			val, ok := typed[seg]
			if !ok {
				return nil, false
			}
			curr = val
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(typed) {
				return nil, false
			}
			curr = typed[idx]
		default:
			return nil, false
		}
	}
	return curr, true
}

func jsonValuesEqual(a, b any) bool {
	if fa, okA := asFloat64(a); okA {
		if fb, okB := asFloat64(b); okB {
			return math.Abs(fa-fb) <= 1e-9
		}
		return false
	}
	ba, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return fmt.Sprintf("%v", a) == fmt.Sprintf("%v", b)
	}
	return string(ba) == string(bb)
}

func asFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}
