// Package installer serves the project install routes: the folder picker, the
// install of the agent hooks and skills, and the workflow-skill sync. It was
// split out of internal/app (INK-53).
package installer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	agentink "github.com/mkubasz/agentink"
	"github.com/mkubasz/agentink/internal/agents/domain/observed"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitworktree"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	projdomain "github.com/mkubasz/agentink/internal/projects/domain"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
	"github.com/mkubasz/agentink/internal/specflow/syncskills"
	"github.com/mkubasz/agentink/internal/specflow/syncworkspace"
)

const folderPickerTimeout = 2 * time.Minute

var (
	errProjectNotFound = errors.New("project or working directory not found")
	safeFilenameRE     = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
)

// Deps are what the Installer reads; internal/app owns them.
type Deps struct {
	Registry *projdomain.Registry
	Scanner  *syncworkspace.Scanner
	Library  *workflowkit.WorkflowLibrary
	InkBin   func() string // the agentink-cli to put in a hook, or empty
	Logger   *slog.Logger
}

// Installer answers the project install routes.
type Installer struct {
	registry    *projdomain.Registry
	scanner     *syncworkspace.Scanner
	workflowLib *workflowkit.WorkflowLibrary
	inkBin      func() string
	logger      *slog.Logger
}

// New builds an empty Installer so its handlers can be mounted before the
// registry and the scanner exist; Attach fills it in.
func New() *Installer { return &Installer{} }

// Attach gives the Installer what it reads, before the first request.
func (in *Installer) Attach(d Deps) {
	in.registry, in.scanner, in.workflowLib, in.inkBin, in.logger = d.Registry, d.Scanner, d.Library, d.InkBin, d.Logger
}

// HandlePickFolder serves POST /v1/system/pick-folder: the native folder picker.
func (in *Installer) HandlePickFolder(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), folderPickerTimeout)
	defer cancel()

	picked, cancelled, err := pickLocalFolder(ctx)
	if err != nil {
		httpapi.WriteError(w, syncErrorStatusCode(err), err)

		return
	}

	if cancelled || strings.TrimSpace(picked) == "" {
		httpapi.WriteJSON(w, http.StatusOK, api.PickFolderResponse{Cancelled: true})

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, inspectProjectFolder(picked))
}

// HandleInstallProject installs the agent hooks and skills into a registered project.
func (in *Installer) HandleInstallProject(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	if slug == "" {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("project slug is required"))

		return
	}

	proj, err := in.registry.Get(slug)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, errProjectNotFound)

		return
	}

	req, err := decodeInstallProjectRequest(r)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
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
		created, mkErr := ensureProjectSpecsDir(proj)
		if mkErr != nil {
			httpapi.WriteError(w, http.StatusInternalServerError, mkErr)

			return
		}

		resp.SpecsDirCreated = created
	}

	if req.SyncSkills {
		changed, targets, syncErr := syncEmbeddedProjectSkills(proj.Path, req.Agents)
		if syncErr != nil {
			httpapi.WriteError(w, syncErrorStatusCode(syncErr), syncErr)

			return
		}

		resp.SkillsChanged = changed
		resp.Targets = targets

		in.installAgyProjectHooks(proj)
	}

	_ = in.scanner.ScanProject(r.Context(), proj)

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

// installAgyProjectHooks is best effort: without the hooks the project still
// works and only misses agy's activity timeline.
func (in *Installer) installAgyProjectHooks(proj api.Project) {
	inkBin := in.inkBin()
	if inkBin == "" {
		return
	}

	if _, err := observed.InstallAgyProjectHooks(proj.Path, inkBin, false); err != nil {
		in.logger.Warn("install project: agy hooks failed", "project", proj.Slug, "err", err)

		return
	}

	_ = gitworktree.Exclude(proj.Path, observed.AgyHooksPath)
}

func decodeInstallProjectRequest(r *http.Request) (api.InstallProjectRequest, error) {
	var req api.InstallProjectRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := httpapi.Decode(r, &req); err != nil {
			return req, err
		}

		return req, nil
	}

	req.SyncSkills = true
	req.CreateSpecsDir = true

	return req, nil
}

func ensureProjectSpecsDir(proj api.Project) (bool, error) {
	specsDir := proj.SpecsDir
	if specsDir == "" {
		specsDir = "docs/specs"
	}

	specsPath := filepath.Join(proj.Path, specsDir)
	if _, statErr := os.Stat(specsPath); !errors.Is(statErr, os.ErrNotExist) {
		return false, nil
	}

	if err := os.MkdirAll(specsPath, 0o750); err != nil {
		return false, fmt.Errorf("create specs dir: %w", err)
	}

	return true, nil
}

