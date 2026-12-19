package runtime

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"agy-orchestrator/internal/domain"
)

func RenderPromptTemplate(tmpl string, rm domain.Room, artifacts map[string]domain.Artifact, sharedMD, extraFeedback string) string {
	out := renderRoomAndVars(tmpl, rm)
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

func RenderWatchCommand(tmpl string, rm domain.Room) string {
	return strings.TrimSpace(renderRoomAndVars(tmpl, rm))
}

func buildStageWhenEnv(rm domain.Room, artifacts map[string]domain.Artifact) map[string]any {
	varsAny := map[string]any{}
	for k, v := range extractRoomVars(rm.ContextMeta) {
		varsAny[k] = v
	}
	artsAny := map[string]any{}
	for k, a := range artifacts {
		artsAny[k] = map[string]any{
			"key":     a.ArtifactKey,
			"version": a.Version,
			"title":   a.Title,
			"content": a.ContentMD,
		}
	}
	return map[string]any{
		"vars": varsAny,
		"room": map[string]any{
			"id":             rm.ID,
			"title":          rm.Title,
			"playbook_id":    rm.PlaybookID,
			"repo_path":      rm.RepoPath,
			"worktree_path":  firstNonEmpty(rm.WorktreePath, rm.RepoPath),
			"workspace_mode": rm.WorkspaceMode,
			"branch_name":    rm.BranchName,
			"base_branch":    rm.BaseBranch,
		},
		"artifacts": artsAny,
	}
}

func renderRoomAndVars(tmpl string, rm domain.Room) string {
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
	for k, v := range extractRoomVars(rm.ContextMeta) {
		out = strings.ReplaceAll(out, fmt.Sprintf("{{vars.%s}}", k), v)
	}
	return out
}

func extractRoomVars(meta map[string]any) map[string]string {
	out := map[string]string{}
	if len(meta) == 0 {
		return out
	}
	for k, v := range meta {
		if k == "vars" {
			continue
		}
		if s, ok := formatTemplateScalar(v); ok {
			out[k] = s
		}
	}
	switch rawVars := meta["vars"].(type) {
	case map[string]any:
		for k, v := range rawVars {
			if s, ok := formatTemplateScalar(v); ok {
				out[k] = s
			}
		}
	case map[string]string:
		for k, v := range rawVars {
			out[k] = v
		}
	}
	return out
}

func formatTemplateScalar(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", false
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case int:
		return strconv.Itoa(x), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case float64:
		if !math.IsNaN(x) && !math.IsInf(x, 0) && x == math.Trunc(x) && x >= math.MinInt64 && x <= math.MaxInt64 {
			return strconv.FormatInt(int64(x), 10), true
		}
		return strconv.FormatFloat(x, 'f', -1, 64), true
	default:
		return "", false
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
