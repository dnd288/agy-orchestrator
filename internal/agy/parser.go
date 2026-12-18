package agy

import (
	"encoding/json"
	"fmt"
	"strings"
)

type ParsedStream struct {
	ConversationID    string
	ModelName         string
	FinalResult       string
	StructuredJSON    string
	LogText           string
	DeltaText         string
	ErrorMessage      string
	SawResultEvent    bool
	InputTokens       int64
	CachedInputTokens int64
	OutputTokens      int64
	ReasoningTokens   int64
}

type StreamParser struct {
	conversationID    string
	modelName         string
	initLogged        bool
	sawResult         bool
	textBuf           strings.Builder
	deltas            strings.Builder
	logBuf            strings.Builder
	messages          []string
	finalResult       string
	errMsg            string
	inputTokens       int64
	cachedInputTokens int64
	outputTokens      int64
	reasoningTokens   int64
	resInTokens       int64
	resCachedTokens   int64
	resOutTokens      int64
	resReasonTokens   int64
	hasResultUsage    bool
}

func NewStreamParser() *StreamParser {
	return &StreamParser{}
}

func (p *StreamParser) ConversationID() string {
	return p.conversationID
}

func (p *StreamParser) SawResult() bool {
	return p.sawResult
}

// FeedLine parses one NDJSON line emitted by `agy --output-format stream-json`.
// Returns user-facing delta text, human-readable log chunk, and whether a `result` event completed.
func (p *StreamParser) FeedLine(line string) (delta string, logChunk string, isResult bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return "", "", false
	}
	if !strings.HasPrefix(trimmed, "{") {
		p.logBuf.WriteString(trimmed + "\n")
		if strings.HasPrefix(strings.ToLower(trimmed), "error:") {
			p.errMsg = trimmed
		}
		return "", trimmed + "\n", false
	}

	var ev map[string]any
	if err := json.Unmarshal([]byte(trimmed), &ev); err != nil {
		p.logBuf.WriteString(trimmed + "\n")
		return "", trimmed + "\n", false
	}

	if cid := asStr(ev["conversation_id"]); cid != "" && p.conversationID == "" {
		p.conversationID = cid
	}

	evKind := firstNonEmptyStr(asStr(ev["event"]), asStr(ev["type"]))
	switch evKind {
	case "init":
		initObj := asMap(ev["init"])
		if initObj != nil {
			if m := asStr(initObj["model"]); m != "" {
				p.modelName = m
			}
		} else if m := asStr(ev["model"]); m != "" {
			p.modelName = m
		}
		if !p.initLogged {
			p.initLogged = true
			msg := fmt.Sprintf("[agy] session %s started (%s)\n", firstNonEmptyStr(p.conversationID, "pending"), firstNonEmptyStr(p.modelName, "default"))
			p.logBuf.WriteString(msg)
			return "", msg, false
		}
		return "", "", false

	case "step_update":
		step := asMap(ev["step_update"])
		if step == nil {
			return "", "", false
		}
		if cid := asStr(step["conversation_id"]); cid != "" && p.conversationID == "" {
			p.conversationID = cid
		}
		stepType := asStr(step["step_type"])
		state := asStr(step["state"])
		if stepType == "agent_response" {
			d := asStr(step["text_delta"])
			if d != "" {
				p.textBuf.WriteString(d)
				p.deltas.WriteString(d)
			}
			if state == "DONE" {
				in, cached, out, think := extractUsage(asMap(step["usage"]))
				p.inputTokens += in
				p.cachedInputTokens += cached
				p.outputTokens += out
				p.reasoningTokens += think
				if txt := strings.TrimSpace(p.textBuf.String()); txt != "" {
					p.messages = append(p.messages, txt)
					p.textBuf.Reset()
				}
			}
			if d != "" {
				p.logBuf.WriteString(d)
			}
			return d, d, false
		}

		if cmd := firstNonEmptyStr(asStr(step["command"]), asStr(step["cmd"])); cmd != "" {
			lc := "\n$ " + cmd + "\n"
			p.logBuf.WriteString(lc)
			return "", lc, false
		}
		if txt := firstNonEmptyStr(asStr(step["text_delta"]), asStr(step["thinking"])); txt != "" {
			p.logBuf.WriteString(txt)
			return "", txt, false
		}
		toolName := firstNonEmptyStr(asStr(step["tool_name"]), asStr(step["name"]), stepType)
		if toolName != "" && state == "DONE" {
			lc := fmt.Sprintf("\n▸ [%s] %s\n", toolName, state)
			p.logBuf.WriteString(lc)
			return "", lc, false
		}
		return "", "", false

	case "result":
		p.sawResult = true
		resMap := asMap(ev["result"])
		if resMap == nil {
			resMap = ev
		}
		if cid := asStr(resMap["conversation_id"]); cid != "" && p.conversationID == "" {
			p.conversationID = cid
		}
		if resp := strings.TrimSpace(asStr(resMap["response"])); resp != "" {
			p.finalResult = resp
		}
		if usage := asMap(resMap["usage"]); usage != nil {
			in, cached, out, think := extractUsage(usage)
			if in > 0 || out > 0 || cached > 0 {
				p.resInTokens = in
				p.resCachedTokens = cached
				p.resOutTokens = out
				p.resReasonTokens = think
				p.hasResultUsage = true
			}
		}
		status := strings.ToUpper(asStr(resMap["status"]))
		if status != "" && status != "SUCCESS" && status != "DONE" {
			msg := firstNonEmptyStr(asStr(resMap["error"]), p.finalResult, fmt.Sprintf("agy status %s", status))
			p.errMsg = msg
			lc := "\n[error] " + msg + "\n"
			p.logBuf.WriteString(lc)
			return "", lc, true
		}
		return "", "", true
	}
	return "", "", false
}

