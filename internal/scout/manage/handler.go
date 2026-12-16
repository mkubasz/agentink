// Package manage is the vertical slice behind Scout equipment management,
// Scholar expedition planning, live Scout launch/tracking, and Markdown report
// persistence/export.
package manage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/scout/domain"
)

// ErrProjectNotFound is returned when an expedition or export references an unknown project slug.
var ErrProjectNotFound = errors.New("scout: project not found")

// ErrLaunchDisabled is returned when live agent launching is not enabled on inkd.
var ErrLaunchDisabled = errors.New("scout: live agent launch is disabled (start inkd with --enable-agent-launch)")

// ErrRuntimeUnavailable is returned when no runtime adapter is configured.
var ErrRuntimeUnavailable = errors.New("scout: runtime unavailable")

// Publisher emits Scout lifecycle events onto the hub event bus.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Projects resolves registered projects by slug.
type Projects interface {
	Get(slug string) (api.Project, error)
}

// Options configures the Scout manage Handler.
type Options struct {
	Bus         Publisher
	Projects    Projects
	Expeditions *domain.Expeditions
	Vault       *domain.EquipmentVault
	Reports     *domain.ReportStore
	Launcher    domain.Launcher
	DataDir     string
	SocketPath  string
	InkBin      string
	Now         func() time.Time
}

// Handler coordinates Scout equipment, Scholar plans, live launches, and reports.
type Handler struct {
	bus         Publisher
	projects    Projects
	expeditions *domain.Expeditions
	vault       *domain.EquipmentVault
	reports     *domain.ReportStore
	launcher    domain.Launcher
	dataDir     string
	socketPath  string
	inkBin      string
	now         func() time.Time
}

// New constructs a Scout manage Handler.
func New(opts Options) *Handler {
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	inkBin := strings.TrimSpace(opts.InkBin)
	if inkBin == "" {
		inkBin = resolveInkBinary()
	}

	return &Handler{
		bus:         opts.Bus,
		projects:    opts.Projects,
		expeditions: opts.Expeditions,
		vault:       opts.Vault,
		reports:     opts.Reports,
		launcher:    opts.Launcher,
		dataDir:     opts.DataDir,
		socketPath:  strings.TrimSpace(opts.SocketPath),
		inkBin:      inkBin,
		now:         now,
	}
}

// resolveInkBinary locates the sibling `ink` binary next to `inkd` (e.g. ./bin/ink)
// or on PATH, falling back to "ink".
func resolveInkBinary() string {
	if exe, err := os.Executable(); err == nil {
		sibling := filepath.Join(filepath.Dir(exe), "ink")
		if st, err := os.Stat(sibling); err == nil && !st.IsDir() {
			return sibling
		}
	}

	if p, err := exec.LookPath("ink"); err == nil {
		return p
	}

	return "ink"
}

// ListEquipment returns all built-in and custom equipment slots with secrets masked.
func (h *Handler) ListEquipment() []api.ScoutEquipmentItem {
	if h.vault == nil {
		return []api.ScoutEquipmentItem{}
	}

	return h.vault.List()
}

// UpsertEquipment updates a built-in equipment slot or creates/updates a custom tool.
func (h *Handler) UpsertEquipment(id string, req api.UpsertScoutEquipmentRequest) (api.ScoutEquipmentItem, error) {
	if h.vault == nil {
		return api.ScoutEquipmentItem{}, domain.ErrEquipmentUnknown
	}

	return h.vault.Upsert(id, req, h.now())
}

// DeleteEquipment removes a custom equipment item.
func (h *Handler) DeleteEquipment(id string) error {
	if h.vault == nil {
		return domain.ErrEquipmentUnknown
	}

	return h.vault.Delete(id)
}

// ListExpeditions returns expeditions matching f sorted newest first.
func (h *Handler) ListExpeditions(f domain.ExpeditionFilter) []api.ScoutExpedition {
	if h.expeditions == nil {
		return []api.ScoutExpedition{}
	}

	return h.expeditions.List(f)
}

