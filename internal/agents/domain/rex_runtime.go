package domain

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/redact"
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
	RexBin           string
	RexServer        string
	LaunchTimeout    time.Duration
	OpTimeout        time.Duration
	Runner           RexRunner
	ProcessInspector ProcessInspector
}

// RexRuntime implements Runtime over `rex api call` (`--autostart=false`, JSON-in/out).
type RexRuntime struct {
	server           string
	launchTimeout    time.Duration
	opTimeout        time.Duration
	runner           RexRunner
	processInspector ProcessInspector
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

	procInspector := opts.ProcessInspector

	runner := opts.Runner
	if runner == nil {
		bin := ResolveRexBinary(opts.RexBin)
		if bin != "" {
			runner = execRexRunner(bin)

			if procInspector == nil {
				procInspector = DefaultProcessInspector()
			}
		} else {
			runner = func(context.Context, []byte, ...string) ([]byte, error) {
				return nil, fmt.Errorf("%w: rex binary not found", ErrRuntimeUnavailable)
			}
		}
	}

	return &RexRuntime{
		server:           strings.TrimSpace(opts.RexServer),
		launchTimeout:    lt,
		opTimeout:        ot,
		runner:           runner,
		processInspector: procInspector,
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

	var resp rexProcessResponse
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

	return r.buildRunningInspectResult(callCtx, resp), nil
}

type rexProcessEntry struct {
	PID     int      `json:"pid"`
	PPID    int      `json:"ppid"`
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Argv    []string `json:"argv"`
}

type rexProcessResponse struct {
	PID      int `json:"pid"`
	ShellPID int `json:"shell_pid"`
	LastExit *struct {
		ExitCode int    `json:"exit_code"`
		Error    string `json:"error"`
	} `json:"last_exit"`
	Foreground *rexProcessEntry  `json:"foreground"`
	Processes  []rexProcessEntry `json:"processes"`
}

func (r *RexRuntime) buildRunningInspectResult(ctx context.Context, resp rexProcessResponse) InspectResult {
	fg, fgPID, fgCmd := extractRexForeground(resp.Foreground)

	rootPID := resp.PID
	if rootPID <= 0 {
		rootPID = resp.ShellPID
	}

	if rootPID <= 0 {
		rootPID = fgPID
	}

	now := time.Now().UTC()
	seenPIDs := map[int]bool{}
	shells, subagents := collectRexProcesses(resp.Processes, rootPID, now, seenPIDs)
	processInspected := false

	if rootPID > 0 && r.processInspector != nil {
		shells, subagents, processInspected = mergeInspectedDescendants(ctx, r.processInspector, rootPID, shells, subagents, seenPIDs)
	}

	if fg != "" && IsShellProcessName(fg) && (fgPID == 0 || !seenPIDs[fgPID]) {
		canon := CanonicalProcessName(fg)

		id := "rex-fg:" + canon
		if fgPID > 0 {
			id = fmt.Sprintf("pid:%d", fgPID)
		}

		shells = append(shells, api.MissionShellView{
			ID:        id,
			Name:      canon,
			Command:   clipShellCommand(redact.Patterns(fgCmd)),
			PID:       fgPID,
			Source:    telemetrySourceRuntime,
			StartedAt: &now,
		})
	}

	return InspectResult{
		State:            InspectRunning,
		Foreground:       fg,
		RootPID:          rootPID,
		ProcessInspected: processInspected,
		At:               now,
		Shells:           shells,
		Subagents:        subagents,
	}
}

func extractRexForeground(entry *rexProcessEntry) (name string, pid int, cmd string) {
	if entry == nil {
		return "", 0, ""
	}

	cmd = strings.TrimSpace(entry.Command)
	if cmd == "" && len(entry.Argv) > 0 {
		cmd = strings.Join(entry.Argv, " ")
	}

	return strings.TrimSpace(entry.Name), entry.PID, cmd
}

func collectRexProcesses(entries []rexProcessEntry, rootPID int, now time.Time, seenPIDs map[int]bool) ([]api.MissionShellView, []api.MissionSubagentView) {
	var (
		shells    []api.MissionShellView
		subagents []api.MissionSubagentView
	)

	for _, p := range entries {
		cmd := strings.TrimSpace(p.Command)
		if cmd == "" && len(p.Argv) > 0 {
			cmd = strings.Join(p.Argv, " ")
		}

		if isAgentInkHookProcess(cmd) {
			continue
		}

		name := CanonicalProcessName(p.Name)
		if name == "" {
			if first, _, _ := cutWhitespace(cmd); first != "" {
				name = CanonicalProcessName(first)
			}
		}

		if IsShellProcessName(name) {
			if p.PID > 0 {
				seenPIDs[p.PID] = true
			}

			id := "rex-proc:" + name
			if p.PID > 0 {
				id = fmt.Sprintf("pid:%d", p.PID)
			}

			shells = append(shells, api.MissionShellView{
				ID:        id,
				Name:      name,
				Command:   clipShellCommand(redact.Patterns(cmd)),
				PID:       p.PID,
				Source:    telemetrySourceRuntime,
				StartedAt: &now,
			})
		} else if p.PID > 0 && p.PID != rootPID && IsAgentProcessName(name) {
			subagents = append(subagents, api.MissionSubagentView{
				ID:        fmt.Sprintf("pid:%d", p.PID),
				AgentType: name,
				Source:    telemetrySourceProcess,
				StartedAt: &now,
			})
		}
	}

	return shells, subagents
}

func mergeInspectedDescendants(
	ctx context.Context,
	inspector ProcessInspector,
	rootPID int,
	shells []api.MissionShellView,
	subagents []api.MissionSubagentView,
	seenPIDs map[int]bool,
) ([]api.MissionShellView, []api.MissionSubagentView, bool) {
	osShells, osSubs, ok := inspector(ctx, rootPID)
	if !ok {
		return shells, subagents, false
	}

	for _, sh := range osShells {
		if sh.PID > 0 && seenPIDs[sh.PID] {
			continue
		}

		if sh.PID > 0 {
			seenPIDs[sh.PID] = true
		}

		shells = append(shells, sh)
	}

	if len(subagents) == 0 && len(osSubs) > 0 {
		subagents = append(subagents, osSubs...)
	}

	return shells, subagents, true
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
		return r.handleForKnownSession(server, sessionID, blockID)
	}

	callCtx, cancel := withBoundedTimeout(ctx, r.opTimeout)
	defer cancel()

	srv := firstRexServer(server, r.server)

	sessionIDs, err := r.listRexSessionIDs(callCtx, srv)
	if err != nil {
		return LaunchHandle{}, err
	}

	for _, id := range sessionIDs {
		if handle, ok := r.findBlockInSession(callCtx, srv, id, blockID); ok {
			return handle, nil
		}
	}

	return LaunchHandle{}, fmt.Errorf("%w: block %s not found in rex", ErrNoTarget, blockID)
}

