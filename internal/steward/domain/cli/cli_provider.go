package cli

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/steward/domain/provider"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	stewardToolFenceStart = "```steward-tool"
	stewardToolFenceEnd   = "```"
	cliMaxScannerBytes    = 4 << 20 // 4 MiB NDJSON line cap
	cliStderrCap          = 1024
)

// Provider executes inference through a local AI CLI binary (Claude Code,
// Antigravity CLI, Pi CLI, Codex CLI, or generic CLI) using its own
// isolated settings directory and cheap model flags while speaking the exact
// same StewardStreamChunk protocol as HTTP API providers.
type Provider struct {
	cfg      provider.Config
	lookPath func(string) (string, error)
	workDir  string
	timeout  time.Duration
	onStdin  bool
}

// NewCLIProvider builds a local CLI streaming provider adapter.
func NewCLIProvider(cfg provider.Config, opts provider.FactoryOptions) *Provider {
	lp := opts.LookPath
	if lp == nil {
		lp = provider.DefaultLookPath
	}

	return &Provider{
		cfg:      cfg,
		lookPath: lp,
		workDir:  opts.WorkDir,
		timeout:  cmp.Or(opts.Timeout, provider.DefaultRequestTimeout),
		onStdin:  opts.PromptOnStdin,
	}
}

// ID returns the provider's registry id.
func (p *Provider) ID() string { return p.cfg.ID }

// Kind returns "cli".
func (p *Provider) Kind() string { return api.ProviderKindCLI }

// StreamChat spawns the configured local CLI in non-interactive streaming mode,
// pipes live prose deltas, and parses fenced steward-tool JSON blocks into
// normalized tool_use_start / tool_use_end events.
func (p *Provider) StreamChat(
	ctx context.Context,
	req provider.ChatRequest,
	emit func(api.StewardStreamChunk) error,
) error {
	if len(req.Messages) == 0 {
		return provider.ErrEmptyMessages
	}

	binPath, err := p.resolveBinary()
	if err != nil {
		return err
	}

	runCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	cmd := p.command(binPath, req)

	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("steward: cli stdout pipe: %w", err)
	}

	cmd.Stdout = stdoutW

	var stderr bytes.Buffer

	cmd.Stderr = &limitedWriter{w: &stderr, limit: cliStderrCap}

	if err := cmd.Start(); err != nil {
		_ = stdoutR.Close()
		_ = stdoutW.Close()

		return fmt.Errorf("%w: start %s: %w", provider.ErrUpstreamFailed, p.cfg.Binary, err)
	}

	_ = stdoutW.Close()

	defer func() { _ = stdoutR.Close() }()

	pid := cmd.Process.Pid
	waitDone := make(chan error, 1)
	exited := make(chan struct{})

	go func() {
		waitDone <- cmd.Wait()

		close(exited)
	}()

	stopWatch := make(chan struct{})
	watchDone := make(chan struct{})

	go func() {
		defer close(watchDone)

		select {
		case <-runCtx.Done():
			terminateProcessGroup(pid, nil, exited, defaultProcessTeardownGrace)
		case <-stopWatch:
		}
	}()

	parseErr := p.consumeCLIStream(stdoutR, emit)

	close(stopWatch)
	<-watchDone

	var waitErr error

	select {
	case <-exited:
		waitErr = <-waitDone
	default:
		terminateProcessGroup(pid, nil, exited, defaultProcessTeardownGrace)

		waitErr = <-waitDone
	}

	if runCtx.Err() != nil {
		return runCtx.Err()
	}

	if parseErr != nil {
		return parseErr
	}

	if waitErr != nil {
		errText := strings.TrimSpace(stderr.String())
		if errText == "" {
			errText = waitErr.Error()
		}

		return fmt.Errorf("%w: %s exited: %s", provider.ErrUpstreamFailed, p.cfg.Binary, errText)
	}

	return emit(api.StewardStreamChunk{Type: provider.ChunkDone, SessionMode: provider.SessionModeOneshot})
}

