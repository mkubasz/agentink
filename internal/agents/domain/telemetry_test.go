package domain_test

import (
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestTelemetryState_ClaudeSubagentsNoDoubleCount(t *testing.T) {
	t.Parallel()

	st := domain.NewMissionTelemetryState()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	applyClaudeSubagentFallbackThenNative(t, st, now)

	// 3. Second parallel subagent starts.
	st.ApplyActivity(api.MissionActivity{
		At:           now.Add(20 * time.Millisecond),
		Agent:        domain.AgentClaude,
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
		Agent:      domain.AgentClaude,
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
		Agent:      domain.AgentClaude,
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
func applyClaudeSubagentFallbackThenNative(t *testing.T, st *domain.MissionTelemetryState, now time.Time) {
	t.Helper()

	// 1. PreToolUse(Agent) starts fallback subagent tracking.
	changed := st.ApplyActivity(api.MissionActivity{
		At:         now,
		Agent:      domain.AgentClaude,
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
		Agent:        domain.AgentClaude,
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

	st := domain.NewMissionTelemetryState()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	// invoke_subagent starts and returns a conversationId.
	st.ApplyActivity(api.MissionActivity{
		At:         now,
		Agent:      domain.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       "invoke_subagent",
		ToolCallID: "call_1",
		Input:      &api.ClippedText{Text: `{"Role":"Codebase Researcher","TypeName":"research"}`},
	})
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(50 * time.Millisecond),
		Agent:      domain.AgentAgy,
		Kind:       api.ActivityToolEnd,
		Tool:       "invoke_subagent",
		ToolCallID: "call_1",
		Input:      &api.ClippedText{Text: `{"Role":"Codebase Researcher","TypeName":"research"}`},
		Output:     &api.ClippedText{Text: `{"conversationId":"sub-conv-1"}`},
	})

	// Subagent's own hook arrives with the same conversationId -> no double count, keeps role.
	st.ApplyActivity(api.MissionActivity{
		At:           now.Add(100 * time.Millisecond),
		Agent:        domain.AgentAgy,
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
		Agent:      domain.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       "swarm",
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
		Agent:      domain.AgentAgy,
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
		Agent:      domain.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       "swarm",
		ToolCallID: "call_4",
		Input:      &api.ClippedText{Text: `{"action":"kill","name":"worker"}`},
	})

	if snap = st.Snapshot(); snap.HasSubagents || snap.SubagentCount != 0 {
		t.Fatalf("after swarm kill: want 0, got %+v", snap)
	}
}

func TestTelemetryState_ShellLifecycleAndRuntimeDeduplication(t *testing.T) {
	t.Parallel()

	st := domain.NewMissionTelemetryState()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	assertShellDeduplicatedAndEnriched(t, st, now)

	// Background daemon shell launched via run_command.
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(time.Second),
		Agent:      domain.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       "run_command",
		ToolCallID: "cmd_bg",
		Input:      &api.ClippedText{Text: `{"CommandLine":"npm run dev","IsDaemon":true}`},
	})
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(2 * time.Second),
		Agent:      domain.AgentAgy,
		Kind:       api.ActivityToolEnd,
		Tool:       "run_command",
		ToolCallID: "cmd_bg",
		Input:      &api.ClippedText{Text: `{"CommandLine":"npm run dev","IsDaemon":true}`},
		Output:     &api.ClippedText{Text: `{"TaskId":"task-dev-1","status":"running"}`},
	})

	// Root turn_end prunes stale foreground cmd_1, keeps background task-dev-1 and runtime shells.
	st.ApplyActivity(api.MissionActivity{
		At:    now.Add(3 * time.Second),
		Agent: domain.AgentAgy,
		Kind:  api.ActivityTurnEnd,
	})
	st.ApplyRuntimeInspect(domain.InspectResult{State: domain.InspectRunning})

	snap := st.Snapshot()
	if !snap.HasShells || snap.ShellCount != 1 || snap.Shells[0].ID != "task-dev-1" || !snap.Shells[0].Background {
		t.Fatalf("after turn_end want only background task-dev-1, got %+v", snap)
	}

	// manage_task kill closes background shell.
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(4 * time.Second),
		Agent:      domain.AgentAgy,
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
func assertShellDeduplicatedAndEnriched(t *testing.T, st *domain.MissionTelemetryState, now time.Time) {
	t.Helper()

	// Foreground run_command starts.
	st.ApplyActivity(api.MissionActivity{
		At:         now,
		Agent:      domain.AgentAgy,
		Kind:       api.ActivityToolStart,
		Tool:       "run_command",
		ToolCallID: "cmd_1",
		Input:      &api.ClippedText{Text: `{"CommandLine":"go test ./..."}`},
	})

	// Runtime inspect sees the same shell process (zsh -c go test ./...) PLUS an independent interactive zsh.
	st.ApplyRuntimeInspect(domain.InspectResult{
		State: domain.InspectRunning,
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
	st := domain.NewMissionTelemetryState()

	if !st.ApplyActivity(api.MissionActivity{
		At:         now,
		Agent:      domain.AgentPi,
		Kind:       api.ActivityToolStart,
		Tool:       "subagent",
		ToolCallID: "pi_sub_1",
		Input:      &api.ClippedText{Text: `{"agent":"worker","label":"inspect tests","task":"run tests"}`},
	}) {
		t.Fatal("expected snapshot change on pi subagent start")
	}

	if !st.ApplyActivity(api.MissionActivity{
		At:         now.Add(time.Second),
		Agent:      domain.AgentPi,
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
		Agent:      domain.AgentPi,
		Kind:       api.ActivityToolEnd,
		Tool:       "subagent",
		ToolCallID: "pi_sub_1",
		Output:     &api.ClippedText{Text: "done"},
	})
	st.ApplyActivity(api.MissionActivity{
		At:         now.Add(3 * time.Second),
		Agent:      domain.AgentPi,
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
