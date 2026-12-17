package main

import (
	"encoding/json"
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
		"AGENTINK_PROJECT": "agentink",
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
// `ink hook claude`, become the mission's timeline in order, with the tool's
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

// G5b (D0b/D4): `ink mission show` reads the timeline of an id the missions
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
// inkd's second pass changes no text the adapter did not cut.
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
		more   bool // inkd's plain pass masks more of this cut text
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

// checkMaskedField: no secret in the adapter's text; inkd's pass leaves an
// uncut text alone, and on a cut one (no longer JSON, so the plain rules)
// masks more where more is set, never less.
func checkMaskedField(t *testing.T, name string, f *api.ClippedText, secret string, more bool) {
	t.Helper()

	if strings.Contains(f.Text, secret) {
		t.Errorf("%s: leaks in %q", name, textclip.Head(f.Text, 300))
	}

	again := redact.Patterns(f.Text)
	if !f.Clipped && again != f.Text {
		t.Errorf("%s: inkd's pass changed the text", name)
	}

	if more && (again == f.Text || strings.Count(again, redact.Mask) < strings.Count(f.Text, redact.Mask)) {
		t.Errorf("%s: inkd's pass on a cut text should mask more, never less: %q", name, textclip.Head(again, 200))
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

	socket, _ := daemon(t)
	missionID := eventlog.NewID(time.Now())
	env := hookEnv(socket, missionID)

	preAsk := `{"hookEventName":"PreToolUse","toolCall":{"id":"q1","name":"ask_question","args":{"questions":[{"question":"Scope?"}]}}}`
	if r := ink(socket, env, "/", preAsk, "hook", "agy"); r.code != exitOK || r.stdout != hookAnswer {
		t.Fatalf("pre ask_question hook: %+v", r)
	}

	if page := showActivity(t, socket, missionID); page.State != "awaiting_permission" {
		t.Fatalf("state after ask_question PreToolUse = %q, want awaiting_permission", page.State)
	}

	postAsk := `{"hookEventName":"PostToolUse","toolCall":{"id":"q1","name":"ask_question","args":{}},"result":"A1: global"}`
	if r := ink(socket, env, "/", postAsk, "hook", "agy"); r.code != exitOK || r.stdout != hookAnswer {
		t.Fatalf("post ask_question hook: %+v", r)
	}

	if page := showActivity(t, socket, missionID); page.State != "working" {
		t.Fatalf("state after ask_question PostToolUse = %q, want working", page.State)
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

	socket, _ := daemon(t)
	missionID := eventlog.NewID(time.Now())
	env := hookEnv(socket, missionID)

	preCmd := `{"hookEventName":"PreToolUse","toolCall":{"id":"c1","name":"run_command","args":{"BypassSandbox":true,"CommandLine":"./bin/ink status --json"}}}`
	if r := ink(socket, env, "/", preCmd, "hook", "agy"); r.code != exitOK || r.stdout != hookAnswer {
		t.Fatalf("pre bypass run_command hook: %+v", r)
	}

	if page := showActivity(t, socket, missionID); page.State != "awaiting_permission" {
		t.Fatalf("state after bypass run_command PreToolUse = %q, want awaiting_permission", page.State)
	}

	postCmd := `{"hookEventName":"PostToolUse","toolCall":{"id":"c1","name":"run_command","args":{}},"result":"Command exited with code 0."}`
	if r := ink(socket, env, "/", postCmd, "hook", "agy"); r.code != exitOK || r.stdout != hookAnswer {
		t.Fatalf("post bypass run_command hook: %+v", r)
	}

	if page := showActivity(t, socket, missionID); page.State != "working" {
		t.Fatalf("state after bypass run_command PostToolUse = %q, want working", page.State)
	}
}

func TestHookAutoRegistersAndReattachesExternalClaudeSession(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	env := map[string]string{envSocketKey: socket}

	startPayload := `{"session_id":"claude-ext-99","cwd":"/tmp","hook_event_name":"SessionStart","source":"startup","model":"opus"}`
	if r := ink(socket, env, "/", startPayload, "hook", "claude"); r.code != exitOK || r.stdout != hookAnswer {
		t.Fatalf("external SessionStart: %+v", r)
	}

	promptPayload := `{"session_id":"claude-ext-99","cwd":"/tmp","hook_event_name":"UserPromptSubmit","prompt":"hello external"}`
	if r := ink(socket, env, "/", promptPayload, "hook", "claude"); r.code != exitOK || r.stdout != hookAnswer {
		t.Fatalf("external UserPromptSubmit: %+v", r)
	}

	// Verify mission was auto-registered and is running.
	listRes := ink(socket, nil, "/", "", "--json", "mission", "ls")
	if listRes.code != exitOK {
		t.Fatalf("mission ls: %+v", listRes)
	}

	var missions []api.MissionView
	if err := json.Unmarshal([]byte(listRes.stdout), &missions); err != nil {
		t.Fatalf("decode missions: %v (%s)", err, listRes.stdout)
	}

	if len(missions) != 1 || missions[0].Status != "running" || missions[0].AgentSessionID != "claude-ext-99" {
		t.Fatalf("missions after external start = %+v", missions)
	}

	missionID := missions[0].MissionID

	// Close Claude via SessionEnd -> mission transitions to finished.
	endPayload := `{"session_id":"claude-ext-99","cwd":"/tmp","hook_event_name":"SessionEnd","reason":"prompt_input_exit"}`
	if r := ink(socket, env, "/", endPayload, "hook", "claude"); r.code != exitOK || r.stdout != hookAnswer {
		t.Fatalf("external SessionEnd: %+v", r)
	}

	listRes2 := ink(socket, nil, "/", "", "--json", "mission", "ls")
	if err := json.Unmarshal([]byte(listRes2.stdout), &missions); err != nil {
		t.Fatal(err)
	}

	if len(missions) != 1 || missions[0].MissionID != missionID || missions[0].Status != "finished" {
		t.Fatalf("missions after SessionEnd = %+v, want finished", missions)
	}

	// Reopen Claude with the same session_id -> returns as registered & running with preserved mission ID and timeline.
	resumePayload := `{"session_id":"claude-ext-99","cwd":"/tmp","hook_event_name":"SessionStart","source":"resume","model":"opus"}`
	if r := ink(socket, env, "/", resumePayload, "hook", "claude"); r.code != exitOK || r.stdout != hookAnswer {
		t.Fatalf("external resume SessionStart: %+v", r)
	}

	listRes3 := ink(socket, nil, "/", "", "--json", "mission", "ls")
	if err := json.Unmarshal([]byte(listRes3.stdout), &missions); err != nil {
		t.Fatal(err)
	}

	if len(missions) != 1 || missions[0].MissionID != missionID || missions[0].Status != "running" {
		t.Fatalf("missions after resume = %+v, want same mission running", missions)
	}

	page := showActivity(t, socket, missionID)
	if len(page.Records) != 4 {
		t.Fatalf("timeline records = %d, want 4 (start, prompt, end, resume start): %+v", len(page.Records), page.Records)
	}
}

func TestHookInstallCLI(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	proj := t.TempDir()
	socket := filepath.Join(t.TempDir(), "none.sock")

	r := ink(socket, map[string]string{"HOME": home, "AGENTINK_BIN": "/opt/bin/ink"}, proj, "", "--json", "hook", "install", "--claude", "--agy", "--dir", proj)
	if r.code != exitOK {
		t.Fatalf("hook install failed: %+v", r)
	}

	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); err != nil {
		t.Fatalf("missing ~/.claude/settings.json: %v", err)
	}

	if _, err := os.Stat(filepath.Join(proj, ".agents", "hooks.json")); err != nil {
		t.Fatalf("missing .agents/hooks.json: %v", err)
	}
}
