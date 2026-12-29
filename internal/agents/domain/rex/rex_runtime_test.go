package rex_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	testKeyRexSession = "rex_session"
	testRexSessionS1  = "session:s1"
	testRexBlockB1    = "block:b1"
	testProjectInk    = "ink"
)

type rexCall struct {
	args  []string
	stdin map[string]any
}

type stubRexState struct {
	t              *testing.T
	calls          []rexCall
	sessionCreated bool
}

func (s *stubRexState) run(_ context.Context, stdin []byte, args ...string) ([]byte, error) {
	if !slices.Contains(args, "--autostart=false") {
		s.t.Errorf("rex call missing --autostart=false: %v", args)
	}

	var body map[string]any
	if len(stdin) > 0 {
		_ = json.Unmarshal(stdin, &body)
	}

	s.calls = append(s.calls, rexCall{args: append([]string(nil), args...), stdin: body})

	return s.dispatch(extractRexMethod(args), args, body)
}

func extractRexMethod(args []string) string {
	for i, a := range args {
		if a == "call" && i+1 < len(args) {
			if args[i+1] == "--session" && i+3 < len(args) {
				return args[i+3]
			}

			return args[i+1]
		}
	}

	return ""
}

func (s *stubRexState) dispatch(method string, args []string, body map[string]any) ([]byte, error) {
	switch method {
	case "session.list":
		if !s.sessionCreated {
			return []byte(`{"sessions":[]}`), nil
		}

		return []byte(`{"sessions":[{"session_id":"session:s1","label":"agentink-demo"}]}`), nil
	case "session.create":
		s.sessionCreated = true

		return []byte(`{"session_id":"session:s1","initial_windows":[{"window_id":"window:w1","block_ids":["block:b1"],"revision":1}]}`), nil
	case "session.new_window":
		return []byte(`{"window_id":"window:w2","block_ids":["block:b2"],"revision":2}`), nil
	case "block.method":
		if got, _ := body["method"].(string); got != testRexMethodProcess {
			return nil, errors.New(`rex --autostart=false: exit status 3 (Error: stream response "control-3" failed: method not found: "` + got + `" (status=404 code=method_not_found))`)
		}

		return []byte(`{"last_exit":{"exit_code":0},"foreground":null}`), nil
	case "session.focus_block":
		return []byte(`{"revision":3}`), nil
	case "client.list":
		return []byte(`{"clients":[{"client_id":"client:app1","connection_state":"connected"}]}`), nil
	case "client.perform":
		return nil, errors.New("refused: remote control off")
	case "block.close":
		return []byte(`{"block_id":"block:b1","revision":4}`), nil
	case "block.event":
		return []byte(`{}`), nil
	default:
		if slices.Contains(args, "send-key") {
			return nil, nil
		}

		return nil, errors.New("unexpected call: " + strings.Join(args, " "))
	}
}

func TestRexRuntime_LaunchInspectFocusStopAndMissingCwd(t *testing.T) {
	t.Parallel()

	stub := &stubRexState{t: t}
	rt := rex.NewRexRuntime(rex.RuntimeOptions{Runner: stub.run})
	repo := t.TempDir()

	// Missing cwd refused before calling rex.
	if _, err := rt.Launch(context.Background(), runtime.LaunchRequest{
		MissionID: "M0", Project: testProjectDemo, Cwd: repo + "/does-not-exist", Command: []string{testProfileAgy},
	}); !errors.Is(err, runtime.ErrInvalidCwd) {
		t.Fatalf("missing cwd err = %v, want ErrInvalidCwd", err)
	}

	// First launch creates session with initial window.
	h1, err := rt.Launch(context.Background(), runtime.LaunchRequest{
		MissionID: "M1", Project: testProjectDemo, Cwd: repo, IdempotencyKey: "k1",
		Command: []string{testProfileAgy, "--prompt-interactive=hello"}, Title: "Mission 1",
	})
	if err != nil {
		t.Fatalf("Launch 1: %v", err)
	}

	if h1.RuntimeKind != rex.RuntimeKindRex || h1.Data[testKeyRexSession] != testRexSessionS1 || h1.Data[testKeyRexBlock] != testRexBlockB1 {
		t.Fatalf("Launch 1 handle = %+v", h1)
	}

	// Second launch reuses session via session.new_window with native idempotency_key.
	h2, err := rt.Launch(context.Background(), runtime.LaunchRequest{
		MissionID: "M2", Project: testProjectDemo, Cwd: repo, IdempotencyKey: "k2",
		Command: []string{testProfileAgy, "--prompt-interactive=second"}, Title: "Mission 2",
	})
	if err != nil || h2.Data[testKeyRexBlock] != "block:b2" {
		t.Fatalf("Launch 2 = (%+v, %v)", h2, err)
	}

	assertRexInspectFocusStop(t, rt, h1, stub)
}

