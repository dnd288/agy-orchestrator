package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"agy-orchestrator/internal/agy"
	"agy-orchestrator/internal/catalog"
	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/telemetry"
)

func (s *Server) studioToolSpecs() []toolSpec {
	return []toolSpec{
		{Name: "ao_list_models", Description: "List live Antigravity models on this host plus System 1/2 backend status.", InputSchema: map[string]any{"type": "object"}},
		{Name: "ao_list_playbooks", Description: "List available ao/v1 playbooks (embedded, global ~/.ao, and optional project repo_path).", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"repo_path": map[string]any{"type": "string"}}}},
		{Name: "ao_get_playbook", Description: "Fetch a full Playbook definition by id (optionally from repo_path).", InputSchema: map[string]any{"type": "object", "required": []string{"id"}, "properties": map[string]any{"id": map[string]any{"type": "string"}, "repo_path": map[string]any{"type": "string"}}}},
		{Name: "ao_list_archetypes", Description: "List the 6 built-in Pod Archetypes (intake-auditor, pod-coordinator, scoped-builder, neutral-reviewer, final-verifier, domain-researcher).", InputSchema: map[string]any{"type": "object"}},
		{Name: "ao_list_skills", Description: "List embedded Core/Meta skills, global skills, and optionally host ~/.gemini/config/skills & project .agents/skills.", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"repo_path": map[string]any{"type": "string"}}}},
		{
			Name:        "ao_inspect_project",
			Description: "Scan a repository directory silently to detect stack/build/test commands, directories, git state, and existing .agents/ or .ao/ config.",
			InputSchema: map[string]any{"type": "object", "required": []string{"repo_path"}, "properties": map[string]any{"repo_path": map[string]any{"type": "string"}}},
		},
		{
			Name:        "ao_setup_project",
			Description: "Atomically deploy ao-builder's interview output into repo_path: writes <repo>/.ao/playbook.yaml, <repo>/.agents/agents/<role>/agent.md, <repo>/.agents/skills/<name>/SKILL.md, updates .git/info/exclude, and reloads server.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"repo_path", "playbook_yaml"},
				"properties": map[string]any{
					"repo_path":     map[string]any{"type": "string"},
					"playbook_yaml": map[string]any{"type": "string"},
					"custom_skills": map[string]any{"type": "object"},
				},
			},
		},
		{
			Name:        "ao_upsert_playbook",
			Description: "Validate and save a global or project-native ao/v1 Playbook YAML.",
			InputSchema: map[string]any{"type": "object", "required": []string{"yaml"}, "properties": map[string]any{"yaml": map[string]any{"type": "string"}, "repo_path": map[string]any{"type": "string"}}},
		},
		{
			Name:        "ao_delete_playbook",
			Description: "Delete a custom global playbook YAML by id.",
			InputSchema: map[string]any{"type": "object", "required": []string{"id"}, "properties": map[string]any{"id": map[string]any{"type": "string"}}},
		},
		{
			Name:        "ao_upsert_skill",
			Description: "Create or update a SKILL.md globally (~/.ao/skills) or project-natively (<repo>/.agents/skills).",
			InputSchema: map[string]any{"type": "object", "required": []string{"slug", "content_md"}, "properties": map[string]any{"slug": map[string]any{"type": "string"}, "content_md": map[string]any{"type": "string"}, "repo_path": map[string]any{"type": "string"}}},
		},
		{
			Name:        "ao_import_host_skill",
			Description: "Import a skill from host ~/.gemini/config/skills into global ~/.ao/skills or <repo>/.agents/skills.",
			InputSchema: map[string]any{"type": "object", "required": []string{"slug"}, "properties": map[string]any{"slug": map[string]any{"type": "string"}, "repo_path": map[string]any{"type": "string"}}},
		},
		{
			Name:        "ao_import_workmesh",
			Description: "Convert a legacy Workmesh Playbook YAML into an Antigravity-native ao/v1 Playbook.",
			InputSchema: map[string]any{"type": "object", "required": []string{"yaml"}, "properties": map[string]any{"yaml": map[string]any{"type": "string"}, "save_global": map[string]any{"type": "boolean"}, "repo_path": map[string]any{"type": "string"}}},
		},
		{
			Name:        "ao_create_room",
			Description: "Create a new War-Room linked to a playbook and repository.",
			InputSchema: map[string]any{"type": "object", "required": []string{"playbook_id", "title"}, "properties": map[string]any{"playbook_id": map[string]any{"type": "string"}, "title": map[string]any{"type": "string"}, "repo_path": map[string]any{"type": "string"}, "workspace_mode": map[string]any{"type": "string"}, "vars": map[string]any{"type": "object"}}},
		},
		{
			Name:        "ao_attach_session",
			Description: "Attach an active Antigravity chat conversation_id to an existing or newly created War-Room (2-way sync).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"room_id": map[string]any{"type": "string"}, "playbook_id": map[string]any{"type": "string"}, "repo_path": map[string]any{"type": "string"}, "title": map[string]any{"type": "string"}, "conversation_id": map[string]any{"type": "string"}}},
		},
		{
			Name:        "ao_start_run",
			Description: "Start executing a War-Room DAG under Go System 0-1-2 control.",
			InputSchema: map[string]any{"type": "object", "required": []string{"room_id"}, "properties": map[string]any{"room_id": map[string]any{"type": "string"}, "prompt": map[string]any{"type": "string"}}},
		},
		{
			Name:        "ao_steer_run",
			Description: "Send live steer instructions to an active Pod via stdin stream-json or ao_poll_steer queue.",
			InputSchema: map[string]any{"type": "object", "required": []string{"room_id", "note"}, "properties": map[string]any{"room_id": map[string]any{"type": "string"}, "note": map[string]any{"type": "string"}}},
		},
		{Name: "ao_get_room", Description: "Fetch complete Room state including PodTickets, GuardrailReports, HITLCheckpoints, Messages, Artifacts, and Findings.", InputSchema: map[string]any{"type": "object", "required": []string{"room_id"}, "properties": map[string]any{"room_id": map[string]any{"type": "string"}}}},
		{Name: "ao_list_rooms", Description: "List War-Rooms.", InputSchema: map[string]any{"type": "object"}},
		{Name: "ao_analyze_run", Description: "Analyze run trace spans & Guardrail KPIs (bottlenecks, retries, guardrail blocks, token/cost, bypassed LLM calls).", InputSchema: map[string]any{"type": "object", "required": []string{"room_id"}, "properties": map[string]any{"room_id": map[string]any{"type": "string"}, "run_id": map[string]any{"type": "string"}}}},
		{Name: "ao_analyze_playbook", Description: "Aggregate cross-run token efficiency, cache hit rate, retry waste, bypassed LLM calls, per-role breakdown, and tuning hints for a playbook.", InputSchema: map[string]any{"type": "object", "required": []string{"playbook_id"}, "properties": map[string]any{"playbook_id": map[string]any{"type": "string"}, "limit": map[string]any{"type": "integer"}}}},
		{Name: "ao_get_run_trace", Description: "Fetch raw TraceSpans waterfall for a room run.", InputSchema: map[string]any{"type": "object", "required": []string{"room_id"}, "properties": map[string]any{"room_id": map[string]any{"type": "string"}, "run_id": map[string]any{"type": "string"}}}},
	}
}

