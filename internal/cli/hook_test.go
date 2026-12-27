package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// fixtures returns the probe payloads of one agent in the order they fired.
func fixtures(t *testing.T, agent string) []string {
	t.Helper()

	paths, err := filepath.Glob(filepath.Join("testdata", "hooks", agent, "*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no %s fixtures: %v", agent, err)
	}

	sort.Strings(paths)

	out := make([]string, 0, len(paths))

	for _, p := range paths {
		b, err := os.ReadFile(p) //nolint:gosec // fixture path from a glob over testdata
		if err != nil {
			t.Fatal(err)
		}

		out = append(out, string(b))
	}

	return out
}

const (
	envSocketKey = "AGENTINK_SOCKET"
	hookAnswer   = "{}\n"
)

func hookEnv(socket, missionID string) map[string]string {
	return map[string]string{
		"AGENTINK_MISSION_ID": missionID,
		"AGENTINK_PROJECT":    ownProject,
		envSocketKey:          socket,
	}
}

func showActivity(t *testing.T, socket, missionID string) api.MissionActivityPage {
	t.Helper()

	r := ink(socket, nil, "/", "", "--json", "mission", "show", missionID)
	if r.code != clikit.ExitOK {
		t.Fatalf("mission show: %+v", r)
	}

	var page api.MissionActivityPage
	if err := json.Unmarshal([]byte(r.stdout), &page); err != nil {
		t.Fatalf("mission show json: %v\n%s", err, r.stdout)
	}

	return page
}

// assertTimeline checks the kinds in order, gapless seq from 1 and the
// identity every record carries.
func assertTimeline(t *testing.T, page api.MissionActivityPage, missionID, agent string, want []string) {
	t.Helper()

	if len(page.Records) != len(want) {
		t.Fatalf("records: got %d, want %d: %+v", len(page.Records), len(want), page.Records)
	}

	for i, rec := range page.Records {
		if rec.Kind != want[i] || rec.Seq != int64(i+1) || rec.MissionID != missionID || rec.Agent != agent || rec.Project != "agentink" || rec.At.IsZero() {
			t.Fatalf("record %d: %+v", i, rec)
		}
	}
}

// D1 (G1): the payloads the live probe captured from Claude Code, fed through
// `agentink-cli hook claude`, become the mission's timeline in order, with the tool's
// input and result and the turn's last answer.
func TestHookClaudeProbeFixturesBuildTimeline(t *testing.T) {
	t.Parallel()

	socket, _ := hubDaemon(t)
	missionID := eventlog.NewID(time.Now())
	env := hookEnv(socket, missionID)

	for _, payload := range fixtures(t, "claude") {
		r := ink(socket, env, "/", payload, "hook", "claude")
		if r.code != clikit.ExitOK || r.stdout != hookAnswer {
			t.Fatalf("hook: %+v", r)
		}
	}

	page := showActivity(t, socket, missionID)
	assertTimeline(t, page, missionID, "claude", []string{
		api.ActivitySessionStart, api.ActivityPrompt, api.ActivityToolStart, api.ActivityToolEnd,
		api.ActivityTurnEnd, api.ActivityNotification, api.ActivitySessionEnd,
	})

	assertClaudeContent(t, page.Records)
}

// assertClaudeContent checks what the probe's prompt, Bash call and answer put
// into the records.
func assertClaudeContent(t *testing.T, recs []api.MissionActivity) {
	t.Helper()

	prompt, start, end, turn, idle := recs[1], recs[2], recs[3], recs[4], recs[5]

	if prompt.Text == nil || prompt.Text.Text != "Run the shell command: sleep 1 && echo ink-probe. Then reply DONE." {
		t.Fatalf("prompt text: %+v", prompt.Text)
	}

	if start.Tool != "Bash" || start.ToolCallID == "" || start.ToolCallID != end.ToolCallID {
		t.Fatalf("tool pairing: start=%+v end=%+v", start, end)
	}

	if end.Input == nil || !strings.Contains(end.Input.Text, "sleep 1 && echo ink-probe") ||
		end.Output == nil || !strings.Contains(end.Output.Text, "ink-probe") {
		t.Fatalf("tool input/output: %+v / %+v", end.Input, end.Output)
	}

	if turn.Text == nil || turn.Text.Text != "Wynik: `ink-probe`. DONE" {
		t.Fatalf("turn end text: %+v", turn.Text)
	}

	if !idle.Idle {
		t.Fatalf("idle notification: %+v", idle)
	}
}

