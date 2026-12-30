package mission

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/domain/runtime"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// LaunchDecisionInput captures the immutable projection state needed by
// DecideLaunch without performing any I/O (Decider pattern).
type LaunchDecisionInput struct {
	EnableLaunch  bool
	HasRuntime    bool
	ActiveCount   int
	WaitsFor      *api.MissionWait // nil when it may start now
	QueuedPending int
	MaxActive     int
	QueueOnLimit  bool
	MaxQueueSize  int
	HasDuplicate  bool
	Duplicate     api.MissionView
	Order         QueuedData // what was asked for
	StartCommit   string
	StartDirty    int
}

// LaunchDecision is the pure output of DecideLaunch.
type LaunchDecision struct {
	Deduplicated bool
	QueuedOnly   bool
	Existing     api.MissionView
	Queued       QueuedData
	Launching    LaunchingData
}

// DecideLaunch validates mission launch invariants and returns either an
// existing deduplicated mission, a queued-only decision when it has to wait,
// or the pure Queued+Launching event payloads for immediate dispatch.
func DecideLaunch(in LaunchDecisionInput) (LaunchDecision, error) {
	if !in.EnableLaunch {
		return LaunchDecision{}, runtime.ErrLaunchDisabled
	}

	if !in.HasRuntime {
		return LaunchDecision{}, runtime.ErrRuntimeUnavailable
	}

	if in.HasDuplicate {
		return LaunchDecision{Deduplicated: true, Existing: in.Duplicate}, nil
	}

	queued := in.Order
	queued.Restorable = true // a hub that is restarted goes on with it

	switch {
	case in.QueueOnLimit && in.WaitsFor != nil:
		if in.MaxQueueSize > 0 && in.QueuedPending >= in.MaxQueueSize {
			return LaunchDecision{}, runtime.ErrMaxActiveMissions
		}

		return LaunchDecision{QueuedOnly: true, Queued: queued}, nil
	case !in.QueueOnLimit && in.MaxActive > 0 && in.ActiveCount >= in.MaxActive:
		return LaunchDecision{}, runtime.ErrMaxActiveMissions
	case isFolderWait(in.WaitsFor):
		return LaunchDecision{}, &FolderHeldError{Holder{
			MissionID: in.WaitsFor.MissionID, Unsure: in.WaitsFor.Reason == WaitsForUnsureFolder,
		}}
	case in.WaitsFor != nil:
		return LaunchDecision{QueuedOnly: true, Queued: queued}, nil
	}

	return LaunchDecision{
		Queued: queued,
		Launching: LaunchingData{
			MissionID:   queued.MissionID,
			RuntimeKind: queued.RuntimeKind,
			StartCommit: in.StartCommit,
			StartDirty:  in.StartDirty,
		},
	}, nil
}

func isFolderWait(w *api.MissionWait) bool {
	return w != nil && w.MissionID != "" && (w.Reason == WaitsForFolder || w.Reason == WaitsForUnsureFolder)
}

// LaunchOutcomeDecision is the pure result of evaluating a completed
// Runtime.Launch attempt against the mission's current state.
type LaunchOutcomeDecision struct {
	EmitFailed        bool
	Failed            FailedData
	EmitRunning       bool
	Running           RunningData
	CloseOrphanHandle bool
	ConfirmEnd        bool // no agent was started, also when it ended meanwhile
}

// DecideLaunchOutcome decides which event (or orphan handle cleanup) follows
// Runtime.Launch without doing any I/O. A mission that ended while Rex opened its
// pane stays ended; the answer only says whether its agent runs.
func DecideLaunchOutcome(missionID string, current api.MissionView, hasCurrent bool, handle runtime.LaunchHandle, launchErr error) LaunchOutcomeDecision {
	var cut *runtime.LaunchCutError

	ended := hasCurrent && IsTerminalMissionStatus(current.Status)
	unsure := errors.As(launchErr, &cut)

	switch {
	case launchErr != nil && ended:
		return LaunchOutcomeDecision{ConfirmEnd: !unsure}
	case launchErr != nil:
		return LaunchOutcomeDecision{
			EmitFailed: true,
			ConfirmEnd: !unsure,
			Failed: FailedData{
				MissionID:      missionID,
				Reason:         launchErr.Error(),
				EndUnconfirmed: unsure,
			},
		}
	}

	return LaunchOutcomeDecision{
		CloseOrphanHandle: ended,
		EmitRunning:       !ended,
		Running: RunningData{
			MissionID:   missionID,
			RuntimeKind: handle.RuntimeKind,
			Handle:      handle.Clone().Data,
		},
	}
}

// StopDecision is the pure result of DecideStop.
type StopDecision struct {
	CallRuntimeStop bool
	Stopped         StoppedData
}

