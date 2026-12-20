package domain

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// LaunchDecisionInput captures the immutable projection state needed by
// DecideLaunch without performing any I/O (Decider pattern).
type LaunchDecisionInput struct {
	EnableLaunch  bool
	HasRuntime    bool
	ActiveCount   int
	InFlightCount int
	QueuedPending int
	MaxActive     int
	QueueOnLimit  bool
	MaxQueueSize  int
	HasDuplicate  bool
	Duplicate     api.MissionView
	MissionID     string
	Project       string
	Cwd           string
	SpecID        string
	Workflow      string
	Stage         string
	Profile       string
	Model         string
	Effort        string
	Prompt        string
	RuntimeKind   string
	IdempKey      string
	SkillItems    []api.SkillPreviewItem
}

// LaunchDecision is the pure output of DecideLaunch.
type LaunchDecision struct {
	Deduplicated bool
	QueuedOnly   bool
	Existing     api.MissionView
	Queued       MissionQueuedData
	Launching    MissionLaunchingData
}

// DecideLaunch validates mission launch invariants and returns either an
// existing deduplicated mission, a queued-only decision when waiting for a slot,
// or the pure Queued+Launching event payloads for immediate dispatch.
func DecideLaunch(in LaunchDecisionInput) (LaunchDecision, error) {
	if !in.EnableLaunch {
		return LaunchDecision{}, ErrLaunchDisabled
	}

	if !in.HasRuntime {
		return LaunchDecision{}, ErrRuntimeUnavailable
	}

	if in.HasDuplicate {
		return LaunchDecision{Deduplicated: true, Existing: in.Duplicate}, nil
	}

	queued := MissionQueuedData{
		MissionID:      in.MissionID,
		Project:        in.Project,
		Cwd:            in.Cwd,
		SpecID:         in.SpecID,
		Workflow:       in.Workflow,
		Stage:          in.Stage,
		Profile:        in.Profile,
		Model:          in.Model,
		Effort:         in.Effort,
		Prompt:         in.Prompt,
		RuntimeKind:    in.RuntimeKind,
		IdempotencyKey: in.IdempKey,
		SkillItems:     append([]api.SkillPreviewItem(nil), in.SkillItems...),
	}

	if in.QueueOnLimit {
		if in.MaxActive > 0 && (in.InFlightCount >= in.MaxActive || in.QueuedPending > 0) {
			if in.MaxQueueSize > 0 && in.QueuedPending >= in.MaxQueueSize {
				return LaunchDecision{}, ErrMaxActiveMissions
			}

			return LaunchDecision{
				QueuedOnly: true,
				Queued:     queued,
			}, nil
		}
	} else if in.MaxActive > 0 && in.ActiveCount >= in.MaxActive {
		return LaunchDecision{}, ErrMaxActiveMissions
	}

	return LaunchDecision{
		Queued: queued,
		Launching: MissionLaunchingData{
			MissionID:   in.MissionID,
			RuntimeKind: in.RuntimeKind,
		},
	}, nil
}

// LaunchOutcomeDecision is the pure result of evaluating a completed
// Runtime.Launch attempt against the mission's current state.
type LaunchOutcomeDecision struct {
	EmitFailed        bool
	Failed            MissionFailedData
	EmitRunning       bool
	Running           MissionRunningData
	CloseOrphanHandle bool
}

// DecideLaunchOutcome decides which event (or orphan handle cleanup) follows
// Runtime.Launch without doing any I/O.
func DecideLaunchOutcome(missionID string, current api.MissionView, hasCurrent bool, handle LaunchHandle, launchErr error) LaunchOutcomeDecision {
	if launchErr != nil {
		return LaunchOutcomeDecision{
			EmitFailed: true,
			Failed: MissionFailedData{
				MissionID: missionID,
				Reason:    launchErr.Error(),
			},
		}
	}

	if hasCurrent && IsTerminalMissionStatus(current.Status) {
		return LaunchOutcomeDecision{CloseOrphanHandle: true}
	}

	return LaunchOutcomeDecision{
		EmitRunning: true,
		Running: MissionRunningData{
			MissionID:   missionID,
			RuntimeKind: handle.RuntimeKind,
			Handle:      handle.Clone().Data,
		},
	}
}

