package manage_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/scout/domain"
	"github.com/mkubasz/agentink/internal/scout/manage"
)

type recordedCall struct {
	name string
	args []string
}

type fakeSandboxRunner struct {
	mu        sync.Mutex
	state     domain.SandboxRunnerState
	reachable bool
	probeErr  string
	started   int
	stopped   int
	uploaded  []string
	uploadErr error
}

func (f *fakeSandboxRunner) Start(_ context.Context, _ string, _ api.ScoutSandboxConfig) (domain.SandboxRunnerState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.started++
	now := time.Date(2026, 12, 16, 15, 30, 0, 0, time.UTC)
	f.state = domain.SandboxRunnerState{State: domain.SandboxRunnerStarting, UpdatedAt: &now}

	return f.state, nil
}

func (f *fakeSandboxRunner) Stop(_ context.Context, _ string, _ api.ScoutSandboxConfig) (domain.SandboxRunnerState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.stopped++
	now := time.Date(2026, 12, 16, 15, 31, 0, 0, time.UTC)
	f.state = domain.SandboxRunnerState{State: domain.SandboxRunnerIdle, UpdatedAt: &now}

	return f.state, nil
}

func (f *fakeSandboxRunner) UploadFile(_ context.Context, _ api.ScoutSandboxConfig, _, relPath string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.uploaded = append(f.uploaded, relPath)

	return f.uploadErr
}

func (f *fakeSandboxRunner) ProbeMarimo(_ context.Context, _ int) (bool, string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.reachable, f.probeErr
}

func (f *fakeSandboxRunner) State(_ string) domain.SandboxRunnerState {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.state.State == "" {
		return domain.SandboxRunnerState{State: domain.SandboxRunnerIdle}
	}

	return f.state
}

func (f *fakeSandboxRunner) Close() {}

func startProbeHTTPServer(t *testing.T) int {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html>marimo</html>"))
	}))
	t.Cleanup(srv.Close)

	parsed, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse test server url: %v", err)
	}

	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}

	return port
}

func waitForRunnerState(t *testing.T, r *manage.OpenShellSandboxRunner, expID, want string) {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if r.State(expID).State == want {
			return
		}

		time.Sleep(15 * time.Millisecond)
	}

	t.Fatalf("runner state = %+v, want %q", r.State(expID), want)
}

func TestOpenShellSandboxRunner_StartBuildsOpenShellOnlyAndProbesLoopback(t *testing.T) {
	t.Parallel()

	port := startProbeHTTPServer(t)

	var (
		mu    sync.Mutex
		calls []recordedCall
	)

	runner := manage.NewOpenShellSandboxRunner(manage.OpenShellSandboxRunnerOptions{
		LookPath: func(bin string) (string, error) {
			return "/usr/local/bin/" + bin, nil
		},
		Exec: func(_ context.Context, name string, args ...string) ([]byte, error) {
			mu.Lock()

			calls = append(calls, recordedCall{name: name, args: append([]string(nil), args...)})

			mu.Unlock()

			return []byte("ok"), nil
		},
		PollTimeout: 2 * time.Second,
		PollEvery:   20 * time.Millisecond,
	})
	defer runner.Close()

	cfg := api.ScoutSandboxConfig{
		SandboxName:  "sc-tok-01",
		ImageTag:     "agentink/sc-tok-01:latest",
		WorkspaceDir: t.TempDir(),
		PolicyPath:   "/tmp/openshell-policy.yaml",
		NotebookPath: "/tmp/notebooks/research_lab.py",
		MarimoPort:   port,
	}

	snap, err := runner.Start(context.Background(), "01EXP01", cfg)
	if err != nil || snap.State != domain.SandboxRunnerStarting {
		t.Fatalf("Start = (%+v, %v), want starting", snap, err)
	}

	waitForRunnerState(t, runner, "01EXP01", domain.SandboxRunnerRunning)

	mu.Lock()
	assertOpenShellStartCalls(t, calls)
	mu.Unlock()

	if err := runner.UploadFile(context.Background(), cfg, "/tmp/notebooks/research_lab.py", "notebooks/research_lab.py"); err != nil {
		t.Fatalf("UploadFile: %v", err)
	}

	stopSnap, err := runner.Stop(context.Background(), "01EXP01", cfg)
	if err != nil || stopSnap.State != domain.SandboxRunnerIdle {
		t.Fatalf("Stop = (%+v, %v), want idle", stopSnap, err)
	}
}

