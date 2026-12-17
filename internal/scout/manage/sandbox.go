package manage

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/scout/domain"
)

const (
	maxSandboxFileBytes = 2 << 20 // 2 MiB
	maxSandboxWalkFiles = 200
)

// GetSandbox returns the current OpenShell + Python 3.14 + Marimo sandbox status,
// generated CLI commands, and local tooling availability for one expedition.
func (h *Handler) GetSandbox(id string) (api.ScoutSandboxStatus, error) {
	return h.GetSandboxContext(context.Background(), id)
}

// GetSandboxContext returns sandbox status using ctx for any bounded loopback liveness probe.
func (h *Handler) GetSandboxContext(ctx context.Context, id string) (api.ScoutSandboxStatus, error) {
	exp, err := h.GetExpedition(id)
	if err != nil {
		return api.ScoutSandboxStatus{}, err
	}

	cfg := h.resolvedSandboxConfig(exp)

	return h.buildSandboxStatus(ctx, exp.ID, cfg), nil
}

// InitSandbox scaffolds (or refreshes) the Python 3.14 + uv + uv_build + Marimo +
// NVIDIA OpenShell research lab workspace for one expedition and records
// ScoutSandboxProvisioned on the event log.
func (h *Handler) InitSandbox(ctx context.Context, id string, req api.InitScoutSandboxRequest) (api.ScoutSandboxStatus, error) {
	exp, err := h.GetExpedition(id)
	if err != nil {
		return api.ScoutSandboxStatus{}, err
	}

	labDir, err := h.sandboxDirFor(exp.ID)
	if err != nil {
		return api.ScoutSandboxStatus{}, err
	}

	cfg, files, err := domain.ScaffoldSandboxWorkspace(labDir, exp, req)
	if err != nil {
		return api.ScoutSandboxStatus{}, err
	}

	err = h.publish(ctx, streamSlug(exp.Project), exp.ID, domain.EventSandboxProvisioned, domain.SandboxProvisionedData{
		ID:      exp.ID,
		Sandbox: cfg,
	})
	if err != nil {
		return api.ScoutSandboxStatus{}, err
	}

	status := h.buildSandboxStatus(ctx, exp.ID, cfg)
	if len(status.Files) == 0 {
		status.Files = files
	}

	return status, nil
}

// StartSandbox builds and starts the expedition's Marimo notebook strictly
// inside an isolated NVIDIA OpenShell container (ADR 0015).
func (h *Handler) StartSandbox(ctx context.Context, id string) (api.ScoutSandboxStatus, error) {
	if h.launcher == nil || !h.launcher.Enabled() {
		return api.ScoutSandboxStatus{}, ErrLaunchDisabled
	}

	if h.sandboxRunner == nil {
		return api.ScoutSandboxStatus{}, ErrRuntimeUnavailable
	}

	exp, cfg, err := h.requireReadySandbox(id)
	if err != nil {
		return api.ScoutSandboxStatus{}, err
	}

	if _, err := h.sandboxRunner.Start(ctx, exp.ID, cfg); err != nil {
		return api.ScoutSandboxStatus{}, err
	}

	return h.buildSandboxStatus(ctx, exp.ID, cfg), nil
}

// StopSandbox stops the expedition's OpenShell sandbox container and Marimo port forward.
func (h *Handler) StopSandbox(ctx context.Context, id string) (api.ScoutSandboxStatus, error) {
	if h.launcher == nil || !h.launcher.Enabled() {
		return api.ScoutSandboxStatus{}, ErrLaunchDisabled
	}

	if h.sandboxRunner == nil {
		return api.ScoutSandboxStatus{}, ErrRuntimeUnavailable
	}

	exp, err := h.GetExpedition(id)
	if err != nil {
		return api.ScoutSandboxStatus{}, err
	}

	cfg := h.resolvedSandboxConfig(exp)
	if _, err := h.sandboxRunner.Stop(ctx, exp.ID, cfg); err != nil {
		return api.ScoutSandboxStatus{}, err
	}

	return h.buildSandboxStatus(ctx, exp.ID, cfg), nil
}

