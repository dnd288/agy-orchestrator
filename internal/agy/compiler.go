package agy

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agy-orchestrator/internal/catalog"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/guardrail"
	"agy-orchestrator/internal/playbook"
)

type CompileOptions struct {
	WorkDir         string
	Room            domain.Room
	Playbook        playbook.Playbook
	Ticket          domain.PodTicket
	Tasks           []playbook.ParallelTask
	SharedContextMD string
	SkillsDir       string
	MCPURL          string
}

type CompiledPod struct {
	ContractRulePath  string
	WorkflowPath      string
	SwarmBriefPath    string
	CompiledAgents    []string
	MirroredSkills    []string
	EffectivePromptMD string
	PodContractText   string
}

type Compiler struct{}

func NewCompiler() *Compiler {
	return &Compiler{}
}

// CompilePod writes dynamic Pod Contracts, missing skills/agents (git-excluded),
// run_workflow Python scripts (for mode: workflow), or swarm briefs (for mode: swarm).
func (c *Compiler) CompilePod(opts CompileOptions) (CompiledPod, error) {
	if strings.TrimSpace(opts.WorkDir) == "" {
		return CompiledPod{}, fmt.Errorf("CompilePod requires WorkDir")
	}
	var out CompiledPod
	var excludePatterns []string
	excludePatterns = append(excludePatterns, DefaultRuntimeExcludePatterns()...)

	// 1. Render and write .agents/rules/ao-pod-contract.md
	contractText := RenderPodContractMarkdown(opts)
	out.PodContractText = contractText
	rulePath := filepath.Join(opts.WorkDir, ".agents", "rules", "ao-pod-contract.md")
	if err := os.MkdirAll(filepath.Dir(rulePath), 0o755); err != nil {
		return out, fmt.Errorf("mkdir rules: %w", err)
	}
	if err := os.WriteFile(rulePath, []byte(contractText), 0o644); err != nil {
		return out, fmt.Errorf("write ao-pod-contract.md: %w", err)
	}
	out.ContractRulePath = rulePath

	// 2. Collect referenced roles & skills
	roleSet := map[string]bool{}
	if opts.Ticket.RoleID != "" {
		roleSet[opts.Ticket.RoleID] = true
	}
	for _, wr := range opts.Ticket.WorkerRoles {
		if wr != "" {
			roleSet[wr] = true
		}
	}
	for _, t := range opts.Tasks {
		if t.Role != "" {
			roleSet[t.Role] = true
		}
	}

	skillSet := map[string]bool{"ao-pod-discipline": true}
	switch opts.Ticket.Mode {
	case domain.PodModeWorkflow:
		skillSet["ao-workflow-orchestration"] = true
	case domain.PodModeSwarm:
		skillSet["ao-swarm-coordination"] = true
	}

	for rID := range roleSet {
		role, ok := opts.Playbook.Roles[rID]
		if !ok {
			continue
		}
		for _, sk := range role.Skills {
			if strings.TrimSpace(sk) != "" {
				skillSet[strings.TrimSpace(sk)] = true
			}
		}

		// Write dynamic .agents/agents/<role>/agent.md only if project does not already track one
		agentPath := filepath.Join(opts.WorkDir, ".agents", "agents", rID, "agent.md")
		if _, err := os.Stat(agentPath); os.IsNotExist(err) {
			if err := os.MkdirAll(filepath.Dir(agentPath), 0o755); err != nil {
				return out, err
			}
			content := RenderAgentMarkdown(rID, role)
			if err := os.WriteFile(agentPath, []byte(content), 0o644); err != nil {
				return out, fmt.Errorf("write agent %s: %w", rID, err)
			}
			out.CompiledAgents = append(out.CompiledAgents, rID)
			excludePatterns = append(excludePatterns, fmt.Sprintf(".agents/agents/%s/", rID))
		}
	}

	// 3. Mirror needed skills from global skillsDir or embedded catalog if not already present in workDir/.agents/skills/
	for sk := range skillSet {
		dst := filepath.Join(opts.WorkDir, ".agents", "skills", sk, "SKILL.md")
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		raw, found := resolveSkillContent(sk, opts.SkillsDir)
		if !found {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return out, err
		}
		if err := os.WriteFile(dst, []byte(raw), 0o644); err != nil {
			return out, err
		}
		out.MirroredSkills = append(out.MirroredSkills, sk)
		excludePatterns = append(excludePatterns, fmt.Sprintf(".agents/skills/%s/", sk))
	}

	// 4. Shared Context copy for Pod
	if strings.TrimSpace(opts.SharedContextMD) != "" {
		scPath := filepath.Join(opts.WorkDir, ".ao", "runtime", "SHARED_CONTEXT.md")
		if err := os.MkdirAll(filepath.Dir(scPath), 0o755); err == nil {
			_ = os.WriteFile(scPath, []byte(opts.SharedContextMD), 0o644)
		}
	}

	// 5. Mirror local_excluded project hooks from main repo into linked worktree so Pod hooks always run.
	if strings.TrimSpace(opts.Room.RepoPath) != "" && opts.WorkDir != opts.Room.RepoPath {
		for _, rel := range []string{".agents/hooks.json", ".ao/hooks.yaml"} {
			src := filepath.Join(opts.Room.RepoPath, filepath.FromSlash(rel))
			dst := filepath.Join(opts.WorkDir, filepath.FromSlash(rel))
			if _, dstErr := os.Stat(dst); os.IsNotExist(dstErr) {
				if raw, srcErr := os.ReadFile(src); srcErr == nil {
					if mkErr := os.MkdirAll(filepath.Dir(dst), 0o755); mkErr == nil {
						if wErr := os.WriteFile(dst, raw, 0o644); wErr == nil {
							excludePatterns = append(excludePatterns, rel)
						}
					}
				}
			}
		}
	}

	// 6. Generate workflow script or swarm brief depending on Pod mode
	switch opts.Ticket.Mode {
	case domain.PodModeWorkflow:
		wfPath := filepath.Join(opts.WorkDir, ".ao", "workflows", safeSegment(opts.Ticket.StageID, "stage")+".py")
		if err := os.MkdirAll(filepath.Dir(wfPath), 0o755); err != nil {
			return out, err
		}
		if err := os.WriteFile(wfPath, []byte(RenderWorkflowPython(opts, contractText)), 0o644); err != nil {
			return out, fmt.Errorf("write workflow script: %w", err)
		}
		out.WorkflowPath = wfPath
	case domain.PodModeSwarm:
		sbPath := filepath.Join(opts.WorkDir, ".ao", "swarm_brief.md")
		if err := os.MkdirAll(filepath.Dir(sbPath), 0o755); err != nil {
			return out, err
		}
		if err := os.WriteFile(sbPath, []byte(RenderSwarmBriefMarkdown(opts, contractText)), 0o644); err != nil {
			return out, fmt.Errorf("write swarm_brief.md: %w", err)
		}
		out.SwarmBriefPath = sbPath
	}

	if isGitRepo(context.Background(), opts.WorkDir) {
		_ = EnsureGitInfoExclude(opts.WorkDir, excludePatterns...)
	}

	out.EffectivePromptMD = RenderEffectivePrompt(opts, out)
	return out, nil
}

