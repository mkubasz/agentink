package telemetry_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/agents/domain/telemetry"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestTelemetryState_ClaudeSubagentsNoDoubleCount(t *testing.T) {
	t.Parallel()

	st := telemetry.NewMissionTelemetryState()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	applyClaudeSubagentFallbackThenNative(t, st, now)

	// 3. Second parallel subagent starts.
	st.ApplyActivity(api.MissionActivity{
		At:           now.Add(20 * time.Millisecond),
		Agent:        activity.AgentClaude,
		Kind:         api.ActivitySubagentStart,
		SubagentID:   "agent-a2",
		SubagentType: "Plan",
	})

	snap := st.Snapshot()
	if !snap.HasSubagents || snap.SubagentCount != 2 {
		t.Fatalf("with 2 parallel subagents: %+v", snap)
	}

	// 4. First subagent stops -> 1 remains.
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(time.Second),
		Agent:      activity.AgentClaude,
		Kind:       api.ActivitySubagentStop,
		SubagentID: "agent-a1",
	})

	snap = st.Snapshot()
	if !snap.HasSubagents || snap.SubagentCount != 1 || snap.Subagents[0].ID != "agent-a2" {
		t.Fatalf("after first SubagentStop: %+v", snap)
	}

	// 5. Second subagent stops -> 0 remain.
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(2 * time.Second),
		Agent:      activity.AgentClaude,
		Kind:       api.ActivitySubagentStop,
		SubagentID: "agent-a2",
	})

	snap = st.Snapshot()
	if snap.HasSubagents || snap.SubagentCount != 0 {
		t.Fatalf("after all stopped: %+v", snap)
	}
}

// applyClaudeSubagentFallbackThenNative covers the first two steps: the Agent
// tool_start starts fallback tracking and the native SubagentStart replaces it.
func applyClaudeSubagentFallbackThenNative(t *testing.T, st *telemetry.MissionTelemetryState, now time.Time) {
	t.Helper()

	// 1. PreToolUse(Agent) starts fallback subagent tracking.
	changed := st.ApplyActivity(api.MissionActivity{
		At:         now,
		Agent:      activity.AgentClaude,
		Kind:       api.ActivityToolStart,
		Tool:       "Agent",
		ToolCallID: "toolu_1",
		Input:      &api.ClippedText{Text: `{"description":"Research auth","subagent_type":"Explore"}`},
	})
	if !changed {
		t.Fatal("expected change on Agent tool_start")
	}

	snap := st.Snapshot()
	if !snap.HasSubagents || snap.SubagentCount != 1 {
		t.Fatalf("after tool_start: %+v", snap)
	}

	// 2. Native SubagentStart arrives — must replace fallback without double-counting.
	st.ApplyActivity(api.MissionActivity{
		At:           now.Add(10 * time.Millisecond),
		Agent:        activity.AgentClaude,
		Kind:         api.ActivitySubagentStart,
		SubagentID:   "agent-a1",
		SubagentType: "Explore",
	})

	snap = st.Snapshot()
	if !snap.HasSubagents || snap.SubagentCount != 1 || snap.Subagents[0].ID != "agent-a1" {
		t.Fatalf("after SubagentStart (must not double count): %+v", snap)
	}
}

