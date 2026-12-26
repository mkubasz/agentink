package observed

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
)

const (
	flagModel = "--model"
	modelOpus = "opus"

	testProjectSlug = "agentink"
)

var testHooks = HookInjection{
	InkBin:         "/opt/agentink-cli/bin/agentink-cli",
	Socket:         "/run/agentink-cli.sock",
	ClaudeSettings: "/data/hooks/claude-settings.json",
	PiExtension:    "/data/hooks/pi-agentink-hook.js",
}

func TestObserveLaunchClaudeGetsSettingsBeforePromptAndIdentity(t *testing.T) {
	t.Parallel()

	req := runtime.LaunchRequest{
		MissionID: "01M9Y214G4DYDY9KYJTMN4E51B", Project: testProjectSlug,
		Command: []string{activity.AgentClaude, flagModel, modelOpus, "--", "do it -- now"},
		Env:     map[string]string{"TAVILY_API_KEY": "k", "A": "b", EnvSocket: "/s.sock", EnvInkBin: "/bin/agentink-cli"},
	}

	got := ObserveLaunch(req, testHooks)

	want := []string{activity.AgentClaude, flagModel, modelOpus, "--settings", testHooks.ClaudeSettings, "--", "do it -- now"}
	if !slices.Equal(got.Command, want) {
		t.Fatalf("argv: %q", got.Command)
	}

	if got.Env[EnvMissionID] != req.MissionID || got.Env[EnvProject] != testProjectSlug ||
		got.Env[EnvSocket] != testHooks.Socket || got.Env[EnvInkBin] != testHooks.InkBin ||
		got.Env[EnvRedactEnv] != "A,TAVILY_API_KEY" || got.Env["TAVILY_API_KEY"] != "k" {
		t.Fatalf("env: %v", got.Env)
	}

	if len(req.Env) != 4 || len(req.Command) != 5 {
		t.Fatalf("input mutated: %v %q", req.Env, req.Command)
	}
}

func TestObserveLaunchLeavesOtherCommandsAndNoBinaryAlone(t *testing.T) {
	t.Parallel()

	other := runtime.LaunchRequest{Command: []string{"sh", "-c", "echo"}, Env: map[string]string{"X": "1"}}
	if got := ObserveLaunch(other, testHooks); !slices.Equal(got.Command, other.Command) || len(got.Env) != 1 {
		t.Fatalf("other command changed: %+v", got)
	}

	claude := runtime.LaunchRequest{Command: []string{activity.AgentClaude, "--", "p"}}
	if got := ObserveLaunch(claude, HookInjection{}); !slices.Equal(got.Command, claude.Command) || got.Env != nil {
		t.Fatalf("no agentink-cli binary still injected: %+v", got)
	}

	if got := InjectHookFlags([]string{"/usr/local/bin/claude"}, testHooks); !slices.Equal(got, []string{"/usr/local/bin/claude", "--settings", testHooks.ClaudeSettings}) {
		t.Fatalf("no -- : %q", got)
	}
}

func TestClaudeHookSettingsNameEveryEventWithTheSafeCommand(t *testing.T) {
	t.Parallel()

	var doc struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
				Async   bool   `json:"async"`
			} `json:"hooks"`
		} `json:"hooks"`
	}

	if err := json.Unmarshal(ClaudeHookSettings(), &doc); err != nil {
		t.Fatal(err)
	}

	if len(doc.Hooks) != len(claudeHookEvents) {
		t.Fatalf("events: %v", doc.Hooks)
	}

	for ev, groups := range doc.Hooks {
		h := groups[0].Hooks[0]
		if h.Command != HookCommand(activity.AgentClaude) || !h.Async {
			t.Fatalf("%s: %+v", ev, h)
		}
	}
}

type launchSpy struct {
	runtime.Runtime
	got runtime.LaunchRequest
}

func (s *launchSpy) Launch(_ context.Context, req runtime.LaunchRequest) (runtime.LaunchHandle, error) {
	s.got = req

	return runtime.LaunchHandle{RuntimeKind: "spy"}, nil
}

func TestObservedRuntimeLaunchInjects(t *testing.T) {
	t.Parallel()

	spy := &launchSpy{}
	rt := NewObservedRuntime(spy, testHooks)

	if _, err := rt.Launch(context.Background(), runtime.LaunchRequest{MissionID: "M", Command: []string{activity.AgentClaude, "--", "p"}}); err != nil {
		t.Fatal(err)
	}

	if spy.got.Env[EnvMissionID] != "M" || !slices.Contains(spy.got.Command, "--settings") {
		t.Fatalf("not injected: %+v", spy.got)
	}
}

// C14: the preview shows the argv Launch runs, with or without a prompt (no
// `--` is added for an empty one).
func TestPreviewArgvIsTheLaunchedArgv(t *testing.T) {
	t.Parallel()

	spy := &launchSpy{}
	rt := NewObservedRuntime(spy, testHooks)

	for _, argv := range [][]string{{activity.AgentClaude, flagModel, modelOpus, "--", "p"}, {activity.AgentClaude, flagModel, modelOpus}} {
		if _, err := rt.Launch(context.Background(), runtime.LaunchRequest{MissionID: "M", Command: argv}); err != nil {
			t.Fatal(err)
		}

		if got := ObservedArgv(rt, argv); !slices.Equal(got, spy.got.Command) {
			t.Fatalf("preview %q, launched %q", got, spy.got.Command)
		}

		if slices.Equal(argv, []string{activity.AgentClaude, flagModel, modelOpus}) && slices.Contains(spy.got.Command, "--") {
			t.Fatalf("empty prompt got a --: %q", spy.got.Command)
		}
	}

	if got := ObservedArgv(spy, []string{activity.AgentClaude, "--", "p"}); len(got) != 3 {
		t.Fatalf("unobserved runtime changed the preview: %q", got)
	}
}

