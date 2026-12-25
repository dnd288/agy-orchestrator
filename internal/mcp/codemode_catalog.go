package mcp

import (
	"fmt"
	"strings"
)

type sdkMethodDoc struct {
	Name      string
	Category  string // read | pod | studio | telemetry
	Scope     string // read | pod | studio
	Signature string
	Summary   string
	Returns   string
}

var sdkCatalog = []sdkMethodDoc{
	// read
	{
		Name:      "inspectProject",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.inspectProject(repoPath: string)",
		Summary:   "Scan repository stacks, suggested verify commands, git status, topDirs, existing .agents/.ao files, and host CLIs/MCPs/CI capabilities.",
		Returns:   "{repoPath, exists, isGitRepo, hasAoPlaybook, topDirs, detectedStacks, suggestedVerify, existingAgents, existingSkills, capabilities}",
	},
	{
		Name:      "listModels",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.listModels()",
		Summary:   "Probe live Antigravity models, hostOrchestratorDefaults, hostStatus, and System 1/2 backends.",
		Returns:   "{live, hostStatus, hostOrchestratorDefaults, system1Backend, system2Backend, models}",
	},
	{
		Name:      "listPlaybooks",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.listPlaybooks(opts?: string | {repoPath?: string, full?: boolean})",
		Summary:   "List embedded, global (~/.ao), and optional project playbooks. Returns slim role/stage summaries by default.",
		Returns:   "Array<{id, name, source, workspaceMode, description, roles, stages}>",
	},
	{
		Name:      "getPlaybook",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.getPlaybook(id: string | {id, repoPath?}, repoPath?: string)",
		Summary:   "Fetch a single complete ao/v1 Playbook object by ID.",
		Returns:   "Playbook",
	},
	{
		Name:      "listArchetypes",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.listArchetypes(opts?: {full?: boolean})",
		Summary:   "List the 6 built-in Pod Archetypes (slim metadata by default; pass {full: true} for raw markdown).",
		Returns:   "Array<{name, description, model, readOnly, skills, orchestrator?}>",
	},
	{
		Name:      "listSkills",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.listSkills(opts?: string | {repoPath?: string, full?: boolean})",
		Summary:   "List embedded, global, host, and optional project skills without full SKILL.md bodies unless full=true.",
		Returns:   "{embedded: [{name, category, description}], global, host, project}",
	},
	{
		Name:      "getSkill",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.getSkill(slug: string | {slug, repoPath?}, repoPath?: string)",
		Summary:   "Read full SKILL.md content for one skill by slug.",
		Returns:   "{slug, source, path, content}",
	},
	{
		Name:      "listRooms",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.listRooms(opts?: {status?, playbookId?, parentRoomId?, limit?: number})",
		Summary:   "List War-Rooms in compact summary form (default limit: 20, max: 100).",
		Returns:   "{total, limit, rooms: Array<{id, playbookId, title, status, workspaceMode, repoPath, updatedAt}>}",
	},
	{
		Name:      "getRoom",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.getRoom(roomId?: string | {roomId?, include?: string[]}, opts?: {include?: string[]})",
		Summary:   "Fetch slim room summary (metadata, counts, artifactsMeta without bodies, openFindings, pendingHitl, latestGuardrail). Pass include: ['artifacts','messages','findings','tickets','guardrails','hitl','runs','sharedContext','all'] when needed.",
		Returns:   "{room, latestRun, counts, artifactsMeta, openFindings, pendingHitl, latestGuardrail, sharedContext, ...included}",
	},
	{
		Name:      "getArtifact",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.getArtifact(opts: string | {roomId?, key|artifactKey, version?}, key?, version?)",
		Summary:   "Fetch full content of a single artifact (latest or specific version).",
		Returns:   "Artifact {id, roomId, runId, artifactKey, version, title, format, contentMd, createdAt}",
	},
	{
		Name:      "listFindings",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.listFindings(opts?: {roomId?, status?, severity?, full?: boolean})",
		Summary:   "List Debate Findings for a room filtered by status/severity (omits critiqueMd unless full=true).",
		Returns:   "Array<DebateFindingSummary>",
	},
	{
		Name:      "listMessages",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.listMessages(opts?: {roomId?, kind?, limit?: number, full?: boolean})",
		Summary:   "List newest room messages (default limit: 20, truncates summaryMd to 500 chars unless full=true).",
		Returns:   "Array<RoomMessage>",
	},
	{
		Name:      "getSharedContext",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.getSharedContext(opts?: string | {roomId?, neutral?: boolean})",
		Summary:   "Read @pm Shared Context snapshot (neutral=true returns sanitized reviewer NeutralMD only).",
		Returns:   "{roomId, version, summary?, renderedMd?, neutralMd?, data?}",
	},
	{
		Name:      "listEvidence",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.listEvidence(roomId?: string)",
		Summary:   "List evidence items attached to a War-Room.",
		Returns:   "{evidence: Array<EvidenceItem>}",
	},
	{
		Name:      "readEvidence",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.readEvidence(evKey: string | {evKey, roomId?}, roomId?: string)",
		Summary:   "Read a single evidence item by evKey.",
		Returns:   "EvidenceItem",
	},
	{
		Name:      "pollSteer",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.pollSteer(roomId?: string)",
		Summary:   "Drain pending live human steer instructions for a room.",
		Returns:   "{roomId, steers: string[], count}",
	},

	{
		Name:      "listBatches",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.listBatches(opts?: {status?, limit?: number})",
		Summary:   "List System 0 Batch Wave runs including completedItems, failedItems, startedAt, and finishedAt.",
		Returns:   "{batches: Array<BatchRun>}",
	},
	{
		Name:      "getBatch",
		Category:  "read",
		Scope:     "read",
		Signature: "ao.getBatch(batchId: string | {batchId})",
		Summary:   "Fetch BatchDetail including waves[][] and per-item roomId/status/mergeSha.",
		Returns:   "{batch, items, waves}",
	},

	// telemetry
	{
		Name:      "analyzeRun",
		Category:  "telemetry",
		Scope:     "read",
		Signature: "ao.analyzeRun(opts?: string | {roomId?, runId?})",
		Summary:   "Analyze run trace spans & Guardrail KPIs (bottlenecks, retries, waste, cacheHitRate, bypassedLlmCalls).",
		Returns:   "TraceAnalysis",
	},
	{
		Name:      "analyzePlaybook",
		Category:  "telemetry",
		Scope:     "read",
		Signature: "ao.analyzePlaybook(opts: string | {playbookId, limit?: number}, limit?: number)",
		Summary:   "Aggregate cross-run token efficiency, cache hit rate, retry waste, bypassed LLM calls, per-role breakdown, and tuning hints.",
		Returns:   "PlaybookEfficiencyReport",
	},
	{
		Name:      "getRunTrace",
		Category:  "telemetry",
		Scope:     "read",
		Signature: "ao.getRunTrace(opts?: {roomId?, runId?, spanKind?, limit?: number})",
		Summary:   "Fetch TraceSpans for a run with optional spanKind filter (default limit: 200).",
		Returns:   "{runId, total, spans: Array<TraceSpan>}",
	},

	// pod
	{
		Name:      "writeArtifact",
		Category:  "pod",
		Scope:     "pod",
		Signature: "ao.writeArtifact({roomId?, runId?, key|artifactKey, title?, format?, contentMd, role?, changeNote?})",
		Summary:   "Persist a versioned deliverable artifact (markdown|html|json|text) and emit SSE. Returns compact receipt (no markdown echo).",
		Returns:   "{ok, id, roomId, runId, key, version, format, bytes, sha256}",
	},
	{
		Name:      "addFinding",
		Category:  "pod",
		Scope:     "pod",
		Signature: "ao.addFinding({roomId?, runId?, artifactKey, artifactVersion?, raisedByRole?, raisedByModel?, targetRole?, severity, title, critiqueMd, optionALabel?, optionBLabel?})",
		Summary:   "Record a structured Debate finding (HALLUCINATION|MUST_FIX|RISK|JUDGMENT_CALL). Returns compact receipt.",
		Returns:   "{ok, id, roomId, artifactKey, severity, status, title}",
	},
	{
		Name:      "resolveFinding",
		Category:  "pod",
		Scope:     "pod",
		Signature: "ao.resolveFinding({findingId, status: 'FIXED'|'REJECTED_WITH_REASON'|'NEEDS_HITL', resolvedInVer?, note?})",
		Summary:   "Mark an open DebateFinding as resolved or needing HITL.",
		Returns:   "{ok, findingId, status}",
	},
	{
		Name:      "postMessage",
		Category:  "pod",
		Scope:     "pod",
		Signature: "ao.postMessage({roomId?, runId?, role?, badge?, messageKind?, summaryMd})",
		Summary:   "Post a status/progress card to the War-Room chat. Returns compact receipt.",
		Returns:   "{ok, id, roomId, kind, bytes}",
	},
	{
		Name:      "updateSharedContext",
		Category:  "pod",
		Scope:     "pod",
		Signature: "ao.updateSharedContext({roomId?, summary, agreedDecisions?: string[], nextHandoff?: string})",
		Summary:   "Update @pm Shared Context version and broadcast SSE. Returns compact receipt.",
		Returns:   "{ok, roomId, version, summaryBytes}",
	},
	{
		Name:      "decisionGate",
		Category:  "pod",
		Scope:     "pod",
		Signature: "ao.decisionGate({roomId?, provider?, state, questions, routes?})",
		Summary:   "Invoke System 1 classifier (Zero-Key agy_decision or Direct API Turbo) on structured questions.",
		Returns:   "DecisionGateResponse",
	},

	// studio
	{
		Name:      "setupProject",
		Category:  "studio",
		Scope:     "studio",
		Signature: "ao.setupProject({repoPath, playbookYaml, hooksYaml?, gitMode?: 'commit'|'local_excluded', requiredSecretKeys?: string[], customSkills?: Record<string, string>})",
		Summary:   "Atomically write <repo>/.ao/playbooks/<id>.yaml, optional .ao/hooks.yaml + .agents/hooks.json, .ao/secrets.env template (0600, always gitignored), .agents/agents/<role>/agent.md, custom skills, git ignore/exclude rules, and reload server.",
		Returns:   "{valid, playbookPath, hooksYamlPath, hooksJsonPath, gitMode, secretsTemplatePath, agentsWritten, skillsWritten, gitExcluded, reloaded, uiUrl}",
	},
	{
		Name:      "writeQueue",
		Category:  "studio",
		Scope:     "studio",
		Signature: "ao.writeQueue({repoPath, name, queue: {items: [...]}})",
		Summary:   "Validate and atomically write a Universal Work Queue JSON file to <repo>/.ao/queues/<name>.json.",
		Returns:   "{queuePath, itemCount}",
	},
	{
		Name:      "upsertPlaybook",
		Category:  "studio",
		Scope:     "studio",
		Signature: "ao.upsertPlaybook({yaml, repoPath?})",
		Summary:   "Validate and save a project (<repo>/.ao/playbooks/<id>.yaml when repoPath is set) or global (~/.ao/playbooks/<id>.yaml) playbook.",
		Returns:   "{savedPath, id, reloaded}",
	},
	{
		Name:      "deletePlaybook",
		Category:  "studio",
		Scope:     "studio",
		Signature: "ao.deletePlaybook(id: string | {id, repoPath?})",
		Summary:   "Delete a custom project (<repo>/.ao/playbooks) or global (~/.ao/playbooks) playbook YAML by id.",
		Returns:   "{deleted, path, reloaded}",
	},
	{
		Name:      "upsertSkill",
		Category:  "studio",
		Scope:     "studio",
		Signature: "ao.upsertSkill({slug, contentMd, repoPath?})",
		Summary:   "Create or update SKILL.md globally (~/.ao/skills) or project-natively (<repo>/.agents/skills).",
		Returns:   "{slug, path}",
	},
	{
		Name:      "importHostSkill",
		Category:  "studio",
		Scope:     "studio",
		Signature: "ao.importHostSkill({slug, repoPath?})",
		Summary:   "Import a host skill from ~/.gemini/config/skills into ~/.ao/skills or <repo>/.agents/skills.",
		Returns:   "{imported, dst}",
	},
	{
		Name:      "importWorkmesh",
		Category:  "studio",
		Scope:     "studio",
		Signature: "ao.importWorkmesh({yaml, saveGlobal?, repoPath?, includeYaml?})",
		Summary:   "Convert a legacy Workmesh Playbook YAML into ao/v1 (omits echoed yaml when savedPath is written unless includeYaml=true).",
		Returns:   "{playbook, notes, savedPath, yaml?}",
	},
	{
		Name:      "createRoom",
		Category:  "studio",
		Scope:     "studio",
		Signature: "ao.createRoom({playbookId, title, repoPath?, workspaceMode?, vars?})",
		Summary:   "Create a new War-Room linked to a playbook and repository.",
		Returns:   "{roomId, status, playbookId, url, room}",
	},
	{
		Name:      "attachSession",
		Category:  "studio",
		Scope:     "studio",
		Signature: "ao.attachSession({roomId?, playbookId?, repoPath?, title?, conversationId?})",
		Summary:   "Attach an active Antigravity conversation_id to an existing or new War-Room (2-way sync).",
		Returns:   "{roomId, runId, url}",
	},
	{
		Name:      "startRun",
		Category:  "studio",
		Scope:     "studio",
		Signature: "ao.startRun({roomId, prompt?})",
		Summary:   "Start executing a War-Room DAG under Go System 0-1-2 control.",
		Returns:   "{runId, roomId, status, url}",
	},
	{
		Name:      "steerRun",
		Category:  "studio",
		Scope:     "studio",
		Signature: "ao.steerRun({roomId, note})",
		Summary:   "Send live steer instructions to an active Pod via stdin stream-json or poll queue.",
		Returns:   "{deliveredLiveStdin, queuedForPoll}",
	},
	{
		Name:      "startBatch",
		Category:  "studio",
		Scope:     "studio",
		Signature: "ao.startBatch({playbookId, repoPath, queueFile?, onlyItems?: string[], items?, maxConcurrency?, baseBranch?, autoMerge?, avoidPathOverlap?, ignoredOverlapPaths?, mergeCommitTemplate?, postMergeVerify?, onMergeConflict?: 'pause_item'|'skip_merge'|'resolve_pod', dryRun?})",
		Summary:   "Schedule & execute dependency-ordered parallel War-Room waves with smart serialized auto-merge, post-merge verify rollback, and optional Helium conflict-resolver Pod.",
		Returns:   "BatchDetail {batch, items, waves}",
	},
	{
		Name:      "cancelBatch",
		Category:  "studio",
		Scope:     "studio",
		Signature: "ao.cancelBatch(batchId: string)",
		Summary:   "Cancel a running Batch Wave and its active child rooms.",
		Returns:   "BatchDetail",
	},
	{
		Name:      "resumeBatch",
		Category:  "studio",
		Scope:     "studio",
		Signature: "ao.resumeBatch(batchId: string)",
		Summary:   "Resume an interrupted Batch Wave.",
		Returns:   "BatchDetail",
	},
}

