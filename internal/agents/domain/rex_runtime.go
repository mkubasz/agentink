package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

// ResolveRexBinary resolves the rex CLI binary path ("auto" searches PATH and macOS bundle).
func ResolveRexBinary(spec string) string {
	switch strings.TrimSpace(spec) {
	case "", "off":
		return ""
	case "auto":
		if p, err := exec.LookPath("rex"); err == nil {
			return p
		}

		if home, err := os.UserHomeDir(); err == nil {
			candidate := filepath.Join(home, macRexRelPath)
			if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
				return candidate
			}
		}

		return ""
	default:
		if p, err := exec.LookPath(spec); err == nil {
			return p
		}

		if st, err := os.Stat(spec); err == nil && !st.IsDir() {
			return spec
		}

		return ""
	}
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

func execRexRunner(bin string) RexRunner {
	return func(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // operator-configured rex binary

		if len(stdin) > 0 {
			cmd.Stdin = bytes.NewReader(stdin)
		}

		var stdout, stderr bytes.Buffer

		cmd.Stdout = &stdout
		cmd.Stderr = &stderr

		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = strings.TrimSpace(stdout.String())
			}

			return nil, fmt.Errorf("rex %s: %w (%s)", firstArg(args), err, msg)
		}

		return stdout.Bytes(), nil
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

var allowedMissionKeys = map[string]string{
	"1":      "1",
	"2":      "2",
	"3":      "3",
	"4":      "4",
	"5":      "5",
	"6":      "6",
	"7":      "7",
	"8":      "8",
	"9":      "9",
	"y":      "y",
	"n":      "n",
	"enter":  "enter",
	"esc":    "escape",
	"escape": "escape",
	"up":     "up",
	"down":   "down",
	"left":   "left",
	"right":  "right",
	"tab":    "tab",
	"space":  "space",
}

// NormalizeMissionKey validates and canonicalizes a single interactive TUI key
// name against the safe allowlist for `rex send-key`.
func NormalizeMissionKey(key string) (string, error) {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return "", ErrEmptyPrompt
	}

	canon, ok := allowedMissionKeys[k]
	if !ok {
		return "", fmt.Errorf("%w: unsupported key %q", ErrForbiddenFlag, key)
	}

	return canon, nil
}