func assertRexInspectFocusStop(t *testing.T, rt *rex.Runtime, h1 runtime.LaunchHandle, stub *stubRexState) {
	t.Helper()

	assertRexInspectWithServer(t, rt, stub)

	// Focus succeeds gracefully with hint when Rex.app Remote Control refuses.
	foc, err := rt.Focus(context.Background(), h1)
	if err != nil || !foc.Focused || foc.AppSwitched || foc.Hint == "" {
		t.Fatalf("Focus = (%+v, %v)", foc, err)
	}

	// Stop sends ctrl+c + block.close (never session.kill).
	if err := rt.Stop(context.Background(), h1); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	for _, c := range stub.calls {
		joined := strings.Join(c.args, " ")
		if strings.Contains(joined, "session.kill") || strings.Contains(joined, "kill") {
			t.Fatalf("Stop must never kill session: %s", joined)
		}
	}
}

func assertRexInspectWithServer(t *testing.T, rt *rex.Runtime, stub *stubRexState) {
	t.Helper()

	// Inspect honors persisted handle.Data["rex_server"] when different from daemon default.
	hServer := runtime.LaunchHandle{
		RuntimeKind: rex.RuntimeKindRex,
		Data:        map[string]string{testKeyRexSession: testRexSessionS1, testKeyRexBlock: testRexBlockB1, "rex_server": "custom-srv"},
	}

	insp, err := rt.Inspect(context.Background(), hServer)
	if err != nil || insp.State != runtime.InspectExited || insp.ExitCode == nil || *insp.ExitCode != 0 {
		t.Fatalf("Inspect = (%+v, %v)", insp, err)
	}

	lastCall := stub.calls[len(stub.calls)-1]
	if !slices.Contains(lastCall.args, "--server") || !slices.Contains(lastCall.args, "custom-srv") {
		t.Fatalf("Inspect did not pass persisted rex_server: %v", lastCall.args)
	}

	if got, _ := lastCall.stdin["method"].(string); got != testRexMethodProcess {
		t.Fatalf("Inspect block.method payload method = %q, want %q", got, testRexMethodProcess)
	}
}

func TestRexRuntime_InspectErrorClassification(t *testing.T) {
	t.Parallel()

	handle := runtime.LaunchHandle{
		RuntimeKind: rex.RuntimeKindRex,
		Data:        map[string]string{testKeyRexSession: testRexSessionS1, testKeyRexBlock: testRexBlockB1},
	}

	cases := []struct {
		name           string
		runnerErr      string
		wantMissing    bool
		wantUnavailErr bool
	}{
		{
			name:        "method_not_found is error not missing",
			runnerErr:   `rex --autostart=false: exit status 3 (Error: stream response "control-3" failed: method not found: "com.superlogical.terminal.process" (status=404 code=method_not_found))`,
			wantMissing: false,
		},
		{
			name:        "block not found is InspectMissing",
			runnerErr:   `rex --autostart=false: exit status 3 (Error: stream response "control-3" failed: block not found: block:b1 (status=404 code=not_found))`,
			wantMissing: true,
		},
		{
			name:        "session_not_found is InspectMissing",
			runnerErr:   `rex --autostart=false: exit status 3 (Error: stream response "control-1" failed: session session:s1 not found (status=404 code=session_not_found))`,
			wantMissing: true,
		},
		{
			name:        "session target not found is InspectMissing",
			runnerErr:   `rex --autostart=false: exit status 3 (Error: session target "session:s1" not found)`,
			wantMissing: true,
		},
		{
			name:        "legacy error not_found is InspectMissing",
			runnerErr:   `rex --autostart=false: exit status 1 (error: not_found)`,
			wantMissing: true,
		},
		{
			name:           "executable file not found is ErrRuntimeUnavailable",
			runnerErr:      `rex --autostart=false: exec: "rex": executable file not found in $PATH`,
			wantMissing:    false,
			wantUnavailErr: true,
		},
		{
			name:        "internal server error is error not missing",
			runnerErr:   `rex --autostart=false: exit status 1 (status=500 code=internal)`,
			wantMissing: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rt := rex.NewRexRuntime(rex.RuntimeOptions{
				Runner: func(context.Context, []byte, ...string) ([]byte, error) {
					return nil, errors.New(tc.runnerErr)
				},
			})

			res, err := rt.Inspect(context.Background(), handle)
			if tc.wantMissing {
				if err != nil || res.State != runtime.InspectMissing {
					t.Fatalf("Inspect = (%+v, %v), want InspectMissing with nil err", res, err)
				}

				return
			}

			if err == nil {
				t.Fatalf("Inspect = (%+v, nil), want non-nil error", res)
			}

			if tc.wantUnavailErr && !errors.Is(err, runtime.ErrRuntimeUnavailable) {
				t.Fatalf("Inspect err = %v, want ErrRuntimeUnavailable", err)
			}
		})
	}
}

