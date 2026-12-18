package runtime

import (
	"fmt"
	"strings"

	"agy-orchestrator/internal/domain"
)

func RenderPromptTemplate(tmpl string, rm domain.Room, artifacts map[string]domain.Artifact, sharedMD, extraFeedback string) string {
	out := tmpl
	repl := map[string]string{
		"{{room.id}}":            rm.ID,
		"{{room.title}}":         rm.Title,
		"{{room.playbook_id}}":   rm.PlaybookID,
		"{{room.repo_path}}":     rm.RepoPath,
		"{{room.worktree_path}}": firstNonEmpty(rm.WorktreePath, rm.RepoPath),
		"{{room.branch_name}}":   firstNonEmpty(rm.BranchName, rm.BaseBranch, "main"),
		"{{room.base_branch}}":   firstNonEmpty(rm.BaseBranch, "main"),
	}
	for k, v := range repl {
		out = strings.ReplaceAll(out, k, v)
	}
	for key, art := range artifacts {
		out = strings.ReplaceAll(out, fmt.Sprintf("{{artifact.%s}}", key), art.ContentMD)
	}
	if strings.TrimSpace(sharedMD) != "" && !strings.Contains(out, sharedMD) {
		out += "\n\n" + strings.TrimSpace(sharedMD)
	}
	if strings.TrimSpace(extraFeedback) != "" {
		out += "\n\n## Previous Attempt Feedback / Guardrail Rejection (FIX THIS)\n" + strings.TrimSpace(extraFeedback)
	}
	return strings.TrimSpace(out)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