// NormalizeMissionInput normalizes line endings and validates a chat message
// sent to an active interactive mission.
func NormalizeMissionInput(text string) (string, error) {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	if strings.TrimSpace(normalized) == "" {
		return "", ErrEmptyPrompt
	}

	if len(normalized) > MaxPromptBytes {
		return "", fmt.Errorf("%w: got %d bytes", ErrPromptTooLarge, len(normalized))
	}

	if strings.ContainsRune(normalized, '\x00') {
		return "", fmt.Errorf("%w: NUL byte in mission input", ErrForbiddenFlag)
	}

	return normalized, nil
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

func (r *RexRuntime) findSessionByLabel(ctx context.Context, label string) (string, error) {
	out, err := r.apiCall(ctx, "", "session.list", nil)
	if err != nil {
		return "", classifyRexError(err)
	}

	var resp struct {
		Sessions []struct {
			SessionID string `json:"session_id"`
			Label     string `json:"label"`
		} `json:"sessions"`
	}

	if err := json.Unmarshal(out, &resp); err != nil {
		return "", fmt.Errorf("rex: decode session.list: %w", err)
	}

	for _, s := range resp.Sessions {
		if s.Label == label {
			return s.SessionID, nil
		}
	}

	return "", nil
}

func (r *RexRuntime) createSessionWithWindow(ctx context.Context, label, windowLabel, idempKey string, layout map[string]any) (string, string, string, error) {
	body := map[string]any{
		"label": label,
		"initial_windows": []map[string]any{
			{
				"window_label": windowLabel,
				"layout":       layout,
			},
		},
	}
	if idempKey != "" {
		body["idempotency_key"] = idempKey
	}

	out, err := r.apiCall(ctx, "", "session.create", body)
	if err != nil {
		return "", "", "", classifyRexError(err)
	}

	var resp struct {
		SessionID      string `json:"session_id"`
		InitialWindows []struct {
			WindowID string   `json:"window_id"`
			BlockIDs []string `json:"block_ids"`
		} `json:"initial_windows"`
	}

	if err := json.Unmarshal(out, &resp); err != nil {
		return "", "", "", fmt.Errorf("rex: decode session.create: %w", err)
	}

	if resp.SessionID == "" || len(resp.InitialWindows) == 0 || len(resp.InitialWindows[0].BlockIDs) == 0 {
		return "", "", "", errors.New("rex: session.create returned no block_id")
	}

	return resp.SessionID, resp.InitialWindows[0].WindowID, resp.InitialWindows[0].BlockIDs[0], nil
}

func (r *RexRuntime) createWindow(ctx context.Context, sessionID, windowLabel, idempKey string, layout map[string]any) (string, string, error) {
	body := map[string]any{
		rexKeySessionID: sessionID,
		"window_label":  windowLabel,
		"focus":         true,
		"layout":        layout,
	}
	if idempKey != "" {
		body["idempotency_key"] = idempKey
	}

	out, err := r.apiCall(ctx, sessionID, "session.new_window", body)
	if err != nil {
		return "", "", classifyRexError(err)
	}

	var resp struct {
		WindowID string   `json:"window_id"`
		BlockIDs []string `json:"block_ids"`
	}

	if err := json.Unmarshal(out, &resp); err != nil {
		return "", "", fmt.Errorf("rex: decode session.new_window: %w", err)
	}

	if len(resp.BlockIDs) == 0 || resp.BlockIDs[0] == "" {
		return "", "", errors.New("rex: session.new_window returned no block_id")
	}

	return resp.WindowID, resp.BlockIDs[0], nil
}

func (r *RexRuntime) trySelectSessionInApp(ctx context.Context, server, sessionID string) bool {
	out, err := r.apiCallServer(ctx, server, "", "client.list", map[string]any{"kinds": []string{"app"}})
	if err != nil {
		return false
	}

	var resp struct {
		Clients []struct {
			ClientID        string `json:"client_id"`
			ConnectionState string `json:"connection_state"`
		} `json:"clients"`
	}

	if err := json.Unmarshal(out, &resp); err != nil || len(resp.Clients) == 0 {
		return false
	}

	for _, cl := range resp.Clients {
		if cl.ClientID == "" || cl.ConnectionState == "lost" {
			continue
		}

		_, err := r.apiCallServer(ctx, server, "", "client.perform", map[string]any{
			"client_id":     cl.ClientID,
			"action":        "session.select",
			rexKeySessionID: sessionID,
			"origin":        "api",
			"timeout_ms":    2000,
		})
		if err == nil {
			return true
		}
	}

	return false
}

func (r *RexRuntime) serverFor(handle LaunchHandle) string {
	if s := strings.TrimSpace(handle.Data["rex_server"]); s != "" {
		return s
	}

	return r.server
}

func (r *RexRuntime) apiCall(ctx context.Context, sessionID, method string, payload map[string]any) ([]byte, error) {
	return r.apiCallServer(ctx, r.server, sessionID, method, payload)
}

func (r *RexRuntime) apiCallServer(ctx context.Context, server, sessionID, method string, payload map[string]any) ([]byte, error) {
	args := baseArgsForServer(server, "api", "call")
	if sessionID != "" {
		args = append(args, "--session", sessionID)
	}

	args = append(args, method)

	var stdin []byte

	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("rex: marshal %s: %w", method, err)
		}

		stdin = raw

		args = append(args, "-")
	}

	return r.runner(ctx, stdin, args...)
}

func baseArgsForServer(server string, sub ...string) []string {
	args := make([]string, 0, len(sub)+4)
	args = append(args, "--autostart=false")

	if server != "" {
		args = append(args, "--server", server)
	}

	args = append(args, sub...)

	return args
}

func buildShellLayout(label, cwd string, command []string, env map[string]string) map[string]any {
	opts := map[string]any{
		"command": command,
		"cwd":     cwd,
		"exit": map[string]any{
			"on_completion": false,
		},
	}
	if len(env) > 0 {
		opts["env"] = env
	}

	return map[string]any{
		"block": map[string]any{
			"flavor":  "com.superlogical.terminal.shell",
			"label":   label,
			"options": opts,
		},
	}
}

