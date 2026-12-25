package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"agy-orchestrator/internal/agy"
	"agy-orchestrator/internal/catalog"
	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/gate"
	"agy-orchestrator/internal/hook"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/runtime"
	"agy-orchestrator/internal/telemetry"
)

func asMap(v any) map[string]any {
	if v == nil {
		return map[string]any{}
	}
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func mapStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if raw, ok := m[k]; ok && raw != nil {
			if s, ok := raw.(string); ok {
				if tr := strings.TrimSpace(s); tr != "" {
					return tr
				}
			}
		}
	}
	return ""
}

func mapBool(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		if raw, ok := m[k]; ok && raw != nil {
			if b, ok := raw.(bool); ok {
				return b
			}
		}
	}
	return false
}

func mapInt(m map[string]any, def int, keys ...string) int {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case int:
			return v
		case int64:
			return int(v)
		case int32:
			return int(v)
		case float64:
			return int(v)
		case float32:
			return int(v)
		}
	}
	return def
}

func mapStrSlice(m map[string]any, keys ...string) []string {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || raw == nil {
			continue
		}
		switch arr := raw.(type) {
		case []string:
			var out []string
			for _, x := range arr {
				if tr := strings.TrimSpace(x); tr != "" {
					out = append(out, tr)
				}
			}
			return out
		case []any:
			var out []string
			for _, item := range arr {
				if s, ok := item.(string); ok {
					if tr := strings.TrimSpace(s); tr != "" {
						out = append(out, tr)
					}
				}
			}
			return out
		}
	}
	return nil
}

func extractSkillDescription(content string) string {
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, "---") {
		return ""
	}
	rest := strings.TrimPrefix(trimmed, "---")
	if idx := strings.Index(rest, "\n---"); idx >= 0 {
		rest = rest[:idx]
	}
	for _, line := range strings.Split(rest, "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "description:") {
			val := strings.TrimSpace(strings.TrimPrefix(l, "description:"))
			return strings.Trim(val, `"'`)
		}
	}
	return ""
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
	projPlaybooks, _ := playbook.LoadProjectPlaybooks(repo)
	var projPlaybookIDs []string
	for id := range projPlaybooks {
		projPlaybookIDs = append(projPlaybookIDs, id)
	}
	sort.Strings(projPlaybookIDs)
	_, hasGit := os.Stat(filepath.Join(repo, ".git"))

	out["isGitRepo"] = hasGit == nil
	out["hasAoPlaybook"] = len(projPlaybookIDs) > 0
	out["projectPlaybooks"] = projPlaybookIDs
	out["topDirs"] = topDirs
	out["detectedStacks"] = detectedStacks
	out["suggestedVerify"] = suggestedVerify
	out["existingAgents"] = scanDirNames(filepath.Join(repo, ".agents", "agents"))
	out["existingSkills"] = scanDirNames(filepath.Join(repo, ".agents", "skills"))
	out["capabilities"] = config.ProbeHostCapabilities(repo)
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

func (s *Server) sdkListModels(ctx context.Context, cfg *config.Config) map[string]any {
	models, live := config.DiscoverAgyModels(ctx, cfg.AgyBinary)
	home, _ := os.UserHomeDir()
	st := config.ProbeAgyHost(home, cfg.AgyBinary)
	return map[string]any{
		"live":                     live,
		"hostStatus":               st,
		"hostOrchestratorDefaults": config.ProbeAgyOrchestratorDefaults(home),
		"system1Backend":           cfg.System1BackendLabel(),
		"system2Backend":           cfg.System2BackendLabel(),
		"models":                   models,
	}
}

func (s *Server) sdkListPlaybooks(cfg *config.Config, args []any) (any, error) {
	var repo string
	var full bool
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			repo = strings.TrimSpace(str)
		} else {
			m := asMap(args[0])
			repo = mapStr(m, "repoPath", "repo_path")
			full = mapBool(m, "full")
		}
	}
	_, list, err := playbook.LoadCatalog(cfg.PlaybooksDir, repo)
	if err != nil {
		return nil, fmt.Errorf("load playbooks: %w", err)
	}
	if full {
		return list, nil
	}

	summaries := make([]map[string]any, 0, len(list))
	for _, pb := range list {
		roleKeys := make([]string, 0, len(pb.Roles))
		for k := range pb.Roles {
			roleKeys = append(roleKeys, k)
		}
		sort.Strings(roleKeys)
		rolesOut := make([]map[string]any, 0, len(roleKeys))
		for _, k := range roleKeys {
			r := pb.Roles[k]
			item := map[string]any{
				"id":        k,
				"archetype": r.Archetype,
				"model":     r.EffectiveModel(),
				"readOnly":  r.ReadOnly,
			}
			if r.Orchestrator != nil && r.Orchestrator.IsActive() {
				item["orchestrator"] = r.Orchestrator
			}
			rolesOut = append(rolesOut, item)
		}
		stagesOut := make([]map[string]any, 0, len(pb.Stages))
		for _, st := range pb.Stages {
			sItem := map[string]any{
				"id":   st.ID,
				"kind": st.Kind,
				"role": st.Role,
			}
			if st.Pod != nil && st.Pod.Mode != "" {
				sItem["mode"] = st.Pod.Mode
			}
			stagesOut = append(stagesOut, sItem)
		}
		summaries = append(summaries, map[string]any{
			"id":            pb.ID,
			"name":          pb.Name,
			"source":        pb.Source,
			"workspaceMode": pb.WorkspaceMode,
			"description":   pb.Description,
			"roles":         rolesOut,
			"stages":        stagesOut,
		})
	}
	return summaries, nil
}

func (s *Server) sdkGetPlaybook(cfg *config.Config, args []any) (any, error) {
	var id, repo string
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			id = strings.TrimSpace(str)
			if len(args) > 1 {
				if r, ok := args[1].(string); ok {
					repo = strings.TrimSpace(r)
				}
			}
		} else {
			m := asMap(args[0])
			id = mapStr(m, "id", "playbookId", "playbook_id")
			repo = mapStr(m, "repoPath", "repo_path")
		}
	}
	if id == "" {
		return nil, fmt.Errorf("playbook id is required")
	}
	byID, _, err := playbook.LoadCatalog(cfg.PlaybooksDir, repo)
	if err != nil {
		return nil, fmt.Errorf("load playbooks: %w", err)
	}
	pb, ok := byID[id]
	if !ok {
		return nil, fmt.Errorf("playbook %q not found", id)
	}
	return pb, nil
}