func assertOpenShellStartCalls(t *testing.T, calls []recordedCall) {
	t.Helper()

	if len(calls) != 2 {
		t.Fatalf("expected 2 commands (docker build + openshell sandbox create), got %d: %+v", len(calls), calls)
	}

	if calls[0].name != "docker" || calls[0].args[0] != "build" {
		t.Errorf("call[0] = %+v, want docker build", calls[0])
	}

	if calls[1].name != "openshell" || !strings.Contains(strings.Join(calls[1].args, " "), "--watch") {
		t.Errorf("call[1] = %+v, want openshell sandbox create ... --watch", calls[1])
	}

	for _, c := range calls {
		if c.name == "uv" || c.name == "marimo" {
			t.Fatalf("ADR 0015 violation: runner invoked %q directly on host", c.name)
		}
	}
}

func TestOpenShellSandboxRunner_MissingBinaryReturnsTypedError(t *testing.T) {
	t.Parallel()

	runner := manage.NewOpenShellSandboxRunner(manage.OpenShellSandboxRunnerOptions{
		LookPath: func(bin string) (string, error) {
			if bin == "openshell" {
				return "", errors.New("not found")
			}

			return "/usr/local/bin/" + bin, nil
		},
	})
	defer runner.Close()

	_, err := runner.Start(context.Background(), "01EXP02", api.ScoutSandboxConfig{
		SandboxName:  "sc-tok-02",
		WorkspaceDir: t.TempDir(),
	})
	if !errors.Is(err, domain.ErrSandboxRuntimeMissing) {
		t.Fatalf("Start without openshell = %v, want ErrSandboxRuntimeMissing", err)
	}
}

