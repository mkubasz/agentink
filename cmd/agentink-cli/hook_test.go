package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/redact"
	"github.com/mkubasz/agentink/internal/platform/textclip"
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
		envMissionID:       missionID,
		"AGENTINK_PROJECT": ownProject,
		envSocketKey:       socket,
	}
}

func showActivity(t *testing.T, socket, missionID string) api.MissionActivityPage {
	t.Helper()

	r := ink(socket, nil, "/", "", "--json", "mission", "show", missionID)
	if r.code != exitOK {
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

	socket, _ := daemon(t)
	missionID := eventlog.NewID(time.Now())
	env := hookEnv(socket, missionID)

	for _, payload := range fixtures(t, "claude") {
		r := ink(socket, env, "/", payload, "hook", "claude")
		if r.code != exitOK || r.stdout != hookAnswer {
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

	socket, _ := daemon(t)
	missionID := eventlog.NewID(time.Now())
	env := hookEnv(socket, missionID)

	for _, payload := range fixtures(t, "agy") {
		r := ink(socket, env, "/", payload, "hook", "agy")
		if r.code != exitOK || r.stdout != hookAnswer {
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
func TestNormalizeAgyFailureAndBusyStop(t *testing.T) {
	t.Parallel()

	rec, _, ok := normalizeHook(agentAgy, []byte(`{"hookEventName":"PostToolUse","toolCall":{"id":"c1","name":"run_command","args":{}},"result":"","error":"exit 2"}`))
	if !ok || rec.Kind != api.ActivityToolFailed || rec.Output == nil || rec.Output.Text != "exit 2" {
		t.Fatalf("failed tool: %+v %v", rec, ok)
	}

	if _, _, ok := normalizeHook(agentAgy, []byte(`{"hookEventName":"Stop","fullyIdle":false}`)); ok {
		t.Fatal("a busy Stop became a record")
	}
}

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

	socket, _ := daemon(t)
	expedition := eventlog.NewID(time.Now())

	if r := ink(socket, nil, "/", "", "mission", "show", expedition); r.code == exitOK {
		t.Fatalf("no timeline yet, yet exit 0: %+v", r)
	}

	for _, payload := range fixtures(t, "claude")[:2] {
		if r := ink(socket, hookEnv(socket, expedition), "/", payload, "hook", "claude"); r.stdout != hookAnswer {
			t.Fatalf("hook: %+v", r)
		}
	}

	assertTimeline(t, showActivity(t, socket, expedition), expedition, "claude", []string{api.ActivitySessionStart, api.ActivityPrompt})

	r := ink(socket, nil, "/", "", "mission", "show", expedition)
	if r.code != exitOK || !strings.Contains(r.stdout, "state: working") || !strings.Contains(r.stdout, "   2  ") || !strings.Contains(r.stdout, api.ActivityPrompt) {
		t.Fatalf("text: %+v", r)
	}
}

// DQ2 A through the adapter's own path: a payload normalized, masked and
// clipped leaves no part of a secret, whatever the agent and the field, and
// agentink-service's second pass changes no text the adapter did not cut.
func TestHookMasksWholeSecretsOnEveryPath(t *testing.T) {
	t.Parallel()

	big, err := json.Marshal(strings.Repeat("filler line of build output\n", 12000))
	if err != nil {
		t.Fatal(err)
	}

	// Within one clip margin over the budget: masked whole (JSON decoded),
	// then cut.
	near, err := json.Marshal(strings.Repeat("filler line of build output\n", 9400))
	if err != nil {
		t.Fatal(err)
	}

	cases := map[string]struct {
		agent  string
		in     []byte
		secret string
		more   bool // agentink-service's plain pass masks more of this cut text
	}{
		"agy raw result":           {agentAgy, []byte(`{"hookEventName":"PostToolUse","toolCall":{"id":"c1","name":"run_command","args":{"CommandLine":"cat .env"}},"result":"DB_PASSWORD=Xy7\\tq9Lm2Pz"}`), "q9Lm2Pz", false},
		"claude failure error":     {agentClaude, []byte(`{"hook_event_name":"PostToolUseFailure","tool_name":"Bash","tool_input":{"command":"psql"},"error":"password=Ab3\\nZ9qLm2Q"}`), "Z9qLm2Q", false},
		"claude prompt":            {agentClaude, []byte(`{"hook_event_name":"UserPromptSubmit","prompt":"API_KEY=k9\\tZZqq77pp"}`), "ZZqq77pp", false},
		"claude quoted .env":       {agentClaude, []byte(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"cat .env"},"tool_response":{"stdout":"DB_PASSWORD=\"correct horse battery\"\nDB_HOST=localhost\n"}}`), "horse", false},
		"claude clipped output":    {agentClaude, []byte(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"cat .env; make"},"tool_response":{"stdout":"DB_PASSWORD=\"correct horse battery\"\n` + string(big[1:]) + "}}"), "horse", false},
		"claude cut command lines": {agentClaude, []byte(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"make"},"tool_response":{"stdout":"export API_TOKEN=abc12345\nnpm run build\n` + string(near[1:]) + "}}"), "abc12345", true},
	}

	for name, c := range cases {
		rec, _, ok := normalizeHook(c.agent, c.in)
		if !ok {
			t.Fatalf("%s: not normalized", name)
		}

		rec = maskRecord(rec, redact.New())

		for _, f := range []*api.ClippedText{rec.Input, rec.Output, rec.Text} {
			if f != nil {
				checkMaskedField(t, name, f, c.secret, c.more && f == rec.Output)
			}
		}
	}
}

// checkMaskedField: no secret in the adapter's text; agentink-service's pass leaves an
// uncut text alone, and on a cut one (no longer JSON, so the plain rules)
// masks more where more is set, never less.
func checkMaskedField(t *testing.T, name string, f *api.ClippedText, secret string, more bool) {
	t.Helper()

	if strings.Contains(f.Text, secret) {
		t.Errorf("%s: leaks in %q", name, textclip.Head(f.Text, 300))
	}

	again := redact.Patterns(f.Text)
	if !f.Clipped && again != f.Text {
		t.Errorf("%s: agentink-service's pass changed the text", name)
	}

	if more && (again == f.Text || strings.Count(again, redact.Mask) < strings.Count(f.Text, redact.Mask)) {
		t.Errorf("%s: agentink-service's pass on a cut text should mask more, never less: %q", name, textclip.Head(again, 200))
	}
}

func TestNormalizeAgyStopExtractsLastAssistantReply(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	transcript := filepath.Join(dir, "transcript_full.jsonl")
	lines := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","content":"first question"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","content":"old reply"}`,
		`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","content":"second question"}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","thinking":"hmm","tool_calls":[{"name":"read_file"}]}`,
		`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","content":"Chcesz opcję A czy B?"}`,
	}, "\n") + "\n"

	if err := os.WriteFile(transcript, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}

	payload, err := json.Marshal(map[string]any{
		"hookEventName":  "Stop",
		"fullyIdle":      true,
		"transcriptPath": transcript,
	})
	if err != nil {
		t.Fatal(err)
	}

	rec, _, ok := normalizeHook(agentAgy, payload)
	if !ok || rec.Kind != api.ActivityTurnEnd || rec.Text == nil || rec.Text.Text != "Chcesz opcję A czy B?" {
		t.Fatalf("Stop record = (%+v, %v), want last assistant reply", rec, ok)
	}

	// When the latest turn had only a USER_INPUT with no assistant reply yet,
	// Stop must not leak the older turn's reply.
	onlyUser := filepath.Join(dir, "only_user.jsonl")
	if err := os.WriteFile(onlyUser, []byte(
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","content":"old reply"}`+"\n"+
			`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","content":"new question"}`+"\n",
	), 0o600); err != nil {
		t.Fatal(err)
	}

	payload2, _ := json.Marshal(map[string]any{
		"hookEventName":  "Stop",
		"fullyIdle":      true,
		"transcriptPath": onlyUser,
	})

	rec2, _, ok2 := normalizeHook(agentAgy, payload2)
	if !ok2 || rec2.Kind != api.ActivityTurnEnd || rec2.Text != nil {
		t.Fatalf("Stop without reply = (%+v, %v), want nil Text", rec2, ok2)
	}
}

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

	socket, _ := daemon(t)
	missionID := eventlog.NewID(time.Now())
	env := hookEnv(socket, missionID)

	if r := ink(socket, env, "/", preHook, "hook", "agy"); r.code != exitOK || r.stdout != hookAnswer {
		t.Fatalf("pre %s hook: %+v", tool, r)
	}

	if page := showActivity(t, socket, missionID); page.State != "awaiting_permission" {
		t.Fatalf("state after %s PreToolUse = %q, want awaiting_permission", tool, page.State)
	}

	if r := ink(socket, env, "/", postHook, "hook", "agy"); r.code != exitOK || r.stdout != hookAnswer {
		t.Fatalf("post %s hook: %+v", tool, r)
	}

	if page := showActivity(t, socket, missionID); page.State != "working" {
		t.Fatalf("state after %s PostToolUse = %q, want working", tool, page.State)
	}
}

