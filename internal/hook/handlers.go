package hook

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"agy-orchestrator/internal/guardrail"
	"agy-orchestrator/internal/playbook"
)

type ToolCallInput struct {
	ID   string         `json:"id,omitempty"`
	Name string         `json:"name,omitempty"`
	Args map[string]any `json:"args,omitempty"`
}

type HookInput struct {
	ConversationID        string         `json:"conversationId,omitempty"`
	RootConversationID    string         `json:"rootConversationId,omitempty"`
	WorkspacePaths        []string       `json:"workspacePaths,omitempty"`
	TranscriptPath        string         `json:"transcriptPath,omitempty"`
	ArtifactDirectoryPath string         `json:"artifactDirectoryPath,omitempty"`
	ModelName             string         `json:"modelName,omitempty"`
	LastUserInput         string         `json:"lastUserInput,omitempty"`
	HookEventName         string         `json:"hookEventName,omitempty"`
	Cwd                   string         `json:"cwd,omitempty"`
	StepIdx               int            `json:"stepIdx,omitempty"`
	Error                 string         `json:"error,omitempty"`
	ToolCall              *ToolCallInput `json:"toolCall,omitempty"`
	ExecutionNum          int            `json:"executionNum,omitempty"`
	TerminationReason     string         `json:"terminationReason,omitempty"`
	FullyIdle             bool           `json:"fullyIdle,omitempty"`
	ContinuationActive    bool           `json:"continuationActive,omitempty"`
}

type PreToolUseOutput struct {
	Decision string `json:"decision,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

type PostToolUseOutput struct{}

type StopOutput struct {
	Decision string `json:"decision,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

type hookState struct {
	Subagents   map[string]int `json:"subagents,omitempty"`
	StopRetries map[string]int `json:"stopRetries,omitempty"`
}

func (in HookInput) stateKey() string {
	if strings.TrimSpace(in.RootConversationID) != "" {
		return strings.TrimSpace(in.RootConversationID)
	}
	if strings.TrimSpace(in.ConversationID) != "" {
		return strings.TrimSpace(in.ConversationID)
	}
	return "default"
}

func (in HookInput) resolveStateFile(eff EffectivePolicy) string {
	if strings.TrimSpace(eff.StateFile) != "" {
		return strings.TrimSpace(eff.StateFile)
	}
	if strings.TrimSpace(in.ArtifactDirectoryPath) != "" {
		return filepath.Join(in.ArtifactDirectoryPath, "scratch", ".ao_hook_state.json")
	}
	sum := sha256.Sum256([]byte(eff.WorkDir + "|" + in.stateKey()))
	return filepath.Join(os.TempDir(), "ao-hook-state-"+hex.EncodeToString(sum[:8])+".json")
}

func withStateLock(stateFile string, fn func(st *hookState) (save bool)) {
	if strings.TrimSpace(stateFile) == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(stateFile), 0o700)
	lockFile := stateFile + ".lock"
	lf, err := os.OpenFile(lockFile, os.O_CREATE|os.O_RDWR, 0o600)
	if err == nil {
		_ = syscall.Flock(int(lf.Fd()), syscall.LOCK_EX)
		defer func() {
			_ = syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
			_ = lf.Close()
		}()
	}

	st := hookState{
		Subagents:   map[string]int{},
		StopRetries: map[string]int{},
	}
	if raw, rerr := os.ReadFile(stateFile); rerr == nil && len(bytes.TrimSpace(raw)) > 0 {
		_ = json.Unmarshal(raw, &st)
		if st.Subagents == nil {
			st.Subagents = map[string]int{}
		}
		if st.StopRetries == nil {
			st.StopRetries = map[string]int{}
		}
	}
	if fn(&st) {
		if raw, merr := json.Marshal(&st); merr == nil {
			tmp := stateFile + ".tmp"
			if werr := os.WriteFile(tmp, raw, 0o600); werr == nil {
				_ = os.Rename(tmp, stateFile)
			}
		}
	}
}

