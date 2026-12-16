package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	agentink "github.com/mkubasz/agentink"
	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/specflow/syncskills"
)

const (
	maxAttachmentUploadBytes = 20 << 20 // 20 MiB
	maxFileViewBytes         = 2 << 20  // 2 MiB
	maxFileSearchResults     = 60
	maxFileSearchWalkEntries = 6000
	gitDiffTimeout           = 3 * time.Second
	folderPickerTimeout      = 2 * time.Minute
)

var (
	errInvalidAttachmentName = errors.New("invalid attachment name")
	errPathRequired          = errors.New("path parameter is required")
	errPathOutsideWorkspace  = errors.New("path is outside registered projects and mission directories")
	errFileTooLarge          = errors.New("file exceeds 2 MiB preview limit")
	errBinaryFile            = errors.New("binary file cannot be opened in code editor")
	errAttachmentTooLarge    = errors.New("attachment exceeds 20 MiB limit")
	errMissingFilePart       = errors.New("multipart field 'file' is required")
	errProjectNotFound       = errors.New("project or working directory not found")

	safeFilenameRE = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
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

func (a *App) handleUploadAttachment(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAttachmentUploadBytes+64<<10)

	if err := r.ParseMultipartForm(4 << 20); err != nil {
		if strings.Contains(err.Error(), "request body too large") {
			httpapi.WriteError(w, http.StatusRequestEntityTooLarge, errAttachmentTooLarge)

			return
		}

		httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("parse multipart upload: %w", err))

		return
	}

	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	src, hdr, err := r.FormFile("file")
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, errMissingFilePart)

		return
	}

	defer func() { _ = src.Close() }()

	data, err := io.ReadAll(io.LimitReader(src, maxAttachmentUploadBytes+1))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("read upload: %w", err))

		return
	}

	if len(data) > maxAttachmentUploadBytes {
		httpapi.WriteError(w, http.StatusRequestEntityTooLarge, errAttachmentTooLarge)

		return
	}

	detectedType := detectAttachmentType(data, hdr.Filename, hdr.Header.Get("Content-Type"))
	safeName := sanitizeAttachmentName(hdr.Filename, detectedType)
	id := eventlog.NewID(time.Now())

	dir := filepath.Join(a.cfg.DataDir, "attachments", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, fmt.Errorf("create attachment dir: %w", err))

		return
	}

	dstPath := filepath.Join(dir, safeName)
	if err := os.WriteFile(dstPath, data, 0o600); err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, fmt.Errorf("write attachment: %w", err))

		return
	}

	absPath, err := filepath.Abs(dstPath)
	if err != nil {
		absPath = dstPath
	}

	httpapi.WriteJSON(w, http.StatusCreated, api.AttachmentResponse{
		ID:          id,
		Name:        safeName,
		Path:        absPath,
		URL:         fmt.Sprintf("/v1/attachments/%s/%s", url.PathEscape(id), url.PathEscape(safeName)),
		ContentType: detectedType,
		Size:        int64(len(data)),
		IsImage:     isSafeInlineImage(detectedType),
	})
}

func (a *App) handleGetAttachment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")

	if !activitylog.ValidID(id) || !isSafeStoredFilename(name) {
		httpapi.WriteError(w, http.StatusBadRequest, errInvalidAttachmentName)

		return
	}

	root := filepath.Join(a.cfg.DataDir, "attachments")
	target := filepath.Join(root, id, name)

	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		http.NotFound(w, r)

		return
	}

	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil || !pathWithinRoot(realTarget, realRoot) {
		http.NotFound(w, r)

		return
	}

	data, err := os.ReadFile(realTarget) //nolint:gosec // realTarget verified strictly within realRoot
	if err != nil {
		http.NotFound(w, r)

		return
	}

	ct := detectAttachmentType(data, name, "")

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'none'; script-src 'none'")
	w.Header().Set("Cache-Control", "private, max-age=3600")

	if isSafeInlineImage(ct) {
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", name))
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data) //nolint:gosec // sandboxed local attachment with strict CSP and safe MIME handling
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

