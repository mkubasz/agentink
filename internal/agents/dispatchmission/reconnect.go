package dispatchmission

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

const (
	externalWorkflowLabel = "External Session"
	resolveBlockTimeout   = 2 * time.Second
	// registerGitTimeout is what a hook's 800 ms leave for git: without the answer
	// the hook posts no record.
	registerGitTimeout = 400 * time.Millisecond
)

type projectLister interface {
	List() []api.Project
}

// Register adopts a manually opened coding-agent session or re-attaches/reopens
// an existing mission when the owner restarts or resumes Claude/agy (Unix socket only).
func (h *Handler) Register(ctx context.Context, req api.RegisterMissionRequest) (api.RegisterMissionResponse, error) {
	agent := strings.ToLower(strings.TrimSpace(req.Agent))
	if agent == "" {
		return api.RegisterMissionResponse{}, fmt.Errorf("%w: agent is required", domain.ErrUnknownProfile)
	}

	if err := domain.ValidateTarget(agent); err != nil {
		return api.RegisterMissionResponse{}, err
	}

	missionID := strings.TrimSpace(req.MissionID)
	sessionID := strings.TrimSpace(req.AgentSessionID)
	event := strings.ToLower(strings.TrimSpace(req.Event))

	// Fast path: an already-running mission whose session and Rex block match
	// needs no Rex RPC and no new events.
	if existing, ok := h.lookupRegisteredMission(missionID, agent, sessionID); ok {
		if h.isUnchangedRunning(existing, sessionID, req) {
			return api.RegisterMissionResponse{
				MissionID: existing.MissionID,
				Project:   existing.Project,
				Mission:   existing,
			}, nil
		}

		if event == api.ActivitySessionEnd {
			return api.RegisterMissionResponse{
				MissionID: existing.MissionID,
				Project:   existing.Project,
				Mission:   existing,
			}, nil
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
		return api.RegisterMissionResponse{}, domain.ErrMissionNotFound
	}

	if event == api.ActivitySessionEnd {
		return api.RegisterMissionResponse{}, domain.ErrMissionNotFound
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
	if existing.Status != domain.MissionStatusRunning {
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
		return api.RegisterMissionResponse{
			MissionID: existing.MissionID,
			Project:   existing.Project,
			Mission:   existing,
		}, nil
	}

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	streamProj := domain.StreamProject(existing.Project)

	if domain.IsTerminalMissionStatus(existing.Status) {
		// Only reopen a closed/finished/stopped mission on explicit SessionStart
		// (or an untagged register call), never on a late stale PostToolUse hook.
		if event != "" && event != api.ActivitySessionStart {
			return api.RegisterMissionResponse{
				MissionID: existing.MissionID,
				Project:   existing.Project,
				Mission:   existing,
			}, nil
		}

		reopenData := domain.MissionReopenedData{
			MissionID:      existing.MissionID,
			RuntimeKind:    rtKind,
			Handle:         handleData,
			ClearHandle:    len(handleData) == 0,
			AgentSessionID: sessionID,
			Model:          strings.TrimSpace(req.Model),
			Reason:         "reconnected via agent hook",
		}
		if err := h.publish(pubCtx, streamProj, existing.MissionID, domain.EventMissionReopened, reopenData); err != nil {
			return api.RegisterMissionResponse{}, err
		}

		updated, _ := h.missions.Get(existing.MissionID)

		return api.RegisterMissionResponse{
			MissionID: updated.MissionID,
			Project:   updated.Project,
			Reopened:  true,
			Mission:   updated,
		}, nil
	}

	// Already active: attach session_id and/or updated Rex handle if changed.
	needsUpdate := (sessionID != "" && existing.AgentSessionID != sessionID) ||
		(len(handleData) > 0 && handleData["rex_block"] != existing.Handle["rex_block"])
	if needsUpdate {
		runData := domain.MissionRunningData{
			MissionID:      existing.MissionID,
			RuntimeKind:    rtKind,
			Handle:         handleData,
			AgentSessionID: sessionID,
		}
		if len(handleData) == 0 {
			runData.RuntimeKind = existing.RuntimeKind
			runData.Handle = existing.Handle
		}

		if err := h.publish(pubCtx, streamProj, existing.MissionID, domain.EventMissionRunning, runData); err != nil {
			return api.RegisterMissionResponse{}, err
		}
	}

	updated, _ := h.missions.Get(existing.MissionID)

	return api.RegisterMissionResponse{
		MissionID: updated.MissionID,
		Project:   updated.Project,
		Mission:   updated,
	}, nil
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

	streamProj := domain.StreamProject(projSlug)

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	queued := domain.MissionQueuedData{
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
	if err := h.publish(pubCtx, streamProj, id, domain.EventMissionQueued, queued); err != nil {
		return api.RegisterMissionResponse{}, err
	}

	running := domain.MissionRunningData{
		MissionID:      id,
		RuntimeKind:    rtKind,
		Handle:         handleData,
		AgentSessionID: sessionID,
		StartCommit:    start.Head,
		StartDirty:     start.Dirty,
	}
	if err := h.publish(pubCtx, streamProj, id, domain.EventMissionRunning, running); err != nil {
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
	if err := domain.DecideReopen(m, ok, h.enableLaunch, h.runtime != nil); err != nil {
		return api.MissionView{}, err
	}

	proj, cwd, err := h.resolveTarget(m.Project, m.Cwd, true)
	if err != nil {
		return api.MissionView{}, err
	}

	if err := checkProjectDir(cwd); err != nil {
		return api.MissionView{}, err
	}

	profCfg, err := h.profiles.Get(m.Profile)
	if err != nil {
		return api.MissionView{}, err
	}

	prompt := strings.TrimSpace(req.Prompt)
	if prompt != "" && domain.AgentOf([]string{profCfg.Binary}) != "" {
		wfForResume := ""
		if m.SpecID != "" {
			wfForResume = m.Workflow
		}

		_, prompt, _ = h.composePrompt(ctx, profCfg, "", domain.MissionProtocolContext{
			ProjectName: proj.Name,
			ProjectSlug: proj.Slug,
			Cwd:         cwd,
			SpecsDir:    proj.SpecsDir,
			SpecID:      m.SpecID,
			Workflow:    wfForResume,
		}, prompt)
	}

	prof, argv, env, err := h.profiles.BuildCommandWithOptions(m.Profile, m.Model, m.Effort, prompt, domain.CommandOptions{
		SkipPermissions: req.SkipPermissions,
		ResumeSessionID: m.AgentSessionID,
	})
	if err != nil {
		return api.MissionView{}, err
	}

	streamProj := domain.StreamProject(m.Project)
	title := missionWindowTitle(m.Project, m.SpecID, prof.ID)

	handle, err := h.runtime.Launch(ctx, domain.LaunchRequest{
		MissionID: m.MissionID,
		Project:   streamProj,
		Cwd:       cwd,
		Command:   argv,
		Env:       env,
		Title:     title,
	})
	if err != nil {
		return api.MissionView{}, err
	}

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	reopenData := domain.MissionReopenedData{
		MissionID:      m.MissionID,
		RuntimeKind:    handle.RuntimeKind,
		Handle:         handle.Clone().Data,
		AgentSessionID: m.AgentSessionID,
		Reason:         "reopened by owner",
	}
	if err := h.publish(pubCtx, streamProj, m.MissionID, domain.EventMissionReopened, reopenData); err != nil {
		_ = h.runtime.Stop(pubCtx, handle)

		return api.MissionView{}, err
	}

	updated, _ := h.missions.Get(m.MissionID)

	return updated, nil
}

func (h *Handler) resolveHookHandle(ctx context.Context, req api.RegisterMissionRequest) (string, map[string]string) {
	block := strings.TrimSpace(req.RexBlock)
	session := strings.TrimSpace(req.RexSession)
	window := strings.TrimSpace(req.RexWindow)
	server := strings.TrimSpace(req.RexServer)

	if block == "" {
		return domain.RuntimeKindExternal, nil
	}

	if session != "" && domain.ValidateTarget(session) == nil && domain.ValidateTarget(block) == nil {
		data := map[string]string{
			"rex_session": session,
			"rex_block":   block,
		}
		if window != "" && domain.ValidateTarget(window) == nil {
			data["rex_window"] = window
		}

		if server != "" {
			data["rex_server"] = server
		}

		return domain.RuntimeKindRex, data
	}

	if br, ok := h.runtime.(domain.BlockResolver); ok {
		rctx, cancel := context.WithTimeout(ctx, resolveBlockTimeout)
		defer cancel()

		if handle, err := br.ResolveBlock(rctx, server, session, block); err == nil && len(handle.Data) > 0 {
			return handle.RuntimeKind, handle.Clone().Data
		}
	}

	return domain.RuntimeKindExternal, nil
}

func (h *Handler) matchProjectByCwd(cwd string) string {
	lister, ok := h.projects.(projectLister)
	if !ok {
		return ""
	}

	cleanCwd := filepath.Clean(cwd)
	bestSlug := ""
	bestLen := 0

	for _, p := range lister.List() {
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
