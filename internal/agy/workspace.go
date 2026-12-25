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
	"sync"
	"time"

	"agy-orchestrator/internal/domain"
)

// MergeConflictError indicates a git merge conflict that was cleanly aborted.
type MergeConflictError struct {
	Branch     string
	BaseBranch string
	Files      []string
	Err        error
}

func (e *MergeConflictError) Error() string {
	if len(e.Files) > 0 {
		return fmt.Sprintf("merge conflict merging %s into %s (%s)", e.Branch, e.BaseBranch, strings.Join(e.Files, ", "))
	}
	return fmt.Sprintf("merge conflict merging %s into %s: %v", e.Branch, e.BaseBranch, e.Err)
}

func (e *MergeConflictError) Unwrap() error { return e.Err }

// PostMergeVerifyError indicates a post-merge verification command failed and baseBranch was rolled back cleanly.
type PostMergeVerifyError struct {
	Command    string
	Branch     string
	BaseBranch string
	Output     string
	Err        error
}

func (e *PostMergeVerifyError) Error() string {
	return fmt.Sprintf("post-merge verify failed (%s) merging %s into %s (rolled back): %s", e.Command, e.Branch, e.BaseBranch, strings.TrimSpace(e.Output))
}

func (e *PostMergeVerifyError) Unwrap() error { return e.Err }

type MergeOptions struct {
	CommitMessage   string
	PostMergeVerify []string
	VerifyTimeout   time.Duration
}

// WorkspaceManager prepares isolated workdirs (git_worktree, project_dir, or scratch_ro) and merges branches.
type WorkspaceManager struct {
	dataDir   string
	repoMu    sync.Mutex
	repoLocks map[string]*sync.Mutex
}

func NewWorkspaceManager(dataDir string) *WorkspaceManager {
	if strings.TrimSpace(dataDir) == "" {
		dataDir = "data"
	}
	return &WorkspaceManager{
		dataDir:   dataDir,
		repoLocks: map[string]*sync.Mutex{},
	}
}

func (wm *WorkspaceManager) lockForRepo(repoPath string) *sync.Mutex {
	key := strings.TrimSpace(repoPath)
	if abs, err := filepath.Abs(key); err == nil {
		key = abs
	}
	key = filepath.Clean(key)

	wm.repoMu.Lock()
	defer wm.repoMu.Unlock()
	if wm.repoLocks == nil {
		wm.repoLocks = map[string]*sync.Mutex{}
	}
	mu, ok := wm.repoLocks[key]
	if !ok {
		mu = &sync.Mutex{}
		wm.repoLocks[key] = mu
	}
	return mu
}

// WithRepoLock serializes mutating git operations targeting the same repository.
func (wm *WorkspaceManager) WithRepoLock(repoPath string, fn func() error) error {
	mu := wm.lockForRepo(repoPath)
	mu.Lock()
	defer mu.Unlock()
	return fn()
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
	return wm.MergeAndFinalize(ctx, repoPath, worktreePath, baseBranch, branchName, isolated, nil)
}

// MergeAndFinalize merges branchName into baseBranch under per-repo mutex protection and optionally runs afterMerge (still holding the repo lock).
func (wm *WorkspaceManager) MergeAndFinalize(ctx context.Context, repoPath, worktreePath, baseBranch, branchName string, isolated bool, afterMerge func(mergeSHA string) error) (string, error) {
	return wm.MergeAndFinalizeWithOptions(ctx, repoPath, worktreePath, baseBranch, branchName, isolated, MergeOptions{}, afterMerge)
}

