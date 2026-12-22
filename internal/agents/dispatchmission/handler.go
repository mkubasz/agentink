// Package dispatchmission is the slice behind mission preview, live agent
// launch, mission listing, and safe Focus/Stop controls (ADR 0013).
package dispatchmission

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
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

// Projects are the registered ones.
type Projects interface {
	Get(slug string) (api.Project, error)
	List() []api.Project
}

// Options configures the mission dispatch handler.
type Options struct {
	Bus               Publisher
	Projects          Projects
	Missions          *domain.Missions
	Profiles          *domain.ProfilesCatalog
	Skills            *domain.SkillsCatalog
	Runtime           domain.Runtime
	EnableLaunch      bool
	MaxActive         int
	MaxActiveFn       func() int
	QueueEnabled      bool
	MaxQueueSize      int
	LaunchConcurrency int
	DataDir           string
	Now               func() time.Time
	// Modules describes the project's marked modules for the prompt; nil adds
	// nothing.
	Modules func(ctx context.Context, project string) domain.ModuleContext
	// Hosts launches missions on registered machines; nil refuses them.
	Hosts *Hosts
	// AskEvery is how often Rex is asked again while a mission waits for its word;
	// zero means 30 s.
	AskEvery time.Duration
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
	maxActiveFn  func() int
	queueEnabled bool
	maxQueueSize int
	launchSem    chan struct{}
	dataDir      string
	now          func() time.Time
	modules      func(ctx context.Context, project string) domain.ModuleContext
	hosts        *Hosts
	folders      folders
	askEvery     time.Duration

	hostMu         sync.Mutex // one decision about a mission on a machine at a time
	mu             sync.Mutex
	closed         bool
	queue          []queuedMission
	opening        map[string]string // missions that Rex opens a pane for, to their directories
	answered       bool              // by Rex, since the hub started
	dispatchNotify chan struct{}     // nil when the queue does not run
	askNotify      chan struct{}
	cancel         context.CancelFunc
	closeOnce      sync.Once
	wg             sync.WaitGroup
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

	maxQueueSize := opts.MaxQueueSize
	if maxQueueSize <= 0 {
		maxQueueSize = defaultMaxQueueSize
	}

	launchConc := opts.LaunchConcurrency
	if launchConc <= 0 {
		launchConc = defaultLaunchConcurrency
	}

	now := opts.Now
	if now == nil {
		now = time.Now
	}

	h := &Handler{
		bus:          opts.Bus,
		projects:     opts.Projects,
		missions:     opts.Missions,
		profiles:     profiles,
		skills:       skills,
		runtime:      opts.Runtime,
		enableLaunch: opts.EnableLaunch,
		maxActive:    maxActive,
		maxActiveFn:  opts.MaxActiveFn,
		queueEnabled: opts.QueueEnabled,
		maxQueueSize: maxQueueSize,
		launchSem:    make(chan struct{}, launchConc),
		dataDir:      opts.DataDir,
		now:          now,
		modules:      opts.Modules,
		hosts:        opts.Hosts,
		folders:      folders{projects: opts.Projects, dataDir: opts.DataDir},
		opening:      map[string]string{},
		askEvery:     cmp.Or(opts.AskEvery, defaultAskEvery),
	}

	if opts.QueueEnabled && opts.EnableLaunch && opts.Runtime != nil {
		ctx, cancel := context.WithCancel(context.Background())
		h.cancel = cancel
		h.dispatchNotify = make(chan struct{}, 1)
		h.askNotify = make(chan struct{}, 1)
		h.wg.Add(1)

		go h.dispatchLoop(ctx)

		h.wg.Go(func() { h.askLoop(ctx) })
	}

	return h
}

