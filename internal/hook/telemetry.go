package hook

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agy-orchestrator/internal/domain"
)

const MaxSummarizedEvents = 50

type HookEvent struct {
	Timestamp  string `json:"timestamp"`
	Event      string `json:"event"`
	Action     string `json:"action"` // deny | allow | format | lint_warn | continue
	ToolName   string `json:"toolName,omitempty"`
	Target     string `json:"target,omitempty"`
	Reason     string `json:"reason,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

func AppendEvent(logFile string, ev HookEvent) {
	logFile = strings.TrimSpace(logFile)
	if logFile == "" {
		return
	}
	if ev.Timestamp == "" {
		ev.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	_ = os.MkdirAll(filepath.Dir(logFile), 0o700)
	f, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	raw, err := json.Marshal(ev)
	if err != nil {
		return
	}
	_, _ = f.Write(append(raw, '\n'))
}

func SummarizeEventLog(logFile string) *domain.HookSummary {
	logFile = strings.TrimSpace(logFile)
	if logFile == "" {
		return nil
	}
	f, err := os.Open(logFile)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()

	summary := &domain.HookSummary{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev HookEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		switch ev.Action {
		case "deny":
			summary.PreToolDenies++
		case "format":
			summary.PostToolFormats++
		case "lint_warn":
			summary.PostToolWarnings++
		case "continue":
			summary.StopRetries++
		}
		if ev.Action == "allow" {
			continue
		}
		if len(summary.Events) < MaxSummarizedEvents {
			summary.Events = append(summary.Events, domain.HookEventSummary{
				Timestamp:  ev.Timestamp,
				Event:      ev.Event,
				Action:     ev.Action,
				ToolName:   ev.ToolName,
				Target:     ev.Target,
				Reason:     ev.Reason,
				DurationMs: ev.DurationMs,
			})
		}
	}
	if summary.PreToolDenies == 0 && summary.PostToolFormats == 0 && summary.PostToolWarnings == 0 && summary.StopRetries == 0 && len(summary.Events) == 0 {
		return nil
	}
	return summary
}