func detectAttachmentType(data []byte, filename, headerType string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	sniffed := strings.ToLower(http.DetectContentType(data))

	// Never trust client Content-Type for HTML/SVG; prefer safe sniffed image types.
	if isSafeInlineImage(sniffed) {
		return sniffed
	}

	if ext != "" {
		if byExt := strings.ToLower(mime.TypeByExtension(ext)); byExt != "" {
			if idx := strings.Index(byExt, ";"); idx > 0 {
				byExt = strings.TrimSpace(byExt[:idx])
			}

			if isSafeInlineImage(byExt) && strings.HasPrefix(sniffed, "image/") {
				return byExt
			}

			if byExt != "" && byExt != "text/html" && byExt != "image/svg+xml" {
				return byExt
			}
		}
	}

	if headerType != "" {
		if idx := strings.Index(headerType, ";"); idx > 0 {
			headerType = strings.TrimSpace(headerType[:idx])
		}

		if isSafeInlineImage(strings.ToLower(headerType)) && strings.HasPrefix(sniffed, "image/") {
			return strings.ToLower(headerType)
		}
	}

	return sniffed
}

func isSafeInlineImage(ct string) bool {
	switch ct {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}

func sanitizeAttachmentName(rawName, contentType string) string {
	base := filepath.Base(strings.TrimSpace(rawName))
	if base == "" || base == "." || base == "/" || base == ".." {
		base = "attachment"
	}

	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	stem = strings.Trim(safeFilenameRE.ReplaceAllString(stem, "-"), "-.")
	ext = strings.ToLower(safeFilenameRE.ReplaceAllString(ext, ""))

	if stem == "" {
		if isSafeInlineImage(contentType) {
			stem = "screenshot"
		} else {
			stem = "attachment"
		}
	}

	if len(stem) > 80 {
		stem = stem[:80]
	}

	if ext == "" || ext == "." {
		switch contentType {
		case "image/png":
			ext = ".png"
		case "image/jpeg":
			ext = ".jpg"
		case "image/webp":
			ext = ".webp"
		case "image/gif":
			ext = ".gif"
		case "application/pdf":
			ext = ".pdf"
		case "application/json":
			ext = ".json"
		case "text/plain":
			ext = ".txt"
		default:
			ext = ".bin"
		}
	}

	return stem + ext
}

func isSafeStoredFilename(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}

	if filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
		return false
	}

	return !safeFilenameRE.MatchString(name)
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
		".git":          true,
		"node_modules":  true,
		"vendor":        true,
		".venv":         true,
		"__pycache__":   true,
		".mypy_cache":   true,
		".ruff_cache":   true,
		".data":         true,
		"dist":          true,
		"bin":           true,
		".serena":       true,
		".next":         true,
		"target":        true,
	}

	var exactPrefix []api.FileSearchItem
	var contains []api.FileSearchItem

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

func (a *App) handlePickFolder(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), folderPickerTimeout)
	defer cancel()

	picked, cancelled, err := pickLocalFolder(ctx)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	if cancelled || strings.TrimSpace(picked) == "" {
		httpapi.WriteJSON(w, http.StatusOK, api.PickFolderResponse{Cancelled: true})

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, inspectProjectFolder(picked))
}