// Preview resolves matched skills/docs, warnings, read-first preamble, and CLI
// command preview without launching any subprocess (available even when live
// launch is disabled so Garrison Copy fallback works identically).
// When projectSlug is empty, the mission runs standalone (global) using req.Cwd
// or the default <dataDir>/missions directory.
func (h *Handler) Preview(ctx context.Context, projectSlug string, req api.MissionPreviewRequest) (api.MissionPreviewResponse, error) {
	if req.Host != "" {
		return h.previewOnHost(ctx, firstNonEmpty(projectSlug, req.Project), req)
	}

	proj, cwd, err := h.resolveTarget(firstNonEmpty(projectSlug, req.Project), req.Cwd, false)
	if err != nil {
		return api.MissionPreviewResponse{}, err
	}

	order := domain.MissionQueuedData{
		Cwd: cwd, SpecID: req.SpecID, Workflow: req.Workflow, Tags: req.Tags, Prompt: req.Prompt,
		Profile: req.Profile, Model: req.Model, Effort: req.Effort, SkipPermissions: req.SkipPermissions,
	}

	c, err := h.compose(ctx, proj, order)
	if err != nil {
		return api.MissionPreviewResponse{}, err
	}

	return api.MissionPreviewResponse{
		Preamble:       c.preamble,
		Items:          c.items,
		Warnings:       c.warnings,
		CommandPreview: domain.FormatCommandPreview(domain.ObservedArgv(h.runtime, c.launch.Command)),
		BriefPreview:   c.prompt,
		Cwd:            cwd,
		Worktree:       h.previewWorktree(ctx, order, req.Worktree),
	}, nil
}

// Launch validates opt-in, target cwd, profile, skills, idempotency, and
// concurrency cap, then launches a mission via the configured Runtime.
// When projectSlug is empty, the mission launches standalone (global) in req.Cwd
// or <dataDir>/missions.
// created is true for a newly spawned mission (201) and false for an idempotency hit (200).
func (h *Handler) Launch(ctx context.Context, projectSlug string, req api.LaunchMissionRequest) (api.MissionView, bool, error) {
	if !h.enableLaunch {
		return api.MissionView{}, false, domain.ErrLaunchDisabled
	}

	if req.Host != "" {
		return h.launchOnHost(ctx, firstNonEmpty(projectSlug, req.Project), req)
	}

	proj, cwd, err := h.resolveTarget(firstNonEmpty(projectSlug, req.Project), req.Cwd, true)
	if err != nil {
		return api.MissionView{}, false, err
	}

	if strings.TrimSpace(req.Prompt) == "" {
		return api.MissionView{}, false, domain.ErrEmptyPrompt
	}

	if err := domain.ValidateIdempotencyKey(req.IdempotencyKey); err != nil {
		return api.MissionView{}, false, err
	}

	if err := checkProjectDir(cwd); err != nil {
		return api.MissionView{}, false, err
	}

	order := domain.MissionQueuedData{
		MissionID:       eventlog.NewID(h.now().UTC()),
		Project:         proj.Slug,
		Cwd:             cwd,
		SpecID:          strings.TrimSpace(req.SpecID),
		Workflow:        strings.TrimSpace(req.Workflow),
		Stage:           strings.TrimSpace(req.Stage),
		Profile:         req.Profile,
		Model:           req.Model,
		Effort:          req.Effort,
		Prompt:          req.Prompt,
		IdempotencyKey:  req.IdempotencyKey,
		Tags:            req.Tags,
		SkipPermissions: req.SkipPermissions,
		ShareFolder:     req.ShareFolder,
	}

	return h.launchHere(ctx, proj, order, req.Worktree)
}

// launchHere launches what was asked for on this machine, or lets it wait.
func (h *Handler) launchHere(ctx context.Context, proj api.Project, order domain.MissionQueuedData, worktree bool) (api.MissionView, bool, error) {
	if worktree {
		planned, err := h.planWorktree(ctx, order)
		if err != nil {
			return api.MissionView{}, false, err
		}

		order = order.Requeued(planned)
	}

	c, err := h.compose(ctx, proj, order)
	if err != nil {
		return api.MissionView{}, false, err
	}

	if h.runtime == nil {
		return api.MissionView{}, false, domain.ErrRuntimeUnavailable
	}

	order.RuntimeKind, order.SkillItems = h.runtime.Kind(), c.items
	order.Profile = c.profile.ID
	order.Model = firstNonEmpty(order.Model, c.profile.DefaultModel)
	order.Effort = firstNonEmpty(order.Effort, c.profile.DefaultEffort)

	start, err := startOf(ctx, order) // before the lock: git may take its time
	if err != nil {
		return api.MissionView{}, false, err
	}

	existing, dedup, queuedOnly, err := h.reserveSlot(ctx, order, start)
	if err != nil {
		return api.MissionView{}, false, err
	}

	if dedup || queuedOnly {
		return h.shown(existing.MissionID), queuedOnly, nil
	}

	return h.launchImmediate(ctx, turn{order: order, launch: c.launch, start: start})
}