func HandlePreToolUse(in HookInput, eff EffectivePolicy) PreToolUseOutput {
	if in.ToolCall == nil {
		return PreToolUseOutput{}
	}
	name := strings.ToLower(strings.TrimSpace(in.ToolCall.Name))
	args := in.ToolCall.Args

	switch name {
	case "edit_file", "write_file", "write_to_file", "replace_file_content", "multi_replace_file_content", "mcp_agy-fast_fast_apply_edits":
		paths := extractEditedPaths(name, args, firstNonEmptyStr(in.Cwd, eff.WorkDir))
		for _, p := range paths {
			rel, inside := relativeToWorkDir(eff.WorkDir, p)
			if eff.ReadOnly {
				reason := fmt.Sprintf("AO hook blocked write to %q: role is STRICT READ-ONLY.", relOrRaw(rel, p))
				AppendEvent(eff.LogFile, HookEvent{Event: "PreToolUse", Action: "deny", ToolName: name, Target: relOrRaw(rel, p), Reason: reason})
				return PreToolUseOutput{Decision: "deny", Reason: reason}
			}
			if !inside {
				if len(eff.AllowedPaths) > 0 {
					reason := fmt.Sprintf("AO hook blocked write outside workspace root: %q", p)
					AppendEvent(eff.LogFile, HookEvent{Event: "PreToolUse", Action: "deny", ToolName: name, Target: p, Reason: reason})
					return PreToolUseOutput{Decision: "deny", Reason: reason}
				}
				continue
			}
			if guardrail.MatchesAnyPattern(rel, eff.ProtectedPaths) {
				reason := fmt.Sprintf("AO hook blocked write to protected path %q.", rel)
				AppendEvent(eff.LogFile, HookEvent{Event: "PreToolUse", Action: "deny", ToolName: name, Target: rel, Reason: reason})
				return PreToolUseOutput{Decision: "deny", Reason: reason}
			}
			if len(eff.AllowedPaths) > 0 && !guardrail.MatchesAnyPattern(rel, eff.AllowedPaths) {
				reason := fmt.Sprintf("AO hook blocked write outside allowed_paths: %q (allowed: %s)", rel, strings.Join(eff.AllowedPaths, ", "))
				AppendEvent(eff.LogFile, HookEvent{Event: "PreToolUse", Action: "deny", ToolName: name, Target: rel, Reason: reason})
				return PreToolUseOutput{Decision: "deny", Reason: reason}
			}
		}
		return PreToolUseOutput{}

	case "run_command", "mcp_agy-fast_fast_run_checks":
		cmds := extractShellCommands(name, args)
		for _, cmd := range cmds {
			low := strings.ToLower(cmd)
			if strings.Contains(low, ".ao/secrets.env") {
				reason := "AO hook blocked shell access to .ao/secrets.env (use role-scoped env_vars instead)."
				AppendEvent(eff.LogFile, HookEvent{Event: "PreToolUse", Action: "deny", ToolName: name, Target: ".ao/secrets.env", Reason: reason})
				return PreToolUseOutput{Decision: "deny", Reason: reason}
			}
			if eff.BlockDestructive && playbook.IsDestructiveCommand(cmd) {
				reason := "AO hook blocked destructive command."
				AppendEvent(eff.LogFile, HookEvent{Event: "PreToolUse", Action: "deny", ToolName: name, Target: truncate(cmd, 120), Reason: reason})
				return PreToolUseOutput{Decision: "deny", Reason: reason}
			}
			for _, pat := range eff.ExtraBlockedCommands {
				pat = strings.TrimSpace(pat)
				if pat != "" && strings.Contains(low, strings.ToLower(pat)) {
					reason := fmt.Sprintf("AO hook blocked command matching project policy %q.", pat)
					AppendEvent(eff.LogFile, HookEvent{Event: "PreToolUse", Action: "deny", ToolName: name, Target: truncate(cmd, 120), Reason: reason})
					return PreToolUseOutput{Decision: "deny", Reason: reason}
				}
			}
			if eff.ReadOnly && IsMutatingShellCommand(cmd, eff.ExternalTools) {
				reason := fmt.Sprintf("AO hook blocked mutating shell command in read-only role: %s", truncate(cmd, 120))
				AppendEvent(eff.LogFile, HookEvent{Event: "PreToolUse", Action: "deny", ToolName: name, Target: truncate(cmd, 120), Reason: reason})
				return PreToolUseOutput{Decision: "deny", Reason: reason}
			}
		}
		return PreToolUseOutput{}

	case "invoke_subagent", "swarm":
		if eff.MaxSubagents <= 0 {
			return PreToolUseOutput{}
		}
		delta := subagentSpawnDelta(name, args)
		if delta <= 0 {
			return PreToolUseOutput{}
		}
		var deny bool
		var next int
		sf := in.resolveStateFile(eff)
		key := in.stateKey()
		withStateLock(sf, func(st *hookState) bool {
			next = st.Subagents[key] + delta
			if next > eff.MaxSubagents && !strings.EqualFold(eff.SubagentPolicy, "warn") {
				deny = true
				return false
			}
			st.Subagents[key] = next
			return true
		})
		if deny {
			reason := fmt.Sprintf("AO hook blocked subagent spawn: would exceed max_subagents (%d > %d).", next, eff.MaxSubagents)
			AppendEvent(eff.LogFile, HookEvent{Event: "PreToolUse", Action: "deny", ToolName: name, Target: fmt.Sprintf("%d/%d", next, eff.MaxSubagents), Reason: reason})
			return PreToolUseOutput{Decision: "deny", Reason: reason}
		}
		return PreToolUseOutput{}
	}

	return PreToolUseOutput{}
}