func TestRexRuntime_StopErrorClassification(t *testing.T) {
	t.Parallel()

	handle := runtime.LaunchHandle{
		RuntimeKind: rex.RuntimeKindRex,
		Data:        map[string]string{testKeyRexSession: testRexSessionS1, testKeyRexBlock: testRexBlockB1},
	}

	cases := []struct {
		name      string
		closeErr  string
		wantError bool
	}{
		{
			name:      "block not found tolerated as already closed",
			closeErr:  `rex --autostart=false: exit status 3 (Error: stream response "control-3" failed: block not found: block:b1 (status=404 code=not_found))`,
			wantError: false,
		},
		{
			name:      "session target not found tolerated as already closed",
			closeErr:  `rex --autostart=false: exit status 3 (Error: session target "session:s1" not found)`,
			wantError: false,
		},
		{
			name:      "method_not_found surfaced as error",
			closeErr:  `rex --autostart=false: exit status 3 (Error: stream response "control-3" failed: method not found (status=404 code=method_not_found))`,
			wantError: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rt := rex.NewRexRuntime(rex.RuntimeOptions{
				Runner: func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
					if slices.Contains(args, "send-key") {
						return nil, nil
					}

					return nil, errors.New(tc.closeErr)
				},
			})

			err := rt.Stop(context.Background(), handle)
			if tc.wantError && err == nil {
				t.Fatalf("Stop = nil, want non-nil error")
			}

			if !tc.wantError && err != nil {
				t.Fatalf("Stop = %v, want nil", err)
			}
		})
	}
}

func TestRexRuntime_SendInputPasteAndEnter(t *testing.T) {
	t.Parallel()

	stub := &stubRexState{t: t}
	rt := rex.NewRexRuntime(rex.RuntimeOptions{Runner: stub.run})
	handle := runtime.LaunchHandle{
		RuntimeKind: rex.RuntimeKindRex,
		Data:        map[string]string{testKeyRexSession: testRexSessionS1, testKeyRexBlock: testRexBlockB1},
	}

	if err := rt.SendInput(context.Background(), handle, "   \n\t "); !errors.Is(err, runtime.ErrEmptyPrompt) {
		t.Fatalf("empty input err = %v, want ErrEmptyPrompt", err)
	}

	if err := rt.SendInput(context.Background(), handle, strings.Repeat("x", profiles.MaxPromptBytes+1)); !errors.Is(err, runtime.ErrPromptTooLarge) {
		t.Fatalf("oversized input err = %v, want ErrPromptTooLarge", err)
	}

	if err := rt.SendInput(context.Background(), handle, "hello\r\nsecond line"); err != nil {
		t.Fatalf("SendInput: %v", err)
	}

	if len(stub.calls) != 2 {
		t.Fatalf("got %d rex calls, want 2: %+v", len(stub.calls), stub.calls)
	}

	if got := extractRexMethod(stub.calls[0].args); got != "block.event" {
		t.Fatalf("first call method = %q, want block.event", got)
	}

	ev, _ := stub.calls[0].stdin["event"].(map[string]any)
	payload, _ := ev["payload"].(map[string]any)

	if ev["type"] != "paste" || payload["text"] != "hello\nsecond line" {
		t.Fatalf("paste payload = %+v, want normalized multiline paste", stub.calls[0].stdin)
	}

	if !slices.Contains(stub.calls[1].args, "send-key") || !slices.Contains(stub.calls[1].args, "enter") {
		t.Fatalf("second call args = %v, want send-key enter", stub.calls[1].args)
	}

	// Closed block maps to ErrMissionNotActive.
	missingRT := rex.NewRexRuntime(rex.RuntimeOptions{
		Runner: func(context.Context, []byte, ...string) ([]byte, error) {
			return nil, errors.New(`rex: exit status 3 (Error: block not found: block:b1 (status=404 code=not_found))`)
		},
	})
	if err := missingRT.SendInput(context.Background(), handle, "ping"); !errors.Is(err, runtime.ErrMissionNotActive) {
		t.Fatalf("closed block err = %v, want ErrMissionNotActive", err)
	}
}