// GetExpedition returns one expedition including its saved Markdown report if present.
func (h *Handler) GetExpedition(id string) (api.ScoutExpedition, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutExpedition{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	if h.reports != nil {
		if md, exists, err := h.reports.Load(id); err == nil && exists {
			exp.ReportMarkdown = md
			exp.HasReport = true
		}
	}

	return exp, nil
}

// CreateExpedition creates a Scholar-planned research expedition and optionally
// launches it immediately when AutoStart is true and live launch is available.
func (h *Handler) CreateExpedition(ctx context.Context, req api.CreateScoutExpeditionRequest) (api.ScoutExpedition, error) {
	if slug := strings.TrimSpace(req.Project); slug != "" && h.projects != nil {
		if _, err := h.projects.Get(slug); err != nil {
			return api.ScoutExpedition{}, fmt.Errorf("%w: %s", ErrProjectNotFound, slug)
		}
	}

	var resolvedEquip []api.ScoutEquipmentItem
	if h.vault != nil {
		resolvedEquip, _, _ = h.vault.ResolveLoadout(req.EquipmentIDs)
	}

	now := h.now().UTC()
	id := eventlog.NewID(now)

	dec, err := domain.DecideCreate(id, req, resolvedEquip)
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	if err := h.publish(ctx, streamSlug(dec.Project), id, domain.EventExpeditionCreated, dec); err != nil {
		return api.ScoutExpedition{}, err
	}

	if dec.Sandbox != nil && dec.Sandbox.Enabled && h.dataDir != "" {
		_, _ = h.InitSandbox(ctx, id, api.InitScoutSandboxRequest{
			MarimoPort: dec.Sandbox.MarimoPort,
		})
	}

	if launched, ok := h.tryAutoStart(ctx, dec); ok {
		return launched, nil
	}

	return h.GetExpedition(id)
}

func (h *Handler) tryAutoStart(ctx context.Context, dec domain.ExpeditionCreatedData) (api.ScoutExpedition, bool) {
	if !dec.AutoStart || dec.RuntimeMode != domain.RuntimeModeRex || h.launcher == nil || !h.launcher.Enabled() {
		return api.ScoutExpedition{}, false
	}

	launched, err := h.LaunchExpedition(ctx, dec.ID)
	if err == nil {
		return launched, true
	}

	// Record the launch hint in the expedition journal instead of failing creation.
	_ = h.publish(ctx, streamSlug(dec.Project), dec.ID, domain.EventJournalAppended, domain.JournalAppendedData{
		ID:      dec.ID,
		Actor:   "scholar",
		Message: "Auto-start nie uruchomił jeszcze Zwiadowcy: " + err.Error(),
	})

	return api.ScoutExpedition{}, false
}

// UpdatePlan edits the Scholar's waypoints, objective, scholar note, or equipment loadout.
func (h *Handler) UpdatePlan(ctx context.Context, id string, req api.UpdateScoutPlanRequest) (api.ScoutExpedition, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutExpedition{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	dec, err := domain.DecideUpdatePlan(exp, req)
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	if err := h.publish(ctx, streamSlug(exp.Project), id, domain.EventPlanUpdated, dec); err != nil {
		return api.ScoutExpedition{}, err
	}

	return h.GetExpedition(id)
}

// PreviewExpedition returns the generated Scholar/Scout brief, equipped tool
// summary (no raw secrets), and CLI command preview without launching anything.
func (h *Handler) PreviewExpedition(id string) (api.ScoutPreviewResponse, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutPreviewResponse{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	var (
		equip    []api.ScoutEquipmentItem
		envNames []string
	)

	if h.vault != nil {
		equip, _, envNames = h.vault.ResolveLoadout(exp.EquipmentIDs)
	}

	brief := domain.BuildScoutBrief(exp, equip, h.inkBin)

	tools := make([]string, 0, len(equip))
	for _, eq := range equip {
		tools = append(tools, eq.Name)
	}

	var cmdPreview string

	if h.launcher != nil {
		if preview, err := h.launcher.PreviewCommand(exp.Profile, exp.Model, exp.Effort, brief); err == nil {
			cmdPreview = preview
		}
	}

	return api.ScoutPreviewResponse{
		ExpeditionID:   exp.ID,
		RuntimeMode:    exp.RuntimeMode,
		EquippedTools:  tools,
		EnvVarNames:    envNames,
		CommandPreview: cmdPreview,
		BriefPreview:   brief,
	}, nil
}

// LaunchExpedition dispatches the Scout agent with its resolved equipment env
// vars and Scholar plan.
func (h *Handler) LaunchExpedition(ctx context.Context, id string) (api.ScoutExpedition, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutExpedition{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	if exp.RuntimeMode == domain.RuntimeModeAPI {
		return api.ScoutExpedition{}, domain.ErrAPIRuntimePending
	}

	if h.launcher == nil {
		return api.ScoutExpedition{}, ErrRuntimeUnavailable
	}

	if !h.launcher.Enabled() {
		return api.ScoutExpedition{}, ErrLaunchDisabled
	}

	var (
		equip []api.ScoutEquipmentItem
		env   map[string]string
	)

	if h.vault != nil {
		equip, env, _ = h.vault.ResolveLoadout(exp.EquipmentIDs)
	}

	brief := domain.BuildScoutBrief(exp, equip, h.inkBin)
	cwd := h.resolveWorkdir(exp)
	env = h.attachHubEnv(env)

	res, err := h.launcher.Launch(ctx, domain.ScoutLaunchInput{
		ExpeditionID: exp.ID,
		Project:      exp.Project,
		Cwd:          cwd,
		Profile:      exp.Profile,
		Model:        exp.Model,
		Effort:       exp.Effort,
		Prompt:       brief,
		Env:          env,
		Title:        "Scout · " + exp.Topic,
		Budget:       exp.Budget,
	})
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	err = h.publish(ctx, streamSlug(exp.Project), id, domain.EventExpeditionLaunched, domain.ExpeditionLaunchedData{
		ID:            exp.ID,
		RuntimeMode:   exp.RuntimeMode,
		MissionID:     res.MissionID,
		RuntimeHandle: res.Handle,
		Note:          fmt.Sprintf("Zwiadowca wyruszył (tryb %s, profil %s).", exp.RuntimeMode, firstNonEmpty(exp.Profile, "agy")),
	})
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	return h.GetExpedition(id)
}

// UpdateWaypoint updates one waypoint's status, finding note, and source count.
func (h *Handler) UpdateWaypoint(ctx context.Context, id, wpID string, req api.UpdateScoutWaypointRequest) (api.ScoutExpedition, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutExpedition{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	dec, err := domain.DecideUpdateWaypoint(exp, wpID, req)
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	if err := h.publish(ctx, streamSlug(exp.Project), id, domain.EventWaypointUpdated, dec); err != nil {
		return api.ScoutExpedition{}, err
	}

	return h.GetExpedition(id)
}

// AppendNote appends one Scholar, Scout, or Owner journal entry to the expedition.
func (h *Handler) AppendNote(ctx context.Context, id string, req api.AppendScoutNoteRequest) (api.ScoutExpedition, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutExpedition{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		return api.ScoutExpedition{}, domain.ErrEmptyMessage
	}

	actor := strings.TrimSpace(req.Actor)
	if actor == "" {
		actor = "scout"
	}

	err := h.publish(ctx, streamSlug(exp.Project), id, domain.EventJournalAppended, domain.JournalAppendedData{
		ID:         id,
		Actor:      actor,
		Message:    msg,
		WaypointID: strings.TrimSpace(req.WaypointID),
	})
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	return h.GetExpedition(id)
}

// SaveReport stores the Markdown research report on disk and records ScoutReportSaved.
func (h *Handler) SaveReport(ctx context.Context, id string, req api.SaveScoutReportRequest) (api.ScoutExpedition, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutExpedition{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	if strings.TrimSpace(req.Markdown) == "" {
		return api.ScoutExpedition{}, domain.ErrEmptyReport
	}

	if h.reports != nil {
		if _, err := h.reports.Save(id, req.Markdown); err != nil {
			return api.ScoutExpedition{}, err
		}
	}

	if exp.Sandbox != nil && exp.Sandbox.WorkspaceDir != "" {
		_ = os.WriteFile(filepath.Join(exp.Sandbox.WorkspaceDir, "report.md"), []byte(req.Markdown), 0o600)
	}

	err := h.publish(ctx, streamSlug(exp.Project), id, domain.EventReportSaved, domain.ReportSavedData{
		ID:       id,
		Complete: req.Complete,
		Summary:  strings.TrimSpace(req.Summary),
	})
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	return h.GetExpedition(id)
}

// ExportReport writes a saved expedition report safely into a registered
// project's docs/research/<filename>.md after validating symlink containment.
func (h *Handler) ExportReport(ctx context.Context, id string, req api.ExportScoutReportRequest) (api.ExportScoutReportResponse, error) {
	exp, err := h.GetExpedition(id)
	if err != nil {
		return api.ExportScoutReportResponse{}, err
	}

	if strings.TrimSpace(exp.ReportMarkdown) == "" {
		return api.ExportScoutReportResponse{}, domain.ErrNoReportToExport
	}

	slug := firstNonEmpty(req.Project, exp.Project)
	if slug == "" || h.projects == nil {
		return api.ExportScoutReportResponse{}, fmt.Errorf("%w: target project required", ErrProjectNotFound)
	}

	proj, err := h.projects.Get(slug)
	if err != nil {
		return api.ExportScoutReportResponse{}, fmt.Errorf("%w: %s", ErrProjectNotFound, slug)
	}

	name, err := resolveExportFilename(exp.Topic, req.Filename)
	if err != nil {
		return api.ExportScoutReportResponse{}, err
	}

	relPath := filepath.Join("docs", "research", name)

	fullPath, err := safeProjectExportPath(proj.Path, relPath)
	if err != nil {
		return api.ExportScoutReportResponse{}, err
	}

	if err := os.MkdirAll(filepath.Dir(fullPath), 0o750); err != nil {
		return api.ExportScoutReportResponse{}, fmt.Errorf("scout: mkdir research dir: %w", err)
	}

	if err := os.WriteFile(fullPath, []byte(exp.ReportMarkdown), 0o600); err != nil {
		return api.ExportScoutReportResponse{}, fmt.Errorf("scout: write exported report: %w", err)
	}

	slashRel := filepath.ToSlash(relPath)
	_ = h.publish(ctx, streamSlug(exp.Project), id, domain.EventReportExported, domain.ReportExportedData{
		ID:      id,
		Project: proj.Slug,
		Path:    slashRel,
	})

	return api.ExportScoutReportResponse{
		Project: proj.Slug,
		Path:    slashRel,
	}, nil
}

// FocusExpedition brings the running Scout's Rex pane to the foreground.
func (h *Handler) FocusExpedition(ctx context.Context, id string) (api.FocusMissionResponse, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.FocusMissionResponse{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	if h.launcher == nil || !h.launcher.Enabled() {
		return api.FocusMissionResponse{}, ErrLaunchDisabled
	}

	return h.launcher.Focus(ctx, exp.RuntimeHandle)
}

// SendInputExpedition sends a chat message or single key press directly to the
// running Scout's Rex terminal.
func (h *Handler) SendInputExpedition(ctx context.Context, id string, req api.SendMissionInputRequest) (api.SendMissionInputResponse, error) {
	if h.launcher == nil || !h.launcher.Enabled() {
		return api.SendMissionInputResponse{}, ErrLaunchDisabled
	}

	hasText := strings.TrimSpace(req.Text) != ""
	hasKey := strings.TrimSpace(req.Key) != ""

	if !hasText && !hasKey {
		return api.SendMissionInputResponse{}, domain.ErrEmptyMessage
	}

	if hasText && hasKey {
		return api.SendMissionInputResponse{}, fmt.Errorf("%w: provide either text or key, not both", domain.ErrEmptyMessage)
	}

	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.SendMissionInputResponse{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	if exp.Status != domain.StatusRunning || len(exp.RuntimeHandle) == 0 {
		return api.SendMissionInputResponse{}, domain.ErrExpeditionNotRunning
	}

	if err := h.deliverExpeditionInput(ctx, exp.RuntimeHandle, req, hasKey); err != nil {
		return api.SendMissionInputResponse{}, err
	}

	return api.SendMissionInputResponse{
		MissionID: id,
		Sent:      true,
	}, nil
}

type expeditionKeySender interface {
	SendKey(ctx context.Context, handle map[string]string, key string) error
}

func (h *Handler) deliverExpeditionInput(ctx context.Context, handle map[string]string, req api.SendMissionInputRequest, isKey bool) error {
	if !isKey {
		return h.launcher.SendInput(ctx, handle, req.Text) //nolint:wrapcheck // launcher errors are already named
	}

	ks, ok := h.launcher.(expeditionKeySender)
	if !ok {
		return ErrRuntimeUnavailable
	}

	return ks.SendKey(ctx, handle, req.Key) //nolint:wrapcheck // launcher errors are already named
}

// StopExpedition stops a running Scout and records ScoutExpeditionStopped.
func (h *Handler) StopExpedition(ctx context.Context, id string) (api.ScoutExpedition, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutExpedition{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	if len(exp.RuntimeHandle) > 0 && h.launcher != nil && h.launcher.Enabled() {
		_ = h.launcher.Stop(ctx, exp.RuntimeHandle)
	}

	err := h.publish(ctx, streamSlug(exp.Project), id, domain.EventExpeditionStopped, domain.ExpeditionStoppedData{
		ID:     id,
		Reason: "stopped by owner",
	})
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	return h.GetExpedition(id)
}

// GetSandbox returns the current OpenShell + Python 3.14 + Marimo sandbox status,
// generated CLI commands, and local tooling availability for one expedition.
func (h *Handler) GetSandbox(id string) (api.ScoutSandboxStatus, error) {
	exp, err := h.GetExpedition(id)
	if err != nil {
		return api.ScoutSandboxStatus{}, err
	}

	cfg := *domain.DefaultSandboxConfig(exp.ID, exp.Topic, exp.Sandbox)
	if cfg.WorkspaceDir == "" && h.dataDir != "" {
		if labDir, err := h.sandboxDirFor(exp.ID); err == nil {
			cfg.WorkspaceDir = labDir
			cfg.PolicyPath = filepath.Join(labDir, "openshell-policy.yaml")
			cfg.NotebookPath = filepath.Join(labDir, "notebooks", "research_lab.py")
			cfg.DockerfilePath = filepath.Join(labDir, "Dockerfile")
		}
	}

	return h.buildSandboxStatus(exp.ID, cfg), nil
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

	status := h.buildSandboxStatus(exp.ID, cfg)
	status.Files = files

	return status, nil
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

func (h *Handler) buildSandboxStatus(expID string, cfg api.ScoutSandboxConfig) api.ScoutSandboxStatus {
	var (
		files         []string
		policyPreview string
	)

	if cfg.WorkspaceDir != "" {
		if _, err := os.Stat(cfg.WorkspaceDir); err == nil {
			for _, rel := range []string{
				"Dockerfile",
				"README.md",
				"experiments/__init__.py",
				"experiments/py.typed",
				"notebooks/research_lab.py",
				"openshell-policy.yaml",
				"pyproject.toml",
				"report.md",
				"tests/test_smoke.py",
			} {
				if _, stErr := os.Stat(filepath.Join(cfg.WorkspaceDir, rel)); stErr == nil {
					files = append(files, rel)
				}
			}
		}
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

	return api.ScoutSandboxStatus{
		ExpeditionID:       expID,
		Config:             cfg,
		Commands:           domain.BuildOpenShellCommands(cfg),
		Files:              files,
		PolicyPreview:      policyPreview,
		OpenShellInstalled: hasOpenShell == nil,
		DockerInstalled:    hasDocker == nil,
		UVInstalled:        hasUV == nil,
	}
}

func (h *Handler) resolveWorkdir(exp api.ScoutExpedition) string {
	if exp.Project != "" && h.projects != nil {
		if proj, err := h.projects.Get(exp.Project); err == nil && proj.Path != "" {
			return proj.Path
		}
	}

	if h.dataDir != "" {
		// Use one stable shared workspace (<data>/scouts) so interactive CLIs
		// (agy/claude) do not ask for folder trust on every new expedition ULID.
		dir := filepath.Join(h.dataDir, "scouts")
		_ = os.MkdirAll(dir, 0o700)

		return dir
	}

	cwd, _ := os.Getwd()

	return cwd
}

func (h *Handler) attachHubEnv(env map[string]string) map[string]string {
	if env == nil {
		env = map[string]string{}
	}

	if h.socketPath != "" {
		env["AGENTINK_SOCKET"] = h.socketPath
	}

	if h.inkBin != "" && h.inkBin != "ink" {
		env["AGENTINK_BIN"] = h.inkBin
	}

	return env
}

func (h *Handler) publish(ctx context.Context, project, expeditionID, eventType string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("scout: marshal %s: %w", eventType, err)
	}

	now := h.now().UTC()
	env := eventlog.Envelope{
		ID:            eventlog.NewID(now),
		Type:          eventType,
		At:            now,
		Project:       project,
		Subject:       "scout/" + expeditionID,
		Rev:           1,
		CorrelationID: expeditionID,
		Data:          raw,
	}

	return h.bus.Publish(ctx, env)
}

func streamSlug(project string) string {
	if s := strings.TrimSpace(project); s != "" {
		return s
	}

	return domain.GlobalStreamSlug
}

func firstNonEmpty(a, b string) string {
	if s := strings.TrimSpace(a); s != "" {
		return s
	}

	return strings.TrimSpace(b)
}

func resolveExportFilename(topic, requested string) (string, error) {
	name := strings.TrimSpace(requested)
	if name == "" {
		name = domain.SlugifyTopic(topic) + ".md"
	}

	if !strings.HasSuffix(name, ".md") {
		name += ".md"
	}

	if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") || strings.HasPrefix(name, ".") {
		return "", fmt.Errorf("%w: %q", domain.ErrBadExportPath, name)
	}

	return name, nil
}

func safeProjectExportPath(projectRoot, relPath string) (string, error) {
	realRoot, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return "", fmt.Errorf("scout: resolve project root: %w", err)
	}

	target := filepath.Join(realRoot, relPath)
	parent := filepath.Dir(target)

	// Walk up to the deepest existing ancestor to ensure no symlink escapes realRoot.
	probe := parent
	for {
		if resolved, err := filepath.EvalSymlinks(probe); err == nil {
			rel, relErr := filepath.Rel(realRoot, resolved)
			if relErr != nil || strings.HasPrefix(rel, "..") {
				return "", fmt.Errorf("%w: symlink escapes project root", domain.ErrBadExportPath)
			}

			break
		}

		next := filepath.Dir(probe)
		if next == probe {
			return "", fmt.Errorf("%w: cannot resolve export ancestor", domain.ErrBadExportPath)
		}

		probe = next
	}

	cleanRel, err := filepath.Rel(realRoot, target)
	if err != nil || strings.HasPrefix(cleanRel, "..") {
		return "", fmt.Errorf("%w: escapes project root", domain.ErrBadExportPath)
	}

	return target, nil
}
