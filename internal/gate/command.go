package gate

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

const defaultTailBytes = 4096

var strippedSecretEnvVars = map[string]bool{
	"AO_HMAC_SECRET":       true,
	"TYPESAFE_JEV_API_KEY": true,
	"GEMINI_API_KEY":       true,
	"DEEPSEEK_API_KEY":     true,
	"OPENAI_API_KEY":       true,
	"ANTHROPIC_API_KEY":    true,
	"OPENROUTER_API_KEY":   true,
}

type CommandResult struct {
	ExitCode   int    `json:"exitCode"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	StdoutTail string `json:"stdoutTail"`
	StderrTail string `json:"stderrTail"`
	DurationMs int64  `json:"durationMs"`
	TimedOut   bool   `json:"timedOut"`
}

type CommandGateRunner struct {
	TailBytes int
}

func NewCommandGateRunner() *CommandGateRunner {
	return &CommandGateRunner{TailBytes: defaultTailBytes}
}

func (r *CommandGateRunner) Run(ctx context.Context, cmdStr, cwd string, timeout time.Duration, extraEnv map[string]string) CommandResult {
	return r.RunStreaming(ctx, cmdStr, cwd, timeout, extraEnv, nil)
}

func (r *CommandGateRunner) RunStreaming(ctx context.Context, cmdStr, cwd string, timeout time.Duration, extraEnv map[string]string, onLine func(stream, line string)) CommandResult {
	tailLimit := defaultTailBytes
	if r != nil && r.TailBytes > 0 {
		tailLimit = r.TailBytes
	}
	start := time.Now()
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.Command("bash", "-lc", cmdStr)
	if cwd != "" {
		cmd.Dir = cwd
	}
	cmd.Env = buildSanitizedEnv(extraEnv)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	var stdoutBuf, stderrBuf bytes.Buffer
	var ioWG sync.WaitGroup
	var emitMu sync.Mutex
	emitLine := func(stream, line string) {
		if onLine == nil {
			return
		}
		emitMu.Lock()
		onLine(stream, line)
		emitMu.Unlock()
	}

	if onLine != nil {
		outPipe, _ := cmd.StdoutPipe()
		errPipe, _ := cmd.StderrPipe()
		if err := cmd.Start(); err != nil {
			return CommandResult{ExitCode: -1, Stderr: err.Error(), DurationMs: time.Since(start).Milliseconds()}
		}
		ioWG.Add(2)
		readPipe := func(p ioReader, name string, buf *bytes.Buffer) {
			defer ioWG.Done()
			sc := bufio.NewScanner(p)
			sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
			for sc.Scan() {
				l := sc.Text()
				buf.WriteString(l)
				buf.WriteByte('\n')
				emitLine(name, l)
			}
		}
		go readPipe(outPipe, "stdout", &stdoutBuf)
		go readPipe(errPipe, "stderr", &stderrBuf)
	} else {
		cmd.Stdout = &stdoutBuf
		cmd.Stderr = &stderrBuf
		if err := cmd.Start(); err != nil {
			return CommandResult{ExitCode: -1, Stderr: err.Error(), DurationMs: time.Since(start).Milliseconds()}
		}
	}

	doneCh := make(chan error, 1)
	go func() {
		ioWG.Wait()
		doneCh <- cmd.Wait()
	}()

	var waitErr error
	var timedOut bool
	select {
	case waitErr = <-doneCh:
	case <-runCtx.Done():
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			timedOut = true
		}
		if cmd.Process != nil && cmd.Process.Pid > 0 {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		waitErr = <-doneCh
	}

	exitCode := 0
	if waitErr != nil {
		var ee *exec.ExitError
		if timedOut {
			exitCode = 124
		} else if errors.As(waitErr, &ee) {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}
	return CommandResult{
		ExitCode:   exitCode,
		Stdout:     stdoutBuf.String(),
		Stderr:     stderrBuf.String(),
		StdoutTail: tailUTF8(stdoutBuf.String(), tailLimit),
		StderrTail: tailUTF8(stderrBuf.String(), tailLimit),
		DurationMs: time.Since(start).Milliseconds(),
		TimedOut:   timedOut,
	}
}

type ioReader interface {
	Read(p []byte) (n int, err error)
}

func buildSanitizedEnv(extraEnv map[string]string) []string {
	merged := make(map[string]string)
	for _, entry := range os.Environ() {
		k, v, ok := strings.Cut(entry, "=")
		if ok && !strippedSecretEnvVars[k] {
			merged[k] = v
		}
	}
	for k, v := range extraEnv {
		if !strippedSecretEnvVars[k] {
			merged[k] = v
		}
	}
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+merged[k])
	}
	return out
}

func tailUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return fmt.Sprintf("%s", s[start:])
}