func TestRexRuntime_LaunchResolvesBinaryAndPATH(t *testing.T) {
	binDir := t.TempDir()

	fakeBin := filepath.Join(binDir, "my-test-agent")
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil { //nolint:gosec // the fake agent binary must be executable
		t.Fatal(err)
	}

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	stub := &stubRexState{t: t}
	rt := rex.NewRexRuntime(rex.RuntimeOptions{Runner: stub.run})
	repo := t.TempDir()

	if _, err := rt.Launch(context.Background(), runtime.LaunchRequest{
		MissionID: "M-PATH", Project: testProjectDemo, Cwd: repo, IdempotencyKey: "k-path",
		Command: []string{"my-test-agent", testFlagModel, testModelOpus}, Title: "Path Test",
	}); err != nil {
		t.Fatalf("Launch: %v", err)
	}

	var createCall rexCall

	for _, c := range stub.calls {
		if extractRexMethod(c.args) == "session.create" {
			createCall = c
			break
		}
	}

	iws, _ := createCall.stdin["initial_windows"].([]any)
	iw, _ := iws[0].(map[string]any)
	layout, _ := iw["layout"].(map[string]any)
	block, _ := layout["block"].(map[string]any)
	opts, _ := block["options"].(map[string]any)
	cmd, _ := opts["command"].([]any)
	env, _ := opts["env"].(map[string]any)

	if len(cmd) == 0 || cmd[0] != fakeBin {
		t.Fatalf("resolved command[0] = %v, want %q", cmd, fakeBin)
	}

	pathVal, _ := env["PATH"].(string)
	if !strings.Contains(pathVal, binDir) || !strings.Contains(pathVal, "/opt/homebrew/bin") {
		t.Fatalf("env.PATH = %q, want %q and /opt/homebrew/bin", pathVal, binDir)
	}
}

func TestRexRuntime_SendKeyValidatesAllowlistAndSendsRawKeyOnly(t *testing.T) {
	t.Parallel()

	stub := &stubRexState{t: t}
	rt := rex.NewRexRuntime(rex.RuntimeOptions{Runner: stub.run})
	handle := runtime.LaunchHandle{
		RuntimeKind: rex.RuntimeKindRex,
		Data:        map[string]string{testKeyRexSession: testRexSessionS1, testKeyRexBlock: testRexBlockB1},
	}

	if err := rt.SendKey(context.Background(), handle, "   "); !errors.Is(err, runtime.ErrEmptyPrompt) {
		t.Fatalf("empty key err = %v, want ErrEmptyPrompt", err)
	}

	for _, bad := range []string{"ctrl+c", "--flag", "12", "rm"} {
		if err := rt.SendKey(context.Background(), handle, bad); !errors.Is(err, runtime.ErrForbiddenFlag) {
			t.Fatalf("bad key %q err = %v, want ErrForbiddenFlag", bad, err)
		}
	}

	if err := rt.SendKey(context.Background(), handle, "2"); err != nil {
		t.Fatalf("SendKey 2: %v", err)
	}

	if err := rt.SendKey(context.Background(), handle, "ESC"); err != nil {
		t.Fatalf("SendKey ESC: %v", err)
	}

	if len(stub.calls) != 2 {
		t.Fatalf("got %d rex calls, want 2 (no paste, no extra enter): %+v", len(stub.calls), stub.calls)
	}

	if !slices.Contains(stub.calls[0].args, "send-key") || !slices.Contains(stub.calls[0].args, "2") || slices.Contains(stub.calls[0].args, "enter") {
		t.Fatalf("first send-key args = %v, want raw send-key 2 without enter", stub.calls[0].args)
	}

	if !slices.Contains(stub.calls[1].args, "send-key") || !slices.Contains(stub.calls[1].args, "escape") {
		t.Fatalf("second send-key args = %v, want raw send-key escape", stub.calls[1].args)
	}
}

