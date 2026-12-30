package runtime

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Mission & runtime validation sentinel errors.
var (
	ErrRuntimeUnavailable              = errors.New("agents: runtime unavailable")
	ErrUnsupportedOp                   = errors.New("agents: runtime operation not supported")
	ErrInvalidCwd                      = errors.New("agents: project working directory does not exist or is not a directory")
	ErrUnknownProfile                  = errors.New("agents: unknown agent profile")
	ErrInvalidProfileCfg               = errors.New("agents: invalid profiles configuration")
	ErrInvalidSkillsCfg                = errors.New("agents: invalid skills configuration")
	ErrForbiddenFlag                   = errors.New("agents: forbidden CLI flag or argument")
	ErrPromptTooLarge                  = errors.New("agents: mission prompt exceeds 16384 bytes")
	ErrEmptyPrompt                     = errors.New("agents: mission prompt must not be empty")
	ErrBadIdempotencyKey               = errors.New("agents: idempotency_key must be <= 128 bytes without control characters")
	ErrMissionNotFound                 = errors.New("agents: mission not found")
	ErrMissionNotActive                = errors.New("agents: mission is not active")
	ErrMissionAlreadyActive            = errors.New("agents: mission is already active")
	ErrMissionTerminal                 = errors.New("agents: mission already in terminal state")
	ErrMissionNotWaiting               = errors.New("agents: the mission does not wait in the queue any more")
	ErrEmptyRequeue                    = errors.New("agents: say one thing about the waiting mission: share_folder or worktree")
	ErrEndUnconfirmed                  = errors.New("agents: the mission's agent may still run: close its window and free the folder first")
	ErrLaunchUnanswered                = errors.New("agents: Rex has not answered the mission's launch yet: try again in a moment")
	ErrEndConfirmed                    = errors.New("agents: the mission does not hold its folder: its agent's end is known, or it has not ended")
	ErrMaxActiveMissions               = errors.New("agents: active mission limit reached")
	ErrLaunchDisabled                  = errors.New("agents: live agent launch is disabled (start agentinkd with --enable-agent-launch)")
	ErrAutoExitRequiresSkipPermissions = errors.New("agents: auto_exit requires skip_permissions on agy and claude")
)

// Capabilities reports which optional lifecycle operations a Runtime supports.
type Capabilities struct {
	SupportsFocus               bool
	SupportsStop                bool
	SupportsSendInput           bool
	SupportsInteractiveTerminal bool
	SupportsResume              bool
	SupportsStreaming           bool
}

// RunBudget bounds autonomous turns, tokens, and wall-clock execution for
// API/MCP runtimes (inspired by openai-agents-go MaxTurns / RunConfig).
type RunBudget struct {
	MaxTurns  int           `json:"max_turns,omitempty"`
	MaxTokens int           `json:"max_tokens,omitempty"`
	Timeout   time.Duration `json:"timeout,omitempty"`
}

// RunTrace records compact execution telemetry for a completed or failed run
// without requiring an external tracing stack up front.
type RunTrace struct {
	TraceID    string   `json:"trace_id,omitempty"`
	Turns      int      `json:"turns,omitempty"`
	ToolCalls  int      `json:"tool_calls,omitempty"`
	TokensIn   int      `json:"tokens_in,omitempty"`
	TokensOut  int      `json:"tokens_out,omitempty"`
	Handoffs   []string `json:"handoffs,omitempty"`
	DurationMS int64    `json:"duration_ms,omitempty"`
}

// LaunchRequest is the runtime-neutral input passed to Runtime.Launch.
type LaunchRequest struct {
	MissionID      string
	Project        string
	Cwd            string
	IdempotencyKey string
	Command        []string
	Env            map[string]string
	Title          string
	Budget         *RunBudget
}

// LaunchHandle is the opaque runtime-neutral identifier returned by Launch and
// persisted inside MissionRunning events so Inspect/Focus/Stop work across restarts.
type LaunchHandle struct {
	RuntimeKind string            `json:"runtime_kind"`
	Data        map[string]string `json:"data,omitempty"`
}

// Clone returns a shallow copy of h with an independent Data map.
func (h LaunchHandle) Clone() LaunchHandle {
	out := LaunchHandle{RuntimeKind: h.RuntimeKind}
	if len(h.Data) > 0 {
		out.Data = make(map[string]string, len(h.Data))
		maps.Copy(out.Data, h.Data)
	}

	return out
}

// LaunchCutError is a launch whose answer was lost: the runtime was asked for the
// pane, and nobody knows whether the agent runs in it.
type LaunchCutError struct{ Err error }