// resolveLaunchCommandAndEnv resolves a bare agent binary name (e.g. "agy" or
// "claude") to an absolute path and ensures PATH includes standard user/Homebrew
// locations so GUI-launched Rex Server.app does not fail with exit status 127.
func resolveLaunchCommandAndEnv(command []string, env map[string]string) ([]string, map[string]string) {
	cmd := append([]string(nil), command...)
	if len(cmd) > 0 && !strings.ContainsRune(cmd[0], os.PathSeparator) {
		if resolved := resolveAgentBinary(cmd[0]); resolved != "" {
			cmd[0] = resolved
		}
	}

	outEnv := make(map[string]string, len(env)+1)
	for k, v := range env {
		outEnv[k] = v
	}

	if strings.TrimSpace(outEnv["PATH"]) == "" {
		var extraDir string
		if len(cmd) > 0 && filepath.IsAbs(cmd[0]) {
			extraDir = filepath.Dir(cmd[0])
		}

		if p := buildLaunchPATH(extraDir); p != "" {
			outEnv["PATH"] = p
		}
	}

	return cmd, outEnv
}

func resolveAgentBinary(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}

	var candidates []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".local", "bin", name),
			filepath.Join(home, ".claude", "local", name),
		)
	}

	candidates = append(candidates,
		filepath.Join("/opt/homebrew/bin", name),
		filepath.Join("/usr/local/bin", name),
	)

	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return c
		}
	}

	return ""
}

func buildLaunchPATH(extraDir string) string {
	seen := map[string]struct{}{}
	parts := make([]string, 0, 12)
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return
		}

		if _, ok := seen[dir]; ok {
			return
		}

		seen[dir] = struct{}{}
		parts = append(parts, dir)
	}

	add(extraDir)
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		add(p)
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add(filepath.Join(home, ".local", "bin"))
		add(filepath.Join(home, ".claude", "local"))
	}

	add("/opt/homebrew/bin")
	add("/usr/local/bin")
	add("/usr/bin")
	add("/bin")
	add("/usr/sbin")
	add("/sbin")

	return strings.Join(parts, string(os.PathListSeparator))
}

func verifyLaunchDir(cwd string) error {
	if strings.TrimSpace(cwd) == "" {
		return ErrInvalidCwd
	}

	st, err := os.Stat(cwd)
	if err != nil || !st.IsDir() {
		return fmt.Errorf("%w: %q", ErrInvalidCwd, cwd)
	}

	return nil
}

func extractRexTarget(handle LaunchHandle) (string, string, error) {
	sessionID := handle.Data["rex_session"]
	blockID := handle.Data["rex_block"]

	if sessionID == "" || blockID == "" {
		return "", "", ErrNoTarget
	}

	for _, v := range []string{sessionID, blockID} {
		if err := ValidateTarget(v); err != nil {
			return "", "", err
		}
	}

	return sessionID, blockID, nil
}

func withBoundedTimeout(ctx context.Context, maxDur time.Duration) (context.Context, context.CancelFunc) {
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) <= maxDur {
		return context.WithCancel(ctx)
	}

	return context.WithTimeout(ctx, maxDur)
}

func isRexNotFound(err error) bool {
	if err == nil {
		return false
	}

	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "method_not_found") || strings.Contains(msg, "method not found") {
		return false
	}

	if strings.Contains(msg, "session target") && strings.Contains(msg, "not found") {
		return true
	}

	notFoundSignals := [...]string{
		"code=not_found",
		"session_not_found",
		"block_not_found",
		"error: not_found",
		"block not found",
		"session not found",
		"no such session",
	}

	for _, sig := range notFoundSignals {
		if strings.Contains(msg, sig) {
			return true
		}
	}

	return false
}

func classifyRexError(err error) error {
	if err == nil {
		return nil
	}

	if errors.Is(err, ErrRuntimeUnavailable) {
		return err
	}

	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "connect") || strings.Contains(msg, "not running") ||
		strings.Contains(msg, "no server") || strings.Contains(msg, "unavailable") ||
		strings.Contains(msg, "executable file not found") || strings.Contains(msg, "no such file") {
		return fmt.Errorf("%w: %w", ErrRuntimeUnavailable, err)
	}

	return err
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}

	return args[0]
}
