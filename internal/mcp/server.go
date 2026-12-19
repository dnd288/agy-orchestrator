package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/runtime"
	"agy-orchestrator/internal/store"
)

const (
	ProtocolVersion = "2024-11-05"
	serverName      = "agy-orchestrator"
	serverVersion   = "1.0.0"
)

type ServerOptions struct {
	Store          *store.Store
	Engine         *runtime.Engine
	Config         *config.Config
	ReloadCallback func() error
	EmitEvent      func(domain.SSEEvent)
}

type Server struct {
	opts  ServerOptions
	outMu sync.Mutex
}

func NewServer(opts ServerOptions) *Server {
	return &Server{opts: opts}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type toolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type toolCallParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolCallResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

type resourceSpec struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type resourceContent struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text"`
}

func (s *Server) ServeStdio(ctx context.Context) error {
	reader := bufio.NewReaderSize(os.Stdin, 64*1024)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := strings.TrimSpace(string(line))
			if trimmed != "" {
				if rb, hasResp := s.HandleRequest(ctx, []byte(trimmed)); hasResp {
					s.outMu.Lock()
					_, werr := os.Stdout.Write(append(rb, '\n'))
					s.outMu.Unlock()
					if werr != nil {
						return werr
					}
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func (s *Server) HandleRequest(ctx context.Context, raw []byte) ([]byte, bool) {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return mustMarshalError(json.RawMessage("null"), -32700, "Parse error: "+err.Error())
	}
	isNotification := len(req.ID) == 0 || string(req.ID) == "null"

	switch req.Method {
	case "initialize":
		return marshalResult(req.ID, map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
				"prompts":   map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{"name": serverName, "version": serverVersion},
		})
	case "notifications/initialized", "notifications/cancelled":
		if isNotification {
			return nil, false
		}
		return marshalResult(req.ID, map[string]any{})
	case "ping":
		return marshalResult(req.ID, map[string]any{})
	case "tools/list":
		all := append(s.governanceToolSpecs(), s.studioToolSpecs()...)
		return marshalResult(req.ID, map[string]any{"tools": all})
	case "tools/call":
		var params toolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return marshalError(req.ID, -32602, "Invalid params: "+err.Error())
		}
		if params.Arguments == nil {
			params.Arguments = map[string]any{}
		}
		res := s.dispatchTool(ctx, params.Name, params.Arguments)
		if isNotification {
			return nil, false
		}
		return marshalResult(req.ID, res)
	case "resources/list":
		return marshalResult(req.ID, map[string]any{"resources": s.listResources(ctx)})
	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		_ = json.Unmarshal(req.Params, &params)
		contents, err := s.readResource(ctx, params.URI)
		if err != nil {
			return marshalError(req.ID, -32002, err.Error())
		}
		return marshalResult(req.ID, map[string]any{"contents": contents})
	case "prompts/list":
		return marshalResult(req.ID, map[string]any{"prompts": s.promptSpecs()})
	case "prompts/get":
		var params struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		_ = json.Unmarshal(req.Params, &params)
		res, err := s.getPrompt(params.Name, params.Arguments)
		if err != nil {
			return marshalError(req.ID, -32602, err.Error())
		}
		return marshalResult(req.ID, res)
	default:
		if isNotification {
			return nil, false
		}
		return marshalError(req.ID, -32601, fmt.Sprintf("Method not found: %s", req.Method))
	}
}

func (s *Server) dispatchTool(ctx context.Context, name string, args map[string]any) toolCallResult {
	if s.isGovernanceTool(name) {
		return s.dispatchGovernanceTool(ctx, name, args)
	}
	return s.dispatchStudioTool(ctx, name, args)
}

func (s *Server) triggerReload() bool {
	if s.opts.ReloadCallback == nil {
		return false
	}
	return s.opts.ReloadCallback() == nil
}

func (s *Server) emitSSE(ev domain.SSEEvent) {
	if s.opts.EmitEvent != nil {
		s.opts.EmitEvent(ev)
	}
}