// DecideStop validates stop invariants against the current mission snapshot
// and returns whether Runtime.Stop must run plus the MissionStopped payload. One that
// waits has no agent, so it can be stopped while launching is off too.
func DecideStop(cur api.MissionView, found, enableLaunch, hasRuntime bool, reason string) (StopDecision, error) {
	if waits := found && cur.Status == MissionStatusQueued && cur.Host == ""; !enableLaunch && !waits {
		return StopDecision{}, runtime.ErrLaunchDisabled
	}

	if !found {
		return StopDecision{}, runtime.ErrMissionNotFound
	}

	if IsTerminalMissionStatus(cur.Status) {
		return StopDecision{}, runtime.ErrMissionTerminal
	}

	// A mission on a machine has no handle here, and the agent may be starting
	// there. One that was started in a terminal there is only marked.
	needsRuntime := len(cur.Handle) > 0 || (cur.Host != "" && cur.Origin != runtime.OriginTerminal)
	if needsRuntime && !hasRuntime {
		return StopDecision{}, runtime.ErrRuntimeUnavailable
	}

	if reason == "" {
		reason = "stopped by owner"
	}

	return StopDecision{
		CallRuntimeStop: needsRuntime,
		Stopped: StoppedData{
			MissionID: cur.MissionID,
			Reason:    reason,
		},
	}, nil
}

// StopLeavesUnsure reports whether the agent of a mission of this machine may run on
// after its stop: the mission as it was then, and Rex's answer to closing its pane.
func StopLeavesUnsure(was api.MissionView, stopErr error) bool {
	return stopErr != nil || (was.Host == "" && was.Status == MissionStatusLaunching)
}

// FinishDecision is the pure result of DecideFinish.
type FinishDecision struct {
	CallRuntimeStop bool
	Finished        FinishedData
}

// DecideFinish validates explicit clean completion invariants (POST /v1/missions/{id}/finish,
// ADR 0077). Remote host missions are refused with ErrHostQueueUnsupported (422).
func DecideFinish(cur api.MissionView, found, enableLaunch, hasRuntime bool) (FinishDecision, error) {
	if !enableLaunch {
		return FinishDecision{}, runtime.ErrLaunchDisabled
	}

	if !found {
		return FinishDecision{}, runtime.ErrMissionNotFound
	}

	if cur.Host != "" {
		return FinishDecision{}, ErrHostQueueUnsupported
	}

	if IsTerminalMissionStatus(cur.Status) {
		return FinishDecision{}, runtime.ErrMissionTerminal
	}

	if cur.Status != MissionStatusRunning {
		return FinishDecision{}, runtime.ErrMissionNotActive
	}

	needsRuntime := len(cur.Handle) > 0
	if needsRuntime && !hasRuntime {
		return FinishDecision{}, runtime.ErrRuntimeUnavailable
	}

	return FinishDecision{
		CallRuntimeStop: needsRuntime,
		Finished: FinishedData{
			MissionID: cur.MissionID,
			ExitCode:  0,
		},
	}, nil
}

// DecideReopen validates reopen invariants against the current mission snapshot
// without performing any I/O. Only terminal missions can be reopened.
func DecideReopen(cur api.MissionView, found, enableLaunch, hasRuntime bool) error {
	if !enableLaunch {
		return runtime.ErrLaunchDisabled
	}

	if !hasRuntime {
		return runtime.ErrRuntimeUnavailable
	}

	if !found {
		return runtime.ErrMissionNotFound
	}

	if cur.Host != "" {
		return onMachine(cur)
	}

	if !IsTerminalMissionStatus(cur.Status) {
		return runtime.ErrMissionAlreadyActive
	}

	if cur.EndUnconfirmed {
		return runtime.ErrEndUnconfirmed
	}

	// It is made when the mission's turn comes.
	if cur.Worktree != nil && (cur.Worktree.Removed || cur.StartedAt == nil) {
		return ErrWorktreeMissing
	}

	return nil
}

// DecideRelease validates that the owner may free the folder of a mission whose
// agent may still run.
func DecideRelease(cur api.MissionView, found, enableLaunch bool) error {
	switch {
	case !enableLaunch:
		return runtime.ErrLaunchDisabled
	case !found:
		return runtime.ErrMissionNotFound
	case !cur.EndUnconfirmed:
		return runtime.ErrEndConfirmed
	}

	return nil
}

// onMachine says what to type on the machine: a session goes on only where its
// files are.
func onMachine(m api.MissionView) error {
	if m.AgentSessionID == "" || m.RemoteDir == "" {
		return fmt.Errorf("%w: it ran on %s", runtime.ErrHostMission, m.Host)
	}

	// Only Claude Code tells a machine's hub its session, so the command is its own.
	return fmt.Errorf("%w: type on %s: cd %s && claude --resume %s", runtime.ErrHostMission, m.Host, m.RemoteDir, m.AgentSessionID)
}

