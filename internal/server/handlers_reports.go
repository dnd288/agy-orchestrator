package server

import (
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"agy-orchestrator/internal/domain"
)

const (
	maxWorkspaceReportDepth = 4
	maxWorkspaceReportFiles = 500
)

var allowedReportDirs = []string{
	"docs/reports",
	".ao/reports",
	".ao/artifacts",
}

type reportExtSpec struct {
	kind        string
	contentType string
}

var allowedReportExts = map[string]reportExtSpec{
	".html":     {kind: "html", contentType: "text/html; charset=utf-8"},
	".htm":      {kind: "html", contentType: "text/html; charset=utf-8"},
	".md":       {kind: "markdown", contentType: "text/markdown; charset=utf-8"},
	".markdown": {kind: "markdown", contentType: "text/markdown; charset=utf-8"},
	".json":     {kind: "json", contentType: "application/json; charset=utf-8"},
	".txt":      {kind: "text", contentType: "text/plain; charset=utf-8"},
	".png":      {kind: "image", contentType: "image/png"},
	".jpg":      {kind: "image", contentType: "image/jpeg"},
	".jpeg":     {kind: "image", contentType: "image/jpeg"},
	".webp":     {kind: "image", contentType: "image/webp"},
	".svg":      {kind: "image", contentType: "image/svg+xml"},
}

type WorkspaceReportFile struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	Dir         string `json:"dir"`
	Kind        string `json:"kind"` // html | markdown | json | image | text
	SizeBytes   int64  `json:"sizeBytes"`
	ModTime     string `json:"modTime"`
	Source      string `json:"source"` // worktree | repo
	MatchedRoom bool   `json:"matchedRoom"`
	RawURL      string `json:"rawUrl"`
}

type reportRoot struct {
	path   string
	real   string
	source string
}

var (
	ghRoomPrefixRe  = regexp.MustCompile(`^gh-\d+-`)
	leadTagPrefixRe = regexp.MustCompile(`^(?:tune-\d+|\d{3,}|batch-\d+)-`)
)

func (s *Server) handleListRoomReports(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("id")
	rm, err := s.store.GetRoom(r.Context(), roomID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	roots := resolveReportRoots(rm)
	tokens := roomMatchTokens(rm)
	seen := make(map[string]bool)
	reports := make([]WorkspaceReportFile, 0)

	for _, root := range roots {
		for _, relDir := range allowedReportDirs {
			if len(reports) >= maxWorkspaceReportFiles {
				break
			}
			baseDir := filepath.Join(root.real, filepath.FromSlash(relDir))
			baseReal, err := filepath.EvalSymlinks(baseDir)
			if err != nil || !isWithinRealRoot(root.real, baseReal) {
				continue
			}
			info, err := os.Stat(baseReal)
			if err != nil || !info.IsDir() {
				continue
			}

			_ = filepath.WalkDir(baseReal, func(curr string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return nil
				}
				if len(reports) >= maxWorkspaceReportFiles {
					return fs.SkipAll
				}
				relSub, err := filepath.Rel(baseReal, curr)
				if err != nil {
					return nil
				}
				relSub = filepath.ToSlash(relSub)
				if d.IsDir() {
					if relSub != "." {
						depth := strings.Count(relSub, "/") + 1
						if depth > maxWorkspaceReportDepth {
							return filepath.SkipDir
						}
					}
					if d.Type()&fs.ModeSymlink != 0 {
						resolved, rerr := filepath.EvalSymlinks(curr)
						if rerr != nil || !isWithinRealRoot(root.real, resolved) {
							return filepath.SkipDir
						}
					}
					return nil
				}

				depth := 0
				if relSub != "." && strings.Contains(relSub, "/") {
					depth = strings.Count(relSub, "/")
				}
				if depth > maxWorkspaceReportDepth {
					return nil
				}

				resolvedFile, rerr := filepath.EvalSymlinks(curr)
				if rerr != nil || !isWithinRealRoot(root.real, resolvedFile) {
					return nil
				}
				fInfo, serr := os.Stat(resolvedFile)
				if serr != nil || fInfo.IsDir() || !fInfo.Mode().IsRegular() {
					return nil
				}

				relPath := path.Clean(relDir + "/" + relSub)
				ext := strings.ToLower(path.Ext(relPath))
				spec, ok := allowedReportExts[ext]
				if !ok {
					return nil
				}
				if seen[relPath] {
					return nil
				}
				seen[relPath] = true

				reports = append(reports, WorkspaceReportFile{
					Path:        relPath,
					Name:        path.Base(relPath),
					Dir:         path.Dir(relPath),
					Kind:        spec.kind,
					SizeBytes:   fInfo.Size(),
					ModTime:     fInfo.ModTime().UTC().Format(time.RFC3339),
					Source:      root.source,
					MatchedRoom: matchesRoomReport(relPath, tokens),
					RawURL:      buildReportRawURL(roomID, relPath),
				})
				return nil
			})
		}
	}

	sort.SliceStable(reports, func(i, j int) bool {
		a, b := reports[i], reports[j]
		if a.MatchedRoom != b.MatchedRoom {
			return a.MatchedRoom
		}
		pa, pb := reportKindRank(a.Kind), reportKindRank(b.Kind)
		if pa != pb {
			return pa < pb
		}
		if a.ModTime != b.ModTime {
			return a.ModTime > b.ModTime
		}
		return a.Path < b.Path
	})

	writeJSON(w, http.StatusOK, map[string]any{"reports": reports})
}

