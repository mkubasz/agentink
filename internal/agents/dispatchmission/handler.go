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

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/folders"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/observed"
	agentprofiles "github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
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
	Missions          *mission.Missions
	Profiles          *agentprofiles.Catalog
	Skills            *agentprofiles.SkillsCatalog
	Runtime           agentruntime.Runtime
	EnableLaunch      bool
	MaxActive         int
	MaxActiveFn       func() int
	QueueEnabled      bool
	MaxQueueSize      int
	LaunchConcurrency int
	DataDir           string // the hub's data folder: no mission folder is reported inside it
	MissionsDir       string // where a mission with no folder works (a profile's missions/); default <DataDir>/missions
	Now               func() time.Time
	// After supplies the single dispatchLoop timer channel in tests; nil uses time.NewTimer.
	After func(time.Duration) <-chan time.Time
	// Modules describes the project's marked modules for the prompt; nil adds
	// nothing.
	Modules func(ctx context.Context, project string) agentprofiles.ModuleContext
	// Hosts launches missions on registered machines; nil refuses them.
	Hosts *Hosts
	// AskEvery is how often Rex is asked again while a mission waits for its word;
	// zero means 30 s.
	AskEvery time.Duration
	// PrepRunner and PrepQuestions wire read-only pre-clarification (ADR 0077).
	PrepRunner    PrepRunner
	PrepQuestions PrepQuestions
}

// Handler serves mission preview, launch, list, focus, and stop operations.
type Handler struct {
	bus           Publisher
	projects      Projects
	missions      *mission.Missions
	profiles      *agentprofiles.Catalog
	skills        *agentprofiles.SkillsCatalog
	runtime       agentruntime.Runtime
	enableLaunch  bool
	maxActive     int
	maxActiveFn   func() int
	queueEnabled  bool
	maxQueueSize  int
	launchSem     chan struct{}
	dataDir       string
	missionsDir   string
	now           func() time.Time
	after         func(time.Duration) <-chan time.Time
	modules       func(ctx context.Context, project string) agentprofiles.ModuleContext
	hosts         *Hosts
	folders       folders.Folders
	askEvery      time.Duration
	prepRunner    PrepRunner
	prepQuestions PrepQuestions

	hostMu          sync.Mutex // one decision about a mission on a machine at a time
	mu              sync.Mutex
	closed          bool
	queue           []queuedMission
	opening         map[string]string // missions that Rex opens a pane for, to their directories
	answered        bool              // by Rex, since the hub started
	dispatchNotify  chan struct{}     // nil when the queue does not run
	askNotify       chan struct{}
	beforeClaimHook func() // test-only barrier before TryEnd in Requeue
	cancel          context.CancelFunc
	closeOnce       sync.Once
	wg              sync.WaitGroup
}

