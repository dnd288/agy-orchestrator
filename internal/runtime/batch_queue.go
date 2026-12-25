package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type QueueLoadOptions struct {
	OnlyItems   []string
	BatchFilter string
	Limit       int
	IncludeDone bool
}

type queueFileRaw struct {
	Version json.RawMessage   `json:"version,omitempty"`
	Repo    json.RawMessage   `json:"repo,omitempty"`
	Batches json.RawMessage   `json:"batches,omitempty"`
	Items   []json.RawMessage `json:"items"`
}

type tuningQueueItem struct {
	ID                 string            `json:"id"`
	Key                string            `json:"key,omitempty"`
	Batch              string            `json:"batch,omitempty"`
	ChangeID           string            `json:"change_id,omitempty"`
	Title              string            `json:"title"`
	SourceType         string            `json:"source_type,omitempty"`
	SourceURL          string            `json:"source_url,omitempty"`
	Description        string            `json:"description,omitempty"`
	Goal               string            `json:"goal,omitempty"`
	SourcePoints       []any             `json:"source_points,omitempty"`
	Status             string            `json:"status,omitempty"`
	DependsOn          []string          `json:"depends_on,omitempty"`
	Domains            []string          `json:"domains,omitempty"`
	Labels             []string          `json:"labels,omitempty"`
	BeforeSummary      string            `json:"before_summary,omitempty"`
	AfterGoal          string            `json:"after_goal,omitempty"`
	AcceptanceCriteria []string          `json:"acceptance_criteria,omitempty"`
	ExpectedPaths      []string          `json:"expected_paths,omitempty"`
	NeedsBalanceSim    bool              `json:"needs_balancesim,omitempty"`
	NeedsPlaywrightE2E bool              `json:"needs_playwright_e2e,omitempty"`
	GitHubIssue        any               `json:"github_issue,omitempty"`
	GitHubIssueURL     string            `json:"github_issue_url,omitempty"`
	ArchivedPath       string            `json:"archived_path,omitempty"`
	CompletedCommit    string            `json:"completed_commit,omitempty"`
	Prompt             string            `json:"prompt,omitempty"`
	PlaybookID         string            `json:"playbook_id,omitempty"`
	PlaybookIDCamel    string            `json:"playbookId,omitempty"`
	Vars               map[string]string `json:"vars,omitempty"`
}

func formatIssueNumber(v any) string {
	switch x := v.(type) {
	case float64:
		if x > 0 {
			return strconv.Itoa(int(x))
		}
	case int:
		if x > 0 {
			return strconv.Itoa(x)
		}
	case int64:
		if x > 0 {
			return strconv.FormatInt(x, 10)
		}
	case string:
		tr := strings.TrimSpace(x)
		if tr != "" && tr != "null" && tr != "0" {
			return tr
		}
	}
	return ""
}

func buildQueueItemTitle(it tuningQueueItem, key, issueStr string) string {
	if issueStr != "" && strings.TrimSpace(it.ChangeID) != "" {
		return fmt.Sprintf("gh-%s-%s", issueStr, strings.TrimSpace(it.ChangeID))
	}
	if strings.TrimSpace(it.Title) != "" {
		return fmt.Sprintf("%s: %s", key, strings.TrimSpace(it.Title))
	}
	return key
}