func (s *Server) sdkListArchetypes(args []any) (any, error) {
	archs, err := playbook.LoadArchetypes()
	if err != nil {
		return nil, fmt.Errorf("load archetypes: %w", err)
	}
	if len(args) > 0 && mapBool(asMap(args[0]), "full") {
		return archs, nil
	}
	out := make([]map[string]any, 0, len(archs))
	for _, a := range archs {
		item := map[string]any{
			"name":        a.ID,
			"description": a.Description,
			"model":       a.Model,
			"readOnly":    a.CommandExecutionPolicy == "sandbox",
			"skills":      a.Skills,
		}
		if a.Orchestrator != nil && a.Orchestrator.IsActive() {
			item["orchestrator"] = a.Orchestrator
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Server) sdkListSkills(cfg *config.Config, args []any) (any, error) {
	var repo string
	var full bool
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			repo = strings.TrimSpace(str)
		} else {
			m := asMap(args[0])
			repo = mapStr(m, "repoPath", "repo_path")
			full = mapBool(m, "full")
		}
	}
	coreSkills, err := catalog.ListSkills()
	if err != nil {
		return nil, err
	}
	home, _ := os.UserHomeDir()
	hostSkills := scanSkillsDir(filepath.Join(home, ".gemini", "config", "skills"), "host")
	projSkills := []string{}
	if repo != "" {
		projSkills = scanSkillsDir(filepath.Join(repo, ".agents", "skills"), "project")
	}
	globalSkills := scanSkillsDir(cfg.SkillsDir, "global")

	if full {
		return map[string]any{
			"embedded": coreSkills,
			"global":   globalSkills,
			"host":     hostSkills,
			"project":  projSkills,
		}, nil
	}

	embeddedSlim := make([]map[string]any, 0, len(coreSkills))
	for _, sk := range coreSkills {
		embeddedSlim = append(embeddedSlim, map[string]any{
			"name":        sk.Name,
			"category":    sk.Category,
			"description": extractSkillDescription(sk.Content),
		})
	}
	return map[string]any{
		"embedded": embeddedSlim,
		"global":   globalSkills,
		"host":     hostSkills,
		"project":  projSkills,
	}, nil
}

func (s *Server) sdkGetSkill(cfg *config.Config, args []any) (any, error) {
	var slug, repo string
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			slug = strings.TrimSpace(str)
			if len(args) > 1 {
				if r, ok := args[1].(string); ok {
					repo = strings.TrimSpace(r)
				}
			}
		} else {
			m := asMap(args[0])
			slug = mapStr(m, "slug", "name")
			repo = mapStr(m, "repoPath", "repo_path")
		}
	}
	if slug == "" {
		return nil, fmt.Errorf("skill slug is required")
	}
	candidates := []struct{ source, path string }{}
	if repo != "" {
		candidates = append(candidates, struct{ source, path string }{"project", filepath.Join(repo, ".agents", "skills", slug, "SKILL.md")})
	}
	if cfg.SkillsDir != "" {
		candidates = append(candidates,
			struct{ source, path string }{"global", filepath.Join(cfg.SkillsDir, slug, "SKILL.md")},
			struct{ source, path string }{"global", filepath.Join(cfg.SkillsDir, "core", slug, "SKILL.md")},
			struct{ source, path string }{"global", filepath.Join(cfg.SkillsDir, "meta", slug, "SKILL.md")},
		)
	}
	for _, cand := range candidates {
		if raw, err := os.ReadFile(cand.path); err == nil {
			return map[string]any{"slug": slug, "source": cand.source, "path": cand.path, "content": string(raw)}, nil
		}
	}
	for _, cat := range []string{"core", "meta"} {
		rel := "skills/" + cat + "/" + slug + "/SKILL.md"
		if txt, err := catalog.ReadText(rel); err == nil {
			return map[string]any{"slug": slug, "source": "embedded:" + cat, "path": rel, "content": txt}, nil
		}
	}
	home, _ := os.UserHomeDir()
	hostPath := filepath.Join(home, ".gemini", "config", "skills", slug, "SKILL.md")
	if raw, err := os.ReadFile(hostPath); err == nil {
		return map[string]any{"slug": slug, "source": "host", "path": hostPath, "content": string(raw)}, nil
	}
	return nil, fmt.Errorf("skill %q not found", slug)
}

func (s *Server) sdkListRooms(ctx context.Context, args []any) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	status := mapStr(m, "status")
	playbookID := mapStr(m, "playbookId", "playbook_id")
	parentRoomID := mapStr(m, "parentRoomId", "parent_room_id")
	limit := clampInt(mapInt(m, 20, "limit"), 1, 100)

	rooms, err := s.opts.Store.ListRooms(ctx, status, playbookID, parentRoomID)
	if err != nil {
		return nil, fmt.Errorf("list rooms: %w", err)
	}
	total := len(rooms)
	if len(rooms) > limit {
		rooms = rooms[:limit]
	}
	out := make([]map[string]any, 0, len(rooms))
	for _, r := range rooms {
		out = append(out, map[string]any{
			"id":            r.ID,
			"playbookId":    r.PlaybookID,
			"title":         r.Title,
			"status":        r.Status,
			"workspaceMode": r.WorkspaceMode,
			"repoPath":      r.RepoPath,
			"updatedAt":     r.UpdatedAt,
		})
	}
	return map[string]any{"total": total, "limit": limit, "rooms": out}, nil
}

func (s *Server) sdkGetRoom(ctx context.Context, args []any, boundRoomID string) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var roomID string
	var includes []string
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			roomID = strings.TrimSpace(str)
			if len(args) > 1 {
				includes = mapStrSlice(asMap(args[1]), "include")
			}
		} else {
			m := asMap(args[0])
			roomID = mapStr(m, "roomId", "room_id")
			includes = mapStrSlice(m, "include")
		}
	}
	if roomID == "" {
		roomID = boundRoomID
	}
	if roomID == "" {
		return nil, fmt.Errorf("roomId is required")
	}

	detail, err := s.opts.Store.GetRoomDetail(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("get room %s: %w", roomID, err)
	}

	artifactsMeta := make([]map[string]any, 0, len(detail.Artifacts))
	for _, a := range detail.Artifacts {
		artifactsMeta = append(artifactsMeta, map[string]any{
			"id":              a.ID,
			"key":             a.ArtifactKey,
			"version":         a.Version,
			"title":           a.Title,
			"format":          a.Format,
			"bytes":           len(a.ContentMD),
			"producedByActor": a.ProducedByActor,
			"createdAt":       a.CreatedAt,
		})
	}

	openFindings := []map[string]any{}
	for _, f := range detail.DebateFindings {
		if f.Status == domain.FindingOpen || f.Status == domain.FindingNeedsHITL {
			openFindings = append(openFindings, map[string]any{
				"id":              f.ID,
				"artifactKey":     f.ArtifactKey,
				"artifactVersion": f.ArtifactVersion,
				"severity":        f.Severity,
				"status":          f.Status,
				"title":           f.Title,
				"targetRole":      f.TargetRole,
				"raisedByRole":    f.RaisedByRole,
			})
		}
	}

	pendingHitl := []map[string]any{}
	for _, h := range detail.HitlCheckpoints {
		if h.Status == domain.HITLWaiting {
			pendingHitl = append(pendingHitl, map[string]any{
				"id":          h.ID,
				"title":       h.Title,
				"stageExecId": h.StageExecID,
				"createdAt":   h.CreatedAt,
			})
		}
	}

	var latestRun any
	if n := len(detail.Runs); n > 0 {
		lr := detail.Runs[n-1]
		latestRun = map[string]any{
			"id":             lr.ID,
			"status":         lr.Status,
			"triggerKind":    lr.TriggerKind,
			"currentStageId": lr.CurrentStageID,
			"startedAt":      lr.StartedAt,
			"finishedAt":     lr.FinishedAt,
		}
	}

	var latestGuardrail any
	if n := len(detail.GuardrailReports); n > 0 {
		lg := detail.GuardrailReports[n-1]
		latestGuardrail = map[string]any{
			"id":               lg.ID,
			"stageId":          lg.StageID,
			"roleId":           lg.RoleID,
			"passed":           lg.Passed,
			"scopePassed":      lg.ScopePassed,
			"permissionPassed": lg.PermissionPassed,
			"budgetPassed":     lg.BudgetPassed,
			"verifyPassed":     lg.VerifyPassed,
			"violatingPaths":   lg.ViolatingPaths,
			"summary":          lg.Summary,
			"createdAt":        lg.CreatedAt,
		}
	}

	var sharedSummary any
	if detail.SharedContext != nil {
		sharedSummary = map[string]any{
			"version":   detail.SharedContext.Version,
			"updatedBy": detail.SharedContext.UpdatedBy,
			"summary":   detail.SharedContext.Summary,
			"createdAt": detail.SharedContext.CreatedAt,
		}
	}

	res := map[string]any{
		"room":            detail.Room,
		"latestRun":       latestRun,
		"artifactsMeta":   artifactsMeta,
		"openFindings":    openFindings,
		"pendingHitl":     pendingHitl,
		"latestGuardrail": latestGuardrail,
		"sharedContext":   sharedSummary,
		"counts": map[string]int{
			"runs":       len(detail.Runs),
			"executions": len(detail.Executions),
			"attempts":   len(detail.Attempts),
			"tickets":    len(detail.PodTickets),
			"guardrails": len(detail.GuardrailReports),
			"hitl":       len(detail.HitlCheckpoints),
			"messages":   len(detail.Messages),
			"artifacts":  len(detail.Artifacts),
			"findings":   len(detail.DebateFindings),
		},
	}

	incSet := map[string]bool{}
	for _, s := range includes {
		incSet[strings.ToLower(strings.TrimSpace(s))] = true
	}
	incAll := incSet["all"]
	if incAll || incSet["artifacts"] {
		res["artifacts"] = detail.Artifacts
	}
	if incAll || incSet["messages"] {
		res["messages"] = detail.Messages
	}
	if incAll || incSet["findings"] {
		res["findings"] = detail.DebateFindings
	}
	if incAll || incSet["tickets"] {
		res["tickets"] = detail.PodTickets
	}
	if incAll || incSet["guardrails"] {
		res["guardrails"] = detail.GuardrailReports
	}
	if incAll || incSet["hitl"] {
		res["hitl"] = detail.HitlCheckpoints
	}
	if incAll || incSet["runs"] {
		res["runs"] = detail.Runs
	}
	if (incAll || incSet["sharedcontext"]) && detail.SharedContext != nil {
		res["sharedContext"] = detail.SharedContext
	}
	return res, nil
}