func RenderPodContractMarkdown(opts CompileOptions) string {
	g := opts.Ticket.Guardrails
	var b strings.Builder
	b.WriteString("---\ntrigger: always_on\n---\n\n")
	b.WriteString("# AO Pod Contract (Enforced by System 0)\n\n")
	b.WriteString(fmt.Sprintf("- **Room ID:** `%s`\n", opts.Room.ID))
	b.WriteString(fmt.Sprintf("- **Run ID:** `%s`\n", opts.Ticket.RunID))
	b.WriteString(fmt.Sprintf("- **Pod Ticket:** `%s` (stage `%s`, role `%s`, mode `%s`, workspace `%s`)\n",
		opts.Ticket.ID, opts.Ticket.StageID, opts.Ticket.RoleID, opts.Ticket.Mode, opts.Ticket.Workspace))
	if g.ReadOnly {
		b.WriteString("- **Permission Policy:** **STRICT READ-ONLY** (`--sandbox`, any repo mutation will be failed & rolled back)\n")
	} else {
		if len(g.AllowedPaths) > 0 {
			b.WriteString("- **Allowed Write Paths:** `" + strings.Join(g.AllowedPaths, "`, `") + "`\n")
		} else {
			b.WriteString("- **Allowed Write Paths:** workspace files excluding protected paths\n")
		}
	}
	if len(g.ProtectedPaths) > 0 {
		b.WriteString("- **Protected Paths (FORBIDDEN):** `" + strings.Join(g.ProtectedPaths, "`, `") + "`\n")
	}
	b.WriteString(fmt.Sprintf("- **Scope Violation Action:** `%s`\n", firstNonEmptyStr(g.OnScopeViolation, domain.ScopeViolationRollbackAndFail)))
	if g.TimeoutSec > 0 || g.MaxTurns > 0 || g.MaxSubagents > 0 || g.MaxTokens > 0 || g.MaxCostUSD > 0 {
		subPol := firstNonEmptyStr(g.SubagentPolicy, domain.SubagentPolicyHard)
		b.WriteString(fmt.Sprintf("- **Budget Caps:** timeout=%ds (soft wrap-up steer at ~80%%), max_turns=%d, max_subagents=%d (%s), max_tokens=%d, max_cost=$%.2f\n",
			g.TimeoutSec, g.MaxTurns, g.MaxSubagents, subPol, g.MaxTokens, g.MaxCostUSD))
	}
	if len(g.VerifyCommands) > 0 {
		b.WriteString("- **System 0 Zero-Trust Verify Commands (re-run on HEAD after exit):**\n")
		for _, c := range g.VerifyCommands {
			b.WriteString(fmt.Sprintf("  - `%s`\n", c))
		}
	}
	if opts.MCPURL != "" {
		b.WriteString(fmt.Sprintf("\n## AO Governance MCP Tools (`ao` at `%s`)\n", opts.MCPURL))
	} else {
		b.WriteString("\n## AO Governance MCP Tools (`ao`)\n")
	}
	b.WriteString("- Always pass `room_id: \"" + opts.Room.ID + "\"` and `run_id: \"" + opts.Ticket.RunID + "\"` when calling:\n")
	b.WriteString("  - `ao_execute(scope=\"pod\", room_id=..., run_id=..., code=...)` (synchronous JS sandbox, NO `async`/`await`): `ao.writeArtifact({key, contentMd, format})`, `ao.addFinding({artifactKey, severity, title, critiqueMd})`, `ao.resolveFinding({findingId, status})`, `ao.postMessage({role, summaryMd})`, `ao.pollSteer()`, `ao.getSharedContext()`, `ao.getArtifact(key)`.\n")
	b.WriteString("  - `ao_run_gate` (0-token shell verify or Guarded Chain `steps`), `ao_hitl` (context-aware HITL with `impact_level: low|medium|high`), `ao_search` (discover full `ao.*` JS SDK).\n")
	b.WriteString("- **Anti-Fluff Rule:** Never emit synthetic `[ev:...]` tokens. Cite exact file paths, line numbers, git commits, and verified command outputs.\n")
	return b.String()
}