func buildQueueItemPrompt(it tuningQueueItem, key, issueStr string) string {
	if strings.TrimSpace(it.Prompt) != "" {
		return strings.TrimSpace(it.Prompt)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Thực hiện hạng mục %s", key)
	if it.ChangeID != "" {
		fmt.Fprintf(&b, " (`%s`)", it.ChangeID)
	}
	if issueStr != "" {
		fmt.Fprintf(&b, " — GitHub Issue #%s", issueStr)
	}
	b.WriteString("\n\n")
	if it.Title != "" {
		fmt.Fprintf(&b, "**Tiêu đề:** %s\n", it.Title)
	}
	if it.Batch != "" {
		fmt.Fprintf(&b, "**Batch:** `%s`\n", it.Batch)
	}
	if it.SourceType != "" || it.SourceURL != "" || it.GitHubIssueURL != "" {
		srcURL := firstNonEmpty(it.SourceURL, it.GitHubIssueURL)
		if it.SourceType != "" && srcURL != "" {
			fmt.Fprintf(&b, "**Nguồn (%s):** %s\n", it.SourceType, srcURL)
		} else if it.SourceType != "" {
			fmt.Fprintf(&b, "**Nguồn:** `%s`\n", it.SourceType)
		} else if srcURL != "" {
			fmt.Fprintf(&b, "**Nguồn:** %s\n", srcURL)
		}
	}
	if len(it.Domains) > 0 {
		fmt.Fprintf(&b, "**Domains OpenSpec:** `%s`\n", strings.Join(it.Domains, "`, `"))
	}
	if it.Description != "" {
		fmt.Fprintf(&b, "\n### Mô tả\n%s\n", it.Description)
	}
	if it.BeforeSummary != "" {
		fmt.Fprintf(&b, "\n### Hiện trạng\n%s\n", it.BeforeSummary)
	}
	if it.Goal != "" {
		fmt.Fprintf(&b, "\n### Mục tiêu\n%s\n", it.Goal)
	} else if it.AfterGoal != "" {
		fmt.Fprintf(&b, "\n### Mục tiêu\n%s\n", it.AfterGoal)
	}
	if len(it.AcceptanceCriteria) > 0 {
		b.WriteString("\n### Tiêu chí nghiệm thu\n")
		for _, ac := range it.AcceptanceCriteria {
			fmt.Fprintf(&b, "- %s\n", ac)
		}
	}
	if len(it.ExpectedPaths) > 0 {
		fmt.Fprintf(&b, "\n### Phạm vi file dự kiến\n- `%s`\n", strings.Join(it.ExpectedPaths, "`, `"))
	}
	if it.NeedsBalanceSim || it.NeedsPlaywrightE2E || issueStr != "" {
		b.WriteString("\n### Cờ kiểm chứng\n")
		if it.NeedsBalanceSim || it.NeedsPlaywrightE2E {
			fmt.Fprintf(&b, "- `needs_balancesim`: `%v`\n- `needs_playwright_e2e`: `%v`\n", it.NeedsBalanceSim, it.NeedsPlaywrightE2E)
		}
		if issueStr != "" {
			fmt.Fprintf(&b, "- Nhớ gắn `(#%s)` trong mọi Conventional Commit.\n", issueStr)
		}
	}
	return strings.TrimSpace(b.String())
}

// LoadBatchItemsFromQueueFile parses an OpenSpec tuning-queue.json (or compatible items[] JSON) into BatchItemSpecs
// and returns already-completed item IDs as preSatisfied dependency keys.
func LoadBatchItemsFromQueueFile(queuePath string, opts QueueLoadOptions) ([]BatchItemSpec, []string, error) {
	raw, err := os.ReadFile(queuePath)
	if err != nil {
		return nil, nil, fmt.Errorf("read queue file %s: %w", queuePath, err)
	}
	var parsed queueFileRaw
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, nil, fmt.Errorf("parse queue file %s: %w", queuePath, err)
	}
	if len(parsed.Items) == 0 {
		return nil, nil, fmt.Errorf("queue file %s contains no items", queuePath)
	}

	onlySet := map[string]bool{}
	for _, s := range opts.OnlyItems {
		if tr := strings.TrimSpace(s); tr != "" {
			onlySet[tr] = true
		}
	}
	batchFilter := strings.TrimSpace(opts.BatchFilter)

	var specs []BatchItemSpec
	var preSatisfied []string

	for _, rawItem := range parsed.Items {
		var it tuningQueueItem
		if err := json.Unmarshal(rawItem, &it); err != nil {
			return nil, nil, fmt.Errorf("decode queue item: %w", err)
		}
		key := firstNonEmpty(it.ID, it.Key)
		if key == "" {
			return nil, nil, fmt.Errorf("queue item missing id/key")
		}
		isDone := strings.EqualFold(strings.TrimSpace(it.Status), "done") || strings.EqualFold(strings.TrimSpace(it.Status), "completed")
		if isDone && !opts.IncludeDone {
			preSatisfied = append(preSatisfied, key)
			continue
		}
		if batchFilter != "" && strings.TrimSpace(it.Batch) != batchFilter {
			continue
		}
		if len(onlySet) > 0 && !onlySet[key] && !onlySet[it.ChangeID] {
			continue
		}

		issueStr := formatIssueNumber(it.GitHubIssue)
		srcType := strings.TrimSpace(it.SourceType)
		if srcType == "" && issueStr != "" {
			srcType = "github"
		}
		srcURL := firstNonEmpty(strings.TrimSpace(it.SourceURL), strings.TrimSpace(it.GitHubIssueURL))

		vars := map[string]string{
			"batch_managed_queue": "true",
			"item_key":            key,
		}
		for k, v := range it.Vars {
			vars[k] = v
		}
		if issueStr != "" {
			vars["github_issue"] = issueStr
		}
		if srcType != "" {
			vars["source_type"] = srcType
		}
		if srcURL != "" {
			vars["source_url"] = srcURL
		}
		if it.ChangeID != "" {
			vars["change_id"] = it.ChangeID
		}

		pbID := firstNonEmpty(it.PlaybookID, it.PlaybookIDCamel)
		specs = append(specs, BatchItemSpec{
			Key:           key,
			Title:         buildQueueItemTitle(it, key, issueStr),
			SourceType:    srcType,
			SourceURL:     srcURL,
			PlaybookID:    pbID,
			DependsOn:     it.DependsOn,
			ExpectedPaths: it.ExpectedPaths,
			Prompt:        buildQueueItemPrompt(it, key, issueStr),
			Vars:          vars,
		})
	}

	if opts.Limit > 0 && len(specs) > opts.Limit {
		specs = specs[:opts.Limit]
	}
	if len(specs) == 0 {
		return nil, preSatisfied, fmt.Errorf("no matching pending items found in %s", queuePath)
	}
	return specs, preSatisfied, nil
}

