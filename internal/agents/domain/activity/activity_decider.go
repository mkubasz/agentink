package activity

import (
	"encoding/json"
	"slices"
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
// for Inbox approval, the subagent whose tool waits (agy approves it with
// ctrl+k, not the numbered menu), and when the state began.
type MissionStateChangedData struct {
	MissionID      string    `json:"mission_id"`
	State          string    `json:"state"`
	Tool           string    `json:"tool,omitempty"`
	Detail         string    `json:"detail,omitempty"`
	SubagentID     string    `json:"subagent_id,omitempty"`
	ToolCallID     string    `json:"tool_call_id,omitempty"`
	AgentSessionID string    `json:"agent_session_id,omitempty"`
	Since          time.Time `json:"since"`
}

// MissionActivityDeletedData is the payload of MissionActivityDeleted.
type MissionActivityDeletedData struct {
	MissionID string `json:"mission_id"`
}

// ActivityState is a mission's activity state and the time it began.
type ActivityState struct { //nolint:revive // name kept stable through the INK-53 phase 3 package move; rename is a follow-up
	State      string
	Tool       string
	Detail     string
	SubagentID string
	// ToolCallID is the call a permission waits on; records of other calls
	// leave the wait standing.
	ToolCallID string
	Since      time.Time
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

	bypass, _ := inputArgs(rec.Input.Text)["BypassSandbox"].(bool)

	return bypass
}

// inputArgs reads a tool call's top-level scalar arguments. A long input
// reaches the hub clipped in the middle, its JSON broken: the arguments
// before the cut still count (agy puts BypassSandbox first).
func inputArgs(text string) map[string]any {
	out := map[string]any{}
	if json.Unmarshal([]byte(text), &out) == nil {
		return out
	}

	dec := json.NewDecoder(strings.NewReader(text))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return out
	}

	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return out
		}

		val, err := dec.Token()
		if err != nil {
			return out
		}

		name, ok := key.(string)
		if !ok {
			return out
		}

		if _, isDelim := val.(json.Delim); isDelim {
			return out // a nested value: what follows cannot be read token by token
		}

		out[name] = val
	}

	return out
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
		args := inputArgs(rec.Input.Text)
		for _, key := range []string{"CommandLine", "command", "file_path", "Path", "toolSummary"} {
			if v, ok := args[key].(string); ok {
				if s := clipDetail(v); s != "" {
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
	state, ok := recordState(rec)
	if !ok || (!cur.Since.IsZero() && rec.At.Before(cur.Since)) || holdsPermission(cur, rec, state) {
		return cur, false
	}

	next := ActivityState{State: state, Since: rec.At}
	if state == ActivityAwaitingPermission {
		next.Tool = rec.Tool
		next.Detail = extractPermissionDetail(rec)
		next.SubagentID = strings.TrimSpace(rec.SubagentID)
		next.ToolCallID = strings.TrimSpace(rec.ToolCallID)
	}

	if state == cur.State && next.Tool == cur.Tool && next.Detail == cur.Detail && next.SubagentID == cur.SubagentID && next.ToolCallID == cur.ToolCallID {
		return cur, false
	}

	return next, true
}

// recordState is the state rec alone points to, if any.
func recordState(rec api.MissionActivity) (string, bool) {
	if IsAgyPermissionToolStart(rec) {
		return ActivityAwaitingPermission, true
	}

	// A subagent finishing its turn or session never puts the root mission into
	// awaiting_prompt or ended.
	if strings.TrimSpace(rec.SubagentID) != "" && (rec.Kind == api.ActivityTurnEnd || rec.Kind == api.ActivitySessionEnd) {
		return ActivityWorking, true
	}

	state, ok := stateOf[rec.Kind]

	return state, ok
}

// holdsPermission is true while a permission waits on one tool call and rec
// is about something else: a parallel call, another subagent, a subagent's
// turn. Its own call ending, the root turn ending, an owner prompt or a new
// permission end the wait.
func holdsPermission(cur ActivityState, rec api.MissionActivity, next string) bool {
	if cur.State != ActivityAwaitingPermission || cur.ToolCallID == "" || next == ActivityAwaitingPermission {
		return false
	}

	if strings.TrimSpace(rec.ToolCallID) == cur.ToolCallID {
		return false
	}

	switch rec.Kind {
	case api.ActivityPrompt, api.ActivityTurnEnd, api.ActivitySessionEnd:
		return strings.TrimSpace(rec.SubagentID) != ""
	default:
		return true
	}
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

// InputAnswersWait reports whether owner input sent to the pane answers what
// the mission waits on, so the hub may show it working before the next hook.
// When the profile offers keys for the wait, only a key it marks as answering
// does: other keys and text land elsewhere (agy's prompt box) and it still waits.
func InputAnswersWait(st ActivityState, keys []api.KeyAction, val string, isKey bool) bool {
	switch st.State {
	case ActivityAwaitingPrompt:
		return true
	case ActivityAwaitingPermission:
		if len(keys) == 0 {
			return true
		}

		return isKey && slices.ContainsFunc(keys, func(k api.KeyAction) bool { return k.Key == val && k.Answers })
	default:
		return false
	}
}
