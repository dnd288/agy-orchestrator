package guardrail

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"time"

	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/playbook"
)

// RunZeroTrustVerify enforces Layer 4 by executing verify_commands independently on HEAD.
func RunZeroTrustVerify(ctx context.Context, workDir string, g domain.PodGuardrails) (bool, []domain.VerifyCommandResult) {
	if len(g.VerifyCommands) == 0 && !g.RequireCleanGit {
		return true, nil
	}
	allPassed := true
	var results []domain.VerifyCommandResult

	for _, cmdStr := range g.VerifyCommands {
		cmdStr = strings.TrimSpace(cmdStr)
		if cmdStr == "" {
			continue
		}
		if playbook.IsDestructiveCommand(cmdStr) {
			allPassed = false
			results = append(results, domain.VerifyCommandResult{
				Command:  cmdStr,
				ExitCode: -1,
				Passed:   false,
				Output:   "blocked by System 0 destructive command check",
			})
			continue
		}

		cCtx, cancel := context.WithTimeout(ctx, 180*time.Second)
		cmd := exec.CommandContext(cCtx, "bash", "-lc", cmdStr)
		if strings.TrimSpace(workDir) != "" {
			cmd.Dir = workDir
		}
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		started := time.Now()
		err := cmd.Run()
		cancel()
		durMs := time.Since(started).Milliseconds()

		exitCode := 0
		passed := true
		if err != nil {
			passed = false
			allPassed = false
			if ee, ok := err.(*exec.ExitError); ok {
				exitCode = ee.ExitCode()
			} else {
				exitCode = 1
			}
		}
		txt := out.String()
		if len(txt) > 8000 {
			txt = txt[len(txt)-8000:]
		}
		results = append(results, domain.VerifyCommandResult{
			Command:    cmdStr,
			ExitCode:   exitCode,
			Passed:     passed,
			DurationMs: durMs,
			Output:     strings.TrimSpace(txt),
		})
	}

	if g.RequireCleanGit && strings.TrimSpace(workDir) != "" {
		st, err := runGit(ctx, workDir, "status", "--porcelain")
		clean := err == nil && len(parsePorcelainEntries(st)) == 0
		if !clean {
			allPassed = false
		}
		results = append(results, domain.VerifyCommandResult{
			Command: "git status --porcelain (require_clean_git)",
			ExitCode: func() int {
				if clean {
					return 0
				}
				return 1
			}(),
			Passed: clean,
			Output: strings.TrimSpace(st),
		})
	}

	return allPassed, results
}