// G2 for agy (DP3 A, D2): the probe's workspace hooks.json payloads make a
// timeline: start, the prompt (from the first PreInvocation), the tool with
// its input and result, and the turn's end; the later invocation adds nothing.
func TestHookAgyProbeFixturesBuildTimeline(t *testing.T) {
	t.Parallel()

	socket, _ := hubDaemon(t)
	missionID := eventlog.NewID(time.Now())
	env := hookEnv(socket, missionID)

	for _, payload := range fixtures(t, "agy") {
		r := ink(socket, env, "/", payload, "hook", "agy")
		if r.code != clikit.ExitOK || r.stdout != hookAnswer {
			t.Fatalf("hook: %+v", r)
		}
	}

	page := showActivity(t, socket, missionID)
	assertTimeline(t, page, missionID, "agy", []string{
		api.ActivitySessionStart, api.ActivityPrompt, api.ActivityToolStart, api.ActivityToolEnd, api.ActivityTurnEnd,
	})

	assertAgyContent(t, page.Records)

	if page.State != "awaiting_prompt" {
		t.Fatalf("state after a fully idle stop = %q", page.State)
	}
}

// A failed agy tool call is tool_failed with the error as its output; a Stop
// that is not fully idle is no turn end.
// assertAgyContent checks what the agy probe's prompt and run_command call
// put into the records.
func assertAgyContent(t *testing.T, recs []api.MissionActivity) {
	t.Helper()

	prompt, start, end := recs[1], recs[2], recs[3]
	if prompt.Text == nil || prompt.Text.Text != "Run the shell command: sleep 1 && echo ink-probe. Then reply DONE." {
		t.Fatalf("prompt text: %+v", prompt.Text)
	}

	if start.Tool != "run_command" || start.ToolCallID == "" || start.ToolCallID != end.ToolCallID ||
		end.Input == nil || !strings.Contains(end.Input.Text, "sleep 1 && echo ink-probe") ||
		end.Output == nil || !strings.Contains(end.Output.Text, "ink-probe") {
		t.Fatalf("tool: start=%+v end=%+v", start, end)
	}
}

// G5b (D0b/D4): `agentink-cli mission show` reads the timeline of an id the missions
// projection never saw, such as a Scout expedition's, in text and JSON; an
// id with no timeline at all is an error, not an empty success.
func TestMissionShowUnknownToMissionsReadsActivity(t *testing.T) {
	t.Parallel()

	socket, _ := hubDaemon(t)
	expedition := eventlog.NewID(time.Now())

	if r := ink(socket, nil, "/", "", "mission", "show", expedition); r.code == clikit.ExitOK {
		t.Fatalf("no timeline yet, yet exit 0: %+v", r)
	}

	for _, payload := range fixtures(t, "claude")[:2] {
		if r := ink(socket, hookEnv(socket, expedition), "/", payload, "hook", "claude"); r.stdout != hookAnswer {
			t.Fatalf("hook: %+v", r)
		}
	}

	assertTimeline(t, showActivity(t, socket, expedition), expedition, "claude", []string{api.ActivitySessionStart, api.ActivityPrompt})

	r := ink(socket, nil, "/", "", "mission", "show", expedition)
	if r.code != clikit.ExitOK || !strings.Contains(r.stdout, "state: working") || !strings.Contains(r.stdout, "   2  ") || !strings.Contains(r.stdout, api.ActivityPrompt) {
		t.Fatalf("text: %+v", r)
	}
}

// DQ2 A through the adapter's own path: a payload normalized, masked and
// clipped leaves no part of a secret, whatever the agent and the field, and
// agentinkd's second pass changes no text the adapter did not cut.
// checkMaskedField: no secret in the adapter's text; agentinkd's pass leaves an
// uncut text alone, and on a cut one (no longer JSON, so the plain rules)
// masks more where more is set, never less.
func TestHookAgyAskQuestionEntersAwaitingPermissionAndClears(t *testing.T) {
	t.Parallel()

	preAsk := `{"hookEventName":"PreToolUse","toolCall":{"id":"q1","name":"ask_question","args":{"questions":[{"question":"Scope?"}]}}}`
	postAsk := `{"hookEventName":"PostToolUse","toolCall":{"id":"q1","name":"ask_question","args":{}},"result":"A1: global"}`

	requireAgyToolAwaitsPermissionThenClears(t, "ask_question", preAsk, postAsk)
}

