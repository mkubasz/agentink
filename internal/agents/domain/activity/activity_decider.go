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
// ctrl+k, not the numbered menu), the FIFO queue of all open permission calls,
// and when the state began.
type MissionStateChangedData struct {
	MissionID          string                  `json:"mission_id"`
	State              string                  `json:"state"`
	Tool               string                  `json:"tool,omitempty"`
	Detail             string                  `json:"detail,omitempty"`
	SubagentID         string                  `json:"subagent_id,omitempty"`
	ToolCallID         string                  `json:"tool_call_id,omitempty"`
	PendingPermissions []api.PendingPermission `json:"pending_permissions,omitempty"`
	AgentSessionID     string                  `json:"agent_session_id,omitempty"`
	Since              time.Time               `json:"since"`
}

// MissionActivityDeletedData is the payload of MissionActivityDeleted.
type MissionActivityDeletedData struct {
	MissionID string `json:"mission_id"`
}

// State is a mission's activity state and the time it began.
type State struct {
	State      string
	Tool       string
	Detail     string
	SubagentID string
	// ToolCallID is the call a permission waits on; records of other calls
	// leave the wait standing.
	ToolCallID string
	// PendingPermissions holds all open permission waits in FIFO order; index 0
	// mirrors Tool/Detail/SubagentID/ToolCallID/Since.
	PendingPermissions []api.PendingPermission
	Since              time.Time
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

	if rec.Agent != AgentAgy || !isCommandTool(rec.Tool) {
		return false
	}

	if rec.Input != nil {
		if bypass, _ := inputArgs(rec.Input.Text)["BypassSandbox"].(bool); bypass {
			return true
		}
	}

	// agy.Provider populates Text on a run_command tool_start exclusively when
	// BypassSandbox was true in the unclipped hook payload (immune to clipping
	// or key ordering).
	return rec.Text != nil && strings.TrimSpace(rec.Text.Text) != ""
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
	// When Input was clipped at tool_start budget, agy.Provider's Text holds
	// the unclipped command preview from the full hook payload.
	if rec.Input != nil && rec.Input.Clipped && rec.Text != nil {
		if s := clipDetail(rec.Text.Text); s != "" {
			return s
		}
	}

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

const maxPendingPermissions = 32

// ClonePendingPermissions returns a deep copy of perms (including pointer fields).
func ClonePendingPermissions(perms []api.PendingPermission) []api.PendingPermission {
	if len(perms) == 0 {
		return nil
	}

	out := make([]api.PendingPermission, len(perms))
	for i, p := range perms {
		if p.LastKeySentAt != nil {
			t := *p.LastKeySentAt
			p.LastKeySentAt = &t
		}

		out[i] = p
	}

	return out
}

func pendingPermissionsOf(cur State) []api.PendingPermission {
	if cur.State != ActivityAwaitingPermission {
		return nil
	}

	if len(cur.PendingPermissions) > 0 {
		return ClonePendingPermissions(cur.PendingPermissions)
	}

	if cur.Tool == "" && cur.Detail == "" && cur.ToolCallID == "" && cur.SubagentID == "" && cur.Since.IsZero() {
		return nil
	}

	return []api.PendingPermission{{
		Tool:       cur.Tool,
		Detail:     cur.Detail,
		SubagentID: cur.SubagentID,
		ToolCallID: cur.ToolCallID,
		Since:      cur.Since,
	}}
}

func awaitingStateFromQueue(queue []api.PendingPermission) State {
	head := queue[0]

	return State{
		State:              ActivityAwaitingPermission,
		Tool:               head.Tool,
		Detail:             head.Detail,
		SubagentID:         head.SubagentID,
		ToolCallID:         head.ToolCallID,
		PendingPermissions: ClonePendingPermissions(queue),
		Since:              head.Since,
	}
}

func pendingPermissionEqual(a, b api.PendingPermission) bool {
	if a.Tool != b.Tool || a.Detail != b.Detail || a.SubagentID != b.SubagentID ||
		a.ToolCallID != b.ToolCallID || !a.Since.Equal(b.Since) || a.LastKeySent != b.LastKeySent {
		return false
	}

	if a.LastKeySentAt == nil && b.LastKeySentAt == nil {
		return true
	}

	if a.LastKeySentAt == nil || b.LastKeySentAt == nil {
		return false
	}

	return a.LastKeySentAt.Equal(*b.LastKeySentAt)
}

func activityStateEqual(a, b State) bool {
	if a.State != b.State || a.Tool != b.Tool || a.Detail != b.Detail ||
		a.SubagentID != b.SubagentID || a.ToolCallID != b.ToolCallID || !a.Since.Equal(b.Since) {
		return false
	}

	return slices.EqualFunc(a.PendingPermissions, b.PendingPermissions, pendingPermissionEqual)
}

// DecideActivityState is the pure decide step: the state after rec, and
// whether it changed. A record older than the current state's start changes
// nothing (hooks run async and may land out of order), except parallel
// permission tool calls and completions matching an open ToolCallID.
func DecideActivityState(cur State, rec api.MissionActivity) (State, bool) {
	state, ok := recordState(rec)
	if !ok {
		return cur, false
	}

	if state == ActivityAwaitingPermission {
		return decideAddPermission(cur, rec)
	}

	if cur.State == ActivityAwaitingPermission {
		return decideWhileAwaitingPermission(cur, rec, state)
	}

	if !cur.Since.IsZero() && rec.At.Before(cur.Since) {
		return cur, false
	}

	next := State{State: state, Since: rec.At}
	if state == cur.State {
		return cur, false
	}

	return next, true
}

func decideAddPermission(cur State, rec api.MissionActivity) (State, bool) {
	callID := strings.TrimSpace(rec.ToolCallID)
	if !cur.Since.IsZero() && rec.At.Before(cur.Since) {
		// Allow slightly out-of-order parallel tool_start hooks with distinct
		// ToolCallIDs while already awaiting permission.
		if cur.State != ActivityAwaitingPermission || callID == "" {
			return cur, false
		}
	}

	entry := api.PendingPermission{
		Tool:       rec.Tool,
		Detail:     extractPermissionDetail(rec),
		SubagentID: strings.TrimSpace(rec.SubagentID),
		ToolCallID: callID,
		Since:      rec.At,
	}
	queue := enqueuePermission(pendingPermissionsOf(cur), entry)
	next := awaitingStateFromQueue(queue)

	if activityStateEqual(cur, next) {
		return cur, false
	}

	return next, true
}

func enqueuePermission(queue []api.PendingPermission, entry api.PendingPermission) []api.PendingPermission {
	if entry.ToolCallID != "" {
		for i := range queue {
			if queue[i].ToolCallID == entry.ToolCallID {
				queue[i].Tool = entry.Tool
				queue[i].Detail = entry.Detail
				queue[i].SubagentID = entry.SubagentID

				return queue
			}
		}

		queue = append(queue, entry)
		if len(queue) > maxPendingPermissions {
			queue = queue[len(queue)-maxPendingPermissions:]
		}

		return queue
	}

	if len(queue) == 0 {
		return []api.PendingPermission{entry}
	}

	if queue[0].ToolCallID == "" {
		queue[0] = entry

		return queue
	}

	queue = append(queue, entry)
	if len(queue) > maxPendingPermissions {
		queue = queue[len(queue)-maxPendingPermissions:]
	}

	return queue
}

func decideWhileAwaitingPermission(cur State, rec api.MissionActivity, state string) (State, bool) {
	queue := pendingPermissionsOf(cur)
	sub := strings.TrimSpace(rec.SubagentID)

	if isRootResetRecord(rec, sub) {
		if !cur.Since.IsZero() && rec.At.Before(cur.Since) {
			return cur, false
		}

		return State{State: state, Since: rec.At}, true
	}

	if sub != "" && (rec.Kind == api.ActivityTurnEnd || rec.Kind == api.ActivitySessionEnd) {
		return settleSubagentEnd(cur, queue, sub, rec.At)
	}

	if rec.Kind == api.ActivityToolEnd || rec.Kind == api.ActivityToolFailed {
		return settlePermissionToolEnd(cur, queue, rec)
	}

	// Other records (parallel tool_start, subagent start/stop, thinking) leave
	// tagged permission waits standing; untagged waits clear on newer activity.
	if hasTaggedPermission(queue) || (!cur.Since.IsZero() && rec.At.Before(cur.Since)) {
		return cur, false
	}

	return State{State: state, Since: rec.At}, true
}

func isRootResetRecord(rec api.MissionActivity, sub string) bool {
	if sub != "" {
		return false
	}

	switch rec.Kind {
	case api.ActivityPrompt, api.ActivityTurnEnd, api.ActivitySessionEnd, api.ActivitySessionStart:
		return true
	default:
		return false
	}
}

func settleSubagentEnd(cur State, queue []api.PendingPermission, sub string, at time.Time) (State, bool) {
	kept := slices.DeleteFunc(ClonePendingPermissions(queue), func(p api.PendingPermission) bool {
		return p.SubagentID == sub
	})
	if len(kept) == len(queue) {
		return cur, false
	}

	if len(kept) > 0 {
		return awaitingStateFromQueue(kept), true
	}

	if !cur.Since.IsZero() && at.Before(cur.Since) {
		return cur, false
	}

	return State{State: ActivityWorking, Since: at}, true
}

func settlePermissionToolEnd(cur State, queue []api.PendingPermission, rec api.MissionActivity) (State, bool) {
	if callID := strings.TrimSpace(rec.ToolCallID); callID != "" {
		return settleTaggedToolEnd(cur, queue, callID, rec.At)
	}

	return settleUntaggedToolEnd(cur, queue, rec.At)
}

func settleTaggedToolEnd(cur State, queue []api.PendingPermission, callID string, at time.Time) (State, bool) {
	if idx := slices.IndexFunc(queue, func(p api.PendingPermission) bool { return p.ToolCallID == callID }); idx >= 0 {
		kept := slices.Delete(ClonePendingPermissions(queue), idx, idx+1)
		if len(kept) > 0 {
			return awaitingStateFromQueue(kept), true
		}

		since := at
		if !cur.Since.IsZero() && since.Before(cur.Since) {
			since = cur.Since
		}

		return State{State: ActivityWorking, Since: since}, true
	}

	// A tool completion for an unrelated call clears only an untagged wait.
	if hasTaggedPermission(queue) || (!cur.Since.IsZero() && at.Before(cur.Since)) {
		return cur, false
	}

	return State{State: ActivityWorking, Since: at}, true
}

func settleUntaggedToolEnd(cur State, queue []api.PendingPermission, at time.Time) (State, bool) {
	if !cur.Since.IsZero() && at.Before(cur.Since) {
		return cur, false
	}

	kept := slices.DeleteFunc(ClonePendingPermissions(queue), func(p api.PendingPermission) bool {
		return p.ToolCallID == ""
	})
	if len(kept) == len(queue) {
		return cur, false
	}

	if len(kept) > 0 {
		return awaitingStateFromQueue(kept), true
	}

	return State{State: ActivityWorking, Since: at}, true
}

func hasTaggedPermission(queue []api.PendingPermission) bool {
	return slices.ContainsFunc(queue, func(p api.PendingPermission) bool { return p.ToolCallID != "" })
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

// FoldActivityState replays records into their state (the evolve step), for
// timelines that have no projection, such as an expedition's.
func FoldActivityState(recs []api.MissionActivity) State {
	var cur State

	for _, r := range recs {
		cur, _ = DecideActivityState(cur, r)
	}

	return cur
}

// EndedAt overrides a state to ended when the run is over by other means (a
// terminal expedition, whose agent may never send session_end).
func EndedAt(cur State, at time.Time) State {
	if cur.State == ActivityEnded {
		return cur
	}

	return State{State: ActivityEnded, Since: at}
}

// IsLateRecord is true for a record of a session that is not the run's own and
// cannot be the start of a newer one: the end of an earlier session, or any of its
// records older than the state. Entries kept on a machine get to the hub late (ADR
// 0022); such a record ends nothing and binds nothing.
func IsLateRecord(bound string, cur State, rec api.MissionActivity) bool {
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
func InputAnswersWait(st State, keys []api.KeyAction, val string, isKey bool) bool {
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

// DecideInputWaitTransition computes the activity state after owner input was
// delivered to the mission's terminal. Idle prompts and untagged permissions
// clear to working at once; tool-backed permissions (with a ToolCallID) stay
// tracked with LastKeySentAt (and rotate when multiple calls are queued) until
// PostToolUse confirms completion, preventing Inbox from losing a waiting prompt.
func DecideInputWaitTransition(cur State, keys []api.KeyAction, val string, isKey bool, now time.Time) (State, bool) {
	return DecideInputWaitTransitionForCall(cur, keys, val, isKey, "", now)
}

// DecideInputWaitTransitionForCall behaves like DecideInputWaitTransition, and
// when targetCallID is non-empty, updates only the matching entry in the
// current permission queue. If that tool call already completed via PostToolUse
// before the input call acquired the state lock, it returns (cur, false) so a
// finished permission is never resurrected and an unrelated call is untouched.
func DecideInputWaitTransitionForCall(cur State, keys []api.KeyAction, val string, isKey bool, targetCallID string, now time.Time) (State, bool) {
	if !InputAnswersWait(cur, keys, val, isKey) {
		return cur, false
	}

	if cur.State == ActivityAwaitingPrompt {
		if targetCallID != "" {
			return cur, false
		}

		return State{State: ActivityWorking, Since: now}, true
	}

	queue := pendingPermissionsOf(cur)
	if len(queue) == 0 {
		if targetCallID != "" {
			return cur, false
		}

		return State{State: ActivityWorking, Since: now}, true
	}

	idx := 0
	if targetCallID != "" {
		idx = slices.IndexFunc(queue, func(p api.PendingPermission) bool { return p.ToolCallID == targetCallID })
		if idx < 0 {
			return cur, false
		}
	}

	if queue[idx].ToolCallID == "" {
		kept := slices.Delete(queue, idx, idx+1)
		if len(kept) > 0 {
			return awaitingStateFromQueue(kept), true
		}

		return State{State: ActivityWorking, Since: now}, true
	}

	sentAt := now
	queue[idx].LastKeySent = val
	queue[idx].LastKeySentAt = &sentAt

	if idx == 0 && len(queue) > 1 {
		head := queue[0]
		rotated := make([]api.PendingPermission, 0, len(queue))
		rotated = append(rotated, queue[1:]...)
		rotated = append(rotated, head)

		return awaitingStateFromQueue(rotated), true
	}

	return awaitingStateFromQueue(queue), true
}