func HandlePostToolUse(in HookInput, eff EffectivePolicy) PostToolUseOutput {
	if in.ToolCall == nil || strings.TrimSpace(in.Error) != "" || len(eff.PostEditFormatters) == 0 {
		return PostToolUseOutput{}
	}
	name := strings.ToLower(strings.TrimSpace(in.ToolCall.Name))
	switch name {
	case "edit_file", "write_file", "write_to_file", "replace_file_content", "multi_replace_file_content", "mcp_agy-fast_fast_apply_edits":
	default:
		return PostToolUseOutput{}
	}

	paths := extractEditedPaths(name, in.ToolCall.Args, firstNonEmptyStr(in.Cwd, eff.WorkDir))
	for _, p := range paths {
		rel, inside := relativeToWorkDir(eff.WorkDir, p)
		target := p
		if inside {
			target = rel
		}
		for _, rule := range eff.PostEditFormatters {
			if !matchesFormatRule(target, rule) {
				continue
			}
			timeoutSec := rule.TimeoutSec
			if timeoutSec <= 0 {
				timeoutSec = DefaultFormatTimeout
			}
			cmdStr := strings.ReplaceAll(rule.Command, "{{file}}", shellQuote(target))
			started := time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSec)*time.Second)
			cmd := exec.CommandContext(ctx, "bash", "-lc", cmdStr)
			cmd.Dir = eff.WorkDir
			var out bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &out
			err := cmd.Run()
			cancel()
			dur := time.Since(started).Milliseconds()
			if err != nil {
				AppendEvent(eff.LogFile, HookEvent{
					Event:      "PostToolUse",
					Action:     "lint_warn",
					ToolName:   name,
					Target:     target,
					Reason:     truncate(strings.TrimSpace(out.String()+" "+err.Error()), 240),
					DurationMs: dur,
				})
			} else {
				AppendEvent(eff.LogFile, HookEvent{
					Event:      "PostToolUse",
					Action:     "format",
					ToolName:   name,
					Target:     target,
					Reason:     truncate(rule.Command, 120),
					DurationMs: dur,
				})
			}
		}
	}
	return PostToolUseOutput{}
}