func (s *Server) sdkGetArtifact(ctx context.Context, args []any, boundRoomID string) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var roomID, key string
	var ver int
	switch len(args) {
	case 0:
		return nil, fmt.Errorf("artifact key is required")
	case 1:
		if s0, ok := args[0].(string); ok {
			key = strings.TrimSpace(s0)
		} else {
			m := asMap(args[0])
			roomID = mapStr(m, "roomId", "room_id")
			key = mapStr(m, "key", "artifactKey", "artifact_key")
			ver = mapInt(m, 0, "version")
		}
	default:
		if s0, ok := args[0].(string); ok {
			if s1, ok2 := args[1].(string); ok2 && strings.TrimSpace(s1) != "" {
				roomID = strings.TrimSpace(s0)
				key = strings.TrimSpace(s1)
				if len(args) > 2 {
					ver = mapInt(map[string]any{"v": args[2]}, 0, "v")
				}
			} else {
				key = strings.TrimSpace(s0)
			}
		} else {
			m := asMap(args[0])
			roomID = mapStr(m, "roomId", "room_id")
			key = mapStr(m, "key", "artifactKey", "artifact_key")
			ver = mapInt(m, 0, "version")
		}
	}
	if roomID == "" {
		roomID = boundRoomID
	}
	if roomID == "" || key == "" {
		return nil, fmt.Errorf("roomId and artifact key are required")
	}
	if ver > 0 {
		return s.opts.Store.GetArtifactVersion(ctx, roomID, key, ver)
	}
	return s.opts.Store.GetLatestArtifact(ctx, roomID, key)
}

func (s *Server) sdkListFindings(ctx context.Context, args []any, boundRoomID string) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			m = map[string]any{"roomId": str}
		} else {
			m = asMap(args[0])
		}
	}
	roomID := firstNonEmpty(mapStr(m, "roomId", "room_id"), boundRoomID)
	if roomID == "" {
		return nil, fmt.Errorf("roomId is required")
	}
	statusFilter := strings.ToUpper(mapStr(m, "status"))
	sevFilter := strings.ToUpper(mapStr(m, "severity"))
	full := mapBool(m, "full")

	findings, err := s.opts.Store.ListFindings(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("list findings: %w", err)
	}
	out := make([]map[string]any, 0, len(findings))
	for _, f := range findings {
		if statusFilter != "" && strings.ToUpper(f.Status) != statusFilter {
			continue
		}
		if sevFilter != "" && strings.ToUpper(f.Severity) != sevFilter {
			continue
		}
		item := map[string]any{
			"id":              f.ID,
			"roomId":          f.RoomID,
			"runId":           f.RunID,
			"artifactKey":     f.ArtifactKey,
			"artifactVersion": f.ArtifactVersion,
			"raisedByRole":    f.RaisedByRole,
			"targetRole":      f.TargetRole,
			"severity":        f.Severity,
			"title":           f.Title,
			"status":          f.Status,
			"createdAt":       f.CreatedAt,
		}
		if full {
			item["critiqueMd"] = f.CritiqueMD
			item["resolutionNote"] = f.ResolutionNote
			item["optionALabel"] = f.OptionALabel
			item["optionBLabel"] = f.OptionBLabel
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Server) sdkListMessages(ctx context.Context, args []any, boundRoomID string) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			m = map[string]any{"roomId": str}
		} else {
			m = asMap(args[0])
		}
	}
	roomID := firstNonEmpty(mapStr(m, "roomId", "room_id"), boundRoomID)
	if roomID == "" {
		return nil, fmt.Errorf("roomId is required")
	}
	kindFilter := strings.ToLower(mapStr(m, "kind", "messageKind", "message_kind"))
	limit := clampInt(mapInt(m, 20, "limit"), 1, 200)
	full := mapBool(m, "full")

	msgs, err := s.opts.Store.ListMessages(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	filtered := make([]domain.RoomMessage, 0, len(msgs))
	for _, msg := range msgs {
		if kindFilter != "" && strings.ToLower(msg.MessageKind) != kindFilter {
			continue
		}
		filtered = append(filtered, msg)
	}
	if len(filtered) > limit {
		filtered = filtered[len(filtered)-limit:]
	}
	if !full {
		for i := range filtered {
			if len(filtered[i].SummaryMD) > 500 {
				filtered[i].SummaryMD = filtered[i].SummaryMD[:500] + "... [truncated]"
			}
		}
	}
	return filtered, nil
}

