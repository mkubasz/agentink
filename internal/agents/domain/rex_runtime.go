package domain

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	// RuntimeKindRex identifies the local Rex Server adapter.
	RuntimeKindRex = "rex"

	defaultRexLaunchTimeout = 8 * time.Second
	defaultRexOpTimeout     = 5 * time.Second
	macRexRelPath           = "Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex"
	rexKeySessionID         = "session_id"
	rexKeyBlockID           = "block_id"
)

// RexRunner executes one rex CLI invocation with optional stdin JSON and returns stdout.
type RexRunner func(ctx context.Context, stdin []byte, args ...string) ([]byte, error)

// RexRuntimeOptions configures RexRuntime v1.
type RexRuntimeOptions struct {
	RexBin        string
	RexServer     string
	LaunchTimeout time.Duration
	OpTimeout     time.Duration
	Runner        RexRunner
}

// RexRuntime implements Runtime over `rex api call` (`--autostart=false`, JSON-in/out).
type RexRuntime struct {
	server        string
	launchTimeout time.Duration
	opTimeout     time.Duration
	runner        RexRunner
}

// NewRexRuntime creates a RexRuntime v1 adapter.
func NewRexRuntime(opts RexRuntimeOptions) *RexRuntime {
	lt := opts.LaunchTimeout
	if lt <= 0 {
		lt = defaultRexLaunchTimeout
	}

	ot := opts.OpTimeout
	if ot <= 0 {
		ot = defaultRexOpTimeout
	}

	runner := opts.Runner
	if runner == nil {
		bin := ResolveRexBinary(opts.RexBin)
		if bin != "" {
			runner = execRexRunner(bin)
		} else {
			runner = func(context.Context, []byte, ...string) ([]byte, error) {
				return nil, fmt.Errorf("%w: rex binary not found", ErrRuntimeUnavailable)
			}
		}
	}

	return &RexRuntime{
		server:        strings.TrimSpace(opts.RexServer),
		launchTimeout: lt,
		opTimeout:     ot,
		runner:        runner,
	}
}

// Kind returns "rex".
func (*RexRuntime) Kind() string { return RuntimeKindRex }

// Capabilities returns RexRuntime's supported capabilities.
func (*RexRuntime) Capabilities() RuntimeCapabilities {
	return RuntimeCapabilities{
		SupportsFocus:               true,
		SupportsStop:                true,
		SupportsSendInput:           true,
		SupportsInteractiveTerminal: true,
	}
}

// Launch verifies req.Cwd on disk and spawns a terminal.shell mission window
// inside session "agentink-<project>" using `rex --autostart=false api call`.
func (r *RexRuntime) Launch(ctx context.Context, req LaunchRequest) (LaunchHandle, error) {
	if err := verifyLaunchDir(req.Cwd); err != nil {
		return LaunchHandle{}, err
	}

	if err := ValidateIdempotencyKey(req.IdempotencyKey); err != nil {
		return LaunchHandle{}, err
	}

	if len(req.Command) == 0 {
		return LaunchHandle{}, fmt.Errorf("%w: empty command", ErrForbiddenFlag)
	}

	callCtx, cancel := withBoundedTimeout(ctx, r.launchTimeout)
	defer cancel()

	sessionLabel := "agentink"
	if proj := strings.TrimSpace(req.Project); proj != "" {
		sessionLabel = "agentink-" + proj
	}

	sessionID, err := r.findSessionByLabel(callCtx, sessionLabel)
	if err != nil {
		return LaunchHandle{}, err
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "mission-" + req.MissionID
	}

	if len(title) > 128 {
		title = title[:128]
	}

	cmd, env := resolveLaunchCommandAndEnv(req.Command, req.Env)
	layout := buildShellLayout(title, req.Cwd, cmd, env)

	var windowID, blockID string

	if sessionID == "" {
		sessionID, windowID, blockID, err = r.createSessionWithWindow(callCtx, sessionLabel, title, req.IdempotencyKey, layout)
	} else {
		windowID, blockID, err = r.createWindow(callCtx, sessionID, title, req.IdempotencyKey, layout)
	}

	if err != nil {
		return LaunchHandle{}, err
	}

	data := map[string]string{
		"rex_session": sessionID,
		"rex_window":  windowID,
		"rex_block":   blockID,
	}
	if r.server != "" {
		data["rex_server"] = r.server
	}

	return LaunchHandle{RuntimeKind: RuntimeKindRex, Data: data}, nil
}