func HandleStop(in HookInput, eff EffectivePolicy) StopOutput {
	if in.TerminationReason != "" && in.TerminationReason != "NO_TOOL_CALL" {
		return StopOutput{}
	}
	if eff.ReadOnly {
		return StopOutput{}
	}
	if len(eff.FastVerifyCommands) == 0 && !eff.RequireCleanGit {
		return StopOutput{}
	}
	// Avoid slowing down interactive Q&A turns with no repo edits.
	if !eff.InPod && isGitWorkingTreeClean(eff.WorkDir) {
		return StopOutput{}
	}

	sf := in.resolveStateFile(eff)
	key := in.stateKey()
	retries := 0
	withStateLock(sf, func(st *hookState) bool {
		retries = st.StopRetries[key]
		return false
	})
	maxRetries := eff.EffectiveMaxStopRetries()
	if retries >= maxRetries {
		AppendEvent(eff.LogFile, HookEvent{
			Event:  "Stop",
			Action: "allow",
			Reason: fmt.Sprintf("max stop retries reached (%d/%d)", retries, maxRetries),
		})
		return StopOutput{}
	}

	var failures []string
	for _, rawCmd := range eff.FastVerifyCommands {
		cmdStr := strings.TrimSpace(rawCmd)
		if cmdStr == "" || playbook.IsDestructiveCommand(cmdStr) {
			continue
		}
		started := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		cmd := exec.CommandContext(ctx, "bash", "-lc", cmdStr)
		cmd.Dir = eff.WorkDir
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		err := cmd.Run()
		cancel()
		dur := time.Since(started).Milliseconds()
		if err != nil {
			code := 1
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			}
			tail := out.String()
			if len(tail) > 2000 {
				tail = tail[len(tail)-2000:]
			}
			failures = append(failures, fmt.Sprintf("Command `%s` failed (exit %d, %dms):\n%s", cmdStr, code, dur, strings.TrimSpace(tail)))
			break
		}
	}

	if len(failures) == 0 && eff.RequireCleanGit {
		if out, err := runGitQuick(eff.WorkDir, "status", "--porcelain", "-uall"); err == nil {
			var dirty []string
			for _, line := range strings.Split(out, "\n") {
				if len(line) < 4 {
					continue
				}
				p := filepath.ToSlash(strings.Trim(strings.TrimSpace(line[3:]), `"`))
				if idx := strings.Index(p, " -> "); idx >= 0 {
					p = strings.TrimSpace(p[idx+4:])
				}
				if p != "" && !guardrail.IsAoInternalRuntimePath(p) {
					dirty = append(dirty, p)
				}
			}
			if len(dirty) > 0 {
				failures = append(failures, fmt.Sprintf("require_clean_git failed — uncommitted files remain: %s", strings.Join(dirty, ", ")))
			}
		}
	}

	if len(failures) > 0 {
		nextRetry := retries + 1
		withStateLock(sf, func(st *hookState) bool {
			st.StopRetries[key] = nextRetry
			return true
		})
		reason := fmt.Sprintf("[AO Stop Fast-Verify Retry %d/%d]\n%s\nFix the issue above before finishing.", nextRetry, maxRetries, strings.Join(failures, "\n\n"))
		AppendEvent(eff.LogFile, HookEvent{
			Event:  "Stop",
			Action: "continue",
			Reason: truncate(failures[0], 240),
		})
		return StopOutput{Decision: "continue", Reason: reason}
	}

	AppendEvent(eff.LogFile, HookEvent{Event: "Stop", Action: "allow", Reason: "fast verify passed"})
	return StopOutput{}
}

func extractEditedPaths(toolName string, args map[string]any, fallbackCwd string) []string {
	if args == nil {
		return nil
	}
	baseDir := firstNonEmptyStr(strArg(args, "cwd"), fallbackCwd)
	if toolName == "mcp_agy-fast_fast_apply_edits" {
		rawEdits, ok := args["edits"].([]any)
		if !ok {
			return nil
		}
		var out []string
		for _, item := range rawEdits {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			p := strArg(m, "path", "Path")
			if p == "" {
				continue
			}
			if !filepath.IsAbs(p) && baseDir != "" {
				p = filepath.Join(baseDir, p)
			}
			out = append(out, p)
		}
		return out
	}
	p := strArg(args, "Path", "TargetFile", "path", "target_file")
	if p == "" {
		return nil
	}
	if !filepath.IsAbs(p) && baseDir != "" {
		p = filepath.Join(baseDir, p)
	}
	return []string{p}
}

func extractShellCommands(toolName string, args map[string]any) []string {
	if args == nil {
		return nil
	}
	if toolName == "mcp_agy-fast_fast_run_checks" {
		rawCmds, ok := args["commands"].([]any)
		if !ok {
			return nil
		}
		var out []string
		for _, item := range rawCmds {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if c := strArg(m, "command", "CommandLine"); c != "" {
				out = append(out, c)
			}
		}
		return out
	}
	if c := strArg(args, "CommandLine", "command"); c != "" {
		return []string{c}
	}
	return nil
}

func subagentSpawnDelta(toolName string, args map[string]any) int {
	if toolName == "invoke_subagent" {
		return 1
	}
	if toolName == "swarm" {
		if !strings.EqualFold(strArg(args, "action"), "add") {
			return 0
		}
		if tasks, ok := args["tasks"].([]any); ok && len(tasks) > 0 {
			return len(tasks)
		}
		if n, ok := args["n"].(float64); ok && int(n) > 0 {
			return int(n)
		}
		return 1
	}
	return 0
}