func (s *Server) sdkGetSharedContext(ctx context.Context, args []any, boundRoomID string) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var roomID string
	var neutral bool
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			roomID = strings.TrimSpace(str)
			if len(args) > 1 {
				neutral = mapBool(asMap(args[1]), "neutral")
			}
		} else {
			m := asMap(args[0])
			roomID = mapStr(m, "roomId", "room_id")
			neutral = mapBool(m, "neutral")
		}
	}
	roomID = firstNonEmpty(roomID, boundRoomID)
	if roomID == "" {
		return nil, fmt.Errorf("roomId is required")
	}
	sc, err := s.opts.Store.GetLatestSharedContext(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("get shared context: %w", err)
	}
	if sc == nil {
		return map[string]any{"roomId": roomID, "version": 0, "renderedMd": "", "neutralMd": ""}, nil
	}
	if neutral {
		return map[string]any{"roomId": roomID, "version": sc.Version, "neutralMd": sc.NeutralMD}, nil
	}
	return map[string]any{
		"roomId":     sc.RoomID,
		"version":    sc.Version,
		"updatedBy":  sc.UpdatedBy,
		"summary":    sc.Summary,
		"renderedMd": sc.RenderedMD,
		"data":       sc.Data,
		"createdAt":  sc.CreatedAt,
	}, nil
}

func (s *Server) sdkListEvidence(ctx context.Context, args []any, boundRoomID string) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	roomID := boundRoomID
	if len(args) > 0 {
		if str, ok := args[0].(string); ok && strings.TrimSpace(str) != "" {
			roomID = strings.TrimSpace(str)
		} else if r := mapStr(asMap(args[0]), "roomId", "room_id"); r != "" {
			roomID = r
		}
	}
	if roomID == "" {
		return nil, fmt.Errorf("roomId is required")
	}
	items, err := s.opts.Store.ListEvidence(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("list evidence: %w", err)
	}
	return map[string]any{"evidence": items}, nil
}

func (s *Server) sdkReadEvidence(ctx context.Context, args []any, boundRoomID string) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var roomID, key string
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			key = strings.TrimSpace(str)
			if len(args) > 1 {
				if r, ok2 := args[1].(string); ok2 {
					roomID = strings.TrimSpace(r)
				}
			}
		} else {
			m := asMap(args[0])
			key = mapStr(m, "evKey", "ev_key", "key")
			roomID = mapStr(m, "roomId", "room_id")
		}
	}
	roomID = firstNonEmpty(roomID, boundRoomID)
	if roomID == "" || key == "" {
		return nil, fmt.Errorf("roomId and evKey are required")
	}
	items, err := s.opts.Store.ListEvidence(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("read evidence: %w", err)
	}
	for _, it := range items {
		if it.EvKey == key {
			return it, nil
		}
	}
	return nil, fmt.Errorf("evidence key %q not found", key)
}

func (s *Server) sdkPollSteer(args []any, boundRoomID string) (any, error) {
	if s.opts.Engine == nil {
		return nil, fmt.Errorf("engine unavailable")
	}
	roomID := boundRoomID
	if len(args) > 0 {
		if str, ok := args[0].(string); ok && strings.TrimSpace(str) != "" {
			roomID = strings.TrimSpace(str)
		} else if r := mapStr(asMap(args[0]), "roomId", "room_id"); r != "" {
			roomID = r
		}
	}
	if roomID == "" {
		return nil, fmt.Errorf("roomId is required")
	}
	notes := s.opts.Engine.PollSteer(roomID)
	return map[string]any{"roomId": roomID, "steers": notes, "count": len(notes)}, nil
}

func (s *Server) sdkAnalyzeRun(ctx context.Context, args []any, boundRoomID, boundRunID string) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			m = map[string]any{"roomId": str}
		} else {
			m = asMap(args[0])
		}
	}
	roomID := firstNonEmpty(mapStr(m, "roomId", "room_id"), boundRoomID)
	runID := firstNonEmpty(mapStr(m, "runId", "run_id"), boundRunID)
	if roomID == "" && runID == "" {
		return nil, fmt.Errorf("roomId or runId is required")
	}
	var run domain.Run
	var err error
	if runID != "" {
		run, err = s.opts.Store.GetRun(ctx, runID)
	} else {
		run, err = s.opts.Store.GetLatestRunByRoom(ctx, roomID)
	}
	if err != nil {
		return nil, fmt.Errorf("get run: %w", err)
	}
	if roomID == "" {
		roomID = run.RoomID
	}
	rm, _ := s.opts.Store.GetRoom(ctx, roomID)
	spans, _ := s.opts.Store.ListTraceSpansByRun(ctx, run.ID)
	return telemetry.AnalyzeRunTrace(run, rm.PlaybookID, spans), nil
}

func (s *Server) sdkAnalyzePlaybook(ctx context.Context, args []any) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var pbID string
	limit := 30
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			pbID = strings.TrimSpace(str)
			if len(args) > 1 {
				limit = mapInt(map[string]any{"limit": args[1]}, 30, "limit")
			}
		} else {
			m := asMap(args[0])
			pbID = mapStr(m, "playbookId", "playbook_id", "id")
			limit = mapInt(m, 30, "limit")
		}
	}
	if pbID == "" {
		return nil, fmt.Errorf("playbookId is required")
	}
	return telemetry.BuildPlaybookEfficiencyReport(ctx, s.opts.Store, pbID, limit)
}

func (s *Server) sdkGetRunTrace(ctx context.Context, args []any, boundRoomID, boundRunID string) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			m = map[string]any{"roomId": str}
		} else {
			m = asMap(args[0])
		}
	}
	roomID := firstNonEmpty(mapStr(m, "roomId", "room_id"), boundRoomID)
	runID := firstNonEmpty(mapStr(m, "runId", "run_id"), boundRunID)
	if runID == "" && roomID != "" {
		if lr, err := s.opts.Store.GetLatestRunByRoom(ctx, roomID); err == nil {
			runID = lr.ID
		}
	}
	if runID == "" {
		return nil, fmt.Errorf("runId or roomId is required")
	}
	spans, err := s.opts.Store.ListTraceSpansByRun(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("list spans: %w", err)
	}
	kindFilter := mapStr(m, "spanKind", "span_kind")
	if kindFilter != "" {
		filtered := make([]domain.TraceSpan, 0, len(spans))
		for _, sp := range spans {
			if sp.SpanKind == kindFilter {
				filtered = append(filtered, sp)
			}
		}
		spans = filtered
	}
	total := len(spans)
	limit := clampInt(mapInt(m, 200, "limit"), 1, 1000)
	if len(spans) > limit {
		spans = spans[:limit]
	}
	return map[string]any{"runId": runID, "total": total, "spans": spans}, nil
}

func resolveMutatingRoomID(explicit, bound, execScope string) (string, error) {
	if execScope == "pod" && bound != "" && explicit != "" && explicit != bound {
		return "", fmt.Errorf("pod scope pinned to room_id %q (cannot target %q)", bound, explicit)
	}
	roomID := firstNonEmpty(explicit, bound)
	if roomID == "" {
		return "", fmt.Errorf("roomId is required")
	}
	return roomID, nil
}