// composed is the launch of a mission, ready for Rex, and what it was made from.
type composed struct {
	launch           domain.LaunchRequest
	profile          domain.ProfileConfig
	preamble, prompt string
	items            []api.SkillPreviewItem
	warnings         []string
}

// compose makes the launch that was asked for out of the profile, the skills and the
// module map as they are now.
func (h *Handler) compose(ctx context.Context, proj api.Project, order domain.MissionQueuedData) (composed, error) {
	prof, err := h.profiles.Get(order.Profile)
	if err != nil {
		return composed{}, err
	}

	items, warnings, preamble := h.skills.Resolve(domain.SkillMatchContext{
		ProjectPath: order.Home(), // a directory of its own may not be made yet
		ProjectType: proj.Type,
		ProjectTags: proj.Tags,
		Workflow:    order.Workflow,
		Tags:        order.Tags,
	})

	preamble, prompt, moduleWarnings := h.composePrompt(ctx, prof, preamble, domain.MissionProtocolContext{
		ProjectName: proj.Name,
		ProjectSlug: proj.Slug,
		Cwd:         order.Cwd,
		SpecsDir:    proj.SpecsDir,
		SpecID:      order.SpecID,
		Workflow:    order.Workflow,
	}, order.Prompt)

	prof, argv, env, err := h.profiles.BuildCommandWithOptions(order.Profile, order.Model, order.Effort, prompt, domain.CommandOptions{
		SkipPermissions: order.SkipPermissions,
	})
	if err != nil {
		return composed{}, err
	}

	return composed{
		launch: domain.LaunchRequest{
			MissionID:      order.MissionID,
			Project:        domain.StreamProject(proj.Slug),
			Cwd:            order.Cwd,
			IdempotencyKey: order.IdempotencyKey,
			Command:        argv,
			Env:            env,
			Title:          missionWindowTitle(proj.Slug, order.SpecID, prof.ID),
		},
		profile:  prof,
		preamble: preamble,
		prompt:   prompt,
		items:    items,
		warnings: append(warnings, moduleWarnings...),
	}, nil
}

// composePrompt puts the mission protocol and the module block in front of
// prompt. A block that would push the prompt over its limit loses the other
// projects' details first and then goes entirely, so the map never costs a
// launch; the warnings say what was left out.
func (h *Handler) composePrompt(
	ctx context.Context,
	prof domain.ProfileConfig,
	skillPreamble string,
	protocol domain.MissionProtocolContext,
	prompt string,
) (string, string, []string) {
	if domain.AgentOf([]string{prof.Binary}) == "" {
		return skillPreamble, domain.InjectPreamble(skillPreamble, prompt), nil
	}

	var mods domain.ModuleContext
	if h.modules != nil && protocol.ProjectSlug != "" {
		mods = h.modules(ctx, protocol.ProjectSlug)
	}

	steps := []struct{ block, warning string }{
		{mods.Full, ""},
		{mods.Brief, "module map: the prompt is long, so the details of other projects were left out"},
		{"", "module map: left out, the prompt has no room for it"},
	}

	var preamble, full string

	warnings := slices.Clone(mods.Warnings)

	for _, step := range steps {
		protocol.Modules = step.block
		preamble = domain.ComposeMissionContextPreamble(skillPreamble, protocol)
		full = domain.InjectPreamble(preamble, prompt)

		if len(full) <= domain.MaxPromptBytes || step.block == "" {
			if step.warning != "" && mods.Full != "" {
				warnings = append(warnings, step.warning)
			}

			break
		}
	}

	return preamble, full, warnings
}