func (a *App) handleInstallProject(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	if slug == "" {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("project slug is required"))

		return
	}

	proj, err := a.registry.Get(slug)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, errProjectNotFound)

		return
	}

	var req api.InstallProjectRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := httpapi.Decode(r, &req); err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, err)

			return
		}
	} else {
		req.SyncSkills = true
		req.CreateSpecsDir = true
	}

	info, err := os.Stat(proj.Path)
	if err != nil || !info.IsDir() {
		httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("project directory does not exist: %s", proj.Path))

		return
	}

	resp := api.InstallProjectResponse{
		Project: proj.Slug,
		Path:    proj.Path,
	}

	if req.CreateSpecsDir {
		specsDir := proj.SpecsDir
		if specsDir == "" {
			specsDir = "docs/specs"
		}

		specsPath := filepath.Join(proj.Path, specsDir)
		if _, statErr := os.Stat(specsPath); errors.Is(statErr, os.ErrNotExist) {
			if mkErr := os.MkdirAll(specsPath, 0o750); mkErr != nil {
				httpapi.WriteError(w, http.StatusInternalServerError, fmt.Errorf("create specs dir: %w", mkErr))

				return
			}

			resp.SpecsDirCreated = true
		}
	}

	if req.SyncSkills {
		srcFS, fsErr := agentink.EmbeddedSkillsFS()
		if fsErr != nil {
			httpapi.WriteError(w, http.StatusInternalServerError, fsErr)

			return
		}

		syncReq := syncskills.Request{
			Source:      srcFS,
			SourceLabel: "embedded",
			Scope:       syncskills.ScopeProject,
			Root:        proj.Path,
			Agents:      req.Agents,
			All:         len(req.Agents) == 0,
		}

		res, syncErr := syncskills.Sync(syncReq)
		if syncErr != nil {
			httpapi.WriteError(w, http.StatusInternalServerError, fmt.Errorf("sync skills: %w", syncErr))

			return
		}

		for _, t := range res.Targets {
			resp.SkillsChanged += t.Added + t.Updated
			resp.Targets = append(resp.Targets, t.Agent)
		}
	}

	_ = a.scanner.ScanProject(r.Context(), proj)

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

func pickLocalFolder(ctx context.Context) (string, bool, error) {
	switch runtime.GOOS {
	case "darwin":
		cmd := exec.CommandContext(ctx, "osascript", "-e", `POSIX path of (choose folder with prompt "Select project repository folder")`)

		out, err := cmd.CombinedOutput()
		if err != nil {
			msg := strings.ToLower(string(out))
			if strings.Contains(msg, "user canceled") || strings.Contains(msg, "-128") {
				return "", true, nil
			}

			return "", false, fmt.Errorf("folder picker failed: %w", err)
		}

		return strings.TrimRight(strings.TrimSpace(string(out)), "/"), false, nil
	case "linux":
		if bin, err := exec.LookPath("zenity"); err == nil {
			cmd := exec.CommandContext(ctx, bin, "--file-selection", "--directory", "--title=Select project repository folder")

			out, err := cmd.Output()
			if err != nil {
				return "", true, nil
			}

			return strings.TrimSpace(string(out)), false, nil
		}

		if bin, err := exec.LookPath("kdialog"); err == nil {
			cmd := exec.CommandContext(ctx, bin, "--getexistingdirectory")

			out, err := cmd.Output()
			if err != nil {
				return "", true, nil
			}

			return strings.TrimSpace(string(out)), false, nil
		}

		return "", false, errors.New("native folder picker unavailable (install zenity or kdialog, or enter path manually)")
	default:
		return "", false, fmt.Errorf("native folder picker is not supported on %s", runtime.GOOS)
	}
}

func inspectProjectFolder(dir string) api.PickFolderResponse {
	clean := filepath.Clean(dir)
	base := filepath.Base(clean)
	slug := strings.ToLower(strings.Trim(safeFilenameRE.ReplaceAllString(base, "-"), "-."))
	slug = strings.ReplaceAll(slug, ".", "-")
	if slug == "" {
		slug = "project"
	}

	exists := func(rel string) bool {
		_, err := os.Stat(filepath.Join(clean, rel))

		return err == nil
	}

	projType := ""

	switch {
	case exists("go.mod"):
		projType = "go"
	case exists("Cargo.toml"):
		projType = "rust"
	case exists("pyproject.toml") || exists("requirements.txt"):
		projType = "python"
	case exists("package.json"):
		projType = "web"
	}

	specsDir := "docs/specs"
	if exists("specs") && !exists("docs/specs") {
		specsDir = "specs"
	}

	return api.PickFolderResponse{
		Path:     clean,
		Name:     base,
		Slug:     slug,
		Type:     projType,
		SpecsDir: specsDir,
		IsGit:    exists(".git"),
	}
}