func TestTelemetryState_AgyInvokeSubagentManageAndSwarm(t *testing.T) {
	t.Parallel()

	st := telemetry.NewMissionTelemetryState()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	// invoke_subagent starts and returns a conversationId.
	st.ApplyActivity(api.MissionActivity{
		At:         now,
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       testToolInvokeSubagent,
		ToolCallID: "call_1",
		Input:      &api.ClippedText{Text: testInvokeResearchInput},
	})
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(50 * time.Millisecond),
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolEnd,
		Tool:       testToolInvokeSubagent,
		ToolCallID: "call_1",
		Input:      &api.ClippedText{Text: testInvokeResearchInput},
		Output:     &api.ClippedText{Text: `{"conversationId":"sub-conv-1"}`},
	})

	// Subagent's own hook arrives with the same conversationId -> no double count, keeps role.
	st.ApplyActivity(api.MissionActivity{
		At:           now.Add(100 * time.Millisecond),
		Agent:        activity.AgentAgy,
		Kind:         api.ActivitySubagentStart,
		SubagentID:   "sub-conv-1",
		SubagentType: "subagent",
	})

	snap := st.Snapshot()
	if !snap.HasSubagents || snap.SubagentCount != 1 || snap.Subagents[0].Role != "Codebase Researcher" {
		t.Fatalf("after invoke_subagent + SubagentStart: %+v", snap)
	}

	// Swarm adds 2 workers.
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(200 * time.Millisecond),
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       testToolSwarm,
		ToolCallID: "call_2",
		Input:      &api.ClippedText{Text: `{"action":"add","name":"worker","n":2}`},
	})

	snap = st.Snapshot()
	if snap.SubagentCount != 3 {
		t.Fatalf("after swarm add n=2: want 3, got %+v", snap)
	}

	// manage_subagents kills sub-conv-1, swarm kills worker group.
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(300 * time.Millisecond),
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       "manage_subagents",
		ToolCallID: "call_3",
		Input:      &api.ClippedText{Text: `{"Action":"kill","ConversationIds":["sub-conv-1"]}`},
	})

	if snap = st.Snapshot(); snap.SubagentCount != 2 {
		t.Fatalf("after manage_subagents kill: want 2, got %+v", snap)
	}

	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(400 * time.Millisecond),
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       testToolSwarm,
		ToolCallID: "call_4",
		Input:      &api.ClippedText{Text: `{"action":"kill","name":"worker"}`},
	})

	if snap = st.Snapshot(); snap.HasSubagents || snap.SubagentCount != 0 {
		t.Fatalf("after swarm kill: want 0, got %+v", snap)
	}
}

func TestTelemetryState_ShellLifecycleAndRuntimeDeduplication(t *testing.T) {
	t.Parallel()

	st := telemetry.NewMissionTelemetryState()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	assertShellDeduplicatedAndEnriched(t, st, now)

	// Background daemon shell launched via run_command.
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(time.Second),
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       "run_command",
		ToolCallID: "cmd_bg",
		Input:      &api.ClippedText{Text: `{"CommandLine":"npm run dev","IsDaemon":true}`},
	})
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(2 * time.Second),
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolEnd,
		Tool:       "run_command",
		ToolCallID: "cmd_bg",
		Input:      &api.ClippedText{Text: `{"CommandLine":"npm run dev","IsDaemon":true}`},
		Output:     &api.ClippedText{Text: `{"TaskId":"task-dev-1","status":"running"}`},
	})

	// Root turn_end prunes stale foreground cmd_1, keeps background task-dev-1 and runtime shells.
	st.ApplyActivity(api.MissionActivity{
		At:    now.Add(3 * time.Second),
		Agent: activity.AgentAgy,
		Kind:  api.ActivityTurnEnd,
	})
	st.ApplyRuntimeInspect(runtime.InspectResult{State: runtime.InspectRunning})

	snap := st.Snapshot()
	if !snap.HasShells || snap.ShellCount != 1 || snap.Shells[0].ID != "task-dev-1" || !snap.Shells[0].Background {
		t.Fatalf("after turn_end want only background task-dev-1, got %+v", snap)
	}

	// manage_task kill closes background shell.
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(4 * time.Second),
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       "manage_task",
		ToolCallID: "kill_1",
		Input:      &api.ClippedText{Text: `{"Action":"kill","TaskId":"task-dev-1"}`},
	})

	snap = st.Snapshot()
	if snap.HasShells || snap.ShellCount != 0 {
		t.Fatalf("after manage_task kill want 0 shells, got %+v", snap)
	}
}