func (h *Handler) launchImmediate(ctx context.Context, t turn) (api.MissionView, bool, error) {
	project, missionID := t.launch.Project, t.launch.MissionID
	defer h.opened(missionID)

	select {
	case h.launchSem <- struct{}{}:
	case <-ctx.Done():
		pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
		defer cancel()

		return h.finalizeLaunch(pubCtx, project, missionID, domain.LaunchHandle{}, ctx.Err())
	}

	defer func() { <-h.launchSem }()

	handle, launchErr := h.open(ctx, t)

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	return h.finalizeLaunch(pubCtx, project, missionID, handle, launchErr)
}

func (h *Handler) finalizeLaunch(
	pubCtx context.Context,
	project, missionID string,
	handle domain.LaunchHandle,
	launchErr error,
) (api.MissionView, bool, error) {
	cur, hasCur := h.missions.Get(missionID)
	outcome := domain.DecideLaunchOutcome(missionID, cur, hasCur, handle, launchErr)

	if launchErr != nil {
		if outcome.EmitFailed {
			_ = h.publish(pubCtx, project, missionID, domain.EventMissionFailed, outcome.Failed)
		}

		// A stop may have come just before this failure was written.
		if outcome.ConfirmEnd {
			_ = h.confirmEnd(pubCtx, missionID, domain.EndConfirmedByRex)
		}

		return api.MissionView{}, false, launchErr
	}

	// If Stop raced while Launch was in flight, close the newly spawned handle immediately
	// so no Rex block is orphaned after sticky MissionStopped.
	if outcome.CloseOrphanHandle {
		h.closeLate(pubCtx, project, missionID, handle)

		cur, _ = h.missions.Get(missionID)

		return cur, false, nil
	}

	if err := h.publish(pubCtx, project, missionID, domain.EventMissionRunning, outcome.Running); err != nil {
		return api.MissionView{}, false, h.undoLaunch(pubCtx, project, missionID, handle, err)
	}

	view, _ := h.missions.Get(missionID)
	if domain.IsTerminalMissionStatus(view.Status) {
		h.closeLate(pubCtx, project, missionID, handle)

		view, _ = h.missions.Get(missionID)

		return view, false, nil
	}

	return view, true, nil
}

// undoLaunch closes the pane of a mission whose start could not be written down: no
// one could stop its agent, or ask Rex about it.
func (h *Handler) undoLaunch(ctx context.Context, project, missionID string, handle domain.LaunchHandle, writeErr error) error {
	stopErr := h.runtime.Stop(ctx, handle)

	failErr := h.publish(ctx, project, missionID, domain.EventMissionFailed, domain.MissionFailedData{
		MissionID: missionID, Reason: writeErr.Error(), EndUnconfirmed: stopErr != nil,
	})
	h.lateEnd(ctx, project, missionID, handle, stopErr)

	return errors.Join(writeErr, stopErr, failErr)
}

// List returns tracked missions matching f (default limit 50, max 200).
func (h *Handler) List(f domain.MissionFilter) []api.MissionView {
	if h.missions == nil {
		return []api.MissionView{}
	}

	rows := h.missions.List(f)
	h.showWaits(rows)

	if h.hosts == nil || h.hosts.BranchView == nil {
		return rows
	}

	for i, m := range rows {
		if m.Host != "" && m.Origin != domain.OriginTerminal {
			b := h.hosts.BranchView(m.Project, m.SpecID, m.MissionID)
			rows[i].Branch = &b
		}
	}

	return rows
}