func (s *Server) handleServeRoomReportFile(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("id")
	rm, err := s.store.GetRoom(r.Context(), roomID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	cleanRel, spec, invalidReason, forbidden := parseAllowedReportRelPath(r.PathValue("path"))
	if invalidReason != "" {
		if forbidden {
			writeError(w, http.StatusForbidden, invalidReason)
		} else {
			writeError(w, http.StatusBadRequest, invalidReason)
		}
		return
	}

	roots := resolveReportRoots(rm)
	for _, root := range roots {
		candidate := filepath.Join(root.real, filepath.FromSlash(cleanRel))
		if _, lerr := os.Lstat(candidate); lerr != nil {
			if os.IsNotExist(lerr) {
				continue
			}
			writeError(w, http.StatusForbidden, "report path inaccessible")
			return
		}
		targetReal, rerr := filepath.EvalSymlinks(candidate)
		if rerr != nil || !isWithinRealRoot(root.real, targetReal) {
			writeError(w, http.StatusForbidden, "report path escapes workspace root")
			return
		}
		info, serr := os.Stat(targetReal)
		if serr != nil || info.IsDir() || !info.Mode().IsRegular() {
			continue
		}
		f, oerr := os.Open(targetReal)
		if oerr != nil {
			writeError(w, http.StatusInternalServerError, oerr.Error())
			return
		}
		defer f.Close()

		disp := "inline"
		if strings.TrimSpace(r.URL.Query().Get("download")) == "1" {
			disp = "attachment"
		}
		baseName := sanitizeDownloadName(filepath.Base(cleanRel), "report")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", spec.contentType)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, baseName))
		http.ServeContent(w, r, baseName, info.ModTime(), f)
		return
	}

	writeError(w, http.StatusNotFound, "report file not found")
}

func resolveReportRoots(rm domain.Room) []reportRoot {
	var roots []reportRoot
	seenReal := make(map[string]bool)
	candidates := []struct {
		dir    string
		source string
	}{
		{dir: rm.WorktreePath, source: "worktree"},
		{dir: rm.RepoPath, source: "repo"},
	}
	for _, c := range candidates {
		dir := strings.TrimSpace(c.dir)
		if dir == "" {
			continue
		}
		realPath, err := filepath.EvalSymlinks(dir)
		if err != nil {
			continue
		}
		info, err := os.Stat(realPath)
		if err != nil || !info.IsDir() {
			continue
		}
		if seenReal[realPath] {
			continue
		}
		seenReal[realPath] = true
		roots = append(roots, reportRoot{path: dir, real: realPath, source: c.source})
	}
	return roots
}

func isWithinRealRoot(rootReal, targetReal string) bool {
	if rootReal == "" || targetReal == "" {
		return false
	}
	if rootReal == string(filepath.Separator) {
		return strings.HasPrefix(targetReal, rootReal)
	}
	return strings.HasPrefix(targetReal, rootReal+string(filepath.Separator))
}

func parseAllowedReportRelPath(raw string) (cleanRel string, spec reportExtSpec, errMsg string, forbidden bool) {
	if strings.TrimSpace(raw) == "" {
		return "", spec, "report path is required", false
	}
	if strings.Contains(raw, "\\") || strings.ContainsRune(raw, 0) || strings.HasPrefix(raw, "/") {
		return "", spec, "invalid report path", true
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." || seg == "." {
			return "", spec, "path traversal is forbidden", true
		}
	}
	cleaned := strings.TrimPrefix(path.Clean("/"+raw), "/")
	allowedPrefix := false
	for _, prefix := range allowedReportDirs {
		if strings.HasPrefix(cleaned, prefix+"/") {
			allowedPrefix = true
			break
		}
	}
	if !allowedPrefix {
		return "", spec, "path outside allowlisted report directories", true
	}
	ext := strings.ToLower(path.Ext(cleaned))
	spec, ok := allowedReportExts[ext]
	if !ok {
		return "", spec, "unsupported report file extension", true
	}
	return cleaned, spec, "", false
}

