package hook

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/redact"
	"github.com/mkubasz/agentink/internal/platform/textclip"
)

const (
	envSocketKey = "AGENTINK_SOCKET"
	hookAnswer   = "{}\n"
)

// hungSocket accepts connections and never answers; it counts them.
func hungSocket(t *testing.T) (string, *atomic.Int32) {
	t.Helper()

	p := filepath.Join(t.TempDir(), "hung.sock")

	var lc net.ListenConfig

	ln, err := lc.Listen(t.Context(), "unix", p)
	if err != nil {
		t.Fatal(err)
	}

	var conns atomic.Int32

	held := make(chan net.Conn, 64)

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}

			conns.Add(1)

			held <- c
		}
	}()

	t.Cleanup(func() {
		_ = ln.Close()

		close(held)

		for c := range held {
			_ = c.Close()
		}
	})

	return p, &conns
}

func hookOnce(t *testing.T, env map[string]string, stdin io.Reader) (int, string) {
	t.Helper()

	var out bytes.Buffer

	code := RunAdapter([]string{agentClaude}, "", stdin, &out, func(k string) string { return env[k] })

	return code, out.String()
}

// G6: agentinkd down costs the agent nothing.
func TestHookInkdDownExitsZero(t *testing.T) {
	t.Parallel()

	env := map[string]string{envMissionID: eventlog.NewID(time.Now()), envSocketKey: filepath.Join(t.TempDir(), "gone.sock")}

	code, out := hookOnce(t, env, strings.NewReader(`{"hook_event_name":"Stop","last_assistant_message":"x"}`))
	if code != clikit.ExitOK || out != hookAnswer {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

// G7 (D0a): a session the hub did not launch sends nothing.
func TestHookWithoutMissionEnvSendsNothing(t *testing.T) {
	t.Parallel()

	sock, conns := hungSocket(t)

	code, out := hookOnce(t, map[string]string{envSocketKey: sock}, strings.NewReader(`{"hook_event_name":"UserPromptSubmit","prompt":"hi"}`))
	if code != clikit.ExitOK || out != hookAnswer {
		t.Fatalf("code=%d out=%q", code, out)
	}

	time.Sleep(50 * time.Millisecond)

	if n := conns.Load(); n != 0 {
		t.Fatalf("connected %d times without a mission", n)
	}
}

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
		more   bool // agentinkd's plain pass masks more of this cut text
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

func checkMaskedField(t *testing.T, name string, f *api.ClippedText, secret string, more bool) {
	t.Helper()

	if strings.Contains(f.Text, secret) {
		t.Errorf("%s: leaks in %q", name, textclip.Head(f.Text, 300))
	}

	again := redact.Patterns(f.Text)
	if !f.Clipped && again != f.Text {
		t.Errorf("%s: agentinkd's pass changed the text", name)
	}

	if more && (again == f.Text || strings.Count(again, redact.Mask) < strings.Count(f.Text, redact.Mask)) {
		t.Errorf("%s: agentinkd's pass on a cut text should mask more, never less: %q", name, textclip.Head(again, 200))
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

func TestNormalizeAgySubagentKeepsRootSession(t *testing.T) {
	t.Parallel()

	recStart, metaStart, ok := normalizeHook(agentAgy, []byte(`{"conversationId":"sub-conv-42","rootConversationId":"root-conv-1","hookEventName":"SessionStart","cwd":"/tmp"}`))
	if !ok || recStart.Kind != api.ActivitySubagentStart || recStart.SubagentID != "sub-conv-42" || metaStart.SessionID != "root-conv-1" {
		t.Fatalf("agy subagent start = (%+v, %+v, %v)", recStart, metaStart, ok)
	}

	recStop, metaStop, ok := normalizeHook(agentAgy, []byte(`{"conversationId":"sub-conv-42","rootConversationId":"root-conv-1","hookEventName":"Stop","fullyIdle":true,"cwd":"/tmp"}`))
	if !ok || recStop.Kind != api.ActivitySubagentStop || recStop.SubagentID != "sub-conv-42" || metaStop.SessionID != "root-conv-1" {
		t.Fatalf("agy subagent stop = (%+v, %+v, %v)", recStop, metaStop, ok)
	}
}

func TestHookStateRoot_PreservesOldLayoutAndUsesInstanceAfterMigration(t *testing.T) {
	t.Parallel()

	// Fresh directory -> instance dir.
	fresh := t.TempDir()
	if got, want := hookStateRoot(fresh), filepath.Join(fresh, "instance"); got != want {
		t.Fatalf("fresh hookStateRoot = %q, want %q", got, want)
	}

	// Unmigrated old layout (projects/ or hooks/ present, no instance/layout.json) -> dataDir root.
	old := t.TempDir()
	if err := os.MkdirAll(filepath.Join(old, "projects", "hub"), 0o700); err != nil {
		t.Fatal(err)
	}

	if got := hookStateRoot(old); got != old {
		t.Fatalf("unmigrated hookStateRoot = %q, want %q", got, old)
	}

	// Once instance/layout.json exists -> instance dir.
	instDir := filepath.Join(old, "instance")
	if err := os.MkdirAll(instDir, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(instDir, "layout.json"), []byte(`{"version":2}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if got := hookStateRoot(old); got != instDir {
		t.Fatalf("migrated hookStateRoot = %q, want %q", got, instDir)
	}
}