// handleForKnownSession builds the handle for a block whose session is already known.
func (r *RexRuntime) handleForKnownSession(server, sessionID, blockID string) (LaunchHandle, error) {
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

// listRexSessionIDs returns the ids of the non-empty sessions `session.list` reports.
func (r *RexRuntime) listRexSessionIDs(ctx context.Context, srv string) ([]string, error) {
	out, err := r.apiCallServer(ctx, srv, "", "session.list", nil)
	if err != nil {
		return nil, classifyRexError(err)
	}

	var listResp struct {
		Sessions []struct {
			SessionID string `json:"session_id"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(out, &listResp); err != nil {
		return nil, fmt.Errorf("rex: decode session.list: %w", err)
	}

	ids := make([]string, 0, len(listResp.Sessions))

	for _, s := range listResp.Sessions {
		if s.SessionID != "" {
			ids = append(ids, s.SessionID)
		}
	}

	return ids, nil
}

// findBlockInSession looks for blockID among the blocks of one session; a session
// that cannot be listed or decoded is treated as not holding the block.
func (r *RexRuntime) findBlockInSession(ctx context.Context, srv, sessionID, blockID string) (LaunchHandle, bool) {
	blkOut, err := r.apiCallServer(ctx, srv, sessionID, "session.list_blocks", map[string]any{
		rexKeySessionID: sessionID,
	})
	if err != nil {
		return LaunchHandle{}, false
	}

	var blkResp struct {
		Blocks []struct {
			BlockID  string `json:"block_id"`
			WindowID string `json:"window_id"`
		} `json:"blocks"`
	}
	if json.Unmarshal(blkOut, &blkResp) != nil {
		return LaunchHandle{}, false
	}

	for _, b := range blkResp.Blocks {
		if b.BlockID != blockID {
			continue
		}

		data := map[string]string{
			"rex_session": sessionID,
			"rex_block":   blockID,
		}
		if b.WindowID != "" {
			data["rex_window"] = b.WindowID
		}

		if srv != "" {
			data["rex_server"] = srv
		}

		return LaunchHandle{RuntimeKind: RuntimeKindRex, Data: data}, true
	}

	return LaunchHandle{}, false
}

func firstRexServer(a, b string) string {
	if s := strings.TrimSpace(a); s != "" {
		return s
	}

	return strings.TrimSpace(b)
}
