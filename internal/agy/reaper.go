package agy

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ReapProcessGroup sends SIGTERM then SIGKILL to a process group (-pid) after a Pod exits,
// ensuring backgrounded child processes (e.g. vite/esbuild/dotnet test servers) do not leak as zombies.
func ReapProcessGroup(pid int) {
	if pid <= 1 {
		return
	}
	if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil {
		return
	}
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(-pid, 0); err != nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}

// ReapWorktreeProcesses scans Linux /proc for stray processes whose cwd or command line is scoped
// strictly inside worktreePath (skipping ao itself, PID 1, and unrelated directories) and terminates them.
func ReapWorktreeProcesses(worktreePath string) int {
	wt := strings.TrimSpace(worktreePath)
	if wt == "" {
		return 0
	}
	absWT, err := filepath.Abs(wt)
	if err != nil {
		return 0
	}
	absWT = filepath.Clean(absWT)
	if absWT == "/" || absWT == "." {
		return 0
	}
	if home, herr := os.UserHomeDir(); herr == nil && filepath.Clean(home) == absWT {
		return 0
	}
	// Safety rail: only auto-reap isolated worktree or scratch workspace paths, never arbitrary root repos.
	if !strings.Contains(absWT, string(filepath.Separator)+".worktrees"+string(filepath.Separator)) &&
		!strings.Contains(absWT, string(filepath.Separator)+"workspaces"+string(filepath.Separator)) {
		return 0
	}

	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	selfPID := os.Getpid()
	parentPID := os.Getppid()
	prefix := absWT + string(filepath.Separator)

	var victims []int
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, perr := strconv.Atoi(e.Name())
		if perr != nil || pid <= 1 || pid == selfPID || pid == parentPID {
			continue
		}
		procDir := filepath.Join("/proc", e.Name())
		cmdBytes, _ := os.ReadFile(filepath.Join(procDir, "cmdline"))
		cmdStr := strings.ReplaceAll(string(cmdBytes), "\x00", " ")
		if strings.Contains(cmdStr, "ao serve") || strings.Contains(cmdStr, "agy-orchestrator/ao") {
			continue
		}
		matched := false
		if cwd, cerr := os.Readlink(filepath.Join(procDir, "cwd")); cerr == nil {
			cleanCwd := filepath.Clean(cwd)
			if cleanCwd == absWT || strings.HasPrefix(cleanCwd, prefix) {
				matched = true
			}
		}
		if !matched && strings.Contains(cmdStr, prefix) {
			matched = true
		}
		if matched {
			victims = append(victims, pid)
		}
	}
	if len(victims) == 0 {
		return 0
	}

	for _, pid := range victims {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
	deadline := time.Now().Add(350 * time.Millisecond)
	for time.Now().Before(deadline) {
		anyAlive := false
		for _, pid := range victims {
			if syscall.Kill(pid, 0) == nil {
				anyAlive = true
				break
			}
		}
		if !anyAlive {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, pid := range victims {
		if syscall.Kill(pid, 0) == nil {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	return len(victims)
}