func marshalResult(id json.RawMessage, result any) ([]byte, bool) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	b, _ := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: id, Result: result})
	return b, true
}

func marshalError(id json.RawMessage, code int, msg string) ([]byte, bool) {
	return mustMarshalError(id, code, msg)
}

func mustMarshalError(id json.RawMessage, code int, msg string) ([]byte, bool) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	b, _ := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: msg}})
	return b, true
}

func toolJSON(v any) toolCallResult {
	b, _ := json.MarshalIndent(v, "", "  ")
	return toolCallResult{Content: []toolContent{{Type: "text", Text: string(b)}}}
}

func toolErr(format string, args ...any) toolCallResult {
	return toolCallResult{
		IsError: true,
		Content: []toolContent{{Type: "text", Text: fmt.Sprintf(format, args...)}},
	}
}

func strArg(args map[string]any, key string) string {
	v, _ := args[key].(string)
	return strings.TrimSpace(v)
}

func intArg(args map[string]any, key string, def int) int {
	switch v := args[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	default:
		return def
	}
}

func strSliceArg(args map[string]any, key string) []string {
	raw, ok := args[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, x := range raw {
		if str, ok := x.(string); ok && strings.TrimSpace(str) != "" {
			out = append(out, strings.TrimSpace(str))
		}
	}
	return out
}

func playbookSchemaMarkdown() string {
	return strings.TrimSpace(`# Antigravity Orchestrator Playbook Schema (api_version: ao/v1)

` + "```yaml" + `
api_version: ao/v1
id: controlled-feature-factory
name: Feature Factory
workspace_mode: git_worktree   # git_worktree | project_dir | scratch_ro
orchestrator:
  enabled: true
  model: gemini-helium-low      # Prefer gemini-helium-* over gemini-4-hydrogen-* for small/fast tasks
roles:
  intake:
    archetype: intake-auditor   # intake-auditor | pod-coordinator | scoped-builder | neutral-reviewer | final-verifier | domain-researcher
    model: gemini-4-carbon-high
    read_only: true
    skills: [ao-pod-discipline]
  coordinator:
    archetype: pod-coordinator
    model: gemini-pro-orchestrator-neon
    orchestrator:
      enabled: true
      planner: gemini-4-neon-high     # Gemini Neon/Carbon or Claude Opus
      executor: gemini-helium-high    # Gemini Helium (preferred), Neon, or Claude Sonnet
    skills: [ao-pod-discipline, ao-workflow-orchestration]
  builder:
    archetype: scoped-builder
    model: gemini-4-neon-high
    effort: high                # none|low|medium|high|xhigh|max (single-model only)
    skills: [ao-pod-discipline]
  reviewer:
    archetype: neutral-reviewer
    model: claude-sonnet-5-5-high
    read_only: true
    skills: [ao-pod-discipline, ao-adversarial-review]
stages:
  - id: build
    kind: pod                   # pod | command_gate | decision_gate | review_loop | supervisor | hitl_gate | watch
    role: builder
    pod:
      mode: workflow            # single | subagent | workflow | swarm | boost | teamwork
      workspace: share          # inherit | share | branch
      teamwork_integrity: development # development | demo | benchmark (when mode=teamwork)
      worker_roles: [builder]
      max_retries: 2
      guardrails:
        allowed_paths: ["src/**"]
        protected_paths: [".env*", "*.pem", "*.key"]
        on_scope_violation: rollback_and_fail
        read_only: false
        timeout_sec: 900
        max_turns: 8
        max_subagents: 4
        verify_commands: ["go test ./..."]
  - id: wait_feedback
    kind: watch                 # 0-token System 0 async gate
    watch:
      command: "gh pr view {{vars.pr_number}} --json reviews,statusCheckRollup"
      interval: 30s
      timeout: 4h
      max_polls: 480
      item_key_path: "reviews.#.id"
      trigger_when: "len(new_items) > 0 || statusCheckRollup.state == 'FAILURE'"
      mode: once                # once | loop
      on_timeout: suspend       # suspend | fail | skip
` + "```")
}

// Keep unused imports guard satisfied cleanly
var _ = playbook.Validate
