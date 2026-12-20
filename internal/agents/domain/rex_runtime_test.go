package domain_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	testKeyRexSession = "rex_session"
	testRexSessionS1  = "session:s1"
	testRexBlockB1    = "block:b1"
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
	rt := domain.NewRexRuntime(domain.RexRuntimeOptions{Runner: stub.run})
	repo := t.TempDir()

	// Missing cwd refused before calling rex.
	if _, err := rt.Launch(context.Background(), domain.LaunchRequest{
		MissionID: "M0", Project: testProjectDemo, Cwd: repo + "/does-not-exist", Command: []string{testProfileAgy},
	}); !errors.Is(err, domain.ErrInvalidCwd) {
		t.Fatalf("missing cwd err = %v, want ErrInvalidCwd", err)
	}

	// First launch creates session with initial window.
	h1, err := rt.Launch(context.Background(), domain.LaunchRequest{
		MissionID: "M1", Project: testProjectDemo, Cwd: repo, IdempotencyKey: "k1",
		Command: []string{testProfileAgy, "--prompt-interactive=hello"}, Title: "Mission 1",
	})
	if err != nil {
		t.Fatalf("Launch 1: %v", err)
	}

	if h1.RuntimeKind != domain.RuntimeKindRex || h1.Data[testKeyRexSession] != testRexSessionS1 || h1.Data[testKeyRexBlock] != testRexBlockB1 {
		t.Fatalf("Launch 1 handle = %+v", h1)
	}

	// Second launch reuses session via session.new_window with native idempotency_key.
	h2, err := rt.Launch(context.Background(), domain.LaunchRequest{
		MissionID: "M2", Project: testProjectDemo, Cwd: repo, IdempotencyKey: "k2",
		Command: []string{testProfileAgy, "--prompt-interactive=second"}, Title: "Mission 2",
	})
	if err != nil || h2.Data[testKeyRexBlock] != "block:b2" {
		t.Fatalf("Launch 2 = (%+v, %v)", h2, err)
	}

	assertRexInspectFocusStop(t, rt, h1, stub)
}

func assertRexInspectFocusStop(t *testing.T, rt *domain.RexRuntime, h1 domain.LaunchHandle, stub *stubRexState) {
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

func assertRexInspectWithServer(t *testing.T, rt *domain.RexRuntime, stub *stubRexState) {
	t.Helper()

	// Inspect honors persisted handle.Data["rex_server"] when different from daemon default.
	hServer := domain.LaunchHandle{
		RuntimeKind: domain.RuntimeKindRex,
		Data:        map[string]string{testKeyRexSession: testRexSessionS1, testKeyRexBlock: testRexBlockB1, "rex_server": "custom-srv"},
	}

	insp, err := rt.Inspect(context.Background(), hServer)
	if err != nil || insp.State != domain.InspectExited || insp.ExitCode == nil || *insp.ExitCode != 0 {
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

	handle := domain.LaunchHandle{
		RuntimeKind: domain.RuntimeKindRex,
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

			rt := domain.NewRexRuntime(domain.RexRuntimeOptions{
				Runner: func(context.Context, []byte, ...string) ([]byte, error) {
					return nil, errors.New(tc.runnerErr)
				},
			})

			res, err := rt.Inspect(context.Background(), handle)
			if tc.wantMissing {
				if err != nil || res.State != domain.InspectMissing {
					t.Fatalf("Inspect = (%+v, %v), want InspectMissing with nil err", res, err)
				}

				return
			}

			if err == nil {
				t.Fatalf("Inspect = (%+v, nil), want non-nil error", res)
			}

			if tc.wantUnavailErr && !errors.Is(err, domain.ErrRuntimeUnavailable) {
				t.Fatalf("Inspect err = %v, want ErrRuntimeUnavailable", err)
			}
		})
	}
}