func (e *LaunchCutError) Error() string { return e.Err.Error() }

func (e *LaunchCutError) Unwrap() error { return e.Err }

// InspectState summarizes the current execution state of a launched mission.
type InspectState string

// InspectState values returned by Runtime.Inspect.
const (
	InspectRunning InspectState = "running"
	InspectExited  InspectState = "exited"
	InspectMissing InspectState = "missing"
	// InspectUnknown is the answer about a mission on another machine: it changes
	// nothing, since that machine reports the state itself.
	InspectUnknown InspectState = "unknown"
)

// InspectResult is returned by Runtime.Inspect.
type InspectResult struct {
	State            InspectState
	ExitCode         *int
	Foreground       string
	RootPID          int
	ProcessInspected bool
	At               time.Time
	Shells           []api.MissionShellView
	Subagents        []api.MissionSubagentView
	Reason           string
	Trace            *RunTrace
	// Child is the process the pane started, as Rex names it. A pane is not the
	// program: Rex brings a pane back after a restart with an idle shell in it.
	Child *InspectChild
}

// InspectSaysOver reports whether an answer is the word that no agent runs in the
// pane any more.
func InspectSaysOver(res InspectResult) bool {
	return res.State == InspectMissing || res.State == InspectExited
}

// InspectChild is the process a pane started: Rex's `child`.
type InspectChild struct {
	PID    int
	Name   string
	Path   string
	Argv0  string
	Script string
}

// FocusResult is returned by Runtime.Focus.
type FocusResult struct {
	Focused     bool
	AppSwitched bool
	Hint        string
}

// Runtime is the runtime-neutral adapter interface for executing and observing
// missions (ADR 0013). v1 ships RexRuntime ("rex"); future API/MCP runtimes
// implement the same interface without altering mission events or UI.
type Runtime interface {
	Kind() string
	Capabilities() Capabilities
	// Launch answers with a LaunchCutError when the agent may run all the same. Any
	// other error says that none was started.
	Launch(ctx context.Context, req LaunchRequest) (LaunchHandle, error)
	Inspect(ctx context.Context, handle LaunchHandle) (InspectResult, error)
	Focus(ctx context.Context, handle LaunchHandle) (FocusResult, error)
	SendInput(ctx context.Context, handle LaunchHandle, text string) error
	Stop(ctx context.Context, handle LaunchHandle) error
}

// ErrPaneUnsure is FindPane's answer when a live pane carries the launch's label but
// Rex names no directory for its program, or one that is not there: it may be the
// agent, so nothing may call the mission stopped. The error names the pane.
var ErrPaneUnsure = errors.New("rex has a live pane with the agent's label and cannot say where its program runs")

// PaneFinder is a Runtime that can find the pane of a launch whose answer was
// lost, so that a Stop can close it rather than guess (ADR 0022).
type PaneFinder interface {
	FindPane(ctx context.Context, req LaunchRequest, others OtherPanes) (LaunchHandle, bool, error)
}

// OtherPanes is what the caller knows of its other missions, live or ended: none of
// their panes is the one looked for, and a program in one of their directories is
// theirs.
type OtherPanes struct {
	Handles []LaunchHandle
	Dirs    []string
}

// RuntimeKindExternal identifies a coding agent session registered from outside
// AgentInk's own launcher (e.g. a plain terminal without a Rex handle).
const RuntimeKindExternal = "external"

// Answerer is an optional Runtime extension that asks the runtime for a sign of life.
// One without it is there whenever the hub is.
type Answerer interface {
	Answers(ctx context.Context) error
}

// KeySender is an optional Runtime extension that sends a single allowlisted
// terminal key press (e.g. "1", "2", "3", "escape") without bracketed paste or
// a trailing Enter, for interactive TUI menus such as Claude Code permission prompts.
type KeySender interface {
	SendKey(ctx context.Context, handle LaunchHandle, key string) error
}

// BlockResolver is an optional Runtime extension that resolves a Rex block ID
// (e.g. from REX_BLOCK in a manually opened terminal pane) into its full LaunchHandle.
type BlockResolver interface {
	ResolveBlock(ctx context.Context, server, sessionID, blockID string) (LaunchHandle, error)
}

// KeyEscape is the canonical name of the Escape key a mission may be sent.
const KeyEscape = "escape"

// WithBoundedTimeout bounds ctx by maxDur unless its own deadline is sooner.
func WithBoundedTimeout(ctx context.Context, maxDur time.Duration) (context.Context, context.CancelFunc) {
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) <= maxDur {
		return context.WithCancel(ctx)
	}

	return context.WithTimeout(ctx, maxDur)
}
