package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"agy-orchestrator/internal/hook"
)

func runHook(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Println(`Usage: ao hook <pre-tool|post-tool|stop>

Reads Antigravity lifecycle hook JSON from stdin and emits strict camelCase JSON on stdout.
Exits 0 and outputs {} when no .ao/hooks.yaml or AO_HOOK_POLICY_FILE is active.`)
		return nil
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 4*1024*1024))
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		fmt.Println("{}")
		return nil
	}

	var in hook.HookInput
	if err := json.Unmarshal(raw, &in); err != nil {
		fmt.Println("{}")
		return nil
	}

	cwd := strings.TrimSpace(in.Cwd)
	if cwd == "" && len(in.WorkspacePaths) > 0 {
		cwd = strings.TrimSpace(in.WorkspacePaths[0])
	}
	eff, active, err := hook.LoadEffectivePolicy(cwd)
	if err != nil || !active {
		fmt.Println("{}")
		return nil
	}

	var out any
	switch sub {
	case "pre-tool", "pretooluse":
		out = hook.HandlePreToolUse(in, eff)
	case "post-tool", "posttooluse":
		out = hook.HandlePostToolUse(in, eff)
	case "stop":
		out = hook.HandleStop(in, eff)
	default:
		out = map[string]any{}
	}

	encoded, err := json.Marshal(out)
	if err != nil {
		fmt.Println("{}")
		return nil
	}
	fmt.Println(string(encoded))
	return nil
}
