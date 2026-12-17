package domain

import "github.com/mkubasz/agentink/internal/platform/api"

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

	needsRuntime := len(cur.Handle) > 0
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

	if !IsTerminalMissionStatus(cur.Status) {
		return ErrMissionAlreadyActive
	}

	return nil
}
