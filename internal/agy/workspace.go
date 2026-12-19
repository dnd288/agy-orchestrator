package agy

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"agy-orchestrator/internal/domain"
)

// WorkspaceManager prepares isolated workdirs (git_worktree, project_dir, or scratch_ro) and merges branches.
type WorkspaceManager struct {
	dataDir string
}

func NewWorkspaceManager(dataDir string) *WorkspaceManager {
	if strings.TrimSpace(dataDir) == "" {
		dataDir = "data"
	}
	return &WorkspaceManager{dataDir: dataDir}
}

type PreparedWorkspace struct {
	Mode            string
	WorkDir         string
	WorktreePath    string
	BranchName      string
	BaseBranch      string
	IsolatedGitMeta bool
	EvidenceDir     string
	ValidEvKeys     []string
}

func (wm *WorkspaceManager) Prepare(ctx context.Context, room domain.Room, attemptID string, evidence []domain.EvidenceItem) (PreparedWorkspace, error) {
	mode := strings.TrimSpace(room.WorkspaceMode)
	if mode == "" {
		mode = domain.WorkspaceProjectDir
	}
	switch mode {
	case domain.WorkspaceScratchRO:
		return wm.prepareScratchRO(room, attemptID, evidence)
	case domain.WorkspaceProjectDir:
		return wm.prepareProjectDir(ctx, room, evidence)
	case domain.WorkspaceGitWorktree:
		return wm.prepareGitWorktree(ctx, room, evidence)
	default:
		return PreparedWorkspace{}, fmt.Errorf("unsupported workspace_mode %q", mode)
	}
}

func (wm *WorkspaceManager) prepareScratchRO(room domain.Room, attemptID string, evidence []domain.EvidenceItem) (PreparedWorkspace, error) {
	workDir := filepath.Join(wm.dataDir, "workspaces", safeSegment(room.ID, "room"), safeSegment(attemptID, "att"))
	evDir := filepath.Join(workDir, ".ao", "runtime", "evidence")
	if err := os.MkdirAll(evDir, 0o755); err != nil {
		return PreparedWorkspace{}, fmt.Errorf("mkdir scratch workspace: %w", err)
	}
	evKeys, err := writeEvidenceDir(evDir, evidence)
	if err != nil {
		return PreparedWorkspace{}, err
	}
	return PreparedWorkspace{
		Mode:        domain.WorkspaceScratchRO,
		WorkDir:     workDir,
		EvidenceDir: evDir,
		ValidEvKeys: evKeys,
	}, nil
}

func (wm *WorkspaceManager) prepareProjectDir(ctx context.Context, room domain.Room, evidence []domain.EvidenceItem) (PreparedWorkspace, error) {
	workDir := strings.TrimSpace(room.RepoPath)
	if workDir == "" {
		workDir = filepath.Join(wm.dataDir, "workspaces", safeSegment(room.ID, "room"))
	}
	if abs, err := filepath.Abs(workDir); err == nil {
		workDir = abs
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return PreparedWorkspace{}, fmt.Errorf("mkdir project workdir: %w", err)
	}
	if isGitRepo(ctx, workDir) {
		_ = ensureGitIdentity(ctx, workDir)
		_ = EnsureGitInfoExclude(workDir, DefaultRuntimeExcludePatterns()...)
	}
	evDir := filepath.Join(workDir, ".ao", "runtime", "evidence")
	evKeys, err := writeEvidenceDir(evDir, evidence)
	if err != nil {
		return PreparedWorkspace{}, err
	}
	return PreparedWorkspace{
		Mode:        domain.WorkspaceProjectDir,
		WorkDir:     workDir,
		BaseBranch:  room.BaseBranch,
		EvidenceDir: evDir,
		ValidEvKeys: evKeys,
	}, nil
}

