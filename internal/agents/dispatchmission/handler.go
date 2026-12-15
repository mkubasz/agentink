// Package dispatchmission is the slice behind mission preview, live agent
// launch, mission listing, and safe Focus/Stop controls (ADR 0013).
package dispatchmission

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	defaultMaxActive  = 4
	postLaunchTimeout = 5 * time.Second
)

// ErrProjectNotFound is returned when the requested project slug is not registered.
var ErrProjectNotFound = errors.New("dispatchmission: project not found")

// Publisher emits mission lifecycle events to the hub event bus.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Projects resolves registered projects by slug.
type Projects interface {
	Get(slug string) (api.Project, error)
}

// Options configures the mission dispatch handler.
type Options struct {
	Bus          Publisher
	Projects     Projects
	Missions     *domain.Missions
	Profiles     *domain.ProfilesCatalog
	Skills       *domain.SkillsCatalog
	Runtime      domain.Runtime
	EnableLaunch bool
	MaxActive    int
	Now          func() time.Time
}

// Handler serves mission preview, launch, list, focus, and stop operations.
type Handler struct {
	bus          Publisher
	projects     Projects
	missions     *domain.Missions
	profiles     *domain.ProfilesCatalog
	skills       *domain.SkillsCatalog
	runtime      domain.Runtime
	enableLaunch bool
	maxActive    int
	now          func() time.Time

	mu sync.Mutex
}

// New constructs a dispatchmission Handler.
func New(opts Options) *Handler {
	profiles := opts.Profiles
	if profiles == nil {
		profiles = domain.DefaultProfilesCatalog()
	}

	skills := opts.Skills
	if skills == nil {
		skills = domain.EmptySkillsCatalog(nil)
	}

	maxActive := opts.MaxActive
	if maxActive <= 0 {
		maxActive = defaultMaxActive
	}

	now := opts.Now
	if now == nil {
		now = time.Now
	}

	return &Handler{
		bus:          opts.Bus,
		projects:     opts.Projects,
		missions:     opts.Missions,
		profiles:     profiles,
		skills:       skills,
		runtime:      opts.Runtime,
		enableLaunch: opts.EnableLaunch,
		maxActive:    maxActive,
		now:          now,
	}
}

// Preview resolves matched skills/docs, warnings, read-first preamble, and CLI
// command preview without launching any subprocess (available even when live
// launch is disabled so Garrison Copy fallback works identically).
func (h *Handler) Preview(projectSlug string, req api.MissionPreviewRequest) (api.MissionPreviewResponse, error) {
	proj, err := h.lookupProject(projectSlug)
	if err != nil {
		return api.MissionPreviewResponse{}, err
	}

	items, warnings, preamble := h.skills.Resolve(domain.SkillMatchContext{
		ProjectPath: proj.Path,
		ProjectType: proj.Type,
		ProjectTags: proj.Tags,
		Workflow:    req.Workflow,
		Tags:        req.Tags,
	})

	fullPrompt := domain.InjectPreamble(preamble, req.Prompt)

	_, argv, _, err := h.profiles.BuildCommand(req.Profile, req.Model, req.Effort, fullPrompt)
	if err != nil {
		return api.MissionPreviewResponse{}, err
	}

	return api.MissionPreviewResponse{
		Preamble:       preamble,
		Items:          items,
		Warnings:       warnings,
		CommandPreview: domain.FormatCommandPreview(argv),
		BriefPreview:   fullPrompt,
	}, nil
}

