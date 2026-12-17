package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	agentink "github.com/mkubasz/agentink"
	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/specflow/syncskills"
)

const folderPickerTimeout = 2 * time.Minute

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
			httpapi.WriteError(w, http.StatusInternalServerError, syncErr)

			return
		}

		resp.SkillsChanged = changed
		resp.Targets = targets

		if inkBin := a.inkBin(); inkBin != "" {
			if _, hookErr := agentsdomain.InstallAgyProjectHooks(proj.Path, inkBin, false); hookErr != nil {
				a.logger.Warn("install project: agy hooks failed", "project", proj.Slug, "err", hookErr)
			} else {
				_ = excludeFromGit(proj.Path, agyHooksPath)
			}
		}
	}

	_ = a.scanner.ScanProject(r.Context(), proj)

	httpapi.WriteJSON(w, http.StatusOK, resp)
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

func syncEmbeddedProjectSkills(projectPath string, agents []string) (int, []string, error) {
	srcFS, err := agentink.EmbeddedSkillsFS()
	if err != nil {
		return 0, nil, err
	}

	res, err := syncskills.Sync(syncskills.Request{
		Source:      srcFS,
		SourceLabel: "embedded",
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
