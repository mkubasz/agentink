package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/agents/recordactivity"
	hostsdomain "github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// hostCommander puts the missions' commands on the link (ADR 0022). The two
// contexts know nothing of each other, so the words are changed here.
type hostCommander struct {
	hosts    *hostsdomain.Hosts
	link     *hostlink.Handler
	missions *mission.Missions
}

func (c hostCommander) Reach(host string) runtime.HostReach {
	if _, ok := c.hosts.Get(host); !ok {
		return runtime.HostReach{}
	}

	v := c.hosts.View(host)
	c.link.Fill(&v)

	return runtime.HostReach{State: v.Reach, Limit: v.Limit}
}

func (c hostCommander) Enqueue(ctx context.Context, host string, cmd runtime.HostCommand) (string, error) {
	out := &hostpb.Command{}

	switch {
	case cmd.Launch != nil:
		out.Body = &hostpb.Command_Launch{Launch: launchMessage(cmd.MissionID, cmd.Launch)}
	case cmd.Input != nil:
		out.Body = &hostpb.Command_Input{Input: &hostpb.Input{MissionId: cmd.MissionID, Text: cmd.Input.Text, Key: cmd.Input.Key}}
	default:
		// The machine may not know the mission, and has to say about which project it is.
		m, _ := c.missions.Get(cmd.MissionID)
		out.Body = &hostpb.Command_Stop{Stop: &hostpb.Stop{MissionId: cmd.MissionID, Project: m.Project}}
	}

	id, err := c.link.Enqueue(ctx, host, out)
	if errors.Is(err, hostlink.ErrNoHost) {
		return "", fmt.Errorf("%w: %s", runtime.ErrUnknownHost, host)
	}

	return id, err
}

func launchMessage(id string, l *runtime.HostLaunch) *hostpb.Launch {
	return &hostpb.Launch{
		MissionId: id, Project: l.Project, OriginUrl: l.OriginURL, SpecId: l.SpecID, Workflow: l.Workflow, Profile: l.Profile,
		Model: l.Model, Effort: l.Effort, SkipPermissions: l.SkipPermissions, Prompt: l.Prompt, ModulesBlock: l.ModulesBlock, Tags: l.Tags,
		IdempotencyKey: l.IdempotencyKey, AuthorName: l.AuthorName, AuthorEmail: l.AuthorEmail,
	}
}

func (c hostCommander) Wait(ctx context.Context, host, id string) (runtime.HostOutcome, error) {
	out, err := c.link.Wait(ctx, host, id)
	if err != nil && ctx.Err() != nil {
		return runtime.HostOutcome{}, fmt.Errorf("%w: %s", runtime.ErrHostPending, host)
	}

	return runtime.HostOutcome{State: out.State, Reason: out.Reason}, err
}

// hostMissions is what a revoke has to know of the missions.
type hostMissions struct{ a *App }

func (m hostMissions) Live(host string) int { return m.a.dispatch.LiveOnHost(host) }

func (m hostMissions) End(ctx context.Context, host string) error {
	return m.a.dispatch.EndOnHost(ctx, host)
}

// settleHostCommand hears how a command ended, before anybody who waits for it.
func (a *App) settleHostCommand(ctx context.Context, _ string, c *hostpb.Command, out hostlink.Outcome) error {
	end := runtime.HostOutcome{State: out.State, Reason: out.Reason}

	if l := c.GetLaunch(); l != nil {
		return a.dispatch.SettleHostLaunch(ctx, l.GetMissionId(), end)
	}

	if s := c.GetStop(); s != nil {
		return a.dispatch.SettleHostStop(ctx, s.GetMissionId(), end)
	}

	if ans := c.GetAnswers(); ans != nil {
		a.settleHostAnswers(ctx, ans, out)
	}

	return nil
}

// compareHost takes the missions a machine lists when it connects.
func (a *App) compareHost(ctx context.Context, host string, missions []*hostpb.HostMission, waiting map[string]bool) error {
	listed := make([]mission.HostListed, 0, len(missions))

	for _, m := range missions {
		project := m.GetProject()
		_, err := a.registry.Get(project)

		listed = append(listed, mission.HostListed{
			MissionID: m.GetMissionId(), Status: m.GetStatus(), Granted: err == nil && a.hosts.Granted(host, project), RemoteDir: m.GetRemoteDir(),
			Queued: mission.QueuedData{
				Project: project, SpecID: m.GetSpecId(), Workflow: m.GetWorkflow(), Profile: m.GetProfile(), Model: m.GetModel(),
				AgentSessionID: m.GetAgentSessionId(), Origin: m.GetOrigin(),
			},
		})
	}

	return a.dispatch.CompareHost(ctx, host, listed, waiting)
}

