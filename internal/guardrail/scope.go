package guardrail

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"agy-orchestrator/internal/domain"
)

type GitSnapshot struct {
	IsGit        bool
	HeadSHA      string
	PreDirtyFile map[string]bool
}

func CaptureGitSnapshot(ctx context.Context, workDir string) GitSnapshot {
	snap := GitSnapshot{
		PreDirtyFile: map[string]bool{},
	}
	if strings.TrimSpace(workDir) == "" {
		return snap
	}
	if _, err := runGit(ctx, workDir, "rev-parse", "--git-dir"); err != nil {
		return snap
	}
	snap.IsGit = true
	if sha, err := runGit(ctx, workDir, "rev-parse", "HEAD"); err == nil {
		snap.HeadSHA = strings.TrimSpace(sha)
	}
	status, err := runGit(ctx, workDir, "status", "--porcelain", "-uall")
	if err == nil {
		for _, p := range parsePorcelainPaths(status) {
			snap.PreDirtyFile[p] = true
		}
	}
	return snap
}

type ScopeCheckResult struct {
	Passed          bool
	ChangedPaths    []string
	ViolatingPaths  []string
	RolledBackPaths []string
}

func CheckAndEnforceScope(ctx context.Context, workDir string, pre GitSnapshot, g domain.PodGuardrails) (ScopeCheckResult, error) {
	res := ScopeCheckResult{Passed: true}
	if !pre.IsGit {
		return res, nil
	}

	postDirty := map[string]string{} // path -> porcelain XY code
	status, err := runGit(ctx, workDir, "status", "--porcelain", "-uall")
	if err != nil {
		return res, fmt.Errorf("scope check git status: %w", err)
	}
	for _, entry := range parsePorcelainEntries(status) {
		if isAoInternalRuntimePath(entry.path) {
			continue
		}
		if !pre.PreDirtyFile[entry.path] {
			postDirty[entry.path] = entry.code
		}
	}

	// Also catch committed changes if Pod committed directly onto HEAD
	postHead, _ := runGit(ctx, workDir, "rev-parse", "HEAD")
	postHead = strings.TrimSpace(postHead)
	headMoved := pre.HeadSHA != "" && postHead != "" && pre.HeadSHA != postHead
	if headMoved {
		diffOut, err := runGit(ctx, workDir, "diff", "--name-only", pre.HeadSHA+"..HEAD")
		if err == nil {
			for _, line := range strings.Split(diffOut, "\n") {
				p := filepath.ToSlash(strings.TrimSpace(line))
				if p == "" || isAoInternalRuntimePath(p) {
					continue
				}
				if _, exists := postDirty[p]; !exists {
					postDirty[p] = "CM" // committed
				}
			}
		}
	}

	changed := make([]string, 0, len(postDirty))
	for p := range postDirty {
		changed = append(changed, p)
	}
	sort.Strings(changed)
	res.ChangedPaths = changed

	var violating []string
	for _, p := range changed {
		if g.ReadOnly {
			violating = append(violating, p)
			continue
		}
		if matchesAnyPattern(p, g.ProtectedPaths) {
			violating = append(violating, p)
			continue
		}
		if len(g.AllowedPaths) > 0 && !matchesAnyPattern(p, g.AllowedPaths) {
			violating = append(violating, p)
		}
	}

	if len(violating) == 0 {
		return res, nil
	}

	res.Passed = false
	res.ViolatingPaths = violating

	if g.OnScopeViolation == "" || g.OnScopeViolation == domain.ScopeViolationRollbackAndFail {
		if headMoved && g.ReadOnly {
			_, _ = runGit(ctx, workDir, "reset", "--soft", pre.HeadSHA)
		}
		rolledBack := RollbackPaths(ctx, workDir, postDirty, violating)
		res.RolledBackPaths = rolledBack
	}
	return res, nil
}