// Launch validates opt-in, project cwd, profile, skills, idempotency, and
// concurrency cap, then launches a mission via the configured Runtime.
// created is true for a newly spawned mission (201) and false for an idempotency hit (200).
func (h *Handler) Launch(ctx context.Context, projectSlug string, req api.LaunchMissionRequest) (api.MissionView, bool, error) {
	if !h.enableLaunch {
		return api.MissionView{}, false, domain.ErrLaunchDisabled
	}

	proj, err := h.lookupProject(projectSlug)
	if err != nil {
		return api.MissionView{}, false, err
	}

	if strings.TrimSpace(req.Prompt) == "" {
		return api.MissionView{}, false, domain.ErrEmptyPrompt
	}

	if err := domain.ValidateIdempotencyKey(req.IdempotencyKey); err != nil {
		return api.MissionView{}, false, err
	}

	if err := checkProjectDir(proj.Path); err != nil {
		return api.MissionView{}, false, err
	}

	items, _, preamble := h.skills.Resolve(domain.SkillMatchContext{
		ProjectPath: proj.Path,
		ProjectType: proj.Type,
		ProjectTags: proj.Tags,
		Workflow:    req.Workflow,
		Tags:        req.Tags,
	})
	fullPrompt := domain.InjectPreamble(preamble, req.Prompt)

	prof, argv, env, err := h.profiles.BuildCommand(req.Profile, req.Model, req.Effort, fullPrompt)
	if err != nil {
		return api.MissionView{}, false, err
	}

	if h.runtime == nil {
		return api.MissionView{}, false, domain.ErrRuntimeUnavailable
	}

	missionID, existing, dedup, err := h.reserveSlot(ctx, proj, req, prof, items)
	if err != nil {
		return api.MissionView{}, false, err
	}

	if dedup {
		return existing, false, nil
	}

	title := missionWindowTitle(proj.Slug, req.SpecID, prof.ID)

	handle, launchErr := h.runtime.Launch(ctx, domain.LaunchRequest{
		MissionID:      missionID,
		Project:        proj.Slug,
		Cwd:            proj.Path,
		IdempotencyKey: req.IdempotencyKey,
		Command:        argv,
		Env:            env,
		Title:          title,
	})

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	return h.finalizeLaunch(pubCtx, proj.Slug, missionID, handle, launchErr)
}

func (h *Handler) finalizeLaunch(
	pubCtx context.Context,
	project, missionID string,
	handle domain.LaunchHandle,
	launchErr error,
) (api.MissionView, bool, error) {
	if launchErr != nil {
		_ = h.publish(pubCtx, project, missionID, domain.EventMissionFailed, domain.MissionFailedData{
			MissionID: missionID,
			Reason:    launchErr.Error(),
		})

		return api.MissionView{}, false, launchErr
	}

	// If Stop raced while Launch was in flight, close the newly spawned handle immediately
	// so no Rex block is orphaned after sticky MissionStopped.
	if cur, ok := h.missions.Get(missionID); ok && domain.IsTerminalMissionStatus(cur.Status) {
		_ = h.runtime.Stop(pubCtx, handle)

		return cur, false, nil
	}

	if err := h.publish(pubCtx, project, missionID, domain.EventMissionRunning, domain.MissionRunningData{
		MissionID:   missionID,
		RuntimeKind: handle.RuntimeKind,
		Handle:      handle.Data,
	}); err != nil {
		return api.MissionView{}, false, err
	}

	view, _ := h.missions.Get(missionID)
	if domain.IsTerminalMissionStatus(view.Status) {
		_ = h.runtime.Stop(pubCtx, handle)

		return view, false, nil
	}

	return view, true, nil
}

// List returns tracked missions matching f (default limit 50, max 200).
func (h *Handler) List(f domain.MissionFilter) []api.MissionView {
	if h.missions == nil {
		return []api.MissionView{}
	}

	return h.missions.List(f)
}

// Focus focuses an active mission in its runtime (requiring --enable-agent-launch).
func (h *Handler) Focus(ctx context.Context, missionID string) (api.FocusMissionResponse, error) {
	if !h.enableLaunch {
		return api.FocusMissionResponse{}, domain.ErrLaunchDisabled
	}

	m, ok := h.missions.Get(missionID)
	if !ok {
		return api.FocusMissionResponse{}, domain.ErrMissionNotFound
	}

	if m.Status != domain.MissionStatusRunning {
		return api.FocusMissionResponse{}, domain.ErrMissionNotActive
	}

	if h.runtime == nil {
		return api.FocusMissionResponse{}, domain.ErrRuntimeUnavailable
	}

	res, err := h.runtime.Focus(ctx, domain.HandleFromView(m))
	if err != nil {
		return api.FocusMissionResponse{}, err
	}

	return api.FocusMissionResponse{
		Focused:     res.Focused,
		AppSwitched: res.AppSwitched,
		Hint:        res.Hint,
	}, nil
}