// Focus shows the window of a running mission, or of an ended one whose agent may still
// run (requiring --enable-agent-launch).
func (h *Handler) Focus(ctx context.Context, missionID string) (api.FocusMissionResponse, error) {
	if !h.enableLaunch {
		return api.FocusMissionResponse{}, domain.ErrLaunchDisabled
	}

	m, ok := h.missions.Get(missionID)
	if !ok {
		return api.FocusMissionResponse{}, domain.ErrMissionNotFound
	}

	if m.Status != domain.MissionStatusRunning && (!m.EndUnconfirmed || len(m.Handle) == 0) {
		return api.FocusMissionResponse{}, domain.ErrMissionNotActive
	}

	rt := h.runtimeOf(m)
	if rt == nil {
		return api.FocusMissionResponse{}, domain.ErrRuntimeUnavailable
	}

	res, err := rt.Focus(ctx, domain.HandleFromView(m))
	if err != nil {
		return api.FocusMissionResponse{}, err
	}

	return api.FocusMissionResponse{
		Focused:     res.Focused,
		AppSwitched: res.AppSwitched,
		Hint:        res.Hint,
	}, nil
}

// SendInput sends a chat message or single allowlisted key press directly to an
// active mission's interactive terminal via its runtime (requiring --enable-agent-launch).
func (h *Handler) SendInput(ctx context.Context, missionID string, req api.SendMissionInputRequest) (api.SendMissionInputResponse, error) {
	if !h.enableLaunch {
		return api.SendMissionInputResponse{}, domain.ErrLaunchDisabled
	}

	m, ok := h.missions.Get(missionID)
	if !ok {
		if _, _, err := normalizeSendInputReq(req, domain.ProfileConfig{}); err != nil {
			return api.SendMissionInputResponse{}, err
		}

		return api.SendMissionInputResponse{}, domain.ErrMissionNotFound
	}

	profile, _ := h.profiles.Get(m.Profile)

	val, isKey, err := normalizeSendInputReq(req, profile)
	if err != nil {
		return api.SendMissionInputResponse{}, err
	}

	if m.Status != domain.MissionStatusRunning {
		return api.SendMissionInputResponse{}, domain.ErrMissionNotActive
	}

	rt := h.runtimeOf(m)
	if rt == nil {
		return api.SendMissionInputResponse{}, domain.ErrRuntimeUnavailable
	}

	if err := deliverMissionInput(ctx, rt, domain.HandleFromView(m), val, isKey); err != nil {
		return api.SendMissionInputResponse{}, err
	}

	// If the input answers what the mission waits on, flip its projected
	// activity state back to working at once so Inbox & Missions clear the
	// waiting row without waiting for the next agent hook round-trip.
	if domain.InputAnswersWait(domain.ActivityStateOf(m), m.WaitKeys, val, isKey) {
		pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
		defer cancel()

		_ = h.publish(pubCtx, domain.StreamProject(m.Project), m.MissionID, domain.EventMissionStateChanged, domain.MissionStateChangedData{
			MissionID: m.MissionID,
			State:     domain.ActivityWorking,
			Since:     h.now().UTC(),
		})
	}

	return api.SendMissionInputResponse{
		MissionID: m.MissionID,
		Sent:      true,
	}, nil
}

// normalizeSendInputReq takes a key from the safe allowlist or one the
// mission's profile declares (e.g. agy's ctrl+k for a subagent's command).
func normalizeSendInputReq(req api.SendMissionInputRequest, profile domain.ProfileConfig) (string, bool, error) {
	hasText := strings.TrimSpace(req.Text) != ""
	hasKey := strings.TrimSpace(req.Key) != ""

	if hasText && hasKey {
		return "", false, fmt.Errorf("%w: provide either text or key, not both", domain.ErrForbiddenFlag)
	}

	if hasKey {
		if k := strings.ToLower(strings.TrimSpace(req.Key)); profile.HasKey(k) {
			return k, true, nil
		}

		key, err := domain.NormalizeMissionKey(req.Key)

		return key, true, err
	}

	text, err := domain.NormalizeMissionInput(req.Text)

	return text, false, err
}

func deliverMissionInput(ctx context.Context, rt domain.Runtime, handle domain.LaunchHandle, val string, isKey bool) error {
	if !isKey {
		return rt.SendInput(ctx, handle, val) //nolint:wrapcheck // runtime errors are already named
	}

	ks, ok := rt.(domain.KeySender)
	if !ok {
		return domain.ErrRuntimeUnavailable
	}

	return ks.SendKey(ctx, handle, val) //nolint:wrapcheck // runtime errors are already named
}

