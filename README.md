# Agy Orchestrator (`ao`)

Controlled, governed Antigravity (`agy`) multi-agent orchestration: **Go System 0-1-2 Native Control Plane** supervising bounded **Agy Execution Pods** (`single` | `subagent` | `workflow` | `swarm`).

## Quick Start

```bash
# Build UI & Go binary
cd web && bun install && bun run build && cd ..
go build -o ao ./cmd/ao

# Install ao-builder + Core Kit + MCP server for Antigravity (`agy`)
./ao setup --yes --port 3095

# Start server on :3095
./ao serve --port 3095
```

- Web UI: `http://127.0.0.1:3095`
- MCP Endpoint: `http://127.0.0.1:3095/mcp`
- Architecture & Decision Log: `docs/DECISION_LOG.md`
