package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agy-orchestrator/internal/config"
	"agy-orchestrator/internal/domain"
	"agy-orchestrator/internal/mcp"
	"agy-orchestrator/internal/playbook"
	"agy-orchestrator/internal/runtime"
	"agy-orchestrator/internal/store"
	"agy-orchestrator/internal/telemetry"
)

func TestWorkspaceReportsListServeAndSecurity(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	tmp := t.TempDir()
	repoDir := filepath.Join(tmp, "repo")
	wtDir := filepath.Join(tmp, "worktree")
	outsideDir := filepath.Join(tmp, "outside")
	for _, d := range []string{
		filepath.Join(repoDir, "docs", "reports", "screenshots", "002-canon-hud-and-maps"),
		filepath.Join(repoDir, ".ao", "reports"),
		filepath.Join(repoDir, ".secret"),
		filepath.Join(wtDir, "docs", "reports"),
		outsideDir,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite := func(path string, content []byte) {
		t.Helper()
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite(filepath.Join(repoDir, "docs", "reports", "002-canon-hud-and-maps-review.html"), []byte("<!doctype html><html><body>repo version</body></html>"))
	mustWrite(filepath.Join(wtDir, "docs", "reports", "002-canon-hud-and-maps-review.html"), []byte("<!doctype html><html><body>worktree version</body></html>"))
	mustWrite(filepath.Join(repoDir, "docs", "reports", "003-combat-review.html"), []byte("<!doctype html><html><body>combat</body></html>"))
	mustWrite(filepath.Join(repoDir, "docs", "reports", "screenshots", "002-canon-hud-and-maps", "hud.png"), []byte("\x89PNG\r\n\x1a\n"))
	mustWrite(filepath.Join(repoDir, ".ao", "reports", "summary.md"), []byte("| A | B |\n| --- | --- |\n| 1 | 2 |\n"))
	mustWrite(filepath.Join(repoDir, ".secret", "leak.txt"), []byte("secret"))
	mustWrite(filepath.Join(repoDir, ".env"), []byte("SECRET=123"))

	outsideTarget := filepath.Join(outsideDir, "escape.html")
	mustWrite(outsideTarget, []byte("<html>secret</html>"))
	_ = os.Symlink(outsideTarget, filepath.Join(repoDir, "docs", "reports", "escape.html"))

	cfg := &config.Config{
		Port:         3095,
		DataDir:      filepath.Join(tmp, "data"),
		SecretsPath:  filepath.Join(tmp, "secrets.env"),
		PlaybooksDir: filepath.Join(tmp, "playbooks"),
		SkillsDir:    filepath.Join(tmp, "skills"),
		AgyBinary:    "agy",
	}
	byID, _, _ := playbook.LoadCatalog(cfg.PlaybooksDir)
	tr := telemetry.NewTracer(telemetry.TracerOpts{Store: st, TracesDir: filepath.Join(tmp, "traces")})
	eng := runtime.NewEngine(runtime.EngineOpts{Store: st, Config: cfg, Playbooks: byID, Tracer: tr})
	srv := NewServer(Deps{
		Config:    cfg,
		Store:     st,
		Engine:    eng,
		MCPServer: mcp.NewServer(mcp.ServerOptions{Store: st, Engine: eng, Config: cfg}),
		Tracer:    tr,
		Playbooks: byID,
	})

	rm := domain.Room{
		PlaybookID:    "controlled-feature-factory",
		Title:         "gh-2-002-canon-hud-and-maps",
		WorkspaceMode: domain.WorkspaceGitWorktree,
		RepoPath:      repoDir,
		WorktreePath:  wtDir,
	}
	if err := st.CreateRoom(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	run := domain.Run{RoomID: rm.ID, TriggerKind: domain.TriggerInitialDAG, Status: domain.RunCompleted}
	_ = st.CreateRun(context.Background(), &run)
	htmlArt := domain.Artifact{
		RoomID:          rm.ID,
		RunID:           run.ID,
		ArtifactKey:     "raw_html_report",
		Title:           "Standalone HTML",
		Format:          "html",
		ContentMD:       "<!doctype html><html><body>raw-artifact</body></html>",
		ProducedByActor: "act_sys_ao",
	}
	_ = st.SaveArtifactNextVersion(context.Background(), &htmlArt)
	mdArt := domain.Artifact{
		RoomID:          rm.ID,
		RunID:           run.ID,
		ArtifactKey:     "md_report",
		Title:           "Markdown Report",
		Format:          "markdown",
		ContentMD:       "| K | V |\n| --- | --- |\n| x | y |",
		ProducedByActor: "act_sys_ao",
	}
	_ = st.SaveArtifactNextVersion(context.Background(), &mdArt)

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. List reports: verifies worktree precedence, matchedRoom sorting, and exclusion of outside/symlinks
	listResp, err := http.Get(ts.URL + "/api/rooms/" + rm.ID + "/reports")
	if err != nil {
		t.Fatalf("GET /reports failed: %v", err)
	}
	defer listResp.Body.Close()
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /reports status=%d", listResp.StatusCode)
	}
	var listed struct {
		Reports []WorkspaceReportFile `json:"reports"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&listed); err != nil {
		t.Fatalf("decode /reports: %v", err)
	}
	if len(listed.Reports) != 4 {
		t.Fatalf("expected 4 allowlisted reports, got %d: %+v", len(listed.Reports), listed.Reports)
	}
	first := listed.Reports[0]
	if first.Path != "docs/reports/002-canon-hud-and-maps-review.html" || first.Source != "worktree" || !first.MatchedRoom {
		t.Fatalf("unexpected first report: %+v", first)
	}
	for _, r := range listed.Reports {
		if strings.Contains(r.Path, "escape.html") || strings.Contains(r.Path, ".secret") || strings.Contains(r.Path, ".env") {
			t.Fatalf("unexpected forbidden path in list: %+v", r)
		}
		if r.Path == "docs/reports/003-combat-review.html" && r.MatchedRoom {
			t.Fatalf("expected unrelated report matchedRoom=false: %+v", r)
		}
	}

	// 2. Serve raw HTML inline (default) & attachment (?download=1)
	rawResp, err := http.Get(ts.URL + first.RawURL)
	if err != nil {
		t.Fatalf("GET raw HTML failed: %v", err)
	}
	defer rawResp.Body.Close()
	if rawResp.StatusCode != http.StatusOK {
		t.Fatalf("GET raw HTML status=%d", rawResp.StatusCode)
	}
	if ct := rawResp.Header.Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("expected text/html, got %q", ct)
	}
	if nosniff := rawResp.Header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("expected nosniff header, got %q", nosniff)
	}
	if disp := rawResp.Header.Get("Content-Disposition"); !strings.HasPrefix(disp, "inline;") {
		t.Fatalf("expected inline Content-Disposition, got %q", disp)
	}
	var rawBuf strings.Builder
	buf := make([]byte, 4096)
	for {
		n, rerr := rawResp.Body.Read(buf)
		if n > 0 {
			rawBuf.Write(buf[:n])
		}
		if rerr != nil {
			break
		}
	}
	if !strings.Contains(rawBuf.String(), "worktree version") {
		t.Fatalf("expected worktree version to take precedence, got %q", rawBuf.String())
	}

	dlResp, err := http.Get(ts.URL + first.RawURL + "?download=1")
	if err != nil {
		t.Fatal(err)
	}
	_ = dlResp.Body.Close()
	if disp := dlResp.Header.Get("Content-Disposition"); !strings.HasPrefix(disp, "attachment;") {
		t.Fatalf("expected attachment Content-Disposition with ?download=1, got %q", disp)
	}

	// 3. Serve PNG image
	pngResp, err := http.Get(ts.URL + "/api/rooms/" + rm.ID + "/reports/raw/docs/reports/screenshots/002-canon-hud-and-maps/hud.png")
	if err != nil {
		t.Fatal(err)
	}
	_ = pngResp.Body.Close()
	if pngResp.StatusCode != http.StatusOK || pngResp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("unexpected PNG response: status=%d type=%q", pngResp.StatusCode, pngResp.Header.Get("Content-Type"))
	}

	// 4. Security blocks: direct handler traversal check + non-allowlisted dir, .env, symlink escape
	if _, _, _, forbidden := parseAllowedReportRelPath("docs/reports/../../../etc/passwd"); !forbidden {
		t.Fatalf("expected parseAllowedReportRelPath to forbid traversal")
	}
	reqTrav := httptest.NewRequest(http.MethodGet, "/api/rooms/"+rm.ID+"/reports/raw/x", nil)
	reqTrav.SetPathValue("id", rm.ID)
	reqTrav.SetPathValue("path", "docs/reports/../../../etc/passwd")
	recTrav := httptest.NewRecorder()
	srv.handleServeRoomReportFile(recTrav, reqTrav)
	if recTrav.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on .. traversal in handler, got %d", recTrav.Code)
	}

	reqEscaped := httptest.NewRequest(http.MethodGet, "/api/rooms/"+rm.ID+"/reports/raw/docs/reports/%2e%2e/%2e%2e/etc/passwd", nil)
	recEscaped := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recEscaped, reqEscaped)
	if recEscaped.Code != http.StatusForbidden && recEscaped.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected traversal rejection, got %d", recEscaped.Code)
	}

	for _, blocked := range []string{
		"/api/rooms/" + rm.ID + "/reports/raw/.secret/leak.txt",
		"/api/rooms/" + rm.ID + "/reports/raw/.env",
		"/api/rooms/" + rm.ID + "/reports/raw/docs/reports/escape.html",
	} {
		bResp, bErr := http.Get(ts.URL + blocked)
		if bErr != nil {
			t.Fatal(bErr)
		}
		_ = bResp.Body.Close()
		if bResp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 for %s, got %d", blocked, bResp.StatusCode)
		}
	}

	// 5. DB artifact HTML export: inline default, attachment on ?download=1, raw HTML passthrough
	mdExp, err := http.Get(ts.URL + "/api/rooms/" + rm.ID + "/artifacts/md_report/export?format=html")
	if err != nil {
		t.Fatal(err)
	}
	defer mdExp.Body.Close()
	if disp := mdExp.Header.Get("Content-Disposition"); !strings.HasPrefix(disp, "inline;") {
		t.Fatalf("expected inline export Content-Disposition, got %q", disp)
	}

	rawExp, err := http.Get(ts.URL + "/api/rooms/" + rm.ID + "/artifacts/raw_html_report/export?format=html&download=1")
	if err != nil {
		t.Fatal(err)
	}
	defer rawExp.Body.Close()
	if disp := rawExp.Header.Get("Content-Disposition"); !strings.HasPrefix(disp, "attachment;") {
		t.Fatalf("expected attachment Content-Disposition with ?download=1, got %q", disp)
	}
	var expHTML strings.Builder
	for {
		n, rerr := rawExp.Body.Read(buf)
		if n > 0 {
			expHTML.Write(buf[:n])
		}
		if rerr != nil {
			break
		}
	}
	if expHTML.String() != htmlArt.ContentMD {
		t.Fatalf("expected raw HTML artifact passthrough, got %q", expHTML.String())
	}
}