func TestNormalizeClaudePermissionSuggestions(t *testing.T) {
	t.Parallel()

	payload := []byte(`{
		"hook_event_name": "PermissionRequest",
		"tool_name": "Edit",
		"tool_input": {"file_path": "main.go"},
		"permission_suggestions": [
			{"type": "addRules", "behavior": "allow", "destination": "session", "rules": [{"toolName": "Edit", "ruleContent": "main.go"}]}
		]
	}`)

	rec, _, ok := normalizeHook(agentClaude, payload)
	if !ok || rec.Kind != api.ActivityPermissionRequest || rec.Tool != "Edit" {
		t.Fatalf("PermissionRequest = (%+v, %v)", rec, ok)
	}

	if rec.Text == nil || rec.Text.Text != "Always allow: Edit(main.go)" {
		t.Fatalf("permission suggestions text = %+v, want Always allow: Edit(main.go)", rec.Text)
	}
}

func TestHookAgyBypassSandboxCommandEntersAwaitingPermissionAndClears(t *testing.T) {
	t.Parallel()

	preCmd := `{"hookEventName":"PreToolUse","toolCall":{"id":"c1","name":"run_command","args":{"BypassSandbox":true,"CommandLine":"./bin/agentink-cli status --json"}}}`
	postCmd := `{"hookEventName":"PostToolUse","toolCall":{"id":"c1","name":"run_command","args":{}},"result":"Command exited with code 0."}`

	requireAgyToolAwaitsPermissionThenClears(t, "bypass run_command", preCmd, postCmd)
}