// Inspect queries `block.method` with short method name `"process"` for the mission block.
func (r *RexRuntime) Inspect(ctx context.Context, handle LaunchHandle) (InspectResult, error) {
	sessionID, blockID, err := extractRexTarget(handle)
	if err != nil {
		return InspectResult{State: InspectMissing, Reason: err.Error()}, nil
	}

	callCtx, cancel := withBoundedTimeout(ctx, r.opTimeout)
	defer cancel()

	payload := map[string]any{
		rexKeySessionID: sessionID,
		rexKeyBlockID:   blockID,
		"method":        "process",
	}

	out, err := r.apiCallServer(callCtx, r.serverFor(handle), sessionID, "block.method", payload)
	if err != nil {
		if isRexNotFound(err) {
			return InspectResult{State: InspectMissing, Reason: "rex block or session closed"}, nil
		}

		return InspectResult{}, classifyRexError(err)
	}

	var resp struct {
		LastExit *struct {
			ExitCode int    `json:"exit_code"`
			Error    string `json:"error"`
		} `json:"last_exit"`
		Foreground *struct {
			Name string `json:"name"`
		} `json:"foreground"`
	}

	if err := json.Unmarshal(out, &resp); err != nil {
		return InspectResult{}, fmt.Errorf("rex: decode process output: %w", err)
	}

	if resp.LastExit != nil {
		code := resp.LastExit.ExitCode

		return InspectResult{
			State:    InspectExited,
			ExitCode: &code,
			Reason:   resp.LastExit.Error,
		}, nil
	}

	fg := ""
	if resp.Foreground != nil {
		fg = resp.Foreground.Name
	}

	return InspectResult{State: InspectRunning, Foreground: fg}, nil
}

// Focus activates the mission's block inside Rex and attempts a best-effort
// Rex.app session switch (gracefully returning a hint when Remote Control is off).
func (r *RexRuntime) Focus(ctx context.Context, handle LaunchHandle) (FocusResult, error) {
	sessionID, blockID, err := extractRexTarget(handle)
	if err != nil {
		return FocusResult{}, err
	}

	callCtx, cancel := withBoundedTimeout(ctx, r.opTimeout)
	defer cancel()

	srv := r.serverFor(handle)

	_, err = r.apiCallServer(callCtx, srv, sessionID, "session.focus_block", map[string]any{
		rexKeySessionID: sessionID,
		rexKeyBlockID:   blockID,
	})
	if err != nil {
		return FocusResult{}, classifyRexError(err)
	}

	appSwitched := r.trySelectSessionInApp(callCtx, srv, sessionID)

	res := FocusResult{Focused: true, AppSwitched: appSwitched}
	if !appSwitched {
		res.Hint = "Focused block in Rex Server; enable Rex.app Remote Control or switch to session " + sessionID + " in Rex."
	}

	return res, nil
}

// SendInput pastes text into the mission's Rex terminal block via `block.event`
// (preserving multi-line input cleanly for bracketed-paste TUIs) and presses Enter.
func (r *RexRuntime) SendInput(ctx context.Context, handle LaunchHandle, text string) error {
	normalized, err := NormalizeMissionInput(text)
	if err != nil {
		return err
	}

	sessionID, blockID, err := extractRexTarget(handle)
	if err != nil {
		return err
	}

	callCtx, cancel := withBoundedTimeout(ctx, r.opTimeout)
	defer cancel()

	srv := r.serverFor(handle)

	_, err = r.apiCallServer(callCtx, srv, sessionID, "block.event", map[string]any{
		rexKeySessionID: sessionID,
		rexKeyBlockID:   blockID,
		"event": map[string]any{
			"type": "paste",
			"payload": map[string]any{
				"text": normalized,
			},
		},
	})
	if err != nil {
		if isRexNotFound(err) {
			return fmt.Errorf("%w: rex block or session closed", ErrMissionNotActive)
		}

		return classifyRexError(err)
	}

	keyArgs := baseArgsForServer(srv, "send-key", "--session", sessionID, "--block", blockID, "enter")
	if _, err := r.runner(callCtx, nil, keyArgs...); err != nil {
		if isRexNotFound(err) {
			return fmt.Errorf("%w: rex block or session closed", ErrMissionNotActive)
		}

		return classifyRexError(err)
	}

	return nil
}