func (p *StreamParser) Finalize() ParsedStream {
	finalText := strings.TrimSpace(p.finalResult)
	if finalText == "" && len(p.messages) > 0 {
		finalText = p.messages[len(p.messages)-1]
	}
	if finalText == "" {
		finalText = strings.TrimSpace(p.deltas.String())
	}
	if finalText == "" {
		finalText = strings.TrimSpace(p.textBuf.String())
	}

	inTok, cachedTok, outTok, thinkTok := p.inputTokens, p.cachedInputTokens, p.outputTokens, p.reasoningTokens
	if p.hasResultUsage {
		inTok, cachedTok, outTok, thinkTok = p.resInTokens, p.resCachedTokens, p.resOutTokens, p.resReasonTokens
	}

	var structured string
	if json.Valid([]byte(finalText)) {
		structured = finalText
	} else {
		structured = extractJSONBlock(finalText)
	}

	return ParsedStream{
		ConversationID:    p.conversationID,
		ModelName:         p.modelName,
		FinalResult:       finalText,
		StructuredJSON:    structured,
		LogText:           p.logBuf.String(),
		DeltaText:         p.deltas.String(),
		ErrorMessage:      p.errMsg,
		SawResultEvent:    p.sawResult,
		InputTokens:       inTok,
		CachedInputTokens: cachedTok,
		OutputTokens:      outTok,
		ReasoningTokens:   thinkTok,
	}
}

func extractJSONBlock(raw string) string {
	start := strings.Index(raw, "```json")
	if start >= 0 {
		rest := raw[start+7:]
		end := strings.Index(rest, "```")
		if end > 0 {
			cand := strings.TrimSpace(rest[:end])
			if json.Valid([]byte(cand)) {
				return cand
			}
		}
	}
	fb := strings.IndexByte(raw, '{')
	lb := strings.LastIndexByte(raw, '}')
	if fb >= 0 && lb > fb {
		cand := strings.TrimSpace(raw[fb : lb+1])
		if json.Valid([]byte(cand)) {
			return cand
		}
	}
	return ""
}

func extractUsage(u map[string]any) (inTok, cachedTok, outTok, thinkTok int64) {
	if u == nil {
		return
	}
	inTok = asInt64(u["input_tokens"])
	cachedTok = asInt64(u["cache_read_tokens"])
	outTok = asInt64(u["output_tokens"])
	thinkTok = asInt64(u["thinking_tokens"])
	return
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asStr(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asInt64(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	default:
		return 0
	}
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
