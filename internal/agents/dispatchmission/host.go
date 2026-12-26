package dispatchmission

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

const (
	defaultHostWait = 20 * time.Second
	gitHubHost      = "github.com"
)

// gitReadTimeout bounds one question to a repository's settings. Only tests change it,
// before they start: a busy machine must not fail them.
var gitReadTimeout = 5 * time.Second

// ErrNoGitHubOrigin means that a machine would have nowhere to clone from.
var ErrNoGitHubOrigin = errors.New("dispatchmission: the project has no origin on GitHub, so a machine cannot clone it")

// Hosts is what a launch on a registered machine needs (ADR 0022).
type Hosts struct {
	Commander runtime.HostCommander
	// Grant lets the machine see the project; a machine that does already is fine.
	Grant func(ctx context.Context, host, project string) error
	// Wait is how long a launch waits for the mission to run; 0 is 20 s.
	Wait time.Duration
	// Branch is the machine whose commits of a branch are neither on GitHub nor
	// dropped; optional.
	Branch func(project, branch string) string
	// BranchView is the branch of a mission on a machine, as the list shows it;
	// optional.
	BranchView func(project, specID, missionID string) api.MissionBranch
}

// hostConflict is true for what the owner can change and then try again.
func hostConflict(err error) bool {
	for _, e := range []error{
		runtime.ErrHostPending, runtime.ErrHostOffline, runtime.ErrHostLimit, runtime.ErrHostSpecBusy, runtime.ErrHostBranch,
		runtime.ErrHostIncompatible, runtime.ErrHostRefused, runtime.ErrHostMission, ErrNoGitHubOrigin,
	} {
		if errors.Is(err, e) {
			return true
		}
	}

	return false
}

// runtimeOf is what controls this mission: the machine it runs on, or Rex here.
func (h *Handler) runtimeOf(m api.MissionView) runtime.Runtime {
	if m.Host == "" {
		return h.runtime
	}

	if h.hosts == nil {
		return nil
	}

	return runtime.NewHostRuntime(h.hosts.Commander)
}

func (h *Handler) hostInput(proj api.Project, host, specID string) mission.HostLaunchInput {
	in := mission.HostLaunchInput{
		EnableLaunch: h.enableLaunch, Host: host, Live: h.missions.OnHost(""), Project: proj.Slug, SpecID: strings.TrimSpace(specID),
	}

	if h.hosts != nil {
		in.Reach = h.hosts.Commander.Reach(host)

		if h.hosts.Branch != nil && in.SpecID != "" {
			in.BranchHost = h.hosts.Branch(proj.Slug, api.HostBranch(in.SpecID, ""))
		}
	}

	return in
}

// previewOnHost shows the request as it goes out. The machine adds its own skills,
// paths and command, which the hub does not know.
func (h *Handler) previewOnHost(ctx context.Context, slug string, req api.MissionPreviewRequest) (api.MissionPreviewResponse, error) {
	proj, err := h.lookupProject(strings.TrimSpace(slug))
	if err != nil {
		return api.MissionPreviewResponse{}, err
	}

	in := h.hostInput(proj, req.Host, req.SpecID)
	if in.Reach.State == "" {
		return api.MissionPreviewResponse{}, fmt.Errorf("%w: %s", runtime.ErrUnknownHost, req.Host)
	}

	_, busy := mission.HostBusy(in)
	out := api.MissionPreviewResponse{
		Items:        []api.SkillPreviewItem{},
		BriefPreview: profiles.InjectPreamble(h.hostModules(ctx, proj.Slug), req.Prompt),
		HostPreview:  &api.HostPreview{Reach: in.Reach.State, SpecBusy: busy, LimitFull: mission.HostFull(in)},
	}

	if _, err := gitHubOrigin(ctx, proj.Path); err != nil {
		out.Warnings = append(out.Warnings, err.Error())
	}

	if in.BranchHost != "" && in.BranchHost != in.Host {
		out.Warnings = append(out.Warnings, "the commits of "+in.SpecID+" are on "+in.BranchHost+"; push or drop them first")
	}

	branch := ""
	if spec := strings.TrimSpace(req.SpecID); spec != "" {
		branch = api.HostBranch(spec, "")
	}

	start, missing, err := gitrepo.StartPoint(ctx, proj.Path, branch)
	if err != nil {
		out.Warnings = append(out.Warnings, err.Error())
	}

	out.HostPreview.StartRef, out.HostPreview.MissingCommits = start, missing

	return out, nil
}

