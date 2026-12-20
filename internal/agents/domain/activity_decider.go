package domain

import (
	"encoding/json"
	"strings"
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

// MissionStateChangedData is the payload of MissionStateChanged: the state,
// the tool a permission waits on, an optional redacted command/target detail
// for Inbox approval, and when the state began.
type MissionStateChangedData struct {
	MissionID      string    `json:"mission_id"`
	State          string    `json:"state"`
	Tool           string    `json:"tool,omitempty"`
	Detail         string    `json:"detail,omitempty"`
	AgentSessionID string    `json:"agent_session_id,omitempty"`
	Since          time.Time `json:"since"`
}

// MissionActivityDeletedData is the payload of MissionActivityDeleted.
type MissionActivityDeletedData struct {
	MissionID string `json:"mission_id"`
}

// ActivityState is a mission's activity state and the time it began.
type ActivityState struct {
	State  string
	Tool   string
	Detail string
	Since  time.Time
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
	api.ActivitySubagentStart:     ActivityWorking,
	api.ActivitySubagentStop:      ActivityWorking,
	api.ActivityAssistantMessage:  ActivityWorking,
	api.ActivityThinking:          ActivityWorking,
	api.ActivityTurnEnd:           ActivityAwaitingPrompt,
	api.ActivitySessionEnd:        ActivityEnded,
}

// IsOwnerQuestionTool reports whether tool is an interactive agent TUI prompt
// waiting on the owner's answer (agy's ask_question or Claude's AskUserQuestion).
func IsOwnerQuestionTool(tool string) bool {
	return tool == "ask_question" || tool == "AskUserQuestion"
}

// IsAgyPermissionToolStart reports whether an agy PreToolUse record is expected
// to display an interactive permission prompt (ask_question or a sandbox-bypass
// run_command call).
func IsAgyPermissionToolStart(rec api.MissionActivity) bool {
	if rec.Kind != api.ActivityToolStart {
		return false
	}

	if IsOwnerQuestionTool(rec.Tool) {
		return true
	}

	if rec.Agent != AgentAgy || !isCommandTool(rec.Tool) || rec.Input == nil {
		return false
	}

	var args struct {
		BypassSandbox bool `json:"BypassSandbox"`
	}

	return json.Unmarshal([]byte(rec.Input.Text), &args) == nil && args.BypassSandbox
}

func isCommandTool(tool string) bool {
	switch strings.ToLower(strings.TrimSpace(tool)) {
	case "run_command", "bash", "shell":
		return true
	default:
		return false
	}
}

const maxPermissionDetailLen = 260

func extractPermissionDetail(rec api.MissionActivity) string {
	if rec.Input != nil && strings.TrimSpace(rec.Input.Text) != "" {
		var args struct {
			CommandLine string `json:"CommandLine"`
			Command     string `json:"command"`
			FilePath    string `json:"file_path"`
			Path        string `json:"Path"`
			ToolSummary string `json:"toolSummary"`
		}

		if json.Unmarshal([]byte(rec.Input.Text), &args) == nil {
			for _, candidate := range []string{args.CommandLine, args.Command, args.FilePath, args.Path, args.ToolSummary} {
				if s := clipDetail(candidate); s != "" {
					return s
				}
			}
		}
	}

	if rec.Text != nil {
		return clipDetail(rec.Text.Text)
	}

	return ""
}

func clipDetail(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\n", " "))
	if len(s) <= maxPermissionDetailLen {
		return s
	}

	return strings.TrimSpace(s[:maxPermissionDetailLen-1]) + "…"
}

// DecideActivityState is the pure decide step: the state after rec, and
// whether it changed. A record older than the current state's start changes
// nothing (hooks run async and may land out of order).
func DecideActivityState(cur ActivityState, rec api.MissionActivity) (ActivityState, bool) {
	state, ok := stateOf[rec.Kind]
	if IsAgyPermissionToolStart(rec) {
		state, ok = ActivityAwaitingPermission, true
	}

	// A subagent finishing its turn or session never puts the root mission into
	// awaiting_prompt or ended.
	if strings.TrimSpace(rec.SubagentID) != "" && (rec.Kind == api.ActivityTurnEnd || rec.Kind == api.ActivitySessionEnd) {
		state, ok = ActivityWorking, true
	}

	if !ok || (!cur.Since.IsZero() && rec.At.Before(cur.Since)) {
		return cur, false
	}

	next := ActivityState{State: state, Since: rec.At}
	if state == ActivityAwaitingPermission {
		next.Tool = rec.Tool
		next.Detail = extractPermissionDetail(rec)
	}

	if state == cur.State && next.Tool == cur.Tool && next.Detail == cur.Detail {
		return cur, false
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

// IsLateRecord is true for a record of a session that is not the run's own and
// cannot be the start of a newer one: the end of an earlier session, or any of its
// records older than the state. Entries kept on a machine get to the hub late (ADR
// 0022); such a record ends nothing and binds nothing.
func IsLateRecord(bound string, cur ActivityState, rec api.MissionActivity) bool {
	session := strings.TrimSpace(rec.AgentSessionID)
	if session == "" || bound == "" || session == bound {
		return false
	}

	return rec.Kind == api.ActivitySessionEnd || (!cur.Since.IsZero() && rec.At.Before(cur.Since))
}