func buildReportRawURL(roomID, relPath string) string {
	segs := strings.Split(relPath, "/")
	escaped := make([]string, 0, len(segs))
	for _, s := range segs {
		escaped = append(escaped, url.PathEscape(s))
	}
	return fmt.Sprintf("/api/rooms/%s/reports/raw/%s", url.PathEscape(roomID), strings.Join(escaped, "/"))
}

func roomMatchTokens(rm domain.Room) []string {
	var rawTokens []string
	addToken := func(tok string) {
		tok = strings.ToLower(strings.TrimSpace(tok))
		if len(tok) >= 4 {
			rawTokens = append(rawTokens, tok)
		}
	}

	title := strings.ToLower(strings.TrimSpace(rm.Title))
	if title != "" {
		addToken(title)
		stripped := ghRoomPrefixRe.ReplaceAllString(title, "")
		if stripped != "" {
			addToken(stripped)
			if lead := leadTagPrefixRe.FindString(stripped); lead != "" {
				addToken(lead) // e.g. "002-" or "tune-01-"
				addToken(strings.TrimSuffix(lead, "-"))
			}
		}
	}

	branch := strings.ToLower(strings.TrimSpace(rm.BranchName))
	if branch != "" {
		branch = strings.TrimPrefix(branch, "ao/")
		switch branch {
		case "", "main", "master", "develop", "head":
		default:
			if !strings.HasPrefix(branch, "rm_") {
				addToken(branch)
			}
		}
	}

	seen := make(map[string]bool, len(rawTokens))
	out := make([]string, 0, len(rawTokens))
	for _, tok := range rawTokens {
		if !seen[tok] {
			seen[tok] = true
			out = append(out, tok)
		}
	}
	return out
}

func matchesRoomReport(relPath string, tokens []string) bool {
	if len(tokens) == 0 {
		return false
	}
	low := strings.ToLower(relPath)
	for _, tok := range tokens {
		if strings.Contains(low, tok) {
			return true
		}
	}
	return false
}

func reportKindRank(kind string) int {
	switch kind {
	case "html":
		return 0
	case "markdown":
		return 1
	case "json":
		return 2
	case "text":
		return 3
	case "image":
		return 4
	default:
		return 5
	}
}

func sanitizeDownloadName(name, fallback string) string {
	base := filepath.Base(strings.TrimSpace(name))
	replacer := strings.NewReplacer(`"`, "", `\`, "", "\r", "", "\n", "")
	clean := replacer.Replace(base)
	if clean == "" || clean == "." || clean == ".." {
		return fallback
	}
	return clean
}