// assertShellDeduplicatedAndEnriched starts a foreground run_command, lets the
// runtime inspect report the same process plus an independent shell, and checks
// the two are deduplicated and the tool shell is enriched with the process data.
func assertShellDeduplicatedAndEnriched(t *testing.T, st *telemetry.MissionTelemetryState, now time.Time) {
	t.Helper()

	// Foreground run_command starts.
	st.ApplyActivity(api.MissionActivity{
		At:         now,
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       "run_command",
		ToolCallID: "cmd_1",
		Input:      &api.ClippedText{Text: `{"CommandLine":"go test ./..."}`},
	})

	// Runtime inspect sees the same shell process (zsh -c go test ./...) PLUS an independent interactive zsh.
	st.ApplyRuntimeInspect(runtime.InspectResult{
		State: runtime.InspectRunning,
		Shells: []api.MissionShellView{
			{ID: "pid:501", Name: testShellZsh, Command: "/bin/zsh -c go test ./...", PID: 501, Source: "process"},
			{ID: "pid:502", Name: testShellBash, Command: "/bin/bash -i", PID: 502, Source: "process"},
		},
	})

	snap := st.Snapshot()
	if !snap.HasShells || snap.ShellCount != 2 {
		t.Fatalf("want 2 shells (1 deduplicated + 1 independent), got %+v", snap)
	}

	// Verify deduplicated tool shell got enriched with PID 501 and name zsh.
	var foundEnriched bool

	for _, sh := range snap.Shells {
		if sh.ID == "cmd_1" && sh.PID == 501 && sh.Name == testShellZsh {
			foundEnriched = true
		}
	}

	if !foundEnriched {
		t.Fatalf("expected cmd_1 enriched with PID 501 and name zsh: %+v", snap.Shells)
	}
}

func TestMissionTelemetryState_PiSubagentAndBashTool(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 18, 12, 30, 0, 0, time.UTC)
	st := telemetry.NewMissionTelemetryState()

	if !st.ApplyActivity(api.MissionActivity{
		At:         now,
		Agent:      activity.AgentPi,
		Kind:       api.ActivityToolStart,
		Tool:       "subagent",
		ToolCallID: "pi_sub_1",
		Input:      &api.ClippedText{Text: `{"agent":"worker","label":"inspect tests","task":"run tests"}`},
	}) {
		t.Fatal("expected snapshot change on pi subagent start")
	}

	if !st.ApplyActivity(api.MissionActivity{
		At:         now.Add(time.Second),
		Agent:      activity.AgentPi,
		Kind:       api.ActivityToolStart,
		Tool:       "bash",
		ToolCallID: "pi_bash_1",
		Input:      &api.ClippedText{Text: `{"command":"go test ./..."}`},
	}) {
		t.Fatal("expected snapshot change on pi bash start")
	}

	snap := st.Snapshot()
	if !snap.HasSubagents || snap.SubagentCount != 1 || snap.Subagents[0].Role != "inspect tests" || snap.Subagents[0].AgentType != "worker" {
		t.Fatalf("pi subagents = %+v", snap)
	}

	if !snap.HasShells || snap.ShellCount != 1 || snap.Shells[0].Name != "bash" {
		t.Fatalf("pi shells = %+v", snap)
	}

	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(2 * time.Second),
		Agent:      activity.AgentPi,
		Kind:       api.ActivityToolEnd,
		Tool:       "subagent",
		ToolCallID: "pi_sub_1",
		Output:     &api.ClippedText{Text: "done"},
	})
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(3 * time.Second),
		Agent:      activity.AgentPi,
		Kind:       api.ActivityToolEnd,
		Tool:       "bash",
		ToolCallID: "pi_bash_1",
		Output:     &api.ClippedText{Text: "PASS"},
	})

	snap = st.Snapshot()
	if snap.HasSubagents || snap.HasShells {
		t.Fatalf("after pi tools finish want 0 subagents/shells, got %+v", snap)
	}
}