// SaveSandboxFile writes a UTF-8 text file strictly inside the expedition's lab
// directory and, when the OpenShell sandbox is running, uploads it into
// /sandbox/<path> so `marimo edit --watch` reloads live.
func (h *Handler) SaveSandboxFile(ctx context.Context, id string, req api.SaveScoutSandboxFileRequest) (api.SaveScoutSandboxFileResponse, error) {
	exp, cfg, err := h.requireReadySandbox(id)
	if err != nil {
		return api.SaveScoutSandboxFileResponse{}, err
	}

	relSlash, fullPath, err := safeSandboxFilePath(cfg.WorkspaceDir, req.Path)
	if err != nil {
		return api.SaveScoutSandboxFileResponse{}, err
	}

	data, err := validateSandboxFileContent(req.Content)
	if err != nil {
		return api.SaveScoutSandboxFileResponse{}, err
	}

	if err := writeSandboxFile(fullPath, data); err != nil {
		return api.SaveScoutSandboxFileResponse{}, err
	}

	resp := api.SaveScoutSandboxFileResponse{
		Path:    relSlash,
		AbsPath: fullPath,
		Bytes:   len(data),
	}
	h.syncSavedFileToRunner(ctx, exp.ID, cfg, &resp)

	return resp, nil
}

func (h *Handler) requireReadySandbox(id string) (api.ScoutExpedition, api.ScoutSandboxConfig, error) {
	exp, err := h.GetExpedition(id)
	if err != nil {
		return api.ScoutExpedition{}, api.ScoutSandboxConfig{}, err
	}

	cfg := h.resolvedSandboxConfig(exp)
	if cfg.Status == "" || cfg.Status == domain.SandboxStatusNone || cfg.WorkspaceDir == "" {
		return api.ScoutExpedition{}, api.ScoutSandboxConfig{}, domain.ErrSandboxNotInitialized
	}

	if _, err := os.Stat(cfg.WorkspaceDir); err != nil {
		return api.ScoutExpedition{}, api.ScoutSandboxConfig{}, domain.ErrSandboxNotInitialized
	}

	return exp, cfg, nil
}

func validateSandboxFileContent(content string) ([]byte, error) {
	data := []byte(content)
	if len(data) > maxSandboxFileBytes {
		return nil, domain.ErrSandboxFileTooLarge
	}

	if bytes.IndexByte(data, 0) >= 0 {
		return nil, domain.ErrSandboxFileBinary
	}

	return data, nil
}

func writeSandboxFile(fullPath string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o750); err != nil {
		return fmt.Errorf("scout: mkdir sandbox file parent: %w", err)
	}

	if err := os.WriteFile(fullPath, data, 0o600); err != nil {
		return fmt.Errorf("scout: write sandbox file: %w", err)
	}

	return nil
}

func (h *Handler) syncSavedFileToRunner(ctx context.Context, expID string, cfg api.ScoutSandboxConfig, resp *api.SaveScoutSandboxFileResponse) {
	if h.sandboxRunner == nil {
		return
	}

	runnerState := h.sandboxRunner.State(expID)
	reachable, _ := h.sandboxRunner.ProbeMarimo(ctx, cfg.MarimoPort)

	if !reachable && runnerState.State != domain.SandboxRunnerRunning {
		return
	}

	if upErr := h.sandboxRunner.UploadFile(ctx, cfg, resp.AbsPath, resp.Path); upErr != nil {
		resp.SyncWarning = upErr.Error()

		return
	}

	resp.SyncedToRunner = true
}

func (h *Handler) resolvedSandboxConfig(exp api.ScoutExpedition) api.ScoutSandboxConfig {
	cfg := *domain.DefaultSandboxConfig(exp.ID, exp.Topic, exp.Sandbox)
	if cfg.WorkspaceDir == "" && h.dataDir != "" {
		if labDir, err := h.sandboxDirFor(exp.ID); err == nil {
			cfg.WorkspaceDir = labDir
			cfg.PolicyPath = filepath.Join(labDir, "openshell-policy.yaml")
			cfg.NotebookPath = filepath.Join(labDir, "notebooks", "research_lab.py")
			cfg.DockerfilePath = filepath.Join(labDir, "Dockerfile")
		}
	}

	return cfg
}

func (h *Handler) sandboxDirFor(id string) (string, error) {
	if id == "" || strings.ContainsAny(id, `/\.`) {
		return "", fmt.Errorf("%w: bad expedition id", domain.ErrExpeditionNotFound)
	}

	root := h.dataDir
	if root == "" {
		root = os.TempDir()
	}

	return filepath.Join(root, "scouts", id, "lab"), nil
}

