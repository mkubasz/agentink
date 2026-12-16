package manage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/scout/domain"
)

const (
	sandboxDockerBuildTimeout = 5 * time.Minute
	sandboxCreateTimeout      = 2 * time.Minute
	sandboxStopTimeout        = 20 * time.Second
	sandboxUploadTimeout      = 15 * time.Second
	sandboxReadyPollTimeout   = 35 * time.Second
	sandboxReadyPollInterval  = 500 * time.Millisecond
	marimoProbeTimeout        = 350 * time.Millisecond
	maxRunnerErrBytes         = 400
)

type cmdExecutor func(ctx context.Context, name string, args ...string) ([]byte, error)

// OpenShellSandboxRunnerOptions configures OpenShellSandboxRunner.
type OpenShellSandboxRunnerOptions struct {
	LookPath    func(string) (string, error)
	Exec        cmdExecutor
	ProbeClient *http.Client
	Now         func() time.Time
	PollTimeout time.Duration
	PollEvery   time.Duration
}

type expeditionRunnerEntry struct {
	state       string
	errMsg      string
	updatedAt   time.Time
	cancelStart context.CancelFunc
}

// OpenShellSandboxRunner runs Marimo strictly inside an isolated NVIDIA
// OpenShell + Docker container (ADR 0015) and never directly on the host.
type OpenShellSandboxRunner struct {
	lookPath    func(string) (string, error)
	execCmd     cmdExecutor
	probeClient *http.Client
	probeSem    chan struct{}
	now         func() time.Time
	pollTimeout time.Duration
	pollEvery   time.Duration

	rootCtx   context.Context //nolint:containedctx // runner owns lifecycle context cancelled in Close
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	closeOnce sync.Once

	mu      sync.Mutex
	entries map[string]*expeditionRunnerEntry
}

// NewOpenShellSandboxRunner constructs a lifecycle-managed OpenShell sandbox runner.
func NewOpenShellSandboxRunner(opts OpenShellSandboxRunnerOptions) *OpenShellSandboxRunner {
	lookPath := opts.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}

	execFn := opts.Exec
	if execFn == nil {
		execFn = defaultExecCmd
	}

	probeClient := opts.ProbeClient
	if probeClient == nil {
		tr := &http.Transport{
			Proxy:                 nil,
			DisableKeepAlives:     true,
			ResponseHeaderTimeout: marimoProbeTimeout,
		}
		probeClient = &http.Client{
			Timeout:   marimoProbeTimeout,
			Transport: tr,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}

	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	pollTimeout := opts.PollTimeout
	if pollTimeout <= 0 {
		pollTimeout = sandboxReadyPollTimeout
	}

	pollEvery := opts.PollEvery
	if pollEvery <= 0 {
		pollEvery = sandboxReadyPollInterval
	}

	ctx, cancel := context.WithCancel(context.Background())

	return &OpenShellSandboxRunner{
		lookPath:    lookPath,
		execCmd:     execFn,
		probeClient: probeClient,
		probeSem:    make(chan struct{}, 1),
		now:         nowFn,
		pollTimeout: pollTimeout,
		pollEvery:   pollEvery,
		rootCtx:     ctx,
		cancel:      cancel,
		entries:     make(map[string]*expeditionRunnerEntry),
	}
}

func defaultExecCmd(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // invokes fixed docker/openshell binaries with validated args

	var buf bytes.Buffer

	cmd.Stdout = &buf
	cmd.Stderr = &buf

	err := cmd.Run()

	return buf.Bytes(), err
}

// Start builds the sandbox Docker image and launches Marimo inside an isolated
// NVIDIA OpenShell container asynchronously under the runner's lifecycle.
func (r *OpenShellSandboxRunner) Start(_ context.Context, expID string, cfg api.ScoutSandboxConfig) (domain.SandboxRunnerState, error) {
	if _, err := r.lookPath("docker"); err != nil {
		return domain.SandboxRunnerState{}, fmt.Errorf("%w: docker not found in PATH", domain.ErrSandboxRuntimeMissing)
	}

	if _, err := r.lookPath("openshell"); err != nil {
		return domain.SandboxRunnerState{}, fmt.Errorf("%w: openshell not found in PATH", domain.ErrSandboxRuntimeMissing)
	}

	if strings.TrimSpace(cfg.WorkspaceDir) == "" || strings.TrimSpace(cfg.SandboxName) == "" {
		return domain.SandboxRunnerState{}, domain.ErrSandboxNotInitialized
	}

	r.mu.Lock()
	if cur, ok := r.entries[expID]; ok && cur.state == domain.SandboxRunnerStarting {
		snap := snapshotEntry(cur)
		r.mu.Unlock()

		return snap, nil
	}

	if r.rootCtx.Err() != nil {
		r.mu.Unlock()

		return domain.SandboxRunnerState{}, errors.New("scout: sandbox runner is shutting down")
	}

	startCtx, cancelStart := context.WithCancel(r.rootCtx)
	now := r.now().UTC()
	entry := &expeditionRunnerEntry{
		state:       domain.SandboxRunnerStarting,
		updatedAt:   now,
		cancelStart: cancelStart,
	}
	r.entries[expID] = entry
	snap := snapshotEntry(entry)

	r.wg.Add(1)
	r.mu.Unlock()

	go func() {
		defer r.wg.Done()
		defer cancelStart()

		r.runStartPipeline(startCtx, expID, cfg)
	}()

	return snap, nil
}

