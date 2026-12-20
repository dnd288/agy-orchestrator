package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/mcp"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/runtime"
	"agy-orchestrator/internal/store"
	"agy-orchestrator/internal/telemetry"
)

type execOptions struct {
	Scope    string
	RoomID   string
	RunID    string
	Timeout  int
	MaxBytes int
	URL      string
	Local    bool
	File     string
	Stdin    bool
	Search   bool
	Category string
	Args     []string
}

func runExec(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("exec", flag.ContinueOnError)
	scope := fs.String("scope", "read", "Execution permission scope: read | pod | studio")
	room := fs.String("room", strings.TrimSpace(os.Getenv("AO_ROOM_ID")), "Room ID (defaults to AO_ROOM_ID)")
	run := fs.String("run", strings.TrimSpace(os.Getenv("AO_RUN_ID")), "Run ID (defaults to AO_RUN_ID)")
	timeout := fs.Int("timeout", 20000, "Execution timeout in ms (500..60000)")
	maxBytes := fs.Int("max-bytes", 12288, "Max inline output bytes before auto-spill (1024..32768)")
	defaultURL := strings.TrimSpace(os.Getenv("AO_MCP_URL"))
	if defaultURL == "" {
		defaultURL = fmt.Sprintf("http://127.0.0.1:%d/mcp", cfg.Port)
	}
	mcpURL := fs.String("url", defaultURL, "Running ao MCP endpoint URL")
	local := fs.Bool("local", false, "Force local SQLite execution without HTTP")
	file := fs.String("file", "", "Path to JS file to execute")
	stdin := fs.Bool("stdin", false, "Read JS code from stdin")
	search := fs.Bool("search", false, "Call ao_search instead of ao_execute")
	category := fs.String("category", "all", "Category for --search (all|read|pod|studio|telemetry)")

	if err := fs.Parse(args); err != nil {
		return err
	}

	opts := execOptions{
		Scope:    *scope,
		RoomID:   strings.TrimSpace(*room),
		RunID:    strings.TrimSpace(*run),
		Timeout:  *timeout,
		MaxBytes: *maxBytes,
		URL:      strings.TrimSpace(*mcpURL),
		Local:    *local,
		File:     strings.TrimSpace(*file),
		Stdin:    *stdin,
		Search:   *search,
		Category: strings.TrimSpace(*category),
		Args:     fs.Args(),
	}
	return execCodeMode(cfg, opts, os.Stdin, os.Stdout)
}

func execCodeMode(cfg *config.Config, opts execOptions, stdin io.Reader, stdout io.Writer) error {
	var toolName string
	var toolArgs map[string]any

	if opts.Search {
		toolName = "ao_search"
		toolArgs = map[string]any{
			"category": opts.Category,
			"query":    strings.TrimSpace(strings.Join(opts.Args, " ")),
		}
	} else {
		var code string
		switch {
		case opts.File != "":
			raw, err := os.ReadFile(opts.File)
			if err != nil {
				return fmt.Errorf("read %s: %w", opts.File, err)
			}
			code = string(raw)
		case opts.Stdin:
			raw, err := io.ReadAll(stdin)
			if err != nil {
				return fmt.Errorf("read stdin: %w", err)
			}
			code = string(raw)
		default:
			code = strings.Join(opts.Args, " ")
		}
		if strings.TrimSpace(code) == "" {
			return fmt.Errorf("JS code is required (pass inline argument, --file, --stdin, or --search)")
		}
		toolName = "ao_execute"
		toolArgs = map[string]any{
			"code":             code,
			"scope":            opts.Scope,
			"timeout_ms":       opts.Timeout,
			"max_output_bytes": opts.MaxBytes,
		}
		if opts.RoomID != "" {
			toolArgs["room_id"] = opts.RoomID
		}
		if opts.RunID != "" {
			toolArgs["run_id"] = opts.RunID
		}
	}

	reqBody, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": toolArgs,
		},
	})
	if err != nil {
		return err
	}

	var respBytes []byte
	usedHTTP := false
	if !opts.Local && opts.URL != "" {
		httpTimeout := time.Duration(opts.Timeout+5000) * time.Millisecond
		if httpTimeout < 10*time.Second {
			httpTimeout = 10 * time.Second
		}
		client := &http.Client{Timeout: httpTimeout}
		req, rerr := http.NewRequest(http.MethodPost, opts.URL, bytes.NewReader(reqBody))
		if rerr == nil {
			req.Header.Set("Content-Type", "application/json")
			resp, derr := client.Do(req)
			if derr == nil {
				usedHTTP = true
				bodyBytes, readErr := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if readErr != nil {
					return fmt.Errorf("read MCP HTTP response: %w", readErr)
				}
				if resp.StatusCode != http.StatusOK {
					return fmt.Errorf("MCP HTTP status %d: %s", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
				}
				respBytes = bodyBytes
			}
		}
	}

	if !usedHTTP {
		respBytes, err = executeLocalMCP(cfg, reqBody)
		if err != nil {
			return err
		}
	}

	var parsed struct {
		Result *struct {
			IsError bool `json:"isError"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return fmt.Errorf("decode MCP response: %w", err)
	}
	if parsed.Error != nil {
		return fmt.Errorf("MCP RPC error %d: %s", parsed.Error.Code, parsed.Error.Message)
	}
	if parsed.Result == nil || len(parsed.Result.Content) == 0 {
		return fmt.Errorf("empty MCP result")
	}
	text := parsed.Result.Content[0].Text
	if parsed.Result.IsError {
		return fmt.Errorf("%s", strings.TrimSpace(text))
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	_, _ = io.WriteString(stdout, text)
	return nil
}

func executeLocalMCP(cfg *config.Config, reqBody []byte) ([]byte, error) {
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return nil, fmt.Errorf("open db %s: %w", cfg.DBPath, err)
	}
	defer st.Close()

	wd, _ := os.Getwd()
	byID, _, err := playbook.LoadCatalog(cfg.PlaybooksDir, wd)
	if err != nil {
		return nil, err
	}
	tr := telemetry.NewTracer(telemetry.TracerOpts{
		Store:     st,
		TracesDir: filepath.Join(cfg.DataDir, "traces"),
		Secrets:   cfg.CollectSecrets(),
	})
	eng := runtime.NewEngine(runtime.EngineOpts{
		Store:     st,
		Config:    cfg,
		Playbooks: byID,
		Tracer:    tr,
	})
	srv := mcp.NewServer(mcp.ServerOptions{
		Store:  st,
		Engine: eng,
		Config: cfg,
	})
	resp, ok := srv.HandleRequest(context.Background(), reqBody)
	if !ok {
		return nil, fmt.Errorf("local MCP handler produced no response")
	}
	return resp, nil
}