func newSandboxTestHandler(t *testing.T, enabled bool, runner *fakeSandboxRunner) (*manage.Handler, *fakeLauncher) {
	t.Helper()

	dataDir := t.TempDir()

	store, err := eventlog.OpenStore(dataDir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	t.Cleanup(func() { _ = store.Close() })

	exps := domain.NewExpeditions()
	b := bus.New(store, nil)
	b.Subscribe("scout.expeditions", func(_ context.Context, e eventlog.Envelope) error {
		return exps.Apply(e)
	})

	vault, err := domain.OpenEquipmentVault(filepath.Join(dataDir, "scout-equipment.json"))
	if err != nil {
		t.Fatalf("OpenEquipmentVault: %v", err)
	}

	launcher := &fakeLauncher{enabled: enabled}

	h := manage.New(manage.Options{
		Bus:           b,
		Expeditions:   exps,
		Vault:         vault,
		Reports:       domain.NewReportStore(dataDir),
		Launcher:      launcher,
		SandboxRunner: runner,
		DataDir:       dataDir,
	})
	t.Cleanup(h.Close)

	return h, launcher
}

func TestHandler_SandboxSaveFileAndRunnerSync(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	runner := &fakeSandboxRunner{reachable: true}
	h, _ := newSandboxTestHandler(t, false, runner)

	exp, err := h.CreateExpedition(ctx, api.CreateScoutExpeditionRequest{Topic: "Marimo sandbox edit"})
	if err != nil {
		t.Fatalf("CreateExpedition: %v", err)
	}

	if _, err := h.SaveSandboxFile(ctx, exp.ID, api.SaveScoutSandboxFileRequest{
		Path:    "notebooks/research_lab.py",
		Content: "import marimo\n",
	}); !errors.Is(err, domain.ErrSandboxNotInitialized) {
		t.Fatalf("SaveSandboxFile before init = %v, want ErrSandboxNotInitialized", err)
	}

	st, err := h.InitSandbox(ctx, exp.ID, api.InitScoutSandboxRequest{MarimoPort: 2742})
	if err != nil {
		t.Fatalf("InitSandbox: %v", err)
	}

	if !st.MarimoReachable || st.RunnerState != domain.SandboxRunnerRunning {
		t.Fatalf("unexpected status: %+v", st)
	}

	updatedCode := "import marimo\napp = marimo.App()\n"
	saved := mustSaveSandboxFile(t, h, exp.ID, "notebooks/research_lab.py", updatedCode)

	if !saved.SyncedToRunner {
		t.Fatalf("expected SyncedToRunner=true, got %+v", saved)
	}

	raw, err := os.ReadFile(saved.AbsPath)
	if err != nil || string(raw) != updatedCode {
		t.Fatalf("saved file mismatch: err=%v content=%q", err, string(raw))
	}

	mustSaveSandboxFile(t, h, exp.ID, "experiments/bpe.py", "def encode(x: str) -> list[str]:\n    return x.split()\n")

	freshStatus, err := h.GetSandboxContext(ctx, exp.ID)
	if err != nil || !slices.Contains(freshStatus.Files, "experiments/bpe.py") {
		t.Fatalf("expected experiments/bpe.py in Files (%v), err=%v", freshStatus.Files, err)
	}
}

func mustSaveSandboxFile(t *testing.T, h *manage.Handler, expID, relPath, content string) api.SaveScoutSandboxFileResponse {
	t.Helper()

	saved, err := h.SaveSandboxFile(context.Background(), expID, api.SaveScoutSandboxFileRequest{
		Path:    relPath,
		Content: content,
	})
	if err != nil {
		t.Fatalf("SaveSandboxFile(%s): %v", relPath, err)
	}

	return saved
}

func TestHandler_SandboxStartStopLifecycle(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	runner := &fakeSandboxRunner{reachable: true}
	h, launcher := newSandboxTestHandler(t, false, runner)

	exp, err := h.CreateExpedition(ctx, api.CreateScoutExpeditionRequest{Topic: "Marimo lifecycle"})
	if err != nil {
		t.Fatalf("CreateExpedition: %v", err)
	}

	if _, err := h.StartSandbox(ctx, exp.ID); !errors.Is(err, manage.ErrLaunchDisabled) {
		t.Fatalf("StartSandbox with launch disabled = %v, want ErrLaunchDisabled", err)
	}

	if _, err := h.InitSandbox(ctx, exp.ID, api.InitScoutSandboxRequest{MarimoPort: 2744}); err != nil {
		t.Fatalf("InitSandbox: %v", err)
	}

	launcher.enabled = true

	started, err := h.StartSandbox(ctx, exp.ID)
	if err != nil || started.RunnerState != domain.SandboxRunnerStarting || runner.started != 1 {
		t.Fatalf("StartSandbox = (%+v, %v) started=%d", started, err, runner.started)
	}

	stopped, err := h.StopSandbox(ctx, exp.ID)
	if err != nil || runner.stopped != 1 || stopped.ExpeditionID != exp.ID {
		t.Fatalf("StopSandbox = (%+v, %v) stopped=%d", stopped, err, runner.stopped)
	}
}

func TestHandler_SandboxSaveFileSecurityGuards(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	runner := &fakeSandboxRunner{reachable: false}
	h, _ := newSandboxTestHandler(t, true, runner)

	exp, err := h.CreateExpedition(ctx, api.CreateScoutExpeditionRequest{Topic: "Sandbox security"})
	if err != nil {
		t.Fatalf("CreateExpedition: %v", err)
	}

	st, err := h.InitSandbox(ctx, exp.ID, api.InitScoutSandboxRequest{MarimoPort: 2743})
	if err != nil {
		t.Fatalf("InitSandbox: %v", err)
	}

	for _, bad := range []string{"../escape.py", "/etc/passwd", ".git/config", "notebooks/../../outside.py"} {
		if _, err := h.SaveSandboxFile(ctx, exp.ID, api.SaveScoutSandboxFileRequest{
			Path:    bad,
			Content: "x",
		}); !errors.Is(err, domain.ErrBadSandboxFilePath) {
			t.Errorf("SaveSandboxFile(%q) = %v, want ErrBadSandboxFilePath", bad, err)
		}
	}

	outside := filepath.Join(t.TempDir(), "secret.py")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatalf("write outside fixture: %v", err)
	}

	linkPath := filepath.Join(st.Config.WorkspaceDir, "notebooks", "evil_link.py")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Fatalf("create symlink fixture: %v", err)
	}

	if _, err := h.SaveSandboxFile(ctx, exp.ID, api.SaveScoutSandboxFileRequest{
		Path:    "notebooks/evil_link.py",
		Content: "pwned",
	}); !errors.Is(err, domain.ErrBadSandboxFilePath) {
		t.Fatalf("SaveSandboxFile symlink = %v, want ErrBadSandboxFilePath", err)
	}

	if _, err := h.SaveSandboxFile(ctx, exp.ID, api.SaveScoutSandboxFileRequest{
		Path:    "notebooks/bin.py",
		Content: "abc\x00def",
	}); !errors.Is(err, domain.ErrSandboxFileBinary) {
		t.Fatalf("SaveSandboxFile binary = %v, want ErrSandboxFileBinary", err)
	}
}