func (s *Server) dispatchStudioTool(ctx context.Context, name string, args map[string]any) toolCallResult {
	cfg := s.opts.Config
	if cfg == nil {
		cfg = &config.Config{}
	}

	switch name {
	case "ao_list_models":
		models, live := config.DiscoverAgyModels(ctx, cfg.AgyBinary)
		home, _ := os.UserHomeDir()
		st := config.ProbeAgyHost(home, cfg.AgyBinary)
		return toolJSON(map[string]any{
			"live":                     live,
			"hostStatus":               st,
			"hostOrchestratorDefaults": config.ProbeAgyOrchestratorDefaults(home),
			"system1Backend":           cfg.System1BackendLabel(),
			"system2Backend":           cfg.System2BackendLabel(),
			"models":                   models,
		})

	case "ao_list_playbooks":
		repo := strArg(args, "repo_path")
		_, list, err := playbook.LoadCatalog(cfg.PlaybooksDir, repo)
		if err != nil {
			return toolErr("load playbooks: %v", err)
		}
		return toolJSON(map[string]any{"playbooks": list})

	case "ao_get_playbook":
		id := strArg(args, "id")
		repo := strArg(args, "repo_path")
		byID, _, err := playbook.LoadCatalog(cfg.PlaybooksDir, repo)
		if err != nil {
			return toolErr("load playbooks: %v", err)
		}
		pb, ok := byID[id]
		if !ok {
			return toolErr("playbook %q not found", id)
		}
		return toolJSON(pb)

	case "ao_list_archetypes":
		archs, err := playbook.LoadArchetypes()
		if err != nil {
			return toolErr("load archetypes: %v", err)
		}
		return toolJSON(map[string]any{"archetypes": archs})

	case "ao_list_skills":
		coreSkills, _ := catalog.ListSkills()
		hostSkills := scanSkillsDir(filepath.Join(os.Getenv("HOME"), ".gemini", "config", "skills"), "host")
		projSkills := []string{}
		if repo := strArg(args, "repo_path"); repo != "" {
			projSkills = scanSkillsDir(filepath.Join(repo, ".agents", "skills"), "project")
		}
		globalSkills := scanSkillsDir(cfg.SkillsDir, "global")
		return toolJSON(map[string]any{
			"embedded": coreSkills,
			"global":   globalSkills,
			"host":     hostSkills,
			"project":  projSkills,
		})

	case "ao_inspect_project":
		repo := strArg(args, "repo_path")
		return toolJSON(inspectProjectRepo(repo))

	case "ao_setup_project":
		return s.handleSetupProject(args, cfg)

	case "ao_upsert_playbook":
		rawYAML := strArg(args, "yaml")
		repo := strArg(args, "repo_path")
		pb, err := playbook.ParseAndValidate([]byte(rawYAML))
		if err != nil {
			return toolErr("invalid playbook: %v", err)
		}
		dst := playbook.PlaybookPathForSave(cfg.PlaybooksDir, repo, pb.ID)
		if err := playbook.SaveFile(dst, pb); err != nil {
			return toolErr("save playbook: %v", err)
		}
		reloaded := s.triggerReload()
		return toolJSON(map[string]any{"savedPath": dst, "id": pb.ID, "reloaded": reloaded})

	case "ao_delete_playbook":
		id := strArg(args, "id")
		target := filepath.Join(cfg.PlaybooksDir, id+".yaml")
		if err := os.Remove(target); err != nil {
			return toolErr("delete playbook %s: %v", target, err)
		}
		return toolJSON(map[string]any{"deleted": id, "reloaded": s.triggerReload()})

	case "ao_upsert_skill":
		slug := strArg(args, "slug")
		content := strArg(args, "content_md")
		repo := strArg(args, "repo_path")
		base := cfg.SkillsDir
		if repo != "" {
			base = filepath.Join(repo, ".agents", "skills")
		}
		dst := filepath.Join(base, slug, "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return toolErr("mkdir skill: %v", err)
		}
		if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
			return toolErr("write skill: %v", err)
		}
		return toolJSON(map[string]any{"slug": slug, "path": dst})

	case "ao_import_host_skill":
		slug := strArg(args, "slug")
		home, _ := os.UserHomeDir()
		src := filepath.Join(home, ".gemini", "config", "skills", slug, "SKILL.md")
		raw, err := os.ReadFile(src)
		if err != nil {
			return toolErr("read host skill %s: %v", src, err)
		}
		base := cfg.SkillsDir
		if repo := strArg(args, "repo_path"); repo != "" {
			base = filepath.Join(repo, ".agents", "skills")
		}
		dst := filepath.Join(base, slug, "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return toolErr("mkdir skill: %v", err)
		}
		if err := os.WriteFile(dst, raw, 0o644); err != nil {
			return toolErr("write skill: %v", err)
		}
		return toolJSON(map[string]any{"imported": slug, "dst": dst})

	case "ao_import_workmesh":
		rawYAML := strArg(args, "yaml")
		pb, notes, err := playbook.ImportWorkmeshPlaybook([]byte(rawYAML))
		if err != nil {
			return toolErr("import workmesh playbook: %v", err)
		}
		outYAML, _ := yaml.Marshal(&pb)
		var savedPath string
		if repo := strArg(args, "repo_path"); repo != "" {
			savedPath = filepath.Join(repo, ".ao", "playbook.yaml")
			if err := playbook.SaveFile(savedPath, pb); err != nil {
				return toolErr("save imported playbook: %v", err)
			}
			_ = s.triggerReload()
		} else if saveGlob, _ := args["save_global"].(bool); saveGlob {
			savedPath = filepath.Join(cfg.PlaybooksDir, pb.ID+".yaml")
			if err := playbook.SaveFile(savedPath, pb); err != nil {
				return toolErr("save global imported playbook: %v", err)
			}
			_ = s.triggerReload()
		}
		return toolJSON(map[string]any{
			"playbook":  pb,
			"yaml":      string(outYAML),
			"notes":     notes,
			"savedPath": savedPath,
		})

	case "ao_create_room":
		if s.opts.Store == nil {
			return toolErr("store unavailable")
		}
		var ctxMeta map[string]any
		if vars, ok := args["vars"].(map[string]any); ok && len(vars) > 0 {
			ctxMeta = map[string]any{"vars": vars}
		}
		rm := domain.Room{
			PlaybookID:    strArg(args, "playbook_id"),
			Title:         strArg(args, "title"),
			Status:        domain.RoomIntake,
			WorkspaceMode: firstNonEmpty(strArg(args, "workspace_mode"), domain.WorkspaceProjectDir),
			RepoPath:      strArg(args, "repo_path"),
			ContextMeta:   ctxMeta,
		}
		if err := s.opts.Store.CreateRoom(ctx, &rm); err != nil {
			return toolErr("create room: %v", err)
		}
		return toolJSON(map[string]any{
			"room": rm,
			"url":  fmt.Sprintf("http://127.0.0.1:%d/?room=%s", cfg.Port, rm.ID),
		})

	case "ao_attach_session":
		if s.opts.Engine == nil {
			return toolErr("engine unavailable")
		}
		rm, run, err := s.opts.Engine.AttachExternalSession(ctx, strArg(args, "room_id"), strArg(args, "playbook_id"), strArg(args, "repo_path"), strArg(args, "title"), strArg(args, "conversation_id"))
		if err != nil {
			return toolErr("attach session: %v", err)
		}
		return toolJSON(map[string]any{
			"room": rm,
			"run":  run,
			"url":  fmt.Sprintf("http://127.0.0.1:%d/?room=%s", cfg.Port, rm.ID),
		})

	case "ao_start_run":
		if s.opts.Engine == nil {
			return toolErr("engine unavailable")
		}
		run, err := s.opts.Engine.StartRun(ctx, strArg(args, "room_id"), domain.TriggerInitialDAG, strArg(args, "prompt"))
		if err != nil {
			return toolErr("start run: %v", err)
		}
		return toolJSON(map[string]any{
			"run": run,
			"url": fmt.Sprintf("http://127.0.0.1:%d/?room=%s", cfg.Port, run.RoomID),
		})

	case "ao_steer_run":
		if s.opts.Engine == nil {
			return toolErr("engine unavailable")
		}
		live, err := s.opts.Engine.SteerRoom(ctx, strArg(args, "room_id"), strArg(args, "note"))
		if err != nil {
			return toolErr("steer run: %v", err)
		}
		return toolJSON(map[string]any{"deliveredLiveStdin": live, "queuedForPoll": true})

	case "ao_get_room":
		detail, err := s.opts.Store.GetRoomDetail(ctx, strArg(args, "room_id"))
		if err != nil {
			return toolErr("get room: %v", err)
		}
		return toolJSON(detail)

	case "ao_list_rooms":
		rooms, err := s.opts.Store.ListRooms(ctx, "", "", "")
		if err != nil {
			return toolErr("list rooms: %v", err)
		}
		return toolJSON(map[string]any{"rooms": rooms})

	case "ao_analyze_run":
		roomID := strArg(args, "room_id")
		runID := strArg(args, "run_id")
		var run domain.Run
		var err error
		if runID != "" {
			run, err = s.opts.Store.GetRun(ctx, runID)
		} else {
			run, err = s.opts.Store.GetLatestRunByRoom(ctx, roomID)
		}
		if err != nil {
			return toolErr("get run: %v", err)
		}
		rm, _ := s.opts.Store.GetRoom(ctx, roomID)
		spans, _ := s.opts.Store.ListTraceSpansByRun(ctx, run.ID)
		return toolJSON(telemetry.AnalyzeRunTrace(run, rm.PlaybookID, spans))

	case "ao_analyze_playbook":
		pbID := strArg(args, "playbook_id")
		if pbID == "" {
			return toolErr("playbook_id is required")
		}
		limit := intArg(args, "limit", 30)
		rep, err := telemetry.BuildPlaybookEfficiencyReport(ctx, s.opts.Store, pbID, limit)
		if err != nil {
			return toolErr("analyze playbook: %v", err)
		}
		return toolJSON(rep)

	case "ao_get_run_trace":
		roomID := strArg(args, "room_id")
		runID := strArg(args, "run_id")
		if runID == "" {
			if lr, err := s.opts.Store.GetLatestRunByRoom(ctx, roomID); err == nil {
				runID = lr.ID
			}
		}
		spans, err := s.opts.Store.ListTraceSpansByRun(ctx, runID)
		if err != nil {
			return toolErr("list spans: %v", err)
		}
		return toolJSON(map[string]any{"runId": runID, "spans": spans})
	}
	return toolErr("unknown tool %s", name)
}