func RenderAgentMarkdown(roleID string, r playbook.Role) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString(fmt.Sprintf("name: %s\n", roleID))
	desc := strings.TrimSpace(r.Label)
	if desc == "" {
		desc = roleID
	}
	b.WriteString(fmt.Sprintf("description: %s (%s)\n", desc, r.Mention))
	b.WriteString("mainAgent: true\n")
	b.WriteString("subagent: true\n")
	if effModel := r.EffectiveModel(); effModel != "" {
		b.WriteString(fmt.Sprintf("model: %s\n", effModel))
	}
	if r.Orchestrator != nil && r.Orchestrator.IsActive() {
		p := firstNonEmptyStr(strings.TrimSpace(r.Orchestrator.Planner), "host-default")
		ex := firstNonEmptyStr(strings.TrimSpace(r.Orchestrator.Executor), "host-default")
		b.WriteString(fmt.Sprintf("# ao-orchestrator: planner=%s executor=%s\n", p, ex))
	}
	b.WriteString(fmt.Sprintf("commandExecutionPolicy: %s\n", guardrail.CommandExecutionPolicy(r.ReadOnly)))
	if len(r.Skills) > 0 {
		b.WriteString("skills:\n")
		for _, sk := range r.Skills {
			b.WriteString(fmt.Sprintf("  - //skills/%s\n", sk))
		}
	}
	b.WriteString("---\n\n# System Prompt\n\n")
	if strings.TrimSpace(r.Soul) != "" {
		b.WriteString(strings.TrimSpace(r.Soul) + "\n")
	} else {
		b.WriteString(fmt.Sprintf("You are %s (%s) inside an ao-governed Pod.\n", desc, r.Mention))
	}
	return b.String()
}

