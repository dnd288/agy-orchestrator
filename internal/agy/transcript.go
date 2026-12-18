package agy

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type TranscriptEvent struct {
	ConversationID string         `json:"conversationId"`
	ParentConvID   string         `json:"parentConvId,omitempty"`
	IsChild        bool           `json:"isChild"`
	StepIndex      int            `json:"stepIndex"`
	Type           string         `json:"type"`
	Status         string         `json:"status"`
	Model          string         `json:"model,omitempty"`
	ToolNames      []string       `json:"toolNames,omitempty"`
	ChildConvIDs   []string       `json:"childConvIds,omitempty"`
	InputTokens    int64          `json:"inputTokens,omitempty"`
	CachedTokens   int64          `json:"cachedTokens,omitempty"`
	OutputTokens   int64          `json:"outputTokens,omitempty"`
	Summary        string         `json:"summary,omitempty"`
	CreatedAt      string         `json:"createdAt,omitempty"`
	RawStep        map[string]any `json:"-"`
}

var convUUIDRe = regexp.MustCompile(`\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)

// TranscriptTailer recursively watches parent & child Antigravity `transcript.jsonl` files,
// emitting parsed events and discovering child subagent / swarm conversations automatically.
type TranscriptTailer struct {
	brainDir string
	onEvent  func(TranscriptEvent)

	mu       sync.Mutex
	watching map[string]int64 // convID -> file byte offset
}

func NewTranscriptTailer(brainDir string, onEvent func(TranscriptEvent)) *TranscriptTailer {
	return &TranscriptTailer{
		brainDir: brainDir,
		onEvent:  onEvent,
		watching: map[string]int64{},
	}
}

func (t *TranscriptTailer) AddRoot(convID string) {
	cid := strings.TrimSpace(convID)
	if cid == "" {
		return
	}
	t.mu.Lock()
	if _, ok := t.watching[cid]; !ok {
		t.watching[cid] = 0
	}
	t.mu.Unlock()
}

func (t *TranscriptTailer) ChildConversationIDs(rootID string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []string
	for id := range t.watching {
		if id != rootID {
			out = append(out, id)
		}
	}
	return out
}

func (t *TranscriptTailer) Run(ctx context.Context, rootConvID string) {
	if strings.TrimSpace(t.brainDir) == "" {
		return
	}
	if rootConvID != "" {
		t.AddRoot(rootConvID)
	}
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()

	for {
		t.PollOnce(rootConvID)
		select {
		case <-ctx.Done():
			t.PollOnce(rootConvID)
			return
		case <-ticker.C:
		}
	}
}

func (t *TranscriptTailer) PollOnce(rootConvID string) {
	if strings.TrimSpace(t.brainDir) == "" {
		return
	}
	t.mu.Lock()
	convIDs := make([]string, 0, len(t.watching))
	for cid := range t.watching {
		convIDs = append(convIDs, cid)
	}
	t.mu.Unlock()

	for _, cid := range convIDs {
		t.pollConv(cid, cid != rootConvID, rootConvID)
	}
}

func (t *TranscriptTailer) pollConv(convID string, isChild bool, parentConvID string) {
	p := filepath.Join(t.brainDir, convID, ".system_generated", "logs", "transcript.jsonl")
	info, err := os.Stat(p)
	if err != nil {
		return
	}

	t.mu.Lock()
	offset := t.watching[convID]
	t.mu.Unlock()

	if info.Size() <= offset {
		return
	}

	f, err := os.Open(p)
	if err != nil {
		return
	}
	defer f.Close()
	if _, err := f.Seek(offset, 0); err != nil {
		return
	}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var bytesRead int64
	for scanner.Scan() {
		rawLine := scanner.Bytes()
		bytesRead += int64(len(rawLine)) + 1
		line := strings.TrimSpace(string(rawLine))
		if line == "" {
			continue
		}
		var step map[string]any
		if json.Unmarshal([]byte(line), &step) != nil {
			continue
		}
		ev := TranscriptEvent{
			ConversationID: convID,
			IsChild:        isChild,
			StepIndex:      int(asInt64(step["step_index"])),
			Type:           asStr(step["type"]),
			Status:         asStr(step["status"]),
			Model:          asStr(step["model"]),
			InputTokens:    asInt64(step["input_tokens"]),
			CachedTokens:   asInt64(step["cache_read_tokens"]),
			OutputTokens:   asInt64(step["output_tokens"]),
			CreatedAt:      asStr(step["created_at"]),
			RawStep:        step,
		}
		if isChild {
			ev.ParentConvID = parentConvID
		}
		if tcs, ok := step["tool_calls"].([]any); ok {
			for _, rawTC := range tcs {
				if tcMap, ok := rawTC.(map[string]any); ok {
					if name := asStr(tcMap["name"]); name != "" {
						ev.ToolNames = append(ev.ToolNames, name)
					}
				}
			}
		}
		if txt := asStr(step["content"]); txt != "" {
			if len(txt) > 220 {
				ev.Summary = txt[:220] + "…"
			} else {
				ev.Summary = txt
			}
		}
		// Discover child conversation IDs referenced in subagent / swarm steps
		childIDs := extractChildConvIDs(line, convID)
		if len(childIDs) > 0 {
			ev.ChildConvIDs = childIDs
			t.mu.Lock()
			for _, cc := range childIDs {
				if _, ok := t.watching[cc]; !ok {
					t.watching[cc] = 0
				}
			}
			t.mu.Unlock()
		}

		if t.onEvent != nil {
			t.onEvent(ev)
		}
	}

	t.mu.Lock()
	t.watching[convID] = offset + bytesRead
	t.mu.Unlock()
}

func extractChildConvIDs(rawLine, selfID string) []string {
	low := strings.ToLower(rawLine)
	if !strings.Contains(low, "conversation") && !strings.Contains(low, "subagent") && !strings.Contains(low, "swarm") {
		return nil
	}
	matches := convUUIDRe.FindAllString(rawLine, -1)
	seen := map[string]bool{selfID: true}
	var out []string
	for _, m := range matches {
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}