func (s *Server) sdkWriteArtifact(ctx context.Context, args []any, boundRoomID, boundRunID, execScope string) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	roomID, err := resolveMutatingRoomID(mapStr(m, "roomId", "room_id"), boundRoomID, execScope)
	if err != nil {
		return nil, err
	}
	key := mapStr(m, "key", "artifactKey", "artifact_key")
	content := mapStr(m, "contentMd", "content_md", "content")
	if key == "" || content == "" {
		return nil, fmt.Errorf("key (or artifactKey) and contentMd are required")
	}
	runID := firstNonEmpty(mapStr(m, "runId", "run_id"), boundRunID)
	if runID == "" {
		if lr, lerr := s.opts.Store.GetLatestRunByRoom(ctx, roomID); lerr == nil {
			runID = lr.ID
		}
	}
	actorID := "act_sys_ao"
	if roleSlug := mapStr(m, "role"); roleSlug != "" {
		if a, aerr := s.opts.Store.GetActorBySlug(ctx, roleSlug); aerr == nil {
			actorID = a.ID
		}
	}
	format := strings.ToLower(firstNonEmpty(mapStr(m, "format"), "markdown"))
	switch format {
	case "markdown", "html", "json", "text":
	default:
		return nil, fmt.Errorf("unsupported format %q (expected markdown, html, json, or text)", format)
	}
	art := &domain.Artifact{
		RoomID:          roomID,
		RunID:           runID,
		ArtifactKey:     key,
		Title:           firstNonEmpty(mapStr(m, "title"), key),
		Format:          format,
		ContentMD:       content,
		ProducedByActor: actorID,
		ChangeNote:      firstNonEmpty(mapStr(m, "changeNote", "change_note"), "MCP Code Mode write"),
	}
	if err := s.opts.Store.SaveArtifactNextVersion(ctx, art); err != nil {
		return nil, fmt.Errorf("save artifact: %w", err)
	}
	s.emitSSE(domain.SSEEvent{Type: "artifact.saved", RoomID: roomID, Payload: art})
	sum := sha256.Sum256([]byte(content))
	return map[string]any{
		"ok":      true,
		"id":      art.ID,
		"roomId":  art.RoomID,
		"runId":   art.RunID,
		"key":     art.ArtifactKey,
		"version": art.Version,
		"format":  art.Format,
		"bytes":   len(content),
		"sha256":  hex.EncodeToString(sum[:]),
	}, nil
}

func (s *Server) sdkAddFinding(ctx context.Context, args []any, boundRoomID, boundRunID, execScope string) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	roomID, err := resolveMutatingRoomID(mapStr(m, "roomId", "room_id"), boundRoomID, execScope)
	if err != nil {
		return nil, err
	}
	key := mapStr(m, "artifactKey", "artifact_key", "key")
	title := mapStr(m, "title")
	critique := mapStr(m, "critiqueMd", "critique_md", "critique")
	if key == "" || title == "" || critique == "" {
		return nil, fmt.Errorf("artifactKey, title, and critiqueMd are required")
	}
	sev := strings.ToUpper(firstNonEmpty(mapStr(m, "severity"), domain.SeverityMustFix))
	runID := firstNonEmpty(mapStr(m, "runId", "run_id"), boundRunID)
	if runID == "" {
		if lr, lerr := s.opts.Store.GetLatestRunByRoom(ctx, roomID); lerr == nil {
			runID = lr.ID
		}
	}
	f := &domain.DebateFinding{
		RoomID:          roomID,
		RunID:           runID,
		ArtifactKey:     key,
		ArtifactVersion: mapInt(m, 1, "artifactVersion", "artifact_version"),
		RaisedByRole:    firstNonEmpty(mapStr(m, "raisedByRole", "raised_by_role"), "reviewer"),
		RaisedByModel:   mapStr(m, "raisedByModel", "raised_by_model"),
		TargetRole:      firstNonEmpty(mapStr(m, "targetRole", "target_role"), "builder"),
		Severity:        sev,
		Title:           title,
		CritiqueMD:      critique,
		OptionALabel:    mapStr(m, "optionALabel", "option_a_label"),
		OptionBLabel:    mapStr(m, "optionBLabel", "option_b_label"),
		Status:          domain.FindingOpen,
	}
	if err := s.opts.Store.AddFinding(ctx, f); err != nil {
		return nil, fmt.Errorf("add finding: %w", err)
	}
	s.emitSSE(domain.SSEEvent{Type: "debate.finding_added", RoomID: roomID, Payload: f})
	return map[string]any{
		"ok":          true,
		"id":          f.ID,
		"roomId":      f.RoomID,
		"artifactKey": f.ArtifactKey,
		"severity":    f.Severity,
		"status":      f.Status,
		"title":       f.Title,
	}, nil
}

func (s *Server) sdkResolveFinding(ctx context.Context, args []any) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	fid := mapStr(m, "findingId", "finding_id", "id")
	status := strings.ToUpper(mapStr(m, "status"))
	if fid == "" || status == "" {
		return nil, fmt.Errorf("findingId and status are required")
	}
	var verPtr *int
	if v := mapInt(m, 0, "resolvedInVer", "resolved_in_ver"); v > 0 {
		verPtr = &v
	}
	note := mapStr(m, "note")
	if err := s.opts.Store.ResolveFinding(ctx, fid, status, verPtr, note); err != nil {
		return nil, fmt.Errorf("resolve finding: %w", err)
	}
	return map[string]any{"ok": true, "findingId": fid, "status": status}, nil
}

func (s *Server) sdkPostMessage(ctx context.Context, args []any, boundRoomID, boundRunID, execScope string) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	roomID, err := resolveMutatingRoomID(mapStr(m, "roomId", "room_id"), boundRoomID, execScope)
	if err != nil {
		return nil, err
	}
	summary := mapStr(m, "summaryMd", "summary_md", "summary")
	if summary == "" {
		return nil, fmt.Errorf("summaryMd is required")
	}
	actorID := "act_sys_ao"
	role := mapStr(m, "role")
	if role != "" {
		if a, aerr := s.opts.Store.GetActorBySlug(ctx, role); aerr == nil {
			actorID = a.ID
		}
	}
	msg := &domain.RoomMessage{
		RoomID:      roomID,
		RunID:       firstNonEmpty(mapStr(m, "runId", "run_id"), boundRunID),
		MessageKind: firstNonEmpty(mapStr(m, "messageKind", "message_kind"), domain.MsgKindWorkerReport),
		ActorID:     actorID,
		AuthorBadge: firstNonEmpty(mapStr(m, "badge"), role, "Agy Session"),
		SummaryMD:   summary,
		CreatedVia:  "mcp",
	}
	if err := s.opts.Store.AddMessage(ctx, msg); err != nil {
		return nil, fmt.Errorf("post message: %w", err)
	}
	s.emitSSE(domain.SSEEvent{Type: "room.message", RoomID: roomID, Payload: msg})
	return map[string]any{
		"ok":     true,
		"id":     msg.ID,
		"roomId": msg.RoomID,
		"kind":   msg.MessageKind,
		"bytes":  len(summary),
	}, nil
}

func (s *Server) sdkUpdateSharedContext(ctx context.Context, args []any, boundRoomID, execScope string) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	roomID, err := resolveMutatingRoomID(mapStr(m, "roomId", "room_id"), boundRoomID, execScope)
	if err != nil {
		return nil, err
	}
	summary := mapStr(m, "summary")
	if summary == "" {
		return nil, fmt.Errorf("summary is required")
	}
	scExisting, _ := s.opts.Store.GetLatestSharedContext(ctx, roomID)
	var data domain.SharedContextData
	if scExisting != nil {
		data = scExisting.Data
	}
	if decs := mapStrSlice(m, "agreedDecisions", "agreed_decisions"); len(decs) > 0 {
		data.AgreedDecisions = append(data.AgreedDecisions, decs...)
	}
	if nh := mapStr(m, "nextHandoff", "next_handoff"); nh != "" {
		data.NextHandoff = nh
	}
	snap := domain.SharedContextSnapshot{
		RoomID:     roomID,
		UpdatedBy:  "mcp",
		Summary:    summary,
		Data:       data,
		RenderedMD: "# Shared Context\n\n" + summary,
		NeutralMD:  "# Neutral Context\n\n" + summary,
	}
	if err := s.opts.Store.SaveSharedContextNextVersion(ctx, &snap); err != nil {
		return nil, fmt.Errorf("update shared context: %w", err)
	}
	s.emitSSE(domain.SSEEvent{Type: "shared_context.updated", RoomID: roomID, Payload: snap})
	return map[string]any{
		"ok":           true,
		"roomId":       roomID,
		"version":      snap.Version,
		"summaryBytes": len(summary),
	}, nil
}