// MergeAndFinalizeWithOptions merges branchName into baseBranch with custom commit message & optional post-merge verification (auto-rolling back baseBranch on verify failure).
func (wm *WorkspaceManager) MergeAndFinalizeWithOptions(ctx context.Context, repoPath, worktreePath, baseBranch, branchName string, isolated bool, opts MergeOptions, afterMerge func(mergeSHA string) error) (string, error) {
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

	mergeMsg := strings.TrimSpace(opts.CommitMessage)
	if mergeMsg == "" {
		mergeMsg = fmt.Sprintf("Merge branch '%s' into %s", branchName, baseBranch)
	}
	verifyTimeout := opts.VerifyTimeout
	if verifyTimeout <= 0 {
		verifyTimeout = 5 * time.Minute
	}

	var finalSHA string
	err := wm.WithRepoLock(repoPath, func() error {
		if isolated && strings.TrimSpace(worktreePath) != "" {
			refSpec := fmt.Sprintf("+refs/heads/%s:refs/heads/%s", branchName, branchName)
			if _, err := runGit(ctx, repoPath, "fetch", worktreePath, refSpec); err != nil {
				return fmt.Errorf("fetch isolated branch %s: %w", branchName, err)
			}
		}
		_ = ensureGitIdentity(ctx, repoPath)
		if _, err := runGit(ctx, repoPath, "checkout", baseBranch); err != nil {
			return fmt.Errorf("checkout baseBranch %s: %w", baseBranch, err)
		}
		preMergeSHA := wm.GetHeadSHA(repoPath)
		if _, merr := runGit(ctx, repoPath, "merge", "--no-ff", branchName, "-m", mergeMsg); merr != nil {
			confOut, _ := runGit(ctx, repoPath, "diff", "--name-only", "--diff-filter=U")
			var conflictFiles []string
			for _, ln := range strings.Split(confOut, "\n") {
				if t := strings.TrimSpace(ln); t != "" {
					conflictFiles = append(conflictFiles, t)
				}
			}
			_, _ = runGit(ctx, repoPath, "merge", "--abort")
			if len(conflictFiles) > 0 || strings.Contains(strings.ToLower(merr.Error()), "conflict") {
				return &MergeConflictError{
					Branch:     branchName,
					BaseBranch: baseBranch,
					Files:      conflictFiles,
					Err:        merr,
				}
			}
			return fmt.Errorf("merge %s into %s: %w", branchName, baseBranch, merr)
		}
		for _, verifyCmd := range opts.PostMergeVerify {
			vc := strings.TrimSpace(verifyCmd)
			if vc == "" {
				continue
			}
			vctx, vcancel := context.WithTimeout(ctx, verifyTimeout)
			cmd := exec.CommandContext(vctx, "sh", "-c", vc)
			cmd.Dir = repoPath
			outBytes, verr := cmd.CombinedOutput()
			vcancel()
			if verr != nil {
				if preMergeSHA != "" {
					_, _ = runGit(context.Background(), repoPath, "reset", "--hard", preMergeSHA)
				}
				outStr := string(outBytes)
				if len(outStr) > 1200 {
					outStr = outStr[len(outStr)-1200:]
				}
				return &PostMergeVerifyError{
					Command:    vc,
					Branch:     branchName,
					BaseBranch: baseBranch,
					Output:     outStr,
					Err:        verr,
				}
			}
		}
		finalSHA = wm.GetHeadSHA(repoPath)
		if afterMerge != nil {
			if cerr := afterMerge(finalSHA); cerr != nil {
				return cerr
			}
			finalSHA = wm.GetHeadSHA(repoPath)
		}
		return nil
	})
	return finalSHA, err
}

// StartWorktreeConflictMerge starts merging baseBranch into the item's worktree branch (leaving conflict markers
// strictly inside worktreePath for a scoped conflict-resolver Pod to resolve without touching repoPath/baseBranch).
func (wm *WorkspaceManager) StartWorktreeConflictMerge(ctx context.Context, repoPath, worktreePath, baseBranch string, isolated bool) ([]string, error) {
	if strings.TrimSpace(worktreePath) == "" || strings.TrimSpace(baseBranch) == "" {
		return nil, fmt.Errorf("worktreePath and baseBranch are required")
	}
	targetRef := baseBranch
	if isolated && strings.TrimSpace(repoPath) != "" {
		if _, err := runGit(ctx, worktreePath, "fetch", repoPath, baseBranch+":refs/remotes/ao-base/"+baseBranch); err != nil {
			return nil, fmt.Errorf("fetch base %s into isolated worktree: %w", baseBranch, err)
		}
		targetRef = "refs/remotes/ao-base/" + baseBranch
	}
	_, merr := runGit(ctx, worktreePath, "merge", "--no-commit", "--no-ff", targetRef)
	if merr == nil {
		// Clean merge with no conflicts — commit it
		_, _ = runGit(ctx, worktreePath, "commit", "-m", fmt.Sprintf("chore(ao): sync %s before batch merge", baseBranch))
		return nil, nil
	}
	confOut, _ := runGit(ctx, worktreePath, "diff", "--name-only", "--diff-filter=U")
	var files []string
	for _, ln := range strings.Split(confOut, "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			files = append(files, t)
		}
	}
	if len(files) == 0 {
		_, _ = runGit(ctx, worktreePath, "merge", "--abort")
		return nil, merr
	}
	return files, nil
}

// AbortWorktreeMerge cleanly aborts an in-progress conflict merge inside worktreePath.
func (wm *WorkspaceManager) AbortWorktreeMerge(ctx context.Context, worktreePath string) {
	if strings.TrimSpace(worktreePath) == "" {
		return
	}
	_, _ = runGit(ctx, worktreePath, "merge", "--abort")
}