func (r *OpenShellSandboxRunner) runStartPipeline(ctx context.Context, expID string, cfg api.ScoutSandboxConfig) {
	port := normalizedPort(cfg.MarimoPort)
	portStr := strconv.Itoa(port)
	name := cfg.SandboxName

	imageTag := cfg.ImageTag
	if imageTag == "" {
		imageTag = "agentink/" + name + ":latest"
	}

	buildCtx, cancelBuild := context.WithTimeout(ctx, sandboxDockerBuildTimeout)
	out, err := r.execCmd(buildCtx, "docker", "build", "-t", imageTag, cfg.WorkspaceDir)

	cancelBuild()

	if err != nil {
		r.setFailure(ctx, expID, "docker build failed", out, err)

		return
	}

	createCtx, cancelCreate := context.WithTimeout(ctx, sandboxCreateTimeout)
	createArgs := []string{
		"sandbox", "create",
		"--detach",
		"--name", name,
		"--from", imageTag,
		"--policy", cfg.PolicyPath,
		"--forward", portStr,
		"--",
		"marimo", "edit",
		"--headless",
		"--host", "0.0.0.0",
		"--port", portStr,
		"--no-token",
		"--watch",
		"--skip-update-check",
		"/sandbox/notebooks/research_lab.py",
	}
	out, err = r.execCmd(createCtx, "openshell", createArgs...)

	cancelCreate()

	if err != nil {
		if !isAlreadyExistsOutput(out, err) {
			r.setFailure(ctx, expID, "openshell sandbox create failed", out, err)

			return
		}

		// Sandbox already exists: restart it and ensure port forwarding + latest notebook are synced.
		if restartErr := r.restartExistingSandbox(ctx, cfg, name, portStr); restartErr != nil {
			r.setFailure(ctx, expID, "openshell sandbox restart failed", nil, restartErr)

			return
		}
	}

	if err := r.waitUntilReachable(ctx, port); err != nil {
		r.setFailure(ctx, expID, "Marimo did not respond on 127.0.0.1:"+portStr, nil, err)

		return
	}

	r.setState(expID, domain.SandboxRunnerRunning, "")
}

func (r *OpenShellSandboxRunner) restartExistingSandbox(ctx context.Context, cfg api.ScoutSandboxConfig, name, portStr string) error {
	startCtx, cancel := context.WithTimeout(ctx, sandboxCreateTimeout)
	out, err := r.execCmd(startCtx, "openshell", "sandbox", "start", name)

	cancel()

	if err != nil && !strings.Contains(strings.ToLower(string(out)), "already running") {
		return fmt.Errorf("%s: %w", clipRunnerText(out, err), err)
	}

	fwdCtx, cancelFwd := context.WithTimeout(ctx, sandboxStopTimeout)
	_, _ = r.execCmd(fwdCtx, "openshell", "forward", "start", portStr, name)

	cancelFwd()

	if cfg.NotebookPath != "" {
		upCtx, cancelUp := context.WithTimeout(ctx, sandboxUploadTimeout)
		_, _ = r.execCmd(upCtx, "openshell", "sandbox", "upload", "--no-git-ignore", name, cfg.NotebookPath, "/sandbox/notebooks/research_lab.py")

		cancelUp()
	}

	return nil
}

func (r *OpenShellSandboxRunner) waitUntilReachable(ctx context.Context, port int) error {
	deadline := time.NewTimer(r.pollTimeout)
	defer deadline.Stop()

	ticker := time.NewTicker(r.pollEvery)
	defer ticker.Stop()

	for {
		if ok, _ := r.ProbeMarimo(ctx, port); ok {
			return nil
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("timed out after %s waiting for Marimo", r.pollTimeout)
		case <-ticker.C:
		}
	}
}

// Stop cancels any in-flight start and stops the OpenShell port forward and sandbox.
func (r *OpenShellSandboxRunner) Stop(ctx context.Context, expID string, cfg api.ScoutSandboxConfig) (domain.SandboxRunnerState, error) {
	if _, err := r.lookPath("openshell"); err != nil {
		return domain.SandboxRunnerState{}, fmt.Errorf("%w: openshell not found in PATH", domain.ErrSandboxRuntimeMissing)
	}

	r.mu.Lock()
	if cur, ok := r.entries[expID]; ok && cur.cancelStart != nil {
		cur.cancelStart()
	}
	r.mu.Unlock()

	r.setState(expID, domain.SandboxRunnerStopping, "")

	portStr := strconv.Itoa(normalizedPort(cfg.MarimoPort))

	fwdCtx, cancelFwd := context.WithTimeout(ctx, sandboxStopTimeout)
	_, _ = r.execCmd(fwdCtx, "openshell", "forward", "stop", portStr)

	cancelFwd()

	if name := strings.TrimSpace(cfg.SandboxName); name != "" {
		stopCtx, cancelStop := context.WithTimeout(ctx, sandboxStopTimeout)
		out, err := r.execCmd(stopCtx, "openshell", "sandbox", "stop", name)

		cancelStop()

		if err != nil && !isNotFoundOrStoppedOutput(out, err) {
			msg := "openshell sandbox stop failed: " + clipRunnerText(out, err)
			r.setState(expID, domain.SandboxRunnerError, msg)

			return r.State(expID), fmt.Errorf("scout: %s", msg)
		}
	}

	r.setState(expID, domain.SandboxRunnerIdle, "")

	return r.State(expID), nil
}