func (s *Server) handleSearch(args map[string]any) toolCallResult {
	cat := strings.ToLower(strings.TrimSpace(strArg(args, "category")))
	if cat == "" {
		cat = "all"
	}
	switch cat {
	case "all", "read", "pod", "studio", "telemetry":
	default:
		return toolErr("invalid category %q (expected all|read|pod|studio|telemetry)", cat)
	}
	query := strings.ToLower(strings.TrimSpace(strArg(args, "query")))
	includeRecipes := true
	if v, ok := args["include_recipes"].(bool); ok {
		includeRecipes = v
	}

	var matches []sdkMethodDoc
	for _, doc := range sdkCatalog {
		if cat != "all" && doc.Category != cat {
			continue
		}
		if query != "" {
			haystack := strings.ToLower(doc.Name + " " + doc.Category + " " + doc.Signature + " " + doc.Summary + " " + doc.Returns)
			if !strings.Contains(haystack, query) {
				continue
			}
		}
		matches = append(matches, doc)
	}

	var b strings.Builder
	b.WriteString("# `ao` Hybrid Code Mode SDK (`ao_execute`)\n\n")
	b.WriteString("- **Runtime:** Synchronous ES6 JS (`goja`) — **DO NOT use `async`/`await`**; every `ao.*` call returns plain JSON directly.\n")
	b.WriteString("- **Globals:** `ao.*` methods, readonly `ao.ctx` (`{roomId, runId, scope}`), `console.log(...)`. Limits: 20s default timeout (max 60s), max 30 host calls, 12 KB default output cap (auto-spills to `~/.ao/tmp/`).\n")
	b.WriteString("- **Return values:** Pass a single expression or a block ending with `return ...`.\n")
	b.WriteString("- **Permission Scopes:** `scope=\"read\"` (default), `scope=\"pod\"` (requires/pins `room_id`), `scope=\"studio\"` (all admin ops).\n\n")

	fmt.Fprintf(&b, "## SDK Methods (%d matched, category=%s", len(matches), cat)
	if query != "" {
		fmt.Fprintf(&b, ", query=%q", query)
	}
	b.WriteString(")\n\n")

	curCat := ""
	for _, doc := range matches {
		if doc.Category != curCat {
			curCat = doc.Category
			fmt.Fprintf(&b, "### `%s` (requires `scope: %q`)\n", curCat, doc.Scope)
		}
		fmt.Fprintf(&b, "- `%s` — %s Returns `%s`.\n", doc.Signature, doc.Summary, doc.Returns)
	}

	if includeRecipes {
		b.WriteString("\n## Recipes\n```js\n")
		b.WriteString("// 1. One-shot ao-builder discovery (scope=\"read\")\n")
		b.WriteString("({\n  repo: ao.inspectProject(\"/path/to/repo\"),\n  models: ao.listModels().models.map(m => m.id || m.name || m),\n  playbooks: ao.listPlaybooks(\"/path/to/repo\"),\n  skills: ao.listSkills(\"/path/to/repo\")\n})\n\n")
		b.WriteString("// 2. Slim room audit + read 1 artifact (scope=\"read\", room_id=\"rm_...\")\n")
		b.WriteString("const r = ao.getRoom();\nreturn { status: r.room.status, openFindings: r.openFindings, report: ao.getArtifact(\"acceptance_contract\") };\n\n")
		b.WriteString("// 3. Batch pod deliverables & status in 1 turn (scope=\"pod\", room_id=\"rm_...\", run_id=\"run_...\")\n")
		b.WriteString("const art = ao.writeArtifact({ key: \"release_dossier\", contentMd: \"# Done\\n...\" });\nconst msg = ao.postMessage({ role: \"builder\", summaryMd: \"Published release_dossier v\" + art.version });\nreturn { art, msg };\n\n")
		b.WriteString("// 4. Create room + start run (scope=\"studio\")\n")
		b.WriteString("const rm = ao.createRoom({ playbookId: \"controlled-feature-factory\", title: \"Add auth\", repoPath: \"/repo\" });\nreturn ao.startRun({ roomId: rm.roomId, prompt: \"Implement JWT middleware\" });\n")
		b.WriteString("```\n")
	}

	if query != "" && (strings.Contains(query, "schema") || strings.Contains(query, "playbook")) {
		b.WriteString("\n" + playbookSchemaMarkdown() + "\n")
	}

	return toolCallResult{Content: []toolContent{{Type: "text", Text: strings.TrimSpace(b.String())}}}
}
