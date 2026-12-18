package guardrail

import "agy-orchestrator/internal/domain"

// ResolveAgyPermissionFlags translates Layer 2 Pod Permission Isolation into strict CLI flags.
// Note: We avoid `--mode plan` because Antigravity enters interactive planning confirmation rather than
// completing non-interactive read-only audits. Instead, Read-Only Pods combine `--sandbox`,
// `commandExecutionPolicy: sandbox` in agent.md, and System 0 diff/rollback enforcement.
func ResolveAgyPermissionFlags(g domain.PodGuardrails) []string {
	if g.ReadOnly {
		return []string{"--sandbox", "--dangerously-skip-permissions"}
	}
	return []string{"--dangerously-skip-permissions"}
}

// CommandExecutionPolicy returns the frontmatter commandExecutionPolicy string for agent.md files.
func CommandExecutionPolicy(readOnly bool) string {
	if readOnly {
		return "sandbox"
	}
	return "auto"
}
