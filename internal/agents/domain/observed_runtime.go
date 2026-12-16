package domain

import (
	"context"
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// Environment the hub gives an observed agent; `ink hook` reads it (ADR 0016).
const (
	EnvMissionID = "AGENTINK_MISSION_ID"
	EnvProject   = "AGENTINK_PROJECT"
	EnvSocket    = "AGENTINK_SOCKET"
	EnvInkBin    = "AGENTINK_BIN"
	EnvRedactEnv = "AGENTINK_REDACT_ENV"
)

// claudeHookEvents are the Claude Code hook events the timeline listens to.
var claudeHookEvents = []string{
	"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure",
	"Notification", "PermissionRequest", "Stop", "SessionEnd",
}

// claudeToolEvents take a matcher.
var claudeToolEvents = map[string]bool{"PreToolUse": true, "PostToolUse": true, "PostToolUseFailure": true, "PermissionRequest": true}

// HookCommand is the one command every hooks file names. It never carries a
// path: the binary comes from the agent's environment, and a missing or old
// binary still answers `{}` with exit 0, so a hook never blocks a tool.
func HookCommand(agent string) string {
	return `"$` + EnvInkBin + `" hook ` + agent + ` 2>/dev/null || echo '{}'`
}

// ClaudeHookSettings renders the settings file passed to claude with
// --settings: every timeline event, async, through HookCommand.
func ClaudeHookSettings() []byte {
	type hook struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
		Async   bool   `json:"async"`
	}

	type group struct {
		Matcher string `json:"matcher,omitempty"`
		Hooks   []hook `json:"hooks"`
	}

	hooks := make(map[string][]group, len(claudeHookEvents))

	for _, ev := range claudeHookEvents {
		g := group{Hooks: []hook{{Type: "command", Command: HookCommand(AgentClaude), Timeout: 2, Async: true}}}
		if claudeToolEvents[ev] {
			g.Matcher = "*"
		}

		hooks[ev] = []group{g}
	}

	b, _ := json.MarshalIndent(map[string]any{"hooks": hooks}, "", "  ") //nolint:errchkjson // static, marshalable shape

	return append(b, '\n')
}

// AgyHookGroup names the hub's group in agy's workspace hooks.json.
const AgyHookGroup = "agentink"

// agyHookEvents are the events agy's validator knows (research 5a); the
// tool events take a matcher, the rest a plain list of commands.
var agyHookEvents = []string{"SessionStart", "PreInvocation", "PostInvocation", "Stop", "PreToolUse", "PostToolUse"}

// AgyHookFile renders `<cwd>/.agents/hooks.json` for agy (DP3 A): agy takes
// no hooks through --settings, so the hub writes this file into the
// workspace before an agy launch.
func AgyHookFile() []byte {
	type hook struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
	}

	type group struct {
		Matcher string `json:"matcher"`
		Hooks   []hook `json:"hooks"`
	}

	h := hook{Type: "command", Command: HookCommand(AgentAgy), Timeout: 2}
	events := make(map[string]any, len(agyHookEvents))

	for _, ev := range agyHookEvents {
		if strings.HasSuffix(ev, "ToolUse") {
			events[ev] = []group{{Matcher: "*", Hooks: []hook{h}}}
		} else {
			events[ev] = []hook{h}
		}
	}

	b, _ := json.MarshalIndent(map[string]any{AgyHookGroup: events}, "", "  ") //nolint:errchkjson // static, marshalable shape

	return append(b, '\n')
}

// HookInjection is what the hub adds to an observed agent's launch.
type HookInjection struct {
	// InkBin is the `ink` binary the hooks run; empty turns injection off.
	InkBin string
	// Socket is inkd's Unix socket.
	Socket string
	// ClaudeSettings is the hooks settings file for claude; empty leaves
	// claude without hooks.
	ClaudeSettings string
	// PrepareAgy writes agy's workspace hooks file into a launch's cwd; nil
	// leaves agy without hooks. It reports its own failure: a mission whose
	// file could not be written still launches, without a timeline.
	PrepareAgy func(cwd string)
}

// AgentOf names the observed agent a command runs, or "" for any other.
func AgentOf(argv []string) string {
	if len(argv) == 0 {
		return ""
	}

	switch filepath.Base(argv[0]) {
	case AgentClaude:
		return AgentClaude
	case AgentAgy:
		return AgentAgy
	default:
		return ""
	}
}

