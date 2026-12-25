package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}
	sub := os.Args[1]
	args := os.Args[2:]
	var err error
	switch sub {
	case "serve":
		err = runServe(args)
	case "setup":
		err = runSetup(args)
	case "mcp":
		err = runMCP(args)
	case "exec":
		err = runExec(args)
	case "validate":
		err = runValidate(args)
	case "import-workmesh":
		err = runImportWorkmesh(args)
	case "run":
		err = runTask(args)
	case "trace":
		err = runTrace(args)
	case "analyze":
		err = runAnalyze(args)
	case "batch":
		err = runBatch(args)
	case "hook":
		err = runHook(args)
	case "worktree":
		err = runWorktree(args)
	case "doctor":
		err = runDoctor(args)
	case "-h", "--help", "help":
		printUsage()
		return
	default:
		printUsage()
		os.Exit(1)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "ao %s error: %v\n", sub, err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`agy-orchestrator (ao) — Controlled Antigravity Multi-Agent Control Plane

Usage:
  ao serve [--port 3095] [--bind 127.0.0.1] [--tailscale]
  ao setup [--yes] [--dry-run] [--port 3095] [--transport http|stdio]
  ao mcp
  ao exec [--scope read|pod|studio] [--room <id>] [--search] [<code> | --file <path> | --stdin]
  ao batch --queue <path> --playbook <id> [--repo <path>] [--concurrency 2] [--on-conflict pause_item|skip_merge|resolve_pod] [--dry-run] [--wait]
  ao hook pre-tool|post-tool|stop
  ao worktree list|prune [--repo <path>] [--base <branch>] [--include-unmerged] [--dry-run]
  ao validate <playbook.yaml> [...]
  ao import-workmesh <workmesh-playbook.yaml> [--out <ao-playbook.yaml>]
  ao run --playbook <id> --title <task> [--repo <path>] [--prompt <text>]
  ao trace <roomId> [--run <runId>]
  ao analyze --playbook <id> [--limit 30] [--json]
  ao doctor`)
}