// DP3 A: an agy launch gets its workspace hooks file prepared in its cwd
// first; claude does not, and agy argv is left as it was.
func TestObservedRuntimePreparesAgyWorkspace(t *testing.T) {
	t.Parallel()

	var prepared []string

	hooks := testHooks
	hooks.PrepareAgy = func(cwd string) { prepared = append(prepared, cwd) }

	spy := &launchSpy{}
	rt := NewObservedRuntime(spy, hooks)

	argv := []string{activity.AgentAgy, "-p", "x"}
	for _, req := range []runtime.LaunchRequest{
		{MissionID: "A", Cwd: "/w/agy", Command: argv},
		{MissionID: "C", Cwd: "/w/claude", Command: []string{activity.AgentClaude}},
	} {
		if _, err := rt.Launch(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}

	if !slices.Equal(prepared, []string{"/w/agy"}) || !slices.Equal(ObservedArgv(rt, argv), argv) {
		t.Fatalf("prepared %v", prepared)
	}
}

// The agy workspace file: named group, the six events agy's validator knows,
// tool events with a matcher, the rest as a plain list (research 5a).
func TestAgyHookFileShape(t *testing.T) {
	t.Parallel()

	var file map[string]map[string][]map[string]any
	if err := json.Unmarshal(AgyHookFile(), &file); err != nil {
		t.Fatal(err)
	}

	group := file[AgyHookGroup]
	if len(file) != 1 || len(group) != 6 {
		t.Fatalf("file = %v", file)
	}

	for _, ev := range []string{"SessionStart", "PreInvocation", "PostInvocation", "Stop"} {
		if len(group[ev]) != 1 || group[ev][0]["command"] != HookCommand(activity.AgentAgy) {
			t.Fatalf("%s = %v", ev, group[ev])
		}
	}

	for _, ev := range []string{"PreToolUse", "PostToolUse"} {
		hs, _ := group[ev][0]["hooks"].([]any)
		first, _ := firstOf(hs).(map[string]any)

		if group[ev][0]["matcher"] != "*" || len(hs) != 1 || first["command"] != HookCommand(activity.AgentAgy) {
			t.Fatalf("%s = %v", ev, group[ev])
		}
	}
}

func firstOf(xs []any) any {
	if len(xs) == 0 {
		return nil
	}

	return xs[0]
}

func TestObserveLaunchPiGetsExtensionBeforePromptAndIdentity(t *testing.T) {
	t.Parallel()

	req := runtime.LaunchRequest{
		MissionID: "01M9Y214G4DYDY9KYJTMN4E51P", Project: testProjectSlug,
		Command: []string{activity.AgentPi, flagModel, "gemini-4-neon", "--thinking", "medium", "--", "fix it"},
		Env:     map[string]string{"GEMINI_API_KEY": "secret-val", EnvSocket: "/old.sock"},
	}

	got := ObserveLaunch(req, testHooks)

	want := []string{activity.AgentPi, flagModel, "gemini-4-neon", "--thinking", "medium", "--extension", testHooks.PiExtension, "--", "fix it"}
	if !slices.Equal(got.Command, want) {
		t.Fatalf("argv: %q, want %q", got.Command, want)
	}

	if got.Env[EnvMissionID] != req.MissionID || got.Env[EnvProject] != testProjectSlug ||
		got.Env[EnvSocket] != testHooks.Socket || got.Env[EnvInkBin] != testHooks.InkBin ||
		got.Env[EnvRedactEnv] != "GEMINI_API_KEY" {
		t.Fatalf("env: %v", got.Env)
	}

	// Without `--` (e.g. reopen without prompt), --extension appends cleanly.
	noPrompt := InjectHookFlags([]string{"/Users/me/.local/bin/pi", "--session", "abc-123"}, testHooks)

	wantNoPrompt := []string{"/Users/me/.local/bin/pi", "--session", "abc-123", "--extension", testHooks.PiExtension}
	if !slices.Equal(noPrompt, wantNoPrompt) {
		t.Fatalf("no -- argv: %q, want %q", noPrompt, wantNoPrompt)
	}

	// Rendered extension contains the managed marker, hook invocation, and fallback binary.
	ext := string(PiHookExtensionWithFallback("/opt/agentink/bin/agentink-cli"))
	if !slices.Contains([]bool{
		len(ext) > 200,
		containsAll(ext, "// agentink-managed-pi-hook", `"/opt/agentink/bin/agentink-cli"`, `"hook", "pi"`, `pi.on("session_start"`, `pi.on("tool_execution_start"`, `pi.on("tool_execution_end"`, `pi.on("agent_settled"`, `pi.on("session_shutdown"`),
	}, false) {
		return
	}

	t.Fatalf("PiHookExtensionWithFallback missing expected content:\n%s", ext)
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !slices.Contains([]bool{len(sub) == 0 || indexString(s, sub) >= 0}, true) {
			return false
		}
	}

	return true
}

func indexString(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}

	return -1
}