func RenderWorkflowPython(opts CompileOptions, contractText string) string {
	ws := opts.Ticket.Workspace
	if ws == "" {
		ws = domain.AgyWorkspaceShare
	}
	schemaLiteral := `{"type":"object","properties":{"summary":{"type":"string"},"changed_files":{"type":"array","items":{"type":"string"}}},"required":["summary"]}`

	var b strings.Builder
	b.WriteString("# Auto-generated bounded Antigravity workflow script by agy-orchestrator (ao)\n")
	b.WriteString(fmt.Sprintf("POD_CONTRACT = %q\n\n", contractText))
	b.WriteString(fmt.Sprintf("RESULT_SCHEMA = %s\n\n", schemaLiteral))
	b.WriteString(fmt.Sprintf("phase(%q)\n", firstNonEmptyStr(opts.Ticket.StageID, "pod_workflow")))

	if len(opts.Tasks) > 0 {
		b.WriteString("tasks = [\n")
		for _, t := range opts.Tasks {
			wRole := opts.Playbook.Roles[t.Role]
			tier := mapModelToWorkflowTier(wRole.Model)
			typeName := "self"
			if wRole.ReadOnly {
				typeName = "research"
			}
			fullPrompt := t.Prompt
			if strings.TrimSpace(wRole.Soul) != "" {
				fullPrompt = "[Role Persona: " + strings.TrimSpace(wRole.Label) + " (" + wRole.Mention + ")]\n" + strings.TrimSpace(wRole.Soul) + "\n\n" + t.Prompt
			}
			b.WriteString(fmt.Sprintf("    {\"role\": %q, \"type_name\": %q, \"tier\": %q, \"prompt\": %q},\n", t.Role, typeName, tier, fullPrompt))
		}
		b.WriteString("]\n")
		b.WriteString(fmt.Sprintf(
			"results = await parallel(tasks, lambda t: agent(\n"+
				"    prompt=f\"{POD_CONTRACT}\\n\\nRole: @{t['role']}\\nTask:\\n{t['prompt']}\",\n"+
				"    type_name=t[\"type_name\"],\n"+
				"    role=t[\"role\"],\n"+
				"    workspace=%q,\n"+
				"    model=t[\"tier\"],\n"+
				"    schema=RESULT_SCHEMA,\n"+
				"))\n", ws))
	} else if len(opts.Ticket.WorkerRoles) > 0 {
		b.WriteString("workers = [\n")
		for _, wr := range opts.Ticket.WorkerRoles {
			wRole := opts.Playbook.Roles[wr]
			tier := mapModelToWorkflowTier(wRole.Model)
			typeName := "self"
			if wRole.ReadOnly {
				typeName = "research"
			}
			persona := strings.TrimSpace(wRole.Soul)
			if persona != "" {
				persona = "[Role Persona: " + strings.TrimSpace(wRole.Label) + " (" + wRole.Mention + ")]\n" + persona
			}
			b.WriteString(fmt.Sprintf("    {\"role\": %q, \"type_name\": %q, \"tier\": %q, \"persona\": %q},\n", wr, typeName, tier, persona))
		}
		b.WriteString("]\n")
		b.WriteString(fmt.Sprintf(
			"results = await parallel(workers, lambda w: agent(\n"+
				"    prompt=f\"{POD_CONTRACT}\\n\\nSub-role: @{w['role']}\\n{w['persona']}\\n\\nRoom Goal:\\n\" + %q,\n"+
				"    type_name=w[\"type_name\"],\n"+
				"    role=w[\"role\"],\n"+
				"    workspace=%q,\n"+
				"    model=w[\"tier\"],\n"+
				"    schema=RESULT_SCHEMA,\n"+
				"))\n", opts.Ticket.Prompt, ws))
	} else {
		activeRole := opts.Playbook.Roles[opts.Ticket.RoleID]
		typeName := "self"
		if activeRole.ReadOnly {
			typeName = "research"
		}
		b.WriteString(fmt.Sprintf("res = await agent(prompt=POD_CONTRACT + \"\\n\\n\" + %q, type_name=%q, workspace=%q, schema=RESULT_SCHEMA)\n",
			opts.Ticket.Prompt, typeName, ws))
		b.WriteString("results = [res]\n")
	}
	b.WriteString("log(f\"Completed {len(results)} workflow agent(s)\")\n")
	b.WriteString("results\n")
	return b.String()
}

