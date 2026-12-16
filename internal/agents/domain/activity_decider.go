package domain

import (
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Activity states of a mission (ADR 0016): what the agent is doing now, apart
// from the lifecycle status watchmissions keeps (ADR 0013).
const (
	ActivityWorking            = "working"
	ActivityAwaitingPermission = "awaiting_permission"
	ActivityAwaitingPrompt     = "awaiting_prompt"
	ActivityEnded              = "ended"
)

// Activity events in a mission's project log; records themselves stay in the
// mission's activity file.
const (
	EventMissionStateChanged    = "MissionStateChanged"
	EventMissionActivityDeleted = "MissionActivityDeleted"
)

// MissionStateChangedData is the payload of MissionStateChanged: no content,
// only the state, the tool a permission waits on, and when it began.
type MissionStateChangedData struct {
	MissionID string    `json:"mission_id"`
	State     string    `json:"state"`
	Tool      string    `json:"tool,omitempty"`
	Since     time.Time `json:"since"`
}

// MissionActivityDeletedData is the payload of MissionActivityDeleted.
type MissionActivityDeletedData struct {
	MissionID string `json:"mission_id"`
}

// ActivityState is a mission's activity state and the time it began.
type ActivityState struct {
	State string
	Tool  string
	Since time.Time
}

// stateOf names the state a record kind moves to; kinds that say nothing
// about the state (notification, hub markers) are absent.
var stateOf = map[string]string{
	api.ActivitySessionStart:      ActivityWorking,
	api.ActivityPrompt:            ActivityWorking,
	api.ActivityToolStart:         ActivityWorking,
	api.ActivityToolEnd:           ActivityWorking,
	api.ActivityToolFailed:        ActivityWorking,
	api.ActivityPermissionRequest: ActivityAwaitingPermission,
	api.ActivityTurnEnd:           ActivityAwaitingPrompt,
	api.ActivitySessionEnd:        ActivityEnded,
}

// IsOwnerQuestionTool reports whether tool is an interactive agent TUI prompt
// waiting on the owner's answer (agy's ask_question or Claude's AskUserQuestion).
func IsOwnerQuestionTool(tool string) bool {
	return tool == "ask_question" || tool == "AskUserQuestion"
}

// DecideActivityState is the pure decide step: the state after rec, and
// whether it changed. A record older than the current state's start changes
// nothing (hooks run async and may land out of order).
func DecideActivityState(cur ActivityState, rec api.MissionActivity) (ActivityState, bool) {
	state, ok := stateOf[rec.Kind]
	if rec.Kind == api.ActivityToolStart && IsOwnerQuestionTool(rec.Tool) {
		state, ok = ActivityAwaitingPermission, true
	}

	if !ok || (!cur.Since.IsZero() && rec.At.Before(cur.Since)) || state == cur.State {
		return cur, false
	}

	next := ActivityState{State: state, Since: rec.At}
	if state == ActivityAwaitingPermission {
		next.Tool = rec.Tool
	}

	return next, true
}

// FoldActivityState replays records into their state (the evolve step), for
// timelines that have no projection, such as an expedition's.
func FoldActivityState(recs []api.MissionActivity) ActivityState {
	var cur ActivityState

	for _, r := range recs {
		cur, _ = DecideActivityState(cur, r)
	}

	return cur
}

// EndedAt overrides a state to ended when the run is over by other means (a
// terminal expedition, whose agent may never send session_end).
func EndedAt(cur ActivityState, at time.Time) ActivityState {
	if cur.State == ActivityEnded {
		return cur
	}

	return ActivityState{State: ActivityEnded, Since: at}
}