// command is the program with its prompt, given on stdin or as an argument.
func (p *Provider) command(binPath string, req provider.ChatRequest) *exec.Cmd {
	var (
		args  []string
		stdin io.Reader
	)

	prompt := BuildCLIPromptEnvelope(req)
	if p.takesStdin() {
		args, stdin = p.buildStdinArgs(req), strings.NewReader(prompt)
	} else {
		args = p.buildArgs(req, prompt)
	}

	cmd := exec.CommandContext(context.Background(), binPath, args...) //nolint:gosec // operator-configured local CLI binary; lifecycle managed via -pgid teardown
	prepareProcessGroup(cmd)

	cmd.Dir, cmd.Env, cmd.Stdin = p.workDir, p.buildEnv(), stdin

	return cmd
}

// TestConnection verifies the CLI binary (and optional live ping).
func (p *Provider) TestConnection(ctx context.Context, model string, ping bool) provider.TestResult {
	start := time.Now()

	effModel := strings.TrimSpace(model)
	if effModel == "" {
		effModel = p.cfg.Model
	}

	binPath, err := p.resolveBinary()
	if err != nil {
		return provider.TestResult{OK: false, Model: effModel, LatencyMS: time.Since(start).Milliseconds(), Message: err.Error()}
	}

	if !ping {
		cfgHint := describeConfigDir(p.cfg.ConfigDir)

		return provider.TestResult{
			OK:        true,
			Model:     effModel,
			LatencyMS: time.Since(start).Milliseconds(),
			Message:   fmt.Sprintf("Binary ready: %s (model %s)%s", binPath, effModel, cfgHint),
		}
	}

	return p.pingCLI(ctx, effModel, start)
}

func describeConfigDir(raw string) string {
	dir := expandHomeDir(raw)
	if dir == "" {
		return ""
	}

	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		return " · config dir OK"
	}

	return " · config dir not created yet (" + raw + ")"
}

func (p *Provider) pingCLI(ctx context.Context, model string, start time.Time) provider.TestResult {
	tctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	var got strings.Builder

	err := p.StreamChat(tctx, provider.ChatRequest{
		Model:        model,
		Effort:       p.cfg.Effort,
		SystemPrompt: "Reply with only: OK",
		Messages:     []api.StewardMessage{{Role: provider.RoleUser, Content: "Reply with OK"}},
	}, func(ch api.StewardStreamChunk) error {
		if ch.Type == provider.ChunkTextDelta {
			got.WriteString(ch.Text)
		}

		return nil
	})
	if err != nil {
		return provider.TestResult{OK: false, Model: model, LatencyMS: time.Since(start).Milliseconds(), Message: err.Error()}
	}

	preview := strings.TrimSpace(got.String())
	if len(preview) > 80 {
		preview = preview[:80] + "…"
	}

	return provider.TestResult{
		OK:        true,
		Model:     model,
		LatencyMS: time.Since(start).Milliseconds(),
		Message:   fmt.Sprintf("Live CLI reply (%s): %q", model, preview),
	}
}

func (p *Provider) resolveBinary() (string, error) {
	bin := strings.TrimSpace(p.cfg.Binary)
	if bin == "" {
		return "", fmt.Errorf("%w: %s", provider.ErrMissingBinary, p.cfg.ID)
	}

	resolved, err := p.lookPath(bin)
	if err != nil {
		return "", fmt.Errorf("%w: %q not found on PATH", provider.ErrMissingBinary, bin)
	}

	return resolved, nil
}

type limitedWriter struct {
	w     io.Writer
	limit int
	n     int
}

func (lw *limitedWriter) Write(p []byte) (int, error) {
	if lw.n >= lw.limit {
		return len(p), nil
	}

	remain := lw.limit - lw.n

	chunk := p
	if len(chunk) > remain {
		chunk = chunk[:remain]
	}

	written, err := lw.w.Write(chunk)
	lw.n += written

	if err != nil {
		return written, err
	}

	return len(p), nil
}
