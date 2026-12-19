package domain

import (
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

	var cur ActivityState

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

	cur := ActivityState{State: ActivityAwaitingPrompt, Since: t0.Add(10 * time.Second)}

	if next, changed := DecideActivityState(cur, at(api.ActivityToolEnd, 9)); changed || next != cur {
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

func TestActivityStateDecider_OwnerQuestionToolsEnterWaitingImmediately(t *testing.T) {
	t.Parallel()

	for _, tool := range []string{"ask_question", "AskUserQuestion"} {
		start := api.MissionActivity{Kind: api.ActivitySessionStart, At: t0}
		ask := api.MissionActivity{Kind: api.ActivityToolStart, Tool: tool, At: t0.Add(2 * time.Second)}
		done := api.MissionActivity{Kind: api.ActivityToolEnd, Tool: tool, At: t0.Add(5 * time.Second)}

		cur, changed := DecideActivityState(ActivityState{}, start)
		if !changed || cur.State != ActivityWorking {
			t.Fatalf("%s start: %+v changed=%v", tool, cur, changed)
		}

		cur, changed = DecideActivityState(cur, ask)
		if !changed || cur.State != ActivityAwaitingPermission || cur.Tool != tool {
			t.Fatalf("%s ask: %+v changed=%v, want awaiting_permission with tool=%s", tool, cur, changed, tool)
		}

		// InboxAt must be immediate (0s delay) while waiting on the TUI question.
		since := cur.Since
		view := api.MissionView{Status: MissionStatusRunning, ActivityState: cur.State, ActivityTool: cur.Tool, ActivitySince: &since}

		if inboxAt := InboxAt(view); inboxAt == nil || !inboxAt.Equal(since) {
			t.Fatalf("%s InboxAt = %v, want immediate %v", tool, inboxAt, since)
		}

		cur, changed = DecideActivityState(cur, done)
		if !changed || cur.State != ActivityWorking || cur.Tool != "" {
			t.Fatalf("%s done: %+v changed=%v, want working", tool, cur, changed)
		}
	}
}

func TestDecideActivityState_AgyBypassSandboxCommandPermission(t *testing.T) {
	t.Parallel()

	// Sandboxed run_command stays working.
	cur := ActivityState{State: ActivityWorking, Since: t0}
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
		Input: &api.ClippedText{Text: `{"BypassSandbox":true,"CommandLine":"./bin/ink ask --project agentink q4.json"}`},
	}

	permState, changed := DecideActivityState(cur, bypass)
	if !changed || permState.State != ActivityAwaitingPermission || permState.Tool != toolRunCommand || permState.Detail != "./bin/ink ask --project agentink q4.json" {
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