// StopDecision is the pure result of DecideStop.
type StopDecision struct {
	CallRuntimeStop bool
	Stopped         MissionStoppedData
}

// DecideStop validates stop invariants against the current mission snapshot
// and returns whether Runtime.Stop must run plus the MissionStopped payload.
func DecideStop(cur api.MissionView, found, enableLaunch, hasRuntime bool, reason string) (StopDecision, error) {
	if !enableLaunch {
		return StopDecision{}, ErrLaunchDisabled
	}

	if !found {
		return StopDecision{}, ErrMissionNotFound
	}

	if IsTerminalMissionStatus(cur.Status) {
		return StopDecision{}, ErrMissionTerminal
	}

	// A mission on a machine has no handle here, and the agent may be starting
	// there. One that was started in a terminal there is only marked.
	needsRuntime := len(cur.Handle) > 0 || (cur.Host != "" && cur.Origin != OriginTerminal)
	if needsRuntime && !hasRuntime {
		return StopDecision{}, ErrRuntimeUnavailable
	}

	if reason == "" {
		reason = "stopped by owner"
	}

	return StopDecision{
		CallRuntimeStop: needsRuntime,
		Stopped: MissionStoppedData{
			MissionID: cur.MissionID,
			Reason:    reason,
		},
	}, nil
}

// DecideReopen validates reopen invariants against the current mission snapshot
// without performing any I/O. Only terminal missions can be reopened.
func DecideReopen(cur api.MissionView, found, enableLaunch, hasRuntime bool) error {
	if !enableLaunch {
		return ErrLaunchDisabled
	}

	if !hasRuntime {
		return ErrRuntimeUnavailable
	}

	if !found {
		return ErrMissionNotFound
	}

	if cur.Host != "" {
		return onMachine(cur)
	}

	if !IsTerminalMissionStatus(cur.Status) {
		return ErrMissionAlreadyActive
	}

	return nil
}

// onMachine says what to type on the machine: a session goes on only where its
// files are.
func onMachine(m api.MissionView) error {
	if m.AgentSessionID == "" || m.RemoteDir == "" {
		return fmt.Errorf("%w: it ran on %s", ErrHostMission, m.Host)
	}

	// Only Claude Code tells a machine's hub its session, so the command is its own.
	return fmt.Errorf("%w: type on %s: cd %s && claude --resume %s", ErrHostMission, m.Host, m.RemoteDir, m.AgentSessionID)
}

// HostLaunchInput carries the facts that DecideHostLaunch needs.
type HostLaunchInput struct {
	EnableLaunch bool
	Host         string
	Reach        HostReach
	Live         []api.MissionView // active missions on every machine
	Project      string
	SpecID       string
}

// DecideHostLaunch says why the hub refuses a launch on a machine before it exists
// as a mission. The machine has the last word on its limit.
func DecideHostLaunch(in HostLaunchInput) error {
	if !in.EnableLaunch {
		return ErrLaunchDisabled
	}

	if err := in.Reach.Err(in.Host); err != nil {
		return err
	}

	if _, busy := HostBusy(in); busy {
		return fmt.Errorf("%w: %s", ErrHostSpecBusy, in.SpecID)
	}

	if HostFull(in) {
		return fmt.Errorf("%w: %s (%d)", ErrHostLimit, in.Host, in.Reach.Limit)
	}

	return nil
}

// HostFull reports whether the machine runs as many missions as it last said it may.
// A mission from a terminal there takes no place.
func HostFull(in HostLaunchInput) bool {
	live := 0

	for _, m := range in.Live {
		if m.Host == in.Host && m.Origin != OriginTerminal {
			live++
		}
	}

	return in.Reach.Limit > 0 && live >= in.Reach.Limit
}

// HostBusy finds a live mission of the same spec on any machine: two of them would
// work on one branch.
func HostBusy(in HostLaunchInput) (api.MissionView, bool) {
	for _, m := range in.Live {
		if in.SpecID != "" && m.Project == in.Project && strings.EqualFold(m.SpecID, in.SpecID) {
			return m, true
		}
	}

	return api.MissionView{}, false
}

// HostDecision is the event that a machine's report leads to. Type is empty when
// the report changes nothing.
type HostDecision struct {
	Type string
	Data any
}