func TestHookAutoRegistersAndReattachesExternalClaudeSession(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	env := map[string]string{envSocketKey: socket}

	startPayload := `{"session_id":"claude-ext-99","cwd":"/tmp","hook_event_name":"SessionStart","source":"startup","model":"opus"}`
	requireHookAnswered(t, socket, env, "claude", startPayload, "external SessionStart")

	promptPayload := `{"session_id":"claude-ext-99","cwd":"/tmp","hook_event_name":"UserPromptSubmit","prompt":"hello external"}`
	requireHookAnswered(t, socket, env, "claude", promptPayload, "external UserPromptSubmit")

	// Verify mission was auto-registered and is running.
	missions := listMissionsJSON(t, socket)
	if len(missions) != 1 || missions[0].Status != "running" || missions[0].AgentSessionID != "claude-ext-99" {
		t.Fatalf("missions after external start = %+v", missions)
	}

	missionID := missions[0].MissionID

	// Close Claude via SessionEnd -> mission transitions to finished.
	endPayload := `{"session_id":"claude-ext-99","cwd":"/tmp","hook_event_name":"SessionEnd","reason":"prompt_input_exit"}`
	requireHookAnswered(t, socket, env, "claude", endPayload, "external SessionEnd")

	missions = listMissionsJSON(t, socket)
	if len(missions) != 1 || missions[0].MissionID != missionID || missions[0].Status != "finished" {
		t.Fatalf("missions after SessionEnd = %+v, want finished", missions)
	}

	// Reopen Claude with the same session_id -> returns as registered & running with preserved mission ID and timeline.
	resumePayload := `{"session_id":"claude-ext-99","cwd":"/tmp","hook_event_name":"SessionStart","source":"resume","model":"opus"}`
	requireHookAnswered(t, socket, env, "claude", resumePayload, "external resume SessionStart")

	missions = listMissionsJSON(t, socket)
	if len(missions) != 1 || missions[0].MissionID != missionID || missions[0].Status != "running" {
		t.Fatalf("missions after resume = %+v, want same mission running", missions)
	}

	page := showActivity(t, socket, missionID)
	if len(page.Records) != 4 {
		t.Fatalf("timeline records = %d, want 4 (start, prompt, end, resume start): %+v", len(page.Records), page.Records)
	}
}

