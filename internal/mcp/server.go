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

	"agy-orchestrator/internal/catalog"
	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/runtime"
	"agy-orchestrator/internal/store"
)

const (
	ProtocolVersion = "2024-11-05"
	serverName      = "agy-orchestrator"
	serverVersion   = "2.0.0"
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
		return marshalResult(req.ID, map[string]any{"tools": s.codeModeToolSpecs()})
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

func (s *Server) codeModeToolSpecs() []toolSpec {
	return []toolSpec{
		{
			Name:        "ao_search",
			Description: "Discover ao.* synchronous JS SDK methods, signatures, usage recipes, and playbook schema for ao_execute (Hybrid Code Mode).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"category":        map[string]any{"type": "string", "enum": []string{"all", "read", "pod", "studio", "telemetry"}, "description": "Filter SDK methods by category (default: all)."},
					"query":           map[string]any{"type": "string", "description": "Case-insensitive keyword filter (use 'playbook_schema' or 'schema' to include ao/v1 YAML schema)."},
					"include_recipes": map[string]any{"type": "boolean", "description": "Include ready-to-run JS recipes (default: true)."},
				},
			},
		},
		{
			Name:        "ao_execute",
			Description: "Run synchronous ES6 JS inside ao's pure-Go goja sandbox with the ao.* SDK. Batch reads/filters/writes in 1 call; returns slim results (12 KB default cap, auto-spills larger outputs). Use ao_search first if you need signatures.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"code"},
				"properties": map[string]any{
					"code":             map[string]any{"type": "string", "description": "Synchronous ES6 JS body or expression (NO async/await; ao.* calls return plain JSON directly). Bind outputs with return or a bare expression."},
					"scope":            map[string]any{"type": "string", "enum": []string{"read", "pod", "studio"}, "description": "Execution permission scope (default: read). Use pod for artifact/finding/message writes inside room_id; studio for project setup/room lifecycle."},
					"room_id":          map[string]any{"type": "string", "description": "Optional War-Room ID bound to ao.ctx.roomId (and enforces room pinning in pod scope)."},
					"run_id":           map[string]any{"type": "string", "description": "Optional Run ID bound to ao.ctx.runId for trace attribution and writes."},
					"timeout_ms":       map[string]any{"type": "integer", "description": "Execution timeout in ms (default: 20000, range: 500..60000)."},
					"max_output_bytes": map[string]any{"type": "integer", "description": "Inline output limit in bytes before spilling to ~/.ao/tmp (default: 12288, range: 1024..32768)."},
				},
			},
		},
		{
			Name:        "ao_run_gate",
			Description: "Execute a 0-token System 0 shell verification command or a Guarded Chain of steps inside a Room workspace.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"room_id"},
				"properties": map[string]any{
					"room_id":     map[string]any{"type": "string"},
					"run_id":      map[string]any{"type": "string"},
					"command":     map[string]any{"type": "string"},
					"timeout_sec": map[string]any{"type": "integer"},
					"steps": map[string]any{
						"type":        "array",
						"description": "Optional multi-step Guarded Chain evaluated deterministically at 0 tokens (stops on first guard failure unless continue_on_fail=true).",
						"items": map[string]any{
							"type":     "object",
							"required": []string{"command"},
							"properties": map[string]any{
								"id":               map[string]any{"type": "string"},
								"command":          map[string]any{"type": "string"},
								"timeout_sec":      map[string]any{"type": "integer"},
								"continue_on_fail": map[string]any{"type": "boolean"},
								"guard": map[string]any{
									"type": "object",
									"properties": map[string]any{
										"exit_code":           map[string]any{"type": "integer"},
										"stdout_contains":     map[string]any{"type": "string"},
										"stdout_not_contains": map[string]any{"type": "string"},
										"stdout_equals":       map[string]any{"type": "string"},
										"stderr_empty":        map[string]any{"type": "boolean"},
										"json_equals":         map[string]any{"type": "object"},
									},
								},
							},
						},
					},
				},
			},
		},
		{
			Name:        "ao_hitl",
			Description: "Request human clarification or approval through ao's 3-Tier Escalation Funnel (System 0 hard guardrails -> System 1 Parent Context auto-answer with evidence quote -> Hybrid <=45s wait & agy --resume).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"room_id", "question"},
				"properties": map[string]any{
					"room_id":             map[string]any{"type": "string"},
					"run_id":              map[string]any{"type": "string"},
					"stage_id":            map[string]any{"type": "string"},
					"pod_ticket_id":       map[string]any{"type": "string"},
					"conversation_id":     map[string]any{"type": "string"},
					"title":               map[string]any{"type": "string", "description": "Optional short title (auto-derived from question if omitted)."},
					"question":            map[string]any{"type": "string"},
					"question_md":         map[string]any{"type": "string", "description": "Optional markdown alias for question."},
					"context_files":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"impact_level":        map[string]any{"type": "string", "enum": []string{"low", "medium", "high", "irreversible"}},
					"options":             map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"wait_sec":            map[string]any{"type": "integer"},
					"disable_auto_answer": map[string]any{"type": "boolean"},
				},
			},
		},
	}
}