// HandleSyncProjectWorkflowSkills writes the workflow skills of a preset or the embedded set into a project.
func (in *Installer) HandleSyncProjectWorkflowSkills(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	if slug == "" {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("project slug is required"))

		return
	}

	proj, err := in.registry.Get(slug)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, errProjectNotFound)

		return
	}

	if strings.TrimSpace(proj.Path) == "" {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("project has no local repository path"))

		return
	}

	var req api.SyncWorkflowSkillsRequest
	if r.Body != nil && r.ContentLength != 0 {
		if decErr := httpapi.Decode(r, &req); decErr != nil {
			httpapi.WriteError(w, http.StatusBadRequest, decErr)

			return
		}
	}

	srcFS, sourceLabel, workflowID, statusCode, resolveErr := in.resolveProjectSkillSyncSource(proj.Path, req)
	if resolveErr != nil {
		httpapi.WriteError(w, statusCode, resolveErr)

		return
	}

	res, err := syncskills.Sync(syncskills.Request{
		Source:      srcFS,
		SourceLabel: sourceLabel,
		Scope:       syncskills.ScopeProject,
		Root:        proj.Path,
		Agents:      req.Agents,
		All:         len(req.Agents) == 0,
		DryRun:      req.DryRun,
	})
	if err != nil {
		httpapi.WriteError(w, syncErrorStatusCode(err), err)

		return
	}

	changed := 0
	targets := make([]string, 0, len(res.Targets))

	for _, t := range res.Targets {
		changed += t.Added + t.Updated
		targets = append(targets, t.Agent)
	}

	_ = in.scanner.ScanProject(r.Context(), proj)

	httpapi.WriteJSON(w, http.StatusOK, api.SyncWorkflowSkillsResponse{
		Project:     proj.Slug,
		WorkflowID:  workflowID,
		Source:      sourceLabel,
		FilesSynced: changed,
		Targets:     targets,
	})
}

func (in *Installer) resolveProjectSkillSyncSource(projectPath string, req api.SyncWorkflowSkillsRequest) (fs.FS, string, string, int, error) {
	baseFS, err := agentink.EmbeddedSkillsFS()
	if err != nil {
		return nil, "", "", http.StatusInternalServerError, err
	}

	if req.Stock {
		return baseFS, "embedded-stock", "spec-flow", http.StatusOK, nil
	}

	if pid := strings.TrimSpace(req.PresetID); pid != "" {
		preset, pErr := in.workflowLib.Get(pid)
		if pErr != nil {
			return nil, "", "", http.StatusNotFound, pErr
		}

		ov, ovErr := syncskills.BuildCustomSkillFS(baseFS, preset.Definition, preset.Content, preset.ContentYAML)
		if ovErr != nil {
			return nil, "", "", http.StatusInternalServerError, ovErr
		}

		return ov, "preset:" + preset.ID, preset.ID, http.StatusOK, nil
	}

	wf, src, content, contentYAML, hasCustom, loadErr := workflowkit.LoadProjectWorkflowBundle(projectPath)
	if loadErr != nil {
		return nil, "", "", http.StatusBadRequest, loadErr
	}

	if src == "file" || hasCustom {
		ov, ovErr := syncskills.BuildCustomSkillFS(baseFS, wf, content, contentYAML)
		if ovErr != nil {
			return nil, "", "", http.StatusInternalServerError, ovErr
		}

		return ov, "project:" + wf.ID, wf.ID, http.StatusOK, nil
	}

	return baseFS, "embedded", wf.ID, http.StatusOK, nil
}

func syncEmbeddedProjectSkills(projectPath string, agents []string) (int, []string, error) {
	baseFS, err := agentink.EmbeddedSkillsFS()
	if err != nil {
		return 0, nil, err
	}

	srcFS := baseFS
	srcLabel := "embedded"

	wf, src, content, contentYAML, hasCustom, loadErr := workflowkit.LoadProjectWorkflowBundle(projectPath)
	if loadErr != nil {
		return 0, nil, fmt.Errorf("load project workflow: %w", loadErr)
	}

	if src == "file" || hasCustom {
		ov, ovErr := syncskills.BuildCustomSkillFS(baseFS, wf, content, contentYAML)
		if ovErr != nil {
			return 0, nil, fmt.Errorf("build custom skills: %w", ovErr)
		}

		srcFS = ov
		srcLabel = "project:" + wf.ID
	}

	res, err := syncskills.Sync(syncskills.Request{
		Source:      srcFS,
		SourceLabel: srcLabel,
		Scope:       syncskills.ScopeProject,
		Root:        projectPath,
		Agents:      agents,
		All:         len(agents) == 0,
	})
	if err != nil {
		return 0, nil, fmt.Errorf("sync skills: %w", err)
	}

	changed := 0
	targets := make([]string, 0, len(res.Targets))

	for _, t := range res.Targets {
		changed += t.Added + t.Updated
		targets = append(targets, t.Agent)
	}

	return changed, targets, nil
}

func syncErrorStatusCode(err error) int {
	switch {
	case errors.Is(err, syncskills.ErrSelfSyncProtected):
		return http.StatusConflict
	case errors.Is(err, workflowkit.ErrInvalidWorkflow), errors.Is(err, workflowkit.ErrInvalidWorkflowContent):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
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
			return runLinuxFolderPicker(ctx, bin, "--file-selection", "--directory", "--title=Select project repository folder")
		}

		if bin, err := exec.LookPath("kdialog"); err == nil {
			return runLinuxFolderPicker(ctx, bin, "--getexistingdirectory")
		}

		return "", false, errors.New("native folder picker unavailable (install zenity or kdialog, or enter path manually)")
	default:
		return "", false, fmt.Errorf("native folder picker is not supported on %s", runtime.GOOS)
	}
}

func runLinuxFolderPicker(ctx context.Context, bin string, args ...string) (string, bool, error) {
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // zenity or kdialog found in PATH, with fixed arguments

	var stderr bytes.Buffer

	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", false, fmt.Errorf("folder picker failed: %w", ctx.Err())
		}

		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return "", true, nil
		}

		if errMsg := strings.TrimSpace(stderr.String()); errMsg != "" {
			return "", false, fmt.Errorf("folder picker failed: %w: %s", err, errMsg)
		}

		return "", false, fmt.Errorf("folder picker failed: %w", err)
	}

	return strings.TrimSpace(string(out)), false, nil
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