const (
	testToolBash            = "Bash"
	testAgentExplore        = "Explore"
	testToolInvokeSubagent  = "invoke_subagent"
	testToolSwarm           = "swarm"
	testInvokeResearchInput = `{"Role":"Codebase Researcher","TypeName":"research"}`
)

func TestTelemetry_D1_StoppedSubagentTombstone(t *testing.T) {
	t.Parallel()

	st := telemetry.NewMissionTelemetryState()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	st.ApplyActivity(api.MissionActivity{
		At:           now,
		Agent:        activity.AgentClaude,
		Kind:         api.ActivitySubagentStart,
		SubagentID:   "sub-tomb-1",
		SubagentType: testAgentExplore,
	})
	st.ApplyActivity(api.MissionActivity{
		At:           now.Add(time.Second),
		Agent:        activity.AgentClaude,
		Kind:         api.ActivitySubagentStop,
		SubagentID:   "sub-tomb-1",
		SubagentType: testAgentExplore,
	})

	// Late async PostToolUse arriving after SubagentStop must NOT resurrect sub-tomb-1.
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(2 * time.Second),
		Agent:      activity.AgentClaude,
		Kind:       api.ActivityToolEnd,
		SubagentID: "sub-tomb-1",
		Tool:       "Read",
		ToolCallID: "tu_late",
	})

	snap := st.Snapshot()
	if snap.HasSubagents || snap.SubagentCount != 0 {
		t.Fatalf("D1 regression: late tool_end resurrected stopped subagent: %+v", snap)
	}
}

func TestTelemetry_D2_SyncAgentToolEndClearsNativeSubagent(t *testing.T) {
	t.Parallel()

	st := telemetry.NewMissionTelemetryState()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	// SubagentStart sets hasNativeSubagents = true.
	st.ApplyActivity(api.MissionActivity{
		At:           now,
		Agent:        activity.AgentClaude,
		Kind:         api.ActivitySubagentStart,
		SubagentID:   "agent-sync-99",
		SubagentType: testAgentExplore,
	})

	// Parent synchronous Agent tool_end returns agentId without a SubagentStop arriving.
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(3 * time.Second),
		Agent:      activity.AgentClaude,
		Kind:       api.ActivityToolEnd,
		Tool:       "Agent",
		ToolCallID: "tu_agent_99",
		Input:      &api.ClippedText{Text: `{"description":"check files","subagent_type":"Explore"}`},
		Output:     &api.ClippedText{Text: `{"agentId":"agent-sync-99","status":"completed"}`},
	})

	snap := st.Snapshot()
	if snap.HasSubagents || snap.SubagentCount != 0 {
		t.Fatalf("D2 regression: sync Agent tool_end did not clear native subagent: %+v", snap)
	}
}

func TestTelemetry_D3_ProseNotPromotedToBackgroundShell(t *testing.T) {
	t.Parallel()

	st := telemetry.NewMissionTelemetryState()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	st.ApplyActivity(api.MissionActivity{
		At:         now,
		Agent:      activity.AgentClaude,
		Kind:       api.ActivityToolStart,
		Tool:       testToolBash,
		ToolCallID: "tu_grep_1",
		Input:      &api.ClippedText{Text: `{"command":"grep -n 'still running' docs.md"}`},
	})
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(time.Second),
		Agent:      activity.AgentClaude,
		Kind:       api.ActivityToolEnd,
		Tool:       testToolBash,
		ToolCallID: "tu_grep_1",
		Input:      &api.ClippedText{Text: `{"command":"grep -n 'still running' docs.md"}`},
		Output:     &api.ClippedText{Text: `{"stdout":"line 42: background shell still running in the background\n","stderr":"","interrupted":false}`},
	})

	snap := st.Snapshot()
	if snap.HasShells || snap.ShellCount != 0 {
		t.Fatalf("D3 regression: prose in stdout promoted foreground Bash to active background shell: %+v", snap)
	}
}