func (s *Server) handleSetupProject(args map[string]any, cfg *config.Config) toolCallResult {
	repo := strArg(args, "repo_path")
	rawYAML := strArg(args, "playbook_yaml")
	if repo == "" || rawYAML == "" {
		return toolErr("repo_path and playbook_yaml required")
	}
	pb, err := playbook.ParseAndValidate([]byte(rawYAML))
	if err != nil {
		return toolErr("invalid playbook: %v", err)
	}
	archs, _ := playbook.LoadArchetypes()

	// Write <repo>/.ao/playbook.yaml
	pbPath := filepath.Join(repo, ".ao", "playbook.yaml")
	if err := playbook.SaveFile(pbPath, pb); err != nil {
		return toolErr("write %s: %v", pbPath, err)
	}

	// Write static project roles into <repo>/.agents/agents/<role>/agent.md
	var wroteAgents []string
	var wroteSkills []string
	for roleID, role := range pb.Roles {
		resolved := playbook.ResolveRole(roleID, role, archs, repo)
		agentPath := filepath.Join(repo, ".agents", "agents", roleID, "agent.md")
		if err := os.MkdirAll(filepath.Dir(agentPath), 0o755); err != nil {
			return toolErr("mkdir agent %s: %v", roleID, err)
		}
		if err := os.WriteFile(agentPath, []byte(agy.RenderAgentMarkdown(roleID, resolved)), 0o644); err != nil {
			return toolErr("write agent %s: %v", roleID, err)
		}
		wroteAgents = append(wroteAgents, agentPath)
	}

	// Write optional project-specific skills passed by ao-builder
	if customSkills, ok := args["custom_skills"].(map[string]any); ok {
		for slug, rawContent := range customSkills {
			if txt, ok := rawContent.(string); ok && strings.TrimSpace(txt) != "" {
				skPath := filepath.Join(repo, ".agents", "skills", strings.TrimSpace(slug), "SKILL.md")
				if err := os.MkdirAll(filepath.Dir(skPath), 0o755); err != nil {
					return toolErr("mkdir skill %s: %v", slug, err)
				}
				if err := os.WriteFile(skPath, []byte(txt), 0o644); err != nil {
					return toolErr("write skill %s: %v", slug, err)
				}
				wroteSkills = append(wroteSkills, skPath)
			}
		}
	}

	// Ensure git excludes dynamic runtime paths without hiding static .agents/ or .ao/playbook.yaml
	excludeUpdated := false
	if err := agy.EnsureGitInfoExclude(repo, agy.DefaultRuntimeExcludePatterns()...); err == nil {
		excludeUpdated = true
	}

	reloaded := s.triggerReload()
	return toolJSON(map[string]any{
		"valid":          true,
		"playbookPath":   pbPath,
		"agentsWritten":  wroteAgents,
		"skillsWritten":  wroteSkills,
		"gitExcluded":    excludeUpdated,
		"reloaded":       reloaded,
		"uiUrl":          fmt.Sprintf("http://127.0.0.1:%d", cfg.Port),
	})
}

