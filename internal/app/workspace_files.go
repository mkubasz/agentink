package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const (
	maxFileViewBytes         = 2 << 20 // 2 MiB
	maxFileSearchResults     = 60
	maxFileSearchWalkEntries = 6000
	gitDiffTimeout           = 3 * time.Second
)

var (
	errPathRequired         = errors.New("path parameter is required")
	errPathOutsideWorkspace = errors.New("path is outside registered projects and mission directories")
	errFileTooLarge         = errors.New("file exceeds 2 MiB preview limit")
	errBinaryFile           = errors.New("binary file cannot be opened in code editor")
	errProjectNotFound      = errors.New("project or working directory not found")
)

func (a *App) workspaceFileRoutes() {
	upload := http.HandlerFunc(a.handleUploadAttachment)
	serveAttach := http.HandlerFunc(a.handleGetAttachment)
	fileContent := http.HandlerFunc(a.handleGetFileContent)
	fileSearch := http.HandlerFunc(a.handleSearchFiles)
	pickFolder := http.HandlerFunc(a.handlePickFolder)
	installProject := http.HandlerFunc(a.handleInstallProject)

	a.mux.Handle("POST /v1/attachments", upload)
	a.mux.Handle("GET /v1/attachments/{id}/{name}", serveAttach)
	a.mux.Handle("GET /v1/files/content", fileContent)
	a.mux.Handle("GET /v1/files/search", fileSearch)
	a.mux.Handle("POST /v1/system/pick-folder", pickFolder)
	a.mux.Handle("POST /v1/projects/{slug}/install", installProject)

	guard := func(h http.Handler) http.Handler { return httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, h) }
	a.webMux.Handle("POST /v1/attachments", guard(upload))
	a.webMux.Handle("GET /v1/attachments/{id}/{name}", guard(serveAttach))
	a.webMux.Handle("GET /v1/files/content", guard(fileContent))
	a.webMux.Handle("GET /v1/files/search", guard(fileSearch))
	a.webMux.Handle("POST /v1/system/pick-folder", guard(pickFolder))
	a.webMux.Handle("POST /v1/projects/{slug}/install", guard(installProject))
}

func (a *App) handleGetFileContent(w http.ResponseWriter, r *http.Request) {
	rawPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if rawPath == "" {
		httpapi.WriteError(w, http.StatusBadRequest, errPathRequired)

		return
	}

	projectSlug := strings.TrimSpace(r.URL.Query().Get("project"))
	wantDiff := r.URL.Query().Get("diff") != "0"

	candidate, err := a.resolveCandidatePath(rawPath, projectSlug)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	realPath, matchedRoot, ok := a.verifyAllowedFilePath(candidate)
	if !ok {
		httpapi.WriteError(w, http.StatusForbidden, errPathOutsideWorkspace)

		return
	}

	info, err := os.Stat(realPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			httpapi.WriteError(w, http.StatusNotFound, err)

			return
		}

		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	if info.IsDir() {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("path refers to a directory"))

		return
	}

	if info.Size() > maxFileViewBytes {
		httpapi.WriteError(w, http.StatusRequestEntityTooLarge, errFileTooLarge)

		return
	}

	data, err := os.ReadFile(realPath) //nolint:gosec // realPath verified within allowed workspace roots
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	if isLikelyBinary(data) {
		httpapi.WriteError(w, http.StatusUnsupportedMediaType, errBinaryFile)

		return
	}

	relPath := ""

	if matchedRoot != "" {
		if rel, relErr := filepath.Rel(matchedRoot, realPath); relErr == nil {
			relPath = filepath.ToSlash(rel)
		}
	}

	content := string(data)
	resp := api.FileContentResponse{
		Path:      realPath,
		RelPath:   relPath,
		Root:      matchedRoot,
		Language:  detectCodeLanguage(realPath),
		Content:   content,
		Size:      info.Size(),
		LineCount: countLines(content),
	}

	if wantDiff {
		if orig, hasDiff := readGitHEADVersion(r.Context(), realPath, content); hasDiff {
			resp.Original = orig
			resp.HasDiff = true
		}
	}

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

func (a *App) handleSearchFiles(w http.ResponseWriter, r *http.Request) {
	projectSlug := strings.TrimSpace(r.URL.Query().Get("project"))
	cwdParam := strings.TrimSpace(r.URL.Query().Get("cwd"))
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))

	limit := 40

	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			limit = min(parsed, maxFileSearchResults)
		}
	}

	root, ok := a.resolveSearchRoot(projectSlug, cwdParam)
	if !ok {
		httpapi.WriteError(w, http.StatusNotFound, errProjectNotFound)

		return
	}

	files := walkSearchFiles(root, query, limit)

	httpapi.WriteJSON(w, http.StatusOK, api.FileSearchResponse{
		Root:  root,
		Files: files,
	})
}

func (a *App) resolveCandidatePath(rawPath, projectSlug string) (string, error) {
	if strings.HasPrefix(rawPath, "file://") {
		parsed, err := url.Parse(rawPath)
		if err != nil {
			return "", fmt.Errorf("invalid file URI: %w", err)
		}

		rawPath = parsed.Path
	}

	if filepath.IsAbs(rawPath) {
		return filepath.Clean(rawPath), nil
	}

	if projectSlug != "" {
		if proj, err := a.registry.Get(projectSlug); err == nil && proj.Path != "" {
			return filepath.Join(proj.Path, rawPath), nil
		}
	}

	for _, proj := range a.registry.List() {
		if proj.Path == "" {
			continue
		}

		joined := filepath.Join(proj.Path, rawPath)
		if _, err := os.Stat(joined); err == nil {
			return joined, nil
		}
	}

	return "", errPathOutsideWorkspace
}