// HostLaunchInput carries the facts that DecideHostLaunch needs.
type HostLaunchInput struct {
	EnableLaunch bool
	Host         string
	Reach        runtime.HostReach
	Live         []api.MissionView // active missions on every machine
	Project      string
	SpecID       string
	// BranchHost is the machine whose commits of the spec's branch are neither
	// on GitHub nor dropped; empty when there is none.
	BranchHost string
}

// DecideHostLaunch says why the hub refuses a launch on a machine before it exists
// as a mission. The machine has the last word on its limit.
func DecideHostLaunch(in HostLaunchInput) error {
	if !in.EnableLaunch {
		return runtime.ErrLaunchDisabled
	}

	if err := in.Reach.Err(in.Host); err != nil {
		return err
	}

	if _, busy := HostBusy(in); busy {
		return fmt.Errorf("%w: %s", runtime.ErrHostSpecBusy, in.SpecID)
	}

	if in.BranchHost != "" && in.BranchHost != in.Host {
		return fmt.Errorf("%w: the commits of %s are on %s; push or drop them first", runtime.ErrHostBranch, in.SpecID, in.BranchHost)
	}

	if HostFull(in) {
		return fmt.Errorf("%w: %s (%d)", runtime.ErrHostLimit, in.Host, in.Reach.Limit)
	}

	return nil
}