// Stop stops a non-terminal mission cleanly via Runtime.Stop and records MissionStopped.
func (h *Handler) Stop(ctx context.Context, missionID string) (api.MissionView, error) {
	m, dec, err := h.decideStop(missionID)
	if err != nil {
		return api.MissionView{}, err
	}

	if dec.CallRuntimeStop && m.Host != "" {
		return h.stopOnHost(ctx, m)
	}

	// From here until the event is written nobody else ends the mission: its pane
	// closes first, and the watcher would take that for a failure.
	release, err := h.missions.Claim(ctx, missionID)
	if err != nil {
		return api.MissionView{}, err
	}

	defer release()

	return h.stopHere(ctx, missionID)
}

func (h *Handler) decideStop(missionID string) (api.MissionView, domain.StopDecision, error) {
	m, ok := h.missions.Get(missionID)
	dec, err := domain.DecideStop(m, ok, h.enableLaunch, h.runtimeOf(m) != nil, "stopped by owner")

	return m, dec, err
}

// stopHere stops a mission of this machine; the caller holds its claim. It counts as
// stopped also when Rex does not close its pane: its agent may then still run.
func (h *Handler) stopHere(ctx context.Context, missionID string) (api.MissionView, error) {
	h.passQueued(missionID, true) // first: from here on the queue does not start it

	defer func() {
		h.passQueued(missionID, false)
		h.signalDispatch() // its turn may have come when it has not ended
	}()

	m, dec, err := h.decideStop(missionID)
	if err != nil {
		return api.MissionView{}, err
	}

	var stopErr error
	if dec.CallRuntimeStop {
		stopErr = h.runtime.Stop(ctx, domain.HandleFromView(m))
	}

	dec.Stopped.EndUnconfirmed = domain.StopLeavesUnsure(m, stopErr)

	if m.Host == "" && m.Status != domain.MissionStatusQueued {
		end := gitrepo.ReadState(context.WithoutCancel(ctx), m.Cwd)
		dec.Stopped.EndState = domain.EndState{EndCommit: end.Head, EndDirty: end.Dirty}
	}

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	if err := h.publish(pubCtx, domain.StreamProject(m.Project), m.MissionID, domain.EventMissionStopped, dec.Stopped); err != nil {
		return api.MissionView{}, err
	}

	updated, _ := h.missions.Get(missionID)

	// Symmetric race guard: if Launch published a handle after our initial Get(missionID) saw
	// an empty handle, close that newly attached handle now so no Rex block is orphaned.
	if len(m.Handle) == 0 && len(updated.Handle) > 0 && h.runtime != nil {
		h.closeLate(pubCtx, domain.StreamProject(m.Project), missionID, domain.HandleFromView(updated))

		updated, _ = h.missions.Get(missionID)
	}

	return updated, nil
}