func (a *App) allowedWorkspaceRoots() []string {
	var roots []string

	addRoot := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return
		}

		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			resolved, err = filepath.Abs(dir)
			if err != nil {
				return
			}
		}

		if !slices.Contains(roots, resolved) {
			roots = append(roots, resolved)
		}
	}

	for _, proj := range a.registry.List() {
		addRoot(proj.Path)
	}

	if a.missions != nil {
		for _, m := range a.missions.List(agentsdomain.MissionFilter{}) {
			addRoot(m.Cwd)
		}
	}

	if a.cfg.DataDir != "" {
		addRoot(filepath.Join(a.cfg.DataDir, "attachments"))
		addRoot(filepath.Join(a.cfg.DataDir, "scouts"))
		addRoot(filepath.Join(a.cfg.DataDir, "missions"))
	}

	return roots
}

func (a *App) verifyAllowedFilePath(candidate string) (string, string, bool) {
	realPath, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", "", false
	}

	for _, root := range a.allowedWorkspaceRoots() {
		if pathWithinRoot(realPath, root) {
			return realPath, root, true
		}
	}

	return "", "", false
}

func (a *App) resolveSearchRoot(projectSlug, cwdParam string) (string, bool) {
	if projectSlug != "" {
		if proj, err := a.registry.Get(projectSlug); err == nil && proj.Path != "" {
			if realRoot, err := filepath.EvalSymlinks(proj.Path); err == nil {
				return realRoot, true
			}
		}
	}

	if cwdParam != "" {
		if realCwd, _, ok := a.verifyAllowedFilePath(cwdParam); ok {
			if info, err := os.Stat(realCwd); err == nil && info.IsDir() {
				return realCwd, true
			}
		}
	}

	projects := a.registry.List()
	if len(projects) == 1 && projects[0].Path != "" {
		if realRoot, err := filepath.EvalSymlinks(projects[0].Path); err == nil {
			return realRoot, true
		}
	}

	return "", false
}

func pathWithinRoot(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}

	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func isLikelyBinary(data []byte) bool {
	sample := data
	if len(sample) > 8192 {
		sample = sample[:8192]
	}

	return bytes.IndexByte(sample, 0) >= 0
}

func countLines(s string) int {
	if s == "" {
		return 0
	}

	return strings.Count(s, "\n") + 1
}

func detectCodeLanguage(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "go"
	case ".js", ".mjs", ".cjs":
		return "javascript"
	case ".ts", ".mts", ".cts":
		return "typescript"
	case ".jsx":
		return "jsx"
	case ".tsx":
		return "tsx"
	case ".json", ".jsonl":
		return "json"
	case ".md", ".markdown":
		return "markdown"
	case ".py":
		return "python"
	case ".css":
		return "css"
	case ".html", ".htm":
		return "html"
	case ".yaml", ".yml":
		return "yaml"
	default:
		return "text"
	}
}

func readGitHEADVersion(ctx context.Context, absPath, current string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, gitDiffTimeout)
	defer cancel()

	dir := filepath.Dir(absPath)
	topCmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel")

	topOut, err := topCmd.Output()
	if err != nil {
		return "", false
	}

	repoRoot := strings.TrimSpace(string(topOut))
	if repoRoot == "" {
		return "", false
	}

	realRepoRoot, err := filepath.EvalSymlinks(repoRoot)
	if err == nil {
		repoRoot = realRepoRoot
	}

	rel, err := filepath.Rel(repoRoot, absPath)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", false
	}

	showCmd := exec.CommandContext(ctx, "git", "-C", repoRoot, "show", "HEAD:"+filepath.ToSlash(rel))

	origBytes, err := showCmd.Output()
	if err != nil {
		return "", false
	}

	orig := string(origBytes)
	if orig == current {
		return "", false
	}

	return orig, true
}

func walkSearchFiles(root, query string, limit int) []api.FileSearchItem {
	skipDirs := map[string]bool{
		".git":         true,
		"node_modules": true,
		"vendor":       true,
		".venv":        true,
		"__pycache__":  true,
		".mypy_cache":  true,
		".ruff_cache":  true,
		".data":        true,
		"dist":         true,
		"bin":          true,
		".serena":      true,
		".next":        true,
		"target":       true,
	}

	var (
		exactPrefix []api.FileSearchItem
		contains    []api.FileSearchItem
	)

	scanned := 0

	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		if p == root {
			return nil
		}

		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}

			return nil
		}

		scanned++
		if scanned > maxFileSearchWalkEntries {
			return filepath.SkipAll
		}

		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return nil
		}

		relSlash := filepath.ToSlash(rel)
		lower := strings.ToLower(relSlash)

		if query != "" && !strings.Contains(lower, query) {
			return nil
		}

		item := api.FileSearchItem{Rel: relSlash, Abs: p}
		baseLower := strings.ToLower(d.Name())

		if query != "" && (strings.HasPrefix(baseLower, query) || strings.HasPrefix(lower, query)) {
			exactPrefix = append(exactPrefix, item)
		} else {
			contains = append(contains, item)
		}

		if query == "" && len(contains) >= limit {
			return filepath.SkipAll
		}

		return nil
	})

	out := make([]api.FileSearchItem, 0, min(limit, len(exactPrefix)+len(contains)))

	for _, it := range exactPrefix {
		if len(out) >= limit {
			break
		}

		out = append(out, it)
	}

	for _, it := range contains {
		if len(out) >= limit {
			break
		}

		out = append(out, it)
	}

	return out
}