// New constructs a dispatchmission Handler.
func New(opts Options) *Handler {
	profiles := opts.Profiles
	if profiles == nil {
		profiles = agentprofiles.DefaultProfilesCatalog()
	}

	skills := opts.Skills
	if skills == nil {
		skills = agentprofiles.EmptySkillsCatalog(nil)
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
		bus:           opts.Bus,
		projects:      opts.Projects,
		missions:      opts.Missions,
		profiles:      profiles,
		skills:        skills,
		runtime:       opts.Runtime,
		enableLaunch:  opts.EnableLaunch,
		maxActive:     maxActive,
		maxActiveFn:   opts.MaxActiveFn,
		queueEnabled:  opts.QueueEnabled,
		maxQueueSize:  maxQueueSize,
		launchSem:     make(chan struct{}, launchConc),
		dataDir:       opts.DataDir,
		missionsDir:   opts.MissionsDir,
		now:           now,
		after:         opts.After,
		modules:       opts.Modules,
		hosts:         opts.Hosts,
		folders:       folders.Folders{Projects: opts.Projects, DataDir: opts.DataDir},
		opening:       map[string]string{},
		askEvery:      cmp.Or(opts.AskEvery, defaultAskEvery),
		prepRunner:    opts.PrepRunner,
		prepQuestions: opts.PrepQuestions,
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

// defaultMissionsDir is the folder of a mission that names none, or "" when there is none.
func (h *Handler) defaultMissionsDir() string {
	if strings.TrimSpace(h.missionsDir) != "" {
		return h.missionsDir
	}

	if strings.TrimSpace(h.dataDir) != "" {
		return filepath.Join(h.dataDir, "missions")
	}

	return ""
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

	order := mission.QueuedData{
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
		CommandPreview: agentprofiles.FormatCommandPreview(observed.Argv(h.runtime, c.launch.Command)),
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
		return api.MissionView{}, false, agentruntime.ErrLaunchDisabled
	}

	if req.Host != "" {
		return h.launchOnHost(ctx, firstNonEmpty(projectSlug, req.Project), req)
	}

	proj, cwd, err := h.resolveTarget(firstNonEmpty(projectSlug, req.Project), req.Cwd, true)
	if err != nil {
		return api.MissionView{}, false, err
	}

	if strings.TrimSpace(req.Prompt) == "" {
		return api.MissionView{}, false, agentruntime.ErrEmptyPrompt
	}

	if err := mission.ValidateIdempotencyKey(req.IdempotencyKey); err != nil {
		return api.MissionView{}, false, err
	}

	if err := checkProjectDir(cwd); err != nil {
		return api.MissionView{}, false, err
	}

	deps, err := mission.NormalizeDependsOn(req.DependsOn)
	if err != nil {
		return api.MissionView{}, false, err
	}

	var notBefore *time.Time

	if req.NotBefore != nil {
		t := req.NotBefore.UTC()
		notBefore = &t
	}

	missionID := eventlog.NewID(h.now().UTC())
	if err := mission.DecideDependencies(mission.DependencyCheckInput{
		MissionID:  missionID,
		Project:    proj.Slug,
		Host:       req.Host,
		Worktree:   req.Worktree,
		DependsOn:  deps,
		NotBefore:  notBefore,
		PreClarify: req.PreClarify,
		AutoExit:   req.AutoExit,
		Lookup:     h.missions.Get,
	}); err != nil {
		return api.MissionView{}, false, err
	}

	order := mission.QueuedData{
		MissionID:       missionID,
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
		DependsOn:       deps,
		NotBefore:       notBefore,
		PreClarify:      req.PreClarify,
		AutoExit:        req.AutoExit,
	}

	return h.launchHere(ctx, proj, order, req.Worktree)
}

// launchHere launches what was asked for on this machine, or lets it wait.
func (h *Handler) launchHere(ctx context.Context, proj api.Project, order mission.QueuedData, worktree bool) (api.MissionView, bool, error) {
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
		return api.MissionView{}, false, agentruntime.ErrRuntimeUnavailable
	}

	order.RuntimeKind, order.SkillItems = h.runtime.Kind(), c.items
	order.Profile = c.profile.ID
	order.Model = firstNonEmpty(order.Model, c.profile.DefaultModel)
	order.Effort = firstNonEmpty(order.Effort, c.profile.DefaultEffort)

	start, err := h.startOf(ctx, order, false) // before the lock: git may take its time
	if err != nil {
		return api.MissionView{}, false, err
	}

	existing, dedup, queuedOnly, err := h.reserveSlot(ctx, order, start)
	if err != nil {
		return api.MissionView{}, false, err
	}

	if dedup || queuedOnly {
		if queuedOnly && order.PreClarify {
			h.startPrep(ctx, order)
		}

		return h.shown(existing.MissionID), queuedOnly, nil
	}

	return h.launchImmediate(ctx, turn{order: order, launch: c.launch, start: start})
}

// composed is the launch of a mission, ready for Rex, and what it was made from.
type composed struct {
	launch           agentruntime.LaunchRequest
	profile          agentprofiles.ProfileConfig
	preamble, prompt string
	items            []api.SkillPreviewItem
	warnings         []string
}

// compose makes the launch that was asked for out of the profile, the skills and the
// module map as they are now.
func (h *Handler) compose(ctx context.Context, proj api.Project, order mission.QueuedData) (composed, error) {
	prof, err := h.profiles.Get(order.Profile)
	if err != nil {
		return composed{}, err
	}

	items, warnings, preamble := h.skills.Resolve(agentprofiles.SkillMatchContext{
		ProjectPath: order.Home(), // a directory of its own may not be made yet
		ProjectType: proj.Type,
		ProjectTags: proj.Tags,
		Workflow:    order.Workflow,
		Tags:        order.Tags,
	})

	var confirmedPrepIDs []string
	if order.PreClarify && h.prepQuestions != nil {
		confirmedPrepIDs = h.prepQuestions.ConfirmedIDs(order.MissionID)
	}

	reservePrep := order.PreClarify && len(confirmedPrepIDs) == 0
	if reservePrep && h.missions != nil && order.MissionID != "" {
		if cur, known := h.missions.Get(order.MissionID); known && cur.PrepState == mission.PrepStateReady {
			reservePrep = false
		}
	}

	preamble, prompt, moduleWarnings := h.composePrompt(ctx, prof, preamble, agentprofiles.MissionProtocolContext{
		ProjectName: proj.Name,
		ProjectSlug: proj.Slug,
		Cwd:         order.Cwd,
		SpecsDir:    proj.SpecsDir,
		SpecID:      order.SpecID,
		Workflow:    order.Workflow,
	}, order.Prompt, order.MissionID, reservePrep, confirmedPrepIDs)

	prof, argv, env, err := h.profiles.BuildCommandWithOptions(order.Profile, order.Model, order.Effort, prompt, agentprofiles.CommandOptions{
		SkipPermissions: order.SkipPermissions,
		AutoExit:        order.AutoExit,
	})
	if err != nil {
		return composed{}, err
	}

	return composed{
		launch: agentruntime.LaunchRequest{
			MissionID:      order.MissionID,
			Project:        mission.StreamProject(proj.Slug),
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
	prof agentprofiles.ProfileConfig,
	skillPreamble string,
	protocol agentprofiles.MissionProtocolContext,
	prompt, missionID string,
	preClarify bool,
	confirmedPrepIDs []string,
) (string, string, []string) {
	prepRefs := formatPrepRefs(missionID, confirmedPrepIDs, maxInlinePrepIDs)
	bodyWithRefs := agentprofiles.InjectPreamble(prompt, prepRefs)
	reserveLen := prepReserveBytes(missionID, preClarify, confirmedPrepIDs)

	if observed.AgentOf([]string{prof.Binary}) == "" {
		return skillPreamble, finalizePromptBudget(skillPreamble, prompt, bodyWithRefs, missionID, confirmedPrepIDs, reserveLen), nil
	}

	var mods agentprofiles.ModuleContext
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
		preamble = agentprofiles.ComposeMissionContextPreamble(skillPreamble, protocol)
		full = agentprofiles.InjectPreamble(preamble, bodyWithRefs)

		if len(full)+reserveLen <= agentprofiles.MaxPromptBytes || step.block == "" {
			if step.warning != "" && mods.Full != "" {
				warnings = append(warnings, step.warning)
			}

			break
		}
	}

	return preamble, finalizePromptBudget(preamble, prompt, bodyWithRefs, missionID, confirmedPrepIDs, reserveLen), warnings
}

func prepReserveBytes(missionID string, reservePrep bool, confirmedPrepIDs []string) int {
	if !reservePrep || len(confirmedPrepIDs) > 0 {
		return 0
	}

	// Reserve worst-case compact Guardrail #13 pointer length (up to 4-digit count).
	return len("\n\n") + len(formatPrepRefs(missionID, []string{"reserved"}, 0)) + 4
}

func finalizePromptBudget(preamble, prompt, bodyWithRefs, missionID string, confirmedPrepIDs []string, reserveLen int) string {
	full := agentprofiles.InjectPreamble(preamble, bodyWithRefs)
	if len(full)+reserveLen > agentprofiles.MaxPromptBytes && len(confirmedPrepIDs) > 0 {
		compactBody := agentprofiles.InjectPreamble(prompt, formatPrepRefs(missionID, confirmedPrepIDs, 0))
		full = agentprofiles.InjectPreamble(preamble, compactBody)
	}

	if reserveLen > 0 && len(full)+reserveLen > agentprofiles.MaxPromptBytes {
		full += strings.Repeat(" ", reserveLen)
	}

	return full
}

func (h *Handler) launchImmediate(ctx context.Context, t turn) (api.MissionView, bool, error) {
	project, missionID := t.launch.Project, t.launch.MissionID
	defer h.opened(missionID)

	select {
	case h.launchSem <- struct{}{}:
	case <-ctx.Done():
		pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
		defer cancel()

		return h.finalizeLaunch(pubCtx, project, missionID, agentruntime.LaunchHandle{}, ctx.Err())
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
	handle agentruntime.LaunchHandle,
	launchErr error,
) (api.MissionView, bool, error) {
	cur, hasCur := h.missions.Get(missionID)
	outcome := mission.DecideLaunchOutcome(missionID, cur, hasCur, handle, launchErr)

	if launchErr != nil {
		if outcome.EmitFailed {
			_ = h.publish(pubCtx, project, missionID, mission.EventMissionFailed, outcome.Failed)
		}

		// A stop may have come just before this failure was written.
		if outcome.ConfirmEnd {
			_ = h.confirmEnd(pubCtx, missionID, mission.EndConfirmedByRex)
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

	if err := h.publish(pubCtx, project, missionID, mission.EventMissionRunning, outcome.Running); err != nil {
		return api.MissionView{}, false, h.undoLaunch(pubCtx, project, missionID, handle, err)
	}

	view, _ := h.missions.Get(missionID)
	if mission.IsTerminalMissionStatus(view.Status) {
		h.closeLate(pubCtx, project, missionID, handle)

		view, _ = h.missions.Get(missionID)

		return view, false, nil
	}

	return view, true, nil
}

// undoLaunch closes the pane of a mission whose start could not be written down: no
// one could stop its agent, or ask Rex about it.
func (h *Handler) undoLaunch(ctx context.Context, project, missionID string, handle agentruntime.LaunchHandle, writeErr error) error {
	stopErr := h.runtime.Stop(ctx, handle)

	failErr := h.publish(ctx, project, missionID, mission.EventMissionFailed, mission.FailedData{
		MissionID: missionID, Reason: writeErr.Error(), EndUnconfirmed: stopErr != nil,
	})
	h.lateEnd(ctx, project, missionID, handle, stopErr)

	return errors.Join(writeErr, stopErr, failErr)
}

// List returns tracked missions matching f (default limit 50, max 200).
func (h *Handler) List(f mission.Filter) []api.MissionView {
	if h.missions == nil {
		return []api.MissionView{}
	}

	rows := h.missions.List(f)
	h.showWaits(rows)

	if h.hosts == nil || h.hosts.BranchView == nil {
		return rows
	}

	for i, m := range rows {
		if m.Host != "" && m.Origin != agentruntime.OriginTerminal {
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
		return api.FocusMissionResponse{}, agentruntime.ErrLaunchDisabled
	}

	m, ok := h.missions.Get(missionID)
	if !ok {
		return api.FocusMissionResponse{}, agentruntime.ErrMissionNotFound
	}

	if m.Status != mission.MissionStatusRunning && (!m.EndUnconfirmed || len(m.Handle) == 0) {
		return api.FocusMissionResponse{}, agentruntime.ErrMissionNotActive
	}

	rt := h.runtimeOf(m)
	if rt == nil {
		return api.FocusMissionResponse{}, agentruntime.ErrRuntimeUnavailable
	}

	res, err := rt.Focus(ctx, mission.HandleFromView(m))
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
		return api.SendMissionInputResponse{}, agentruntime.ErrLaunchDisabled
	}

	m, ok := h.missions.Get(missionID)
	if !ok {
		if _, _, err := normalizeSendInputReq(req, agentprofiles.ProfileConfig{}); err != nil {
			return api.SendMissionInputResponse{}, err
		}

		return api.SendMissionInputResponse{}, agentruntime.ErrMissionNotFound
	}

	profile, _ := h.profiles.Get(m.Profile)

	val, isKey, err := normalizeSendInputReq(req, profile)
	if err != nil {
		return api.SendMissionInputResponse{}, err
	}

	if m.Status != mission.MissionStatusRunning {
		return api.SendMissionInputResponse{}, agentruntime.ErrMissionNotActive
	}

	rt := h.runtimeOf(m)
	if rt == nil {
		return api.SendMissionInputResponse{}, agentruntime.ErrRuntimeUnavailable
	}

	targetCallID := ""
	if m.ActivityState == activity.ActivityAwaitingPermission {
		targetCallID = m.ActivityToolCallID
	}

	if err := deliverMissionInput(ctx, rt, mission.HandleFromView(m), val, isKey); err != nil {
		return api.SendMissionInputResponse{}, err
	}

	// Serialize against recordactivity.publishState on the shared per-mission
	// lock and re-read current state inside the lock so a concurrent PostToolUse
	// cannot be overwritten or resurrected by a stale pre-send snapshot.
	unlock := h.missions.LockState(m.MissionID)
	defer unlock()

	curView, ok := h.missions.Get(m.MissionID)
	if !ok || curView.Status != mission.MissionStatusRunning {
		return api.SendMissionInputResponse{
			MissionID: m.MissionID,
			Sent:      true,
		}, nil
	}

	if next, changed := activity.DecideInputWaitTransitionForCall(mission.ActivityStateOf(curView), curView.WaitKeys, val, isKey, targetCallID, h.now().UTC()); changed {
		pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
		defer cancel()

		_ = h.publish(pubCtx, mission.StreamProject(curView.Project), curView.MissionID, activity.EventMissionStateChanged, activity.MissionStateChangedData{
			MissionID:          curView.MissionID,
			State:              next.State,
			Tool:               next.Tool,
			Detail:             next.Detail,
			SubagentID:         next.SubagentID,
			ToolCallID:         next.ToolCallID,
			PendingPermissions: next.PendingPermissions,
			Since:              next.Since,
		})
	}

	return api.SendMissionInputResponse{
		MissionID: m.MissionID,
		Sent:      true,
	}, nil
}

// normalizeSendInputReq takes a key from the safe allowlist or one the
// mission's profile declares (e.g. agy's ctrl+k for a subagent's command).
func normalizeSendInputReq(req api.SendMissionInputRequest, profile agentprofiles.ProfileConfig) (string, bool, error) {
	hasText := strings.TrimSpace(req.Text) != ""
	hasKey := strings.TrimSpace(req.Key) != ""

	if hasText && hasKey {
		return "", false, fmt.Errorf("%w: provide either text or key, not both", agentruntime.ErrForbiddenFlag)
	}

	if hasKey {
		if k := strings.ToLower(strings.TrimSpace(req.Key)); profile.HasKey(k) {
			return k, true, nil
		}

		key, err := rex.NormalizeMissionKey(req.Key)

		return key, true, err
	}

	text, err := rex.NormalizeMissionInput(req.Text)

	return text, false, err
}

func deliverMissionInput(ctx context.Context, rt agentruntime.Runtime, handle agentruntime.LaunchHandle, val string, isKey bool) error {
	if !isKey {
		return rt.SendInput(ctx, handle, val) //nolint:wrapcheck // runtime errors are already named
	}

	ks, ok := rt.(agentruntime.KeySender)
	if !ok {
		return agentruntime.ErrRuntimeUnavailable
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

func (h *Handler) decideStop(missionID string) (api.MissionView, mission.StopDecision, error) {
	m, ok := h.missions.Get(missionID)
	dec, err := mission.DecideStop(m, ok, h.enableLaunch, h.runtimeOf(m) != nil, "stopped by owner")

	return m, dec, err
}

// stopHere stops a mission of this machine; the caller holds its claim. It counts as
// stopped also when Rex does not close its pane: its agent may then still run.
func (h *Handler) stopHere(ctx context.Context, missionID string) (api.MissionView, error) {
	h.passQueued(missionID, true) // first: from here on the queue does not start it
	h.cancelPrep(missionID)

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
		stopErr = h.runtime.Stop(ctx, mission.HandleFromView(m))
	}

	dec.Stopped.EndUnconfirmed = mission.StopLeavesUnsure(m, stopErr)

	if m.Host == "" && m.Status != mission.MissionStatusQueued {
		end := gitrepo.ReadState(context.WithoutCancel(ctx), m.Cwd)
		dec.Stopped.EndState = mission.EndState{EndCommit: end.Head, EndDirty: end.Dirty}
	}

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	if err := h.publish(pubCtx, mission.StreamProject(m.Project), m.MissionID, mission.EventMissionStopped, dec.Stopped); err != nil {
		return api.MissionView{}, err
	}

	updated, _ := h.missions.Get(missionID)

	// Symmetric race guard: if Launch published a handle after our initial Get(missionID) saw
	// an empty handle, close that newly attached handle now so no Rex block is orphaned.
	if len(m.Handle) == 0 && len(updated.Handle) > 0 && h.runtime != nil {
		h.closeLate(pubCtx, mission.StreamProject(m.Project), missionID, mission.HandleFromView(updated))

		updated, _ = h.missions.Get(missionID)
	}

	return updated, nil
}

func (h *Handler) reserveSlot(
	ctx context.Context,
	order mission.QueuedData,
	start gitrepo.State,
) (existing api.MissionView, dedup, queuedOnly bool, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return api.MissionView{}, false, false, agentruntime.ErrRuntimeUnavailable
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
	if wait, waits := h.waitsLocked(queuedMission{QueuedData: order})[id]; waits {
		waitsFor = &wait
	}

	dec, err := mission.DecideLaunch(mission.LaunchDecisionInput{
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
		if errors.Is(err, agentruntime.ErrMaxActiveMissions) {
			return api.MissionView{}, false, false, fmt.Errorf("%w (max %d)", err, maxActive)
		}

		return api.MissionView{}, false, false, err
	}

	if dec.Deduplicated {
		return dec.Existing, true, false, nil
	}

	streamProj := mission.StreamProject(order.Project)

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	if err := h.publish(pubCtx, streamProj, id, mission.EventMissionQueued, dec.Queued); err != nil {
		return api.MissionView{}, false, false, err
	}

	launching := !dec.QueuedOnly && !h.leftToQueue(order)
	if launching {
		// One that cannot be written down now waits as the others do.
		err := h.publish(pubCtx, streamProj, id, mission.EventMissionLaunching, dec.Launching)
		if err != nil && !h.queueEnabled {
			return api.MissionView{}, false, false, err
		}

		launching = err == nil
	}

	if !launching {
		h.queue = append(h.queue, queuedMission{QueuedData: dec.Queued})
		h.signalDispatch()

		view, _ := h.missions.Get(id)

		return view, false, true, nil
	}

	h.opening[id] = order.Cwd

	return api.MissionView{}, false, false, nil
}

// leftToQueue is true for a mission that the queue starts also when it waits for
// nothing: the files of its own directory take git longer than a page waits.
func (h *Handler) leftToQueue(order mission.QueuedData) bool {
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

	if dir := h.defaultMissionsDir(); dir != "" {
		if createDefault {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return api.Project{}, "", fmt.Errorf("%w: %w", agentruntime.ErrInvalidCwd, err)
			}
		}

		return proj, dir, nil
	}

	cwd, err := os.Getwd()
	if err != nil {
		return api.Project{}, "", fmt.Errorf("%w: %w", agentruntime.ErrInvalidCwd, err)
	}

	return proj, cwd, nil
}

func expandCustomCwd(raw string) (string, error) {
	if raw == "~" || strings.HasPrefix(raw, "~/") {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", fmt.Errorf("%w: cannot expand home directory", agentruntime.ErrInvalidCwd)
		}

		if raw == "~" {
			raw = home
		} else {
			raw = filepath.Join(home, raw[2:])
		}
	}

	if !filepath.IsAbs(raw) {
		return "", fmt.Errorf("%w: cwd must be an absolute path: %q", agentruntime.ErrInvalidCwd, raw)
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
		return agentruntime.ErrInvalidCwd
	}

	st, err := os.Stat(dir) //nolint:gosec // dir is a cleaned absolute path on the local-only launch surface
	if err != nil || !st.IsDir() {
		return fmt.Errorf("%w: %q", agentruntime.ErrInvalidCwd, dir)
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