func (wm *WorkspaceManager) prepareGitWorktree(ctx context.Context, room domain.Room, evidence []domain.EvidenceItem) (PreparedWorkspace, error) {
	repoPath := strings.TrimSpace(room.RepoPath)
	if repoPath == "" {
		return PreparedWorkspace{}, fmt.Errorf("git_worktree requires room.repoPath")
	}
	if abs, err := filepath.Abs(repoPath); err == nil {
		repoPath = abs
	}
	baseBranch := strings.TrimSpace(room.BaseBranch)
	if baseBranch == "" {
		baseBranch = "main"
	}
	if err := ensureLocalRepoReady(ctx, repoPath, baseBranch); err != nil {
		return PreparedWorkspace{}, err
	}
	branchName := strings.TrimSpace(room.BranchName)
	if branchName == "" {
		branchName = "ao/" + safeSegment(room.ID, "task")
	}
	wtPath := strings.TrimSpace(room.WorktreePath)
	if wtPath == "" {
		wtPath = filepath.Join(repoPath, ".worktrees", safeSegment(room.ID, "task"))
		_ = EnsureGitInfoExclude(repoPath, ".worktrees/")
	}
	if absWT, err := filepath.Abs(wtPath); err == nil {
		wtPath = absWT
	}

	isolated := room.IsolatedGitMeta
	if isGitRepo(ctx, wtPath) {
		if !isLinkedWorktree(wtPath) {
			isolated = true
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(wtPath), 0o755); err != nil {
			return PreparedWorkspace{}, fmt.Errorf("mkdir worktree parent: %w", err)
		}
		if !isolated {
			if err := createLinkedWorktree(ctx, repoPath, wtPath, baseBranch, branchName); err != nil {
				_ = os.RemoveAll(wtPath)
				isolated = true
			}
		}
		if isolated {
			if err := createIsolatedWorktree(ctx, repoPath, wtPath, baseBranch, branchName); err != nil {
				return PreparedWorkspace{}, err
			}
		}
	}

	_ = ensureGitIdentity(ctx, wtPath)
	_ = EnsureGitInfoExclude(wtPath, DefaultRuntimeExcludePatterns()...)

	evDir := filepath.Join(wtPath, ".ao", "runtime", "evidence")
	evKeys, err := writeEvidenceDir(evDir, evidence)
	if err != nil {
		return PreparedWorkspace{}, err
	}
	return PreparedWorkspace{
		Mode:            domain.WorkspaceGitWorktree,
		WorkDir:         wtPath,
		WorktreePath:    wtPath,
		BranchName:      branchName,
		BaseBranch:      baseBranch,
		IsolatedGitMeta: isolated,
		EvidenceDir:     evDir,
		ValidEvKeys:     evKeys,
	}, nil
}

func (wm *WorkspaceManager) MergeWorktree(ctx context.Context, repoPath, worktreePath, baseBranch, branchName string, isolated bool) (string, error) {
	if strings.TrimSpace(baseBranch) == "" {
		baseBranch = "main"
	}
	if strings.TrimSpace(worktreePath) != "" {
		_ = ensureGitIdentity(ctx, worktreePath)
		_ = EnsureGitInfoExclude(worktreePath, DefaultRuntimeExcludePatterns()...)
		if st, err := runGit(ctx, worktreePath, "status", "--porcelain"); err == nil && strings.TrimSpace(st) != "" {
			if _, err := runGit(ctx, worktreePath, "add", "-A"); err != nil {
				return "", fmt.Errorf("git add in worktree: %w", err)
			}
			msg := "ao: commit changes"
			if branchName != "" {
				msg = fmt.Sprintf("ao: commit %s", branchName)
			}
			if _, err := runGit(ctx, worktreePath, "commit", "-m", msg); err != nil {
				return "", fmt.Errorf("git commit in worktree: %w", err)
			}
		}
		if strings.TrimSpace(branchName) == "" {
			if br, err := runGit(ctx, worktreePath, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
				branchName = strings.TrimSpace(br)
			}
		}
	}
	if strings.TrimSpace(repoPath) == "" || strings.TrimSpace(branchName) == "" {
		return "", fmt.Errorf("repoPath and branchName are required for merge")
	}
	if isolated && strings.TrimSpace(worktreePath) != "" {
		refSpec := fmt.Sprintf("+refs/heads/%s:refs/heads/%s", branchName, branchName)
		if _, err := runGit(ctx, repoPath, "fetch", worktreePath, refSpec); err != nil {
			return "", fmt.Errorf("fetch isolated branch %s: %w", branchName, err)
		}
	}
	_ = ensureGitIdentity(ctx, repoPath)
	if _, err := runGit(ctx, repoPath, "checkout", baseBranch); err != nil {
		return "", fmt.Errorf("checkout baseBranch %s: %w", baseBranch, err)
	}
	if _, err := runGit(ctx, repoPath, "merge", "--no-ff", branchName, "-m", fmt.Sprintf("Merge branch '%s' into %s", branchName, baseBranch)); err != nil {
		return "", fmt.Errorf("merge %s into %s: %w", branchName, baseBranch, err)
	}
	return wm.GetHeadSHA(repoPath), nil
}

func (wm *WorkspaceManager) GetHeadSHA(dir string) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	out, err := runGit(context.Background(), dir, "rev-parse", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func DefaultRuntimeExcludePatterns() []string {
	return []string{
		".ao/runtime/",
		".ao/artifacts/",
		".ao/workflows/",
		".ao/swarm_brief.md",
		".agents/rules/ao-pod-contract.md",
	}
}

func EnsureGitInfoExclude(gitDirOrWorktree string, patterns ...string) error {
	commonDir, err := runGit(context.Background(), gitDirOrWorktree, "rev-parse", "--git-common-dir")
	if err != nil {
		return err
	}
	commonDir = strings.TrimSpace(commonDir)
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(gitDirOrWorktree, commonDir)
	}
	excludePath := filepath.Join(commonDir, "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		return err
	}
	existingBytes, err := os.ReadFile(excludePath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	content := string(existingBytes)
	existingLines := map[string]bool{}
	for _, line := range strings.Split(content, "\n") {
		existingLines[strings.TrimSpace(line)] = true
	}
	var toAdd []string
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p != "" && !existingLines[p] {
			toAdd = append(toAdd, p)
			existingLines[p] = true
		}
	}
	if len(toAdd) == 0 {
		return nil
	}
	var buf strings.Builder
	buf.WriteString(content)
	if len(content) > 0 && !strings.HasSuffix(content, "\n") {
		buf.WriteByte('\n')
	}
	for _, p := range toAdd {
		buf.WriteString(p)
		buf.WriteByte('\n')
	}
	return os.WriteFile(excludePath, []byte(buf.String()), 0o644)
}