// requireAgyToolAwaitsPermissionThenClears sends an agy PreToolUse hook and
// expects the mission to wait for permission, then the PostToolUse hook and
// expects it to be working again.
func requireAgyToolAwaitsPermissionThenClears(t *testing.T, tool, preHook, postHook string) {
	t.Helper()

	socket, _ := hubDaemon(t)
	missionID := eventlog.NewID(time.Now())
	env := hookEnv(socket, missionID)

	if r := ink(socket, env, "/", preHook, "hook", "agy"); r.code != clikit.ExitOK || r.stdout != hookAnswer {
		t.Fatalf("pre %s hook: %+v", tool, r)
	}

	if page := showActivity(t, socket, missionID); page.State != "awaiting_permission" {
		t.Fatalf("state after %s PreToolUse = %q, want awaiting_permission", tool, page.State)
	}

	if r := ink(socket, env, "/", postHook, "hook", "agy"); r.code != clikit.ExitOK || r.stdout != hookAnswer {
		t.Fatalf("post %s hook: %+v", tool, r)
	}

	if page := showActivity(t, socket, missionID); page.State != "working" {
		t.Fatalf("state after %s PostToolUse = %q, want working", tool, page.State)
	}
}

func TestHookAgyBypassSandboxCommandEntersAwaitingPermissionAndClears(t *testing.T) {
	t.Parallel()

	preCmd := `{"hookEventName":"PreToolUse","toolCall":{"id":"c1","name":"run_command","args":{"BypassSandbox":true,"CommandLine":"./bin/agentink-cli status --json"}}}`
	postCmd := `{"hookEventName":"PostToolUse","toolCall":{"id":"c1","name":"run_command","args":{}},"result":"Command exited with code 0."}`

	requireAgyToolAwaitsPermissionThenClears(t, "bypass run_command", preCmd, postCmd)
}

// requireHookAnswered pipes one payload to `agentink-cli hook <agent>` and expects the
// `{}` answer and exit 0; what names the step in the failure.
func requireHookAnswered(t *testing.T, socket string, env map[string]string, agent, payload, what string) {
	t.Helper()

	if r := ink(socket, env, "/", payload, "hook", agent); r.code != clikit.ExitOK || r.stdout != hookAnswer {
		t.Fatalf("%s: %+v", what, r)
	}
}

// listMissionsJSON runs `agentink-cli --json mission ls` and decodes its output.
func listMissionsJSON(t *testing.T, socket string) []api.MissionView {
	t.Helper()

	listRes := ink(socket, nil, "/", "", "--json", "mission", "ls")
	if listRes.code != clikit.ExitOK {
		t.Fatalf("mission ls: %+v", listRes)
	}

	var missions []api.MissionView
	if err := json.Unmarshal([]byte(listRes.stdout), &missions); err != nil {
		t.Fatalf("decode missions: %v (%s)", err, listRes.stdout)
	}

	return missions
}

func TestHookInstallCLI(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	proj := t.TempDir()
	socket := filepath.Join(t.TempDir(), "none.sock")

	r := ink(socket, map[string]string{"HOME": home, "AGENTINK_BIN": "/opt/bin/agentink-cli"}, proj, "", "--json", "hook", "install", "--claude", "--agy", "--pi", "--dir", proj)
	if r.code != clikit.ExitOK {
		t.Fatalf("hook install failed: %+v", r)
	}

	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); err != nil {
		t.Fatalf("missing ~/.claude/settings.json: %v", err)
	}

	if _, err := os.Stat(filepath.Join(home, ".pi", "agent", "extensions", "agentink-hook.js")); err != nil {
		t.Fatalf("missing ~/.pi/agent/extensions/agentink-hook.js: %v", err)
	}

	if _, err := os.Stat(filepath.Join(proj, ".agents", "hooks.json")); err != nil {
		t.Fatalf("missing .agents/hooks.json: %v", err)
	}
}