func (h *Handler) buildSandboxStatus(ctx context.Context, expID string, cfg api.ScoutSandboxConfig) api.ScoutSandboxStatus {
	var (
		files         []string
		policyPreview string
	)

	if cfg.WorkspaceDir != "" {
		files = listSandboxFiles(cfg.WorkspaceDir)
	}

	if cfg.PolicyPath != "" {
		if raw, err := os.ReadFile(cfg.PolicyPath); err == nil {
			policyPreview = string(raw)
		}
	}

	if policyPreview == "" {
		policyPreview = domain.BuildOpenShellPolicy(domain.DefaultSandboxPolicyOptions())
	}

	_, hasOpenShell := exec.LookPath("openshell")
	_, hasDocker := exec.LookPath("docker")
	_, hasUV := exec.LookPath("uv")

	status := api.ScoutSandboxStatus{
		ExpeditionID:       expID,
		Config:             cfg,
		Commands:           domain.BuildOpenShellCommands(cfg),
		Files:              files,
		PolicyPreview:      policyPreview,
		OpenShellInstalled: hasOpenShell == nil,
		DockerInstalled:    hasDocker == nil,
		UVInstalled:        hasUV == nil,
		RunnerState:        domain.SandboxRunnerIdle,
	}

	h.attachRunnerStatus(ctx, expID, cfg, &status)

	return status
}

func (h *Handler) attachRunnerStatus(ctx context.Context, expID string, cfg api.ScoutSandboxConfig, status *api.ScoutSandboxStatus) {
	if h.sandboxRunner == nil {
		return
	}

	rs := h.sandboxRunner.State(expID)
	if rs.State != "" {
		status.RunnerState = rs.State
	}

	status.RunnerError = rs.Error
	status.RunnerUpdatedAt = rs.UpdatedAt

	if cfg.Status != domain.SandboxStatusReady && cfg.Status != domain.SandboxStatusRunning {
		return
	}

	ok, probeErr := h.sandboxRunner.ProbeMarimo(ctx, cfg.MarimoPort)
	status.MarimoReachable = ok

	if !ok {
		status.MarimoProbeError = probeErr

		return
	}

	if status.RunnerState == domain.SandboxRunnerIdle {
		status.RunnerState = domain.SandboxRunnerRunning
	}
}

func listSandboxFiles(workspaceDir string) []string {
	info, err := os.Stat(workspaceDir)
	if err != nil || !info.IsDir() {
		return nil
	}

	skipDirs := map[string]bool{
		".git":          true,
		".venv":         true,
		"__pycache__":   true,
		".pytest_cache": true,
		".ruff_cache":   true,
		".mypy_cache":   true,
	}

	var files []string

	_ = filepath.WalkDir(workspaceDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil //nolint:nilerr // best-effort walk skips unreadable entries
		}

		if p == workspaceDir {
			return nil
		}

		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}

			return nil
		}

		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}

		rel, relErr := filepath.Rel(workspaceDir, p)
		if relErr != nil {
			return nil //nolint:nilerr // skip paths that cannot be made relative
		}

		slash := filepath.ToSlash(rel)
		if strings.HasPrefix(slash, ".dockerignore") {
			return nil
		}

		files = append(files, slash)
		if len(files) >= maxSandboxWalkFiles {
			return filepath.SkipAll
		}

		return nil
	})

	sort.Strings(files)

	return files
}

func safeSandboxFilePath(workspaceDir, rawRel string) (string, string, error) {
	rel, err := cleanSandboxRelPath(rawRel)
	if err != nil {
		return "", "", err
	}

	realRoot, err := filepath.EvalSymlinks(workspaceDir)
	if err != nil {
		return "", "", fmt.Errorf("scout: resolve sandbox root: %w", err)
	}

	target := filepath.Join(realRoot, rel)
	if err := verifySandboxTargetWithinRoot(realRoot, target); err != nil {
		return "", "", err
	}

	return filepath.ToSlash(rel), target, nil
}

func cleanSandboxRelPath(rawRel string) (string, error) {
	cleaned := strings.TrimSpace(strings.ReplaceAll(rawRel, "\\", "/"))
	if cleaned == "" || strings.HasPrefix(cleaned, "/") || strings.Contains(cleaned, "\x00") {
		return "", fmt.Errorf("%w: %q", domain.ErrBadSandboxFilePath, rawRel)
	}

	rel := filepath.Clean(filepath.FromSlash(cleaned))
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%w: %q", domain.ErrBadSandboxFilePath, rawRel)
	}

	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if isForbiddenSandboxSegment(seg) {
			return "", fmt.Errorf("%w: forbidden path segment %q", domain.ErrBadSandboxFilePath, seg)
		}
	}

	return rel, nil
}

func isForbiddenSandboxSegment(seg string) bool {
	switch seg {
	case "", ".", "..", ".git", ".venv":
		return true
	default:
		return false
	}
}

func verifySandboxTargetWithinRoot(realRoot, target string) error {
	if st, err := os.Lstat(target); err == nil {
		if st.Mode()&os.ModeSymlink != 0 || st.IsDir() {
			return fmt.Errorf("%w: target is directory or symlink", domain.ErrBadSandboxFilePath)
		}
	}

	return verifyAncestorWithinRoot(realRoot, filepath.Dir(target), domain.ErrBadSandboxFilePath)
}