func (s *Server) dispatchTool(ctx context.Context, name string, args map[string]any) toolCallResult {
	switch name {
	case "ao_search":
		return s.handleSearch(args)
	case "ao_execute":
		return s.handleExecute(ctx, args)
	case "ao_run_gate":
		return s.handleRunGate(ctx, args)
	case "ao_hitl":
		return s.handleHITL(ctx, args)
	default:
		return toolErr("unknown tool %q; available tools: ao_search, ao_execute, ao_run_gate, ao_hitl (use ao_search to discover ao.* SDK methods for ao_execute)", name)
	}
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
	case int64:
		return int(v)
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

func (s *Server) listResources(_ context.Context) []resourceSpec {
	return []resourceSpec{
		{URI: "ao://schema/playbook", Name: "ao/v1 Playbook Schema", MimeType: "text/markdown"},
		{URI: "ao://catalog/archetypes", Name: "Built-in Pod Archetypes", MimeType: "application/json"},
		{URI: "ao://catalog/skills", Name: "Core & Meta Skills Catalog", MimeType: "application/json"},
	}
}

func (s *Server) readResource(_ context.Context, uri string) ([]resourceContent, error) {
	switch strings.TrimSpace(uri) {
	case "ao://schema/playbook":
		return []resourceContent{{URI: uri, MimeType: "text/markdown", Text: playbookSchemaMarkdown()}}, nil
	case "ao://catalog/archetypes":
		archs, _ := playbook.LoadArchetypes()
		b, _ := json.MarshalIndent(archs, "", "  ")
		return []resourceContent{{URI: uri, MimeType: "application/json", Text: string(b)}}, nil
	case "ao://catalog/skills":
		sk, _ := catalog.ListSkills()
		b, _ := json.MarshalIndent(sk, "", "  ")
		return []resourceContent{{URI: uri, MimeType: "application/json", Text: string(b)}}, nil
	default:
		return nil, fmt.Errorf("resource %q not found", uri)
	}
}

func (s *Server) promptSpecs() []map[string]any {
	return []map[string]any{
		{"name": "ao-setup-project", "description": "Start ao-builder interview & setup workflow for a repository"},
	}
}

func (s *Server) getPrompt(name string, args map[string]string) (map[string]any, error) {
	if name == "ao-setup-project" {
		repo := args["repo_path"]
		return map[string]any{
			"description": "Interview and configure controlled agy orchestration for " + firstNonEmpty(repo, "current project"),
			"messages": []map[string]any{{
				"role":    "user",
				"content": map[string]any{"type": "text", "text": "Inspect " + firstNonEmpty(repo, ".") + " in 1 `ao_execute(scope=\"read\")` call (`ao.inspectProject`, `ao.listModels`, `ao.listArchetypes`, `ao.listSkills`, `ao.listPlaybooks`) and walk me through setting up `ao` playbooks, scoped agents, and 4-layer guardrails."},
			}},
		}, nil
	}
	return nil, fmt.Errorf("unknown prompt %q", name)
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
    model: claude-opus-5-5-high
    fallback_models: [gemini-4-carbon-medium, gemini-4-carbon-low] # auto-fallback on quota + shared circuit-breaker
    read_only: true
    skills: [ao-pod-discipline, ao-adversarial-review]
batch:                           # optional System 0 Batch Wave policy
  ignored_overlap_paths: []
  merge_commit_template: "merge({{item.change_id}}): integrate verified change (Closes #{{item.github_issue}})"
  post_merge_verify: ["go test ./..."]
  on_merge_conflict: resolve_pod # pause_item | skip_merge | resolve_pod
  resolver_model: gemini-helium-high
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
        soft_wrapup_pct: 80     # live wrap-up steer at 80% timeout (50..95, -1 to disable)
        max_turns: 8
        max_subagents: 4
        subagent_policy: warn   # hard (default) | warn (live steer warning, no retroactive kill on exit 0)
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