func relativeToWorkDir(workDir, target string) (string, bool) {
	absWork, err := filepath.Abs(workDir)
	if err != nil {
		return filepath.ToSlash(target), false
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return filepath.ToSlash(target), false
	}
	rel, err := filepath.Rel(absWork, absTarget)
	if err != nil {
		return filepath.ToSlash(target), false
	}
	rel = filepath.ToSlash(rel)
	if rel == ".." || strings.HasPrefix(rel, "../") {
		return rel, false
	}
	return rel, true
}

func matchesFormatRule(rel string, rule FormatRule) bool {
	if strings.TrimSpace(rule.Glob) != "" && guardrail.MatchGlob(rel, rule.Glob) {
		return true
	}
	if len(rule.Extensions) > 0 {
		ext := strings.ToLower(filepath.Ext(rel))
		for _, want := range rule.Extensions {
			w := strings.ToLower(strings.TrimSpace(want))
			if w != "" && !strings.HasPrefix(w, ".") {
				w = "." + w
			}
			if ext == w {
				return true
			}
		}
	}
	return false
}

var (
	reRedirectMutate = regexp.MustCompile(`(?:^|[^0-9&\-=])>>?\s*([^\s;&|]+)`)
	reCurlMutateFlag = regexp.MustCompile(`(?i)(?:^|\s)(?:-X|--request)\s+(?:POST|PUT|PATCH|DELETE)\b|(?:^|\s)(?:-d|--data|--data-raw|--data-binary|--data-urlencode|--json|-F|--form|-T|--upload-file)(?:=|\s|$)`)
	reGitMutate      = regexp.MustCompile(`(?i)\bgit\s+(?:-[A-Za-z]\s+\S+\s+)*(?:commit|push|add|reset|checkout|restore|switch|rm|mv|merge|rebase|cherry-pick|stash|clean|apply|am|revert)\b|\bgit\s+tag\s+-(?:d|f)\b|\bgit\s+branch\s+-(?:d|D|m|M)\b`)
	reFSMutate       = regexp.MustCompile(`(?i)(?:^|[;&|]\s*)(?:rm|mv|cp|mkdir|rmdir|touch|chmod|chown|ln|tee|dd|truncate)\b|\bsed\s+-i\b|\bperl\s+-i\b|\bfind\b.*\s-delete\b`)
	reExtCLIMutate   = regexp.MustCompile(`(?i)\b(?:gh|glab|az|jira|acli|kubectl|docker|jenkins-cli)\b[^;&|]*\b(?:create|merge|close|reopen|edit|delete|rm|comment|apply|patch|replace|scale|rollout|trigger|build|push|update|set|publish|deploy|approve|review|abandon|complete|resolve|transition|assign|upload)\b`)
	reDockerRun      = regexp.MustCompile(`(?i)\b(?:docker|kubectl)\s+(?:run|exec)\b`)
)

// IsMutatingShellCommand checks whether a shell command mutates files, git state, or external tools
// while still allowing safe inspection commands (`go test`, `git diff`, `gh pr view`, `az ... show`, etc.).
func IsMutatingShellCommand(cmd string, extRules []ExternalToolRule) bool {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return false
	}
	if reGitMutate.MatchString(trimmed) || reFSMutate.MatchString(trimmed) || reExtCLIMutate.MatchString(trimmed) || reDockerRun.MatchString(trimmed) {
		return true
	}
	if strings.Contains(strings.ToLower(trimmed), "curl") && reCurlMutateFlag.MatchString(trimmed) {
		return true
	}
	for _, m := range reRedirectMutate.FindAllStringSubmatch(trimmed, -1) {
		dest := strings.Trim(strings.TrimSpace(m[1]), `"'`)
		if dest != "" && dest != "/dev/null" && !strings.HasPrefix(dest, "&") {
			return true
		}
	}
	for _, rule := range extRules {
		cli := strings.ToLower(strings.TrimSpace(rule.CLI))
		if cli != "" && !strings.Contains(strings.ToLower(trimmed), cli) {
			continue
		}
		for _, pat := range rule.MutatingPatterns {
			pat = strings.TrimSpace(pat)
			if pat == "" {
				continue
			}
			if rx, err := regexp.Compile(pat); err == nil {
				if rx.MatchString(trimmed) {
					return true
				}
			} else if strings.Contains(strings.ToLower(trimmed), strings.ToLower(pat)) {
				return true
			}
		}
	}
	return false
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func strArg(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func relOrRaw(rel, raw string) string {
	if strings.TrimSpace(rel) != "" {
		return rel
	}
	return raw
}

func truncate(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