// HostFull reports whether the machine runs as many missions as it last said it may.
// A mission from a terminal there takes no place.
func HostFull(in HostLaunchInput) bool {
	live := 0

	for _, m := range in.Live {
		if m.Host == in.Host && m.Origin != runtime.OriginTerminal {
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
	if cur.HostNote == runtime.StopWaitingNote(cur.Host) {
		note = cur.HostNote
	}

	id := cur.MissionID

	switch r.Status {
	case MissionStatusLaunching:
		if cur.Status == MissionStatusRunning || (cur.Status == MissionStatusLaunching && note == cur.HostNote) {
			return HostDecision{}
		}

		return HostDecision{EventMissionLaunching, LaunchingData{MissionID: id, RuntimeKind: runtime.RuntimeKindHost, HostNote: note}}
	case MissionStatusRunning:
		if saysNothingNew(cur, note, r) {
			return HostDecision{}
		}

		return HostDecision{EventMissionRunning, RunningData{
			MissionID: id, RuntimeKind: runtime.RuntimeKindHost, HostNote: note, RemoteDir: r.RemoteDir, StartCommit: r.StartCommit, Skipped: r.Skipped,
		}}
	case MissionStatusFinished:
		code := 0
		if r.ExitCode != nil {
			code = *r.ExitCode
		}

		return HostDecision{EventMissionFinished, FinishedData{MissionID: id, ExitCode: code}}
	case MissionStatusFailed:
		return HostDecision{EventMissionFailed, FailedData{MissionID: id, ExitCode: r.ExitCode, Reason: r.Reason}}
	case MissionStatusStopped:
		return HostDecision{EventMissionStopped, StoppedData{MissionID: id, Reason: r.Reason}}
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
func DecideHostLaunchOutcome(cur api.MissionView, out runtime.HostOutcome) HostDecision {
	switch out.State {
	case runtime.HostRefused:
		return DecideHostReport(cur, api.HostMissionItem{Status: MissionStatusFailed, Reason: out.Reason})
	case runtime.HostUncertain:
		return DecideHostReport(cur, api.HostMissionItem{Status: MissionStatusLaunching, Note: runtime.HostNoteUncertain})
	default:
		return HostDecision{}
	}
}

// DecideHostStopRefused takes the note of a stop away: the mission goes on. One that
// did not run yet gets the note that it had before. When that is a stop as well, an
// earlier one is still on its way. reason, why the machine refused, stays beside the
// mission until its next news, also when nobody waited for the answer any more.
func DecideHostStopRefused(cur api.MissionView, before, reason string) HostDecision {
	if IsTerminalMissionStatus(cur.Status) || cur.HostNote != runtime.StopWaitingNote(cur.Host) || before == cur.HostNote {
		return HostDecision{}
	}

	if cur.Status == MissionStatusRunning {
		return HostDecision{EventMissionRunning, RunningData{MissionID: cur.MissionID, RuntimeKind: runtime.RuntimeKindHost, Reason: reason}}
	}

	return HostDecision{EventMissionLaunching, LaunchingData{MissionID: cur.MissionID, RuntimeKind: runtime.RuntimeKindHost, HostNote: before, Reason: reason}}
}

// DecideHostStopWaiting writes down that the owner asked for the end.
func DecideHostStopWaiting(cur api.MissionView) HostDecision {
	note := runtime.StopWaitingNote(cur.Host)
	if IsTerminalMissionStatus(cur.Status) || cur.HostNote == note {
		return HostDecision{}
	}

	if cur.Status == MissionStatusRunning {
		return HostDecision{EventMissionRunning, RunningData{MissionID: cur.MissionID, RuntimeKind: runtime.RuntimeKindHost, HostNote: note}}
	}

	return HostDecision{EventMissionLaunching, LaunchingData{MissionID: cur.MissionID, RuntimeKind: runtime.RuntimeKindHost, HostNote: note}}
}

// HostListed is a mission as a machine lists it when it connects: live, uncertain,
// or ended with the end not yet at the hub.
type HostListed struct {
	MissionID string
	Status    string // launching, running, uncertain, finished, failed or stopped
	Granted   bool   // the machine may see the mission's project
	Queued    QueuedData
	RemoteDir string
}

// HostListAction is what the hub does about one mission once it compared its
// missions on a machine with the machine's list.
type HostListAction struct {
	MissionID string
	Stop      bool                // send a Stop: the hub ended it and the machine still runs it
	Register  *QueuedData         // the hub lost it (restored from a copy): it is written down again first
	Report    api.HostMissionItem // what the hub writes down, as if the machine said it
}

// DecideHostList compares the hub's live missions on a machine with what the
// machine lists when it connects (ADR 0022). A mission the machine does not know,
// with no command on its way there, ended there unseen; one the hub ended that the
// machine still runs gets a Stop; one whose launch nobody can vouch for is
// uncertain. Missions of a terminal belong to their hooks and are left alone. One
// the hub does not have at all is written down again, when its project is granted.
func DecideHostList(host string, live []api.MissionView, known func(string) (api.MissionView, bool), listed []HostListed, waiting map[string]bool) []HostListAction {
	there := make(map[string]string, len(listed))
	for _, l := range listed {
		there[l.MissionID] = l.Status
	}

	var out []HostListAction

	for _, m := range live {
		if m.Host != host || m.Origin == runtime.OriginTerminal || waiting[m.MissionID] {
			continue
		}

		if act, ok := decideHubMission(host, m, there); ok {
			out = append(out, act)
		}
	}

	for _, l := range listed {
		if act, ok := decideListedMission(host, l, known, waiting); ok {
			out = append(out, act)
		}
	}

	return out
}

// decideHubMission is what becomes of a mission the hub has as live on the machine.
func decideHubMission(host string, m api.MissionView, there map[string]string) (HostListAction, bool) {
	status, ok := there[m.MissionID]

	switch {
	case !ok:
		return HostListAction{MissionID: m.MissionID, Report: api.HostMissionItem{
			Status: MissionStatusFailed, Reason: host + " no longer knows this mission",
		}}, true
	case status == runtime.HostNoteUncertain && m.HostNote != runtime.HostNoteUncertain && m.HostNote != runtime.StopWaitingNote(host):
		return HostListAction{MissionID: m.MissionID, Report: api.HostMissionItem{
			Status: MissionStatusLaunching, Note: runtime.HostNoteUncertain,
		}}, true
	default:
		return HostListAction{}, false
	}
}

// decideListedMission is what becomes of a mission the machine lists as live.
func decideListedMission(host string, l HostListed, known func(string) (api.MissionView, bool), waiting map[string]bool) (HostListAction, bool) {
	if l.Status != MissionStatusLaunching && l.Status != MissionStatusRunning && l.Status != runtime.HostNoteUncertain {
		return HostListAction{}, false
	}

	m, ok := known(l.MissionID)

	switch {
	case !ok && l.Granted && l.Queued.Project != "":
		return registerListed(host, l), true
	// A terminal's session belongs to its hooks: the hub marks its end, it sends nothing.
	case ok && m.Host == host && IsTerminalMissionStatus(m.Status) && !waiting[l.MissionID] &&
		m.Origin != runtime.OriginTerminal && l.Queued.Origin != runtime.OriginTerminal:
		return HostListAction{MissionID: l.MissionID, Stop: true}, true
	default:
		return HostListAction{}, false
	}
}

// registerListed writes a listed mission down as the machine names it.
func registerListed(host string, l HostListed) HostListAction {
	q := l.Queued
	q.MissionID, q.Host, q.RuntimeKind, q.Listed = l.MissionID, host, runtime.RuntimeKindHost, true

	report := api.HostMissionItem{Status: l.Status, RemoteDir: l.RemoteDir}
	if l.Status == runtime.HostNoteUncertain {
		report = api.HostMissionItem{Status: MissionStatusLaunching, Note: runtime.HostNoteUncertain, RemoteDir: l.RemoteDir}
	}

	return HostListAction{MissionID: l.MissionID, Register: &q, Report: report}
}