func inspectProjectRepo(repo string) map[string]any {
	out := map[string]any{"repoPath": repo, "exists": false}
	if repo == "" {
		return out
	}
	info, err := os.Stat(repo)
	if err != nil || !info.IsDir() {
		return out
	}
	out["exists"] = true

	var topDirs []string
	var detectedStacks []string
	var suggestedVerify []string
	entries, _ := os.ReadDir(repo)
	fileSet := map[string]bool{}
	for _, e := range entries {
		fileSet[e.Name()] = true
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			topDirs = append(topDirs, e.Name())
		}
	}
	if fileSet["go.mod"] {
		detectedStacks = append(detectedStacks, "go")
		suggestedVerify = append(suggestedVerify, "go test ./...")
	}
	if fileSet["package.json"] {
		detectedStacks = append(detectedStacks, "node/typescript")
		suggestedVerify = append(suggestedVerify, "bun run build")
	}
	if fileSet["Cargo.toml"] {
		detectedStacks = append(detectedStacks, "rust")
		suggestedVerify = append(suggestedVerify, "cargo test")
	}
	if fileSet["pyproject.toml"] || fileSet["requirements.txt"] {
		detectedStacks = append(detectedStacks, "python")
		suggestedVerify = append(suggestedVerify, "pytest")
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sln") || strings.HasSuffix(e.Name(), ".csproj") {
			detectedStacks = append(detectedStacks, "dotnet")
			suggestedVerify = append(suggestedVerify, "dotnet test --nologo")
			break
		}
	}
	_, hasPlaybook := os.Stat(filepath.Join(repo, ".ao", "playbook.yaml"))
	_, hasGit := os.Stat(filepath.Join(repo, ".git"))

	out["isGitRepo"] = hasGit == nil
	out["hasAoPlaybook"] = hasPlaybook == nil
	out["topDirs"] = topDirs
	out["detectedStacks"] = detectedStacks
	out["suggestedVerify"] = suggestedVerify
	out["existingAgents"] = scanDirNames(filepath.Join(repo, ".agents", "agents"))
	out["existingSkills"] = scanDirNames(filepath.Join(repo, ".agents", "skills"))
	return out
}

func scanSkillsDir(dir, source string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "SKILL.md")); err == nil {
			out = append(out, source+":"+e.Name())
		}
	}
	return out
}

func scanDirNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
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
				"content": map[string]any{"type": "text", "text": "Inspect " + firstNonEmpty(repo, ".") + " via `ao_inspect_project` and walk me through setting up `ao` playbooks, scoped agents, and 4-layer guardrails."},
			}},
		}, nil
	}
	return nil, fmt.Errorf("unknown prompt %q", name)
}