// SyncQueueFileItemDone marks itemKey as done inside repoPath's queue file and commits cleanly on baseBranch.
// Callers MUST invoke this while holding WorkspaceManager's repo lock.
func SyncQueueFileItemDone(ctx context.Context, repoPath, queuePath, itemKey, mergeSHA string) error {
	targetPath := strings.TrimSpace(queuePath)
	if targetPath == "" || strings.TrimSpace(itemKey) == "" {
		return nil
	}
	if strings.TrimSpace(repoPath) != "" && !filepath.IsAbs(targetPath) {
		targetPath = filepath.Join(repoPath, targetPath)
	} else if strings.TrimSpace(repoPath) != "" && filepath.IsAbs(targetPath) {
		if rel, err := filepath.Rel(repoPath, targetPath); err == nil && !strings.HasPrefix(rel, "..") {
			targetPath = filepath.Join(repoPath, rel)
		} else {
			// If queuePath pointed to a clone/origin repo, also check matching relative openspec path inside repoPath
			base := filepath.Join("openspec", filepath.Base(targetPath))
			if _, statErr := os.Stat(filepath.Join(repoPath, base)); statErr == nil {
				targetPath = filepath.Join(repoPath, base)
			}
		}
	}

	rawBytes, err := os.ReadFile(targetPath)
	if err != nil {
		return fmt.Errorf("read queue %s: %w", targetPath, err)
	}
	var root queueFileRaw
	if err := json.Unmarshal(rawBytes, &root); err != nil {
		return fmt.Errorf("parse queue %s: %w", targetPath, err)
	}

	updated := false
	for idx, rawItem := range root.Items {
		var m map[string]any
		if err := json.Unmarshal(rawItem, &m); err != nil {
			continue
		}
		idVal, _ := m["id"].(string)
		keyVal, _ := m["key"].(string)
		if idVal != itemKey && keyVal != itemKey {
			continue
		}

		// Preserve known field ordering if item matches tuningQueueItem schema without unknown keys; else fallback to map.
		var structItem tuningQueueItem
		if uerr := json.Unmarshal(rawItem, &structItem); uerr == nil && len(m) <= 23 {
			structItem.Status = "done"
			if strings.TrimSpace(mergeSHA) != "" {
				structItem.CompletedCommit = mergeSHA
			}
			if structItem.ArchivedPath == "" && structItem.ChangeID != "" && repoPath != "" {
				if arch := findArchivedChangePath(repoPath, structItem.ChangeID); arch != "" {
					structItem.ArchivedPath = arch
				}
			}
			encoded, merr := json.Marshal(&structItem)
			if merr == nil {
				root.Items[idx] = json.RawMessage(encoded)
				updated = true
				break
			}
		}
		m["status"] = "done"
		if strings.TrimSpace(mergeSHA) != "" {
			m["completed_commit"] = mergeSHA
		}
		encoded, merr := json.Marshal(m)
		if merr == nil {
			root.Items[idx] = json.RawMessage(encoded)
			updated = true
			break
		}
	}

	if !updated {
		return nil
	}

	outBytes, err := json.MarshalIndent(&root, "", "  ")
	if err != nil {
		return fmt.Errorf("encode queue %s: %w", targetPath, err)
	}
	outBytes = append(outBytes, '\n')
	if err := os.WriteFile(targetPath, outBytes, 0o644); err != nil {
		return fmt.Errorf("write queue %s: %w", targetPath, err)
	}

	// Skip git commit cleanly for non-git repos (e.g. PRD-only project_dir workspaces).
	if strings.TrimSpace(repoPath) == "" {
		return nil
	}
	if _, err := runGitCmd(ctx, repoPath, "rev-parse", "--git-dir"); err != nil {
		return nil
	}

	// Commit queue sync cleanly inside repoPath if tracked
	relPath := targetPath
	if absRepo, rerr := filepath.Abs(repoPath); rerr == nil {
		if absTarget, terr := filepath.Abs(targetPath); terr == nil {
			if rel, relErr := filepath.Rel(absRepo, absTarget); relErr == nil && !strings.HasPrefix(rel, "..") {
				relPath = rel
			} else {
				return nil
			}
		}
	}
	if _, err := runGitCmd(ctx, repoPath, "add", "--", relPath); err != nil {
		return nil
	}
	if _, err := runGitCmd(ctx, repoPath, "diff", "--cached", "--quiet", "--", relPath); err == nil {
		return nil // no diff to commit
	}
	commitMsg := fmt.Sprintf("chore(ao): mark %s done in %s", itemKey, filepath.Base(relPath))
	if filepath.Base(relPath) == "tuning-queue.json" {
		commitMsg = fmt.Sprintf("chore(openspec): mark %s done in tuning-queue", itemKey)
	}
	if _, err := runGitCmd(ctx, repoPath, "commit", "-m", commitMsg, "--", relPath); err != nil {
		return fmt.Errorf("commit queue sync for %s: %w", itemKey, err)
	}
	return nil
}

func findArchivedChangePath(repoPath, changeID string) string {
	archDir := filepath.Join(repoPath, "openspec", "changes", "archive")
	entries, err := os.ReadDir(archDir)
	if err != nil {
		return ""
	}
	suffix := "-" + changeID
	for _, e := range entries {
		if e.IsDir() && (e.Name() == changeID || strings.HasSuffix(e.Name(), suffix)) {
			return filepath.ToSlash(filepath.Join("openspec", "changes", "archive", e.Name()))
		}
	}
	return ""
}

func runGitCmd(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return stdout.String(), fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}