// launchOnHost sends a launch to a machine and waits a while for the mission to run.
// Nothing here opens a directory, finds a skill or builds a command: the machine
// does, with its own paths and profiles.
func (h *Handler) launchOnHost(ctx context.Context, slug string, req api.LaunchMissionRequest) (api.MissionView, bool, error) {
	if err := validateHostLaunch(req); err != nil {
		return api.MissionView{}, false, err
	}

	proj, err := h.lookupProject(strings.TrimSpace(slug))
	if err != nil {
		return api.MissionView{}, false, err
	}

	if err := mission.DecideHostLaunch(h.hostInput(proj, req.Host, req.SpecID)); err != nil && !h.hasKey(proj.Slug, req.IdempotencyKey) {
		return api.MissionView{}, false, err
	}

	origin, err := gitHubOrigin(ctx, proj.Path)
	if err != nil {
		return api.MissionView{}, false, err
	}

	launch := &runtime.HostLaunch{
		Project: proj.Slug, OriginURL: origin, SpecID: strings.TrimSpace(req.SpecID), Workflow: strings.TrimSpace(req.Workflow),
		Profile: firstNonEmpty(req.Profile, profiles.DefaultProfileID), Model: req.Model, Effort: req.Effort, SkipPermissions: req.SkipPermissions,
		Prompt: req.Prompt, ModulesBlock: h.hostModules(ctx, proj.Slug), Tags: req.Tags, IdempotencyKey: req.IdempotencyKey,
		AuthorName: gitConfig(ctx, proj.Path, "user.name"), AuthorEmail: gitConfig(ctx, proj.Path, "user.email"),
	}

	view, created, err := h.reserveOnHost(ctx, proj, req, launch)
	if err != nil || !created {
		return view, false, err
	}

	return h.sendLaunch(ctx, view, launch)
}

func validateHostLaunch(req api.LaunchMissionRequest) error {
	if strings.TrimSpace(req.Prompt) == "" {
		return runtime.ErrEmptyPrompt
	}

	if len(req.Prompt) > profiles.MaxPromptBytes {
		return runtime.ErrPromptTooLarge
	}

	if strings.TrimSpace(req.Cwd) != "" {
		return fmt.Errorf("%w: a machine has its own folder for the project", runtime.ErrInvalidCwd)
	}

	if req.Worktree {
		return mission.ErrWorktreeOnMachine
	}

	return mission.ValidateIdempotencyKey(req.IdempotencyKey)
}

func (h *Handler) hasKey(project, key string) bool {
	if key == "" {
		return false
	}

	_, ok := h.missions.FindByIdempotencyKey(project, key)

	return ok
}

// reserveOnHost writes the mission down. The limit and the spec are looked at again
// under the lock, so two launches at once do not both take the last place.
func (h *Handler) reserveOnHost(ctx context.Context, proj api.Project, req api.LaunchMissionRequest, launch *runtime.HostLaunch) (api.MissionView, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return api.MissionView{}, false, runtime.ErrRuntimeUnavailable
	}

	if req.IdempotencyKey != "" {
		if dup, ok := h.missions.FindByIdempotencyKey(proj.Slug, req.IdempotencyKey); ok {
			return dup, false, nil
		}
	}

	if err := mission.DecideHostLaunch(h.hostInput(proj, req.Host, req.SpecID)); err != nil {
		return api.MissionView{}, false, err
	}

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	id := eventlog.NewID(h.now().UTC())

	if err := h.publish(pubCtx, proj.Slug, id, mission.EventMissionQueued, mission.MissionQueuedData{
		MissionID: id, Project: proj.Slug, SpecID: launch.SpecID, Workflow: launch.Workflow, Stage: strings.TrimSpace(req.Stage),
		Profile: launch.Profile, Model: launch.Model, Effort: launch.Effort, Prompt: req.Prompt,
		RuntimeKind: runtime.RuntimeKindHost, IdempotencyKey: req.IdempotencyKey, Host: req.Host, Origin: runtime.OriginPanel,
	}); err != nil {
		return api.MissionView{}, false, err
	}

	if err := h.publish(pubCtx, proj.Slug, id, mission.EventMissionLaunching, mission.MissionLaunchingData{
		MissionID: id, RuntimeKind: runtime.RuntimeKindHost, HostNote: runtime.WaitingNote(req.Host),
	}); err != nil {
		return api.MissionView{}, false, err
	}

	view, _ := h.missions.Get(id)

	return view, true, nil
}