// Stop stops a non-terminal mission cleanly via Runtime.Stop and records MissionStopped.
func (h *Handler) Stop(ctx context.Context, missionID string) (api.MissionView, error) {
	if !h.enableLaunch {
		return api.MissionView{}, domain.ErrLaunchDisabled
	}

	m, ok := h.missions.Get(missionID)
	if !ok {
		return api.MissionView{}, domain.ErrMissionNotFound
	}

	if domain.IsTerminalMissionStatus(m.Status) {
		return api.MissionView{}, domain.ErrMissionTerminal
	}

	if len(m.Handle) > 0 {
		if h.runtime == nil {
			return api.MissionView{}, domain.ErrRuntimeUnavailable
		}

		if err := h.runtime.Stop(ctx, domain.HandleFromView(m)); err != nil {
			return api.MissionView{}, err
		}
	}

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	if err := h.publish(pubCtx, m.Project, m.MissionID, domain.EventMissionStopped, domain.MissionStoppedData{
		MissionID: m.MissionID,
		Reason:    "stopped by owner",
	}); err != nil {
		return api.MissionView{}, err
	}

	updated, _ := h.missions.Get(missionID)

	// Symmetric race guard: if Launch published a handle after our initial Get(missionID) saw
	// an empty handle, close that newly attached handle now so no Rex block is orphaned.
	if len(m.Handle) == 0 && len(updated.Handle) > 0 && h.runtime != nil {
		_ = h.runtime.Stop(pubCtx, domain.HandleFromView(updated))
	}

	return updated, nil
}

func (h *Handler) reserveSlot(
	ctx context.Context,
	proj api.Project,
	req api.LaunchMissionRequest,
	prof domain.ProfileConfig,
	items []api.SkillPreviewItem,
) (string, api.MissionView, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if req.IdempotencyKey != "" {
		if existing, ok := h.missions.FindByIdempotencyKey(proj.Slug, req.IdempotencyKey); ok {
			return "", existing, true, nil
		}
	}

	if h.missions.ActiveCount() >= h.maxActive {
		return "", api.MissionView{}, false, fmt.Errorf("%w (max %d)", domain.ErrMaxActiveMissions, h.maxActive)
	}

	now := h.now().UTC()
	id := eventlog.NewID(now)

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	queued := domain.MissionQueuedData{
		MissionID:      id,
		Project:        proj.Slug,
		SpecID:         strings.TrimSpace(req.SpecID),
		Workflow:       strings.TrimSpace(req.Workflow),
		Stage:          strings.TrimSpace(req.Stage),
		Profile:        prof.ID,
		Model:          firstNonEmpty(req.Model, prof.DefaultModel),
		Effort:         firstNonEmpty(req.Effort, prof.DefaultEffort),
		Prompt:         req.Prompt,
		RuntimeKind:    h.runtime.Kind(),
		IdempotencyKey: req.IdempotencyKey,
		SkillItems:     items,
	}

	if err := h.publish(pubCtx, proj.Slug, id, domain.EventMissionQueued, queued); err != nil {
		return "", api.MissionView{}, false, err
	}

	if err := h.publish(pubCtx, proj.Slug, id, domain.EventMissionLaunching, domain.MissionLaunchingData{
		MissionID:   id,
		RuntimeKind: h.runtime.Kind(),
	}); err != nil {
		return "", api.MissionView{}, false, err
	}

	return id, api.MissionView{}, false, nil
}

func (h *Handler) publish(ctx context.Context, project, missionID, eventType string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("dispatchmission: marshal %s: %w", eventType, err)
	}

	now := h.now().UTC()
	env := eventlog.Envelope{
		ID:            eventlog.NewID(now),
		Type:          eventType,
		At:            now,
		Project:       project,
		Subject:       "mission/" + missionID,
		Rev:           1,
		CorrelationID: missionID,
		Data:          raw,
	}

	return h.bus.Publish(ctx, env)
}

func (h *Handler) lookupProject(slug string) (api.Project, error) {
	proj, err := h.projects.Get(slug)
	if err != nil {
		return api.Project{}, fmt.Errorf("%w: %s", ErrProjectNotFound, slug)
	}

	return proj, nil
}

func checkProjectDir(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return domain.ErrInvalidCwd
	}

	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return fmt.Errorf("%w: %q", domain.ErrInvalidCwd, dir)
	}

	return nil
}

func missionWindowTitle(project, specID, profile string) string {
	if specID != "" {
		return fmt.Sprintf("%s · %s (%s)", specID, project, profile)
	}

	return fmt.Sprintf("%s (%s)", project, profile)
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a)
	}

	return strings.TrimSpace(b)
}