func (s *Server) sdkDecisionGate(ctx context.Context, args []any) (any, error) {
	if s.opts.Engine == nil {
		return nil, fmt.Errorf("engine unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	stateTxt := mapStr(m, "state")
	if stateTxt == "" {
		return nil, fmt.Errorf("state is required")
	}
	rawQ, _ := json.Marshal(m["questions"])
	rawR, _ := json.Marshal(m["routes"])
	var qs []playbook.DecisionQuestion
	var rts []playbook.DecisionRoute
	_ = json.Unmarshal(rawQ, &qs)
	_ = json.Unmarshal(rawR, &rts)
	if len(qs) == 0 {
		return nil, fmt.Errorf("questions are required")
	}
	eval := gate.ResolveDecisionEvaluator(s.opts.Config, s.opts.Engine.PodRunner(), mapStr(m, "provider"))
	return eval.Evaluate(ctx, gate.EvalRequest{State: stateTxt, Questions: qs, Routes: rts})
}

func (s *Server) sdkSetupProject(cfg *config.Config, args []any) (any, error) {
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	repo := mapStr(m, "repoPath", "repo_path")
	rawYAML := mapStr(m, "playbookYaml", "playbook_yaml")
	if repo == "" || rawYAML == "" {
		return nil, fmt.Errorf("repoPath and playbookYaml are required")
	}
	pb, err := playbook.ParseAndValidate([]byte(rawYAML))
	if err != nil {
		return nil, fmt.Errorf("invalid playbook: %w", err)
	}
	archs, _ := playbook.LoadArchetypes()

	pbPath := playbook.PlaybookPathForSave(cfg.PlaybooksDir, repo, pb.ID)
	if err := playbook.SaveFile(pbPath, pb); err != nil {
		return nil, fmt.Errorf("write %s: %w", pbPath, err)
	}

	var wroteAgents []string
	var wroteSkills []string
	for roleID, role := range pb.Roles {
		resolved := playbook.ResolveRole(roleID, role, archs, repo)
		agentPath := filepath.Join(repo, ".agents", "agents", roleID, "agent.md")
		if err := os.MkdirAll(filepath.Dir(agentPath), 0o755); err != nil {
			return nil, fmt.Errorf("mkdir agent %s: %w", roleID, err)
		}
		if err := os.WriteFile(agentPath, []byte(agy.RenderAgentMarkdown(roleID, resolved)), 0o644); err != nil {
			return nil, fmt.Errorf("write agent %s: %w", roleID, err)
		}
		wroteAgents = append(wroteAgents, agentPath)
	}

	customSkills := asMap(m["customSkills"])
	if len(customSkills) == 0 {
		customSkills = asMap(m["custom_skills"])
	}
	for slug, rawContent := range customSkills {
		if txt, ok := rawContent.(string); ok && strings.TrimSpace(txt) != "" {
			skPath := filepath.Join(repo, ".agents", "skills", strings.TrimSpace(slug), "SKILL.md")
			if err := os.MkdirAll(filepath.Dir(skPath), 0o755); err != nil {
				return nil, fmt.Errorf("mkdir skill %s: %w", slug, err)
			}
			if err := os.WriteFile(skPath, []byte(txt), 0o644); err != nil {
				return nil, fmt.Errorf("write skill %s: %w", slug, err)
			}
			wroteSkills = append(wroteSkills, skPath)
		}
	}

	hooksYAML := mapStr(m, "hooksYaml", "hooks_yaml")
	gitMode := strings.ToLower(strings.TrimSpace(mapStr(m, "gitMode", "git_mode")))
	if gitMode == "" {
		gitMode = hook.GitModeCommit
	}
	if gitMode != hook.GitModeCommit && gitMode != hook.GitModeLocalExcl {
		return nil, fmt.Errorf("invalid gitMode %q (expected commit|local_excluded)", gitMode)
	}
	requiredSecretKeys := mapStrSlice(m, "requiredSecretKeys", "required_secret_keys")

	hooksYAMLPath := ""
	hooksJSONPath := ""
	if strings.TrimSpace(hooksYAML) != "" {
		hp, herr := hook.ParsePolicyYAML([]byte(hooksYAML))
		if herr != nil {
			return nil, fmt.Errorf("invalid hooksYaml: %w", herr)
		}
		if hp.GitMode == "" {
			hp.GitMode = gitMode
		}
		hooksYAMLPath = filepath.Join(repo, ".ao", "hooks.yaml")
		if err := os.MkdirAll(filepath.Dir(hooksYAMLPath), 0o755); err != nil {
			return nil, fmt.Errorf("mkdir .ao: %w", err)
		}
		if err := os.WriteFile(hooksYAMLPath, []byte(hooksYAML), 0o644); err != nil {
			return nil, fmt.Errorf("write hooks.yaml: %w", err)
		}
		hooksJSON, jerr := hook.RenderHooksJSON(hp)
		if jerr != nil {
			return nil, fmt.Errorf("render hooks.json: %w", jerr)
		}
		hooksJSONPath = filepath.Join(repo, ".agents", "hooks.json")
		if err := os.MkdirAll(filepath.Dir(hooksJSONPath), 0o755); err != nil {
			return nil, fmt.Errorf("mkdir .agents: %w", err)
		}
		if err := os.WriteFile(hooksJSONPath, hooksJSON, 0o644); err != nil {
			return nil, fmt.Errorf("write hooks.json: %w", err)
		}
	}

	secretsTemplatePath := ""
	if len(requiredSecretKeys) > 0 {
		if sp, _, serr := config.EnsureProjectSecretsTemplate(repo, requiredSecretKeys); serr == nil {
			secretsTemplatePath = sp
		}
	}

	excludePatterns := append([]string(nil), agy.DefaultRuntimeExcludePatterns()...)
	if gitMode == hook.GitModeLocalExcl {
		excludePatterns = append(excludePatterns, ".ao/", ".agents/hooks.json", ".agents/agents/", ".agents/skills/")
	}
	excludeUpdated := false
	if err := agy.EnsureGitInfoExclude(repo, excludePatterns...); err == nil {
		excludeUpdated = true
	}
	if gitMode == hook.GitModeCommit {
		if _, gerr := os.Stat(filepath.Join(repo, ".git")); gerr == nil {
			_ = agy.EnsureGitignoreEntries(repo, ".ao/secrets.env")
		}
	}

	reloaded := s.triggerReload()
	return map[string]any{
		"valid":               true,
		"playbookPath":        pbPath,
		"hooksYamlPath":       hooksYAMLPath,
		"hooksJsonPath":       hooksJSONPath,
		"gitMode":             gitMode,
		"secretsTemplatePath": secretsTemplatePath,
		"agentsWritten":       wroteAgents,
		"skillsWritten":       wroteSkills,
		"gitExcluded":         excludeUpdated,
		"reloaded":            reloaded,
		"uiUrl":               fmt.Sprintf("http://127.0.0.1:%d", cfg.Port),
	}, nil
}

func (s *Server) sdkWriteQueue(args []any) (any, error) {
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	repo := mapStr(m, "repoPath", "repo_path")
	name := strings.TrimSpace(mapStr(m, "name"))
	if repo == "" || name == "" {
		return nil, fmt.Errorf("repoPath and name are required")
	}
	cleanName := filepath.Base(name)
	cleanName = strings.TrimSuffix(cleanName, ".json")
	if cleanName == "" || cleanName == "." || cleanName == ".." || strings.ContainsAny(cleanName, `/\`) {
		return nil, fmt.Errorf("invalid queue name %q", name)
	}
	rawQueue, ok := m["queue"]
	if !ok || rawQueue == nil {
		return nil, fmt.Errorf("queue object is required")
	}
	encoded, err := json.MarshalIndent(rawQueue, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode queue JSON: %w", err)
	}
	encoded = append(encoded, '\n')
	var check struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(encoded, &check); err != nil || len(check.Items) == 0 {
		return nil, fmt.Errorf("queue must be a JSON object with a non-empty items array")
	}
	dst := filepath.Join(repo, ".ao", "queues", cleanName+".json")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return nil, fmt.Errorf("mkdir queues dir: %w", err)
	}
	if err := os.WriteFile(dst, encoded, 0o644); err != nil {
		return nil, fmt.Errorf("write queue file: %w", err)
	}
	return map[string]any{
		"queuePath": dst,
		"itemCount": len(check.Items),
	}, nil
}

func (s *Server) sdkUpsertPlaybook(cfg *config.Config, args []any) (any, error) {
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	rawYAML := mapStr(m, "yaml")
	if rawYAML == "" {
		return nil, fmt.Errorf("yaml is required")
	}
	repo := mapStr(m, "repoPath", "repo_path")
	pb, err := playbook.ParseAndValidate([]byte(rawYAML))
	if err != nil {
		return nil, fmt.Errorf("invalid playbook: %w", err)
	}
	dst := playbook.PlaybookPathForSave(cfg.PlaybooksDir, repo, pb.ID)
	if err := playbook.SaveFile(dst, pb); err != nil {
		return nil, fmt.Errorf("save playbook: %w", err)
	}
	return map[string]any{"savedPath": dst, "id": pb.ID, "reloaded": s.triggerReload()}, nil
}

func (s *Server) sdkDeletePlaybook(cfg *config.Config, args []any) (any, error) {
	var id, repo string
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			id = strings.TrimSpace(str)
		} else {
			m := asMap(args[0])
			id = mapStr(m, "id")
			repo = mapStr(m, "repoPath", "repo_path")
		}
	}
	if id == "" {
		return nil, fmt.Errorf("playbook id is required")
	}
	target := playbook.PlaybookPathForSave(cfg.PlaybooksDir, repo, id)
	if err := os.Remove(target); err != nil {
		return nil, fmt.Errorf("delete playbook %s: %w", target, err)
	}
	return map[string]any{"deleted": id, "path": target, "reloaded": s.triggerReload()}, nil
}

func (s *Server) sdkUpsertSkill(cfg *config.Config, args []any) (any, error) {
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	slug := mapStr(m, "slug")
	content := mapStr(m, "contentMd", "content_md")
	if slug == "" || content == "" {
		return nil, fmt.Errorf("slug and contentMd are required")
	}
	base := cfg.SkillsDir
	if repo := mapStr(m, "repoPath", "repo_path"); repo != "" {
		base = filepath.Join(repo, ".agents", "skills")
	}
	dst := filepath.Join(base, slug, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return nil, fmt.Errorf("mkdir skill: %w", err)
	}
	if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
		return nil, fmt.Errorf("write skill: %w", err)
	}
	return map[string]any{"slug": slug, "path": dst}, nil
}

func (s *Server) sdkImportHostSkill(cfg *config.Config, args []any) (any, error) {
	var m map[string]any
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			m = map[string]any{"slug": str}
		} else {
			m = asMap(args[0])
		}
	}
	slug := mapStr(m, "slug")
	if slug == "" {
		return nil, fmt.Errorf("slug is required")
	}
	home, _ := os.UserHomeDir()
	src := filepath.Join(home, ".gemini", "config", "skills", slug, "SKILL.md")
	raw, err := os.ReadFile(src)
	if err != nil {
		return nil, fmt.Errorf("read host skill %s: %w", src, err)
	}
	base := cfg.SkillsDir
	if repo := mapStr(m, "repoPath", "repo_path"); repo != "" {
		base = filepath.Join(repo, ".agents", "skills")
	}
	dst := filepath.Join(base, slug, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return nil, fmt.Errorf("mkdir skill: %w", err)
	}
	if err := os.WriteFile(dst, raw, 0o644); err != nil {
		return nil, fmt.Errorf("write skill: %w", err)
	}
	return map[string]any{"imported": slug, "dst": dst}, nil
}

func (s *Server) sdkImportWorkmesh(cfg *config.Config, args []any) (any, error) {
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	rawYAML := mapStr(m, "yaml")
	if rawYAML == "" {
		return nil, fmt.Errorf("yaml is required")
	}
	pb, notes, err := playbook.ImportWorkmeshPlaybook([]byte(rawYAML))
	if err != nil {
		return nil, fmt.Errorf("import workmesh playbook: %w", err)
	}
	var savedPath string
	if repo := mapStr(m, "repoPath", "repo_path"); repo != "" {
		savedPath = playbook.PlaybookPathForSave(cfg.PlaybooksDir, repo, pb.ID)
		if err := playbook.SaveFile(savedPath, pb); err != nil {
			return nil, fmt.Errorf("save imported playbook: %w", err)
		}
		_ = s.triggerReload()
	} else if mapBool(m, "saveGlobal", "save_global") {
		savedPath = filepath.Join(cfg.PlaybooksDir, pb.ID+".yaml")
		if err := playbook.SaveFile(savedPath, pb); err != nil {
			return nil, fmt.Errorf("save global imported playbook: %w", err)
		}
		_ = s.triggerReload()
	}
	out := map[string]any{
		"playbook":  pb,
		"notes":     notes,
		"savedPath": savedPath,
	}
	if savedPath == "" || mapBool(m, "includeYaml", "include_yaml") {
		outYAML, _ := yaml.Marshal(&pb)
		out["yaml"] = string(outYAML)
	}
	return out, nil
}

func (s *Server) sdkCreateRoom(ctx context.Context, cfg *config.Config, args []any) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	pbID := mapStr(m, "playbookId", "playbook_id")
	title := mapStr(m, "title")
	if pbID == "" || title == "" {
		return nil, fmt.Errorf("playbookId and title are required")
	}
	var ctxMeta map[string]any
	if vars, ok := m["vars"].(map[string]any); ok && len(vars) > 0 {
		ctxMeta = map[string]any{"vars": vars}
	}
	rm := domain.Room{
		PlaybookID:    pbID,
		Title:         title,
		Status:        domain.RoomIntake,
		WorkspaceMode: firstNonEmpty(mapStr(m, "workspaceMode", "workspace_mode"), domain.WorkspaceProjectDir),
		RepoPath:      mapStr(m, "repoPath", "repo_path"),
		ContextMeta:   ctxMeta,
	}
	if err := s.opts.Store.CreateRoom(ctx, &rm); err != nil {
		return nil, fmt.Errorf("create room: %w", err)
	}
	return map[string]any{
		"roomId":     rm.ID,
		"status":     rm.Status,
		"playbookId": rm.PlaybookID,
		"url":        fmt.Sprintf("http://127.0.0.1:%d/?room=%s", cfg.Port, rm.ID),
		"room":       rm,
	}, nil
}

func (s *Server) sdkAttachSession(ctx context.Context, cfg *config.Config, args []any) (any, error) {
	if s.opts.Engine == nil {
		return nil, fmt.Errorf("engine unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	rm, run, err := s.opts.Engine.AttachExternalSession(
		ctx,
		mapStr(m, "roomId", "room_id"),
		mapStr(m, "playbookId", "playbook_id"),
		mapStr(m, "repoPath", "repo_path"),
		mapStr(m, "title"),
		mapStr(m, "conversationId", "conversation_id"),
	)
	if err != nil {
		return nil, fmt.Errorf("attach session: %w", err)
	}
	return map[string]any{
		"roomId": rm.ID,
		"runId":  run.ID,
		"url":    fmt.Sprintf("http://127.0.0.1:%d/?room=%s", cfg.Port, rm.ID),
	}, nil
}

func (s *Server) sdkStartRun(ctx context.Context, cfg *config.Config, args []any) (any, error) {
	if s.opts.Engine == nil {
		return nil, fmt.Errorf("engine unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			m = map[string]any{"roomId": str}
		} else {
			m = asMap(args[0])
		}
	}
	roomID := mapStr(m, "roomId", "room_id")
	if roomID == "" {
		return nil, fmt.Errorf("roomId is required")
	}
	run, err := s.opts.Engine.StartRun(ctx, roomID, domain.TriggerInitialDAG, mapStr(m, "prompt"))
	if err != nil {
		return nil, fmt.Errorf("start run: %w", err)
	}
	return map[string]any{
		"runId":  run.ID,
		"roomId": run.RoomID,
		"status": run.Status,
		"url":    fmt.Sprintf("http://127.0.0.1:%d/?room=%s", cfg.Port, run.RoomID),
	}, nil
}

func (s *Server) sdkSteerRun(ctx context.Context, args []any) (any, error) {
	if s.opts.Engine == nil {
		return nil, fmt.Errorf("engine unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	roomID := mapStr(m, "roomId", "room_id")
	note := mapStr(m, "note")
	if roomID == "" || note == "" {
		return nil, fmt.Errorf("roomId and note are required")
	}
	live, err := s.opts.Engine.SteerRoom(ctx, roomID, note)
	if err != nil {
		return nil, fmt.Errorf("steer run: %w", err)
	}
	return map[string]any{"deliveredLiveStdin": live, "queuedForPoll": true}, nil
}

func (s *Server) sdkListBatches(ctx context.Context, args []any) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	status := mapStr(m, "status")
	limit := clampInt(mapInt(m, 20, "limit"), 1, 100)
	batches, err := s.opts.Store.ListBatchRuns(ctx, status, limit)
	if err != nil {
		return nil, fmt.Errorf("list batches: %w", err)
	}
	return map[string]any{"batches": batches}, nil
}

func (s *Server) sdkGetBatch(ctx context.Context, args []any) (any, error) {
	if s.opts.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	var id string
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			id = strings.TrimSpace(str)
		} else {
			id = mapStr(asMap(args[0]), "batchId", "batch_id", "id")
		}
	}
	if id == "" {
		return nil, fmt.Errorf("batchId is required")
	}
	return s.opts.Store.GetBatchDetail(ctx, id)
}

func (s *Server) sdkStartBatch(ctx context.Context, args []any) (any, error) {
	if s.opts.Engine == nil {
		return nil, fmt.Errorf("engine unavailable")
	}
	var m map[string]any
	if len(args) > 0 {
		m = asMap(args[0])
	}
	req := runtime.BatchStartRequest{
		PlaybookID:          mapStr(m, "playbookId", "playbook_id"),
		Title:               mapStr(m, "title"),
		RepoPath:            mapStr(m, "repoPath", "repo_path"),
		BaseBranch:          mapStr(m, "baseBranch", "base_branch"),
		WorkspaceMode:       mapStr(m, "workspaceMode", "workspace_mode"),
		QueueFile:           mapStr(m, "queueFile", "queue_file"),
		OnlyItems:           mapStrSlice(m, "onlyItems", "only_items"),
		BatchFilter:         mapStr(m, "batchFilter", "batch_filter"),
		Limit:               mapInt(m, 0, "limit"),
		IncludeDone:         mapBool(m, "includeDone", "include_done"),
		MaxConcurrency:      mapInt(m, 2, "maxConcurrency", "max_concurrency"),
		IgnoredOverlapPaths: mapStrSlice(m, "ignoredOverlapPaths", "ignored_overlap_paths"),
		MergeCommitTemplate: mapStr(m, "mergeCommitTemplate", "merge_commit_template"),
		PostMergeVerify:     mapStrSlice(m, "postMergeVerify", "post_merge_verify"),
		OnMergeConflict:     mapStr(m, "onMergeConflict", "on_merge_conflict"),
		DryRun:              mapBool(m, "dryRun", "dry_run"),
	}
	for _, k := range []string{"autoMerge", "auto_merge"} {
		if v, ok := m[k].(bool); ok {
			req.AutoMerge = &v
			break
		}
	}
	for _, k := range []string{"avoidPathOverlap", "avoid_path_overlap"} {
		if v, ok := m[k].(bool); ok {
			req.AvoidPathOverlap = &v
			break
		}
	}
	if rawItems, ok := m["items"]; ok && rawItems != nil {
		// Friendly DX: when queueFile is provided and items is an array of string keys, treat as onlyItems filter.
		if req.QueueFile != "" {
			if strKeys := mapStrSlice(m, "items"); len(strKeys) > 0 {
				req.OnlyItems = append(req.OnlyItems, strKeys...)
				rawItems = nil
			}
		}
		if rawItems != nil {
			if b, merr := json.Marshal(rawItems); merr == nil {
				var specs []runtime.BatchItemSpec
				if uerr := json.Unmarshal(b, &specs); uerr != nil {
					return nil, fmt.Errorf("decode items: %w", uerr)
				}
				req.Items = specs
			}
		}
	}
	return s.opts.Engine.StartBatch(ctx, req)
}

func (s *Server) sdkCancelBatch(ctx context.Context, args []any) (any, error) {
	if s.opts.Engine == nil {
		return nil, fmt.Errorf("engine unavailable")
	}
	var id string
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			id = strings.TrimSpace(str)
		} else {
			id = mapStr(asMap(args[0]), "batchId", "batch_id", "id")
		}
	}
	if id == "" {
		return nil, fmt.Errorf("batchId is required")
	}
	return s.opts.Engine.CancelBatch(ctx, id)
}

func (s *Server) sdkResumeBatch(ctx context.Context, args []any) (any, error) {
	if s.opts.Engine == nil {
		return nil, fmt.Errorf("engine unavailable")
	}
	var id string
	if len(args) > 0 {
		if str, ok := args[0].(string); ok {
			id = strings.TrimSpace(str)
		} else {
			id = mapStr(asMap(args[0]), "batchId", "batch_id", "id")
		}
	}
	if id == "" {
		return nil, fmt.Errorf("batchId is required")
	}
	return s.opts.Engine.ResumeBatch(ctx, id)
}