// DecideHostReport turns a machine's report about a mission into an event. A state
// that ended a mission stays, and a mission that runs does not start again.
func DecideHostReport(cur api.MissionView, r api.HostMissionItem) HostDecision {
	if IsTerminalMissionStatus(cur.Status) {
		return HostDecision{}
	}

	// The owner asked for the end: until it comes nothing else is worth saying.
	note := r.Note
	if cur.HostNote == StopWaitingNote(cur.Host) {
		note = cur.HostNote
	}

	id := cur.MissionID

	switch r.Status {
	case MissionStatusLaunching:
		if cur.Status == MissionStatusRunning || (cur.Status == MissionStatusLaunching && note == cur.HostNote) {
			return HostDecision{}
		}

		return HostDecision{EventMissionLaunching, MissionLaunchingData{MissionID: id, RuntimeKind: RuntimeKindHost, HostNote: note}}
	case MissionStatusRunning:
		if saysNothingNew(cur, note, r) {
			return HostDecision{}
		}

		return HostDecision{EventMissionRunning, MissionRunningData{
			MissionID: id, RuntimeKind: RuntimeKindHost, HostNote: note, RemoteDir: r.RemoteDir, StartCommit: r.StartCommit, Skipped: r.Skipped,
		}}
	case MissionStatusFinished:
		code := 0
		if r.ExitCode != nil {
			code = *r.ExitCode
		}

		return HostDecision{EventMissionFinished, MissionFinishedData{MissionID: id, ExitCode: code}}
	case MissionStatusFailed:
		return HostDecision{EventMissionFailed, MissionFailedData{MissionID: id, ExitCode: r.ExitCode, Reason: r.Reason}}
	case MissionStatusStopped:
		return HostDecision{EventMissionStopped, MissionStoppedData{MissionID: id, Reason: r.Reason}}
	default:
		return HostDecision{}
	}
}

// saysNothingNew is true for a running mission that is reported running as before.
func saysNothingNew(cur api.MissionView, note string, r api.HostMissionItem) bool {
	return cur.Status == MissionStatusRunning && note == cur.HostNote && r.RemoteDir == cur.RemoteDir && slices.Equal(r.Skipped, cur.HostSkipped)
}

// DecideHostLaunchOutcome settles a launch that the machine refused or lost. One
// that went well said so by its own report already.
func DecideHostLaunchOutcome(cur api.MissionView, out HostOutcome) HostDecision {
	switch out.State {
	case HostRefused:
		return DecideHostReport(cur, api.HostMissionItem{Status: MissionStatusFailed, Reason: out.Reason})
	case HostUncertain:
		return DecideHostReport(cur, api.HostMissionItem{Status: MissionStatusLaunching, Note: HostNoteUncertain})
	default:
		return HostDecision{}
	}
}

// DecideHostStopRefused takes the note of a stop away: the mission goes on. One that
// did not run yet gets the note that it had before. When that is a stop as well, an
// earlier one is still on its way.
func DecideHostStopRefused(cur api.MissionView, before string) HostDecision {
	if IsTerminalMissionStatus(cur.Status) || cur.HostNote != StopWaitingNote(cur.Host) || before == cur.HostNote {
		return HostDecision{}
	}

	if cur.Status == MissionStatusRunning {
		return HostDecision{EventMissionRunning, MissionRunningData{MissionID: cur.MissionID, RuntimeKind: RuntimeKindHost}}
	}

	return HostDecision{EventMissionLaunching, MissionLaunchingData{MissionID: cur.MissionID, RuntimeKind: RuntimeKindHost, HostNote: before}}
}

// DecideHostStopWaiting writes down that the owner asked for the end.
func DecideHostStopWaiting(cur api.MissionView) HostDecision {
	note := StopWaitingNote(cur.Host)
	if IsTerminalMissionStatus(cur.Status) || cur.HostNote == note {
		return HostDecision{}
	}

	if cur.Status == MissionStatusRunning {
		return HostDecision{EventMissionRunning, MissionRunningData{MissionID: cur.MissionID, RuntimeKind: RuntimeKindHost, HostNote: note}}
	}

	return HostDecision{EventMissionLaunching, MissionLaunchingData{MissionID: cur.MissionID, RuntimeKind: RuntimeKindHost, HostNote: note}}
}