// sinkFunc takes items of one kind.
type sinkFunc func(ctx context.Context, host string, it hostlink.Item) (hostlink.Outcome, error)

func (f sinkFunc) Apply(ctx context.Context, host string, it hostlink.Item) (hostlink.Outcome, error) {
	return f(ctx, host, it)
}

func (a *App) hostSinks() map[string]hostlink.Sink {
	return map[string]hostlink.Sink{
		"mission": sinkFunc(a.takeHostMission), "activity": sinkFunc(a.takeHostActivity),
		"question": sinkFunc(a.takeHostQuestion), "withdraw": sinkFunc(a.takeHostWithdraw),
		"branch": sinkFunc(a.takeHostBranch),
	}
}

func refusedItem(reason string) (hostlink.Outcome, error) {
	return hostlink.Outcome{State: hostlink.Refused, Reason: reason}, nil
}

// What a machine says of a mission's directory goes into commands later, so only the
// characters that a machine itself allows are let in.
var (
	sessionIDRe  = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]{0,127})?$`)
	remoteDirRe  = regexp.MustCompile(`^/[A-Za-z0-9._/-]*$`)
	hostCommitRe = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	hostStates   = []string{
		mission.MissionStatusLaunching, mission.MissionStatusRunning, mission.MissionStatusFinished,
		mission.MissionStatusFailed, mission.MissionStatusStopped,
	}
)

const (
	maxHostNote    = 64
	maxHostReason  = 300
	maxHostSkipped = 50
	maxRemoteDir   = 1024
)

func (a *App) takeHostMission(ctx context.Context, host string, it hostlink.Item) (hostlink.Outcome, error) {
	var r api.HostMissionItem
	if err := json.Unmarshal(it.Payload, &r); err != nil {
		return refusedItem("not a mission")
	}

	switch {
	case !slices.Contains(hostStates, r.Status):
		return refusedItem("not a state of a mission: " + hostlink.OneLine(r.Status, maxHostNote))
	case len(r.RemoteDir) > maxRemoteDir, r.RemoteDir != "" && (!remoteDirRe.MatchString(r.RemoteDir) || path.Clean(r.RemoteDir) != r.RemoteDir):
		return refusedItem("not a directory the hub can use")
	case r.StartCommit != "" && !hostCommitRe.MatchString(r.StartCommit):
		return refusedItem("not a commit")
	}

	r.Note, r.Reason = hostlink.OneLine(r.Note, maxHostNote), hostlink.OneLine(r.Reason, maxHostReason)

	r.Skipped = r.Skipped[:min(len(r.Skipped), maxHostSkipped)]
	for i, s := range r.Skipped {
		r.Skipped[i] = hostlink.OneLine(s, maxHostReason)
	}

	err := a.dispatch.ApplyHostReport(ctx, host, it.MissionID, it.At, r)
	if errors.Is(err, runtime.ErrMissionNotFound) {
		return refusedItem(notItsMission)
	}

	return hostlink.Outcome{State: hostlink.Accepted}, err
}

// takeHostActivity puts an agent's entry into the mission's timeline, as the hook of
// a mission here does. The entries of a mission that was deleted are dropped.
func (a *App) takeHostActivity(ctx context.Context, host string, it hostlink.Item) (hostlink.Outcome, error) {
	m, ok := a.missions.Get(it.MissionID)
	if !ok {
		return hostlink.Outcome{State: hostlink.Accepted}, nil
	}

	if m.Host != host {
		return refusedItem(notItsMission)
	}

	var rec api.MissionActivity
	if err := json.Unmarshal(it.Payload, &rec); err != nil {
		return refusedItem("not an entry of activity")
	}

	// `agentink-cli` tells the owner to type it after `claude --resume`.
	if !sessionIDRe.MatchString(rec.AgentSessionID) {
		return refusedItem("not the id of a session")
	}

	rec.Project = m.Project

	// The item's time is the hub's: the machine moved it by the clocks' difference.
	if !it.At.IsZero() {
		rec.At = it.At
	}

	_, err := a.recordActivity.Handle(ctx, recordactivity.Record{ID: m.MissionID, Activity: rec, Origin: &api.OriginSeq{Epoch: it.Epoch, N: it.N}})

	switch {
	case err == nil:
		return hostlink.Outcome{State: hostlink.Accepted}, nil
	case errors.Is(err, activity.ErrBadActivity), errors.Is(err, recordactivity.ErrMismatch):
		return refusedItem(err.Error())
	default:
		return hostlink.Outcome{}, err
	}
}