// SendKey sends a single allowlisted key press directly via `rex send-key`
// without bracketed paste or a trailing Enter (for TUI selectors such as
// Claude Code's 1/2/3/Esc permission prompt).
func (r *RexRuntime) SendKey(ctx context.Context, handle LaunchHandle, key string) error {
	normalized, err := NormalizeMissionKey(key)
	if err != nil {
		return err
	}

	sessionID, blockID, err := extractRexTarget(handle)
	if err != nil {
		return err
	}

	callCtx, cancel := withBoundedTimeout(ctx, r.opTimeout)
	defer cancel()

	srv := r.serverFor(handle)

	keyArgs := baseArgsForServer(srv, "send-key", "--session", sessionID, "--block", blockID, normalized)
	if _, err := r.runner(callCtx, nil, keyArgs...); err != nil {
		if isRexNotFound(err) {
			return fmt.Errorf("%w: rex block or session closed", ErrMissionNotActive)
		}

		return classifyRexError(err)
	}

	return nil
}

// Stop interrupts the mission's process with best-effort Ctrl+C and closes ONLY
// the mission's recorded block_id via `block.close` (never `session.kill`).
func (r *RexRuntime) Stop(ctx context.Context, handle LaunchHandle) error {
	sessionID, blockID, err := extractRexTarget(handle)
	if err != nil {
		return err
	}

	callCtx, cancel := withBoundedTimeout(ctx, r.opTimeout)
	defer cancel()

	srv := r.serverFor(handle)

	// Best-effort Ctrl+C to let the CLI flush/exit cleanly before closing its block.
	sendArgs := baseArgsForServer(srv, "send-key", "--session", sessionID, "--block", blockID, "ctrl+c")
	_, _ = r.runner(callCtx, nil, sendArgs...)

	_, err = r.apiCallServer(callCtx, srv, sessionID, "block.close", map[string]any{
		rexKeySessionID: sessionID,
		rexKeyBlockID:   blockID,
	})
	if err != nil && !isRexNotFound(err) {
		return classifyRexError(err)
	}

	return nil
}

// ResolveBlock finds the Rex session and window that own blockID so a manually
// opened coding agent inside Rex gets a full LaunchHandle (Focus/SendInput/Stop).
func (r *RexRuntime) ResolveBlock(ctx context.Context, server, sessionID, blockID string) (LaunchHandle, error) {
	blockID = strings.TrimSpace(blockID)
	sessionID = strings.TrimSpace(sessionID)
	server = strings.TrimSpace(server)

	if blockID == "" {
		return LaunchHandle{}, ErrNoTarget
	}

	if err := ValidateTarget(blockID); err != nil {
		return LaunchHandle{}, err
	}

	if sessionID != "" {
		if err := ValidateTarget(sessionID); err != nil {
			return LaunchHandle{}, err
		}

		data := map[string]string{
			"rex_session": sessionID,
			"rex_block":   blockID,
		}
		if srv := firstRexServer(server, r.server); srv != "" {
			data["rex_server"] = srv
		}

		return LaunchHandle{RuntimeKind: RuntimeKindRex, Data: data}, nil
	}

	callCtx, cancel := withBoundedTimeout(ctx, r.opTimeout)
	defer cancel()

	srv := firstRexServer(server, r.server)

	out, err := r.apiCallServer(callCtx, srv, "", "session.list", nil)
	if err != nil {
		return LaunchHandle{}, classifyRexError(err)
	}

	var listResp struct {
		Sessions []struct {
			SessionID string `json:"session_id"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(out, &listResp); err != nil {
		return LaunchHandle{}, fmt.Errorf("rex: decode session.list: %w", err)
	}

	for _, s := range listResp.Sessions {
		if s.SessionID == "" {
			continue
		}

		blkOut, err := r.apiCallServer(callCtx, srv, s.SessionID, "session.list_blocks", map[string]any{
			rexKeySessionID: s.SessionID,
		})
		if err != nil {
			continue
		}

		var blkResp struct {
			Blocks []struct {
				BlockID  string `json:"block_id"`
				WindowID string `json:"window_id"`
			} `json:"blocks"`
		}
		if json.Unmarshal(blkOut, &blkResp) != nil {
			continue
		}

		for _, b := range blkResp.Blocks {
			if b.BlockID != blockID {
				continue
			}

			data := map[string]string{
				"rex_session": s.SessionID,
				"rex_block":   blockID,
			}
			if b.WindowID != "" {
				data["rex_window"] = b.WindowID
			}

			if srv != "" {
				data["rex_server"] = srv
			}

			return LaunchHandle{RuntimeKind: RuntimeKindRex, Data: data}, nil
		}
	}

	return LaunchHandle{}, fmt.Errorf("%w: block %s not found in rex", ErrNoTarget, blockID)
}

func firstRexServer(a, b string) string {
	if s := strings.TrimSpace(a); s != "" {
		return s
	}

	return strings.TrimSpace(b)
}