func isGitRepo(ctx context.Context, dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	_, err := runGit(ctx, dir, "rev-parse", "--git-dir")
	return err == nil
}

func isLinkedWorktree(wtPath string) bool {
	st, err := os.Stat(filepath.Join(wtPath, ".git"))
	return err == nil && !st.IsDir()
}

func ensureLocalRepoReady(ctx context.Context, repoPath, baseBranch string) error {
	if _, err := runGit(ctx, repoPath, "rev-parse", "--git-dir"); err != nil {
		return fmt.Errorf("%s is not a git repo: %w", repoPath, err)
	}
	if _, err := runGit(ctx, repoPath, "rev-parse", "--verify", "HEAD"); err != nil {
		_ = ensureGitIdentity(ctx, repoPath)
		_, _ = runGit(ctx, repoPath, "symbolic-ref", "HEAD", "refs/heads/"+baseBranch)
		if st, _ := runGit(ctx, repoPath, "status", "--porcelain"); strings.TrimSpace(st) != "" {
			_, _ = runGit(ctx, repoPath, "add", "-A")
			_, _ = runGit(ctx, repoPath, "commit", "-m", "chore: initial commit")
		} else {
			_, _ = runGit(ctx, repoPath, "commit", "--allow-empty", "-m", "chore: initial commit")
		}
	}
	if _, err := runGit(ctx, repoPath, "rev-parse", "--verify", "refs/heads/"+baseBranch); err != nil {
		if _, err := runGit(ctx, repoPath, "branch", baseBranch, "HEAD"); err != nil {
			return fmt.Errorf("ensure base branch %s: %w", baseBranch, err)
		}
	}
	return nil
}

func createLinkedWorktree(ctx context.Context, repoPath, wtPath, baseBranch, branchName string) error {
	_, _ = runGit(ctx, repoPath, "worktree", "prune")
	if _, err := runGit(ctx, repoPath, "rev-parse", "--verify", "refs/heads/"+branchName); err == nil {
		_, err = runGit(ctx, repoPath, "worktree", "add", wtPath, branchName)
		return err
	}
	_, err := runGit(ctx, repoPath, "worktree", "add", "-b", branchName, wtPath, baseBranch)
	return err
}

func createIsolatedWorktree(ctx context.Context, repoPath, wtPath, baseBranch, branchName string) error {
	if _, err := runGit(ctx, "", "clone", "--no-hardlinks", "--branch", baseBranch, repoPath, wtPath); err != nil {
		if _, err2 := runGit(ctx, "", "clone", "--no-hardlinks", repoPath, wtPath); err2 != nil {
			return fmt.Errorf("isolated git clone: %w", err2)
		}
	}
	if _, err := runGit(ctx, wtPath, "rev-parse", "--verify", "refs/heads/"+branchName); err == nil {
		_, err = runGit(ctx, wtPath, "checkout", branchName)
		return err
	}
	_, err := runGit(ctx, wtPath, "checkout", "-b", branchName)
	return err
}

func ensureGitIdentity(ctx context.Context, dir string) error {
	if name, err := runGit(ctx, dir, "config", "user.name"); err != nil || strings.TrimSpace(name) == "" {
		_, _ = runGit(ctx, dir, "config", "user.name", "Agy Orchestrator")
	}
	if email, err := runGit(ctx, dir, "config", "user.email"); err != nil || strings.TrimSpace(email) == "" {
		_, _ = runGit(ctx, dir, "config", "user.email", "ao@local")
	}
	return nil
}

func writeEvidenceDir(evDir string, items []domain.EvidenceItem) ([]string, error) {
	if err := os.MkdirAll(evDir, 0o755); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(items))
	for _, ev := range items {
		keys = append(keys, ev.EvKey)
		name := safeSegment(ev.EvKey, "ev") + ".txt"
		var b strings.Builder
		b.WriteString(fmt.Sprintf("# %s — %s\n", ev.EvKey, ev.Title))
		if ev.SourceURL != "" {
			b.WriteString("Source: " + ev.SourceURL + "\n")
		}
		b.WriteString("\n" + ev.ContentText + "\n")
		if err := os.WriteFile(filepath.Join(evDir, name), []byte(b.String()), 0o644); err != nil {
			return nil, err
		}
	}
	return keys, nil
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

var safeSegRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func safeSegment(s, fallback string) string {
	clean := safeSegRe.ReplaceAllString(strings.TrimSpace(s), "-")
	clean = strings.Trim(clean, "-.")
	if clean == "" {
		return fallback
	}
	return clean
}