func TestHookPiEventsBuildTimelineAndAutoRegister(t *testing.T) {
	t.Parallel()

	socket, _ := hubDaemon(t)
	projDir := t.TempDir()

	if r := ink(socket, nil, projDir, "", "project", "add", projDir, "--slug", "pihub", "--json"); r.code != clikit.ExitOK {
		t.Fatalf("project add: %+v", r)
	}

	env := map[string]string{envSocketKey: socket}

	events := []struct {
		payload string
	}{
		{fmt.Sprintf(`{"session_id":"pi-sess-99","cwd":%q,"model":"google-ai-ultra/gemini-4-neon","event":"session_start","reason":"startup"}`, projDir)},
		{fmt.Sprintf(`{"session_id":"pi-sess-99","cwd":%q,"model":"google-ai-ultra/gemini-4-neon","event":"user_prompt","prompt":"check git status"}`, projDir)},
		{fmt.Sprintf(`{"session_id":"pi-sess-99","cwd":%q,"event":"thinking","text":"git status shows the tree"}`, projDir)},
		{fmt.Sprintf(`{"session_id":"pi-sess-99","cwd":%q,"event":"assistant_message","text":"Checking the tree."}`, projDir)},
		{fmt.Sprintf(`{"session_id":"pi-sess-99","cwd":%q,"event":"thinking","text":"  "}`, projDir)},
		{fmt.Sprintf(`{"session_id":"pi-sess-99","cwd":%q,"event":"tool_start","tool_call_id":"tc_1","tool_name":"bash","tool_input":{"command":"git status"}}`, projDir)},
		{fmt.Sprintf(`{"session_id":"pi-sess-99","cwd":%q,"event":"tool_end","tool_call_id":"tc_1","tool_name":"bash","tool_input":{"command":"git status"},"tool_output":"clean","is_error":false}`, projDir)},
		{fmt.Sprintf(`{"session_id":"pi-sess-99","cwd":%q,"event":"tool_start","tool_call_id":"tc_2","tool_name":"bash","tool_input":{"command":"false"}}`, projDir)},
		{fmt.Sprintf(`{"session_id":"pi-sess-99","cwd":%q,"event":"tool_end","tool_call_id":"tc_2","tool_name":"bash","tool_input":{"command":"false"},"tool_output":"exit 1","is_error":true}`, projDir)},
		{fmt.Sprintf(`{"session_id":"pi-sess-99","cwd":%q,"event":"ui_prompt_start","prompt_kind":"confirm","title":"Allow action?"}`, projDir)},
		{fmt.Sprintf(`{"session_id":"pi-sess-99","cwd":%q,"event":"agent_settled","last_assistant_message":"Repo is clean."}`, projDir)},
		{fmt.Sprintf(`{"session_id":"pi-sess-99","cwd":%q,"event":"session_shutdown","reason":"quit"}`, projDir)},
	}

	for i, ev := range events {
		r := ink(socket, env, projDir, ev.payload, "hook", "pi")
		if r.code != clikit.ExitOK || r.stdout != hookAnswer {
			t.Fatalf("event %d: %+v", i, r)
		}
	}

	listRes := ink(socket, nil, projDir, "", "--json", "mission", "ls", "--project", "pihub")
	if listRes.code != clikit.ExitOK {
		t.Fatalf("mission ls: %+v", listRes)
	}

	var missions []api.MissionView
	if err := json.Unmarshal([]byte(listRes.stdout), &missions); err != nil {
		t.Fatalf("decode missions: %v", err)
	}

	if len(missions) != 1 {
		t.Fatalf("want 1 mission, got %+v", missions)
	}

	m := missions[0]
	if m.Profile != "pi" || m.AgentSessionID != "pi-sess-99" || m.Project != "pihub" {
		t.Fatalf("mission metadata mismatch: %+v", m)
	}

	assertPiTimeline(t, socket, m.MissionID)
}

func assertPiTimeline(t *testing.T, socket, missionID string) {
	t.Helper()

	page := showActivity(t, socket, missionID)
	wantKinds := []string{
		api.ActivitySessionStart,
		api.ActivityPrompt,
		api.ActivityThinking,
		api.ActivityAssistantMessage,
		api.ActivityToolStart,
		api.ActivityToolEnd,
		api.ActivityToolStart,
		api.ActivityToolFailed,
		api.ActivityPermissionRequest,
		api.ActivityTurnEnd,
		api.ActivitySessionEnd,
	}

	if len(page.Records) != len(wantKinds) {
		t.Fatalf("records = %d, want %d: %+v", len(page.Records), len(wantKinds), page.Records)
	}

	for i, want := range wantKinds {
		if page.Records[i].Kind != want || page.Records[i].Agent != "pi" {
			t.Fatalf("record[%d] = (%s, %s), want (%s, %s)", i, page.Records[i].Agent, page.Records[i].Kind, "pi", want)
		}
	}

	if page.Records[9].Text == nil || page.Records[9].Text.Text != "Repo is clean." {
		t.Fatalf("turn_end reply = %+v", page.Records[9].Text)
	}

	if page.Records[2].Text == nil || page.Records[2].Text.Text != "git status shows the tree" ||
		page.Records[3].Text == nil || page.Records[3].Text.Text != "Checking the tree." {
		t.Fatalf("thinking/message = %+v / %+v", page.Records[2].Text, page.Records[3].Text)
	}

	if page.State != "ended" {
		t.Fatalf("final state = %q, want ended", page.State)
	}
}