func TestRexRuntime_StopErrorClassification(t *testing.T) {
	t.Parallel()

	handle := domain.LaunchHandle{
		RuntimeKind: domain.RuntimeKindRex,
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

			rt := domain.NewRexRuntime(domain.RexRuntimeOptions{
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
	rt := domain.NewRexRuntime(domain.RexRuntimeOptions{Runner: stub.run})
	handle := domain.LaunchHandle{
		RuntimeKind: domain.RuntimeKindRex,
		Data:        map[string]string{testKeyRexSession: testRexSessionS1, testKeyRexBlock: testRexBlockB1},
	}

	if err := rt.SendInput(context.Background(), handle, "   \n\t "); !errors.Is(err, domain.ErrEmptyPrompt) {
		t.Fatalf("empty input err = %v, want ErrEmptyPrompt", err)
	}

	if err := rt.SendInput(context.Background(), handle, strings.Repeat("x", domain.MaxPromptBytes+1)); !errors.Is(err, domain.ErrPromptTooLarge) {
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
	missingRT := domain.NewRexRuntime(domain.RexRuntimeOptions{
		Runner: func(context.Context, []byte, ...string) ([]byte, error) {
			return nil, errors.New(`rex: exit status 3 (Error: block not found: block:b1 (status=404 code=not_found))`)
		},
	})
	if err := missingRT.SendInput(context.Background(), handle, "ping"); !errors.Is(err, domain.ErrMissionNotActive) {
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
	rt := domain.NewRexRuntime(domain.RexRuntimeOptions{Runner: stub.run})
	repo := t.TempDir()

	if _, err := rt.Launch(context.Background(), domain.LaunchRequest{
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
	rt := domain.NewRexRuntime(domain.RexRuntimeOptions{Runner: stub.run})
	handle := domain.LaunchHandle{
		RuntimeKind: domain.RuntimeKindRex,
		Data:        map[string]string{testKeyRexSession: testRexSessionS1, testKeyRexBlock: testRexBlockB1},
	}

	if err := rt.SendKey(context.Background(), handle, "   "); !errors.Is(err, domain.ErrEmptyPrompt) {
		t.Fatalf("empty key err = %v, want ErrEmptyPrompt", err)
	}

	for _, bad := range []string{"ctrl+c", "--flag", "12", "rm"} {
		if err := rt.SendKey(context.Background(), handle, bad); !errors.Is(err, domain.ErrForbiddenFlag) {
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

func TestRexRuntime_InspectDetectsForegroundShellAndProcessTree(t *testing.T) {
	t.Parallel()

	handle := domain.LaunchHandle{
		RuntimeKind: domain.RuntimeKindRex,
		Data:        map[string]string{testKeyRexSession: testRexSessionS1, testKeyRexBlock: testRexBlockB1},
	}

	rt := domain.NewRexRuntime(domain.RexRuntimeOptions{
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
				{ID: "pid:4203", AgentType: domain.AgentClaude, Source: testSourceProcess},
			}, true
		},
	})

	res, err := rt.Inspect(context.Background(), handle)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}

	if res.State != domain.InspectRunning || res.RootPID != 4200 || res.Foreground != "-zsh" {
		t.Fatalf("Inspect metadata = %+v", res)
	}

	// PID 4201 from foreground must be deduplicated with PID 4201 from ProcessInspector -> 2 shells total.
	if len(res.Shells) != 2 {
		t.Fatalf("Shells = %d (%+v), want 2", len(res.Shells), res.Shells)
	}

	if len(res.Subagents) != 1 || res.Subagents[0].AgentType != domain.AgentClaude {
		t.Fatalf("Subagents = %+v, want 1 claude process", res.Subagents)
	}
}

func TestRexRuntime_InspectSetsProcessInspectedFlag(t *testing.T) {
	t.Parallel()

	handle := domain.LaunchHandle{
		RuntimeKind: domain.RuntimeKindRex,
		Data:        map[string]string{testKeyRexSession: testRexSessionS1, testKeyRexBlock: testRexBlockB1},
	}

	// Successful OS process inspection sets ProcessInspected=true and non-zero At.
	rtOK := domain.NewRexRuntime(domain.RexRuntimeOptions{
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
	rtFail := domain.NewRexRuntime(domain.RexRuntimeOptions{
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