func RenderSwarmBriefMarkdown(opts CompileOptions, contractText string) string {
	ws := opts.Ticket.Workspace
	if ws == "" {
		ws = domain.AgyWorkspaceBranch
	}
	var b strings.Builder
	b.WriteString("# AO Bounded Swarm Brief\n\n")
	b.WriteString("IMPORTANT: Antigravity swarm workers do NOT inherit `.agents/rules/` or MCP servers. Include the verbatim Pod Contract below inside every `swarm(action=\"add\", brief=...)` call.\n\n")
	b.WriteString(fmt.Sprintf("- Recommended `workspace` for coding workers: `%s`\n", ws))
	b.WriteString("- Land/merge worker edits BEFORE calling `swarm(action=\"kill\", name=...)`.\n")
	b.WriteString(fmt.Sprintf("- Swarm Worker CLI parity (since swarm workers lack MCP): `ao exec --scope pod --room %q 'ao.writeArtifact({key: \"...\", contentMd: \"...\"})'` (pass `--run %q` when needed; `ao exec --search` lists SDK methods).\n\n", opts.Room.ID, opts.Ticket.RunID))
	if len(opts.Ticket.WorkerRoles) > 0 {
		b.WriteString("## Allowed Workers & Model Pinning\n")
		for _, wr := range opts.Ticket.WorkerRoles {
			role := opts.Playbook.Roles[wr]
			extra := ""
			if role.UsesOrchestrator() && role.Orchestrator != nil && role.Orchestrator.IsActive() {
				extra = fmt.Sprintf(" (planner=%s, executor=%s)",
					firstNonEmptyStr(role.Orchestrator.Planner, "default"),
					firstNonEmptyStr(role.Orchestrator.Executor, "default"))
			}
			b.WriteString(fmt.Sprintf("- `%s` (`%s`): model `%s`%s", wr, role.Mention, firstNonEmptyStr(role.EffectiveModel(), "inherit"), extra))
			if len(role.Skills) > 0 {
				b.WriteString(" | skills: " + strings.Join(role.Skills, ", "))
			}
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	b.WriteString("## Verbatim Contract to Embed in Worker Briefs\n```markdown\n")
	b.WriteString(strings.TrimSpace(contractText) + "\n```\n")
	return b.String()
}

func RenderEffectivePrompt(opts CompileOptions, compiled CompiledPod) string {
	var b strings.Builder
	switch opts.Ticket.Mode {
	case domain.PodModeBoost:
		b.WriteString("/boost ")
		b.WriteString(firstNonEmptyStr(opts.Room.Title, opts.Ticket.StageID, "solve task"))
		b.WriteString("\n\n")
	case domain.PodModeTeamwork:
		b.WriteString("/teamwork ")
		b.WriteString(firstNonEmptyStr(opts.Room.Title, opts.Ticket.StageID, "deliver objective"))
		b.WriteString("\n\n")
	}
	b.WriteString(strings.TrimSpace(compiled.PodContractText))
	if role, ok := opts.Playbook.Roles[opts.Ticket.RoleID]; ok {
		b.WriteString("\n\n---\n## Active Role Identity\n")
		b.WriteString(fmt.Sprintf("- **Role:** %s (%s)\n", firstNonEmptyStr(role.Label, opts.Ticket.RoleID), role.Mention))
		if role.Archetype != "" {
			b.WriteString(fmt.Sprintf("- **Archetype:** `%s`\n", role.Archetype))
		}
		if role.UsesOrchestrator() {
			p := "host-default"
			ex := "host-default"
			if role.Orchestrator != nil {
				p = firstNonEmptyStr(strings.TrimSpace(role.Orchestrator.Planner), "host-default")
				ex = firstNonEmptyStr(strings.TrimSpace(role.Orchestrator.Executor), "host-default")
			}
			b.WriteString(fmt.Sprintf("- **Dual-Model Orchestrator:** `%s` (Planner: `%s`, Executor: `%s`)\n", role.EffectiveModel(), p, ex))
		}
		if len(role.Skills) > 0 {
			b.WriteString("- **Attached Skills (under `.agents/skills/` or host):** `" + strings.Join(role.Skills, "`, `") + "`\n")
		}
		if strings.TrimSpace(role.Soul) != "" {
			b.WriteString("\n" + strings.TrimSpace(role.Soul))
		}
	}
	if strings.TrimSpace(opts.SharedContextMD) != "" {
		b.WriteString("\n\n---\n## Shared Context\n")
		b.WriteString(strings.TrimSpace(opts.SharedContextMD))
	}
	switch opts.Ticket.Mode {
	case domain.PodModeWorkflow:
		if compiled.WorkflowPath != "" {
			b.WriteString(fmt.Sprintf("\n\n---\n## Workflow Pod Instructions (`mode: workflow`)\nExecute or adapt the bounded script at `%s` using `run_workflow(ScriptPath=%q, Description=...)`, review/integrate results, verify checks, and persist your deliverable artifact via `ao_execute(scope=\"pod\", ...)` calling `ao.writeArtifact(...)`.", compiled.WorkflowPath, compiled.WorkflowPath))
		}
	case domain.PodModeSwarm:
		if compiled.SwarmBriefPath != "" {
			b.WriteString(fmt.Sprintf("\n\n---\n## Swarm Pod Instructions (`mode: swarm`)\nRead `%s`, fan out bounded workers via `swarm`, embed the verbatim contract in every brief, merge/land verified changes before killing workers, and persist your deliverable artifact via `ao_execute(scope=\"pod\", ...)` calling `ao.writeArtifact(...)`.", compiled.SwarmBriefPath))
		}
	case domain.PodModeSubagent:
		if len(opts.Ticket.WorkerRoles) > 0 {
			b.WriteString(fmt.Sprintf("\n\n---\n## Subagent Pod Instructions (`mode: subagent`)\nDelegate focused tasks cleanly via `invoke_subagent` to compiled roles (%s), verify checks, and persist deliverables via `ao_execute(scope=\"pod\", ...)` calling `ao.writeArtifact(...)`.", strings.Join(opts.Ticket.WorkerRoles, ", ")))
		}
	case domain.PodModeBoost:
		b.WriteString(fmt.Sprintf("\n\n---\n## Boost Deep Reasoning Pod Instructions (`mode: boost`)\nYou are running `/boost` inside `WorkDir=%q`. Keep all file writes inside `allowed_paths`, never touch `protected_paths`, let the iterative implementation/challenge/verification loop finish, and persist your deliverable artifact via `ao_execute(scope=\"pod\", ...)` calling `ao.writeArtifact(...)`.", opts.WorkDir))
	case domain.PodModeTeamwork:
		integrity := firstNonEmptyStr(opts.Ticket.TeamworkIntegrity, domain.TeamworkIntegrityDevelopment)
		b.WriteString(fmt.Sprintf("\n\n---\n## Teamwork Autonomous Pod Instructions (`mode: teamwork`, `integrity_mode: %s`)\nCRITICAL CONSTRAINTS FOR HEADLESS `ao` EXECUTION:\n1. **Pin Project Directory:** Use the existing workspace `%s` directly; DO NOT create or switch to `~/teamwork_projects/...` so System 0 Scope Guard and Zero-Trust Verify run cleanly on `HEAD`.\n2. **Skip Interactive Phase 1 Q&A:** Do NOT ask scoping interview questions. Derive scope, requirements, acceptance criteria, and verification commands directly from Shared Context, `acceptance_contract`, and Assigned Task.\n3. **Integrity Mode:** Enforce `%s` verification rigor strictly inside `allowed_paths`/`protected_paths`.\n4. **Deliverable:** Persist your summary artifact via `ao_execute(scope=\"pod\", ...)` calling `ao.writeArtifact(...)` before exiting.", integrity, opts.WorkDir, integrity))
	}
	b.WriteString("\n\n---\n## Assigned Task\n")
	b.WriteString(strings.TrimSpace(opts.Ticket.Prompt))
	b.WriteByte('\n')
	return b.String()
}

func mapModelToWorkflowTier(model string) string {
	low := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.Contains(low, "helium-low") || strings.Contains(low, "hydrogen-low"):
		return "flash_lite"
	case strings.Contains(low, "hydrogen") || strings.Contains(low, "helium") || strings.Contains(low, "carbon"):
		return "flash"
	case low == "" || strings.Contains(low, "orchestrator"):
		return "inherit"
	default:
		return "pro"
	}
}

func resolveSkillContent(skillName, skillsDir string) (string, bool) {
	if strings.TrimSpace(skillsDir) != "" {
		for _, cand := range []string{
			filepath.Join(skillsDir, skillName, "SKILL.md"),
			filepath.Join(skillsDir, "core", skillName, "SKILL.md"),
			filepath.Join(skillsDir, "meta", skillName, "SKILL.md"),
		} {
			if raw, err := os.ReadFile(cand); err == nil {
				return string(raw), true
			}
		}
	}
	for _, rel := range []string{
		"skills/core/" + skillName + "/SKILL.md",
		"skills/meta/" + skillName + "/SKILL.md",
	} {
		if txt, err := catalog.ReadText(rel); err == nil {
			return txt, true
		}
	}
	return "", false
}