func TestTelemetry_D4_TaskNotificationClosesBackgroundShell(t *testing.T) {
	t.Parallel()

	st := telemetry.NewMissionTelemetryState()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	st.ApplyActivity(api.MissionActivity{
		At:         now,
		Agent:      activity.AgentClaude,
		Kind:       api.ActivityToolStart,
		Tool:       testToolBash,
		ToolCallID: "tu_bg_1",
		Input:      &api.ClippedText{Text: `{"command":"npm test","run_in_background":true}`},
	})
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(500 * time.Millisecond),
		Agent:      activity.AgentClaude,
		Kind:       api.ActivityToolEnd,
		Tool:       testToolBash,
		ToolCallID: "tu_bg_1",
		Input:      &api.ClippedText{Text: `{"command":"npm test","run_in_background":true}`},
		Output:     &api.ClippedText{Text: `{"backgroundTaskId":"bg-task-77","stdout":""}`},
	})

	if snap := st.Snapshot(); !snap.HasShells || snap.ShellCount != 1 || snap.Shells[0].ID != "bg-task-77" {
		t.Fatalf("expected active background shell bg-task-77, got %+v", snap)
	}

	// Claude delivers completion via <task-notification> in a prompt record.
	st.ApplyActivity(api.MissionActivity{
		At:    now.Add(10 * time.Second),
		Agent: activity.AgentClaude,
		Kind:  api.ActivityPrompt,
		Text:  &api.ClippedText{Text: "<task-notification>\n<task-id>bg-task-77</task-id>\n<tool-use-id>tu_bg_1</tool-use-id>\n<status>completed</status>\n</task-notification>"},
	})

	snap := st.Snapshot()
	if snap.HasShells || snap.ShellCount != 0 {
		t.Fatalf("D4 regression: <task-notification> did not close background shell: %+v", snap)
	}

	if snap.FinishedShellCount != 1 || len(snap.FinishedShells) != 1 || snap.FinishedShells[0].ID != "bg-task-77" || snap.FinishedShells[0].FinishedAt == nil {
		t.Fatalf("expected finished shell bg-task-77 with FinishedAt, got %+v", snap)
	}
}

func TestTelemetry_D4_ProcessInspectedReconciliationGuard(t *testing.T) {
	t.Parallel()

	st := telemetry.NewMissionTelemetryState()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	st.ApplyActivity(api.MissionActivity{
		At:         now,
		Agent:      activity.AgentClaude,
		Kind:       api.ActivityToolStart,
		Tool:       testToolBash,
		ToolCallID: "tu_bg_reconcile",
		Input:      &api.ClippedText{Text: `{"command":"npm run dev","run_in_background":true}`},
	})
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(100 * time.Millisecond),
		Agent:      activity.AgentClaude,
		Kind:       api.ActivityToolEnd,
		Tool:       testToolBash,
		ToolCallID: "tu_bg_reconcile",
		Input:      &api.ClippedText{Text: `{"command":"npm run dev","run_in_background":true}`},
		Output:     &api.ClippedText{Text: `{"backgroundTaskId":"bg-rec-1"}`},
	})

	// 1. ProcessInspected=false (e.g. ps timeout) must NEVER evict active shell.
	st.ApplyRuntimeInspect(runtime.InspectResult{
		State:            runtime.InspectRunning,
		ProcessInspected: false,
		RootPID:          4200,
		At:               now.Add(30 * time.Second),
	})

	if snap := st.Snapshot(); !snap.HasShells || snap.ShellCount != 1 {
		t.Fatalf("ProcessInspected=false evicted active shell: %+v", snap)
	}

	// 2. RootPID=0 must NEVER evict active shell.
	st.ApplyRuntimeInspect(runtime.InspectResult{
		State:            runtime.InspectRunning,
		ProcessInspected: true,
		RootPID:          0,
		At:               now.Add(30 * time.Second),
	})

	if snap := st.Snapshot(); !snap.HasShells || snap.ShellCount != 1 {
		t.Fatalf("RootPID=0 evicted active shell: %+v", snap)
	}

	// 3. Inside 5s spawn grace window must NEVER evict active shell.
	st.ApplyRuntimeInspect(runtime.InspectResult{
		State:            runtime.InspectRunning,
		ProcessInspected: true,
		RootPID:          4200,
		At:               now.Add(3 * time.Second),
	})

	if snap := st.Snapshot(); !snap.HasShells || snap.ShellCount != 1 {
		t.Fatalf("inside 5s grace window evicted active shell: %+v", snap)
	}

	// 4. ProcessInspected=true && RootPID>0 && len(Shells)==0 && >=5s reconciles stale shell to finished.
	st.ApplyRuntimeInspect(runtime.InspectResult{
		State:            runtime.InspectRunning,
		ProcessInspected: true,
		RootPID:          4200,
		At:               now.Add(10 * time.Second),
	})

	snap := st.Snapshot()
	if snap.HasShells || snap.ShellCount != 0 {
		t.Fatalf("guarded OS reconciliation failed to clear stale shell: %+v", snap)
	}

	if snap.FinishedShellCount != 1 || len(snap.FinishedShells) != 1 || snap.FinishedShells[0].ID != "bg-rec-1" {
		t.Fatalf("reconciled shell missing from finished history: %+v", snap)
	}
}