// UploadFile pushes an edited file from the host lab directory into the running
// OpenShell container so `marimo edit --watch` reloads automatically.
func (r *OpenShellSandboxRunner) UploadFile(ctx context.Context, cfg api.ScoutSandboxConfig, absPath, relPath string) error {
	if _, err := r.lookPath("openshell"); err != nil {
		return fmt.Errorf("%w: openshell not found in PATH", domain.ErrSandboxRuntimeMissing)
	}

	name := strings.TrimSpace(cfg.SandboxName)
	if name == "" {
		return domain.ErrSandboxNotInitialized
	}

	dest := path.Join("/sandbox", path.Clean("/"+strings.ReplaceAll(relPath, "\\", "/")))

	upCtx, cancel := context.WithTimeout(ctx, sandboxUploadTimeout)
	defer cancel()

	out, err := r.execCmd(upCtx, "openshell", "sandbox", "upload", "--no-git-ignore", name, absPath, dest)
	if err != nil {
		return fmt.Errorf("openshell upload failed: %s", clipRunnerText(out, err))
	}

	return nil
}

// ProbeMarimo performs a bounded, loopback-only HTTP check on 127.0.0.1:<port>.
func (r *OpenShellSandboxRunner) ProbeMarimo(ctx context.Context, port int) (bool, string) {
	p := normalizedPort(port)

	select {
	case r.probeSem <- struct{}{}:
		defer func() { <-r.probeSem }()
	case <-ctx.Done():
		return false, ctx.Err().Error()
	}

	probeCtx, cancel := context.WithTimeout(ctx, marimoProbeTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(p)+"/", nil)
	if err != nil {
		return false, err.Error()
	}

	resp, err := r.probeClient.Do(req)
	if err != nil {
		return false, err.Error()
	}

	_ = resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 500 {
		return true, ""
	}

	return false, fmt.Sprintf("unexpected HTTP status %d", resp.StatusCode)
}

// State returns the latest known managed runner state for one expedition.
func (r *OpenShellSandboxRunner) State(expID string) domain.SandboxRunnerState {
	r.mu.Lock()
	defer r.mu.Unlock()

	cur, ok := r.entries[expID]
	if !ok {
		return domain.SandboxRunnerState{State: domain.SandboxRunnerIdle}
	}

	return snapshotEntry(cur)
}

// Close cancels all in-flight start pipelines and waits for goroutines to exit.
func (r *OpenShellSandboxRunner) Close() {
	r.closeOnce.Do(func() {
		r.cancel()
		r.wg.Wait()
	})
}

func (r *OpenShellSandboxRunner) setState(expID, state, errMsg string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.now().UTC()

	cur, ok := r.entries[expID]
	if !ok {
		cur = &expeditionRunnerEntry{}
		r.entries[expID] = cur
	}

	cur.state = state
	cur.errMsg = errMsg
	cur.updatedAt = now
}

func (r *OpenShellSandboxRunner) setFailure(ctx context.Context, expID, prefix string, out []byte, err error) {
	if ctx.Err() != nil {
		r.setState(expID, domain.SandboxRunnerIdle, "")

		return
	}

	r.setState(expID, domain.SandboxRunnerError, prefix+": "+clipRunnerText(out, err))
}

func snapshotEntry(e *expeditionRunnerEntry) domain.SandboxRunnerState {
	ts := e.updatedAt

	return domain.SandboxRunnerState{
		State:     e.state,
		Error:     e.errMsg,
		UpdatedAt: &ts,
	}
}

func normalizedPort(port int) int {
	if port < 1024 || port > 65535 {
		return domain.DefaultMarimoPort
	}

	return port
}

func isAlreadyExistsOutput(out []byte, err error) bool {
	s := strings.ToLower(string(out) + " " + err.Error())

	return strings.Contains(s, "already exists")
}

func isNotFoundOrStoppedOutput(out []byte, err error) bool {
	s := strings.ToLower(string(out) + " " + err.Error())

	return strings.Contains(s, "not found") || strings.Contains(s, "already stopped") || strings.Contains(s, "does not exist")
}

func clipRunnerText(out []byte, err error) string {
	txt := strings.TrimSpace(string(out))
	if txt == "" && err != nil {
		txt = err.Error()
	}

	// Keep the tail where docker/openshell prints the concrete error.
	if len(txt) > maxRunnerErrBytes {
		txt = "…" + txt[len(txt)-maxRunnerErrBytes:]
	}

	return txt
}