func TestHookSubagentAndShellTelemetryLiveInMissionList(t *testing.T) {
	t.Parallel()

	socket, _ := hubDaemon(t)
	env := map[string]string{envSocketKey: socket}

	// Register an external Claude session.
	requireHookAnswered(t, socket, env, "claude", `{"session_id":"claude-sub-1","cwd":"/tmp","hook_event_name":"SessionStart","source":"startup","model":"opus"}`, "SessionStart")

	// Start 2 subagents and 1 foreground Bash shell.
	for _, payload := range []string{
		`{"session_id":"claude-sub-1","cwd":"/tmp","hook_event_name":"SubagentStart","agent_id":"sub-1","agent_type":"Explore"}`,
		`{"session_id":"claude-sub-1","cwd":"/tmp","hook_event_name":"SubagentStart","agent_id":"sub-2","agent_type":"Plan"}`,
		`{"session_id":"claude-sub-1","cwd":"/tmp","hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"tu_bash_1","tool_input":{"command":"sleep 30"}}`,
	} {
		requireHookAnswered(t, socket, env, "claude", payload, "hook payload failed")
	}

	// Verify mission ls --json reports has_subagents=true, subagent_count=2, has_shells=true, shell_count=1.
	missions := listMissionsJSON(t, socket)
	if len(missions) != 1 {
		t.Fatalf("want 1 mission, got %+v", missions)
	}

	m := missions[0]
	if !m.HasSubagents || m.SubagentCount != 2 || !m.HasShells || m.ShellCount != 1 {
		t.Fatalf("want subagents=2 shells=1, got has_subagents=%v count=%d has_shells=%v count=%d (%+v)",
			m.HasSubagents, m.SubagentCount, m.HasShells, m.ShellCount, m)
	}

	// Stop one subagent and end the Bash call -> subagents=1, shells=0.
	for _, payload := range []string{
		`{"session_id":"claude-sub-1","cwd":"/tmp","hook_event_name":"SubagentStop","agent_id":"sub-1","agent_type":"Explore"}`,
		`{"session_id":"claude-sub-1","cwd":"/tmp","hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"tu_bash_1","tool_input":{"command":"sleep 30"},"tool_response":{"stdout":"ok"}}`,
	} {
		requireHookAnswered(t, socket, env, "claude", payload, "hook stop payload failed")
	}

	m = listMissionsJSON(t, socket)[0]
	if !m.HasSubagents || m.SubagentCount != 1 || m.HasShells || m.ShellCount != 0 {
		t.Fatalf("after partial stop want subagents=1 shells=0, got %+v", m)
	}
}

// requireAgySubagentNormalization checks that an agy subagent conversation
// keeps the root session ID and emits subagent_start/stop.
func TestHookDisable_PreventsMissionRegistration(t *testing.T) {
	t.Parallel()

	socket, _ := hubDaemon(t)
	env := map[string]string{
		envSocketKey:            socket,
		"AGENTINK_HOOK_DISABLE": "1",
	}

	payload := `{"session_id":"steward-child-1","cwd":"/tmp","hook_event_name":"SessionStart","source":"startup","model":"haiku"}`

	r := ink(socket, env, "/", payload, "hook", "claude")
	if r.code != clikit.ExitOK || r.stdout != hookAnswer {
		t.Fatalf("hook with AGENTINK_HOOK_DISABLE=1: %+v", r)
	}

	missions := listMissionsJSON(t, socket)
	if len(missions) != 0 {
		t.Fatalf("AGENTINK_HOOK_DISABLE=1 registered %d phantom missions: %+v", len(missions), missions)
	}
}