func TestTelemetry_FinishedHistoryCapAndExactTotals(t *testing.T) {
	t.Parallel()

	st := telemetry.NewMissionTelemetryState()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	for i := 1; i <= 135; i++ {
		ts := now.Add(time.Duration(i) * time.Second)
		id := fmt.Sprintf("tu_sh_%03d", i)

		st.ApplyActivity(api.MissionActivity{
			At:         ts,
			Agent:      activity.AgentClaude,
			Kind:       api.ActivityToolStart,
			Tool:       testToolBash,
			ToolCallID: id,
			Input:      &api.ClippedText{Text: fmt.Sprintf(`{"command":"echo %d"}`, i)},
		})
		st.ApplyActivity(api.MissionActivity{
			At:         ts.Add(50 * time.Millisecond),
			Agent:      activity.AgentClaude,
			Kind:       api.ActivityToolEnd,
			Tool:       testToolBash,
			ToolCallID: id,
			Input:      &api.ClippedText{Text: fmt.Sprintf(`{"command":"echo %d"}`, i)},
			Output:     &api.ClippedText{Text: `{"stdout":"ok"}`},
		})
	}

	for i := 1; i <= 112; i++ {
		ts := now.Add(time.Duration(200+i) * time.Second)
		sid := fmt.Sprintf("sub-%03d", i)

		st.ApplyActivity(api.MissionActivity{
			At:           ts,
			Agent:        activity.AgentClaude,
			Kind:         api.ActivitySubagentStart,
			SubagentID:   sid,
			SubagentType: testAgentExplore,
		})
		st.ApplyActivity(api.MissionActivity{
			At:           ts.Add(50 * time.Millisecond),
			Agent:        activity.AgentClaude,
			Kind:         api.ActivitySubagentStop,
			SubagentID:   sid,
			SubagentType: testAgentExplore,
		})
	}

	snap := st.Snapshot()
	if snap.HasShells || snap.HasSubagents {
		t.Fatalf("expected 0 active shells/subagents, got %+v", snap)
	}

	if snap.FinishedShellCount != 135 || len(snap.FinishedShells) != 100 || snap.FinishedShells[0].ID != "tu_sh_135" {
		t.Fatalf("finished shells = count:%d len:%d newest:%q, want 135/100/tu_sh_135", snap.FinishedShellCount, len(snap.FinishedShells), snap.FinishedShells[0].ID)
	}

	if snap.FinishedSubagentCount != 112 || len(snap.FinishedSubagents) != 100 || snap.FinishedSubagents[0].ID != "sub-112" {
		t.Fatalf("finished subagents = count:%d len:%d newest:%q, want 112/100/sub-112", snap.FinishedSubagentCount, len(snap.FinishedSubagents), snap.FinishedSubagents[0].ID)
	}
}