// sendLaunch hands the launch over and waits for the machine. What the machine
// reports changes the mission, not what this function returns.
func (h *Handler) sendLaunch(ctx context.Context, m api.MissionView, launch *runtime.HostLaunch) (api.MissionView, bool, error) {
	// A window closed in the browser must not leave half a launch behind.
	sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	err := h.hosts.Grant(sendCtx, m.Host, m.Project)

	var cmd string
	if err == nil {
		cmd, err = h.hosts.Commander.Enqueue(sendCtx, m.Host, runtime.HostCommand{MissionID: m.MissionID, Launch: launch})
	}

	if err != nil {
		err = fmt.Errorf("the launch was not sent to %s: %w", m.Host, err)

		return api.MissionView{}, false, errors.Join(err, h.publish(sendCtx, m.Project, m.MissionID, mission.EventMissionFailed,
			mission.MissionFailedData{MissionID: m.MissionID, Reason: err.Error()}))
	}

	wait := h.hosts.Wait
	if wait <= 0 {
		wait = defaultHostWait
	}

	waitCtx, done := context.WithTimeout(ctx, wait)
	defer done()

	out, err := h.hosts.Commander.Wait(waitCtx, m.Host, cmd)

	view, _ := h.missions.Get(m.MissionID)

	if err == nil && out.State == runtime.HostRefused {
		return view, false, out.Err(m.Host)
	}

	if err != nil && !errors.Is(err, runtime.ErrHostPending) {
		return view, false, err //nolint:wrapcheck // the commander's errors name the machine
	}

	return view, true, nil
}

// stopOnHost asks the machine to end the mission. Only its report that it did ends
// the mission here, so until then the agent may still work.
func (h *Handler) stopOnHost(ctx context.Context, m api.MissionView) (api.MissionView, error) {
	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	if err := h.decideOnHost(pubCtx, m.MissionID, mission.DecideHostStopWaiting); err != nil {
		return api.MissionView{}, err
	}

	err := h.runtimeOf(m).Stop(ctx, mission.HandleFromView(m))
	if err != nil && !errors.Is(err, runtime.ErrHostPending) {
		// Also when the command was never stored, so that nothing seems to be on its way.
		// Only the machine's refusal is shown beside the mission; the hub's own trouble
		// is the caller's error.
		var refusal *runtime.HostRefusalError

		reason := ""
		if errors.As(err, &refusal) {
			reason = refusal.Reason
		}

		return api.MissionView{}, errors.Join(err, h.stopRefused(context.WithoutCancel(ctx), m.MissionID, m.HostNote, reason))
	}

	view, _ := h.missions.Get(m.MissionID)

	return view, nil
}

func (h *Handler) stopRefused(ctx context.Context, missionID, before, reason string) error {
	return h.decideOnHost(ctx, missionID, func(cur api.MissionView) mission.HostDecision {
		return mission.DecideHostStopRefused(cur, before, reason)
	})
}

// LiveOnHost counts the missions that run on a machine, or may.
func (h *Handler) LiveOnHost(host string) int { return len(h.missions.OnHost(host)) }

// EndOnHost asks a machine that loses its place to stop its missions. What it has
// not confirmed when ctx ends is written down as failed: nobody will hear of it.
func (h *Handler) EndOnHost(ctx context.Context, host string) error {
	var asked sync.WaitGroup

	for _, m := range h.missions.OnHost(host) {
		asked.Go(func() { _, _ = h.stopOnHost(ctx, m) }) // how it went shows below
	}

	asked.Wait()

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	var failed error

	for _, m := range h.missions.OnHost(host) {
		failed = errors.Join(failed, h.decideOnHost(ctx, m.MissionID, func(cur api.MissionView) mission.HostDecision {
			return mission.DecideHostReport(cur, api.HostMissionItem{Status: mission.MissionStatusFailed, Reason: "host revoked, state unknown"})
		}))
	}

	return failed
}