func (h *Handler) reserveSlot(
	ctx context.Context,
	order domain.MissionQueuedData,
	start gitrepo.State,
) (existing api.MissionView, dedup, queuedOnly bool, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return api.MissionView{}, false, false, domain.ErrRuntimeUnavailable
	}

	var (
		dup    api.MissionView
		hasDup bool
	)

	if order.IdempotencyKey != "" {
		dup, hasDup = h.missions.FindByIdempotencyKey(order.Project, order.IdempotencyKey)
	}

	id := order.MissionID
	maxActive := h.effectiveMaxActive()

	var waitsFor *api.MissionWait
	if wait, waits := h.waitsLocked(queuedMission{MissionQueuedData: order})[id]; waits {
		waitsFor = &wait
	}

	dec, err := domain.DecideLaunch(domain.LaunchDecisionInput{
		EnableLaunch:  h.enableLaunch,
		HasRuntime:    h.runtime != nil,
		ActiveCount:   h.missions.ActiveCount(),
		WaitsFor:      waitsFor,
		QueuedPending: len(h.queue),
		MaxActive:     maxActive,
		QueueOnLimit:  h.queueEnabled,
		MaxQueueSize:  h.maxQueueSize,
		HasDuplicate:  hasDup,
		Duplicate:     dup,
		Order:         order,
		StartCommit:   start.Head,
		StartDirty:    start.Dirty,
	})
	if err != nil {
		if errors.Is(err, domain.ErrMaxActiveMissions) {
			return api.MissionView{}, false, false, fmt.Errorf("%w (max %d)", err, maxActive)
		}

		return api.MissionView{}, false, false, err
	}

	if dec.Deduplicated {
		return dec.Existing, true, false, nil
	}

	streamProj := domain.StreamProject(order.Project)

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	if err := h.publish(pubCtx, streamProj, id, domain.EventMissionQueued, dec.Queued); err != nil {
		return api.MissionView{}, false, false, err
	}

	launching := !dec.QueuedOnly && !h.leftToQueue(order)
	if launching {
		// One that cannot be written down now waits as the others do.
		err := h.publish(pubCtx, streamProj, id, domain.EventMissionLaunching, dec.Launching)
		if err != nil && !h.queueEnabled {
			return api.MissionView{}, false, false, err
		}

		launching = err == nil
	}

	if !launching {
		h.queue = append(h.queue, queuedMission{MissionQueuedData: dec.Queued})
		h.signalDispatch()

		view, _ := h.missions.Get(id)

		return view, false, true, nil
	}

	h.opening[id] = order.Cwd

	return api.MissionView{}, false, false, nil
}

// leftToQueue is true for a mission that the queue starts also when it waits for
// nothing: the files of its own directory take git longer than a page waits.
func (h *Handler) leftToQueue(order domain.MissionQueuedData) bool {
	return order.Worktree != nil && h.dispatchNotify != nil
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

func (h *Handler) resolveTarget(projectSlug, requestedCwd string, createDefault bool) (api.Project, string, error) {
	var proj api.Project

	if slug := strings.TrimSpace(projectSlug); slug != "" {
		var err error

		proj, err = h.lookupProject(slug)
		if err != nil {
			return api.Project{}, "", err
		}
	}

	if raw := strings.TrimSpace(requestedCwd); raw != "" {
		dir, err := expandCustomCwd(raw)
		if err != nil {
			return api.Project{}, "", err
		}

		if err := checkProjectDir(dir); err != nil {
			return api.Project{}, "", err
		}

		return proj, dir, nil
	}

	if proj.Path != "" {
		return proj, proj.Path, nil
	}

	if strings.TrimSpace(h.dataDir) != "" {
		dir := filepath.Join(h.dataDir, "missions")
		if createDefault {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return api.Project{}, "", fmt.Errorf("%w: %w", domain.ErrInvalidCwd, err)
			}
		}

		return proj, dir, nil
	}

	cwd, err := os.Getwd()
	if err != nil {
		return api.Project{}, "", fmt.Errorf("%w: %w", domain.ErrInvalidCwd, err)
	}

	return proj, cwd, nil
}

func expandCustomCwd(raw string) (string, error) {
	if raw == "~" || strings.HasPrefix(raw, "~/") {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", fmt.Errorf("%w: cannot expand home directory", domain.ErrInvalidCwd)
		}

		if raw == "~" {
			raw = home
		} else {
			raw = filepath.Join(home, raw[2:])
		}
	}

	if !filepath.IsAbs(raw) {
		return "", fmt.Errorf("%w: cwd must be an absolute path: %q", domain.ErrInvalidCwd, raw)
	}

	return filepath.Clean(raw), nil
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

	st, err := os.Stat(dir) //nolint:gosec // dir is a cleaned absolute path on the local-only launch surface
	if err != nil || !st.IsDir() {
		return fmt.Errorf("%w: %q", domain.ErrInvalidCwd, dir)
	}

	return nil
}

func missionWindowTitle(project, specID, profile string) string {
	label := strings.TrimSpace(project)
	if label == "" {
		label = "Mission"
	}

	if specID != "" {
		return fmt.Sprintf("%s · %s (%s)", specID, label, profile)
	}

	return fmt.Sprintf("%s (%s)", label, profile)
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a)
	}

	return strings.TrimSpace(b)
}