func TestRexRuntime_SendKey(t *testing.T) {
	t.Parallel()

	stub := &stubRexState{t: t}
	rt := rex.NewRexRuntime(rex.RuntimeOptions{Runner: stub.run})
	handle := runtime.LaunchHandle{
		RuntimeKind: rex.RuntimeKindRex,
		Data:        map[string]string{testKeyRexSession: testRexSessionS1, testKeyRexBlock: testRexBlockB1},
	}

	// Reject every terminal interrupt/EOF/suspend/quit chord including multi-modifier
	// and duplicate-modifier permutations.
	for _, sig := range []string{
		"ctrl+c", "ctrl+d", "ctrl+z", `ctrl+\`,
		"ctrl+shift+c", "ctrl+ctrl+c", "shift+ctrl+z",
		"ctrl+shift+d", `ctrl+shift+\`, "ctrl+alt+c",
		"ctrl+ctrl+k",
	} {
		if err := rt.SendKey(context.Background(), handle, sig); !errors.Is(err, runtime.ErrForbiddenFlag) {
			t.Fatalf("signal/forbidden chord %q err = %v, want ErrForbiddenFlag", sig, err)
		}
	}

	for i, chord := range []string{"ctrl+k", "alt+j", "shift+tab"} {
		if err := rt.SendKey(context.Background(), handle, chord); err != nil {
			t.Fatalf("SendKey %s: %v", chord, err)
		}

		if !slices.Contains(stub.calls[i].args, "send-key") || !slices.Contains(stub.calls[i].args, chord) {
			t.Fatalf("call %d args = %v, want send-key %s", i, stub.calls[i].args, chord)
		}
	}
}

func TestRexRuntime_InspectDetectsForegroundShellAndProcessTree(t *testing.T) {
	t.Parallel()

	handle := runtime.LaunchHandle{
		RuntimeKind: rex.RuntimeKindRex,
		Data:        map[string]string{testKeyRexSession: testRexSessionS1, testKeyRexBlock: testRexBlockB1},
	}

	rt := rex.NewRexRuntime(rex.RuntimeOptions{
		Runner: func(context.Context, []byte, ...string) ([]byte, error) {
			return []byte(`{"pid":4200,"last_exit":null,"foreground":{"pid":4201,"name":"-zsh","command":"/bin/zsh -i"}}`), nil
		},
		ProcessInspector: func(_ context.Context, rootPID int) ([]api.MissionShellView, []api.MissionSubagentView, bool) {
			if rootPID != 4200 {
				t.Errorf("rootPID = %d, want 4200", rootPID)
			}

			return []api.MissionShellView{
				{ID: "pid:4201", Name: testShellZsh, Command: "/bin/zsh -i", PID: 4201, Source: testSourceProcess},
				{ID: "pid:4202", Name: testShellBash, Command: "/bin/bash -c npm run dev", PID: 4202, Source: testSourceProcess},
			}, []api.MissionSubagentView{
				{ID: "pid:4203", AgentType: activity.AgentClaude, Source: testSourceProcess},
			}, true
		},
	})

	res, err := rt.Inspect(context.Background(), handle)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}

	if res.State != runtime.InspectRunning || res.RootPID != 4200 || res.Foreground != "-zsh" {
		t.Fatalf("Inspect metadata = %+v", res)
	}

	// PID 4201 from foreground must be deduplicated with PID 4201 from ProcessInspector -> 2 shells total.
	if len(res.Shells) != 2 {
		t.Fatalf("Shells = %d (%+v), want 2", len(res.Shells), res.Shells)
	}

	if len(res.Subagents) != 1 || res.Subagents[0].AgentType != activity.AgentClaude {
		t.Fatalf("Subagents = %+v, want 1 claude process", res.Subagents)
	}
}

func TestRexRuntime_InspectSetsProcessInspectedFlag(t *testing.T) {
	t.Parallel()

	handle := runtime.LaunchHandle{
		RuntimeKind: rex.RuntimeKindRex,
		Data:        map[string]string{testKeyRexSession: testRexSessionS1, testKeyRexBlock: testRexBlockB1},
	}

	// Successful OS process inspection sets ProcessInspected=true and non-zero At.
	rtOK := rex.NewRexRuntime(rex.RuntimeOptions{
		Runner: func(context.Context, []byte, ...string) ([]byte, error) {
			return []byte(`{"pid":4200,"last_exit":null}`), nil
		},
		ProcessInspector: func(context.Context, int) ([]api.MissionShellView, []api.MissionSubagentView, bool) {
			return nil, nil, true
		},
	})

	resOK, err := rtOK.Inspect(context.Background(), handle)
	if err != nil || !resOK.ProcessInspected || resOK.At.IsZero() || resOK.RootPID != 4200 {
		t.Fatalf("ok inspect = (%+v, %v), want ProcessInspected=true RootPID=4200 At!=0", resOK, err)
	}

	// Failed/timed-out OS process inspection sets ProcessInspected=false.
	rtFail := rex.NewRexRuntime(rex.RuntimeOptions{
		Runner: func(context.Context, []byte, ...string) ([]byte, error) {
			return []byte(`{"pid":4200,"last_exit":null}`), nil
		},
		ProcessInspector: func(context.Context, int) ([]api.MissionShellView, []api.MissionSubagentView, bool) {
			return nil, nil, false
		},
	})

	resFail, err := rtFail.Inspect(context.Background(), handle)
	if err != nil || resFail.ProcessInspected {
		t.Fatalf("failed inspect = (%+v, %v), want ProcessInspected=false", resFail, err)
	}
}

// TestRexRuntime_InspectNamesTheProgram: a pane is not the program. Inspect names the
// process the pane started, so that a pane Rex brought back with an idle shell in it is
// not taken for the agent.
func TestRexRuntime_InspectNamesTheProgram(t *testing.T) {
	t.Parallel()

	handle := runtime.LaunchHandle{
		RuntimeKind: rex.RuntimeKindRex,
		Data:        map[string]string{testKeyRexSession: testRexSessionS1, testKeyRexBlock: testRexBlockB1},
	}

	for answer, want := range map[string]*runtime.InspectChild{
		`{"last_exit":null,"child":{"pid":291,"user_id":501,"name":"claude","argv0":"claude","path":"/usr/bin/claude"}}`: {PID: 291, Name: activity.AgentClaude, Argv0: activity.AgentClaude, Path: "/usr/bin/claude"},
		`{"last_exit":null,"child":{"pid":380,"user_id":501,"name":"bash","argv0":"-bash"}}`:                             {PID: 380, Name: testShellBash, Argv0: "-bash"},
		`{"last_exit":null,"child":{"pid":12,"user_id":501,"name":"node","script":"/opt/claude/cli.js"}}`:                {PID: 12, Name: "node", Script: "/opt/claude/cli.js"},
		`{"last_exit":null}`: nil,
	} {
		rt := rex.NewRexRuntime(rex.RuntimeOptions{
			Runner: func(context.Context, []byte, ...string) ([]byte, error) { return []byte(answer), nil },
		})

		res, err := rt.Inspect(t.Context(), handle)
		if err != nil || res.State != runtime.InspectRunning {
			t.Fatalf("%s: %+v, %v", answer, res, err)
		}

		if (res.Child == nil) != (want == nil) || (want != nil && *res.Child != *want) {
			t.Errorf("%s: child %+v, want %+v", answer, res.Child, want)
		}
	}
}

// TestRexRuntime_FindsTheLostPane: a launch whose answer was lost is found by its
// pane's label and the directory its program runs in, or one below it. A pane whose
// program ended, or that runs in another mission's directory, is not it.
func TestRexRuntime_FindsTheLostPane(t *testing.T) {
	t.Parallel()

	// Rex names the physical directory; the mission's may go through a link.
	physical := filepath.Join(t.TempDir(), "m1")
	elsewhere := t.TempDir() // another mission's directory, with the same label

	if err := os.MkdirAll(filepath.Join(physical, "src"), 0o700); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(physical, link); err != nil {
		t.Fatal(err)
	}

	const label, ended, it = "INK-1 · ink (claude)", "block:ended", "block:it"

	processes := map[string]string{
		ended:         `{"last_exit":{"exit_code":0},"child":null}`,
		"block:done":  `{"last_exit":{"exit_code":0},"child":{"pid":6,"name":"claude","cwd":"` + physical + `/"}}`,
		it:            `{"last_exit":null,"child":{"pid":8,"name":"claude","cwd":"` + physical + `/"}}`,
		"block:src":   `{"last_exit":null,"child":{"pid":8,"name":"claude","cwd":"` + physical + `/src"}}`,
		"block:other": `{"last_exit":null,"child":{"pid":7,"name":"claude","cwd":"` + elsewhere + `"}}`,
	}
	req := runtime.LaunchRequest{MissionID: "m1", Project: testProjectInk, Title: label, Cwd: link}
	others := runtime.OtherPanes{Dirs: []string{elsewhere, link}} // an ended mission of the same spec shares the directory

	for _, mine := range []string{it, "block:src"} {
		h, ok, err := rexWithPanes(processes, []string{ended, "block:done", "block:other", mine}, label).FindPane(t.Context(), req, others)
		if err != nil || !ok || h.Data["rex_block"] != mine || h.Data["rex_session"] != "session:s" {
			t.Fatalf("%s: found %+v, %v, %v", mine, h, ok, err)
		}
	}

	// Ended panes, and one whose program runs in another mission's directory: none
	// holds this agent.
	if _, ok, err := rexWithPanes(processes, []string{ended, "block:done", "block:other"}, label).FindPane(t.Context(), req, others); ok || err != nil {
		t.Fatalf("found a pane that is not it: %v, %v", ok, err)
	}
}

// TestRexRuntime_LostPaneIsTheDeepestDirectorys: a directory whose name begins like
// the mission's is not below it, and a program in another mission's directory inside
// the mission's is that mission's.
func TestRexRuntime_LostPaneIsTheDeepestDirectorys(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	mine, sibling, inner := filepath.Join(root, "m1"), filepath.Join(root, "m10"), filepath.Join(root, "m1", "inner")

	for _, d := range []string{sibling, inner} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	const label = "INK-1 · ink (claude)"

	processes := map[string]string{
		"block:sibling": `{"last_exit":null,"child":{"pid":8,"name":"claude","cwd":"` + sibling + `"}}`,
		"block:inner":   `{"last_exit":null,"child":{"pid":9,"name":"claude","cwd":"` + inner + `/src"}}`,
	}
	req := runtime.LaunchRequest{MissionID: "m1", Project: testProjectInk, Title: label, Cwd: mine}

	for _, c := range []struct {
		pane   string
		others []string
	}{{"block:sibling", nil}, {"block:sibling", []string{sibling}}, {"block:inner", []string{inner}}} {
		h, ok, err := rexWithPanes(processes, []string{c.pane}, label).FindPane(t.Context(), req, runtime.OtherPanes{Dirs: c.others})
		if ok {
			t.Fatalf("%s beside %v: took %+v, %v for this mission's", c.pane, c.others, h, err)
		}
	}
}

// TestRexRuntime_LostPaneMayBeAnyLivePane: a live pane with the label whose directory
// Rex does not name, that is not there, or that is nobody's, may be the agent; so may
// either of two in its directory. The Stop cannot tell, and says which pane. The
// pane of another mission, live or ended, is never it.
func TestRexRuntime_LostPaneMayBeAnyLivePane(t *testing.T) {
	t.Parallel()

	const label, nocwd, here, alsohere = "ink (claude)", "block:nocwd", "block:here", "block:alsohere"

	dir := t.TempDir()
	processes := map[string]string{
		"block:gone":   `{"last_exit":null,"child":{"pid":7,"name":"claude","cwd":"/srv/gone/m9"}}`,
		nocwd:          `{"last_exit":null,"child":{"pid":9,"name":"claude"}}`,
		"block:nobody": `{"last_exit":null,"child":{"pid":11,"name":"claude","cwd":"` + t.TempDir() + `"}}`,
		here:           `{"last_exit":null,"child":{"pid":12,"name":"claude","cwd":"` + dir + `"}}`,
		alsohere:       `{"last_exit":null,"child":{"pid":13,"name":"claude","cwd":"` + dir + `"}}`,
	}
	req := runtime.LaunchRequest{MissionID: "m1", Project: testProjectInk, Title: label, Cwd: dir}

	for _, panes := range [][]string{{"block:gone"}, {nocwd}, {"block:nobody"}, {here, alsohere}} {
		_, ok, err := rexWithPanes(processes, panes, label).FindPane(t.Context(), req, runtime.OtherPanes{})
		if ok || !errors.Is(err, runtime.ErrPaneUnsure) || !strings.Contains(err.Error(), panes[len(panes)-1]) || !strings.Contains(err.Error(), label) {
			t.Fatalf("%v: %v, %v", panes, ok, err)
		}
	}

	// A runs in block:nocwd; the mission before ran in block:here, whose agent did not
	// end with it. B's launch was lost: B's Stop is held up by neither, and B's pane
	// is the one left.
	taken := runtime.OtherPanes{Handles: []runtime.LaunchHandle{
		{RuntimeKind: rex.RuntimeKindRex, Data: map[string]string{"rex_session": "session:s", "rex_block": nocwd}},
		{RuntimeKind: rex.RuntimeKindRex, Data: map[string]string{"rex_session": "session:s", "rex_block": here}},
	}}

	if _, ok, err := rexWithPanes(processes, []string{nocwd}, label).FindPane(t.Context(), req, taken); ok || err != nil {
		t.Fatalf("another mission's pane: %v, %v", ok, err)
	}

	h, ok, err := rexWithPanes(processes, []string{here, alsohere}, label).FindPane(t.Context(), req, taken)
	if err != nil || !ok || h.Data["rex_block"] != alsohere {
		t.Fatalf("beside an ended mission's pane: %+v, %v, %v", h, ok, err)
	}
}

// TestRexRuntime_PanesInDeletedDirectories: Linux names a removed directory with
// " (deleted)", and a removed one cannot be resolved; its parent can.
func TestRexRuntime_PanesInDeletedDirectories(t *testing.T) {
	t.Parallel()

	parent := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(filepath.Join(parent, "m1"), 0o700); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(parent, link); err != nil {
		t.Fatal(err)
	}

	resolved, err := filepath.EvalSymlinks(filepath.Join(parent, "m1"))
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(parent, "m1")); err != nil {
		t.Fatal(err)
	}

	const label = "ink (claude)"

	for _, cwd := range []string{resolved, resolved + " (deleted)"} {
		processes := map[string]string{"block:it": `{"last_exit":null,"child":{"pid":8,"name":"claude","cwd":"` + cwd + `"}}`}
		req := runtime.LaunchRequest{MissionID: "m1", Project: testProjectInk, Title: label, Cwd: filepath.Join(link, "m1")}

		h, ok, err := rexWithPanes(processes, []string{"block:it"}, label).FindPane(t.Context(), req, runtime.OtherPanes{})
		if err != nil || !ok || h.Data["rex_block"] != "block:it" {
			t.Fatalf("%q: %+v, %v, %v", cwd, h, ok, err)
		}
	}
}

// rexWithPanes is a Rex with one session whose panes, in this order, carry the label.
func rexWithPanes(processes map[string]string, panes []string, label string) *rex.Runtime {
	var blocks []string
	for _, p := range panes {
		blocks = append(blocks, fmt.Sprintf(`{"block_id":%q,"label":%q,"placement":"placed","window_id":"window:w"}`, p, label))
	}

	blocks = append(blocks, `{"block_id":"block:shell","label":"shell","placement":"placed"}`)
	list := `{"blocks":[` + strings.Join(blocks, ",") + `]}`

	return rex.NewRexRuntime(rex.RuntimeOptions{
		Runner: func(_ context.Context, stdin []byte, args ...string) ([]byte, error) {
			switch {
			case slices.Contains(args, "session.list"):
				return []byte(`{"sessions":[{"session_id":"session:s","label":"agentink-ink"}]}`), nil
			case slices.Contains(args, "session.list_blocks"):
				return []byte(list), nil
			}

			var in struct {
				BlockID string `json:"block_id"`
			}
			if err := json.Unmarshal(stdin, &in); err != nil || processes[in.BlockID] == "" {
				return nil, errors.New("unexpected call")
			}

			return []byte(processes[in.BlockID]), nil
		},
	})
}