// CompareHost takes what a machine lists when it connects. waiting names the
// missions with a command still on its way there: the machine cannot know of them yet.
func (h *Handler) CompareHost(ctx context.Context, host string, listed []mission.HostListed, waiting map[string]bool) error {
	if h.hosts == nil {
		return nil
	}

	var errs error

	for _, act := range mission.DecideHostList(host, h.missions.OnHost(host), h.missions.Get, listed, waiting) {
		if act.Stop {
			_, err := h.hosts.Commander.Enqueue(ctx, host, runtime.HostCommand{MissionID: act.MissionID, Stop: true})
			errs = errors.Join(errs, err)

			continue
		}

		if q := act.Register; q != nil {
			if err := h.publish(ctx, q.Project, q.MissionID, mission.EventMissionQueued, *q); err != nil {
				errs = errors.Join(errs, err)

				continue
			}
		}

		errs = errors.Join(errs, h.decideOnHost(ctx, act.MissionID, func(cur api.MissionView) mission.HostDecision {
			return mission.DecideHostReport(cur, act.Report)
		}))
	}

	return errs
}

// SettleHostStop takes the end of a stop command, whether or not anybody still waits
// for it. One that the machine refused leaves the mission going, with the reason
// beside it.
func (h *Handler) SettleHostStop(ctx context.Context, missionID string, out runtime.HostOutcome) error {
	if out.State == runtime.HostDone {
		return nil
	}

	return h.stopRefused(ctx, missionID, runtime.HostNoteUncertain, out.Reason)
}

// ApplyHostReport takes a machine's report about one of its missions. A mission the
// hub does not have was deleted here; its reports are dropped.
func (h *Handler) ApplyHostReport(ctx context.Context, host, missionID string, at time.Time, r api.HostMissionItem) error {
	m, ok := h.missions.Get(missionID)
	if !ok {
		return nil
	}

	if m.Host != host {
		return fmt.Errorf("%w: %s", runtime.ErrMissionNotFound, missionID)
	}

	h.missions.SeenOnHost(missionID, at)

	return h.decideOnHost(ctx, missionID, func(cur api.MissionView) mission.HostDecision { return mission.DecideHostReport(cur, r) })
}

// SettleHostLaunch takes the end of a launch command that left no report.
func (h *Handler) SettleHostLaunch(ctx context.Context, missionID string, out runtime.HostOutcome) error {
	return h.decideOnHost(ctx, missionID, func(cur api.MissionView) mission.HostDecision { return mission.DecideHostLaunchOutcome(cur, out) })
}

// decideOnHost decides and publishes under one lock: a note written from an older
// state would otherwise undo a newer one.
func (h *Handler) decideOnHost(ctx context.Context, missionID string, decide func(api.MissionView) mission.HostDecision) error {
	h.hostMu.Lock()
	defer h.hostMu.Unlock()

	cur, ok := h.missions.Get(missionID)
	if !ok {
		return nil
	}

	dec := decide(cur)
	if dec.Type == "" {
		return nil
	}

	return h.publish(ctx, mission.StreamProject(cur.Project), missionID, dec.Type, dec.Data)
}

func (h *Handler) hostModules(ctx context.Context, project string) string {
	if h.modules == nil {
		return ""
	}

	return h.modules(ctx, project).Remote
}

func gitConfig(ctx context.Context, dir, key string) string {
	ctx, cancel := context.WithTimeout(ctx, gitReadTimeout)
	defer cancel()

	out, err := gitrepo.Output(ctx, dir, "config", "--get", key)
	if err != nil {
		return "" // not set: the machine's git then asks for it itself
	}

	return strings.TrimSpace(string(out))
}

// gitHubOrigin is the https address of the project's origin, whatever form it has
// here: an SSH address needs a key even for a public repository.
func gitHubOrigin(ctx context.Context, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitReadTimeout)
	defer cancel()

	out, err := gitrepo.Output(ctx, dir, "remote", "get-url", "origin")
	if err != nil {
		return "", fmt.Errorf("%w (%s)", ErrNoGitHubOrigin, dir)
	}

	repo, ok := gitHubRepo(strings.TrimSpace(string(out)))
	if !ok {
		return "", fmt.Errorf("%w (%s)", ErrNoGitHubOrigin, dir)
	}

	return "https://" + gitHubHost + "/" + repo + ".git", nil
}

// gitHubRepo takes owner/repo out of git@github.com:o/r.git, ssh://git@github.com/o/r
// or https://github.com/o/r.
func gitHubRepo(origin string) (string, bool) {
	rest, scp := strings.CutPrefix(origin, "git@"+gitHubHost+":")
	if !scp {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Hostname(), gitHubHost) {
			return "", false
		}

		rest = u.Path
	}

	repo := strings.TrimSuffix(strings.Trim(rest, "/"), ".git")
	owner, name := path.Split(repo)

	return repo, owner != "" && name != "" && strings.Count(repo, "/") == 1
}