// RemoveWorktree cleanly reaps stray child processes and removes a linked worktree or isolated clone without touching repoPath.
func (wm *WorkspaceManager) RemoveWorktree(ctx context.Context, repoPath, worktreePath string, isolated bool) error {
	wt := strings.TrimSpace(worktreePath)
	if wt == "" {
		return nil
	}
	absWT, _ := filepath.Abs(wt)
	absRepo, _ := filepath.Abs(strings.TrimSpace(repoPath))
	if absRepo != "" && filepath.Clean(absWT) == filepath.Clean(absRepo) {
		return fmt.Errorf("refusing to remove main repo path %s as worktree", absWT)
	}
	ReapWorktreeProcesses(absWT)
	if !isolated && absRepo != "" {
		return wm.WithRepoLock(absRepo, func() error {
			if _, err := runGit(ctx, absRepo, "worktree", "remove", "--force", absWT); err == nil {
				_, _ = runGit(ctx, absRepo, "worktree", "prune")
				return nil
			}
			if rerr := os.RemoveAll(absWT); rerr != nil {
				return rerr
			}
			_, _ = runGit(ctx, absRepo, "worktree", "prune")
			return nil
		})
	}
	return os.RemoveAll(absWT)
}

// ManagedWorktreeInfo describes one ao-managed worktree under <repo>/.worktrees/rm_*.
type ManagedWorktreeInfo struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Branch     string `json:"branch"`
	Linked     bool   `json:"linked"`
	Dirty      bool   `json:"dirty"`
	MergedInto bool   `json:"mergedInto"`
	RoomID     string `json:"roomId"`
}

// ListManagedWorktrees lists ao-managed .worktrees/rm_* directories (never touching research or user-created worktrees).
func ListManagedWorktrees(ctx context.Context, repoPath, baseBranch string) ([]ManagedWorktreeInfo, error) {
	absRepo, err := filepath.Abs(strings.TrimSpace(repoPath))
	if err != nil {
		return nil, err
	}
	wtRoot := filepath.Join(absRepo, ".worktrees")
	entries, err := os.ReadDir(wtRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return []ManagedWorktreeInfo{}, nil
		}
		return nil, err
	}
	if strings.TrimSpace(baseBranch) == "" {
		if br, berr := runGit(ctx, absRepo, "rev-parse", "--abbrev-ref", "HEAD"); berr == nil {
			baseBranch = strings.TrimSpace(br)
		}
	}
	mergedSet := map[string]bool{}
	if baseBranch != "" {
		if out, merr := runGit(ctx, absRepo, "branch", "--merged", baseBranch, "--format=%(refname:short)"); merr == nil {
			for _, ln := range strings.Split(out, "\n") {
				if t := strings.TrimSpace(ln); t != "" {
					mergedSet[t] = true
				}
			}
		}
	}

	var out []ManagedWorktreeInfo
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "rm_") {
			continue
		}
		wtPath := filepath.Join(wtRoot, e.Name())
		info := ManagedWorktreeInfo{
			Name:   e.Name(),
			Path:   wtPath,
			RoomID: e.Name(),
			Linked: isLinkedWorktree(wtPath),
		}
		if br, berr := runGit(ctx, wtPath, "rev-parse", "--abbrev-ref", "HEAD"); berr == nil {
			info.Branch = strings.TrimSpace(br)
		}
		if st, serr := runGit(ctx, wtPath, "status", "--porcelain"); serr == nil && strings.TrimSpace(st) != "" {
			info.Dirty = true
		}
		if info.Branch != "" && mergedSet[info.Branch] {
			info.MergedInto = true
		} else if info.Branch == "" {
			// Check if ao/<roomId> branch is already merged or deleted
			cand := "ao/" + e.Name()
			if mergedSet[cand] {
				info.Branch = cand
				info.MergedInto = true
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// DeleteBranch removes a local ao/* branch cleanly after its worktree has been removed.
func DeleteManagedBranch(ctx context.Context, repoPath, branch string, force bool) error {
	br := strings.TrimSpace(branch)
	if !strings.HasPrefix(br, "ao/") {
		return nil
	}
	flag := "-d"
	if force {
		flag = "-D"
	}
	_, err := runGit(ctx, repoPath, "branch", flag, br)
	return err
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
		".ao/secrets.env",
		".agents/rules/ao-pod-contract.md",
	}
}

// EnsureGitignoreEntries appends missing entries to <repoPath>/.gitignore cleanly.
func EnsureGitignoreEntries(repoPath string, patterns ...string) error {
	if strings.TrimSpace(repoPath) == "" || len(patterns) == 0 {
		return nil
	}
	giPath := filepath.Join(repoPath, ".gitignore")
	existingBytes, err := os.ReadFile(giPath)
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
	return os.WriteFile(giPath, []byte(buf.String()), 0o644)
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
