package rex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
)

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

			// Of a call that ran out of time Run says only that it was killed.
			if ctx.Err() != nil {
				err = errors.Join(err, ctx.Err())
			}

			return nil, fmt.Errorf("rex %s: %w (%s)", firstArg(args), err, msg)
		}

		return stdout.Bytes(), nil
	}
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
		return "", "", "", launchError(err)
	}

	var resp struct {
		SessionID      string `json:"session_id"`
		InitialWindows []struct {
			WindowID string   `json:"window_id"`
			BlockIDs []string `json:"block_ids"`
		} `json:"initial_windows"`
	}

	if err := json.Unmarshal(out, &resp); err != nil {
		return "", "", "", &runtime.LaunchCutError{Err: fmt.Errorf("rex: decode session.create: %w", err)}
	}

	if resp.SessionID == "" || len(resp.InitialWindows) == 0 || len(resp.InitialWindows[0].BlockIDs) == 0 {
		return "", "", "", &runtime.LaunchCutError{Err: errors.New("rex: session.create returned no block_id")}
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
		return "", "", launchError(err)
	}

	var resp struct {
		WindowID string   `json:"window_id"`
		BlockIDs []string `json:"block_ids"`
	}

	if err := json.Unmarshal(out, &resp); err != nil {
		return "", "", &runtime.LaunchCutError{Err: fmt.Errorf("rex: decode session.new_window: %w", err)}
	}

	if len(resp.BlockIDs) == 0 || resp.BlockIDs[0] == "" {
		return "", "", &runtime.LaunchCutError{Err: errors.New("rex: session.new_window returned no block_id")}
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

func (r *RexRuntime) serverFor(handle runtime.LaunchHandle) string {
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

func extractRexTarget(handle runtime.LaunchHandle) (string, string, error) {
	sessionID := handle.Data["rex_session"]
	blockID := handle.Data["rex_block"]

	if sessionID == "" || blockID == "" {
		return "", "", runtime.ErrNoTarget
	}

	for _, v := range []string{sessionID, blockID} {
		if err := runtime.ValidateTarget(v); err != nil {
			return "", "", err
		}
	}

	return sessionID, blockID, nil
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

// rexRefusal is Rex's own answer that it did not do what it was asked: a client
// error, but not one that says that the caller went away or ran out of time.
var rexRefusal = regexp.MustCompile(`\(status=4(?:[1-8]\d|0[0-79]|9[0-8]) code=`)

// launchError is the failure of the call that opens the agent's pane. Only Rex's own
// refusal says that there is none.
func launchError(err error) error {
	if err = classifyRexError(err); !rexRefusal.MatchString(err.Error()) {
		return &runtime.LaunchCutError{Err: err}
	}

	return err
}

func classifyRexError(err error) error {
	if err == nil {
		return nil
	}

	if errors.Is(err, runtime.ErrRuntimeUnavailable) {
		return err
	}

	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "connect") || strings.Contains(msg, "not running") ||
		strings.Contains(msg, "no server") || strings.Contains(msg, "unavailable") ||
		strings.Contains(msg, "executable file not found") || strings.Contains(msg, "no such file") {
		return fmt.Errorf("%w: %w", runtime.ErrRuntimeUnavailable, err)
	}

	return err
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}

	return args[0]
}
