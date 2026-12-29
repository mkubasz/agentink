package activity

import (
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const toolRunCommand = "run_command"

var t0 = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

func at(kind string, sec int) api.MissionActivity {
	return api.MissionActivity{Kind: kind, At: t0.Add(time.Duration(sec) * time.Second), Tool: "Bash"}
}

// D3: each record kind moves the state as the contract's table says; a
// change carries its time and is reported once.
func TestActivityStateDeciderFollowsTheTable(t *testing.T) {
	t.Parallel()

	steps := []struct {
		rec     api.MissionActivity
		state   string
		changed bool
	}{
		{at(api.ActivitySessionStart, 0), ActivityWorking, true},
		{at(api.ActivityPrompt, 1), ActivityWorking, false},
		{at(api.ActivityToolStart, 2), ActivityWorking, false},
		{at(api.ActivityPermissionRequest, 3), ActivityAwaitingPermission, true},
		{at(api.ActivityToolEnd, 4), ActivityWorking, true},
		{at(api.ActivityTurnEnd, 5), ActivityAwaitingPrompt, true},
		{at(api.ActivityNotification, 65), ActivityAwaitingPrompt, false},
		{at(api.ActivityHubStopped, 66), ActivityAwaitingPrompt, false},
		{at(api.ActivityPrompt, 70), ActivityWorking, true},
		{at(api.ActivityToolFailed, 71), ActivityWorking, false},
		{at(api.ActivitySessionEnd, 80), ActivityEnded, true},
		{at(api.ActivitySessionStart, 90), ActivityWorking, true}, // N7: a restarted expedition
	}

	var cur State

	for i, s := range steps {
		next, changed := DecideActivityState(cur, s.rec)
		if next.State != s.state || changed != s.changed {
			t.Fatalf("step %d (%s): got %s changed=%v, want %s changed=%v", i, s.rec.Kind, next.State, changed, s.state, s.changed)
		}

		if changed && !next.Since.Equal(s.rec.At) {
			t.Fatalf("step %d: since %v, want %v", i, next.Since, s.rec.At)
		}

		if s.state == ActivityAwaitingPermission && next.Tool != "Bash" {
			t.Fatalf("step %d: permission without its tool: %+v", i, next)
		}

		cur = next
	}
}

// D3: a record older than the current state's time changes nothing.
func TestActivityStateDeciderIgnoresLateRecords(t *testing.T) {
	t.Parallel()

	cur := State{State: ActivityAwaitingPrompt, Since: t0.Add(10 * time.Second)}

	if next, changed := DecideActivityState(cur, at(api.ActivityToolEnd, 9)); changed || !activityStateEqual(next, cur) {
		t.Fatalf("late record moved the state: %+v", next)
	}
}

// The GET of an expedition folds its file; a terminal expedition is ended
// whatever its last record said.
func TestActivityStateDeciderFoldAndTerminalOverride(t *testing.T) {
	t.Parallel()

	recs := []api.MissionActivity{at(api.ActivitySessionStart, 0), at(api.ActivityTurnEnd, 5)}

	if got := FoldActivityState(recs); got.State != ActivityAwaitingPrompt || !got.Since.Equal(t0.Add(5*time.Second)) {
		t.Fatalf("fold: %+v", got)
	}

	if got := EndedAt(FoldActivityState(recs), t0.Add(9*time.Second)); got.State != ActivityEnded || !got.Since.Equal(t0.Add(9*time.Second)) {
		t.Fatalf("override: %+v", got)
	}
}

func TestDecideActivityState_AgyBypassSandboxCommandPermission(t *testing.T) {
	t.Parallel()

	// Sandboxed run_command stays working.
	cur := State{State: ActivityWorking, Since: t0}
	sandboxed := api.MissionActivity{
		At:    t0.Add(time.Second),
		Agent: AgentAgy,
		Kind:  api.ActivityToolStart,
		Tool:  toolRunCommand,
		Input: &api.ClippedText{Text: `{"CommandLine":"git status"}`},
	}

	if next, changed := DecideActivityState(cur, sandboxed); changed || next.State != ActivityWorking {
		t.Fatalf("sandboxed run_command = (%+v, %v), want unchanged working", next, changed)
	}

	// BypassSandbox run_command transitions to awaiting_permission with command detail.
	bypass := api.MissionActivity{
		At:    t0.Add(2 * time.Second),
		Agent: AgentAgy,
		Kind:  api.ActivityToolStart,
		Tool:  toolRunCommand,
		Input: &api.ClippedText{Text: `{"BypassSandbox":true,"CommandLine":"./bin/agentink-cli ask --project agentink q4.json"}`},
	}

	permState, changed := DecideActivityState(cur, bypass)
	if !changed || permState.State != ActivityAwaitingPermission || permState.Tool != toolRunCommand || permState.Detail != "./bin/agentink-cli ask --project agentink q4.json" {
		t.Fatalf("bypass run_command = (%+v, %v), want awaiting_permission with command detail", permState, changed)
	}

	// PostToolUse clears awaiting_permission back to working.
	done := api.MissionActivity{
		At:    t0.Add(5 * time.Second),
		Agent: AgentAgy,
		Kind:  api.ActivityToolEnd,
		Tool:  toolRunCommand,
	}

	after, changed := DecideActivityState(permState, done)
	if !changed || after.State != ActivityWorking || after.Detail != "" {
		t.Fatalf("after tool_end = (%+v, %v), want working with empty detail", after, changed)
	}
}

// An agy subagent's command waits on the owner in the root pane behind a
// banner approved with ctrl+k, not the numbered menu: the state names the
// subagent so the Inbox offers the right keys (INK-23, 2026-12-21).
func TestDecideActivityState_AgySubagentPermissionNamesTheSubagent(t *testing.T) {
	t.Parallel()

	cur := State{State: ActivityWorking, Since: t0}
	sub := api.MissionActivity{
		At:         t0.Add(time.Second),
		Agent:      AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       toolRunCommand,
		SubagentID: "faf73314-7b83",
		Input:      &api.ClippedText{Text: `{"BypassSandbox":true,"CommandLine":"bump architect doing"}`},
	}

	next, changed := DecideActivityState(cur, sub)
	if !changed || next.State != ActivityAwaitingPermission || next.SubagentID != "faf73314-7b83" {
		t.Fatalf("subagent permission = (%+v, %v), want awaiting_permission naming the subagent", next, changed)
	}

	root := sub
	root.SubagentID = ""

	if next, _ := DecideActivityState(cur, root); next.SubagentID != "" {
		t.Fatalf("root permission names a subagent: %+v", next)
	}

	done := api.MissionActivity{At: t0.Add(3 * time.Second), Agent: AgentAgy, Kind: api.ActivityToolEnd, Tool: toolRunCommand, SubagentID: "faf73314-7b83"}
	if after, _ := DecideActivityState(next, done); after.SubagentID != "" {
		t.Fatalf("working still names the subagent: %+v", after)
	}
}

// A long command reaches the hub clipped, its JSON cut in the middle: agy
// still waits on it (INK-23, 11:23:22, 225 s with no permission shown).
func TestDecideActivityState_AgyClippedBypassCommandIsAPermission(t *testing.T) {
	t.Parallel()

	clipped := `{"BypassSandbox":true,"CommandLine":"FLOW=flow.sh\nresolve_spec INK-23\nset_mode subagents …[clipped]… ls -la \"$VAULT_DIR\"","WaitMsBeforeAsync":10000}`
	rec := api.MissionActivity{
		At: t0.Add(time.Second), Agent: AgentAgy, Kind: api.ActivityToolStart, Tool: toolRunCommand, ToolCallID: "c1",
		Input: &api.ClippedText{Text: clipped, Clipped: true, OriginalBytes: 533},
	}

	next, changed := DecideActivityState(State{State: ActivityWorking, Since: t0}, rec)
	if !changed || next.State != ActivityAwaitingPermission || !strings.HasPrefix(next.Detail, "FLOW=flow.sh resolve_spec INK-23") {
		t.Fatalf("clipped bypass command = (%+v, %v), want awaiting_permission with its command", next, changed)
	}
}

// While agy asks about one call, records of other calls (a parallel call
// ending, another subagent working) leave the wait standing; its own end, a
// root turn end or a new prompt clear it (INK-23, 12:11:54).
func TestDecideActivityState_PermissionHoldsUntilItsOwnCallEnds(t *testing.T) {
	t.Parallel()

	wait := State{State: ActivityAwaitingPermission, Tool: toolRunCommand, ToolCallID: "c1", SubagentID: "s1", Since: t0}
	rec := func(kind, call, sub string) api.MissionActivity {
		return api.MissionActivity{At: t0.Add(time.Second), Agent: AgentAgy, Kind: kind, Tool: "read_file", ToolCallID: call, SubagentID: sub}
	}

	for _, tc := range []struct {
		name string
		rec  api.MissionActivity
		hold bool
	}{
		{"parallel call ends", rec(api.ActivityToolEnd, "c0", "s1"), true},
		{"other subagent starts", rec(api.ActivityToolStart, "c9", "s2"), true},
		{"subagent turn ends", rec(api.ActivityTurnEnd, "", "s2"), true},
		{"its own call ends", rec(api.ActivityToolEnd, "c1", "s1"), false},
		{"its own call fails", rec(api.ActivityToolFailed, "c1", "s1"), false},
		{"root turn ends", rec(api.ActivityTurnEnd, "", ""), false},
		{"owner prompt", rec(api.ActivityPrompt, "", ""), false},
	} {
		next, _ := DecideActivityState(wait, tc.rec)
		if held := next.State == ActivityAwaitingPermission && next.ToolCallID == "c1"; held != tc.hold {
			t.Errorf("%s: state %+v, hold=%v want %v", tc.name, next, held, tc.hold)
		}
	}
}

func assertAwaitingCall(t *testing.T, label string, st State, changed bool, wantCall string, wantLen int) {
	t.Helper()

	if !changed || st.State != ActivityAwaitingPermission || st.ToolCallID != wantCall || len(st.PendingPermissions) != wantLen {
		t.Fatalf("%s = (%+v, %v), want awaiting_permission call=%q len=%d", label, st, changed, wantCall, wantLen)
	}
}

// Two parallel BypassSandbox commands both remain tracked in FIFO order
// regardless of completion order or slight hook arrival timestamp skew.
func TestDecideActivityState_ParallelPermissionQueue(t *testing.T) {
	t.Parallel()

	c1 := api.MissionActivity{
		At: t0.Add(2 * time.Second), Agent: AgentAgy, Kind: api.ActivityToolStart,
		Tool: toolRunCommand, ToolCallID: "c1",
		Input: &api.ClippedText{Text: `{"BypassSandbox":true,"CommandLine":"agentink-cli spec move INK-70 researcher"}`},
	}
	c2 := api.MissionActivity{
		At: t0.Add(2*time.Second - 5*time.Millisecond), Agent: AgentAgy, Kind: api.ActivityToolStart,
		Tool: toolRunCommand, ToolCallID: "c2",
		Input: &api.ClippedText{Text: `{"BypassSandbox":true,"CommandLine":"flow.sh && move_card Researcher"}`},
	}

	st, changed := DecideActivityState(State{State: ActivityWorking, Since: t0}, c1)
	assertAwaitingCall(t, "after c1 start", st, changed, "c1", 1)

	st, changed = DecideActivityState(st, c2)
	assertAwaitingCall(t, "after c2 start", st, changed, "c1", 2)

	// If c2 finishes first, c1 stays at the head.
	afterC2End, changed := DecideActivityState(st, api.MissionActivity{
		At: t0.Add(5 * time.Second), Agent: AgentAgy, Kind: api.ActivityToolEnd, Tool: toolRunCommand, ToolCallID: "c2",
	})
	assertAwaitingCall(t, "after c2 end", afterC2End, changed, "c1", 1)

	// If c1 finishes first, c2 is promoted to the head.
	afterC1End, changed := DecideActivityState(st, api.MissionActivity{
		At: t0.Add(5 * time.Second), Agent: AgentAgy, Kind: api.ActivityToolEnd, Tool: toolRunCommand, ToolCallID: "c1",
	})
	assertAwaitingCall(t, "after c1 end", afterC1End, changed, "c2", 1)

	if afterC1End.Detail != "flow.sh && move_card Researcher" {
		t.Fatalf("promoted detail = %q", afterC1End.Detail)
	}

	// Once c2 ends too, state returns to working with empty queue.
	done, changed := DecideActivityState(afterC1End, api.MissionActivity{
		At: t0.Add(8 * time.Second), Agent: AgentAgy, Kind: api.ActivityToolEnd, Tool: toolRunCommand, ToolCallID: "c2",
	})
	if !changed || done.State != ActivityWorking || len(done.PendingPermissions) != 0 {
		t.Fatalf("after c2 end = (%+v, %v), want working with empty queue", done, changed)
	}
}

// Even if BypassSandbox is clipped out of Input, agy.Provider's Text preview
// still flags the command as a permission wait.
func TestDecideActivityState_AgyClippedTextFallbackIsPermission(t *testing.T) {
	t.Parallel()

	rec := api.MissionActivity{
		At: t0.Add(time.Second), Agent: AgentAgy, Kind: api.ActivityToolStart,
		Tool: toolRunCommand, ToolCallID: "c-clip",
		Input: &api.ClippedText{Text: `{"CommandLine":"very long …[clipped]…"}`, Clipped: true},
		Text:  &api.ClippedText{Text: "flow.sh && move_card Researcher"},
	}

	next, changed := DecideActivityState(State{State: ActivityWorking, Since: t0}, rec)
	if !changed || next.State != ActivityAwaitingPermission || next.Detail != "flow.sh && move_card Researcher" {
		t.Fatalf("clipped text fallback = (%+v, %v), want awaiting_permission with text detail", next, changed)
	}
}

// Answering a tool-backed permission rotates across parallel waits instead of
// dropping the remaining call before PostToolUse confirms completion.
func TestDecideInputWaitTransition_RotatesParallelToolBackedWaits(t *testing.T) {
	t.Parallel()

	keys := []api.KeyAction{{Key: "1", Answers: true}}
	p1 := api.PendingPermission{Tool: toolRunCommand, Detail: "agentink-cli spec move", ToolCallID: "c1", Since: t0}
	p2 := api.PendingPermission{Tool: toolRunCommand, Detail: "flow.sh", ToolCallID: "c2", Since: t0.Add(18 * time.Millisecond)}
	both := State{
		State: ActivityAwaitingPermission, Tool: p1.Tool, Detail: p1.Detail,
		ToolCallID: p1.ToolCallID, Since: p1.Since, PendingPermissions: []api.PendingPermission{p1, p2},
	}

	click := t0.Add(10 * time.Second)
	rotated, changed := DecideInputWaitTransition(both, keys, "1", true, click)
	assertAwaitingCall(t, "rotated", rotated, changed, "c2", 2)

	tail := rotated.PendingPermissions[1]
	if tail.LastKeySent != "1" || tail.LastKeySentAt == nil || !tail.LastKeySentAt.Equal(click) {
		t.Fatalf("c1 missing LastKeySent metadata: %+v", tail)
	}
}

// Answering a single tool-backed permission keeps it tracked with LastKeySentAt,
// while untagged waits clear to working immediately.
func TestDecideInputWaitTransition_SingleCooldownAndUntaggedClear(t *testing.T) {
	t.Parallel()

	keys := []api.KeyAction{{Key: "1", Answers: true}}
	p2 := api.PendingPermission{Tool: toolRunCommand, Detail: "flow.sh", ToolCallID: "c2", Since: t0}
	single := State{
		State: ActivityAwaitingPermission, Tool: p2.Tool, Detail: p2.Detail,
		ToolCallID: p2.ToolCallID, Since: p2.Since, PendingPermissions: []api.PendingPermission{p2},
	}

	click := t0.Add(20 * time.Second)
	cooled, changed := DecideInputWaitTransition(single, keys, "1", true, click)
	assertAwaitingCall(t, "cooled", cooled, changed, "c2", 1)

	if cooled.PendingPermissions[0].LastKeySent != "1" || cooled.PendingPermissions[0].LastKeySentAt == nil || !cooled.PendingPermissions[0].LastKeySentAt.Equal(click) {
		t.Fatalf("cooled pending = %+v", cooled.PendingPermissions[0])
	}

	untagged := State{State: ActivityAwaitingPermission, Tool: toolRunCommand, Since: t0}
	if cleared, ok := DecideInputWaitTransition(untagged, keys, "1", true, click); !ok || cleared.State != ActivityWorking {
		t.Fatalf("untagged permission = (%+v, %v), want working", cleared, ok)
	}
}

func TestDecideActivityState_UntaggedPermissionQueueIsCapped(t *testing.T) {
	t.Parallel()

	cur := State{
		State:      ActivityAwaitingPermission,
		Tool:       toolRunCommand,
		Detail:     "tagged",
		ToolCallID: "c1",
		Since:      t0,
		PendingPermissions: []api.PendingPermission{
			{Tool: toolRunCommand, Detail: "tagged", ToolCallID: "c1", Since: t0},
		},
	}

	for i := range maxPendingPermissions + 10 {
		rec := api.MissionActivity{
			At:   t0.Add(time.Duration(i+1) * time.Millisecond),
			Kind: api.ActivityPermissionRequest,
			Tool: toolRunCommand,
			Text: &api.ClippedText{Text: "untagged-" + string(rune('a'+(i%26)))},
		}
		next, _ := DecideActivityState(cur, rec)
		cur = next
	}

	if len(cur.PendingPermissions) != maxPendingPermissions {
		t.Fatalf("len(PendingPermissions) = %d, want cap %d", len(cur.PendingPermissions), maxPendingPermissions)
	}
}