// requireHookAnswered pipes one payload to `agentink-cli hook <agent>` and expects the
// `{}` answer and exit 0; what names the step in the failure.
func requireHookAnswered(t *testing.T, socket string, env map[string]string, agent, payload, what string) {
	t.Helper()

	if r := ink(socket, env, "/", payload, "hook", agent); r.code != exitOK || r.stdout != hookAnswer {
		t.Fatalf("%s: %+v", what, r)
	}
}

// listMissionsJSON runs `agentink-cli --json mission ls` and decodes its output.
func listMissionsJSON(t *testing.T, socket string) []api.MissionView {
	t.Helper()

	listRes := ink(socket, nil, "/", "", "--json", "mission", "ls")
	if listRes.code != exitOK {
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
	if r.code != exitOK {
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

	socket, _ := daemon(t)
	projDir := t.TempDir()

	if r := ink(socket, nil, projDir, "", "project", "add", projDir, "--slug", "pihub", "--json"); r.code != exitOK {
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
		if r.code != exitOK || r.stdout != hookAnswer {
			t.Fatalf("event %d: %+v", i, r)
		}
	}

	listRes := ink(socket, nil, projDir, "", "--json", "mission", "ls", "--project", "pihub")
	if listRes.code != exitOK {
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
		if page.Records[i].Kind != want || page.Records[i].Agent != agentPi {
			t.Fatalf("record[%d] = (%s, %s), want (%s, %s)", i, page.Records[i].Agent, page.Records[i].Kind, agentPi, want)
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

	socket, _ := daemon(t)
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

	requireAgySubagentNormalization(t)
}

// requireAgySubagentNormalization checks that an agy subagent conversation
// keeps the root session ID and emits subagent_start/stop.
func requireAgySubagentNormalization(t *testing.T) {
	t.Helper()

	recStart, metaStart, ok := normalizeHook(agentAgy, []byte(`{"conversationId":"sub-conv-42","rootConversationId":"root-conv-1","hookEventName":"SessionStart","cwd":"/tmp"}`))
	if !ok || recStart.Kind != api.ActivitySubagentStart || recStart.SubagentID != "sub-conv-42" || metaStart.SessionID != "root-conv-1" {
		t.Fatalf("agy subagent start = (%+v, %+v, %v)", recStart, metaStart, ok)
	}

	recStop, metaStop, ok := normalizeHook(agentAgy, []byte(`{"conversationId":"sub-conv-42","rootConversationId":"root-conv-1","hookEventName":"Stop","fullyIdle":true,"cwd":"/tmp"}`))
	if !ok || recStop.Kind != api.ActivitySubagentStop || recStop.SubagentID != "sub-conv-42" || metaStop.SessionID != "root-conv-1" {
		t.Fatalf("agy subagent stop = (%+v, %+v, %v)", recStop, metaStop, ok)
	}
}

func TestHookDisable_PreventsMissionRegistration(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	env := map[string]string{
		envSocketKey:            socket,
		"AGENTINK_HOOK_DISABLE": "1",
	}

	payload := `{"session_id":"steward-child-1","cwd":"/tmp","hook_event_name":"SessionStart","source":"startup","model":"haiku"}`

	r := ink(socket, env, "/", payload, "hook", "claude")
	if r.code != exitOK || r.stdout != hookAnswer {
		t.Fatalf("hook with AGENTINK_HOOK_DISABLE=1: %+v", r)
	}

	missions := listMissionsJSON(t, socket)
	if len(missions) != 0 {
		t.Fatalf("AGENTINK_HOOK_DISABLE=1 registered %d phantom missions: %+v", len(missions), missions)
	}
}