func RollbackPaths(ctx context.Context, workDir string, statusMap map[string]string, violating []string) []string {
	var rolled []string
	absRoot, _ := filepath.Abs(workDir)
	for _, rel := range violating {
		code := statusMap[rel]
		full := filepath.Join(workDir, filepath.FromSlash(rel))
		absFull, err := filepath.Abs(full)
		if err != nil || !strings.HasPrefix(absFull, absRoot+string(filepath.Separator)) {
			continue
		}
		switch {
		case code == "??":
			if err := os.RemoveAll(absFull); err == nil {
				rolled = append(rolled, rel)
			}
		case strings.Contains(code, "A") && !strings.Contains(code, "M"):
			_, _ = runGit(ctx, workDir, "rm", "-rf", "--", rel)
			_ = os.RemoveAll(absFull)
			rolled = append(rolled, rel)
		default:
			if _, coutErr := runGit(ctx, workDir, "checkout", "HEAD", "--", rel); coutErr == nil {
				rolled = append(rolled, rel)
			}
		}
	}
	return rolled
}

// IsAoInternalRuntimePath reports whether p is an ephemeral ao control-plane artifact path.
func IsAoInternalRuntimePath(p string) bool {
	return isAoInternalRuntimePath(p)
}

func isAoInternalRuntimePath(p string) bool {
	p = filepath.ToSlash(strings.TrimSpace(p))
	return strings.HasPrefix(p, ".ao/runtime/") ||
		strings.HasPrefix(p, ".ao/artifacts/") ||
		strings.HasPrefix(p, ".ao/workflows/") ||
		p == ".ao/swarm_brief.md" ||
		p == ".ao/secrets.env" ||
		p == ".agents/rules/ao-pod-contract.md"
}

type porcelainEntry struct {
	code string
	path string
}

func parsePorcelainEntries(status string) []porcelainEntry {
	var out []porcelainEntry
	for _, line := range strings.Split(status, "\n") {
		if len(line) < 4 {
			continue
		}
		code := line[:2]
		rawPath := strings.TrimSpace(line[3:])
		if idx := strings.Index(rawPath, " -> "); idx >= 0 {
			rawPath = strings.TrimSpace(rawPath[idx+4:])
		}
		rawPath = strings.Trim(rawPath, `"`)
		rawPath = filepath.ToSlash(rawPath)
		if rawPath != "" {
			out = append(out, porcelainEntry{code: code, path: rawPath})
		}
	}
	return out
}

func parsePorcelainPaths(status string) []string {
	entries := parsePorcelainEntries(status)
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.path)
	}
	return out
}

// MatchesAnyPattern reports whether path matches any glob pattern in patterns.
func MatchesAnyPattern(path string, patterns []string) bool {
	return matchesAnyPattern(path, patterns)
}

// MatchGlob reports whether path matches a single ao scope glob pattern.
func MatchGlob(path, pat string) bool {
	return matchGlob(path, pat)
}

func matchesAnyPattern(path string, patterns []string) bool {
	p := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(path)), "./")
	for _, pat := range patterns {
		if matchGlob(p, pat) {
			return true
		}
	}
	return false
}

func matchGlob(path, pat string) bool {
	pat = strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(pat)), "./")
	if pat == "" {
		return false
	}
	if pat == "**" || pat == "*" {
		return true
	}
	if strings.HasSuffix(pat, "/") {
		return strings.HasPrefix(path, pat)
	}
	if strings.HasSuffix(pat, "/**") {
		prefix := strings.TrimSuffix(pat, "/**")
		return path == prefix || strings.HasPrefix(path, prefix+"/")
	}
	// Match against basename when pattern has no slash (e.g., "*.key", ".env*")
	if !strings.Contains(pat, "/") {
		if ok, _ := filepath.Match(pat, filepath.Base(path)); ok {
			return true
		}
		if ok, _ := filepath.Match(pat, path); ok {
			return true
		}
		return false
	}
	// Multi-segment glob with ** inside pattern
	if strings.Contains(pat, "**") {
		parts := strings.Split(pat, "**")
		if len(parts) == 2 {
			pre := strings.TrimSuffix(parts[0], "/")
			suf := strings.TrimPrefix(parts[1], "/")
			if pre != "" && !strings.HasPrefix(path, pre+"/") && path != pre {
				return false
			}
			if suf == "" {
				return true
			}
			return strings.HasSuffix(path, suf) || matchGlob(filepath.Base(path), suf)
		}
	}
	ok, _ := filepath.Match(pat, path)
	return ok
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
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
