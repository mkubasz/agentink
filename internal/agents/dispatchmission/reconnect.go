package dispatchmission

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/observed"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/gitworktree"
)

const (
	externalWorkflowLabel = "External Session"
	resolveBlockTimeout   = 2 * time.Second
	// registerGitTimeout is what a hook's 800 ms leave for git: without the answer
	// the hook posts no record.
	registerGitTimeout = 400 * time.Millisecond
)

// Register adopts a manually opened coding-agent session or re-attaches/reopens
// an existing mission when the owner restarts or resumes Claude/agy (Unix socket only).
func (h *Handler) Register(ctx context.Context, req api.RegisterMissionRequest) (api.RegisterMissionResponse, error) {
	agent := strings.ToLower(strings.TrimSpace(req.Agent))
	if agent == "" {
		return api.RegisterMissionResponse{}, fmt.Errorf("%w: agent is required", runtime.ErrUnknownProfile)
	}

	if err := runtime.ValidateTarget(agent); err != nil {
		return api.RegisterMissionResponse{}, err
	}

	missionID := strings.TrimSpace(req.MissionID)
	sessionID := strings.TrimSpace(req.AgentSessionID)
	event := strings.ToLower(strings.TrimSpace(req.Event))

	// Fast path: an already-running mission whose session and Rex block match
	// needs no Rex RPC and no new events.
	if existing, ok := h.lookupRegisteredMission(missionID, agent, sessionID); ok {
		if event == api.ActivitySessionEnd || h.isUnchangedRunning(existing, sessionID, req) {
			return asItIs(existing), nil
		}
	}

	// Resolve Rex block outside the mutex so IPC never blocks unrelated missions.
	rtKind, handleData := h.resolveHookHandle(ctx, req)

	var start gitrepo.State // git may take its time too

	if _, known := h.lookupRegisteredMission(missionID, agent, sessionID); !known && missionID == "" {
		gitCtx, cancel := context.WithTimeout(ctx, registerGitTimeout)
		start = gitrepo.ReadState(gitCtx, strings.TrimSpace(req.Cwd))

		cancel()
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if existing, ok := h.lookupRegisteredMission(missionID, agent, sessionID); ok {
		return h.registerExistingLocked(ctx, existing, req, sessionID, event, rtKind, handleData)
	}

	// If the caller explicitly supplied AGENTINK_MISSION_ID (e.g. a Scout expedition
	// or ad-hoc timeline run that is not a tracked mission), never create a duplicate
	// external mission for it.
	if missionID != "" {
		return api.RegisterMissionResponse{}, runtime.ErrMissionNotFound
	}

	if event == api.ActivitySessionEnd {
		return api.RegisterMissionResponse{}, runtime.ErrMissionNotFound
	}

	return h.registerNewLocked(ctx, req, missionID, agent, sessionID, rtKind, handleData, start)
}

func (h *Handler) lookupRegisteredMission(missionID, agent, sessionID string) (api.MissionView, bool) {
	if h.missions == nil {
		return api.MissionView{}, false
	}

	if missionID != "" {
		if v, ok := h.missions.Get(missionID); ok && v.Host == "" {
			return v, true
		}
	}

	if sessionID != "" {
		if v, ok := h.missions.FindByAgentSession(agent, sessionID); ok {
			return v, true
		}
	}

	return api.MissionView{}, false
}

func (h *Handler) isUnchangedRunning(existing api.MissionView, sessionID string, req api.RegisterMissionRequest) bool {
	if existing.Status != mission.MissionStatusRunning {
		return false
	}

	if sessionID != "" && existing.AgentSessionID != sessionID {
		return false
	}

	if block := strings.TrimSpace(req.RexBlock); block != "" {
		if existing.Handle["rex_block"] != block || existing.Handle["rex_session"] == "" {
			return false
		}
	}

	return true
}

func (h *Handler) registerExistingLocked(
	ctx context.Context,
	existing api.MissionView,
	req api.RegisterMissionRequest,
	sessionID, event, rtKind string,
	handleData map[string]string,
) (api.RegisterMissionResponse, error) {
	if event == api.ActivitySessionEnd {
		return asItIs(existing), nil
	}

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	streamProj := mission.StreamProject(existing.Project)

	if mission.IsTerminalMissionStatus(existing.Status) {
		// Only reopen a closed/finished/stopped mission on explicit SessionStart
		// (or an untagged register call), never on a late stale PostToolUse hook.
		if h.closingLocked(existing) || (event != "" && event != api.ActivitySessionStart) {
			return asItIs(existing), nil
		}

		reopenData := mission.MissionReopenedData{
			MissionID:      existing.MissionID,
			RuntimeKind:    rtKind,
			Handle:         handleData,
			ClearHandle:    len(handleData) == 0,
			AgentSessionID: sessionID,
			Model:          strings.TrimSpace(req.Model),
			Reason:         "reconnected via agent hook",
		}
		if err := h.publish(pubCtx, streamProj, existing.MissionID, mission.EventMissionReopened, reopenData); err != nil {
			return api.RegisterMissionResponse{}, err
		}

		updated, _ := h.missions.Get(existing.MissionID)
		resp := asItIs(updated)
		resp.Reopened = true

		return resp, nil
	}

	// Already active: attach session_id and/or updated Rex handle if changed.
	needsUpdate := (sessionID != "" && existing.AgentSessionID != sessionID) ||
		(len(handleData) > 0 && handleData["rex_block"] != existing.Handle["rex_block"])
	if needsUpdate {
		runData := mission.MissionRunningData{
			MissionID:      existing.MissionID,
			RuntimeKind:    rtKind,
			Handle:         handleData,
			AgentSessionID: sessionID,
		}
		if len(handleData) == 0 {
			runData.RuntimeKind = existing.RuntimeKind
			runData.Handle = existing.Handle
		}

		if err := h.publish(pubCtx, streamProj, existing.MissionID, mission.EventMissionRunning, runData); err != nil {
			return api.RegisterMissionResponse{}, err
		}
	}

	updated, _ := h.missions.Get(existing.MissionID)

	return asItIs(updated), nil
}

func asItIs(m api.MissionView) api.RegisterMissionResponse {
	return api.RegisterMissionResponse{MissionID: m.MissionID, Project: m.Project, Mission: m}
}

// closingLocked reports a mission that was stopped while Rex opens its pane. The pane is
// closed when Rex has answered: the agent that starts there meanwhile does not undo the
// stop.
func (h *Handler) closingLocked(m api.MissionView) bool {
	_, opening := h.opening[m.MissionID]

	return opening && m.EndUnconfirmed
}

func (h *Handler) registerNewLocked(
	ctx context.Context,
	req api.RegisterMissionRequest,
	missionID, agent, sessionID, rtKind string,
	handleData map[string]string,
	start gitrepo.State,
) (api.RegisterMissionResponse, error) {
	now := h.now().UTC()

	id := missionID
	if !activitylog.ValidID(id) {
		id = eventlog.NewID(now)
	}

	cwd := strings.TrimSpace(req.Cwd)
	if cwd != "" {
		cwd = filepath.Clean(cwd)
	}

	projSlug := strings.TrimSpace(req.Project)
	if projSlug == "" && cwd != "" {
		projSlug = h.matchProjectByCwd(cwd)
	}

	streamProj := mission.StreamProject(projSlug)

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	queued := mission.MissionQueuedData{
		MissionID:      id,
		Project:        projSlug,
		Cwd:            cwd,
		Workflow:       externalWorkflowLabel,
		Profile:        agent,
		Model:          strings.TrimSpace(req.Model),
		Prompt:         strings.TrimSpace(req.Prompt),
		RuntimeKind:    rtKind,
		AgentSessionID: sessionID,
	}
	if err := h.publish(pubCtx, streamProj, id, mission.EventMissionQueued, queued); err != nil {
		return api.RegisterMissionResponse{}, err
	}

	running := mission.MissionRunningData{
		MissionID:      id,
		RuntimeKind:    rtKind,
		Handle:         handleData,
		AgentSessionID: sessionID,
		StartCommit:    start.Head,
		StartDirty:     start.Dirty,
	}
	if err := h.publish(pubCtx, streamProj, id, mission.EventMissionRunning, running); err != nil {
		return api.RegisterMissionResponse{}, err
	}

	view, _ := h.missions.Get(id)

	return api.RegisterMissionResponse{
		MissionID: view.MissionID,
		Project:   view.Project,
		Created:   true,
		Mission:   view,
	}, nil
}

// Reopen relaunches a finished, failed, or stopped mission in Rex (resuming the
// saved agent session ID when available) and transitions it back to running.
func (h *Handler) Reopen(ctx context.Context, missionID string, req api.ReopenMissionRequest) (api.MissionView, error) {
	// Two that come at once would start two agents on one session.
	release, err := h.missions.Claim(ctx, missionID)
	if err != nil {
		return api.MissionView{}, err
	}

	defer release()

	m, ok := h.missions.Get(missionID)
	if err := mission.DecideReopen(m, ok, h.enableLaunch, h.runtime != nil); err != nil {
		return api.MissionView{}, err
	}

	proj, cwd, err := h.reopenTarget(m, req.Prompt)
	if err != nil {
		return api.MissionView{}, err
	}

	profCfg, err := h.profiles.Get(m.Profile)
	if err != nil {
		return api.MissionView{}, err
	}

	prompt := h.reopenPrompt(ctx, profCfg, proj, m, cwd, req.Prompt)

	prof, argv, env, err := h.profiles.BuildCommandWithOptions(m.Profile, m.Model, m.Effort, prompt, profiles.CommandOptions{
		SkipPermissions: req.SkipPermissions,
		ResumeSessionID: m.AgentSessionID,
	})
	if err != nil {
		return api.MissionView{}, err
	}

	streamProj := mission.StreamProject(m.Project)
	title := missionWindowTitle(m.Project, m.SpecID, prof.ID)

	if err := h.takeFolder(m.MissionID, cwd, req.ShareFolder); err != nil {
		return api.MissionView{}, err
	}

	defer h.opened(m.MissionID)

	if m.StartedAt == nil { // it was stopped in the queue: this is its start
		start := gitrepo.ReadState(ctx, cwd)
		m.StartCommit, m.StartDirty = start.Head, start.Dirty
	}

	handle, err := h.runtime.Launch(ctx, runtime.LaunchRequest{
		MissionID: m.MissionID,
		Project:   streamProj,
		Cwd:       cwd,
		Command:   argv,
		Env:       env,
		Title:     title,
	})

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	if err != nil {
		return api.MissionView{}, h.reopenFailed(pubCtx, m, cwd, handle, err)
	}

	reopenData := mission.MissionReopenedData{
		MissionID:      m.MissionID,
		RuntimeKind:    handle.RuntimeKind,
		Handle:         handle.Clone().Data,
		AgentSessionID: m.AgentSessionID,
		Reason:         mission.ReopenedByOwner,
		StartCommit:    m.StartCommit,
		StartDirty:     m.StartDirty,
	}
	if err := h.publish(pubCtx, streamProj, m.MissionID, mission.EventMissionReopened, reopenData); err != nil {
		if stopErr := h.runtime.Stop(pubCtx, handle); stopErr != nil {
			err = h.reopenFailed(pubCtx, m, cwd, handle, &runtime.LaunchCutError{Err: errors.Join(err, stopErr)})
		}

		return api.MissionView{}, err
	}

	updated, _ := h.missions.Get(m.MissionID)

	return updated, nil
}

// reopenTarget is the folder that the mission goes on in with what the owner asks. It
// must still be there; without its checkout the agent's git would work on the project's
// files around it.
func (h *Handler) reopenTarget(m api.MissionView, asked string) (api.Project, string, error) {
	proj, cwd, err := h.resolveTarget(m.Project, m.Cwd, true)
	if err == nil {
		err = checkProjectDir(cwd)
	}

	switch {
	case m.Worktree == nil:
	case errors.Is(err, runtime.ErrInvalidCwd), err == nil && !gitworktree.Made(m.Worktree.Dir):
		err = mission.ErrWorktreeMissing
	case err == nil:
		err = mission.CheckWorktree(mission.MissionQueuedData{Prompt: asked})
	}

	return proj, cwd, err
}

// reopenPrompt is what the owner adds for the agent, with the rules of its mission; it is
// empty when they add nothing.
func (h *Handler) reopenPrompt(ctx context.Context, prof profiles.ProfileConfig, proj api.Project, m api.MissionView, cwd, asked string) string {
	prompt := strings.TrimSpace(asked)
	if prompt == "" || observed.AgentOf([]string{prof.Binary}) == "" {
		return prompt
	}

	workflow := ""
	if m.SpecID != "" {
		workflow = m.Workflow
	}

	_, prompt, _ = h.composePrompt(ctx, prof, "", profiles.MissionProtocolContext{
		ProjectName: proj.Name,
		ProjectSlug: proj.Slug,
		Cwd:         cwd,
		SpecsDir:    proj.SpecsDir,
		SpecID:      m.SpecID,
		Workflow:    workflow,
	}, prompt)

	return prompt
}

// reopenFailed writes down a reopen that was cut after Rex was asked for the pane: its
// agent may run, in a pane that nobody knows when handle is empty. A refused one leaves
// the mission as it was.
func (h *Handler) reopenFailed(ctx context.Context, m api.MissionView, cwd string, handle runtime.LaunchHandle, launchErr error) error {
	var cut *runtime.LaunchCutError
	if !errors.As(launchErr, &cut) {
		return launchErr
	}

	streamProj := mission.StreamProject(m.Project)

	// The old pane goes with it: it would answer for the new one.
	if err := h.publish(ctx, streamProj, m.MissionID, mission.EventMissionReopened, mission.MissionReopenedData{
		MissionID: m.MissionID, RuntimeKind: h.runtime.Kind(), Handle: handle.Clone().Data, ClearHandle: true,
		AgentSessionID: m.AgentSessionID, Reason: mission.ReopenedByOwner, StartCommit: m.StartCommit, StartDirty: m.StartDirty,
	}); err != nil {
		return errors.Join(launchErr, err)
	}

	end := gitrepo.ReadState(ctx, cwd)

	if err := h.publish(ctx, streamProj, m.MissionID, mission.EventMissionFailed, mission.MissionFailedData{
		MissionID: m.MissionID, Reason: launchErr.Error(), EndUnconfirmed: true,
		EndState: mission.EndState{EndCommit: end.Head, EndDirty: end.Dirty},
	}); err != nil {
		return errors.Join(launchErr, err)
	}

	return launchErr
}

func (h *Handler) resolveHookHandle(ctx context.Context, req api.RegisterMissionRequest) (string, map[string]string) {
	block := strings.TrimSpace(req.RexBlock)
	session := strings.TrimSpace(req.RexSession)
	window := strings.TrimSpace(req.RexWindow)
	server := strings.TrimSpace(req.RexServer)

	if block == "" {
		return runtime.RuntimeKindExternal, nil
	}

	if session != "" && runtime.ValidateTarget(session) == nil && runtime.ValidateTarget(block) == nil {
		data := map[string]string{
			"rex_session": session,
			"rex_block":   block,
		}
		if window != "" && runtime.ValidateTarget(window) == nil {
			data["rex_window"] = window
		}

		if server != "" {
			data["rex_server"] = server
		}

		return rex.RuntimeKindRex, data
	}

	if br, ok := h.runtime.(runtime.BlockResolver); ok {
		rctx, cancel := context.WithTimeout(ctx, resolveBlockTimeout)
		defer cancel()

		if handle, err := br.ResolveBlock(rctx, server, session, block); err == nil && len(handle.Data) > 0 {
			return handle.RuntimeKind, handle.Clone().Data
		}
	}

	return runtime.RuntimeKindExternal, nil
}

func (h *Handler) matchProjectByCwd(cwd string) string {
	cleanCwd := filepath.Clean(cwd)
	bestSlug := ""
	bestLen := 0

	for _, p := range h.projects.List() {
		if strings.TrimSpace(p.Path) == "" {
			continue
		}

		cleanPath := filepath.Clean(p.Path)
		if cleanCwd == cleanPath || strings.HasPrefix(cleanCwd, cleanPath+string(filepath.Separator)) {
			if len(cleanPath) > bestLen {
				bestLen = len(cleanPath)
				bestSlug = p.Slug
			}
		}
	}

	return bestSlug
}