func TestTelemetry_LateInvokeSubagentToolEndRespectsTombstone(t *testing.T) {
	t.Parallel()

	st := telemetry.NewMissionTelemetryState()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	st.ApplyActivity(api.MissionActivity{
		At:         now,
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       testToolInvokeSubagent,
		ToolCallID: "call_late_invoke",
		Input:      &api.ClippedText{Text: testInvokeResearchInput},
	})
	st.ApplyActivity(api.MissionActivity{
		At:           now.Add(10 * time.Millisecond),
		Agent:        activity.AgentAgy,
		Kind:         api.ActivitySubagentStart,
		SubagentID:   "sub-late-conv-1",
		SubagentType: "research",
	})
	st.ApplyActivity(api.MissionActivity{
		At:           now.Add(50 * time.Millisecond),
		Agent:        activity.AgentAgy,
		Kind:         api.ActivitySubagentStop,
		SubagentID:   "sub-late-conv-1",
		SubagentType: "research",
	})

	// Late invoke_subagent tool_end carrying the stopped conversationId must NOT resurrect it.
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(100 * time.Millisecond),
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolEnd,
		Tool:       testToolInvokeSubagent,
		ToolCallID: "call_late_invoke",
		Input:      &api.ClippedText{Text: testInvokeResearchInput},
		Output:     &api.ClippedText{Text: `{"conversationId":"sub-late-conv-1"}`},
	})

	snap := st.Snapshot()
	if snap.HasSubagents || snap.SubagentCount != 0 {
		t.Fatalf("late invoke_subagent tool_end resurrected stopped subagent: %+v", snap)
	}
}

func TestTelemetry_SwarmAddRestartClearsTombstoneWhileLateToolEndRespectsIt(t *testing.T) {
	t.Parallel()

	st := telemetry.NewMissionTelemetryState()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	const addInput = `{"action":"add","name":"worker"}`

	// 1. Initial swarm add starts worker "swarm:worker".
	st.ApplyActivity(api.MissionActivity{
		At:         now,
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       testToolSwarm,
		ToolCallID: "swarm_call_1",
		Input:      &api.ClippedText{Text: addInput},
	})

	if snap := st.Snapshot(); !snap.HasSubagents || snap.SubagentCount != 1 || snap.Subagents[0].ID != "swarm:worker" {
		t.Fatalf("after initial swarm add: %+v", snap)
	}

	// 2. manage_subagents kill_all stops and tombstones "swarm:worker".
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(50 * time.Millisecond),
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       "manage_subagents",
		ToolCallID: "kill_all_1",
		Input:      &api.ClippedText{Text: `{"Action":"kill_all"}`},
	})

	if snap := st.Snapshot(); snap.HasSubagents || snap.SubagentCount != 0 {
		t.Fatalf("after kill_all: want 0 subagents, got %+v", snap)
	}

	// 3. Late tool_end for the original swarm add must NOT resurrect the stopped worker.
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(100 * time.Millisecond),
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolEnd,
		Tool:       testToolSwarm,
		ToolCallID: "swarm_call_1",
		Input:      &api.ClippedText{Text: addInput},
	})

	if snap := st.Snapshot(); snap.HasSubagents || snap.SubagentCount != 0 {
		t.Fatalf("late swarm add tool_end resurrected stopped worker: %+v", snap)
	}

	// 4. Fresh swarm add tool_start with the same name must clear the tombstone and track the new worker.
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(200 * time.Millisecond),
		Agent:      activity.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       testToolSwarm,
		ToolCallID: "swarm_call_2",
		Input:      &api.ClippedText{Text: addInput},
	})

	snap := st.Snapshot()
	if !snap.HasSubagents || snap.SubagentCount != 1 || snap.Subagents[0].ID != "swarm:worker" {
		t.Fatalf("fresh swarm add tool_start after kill_all was dropped: %+v", snap)
	}
}