// InjectHookFlags adds the hook flags to an agent's argv, before the `--`
// that ends the flags (or at the end when there is none). It is the one
// function that shapes the observed command, for the preview and the launch.
func InjectHookFlags(argv []string, h HookInjection) []string {
	if h.InkBin == "" || AgentOf(argv) != AgentClaude || h.ClaudeSettings == "" {
		return argv
	}

	flags := []string{"--settings", h.ClaudeSettings}

	at := slices.Index(argv, "--")
	if at < 0 {
		at = len(argv)
	}

	out := make([]string, 0, len(argv)+len(flags))
	out = append(out, argv[:at]...)
	out = append(out, flags...)

	return append(out, argv[at:]...)
}

// ObserveLaunch returns req with the hooks and the mission's identity added,
// for claude and agy; any other command, or no ink binary, is unchanged.
func ObserveLaunch(req LaunchRequest, h HookInjection) LaunchRequest {
	if h.InkBin == "" || AgentOf(req.Command) == "" {
		return req
	}

	out := req
	out.Command = InjectHookFlags(req.Command, h)

	// The hub's own variables (socket, binary, ids) are not secrets: masking
	// them would blank the ink path in every brief.
	keys := slices.DeleteFunc(slices.Sorted(maps.Keys(req.Env)), func(k string) bool {
		return k == EnvMissionID || k == EnvProject || k == EnvSocket || k == EnvInkBin || k == EnvRedactEnv
	})

	env := make(map[string]string, len(req.Env)+5)
	maps.Copy(env, req.Env)
	env[EnvMissionID] = req.MissionID
	env[EnvProject] = req.Project
	env[EnvSocket] = h.Socket
	env[EnvInkBin] = h.InkBin

	if len(keys) > 0 {
		env[EnvRedactEnv] = strings.Join(keys, ",")
	}

	out.Env = env

	return out
}

// ObservedRuntime decorates a Runtime so claude and agy missions report their
// activity through hooks (ADR 0016); everything else passes through.
type ObservedRuntime struct {
	inner Runtime
	hooks HookInjection
}

// NewObservedRuntime wraps inner.
func NewObservedRuntime(inner Runtime, hooks HookInjection) *ObservedRuntime {
	return &ObservedRuntime{inner: inner, hooks: hooks}
}

// Kind is the inner runtime's kind.
func (o *ObservedRuntime) Kind() string { return o.inner.Kind() }

// Capabilities are the inner runtime's.
func (o *ObservedRuntime) Capabilities() RuntimeCapabilities { return o.inner.Capabilities() }

// Launch adds the hooks, then launches.
func (o *ObservedRuntime) Launch(ctx context.Context, req LaunchRequest) (LaunchHandle, error) {
	if o.hooks.InkBin != "" && o.hooks.PrepareAgy != nil && AgentOf(req.Command) == AgentAgy {
		o.hooks.PrepareAgy(req.Cwd)
	}

	return o.inner.Launch(ctx, ObserveLaunch(req, o.hooks)) //nolint:wrapcheck // a transparent decorator
}

// Inspect delegates.
func (o *ObservedRuntime) Inspect(ctx context.Context, h LaunchHandle) (InspectResult, error) {
	return o.inner.Inspect(ctx, h) //nolint:wrapcheck // a transparent decorator
}

// Focus delegates.
func (o *ObservedRuntime) Focus(ctx context.Context, h LaunchHandle) (FocusResult, error) {
	return o.inner.Focus(ctx, h) //nolint:wrapcheck // a transparent decorator
}

// SendInput delegates.
func (o *ObservedRuntime) SendInput(ctx context.Context, h LaunchHandle, text string) error {
	return o.inner.SendInput(ctx, h, text) //nolint:wrapcheck // a transparent decorator
}

// SendKey delegates when the inner runtime supports raw terminal key presses.
func (o *ObservedRuntime) SendKey(ctx context.Context, h LaunchHandle, key string) error {
	if ks, ok := o.inner.(KeySender); ok {
		return ks.SendKey(ctx, h, key) //nolint:wrapcheck // a transparent decorator
	}

	return ErrRuntimeUnavailable
}

// Stop delegates.
func (o *ObservedRuntime) Stop(ctx context.Context, h LaunchHandle) error {
	return o.inner.Stop(ctx, h) //nolint:wrapcheck // a transparent decorator
}

// Hooks is the injection this runtime applies (for previews).
func (o *ObservedRuntime) Hooks() HookInjection { return o.hooks }

// ObservedArgv is the argv rt would launch for argv: the preview calls it,
// so what the owner reads is what runs (C14).
func ObservedArgv(rt Runtime, argv []string) []string {
	if o, ok := rt.(*ObservedRuntime); ok {
		return InjectHookFlags(argv, o.hooks)
	}

	return argv
}
