package domain_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain"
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

	return s.dispatch(extractRexMethod(args), args)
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

func (s *stubRexState) dispatch(method string, args []string) ([]byte, error) {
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
		return []byte(`{"last_exit":{"exit_code":0},"foreground":null}`), nil
	case "session.focus_block":
		return []byte(`{"revision":3}`), nil
	case "client.list":
		return []byte(`{"clients":[{"client_id":"client:app1","connection_state":"connected"}]}`), nil
	case "client.perform":
		return nil, errors.New("refused: remote control off")
	case "block.close":
		return []byte(`{"block_id":"block:b1","revision":4}`), nil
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
		MissionID: "M0", Project: "demo", Cwd: repo + "/does-not-exist", Command: []string{testProfileAgy},
	}); !errors.Is(err, domain.ErrInvalidCwd) {
		t.Fatalf("missing cwd err = %v, want ErrInvalidCwd", err)
	}

	// First launch creates session with initial window.
	h1, err := rt.Launch(context.Background(), domain.LaunchRequest{
		MissionID: "M1", Project: "demo", Cwd: repo, IdempotencyKey: "k1",
		Command: []string{testProfileAgy, "--prompt-interactive=hello"}, Title: "Mission 1",
	})
	if err != nil {
		t.Fatalf("Launch 1: %v", err)
	}

	if h1.RuntimeKind != domain.RuntimeKindRex || h1.Data["rex_session"] != "session:s1" || h1.Data["rex_block"] != "block:b1" {
		t.Fatalf("Launch 1 handle = %+v", h1)
	}

	// Second launch reuses session via session.new_window with native idempotency_key.
	h2, err := rt.Launch(context.Background(), domain.LaunchRequest{
		MissionID: "M2", Project: "demo", Cwd: repo, IdempotencyKey: "k2",
		Command: []string{testProfileAgy, "--prompt-interactive=second"}, Title: "Mission 2",
	})
	if err != nil || h2.Data["rex_block"] != "block:b2" {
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
		Data:        map[string]string{"rex_session": "session:s1", "rex_block": "block:b1", "rex_server": "custom-srv"},
	}

	insp, err := rt.Inspect(context.Background(), hServer)
	if err != nil || insp.State != domain.InspectExited || insp.ExitCode == nil || *insp.ExitCode != 0 {
		t.Fatalf("Inspect = (%+v, %v)", insp, err)
	}

	lastCall := stub.calls[len(stub.calls)-1]
	if !slices.Contains(lastCall.args, "--server") || !slices.Contains(lastCall.args, "custom-srv") {
		t.Fatalf("Inspect did not pass persisted rex_server: %v", lastCall.args)
	}
}
