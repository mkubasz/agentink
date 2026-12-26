package mission_test

import (
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/platform/api"
)

var activityT0 = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

func TestActivityStateDecider_OwnerQuestionToolsEnterWaitingImmediately(t *testing.T) {
	t.Parallel()

	for _, tool := range []string{"ask_question", "AskUserQuestion"} {
		start := api.MissionActivity{Kind: api.ActivitySessionStart, At: activityT0}
		ask := api.MissionActivity{Kind: api.ActivityToolStart, Tool: tool, At: activityT0.Add(2 * time.Second)}
		done := api.MissionActivity{Kind: api.ActivityToolEnd, Tool: tool, At: activityT0.Add(5 * time.Second)}

		cur, changed := activity.DecideActivityState(activity.ActivityState{}, start)
		if !changed || cur.State != activity.ActivityWorking {
			t.Fatalf("%s start: %+v changed=%v", tool, cur, changed)
		}

		cur, changed = activity.DecideActivityState(cur, ask)
		if !changed || cur.State != activity.ActivityAwaitingPermission || cur.Tool != tool {
			t.Fatalf("%s ask: %+v changed=%v, want awaiting_permission with tool=%s", tool, cur, changed, tool)
		}

		// InboxAt must be immediate (0s delay) while waiting on the TUI question.
		since := cur.Since
		view := api.MissionView{Status: mission.MissionStatusRunning, ActivityState: cur.State, ActivityTool: cur.Tool, ActivitySince: &since}

		if inboxAt := mission.InboxAt(view); inboxAt == nil || !inboxAt.Equal(since) {
			t.Fatalf("%s InboxAt = %v, want immediate %v", tool, inboxAt, since)
		}

		cur, changed = activity.DecideActivityState(cur, done)
		if !changed || cur.State != activity.ActivityWorking || cur.Tool != "" {
			t.Fatalf("%s done: %+v changed=%v, want working", tool, cur, changed)
		}
	}
}

// A press clears a wait only when the profile says that key answers it: a
// subagent's agy command is approved with ctrl+k alone; a digit lands in the
// prompt box instead (INK-23's 11:50:42 working while agy still asked).
func TestInputAnswersWait(t *testing.T) {
	t.Parallel()

	agy, err := profiles.DefaultProfilesCatalog().Get(activity.AgentAgy)
	if err != nil {
		t.Fatal(err)
	}

	sub := activity.ActivityState{State: activity.ActivityAwaitingPermission, Tool: "run_command", SubagentID: "s1"}
	root := activity.ActivityState{State: activity.ActivityAwaitingPermission, Tool: "run_command"}
	idle := activity.ActivityState{State: activity.ActivityAwaitingPrompt}

	for _, tc := range []struct {
		name  string
		keys  []api.KeyAction
		st    activity.ActivityState
		val   string
		isKey bool
		want  bool
	}{
		{"subagent ctrl+k", agy.WaitKeys(sub), sub, "ctrl+k", true, true},
		{"subagent digit", agy.WaitKeys(sub), sub, "1", true, false},
		{"subagent manage", agy.WaitKeys(sub), sub, "alt+j", true, false},
		{"subagent text", agy.WaitKeys(sub), sub, "yes", false, false},
		{"root digit", agy.WaitKeys(root), root, "1", true, true},
		{"root escape", agy.WaitKeys(root), root, "escape", true, true},
		{"root text", agy.WaitKeys(root), root, "y", false, false},
		{"no keys text", nil, root, "y", false, true},
		{"idle text", nil, idle, testPromptGoOn, false, true},
		{"working", nil, activity.ActivityState{State: activity.ActivityWorking}, "1", true, false},
	} {
		if got := activity.InputAnswersWait(tc.st, tc.keys, tc.val, tc.isKey); got != tc.want {
			t.Errorf("%s: activity.InputAnswersWait = %v, want %v", tc.name, got, tc.want)
		}
	}
}
