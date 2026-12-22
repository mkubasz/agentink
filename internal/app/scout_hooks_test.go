package app_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/config"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
)

// spyRuntime records what the hub hands the runtime.
type spyRuntime struct{ got []agentsdomain.LaunchRequest }

func (s *spyRuntime) Kind() string { return "spy" }

func (s *spyRuntime) Capabilities() agentsdomain.RuntimeCapabilities {
	return agentsdomain.RuntimeCapabilities{}
}

func (s *spyRuntime) Launch(_ context.Context, req agentsdomain.LaunchRequest) (agentsdomain.LaunchHandle, error) {
	s.got = append(s.got, req)

	return agentsdomain.LaunchHandle{RuntimeKind: "spy", Data: map[string]string{}}, nil
}

func (s *spyRuntime) Inspect(context.Context, agentsdomain.LaunchHandle) (agentsdomain.InspectResult, error) {
	return agentsdomain.InspectResult{}, nil
}

func (s *spyRuntime) Focus(context.Context, agentsdomain.LaunchHandle) (agentsdomain.FocusResult, error) {
	return agentsdomain.FocusResult{}, nil
}

func (s *spyRuntime) SendInput(context.Context, agentsdomain.LaunchHandle, string) error { return nil }

func (s *spyRuntime) Stop(context.Context, agentsdomain.LaunchHandle) error { return nil }

// G8 (D0b): an expedition started by the Scout launcher gets the hooks and
// its own id, for claude (a --settings file) and for agy (the workspace file).
func TestScoutLaunchGetsActivityHooks(t *testing.T) {
	t.Parallel()

	const expedition = "01M9Y214G4DYDY9KYJTMN4E51E"

	spy := &spyRuntime{}
	cfg := config.Config{DataDir: t.TempDir(), InkBin: "/opt/agentink-cli/bin/agentink-cli", SocketPath: "/tmp/agentink-service-test.sock"}
	launcher := app.ObservedScoutLauncher(cfg, slog.New(slog.DiscardHandler), spy)
	cwd := t.TempDir()

	for _, profile := range []string{agentsdomain.AgentClaude, agentsdomain.AgentAgy, agentsdomain.AgentPi} {
		if _, err := launcher.Launch(t.Context(), scoutdomain.ScoutLaunchInput{ExpeditionID: expedition, Cwd: cwd, Profile: profile, Prompt: "map the coast"}); err != nil {
			t.Fatalf("%s: %v", profile, err)
		}
	}

	assertScoutLaunchCommands(t, spy.got, cfg, expedition)
	assertHookFileContains(t, filepath.Join(cwd, ".agents", "hooks.json"), " hook agy")
	assertHookFileContains(t, filepath.Join(cfg.DataDir, "hooks", "pi-agentink-hook.js"), "agentink-managed-pi-hook")
}

func assertScoutLaunchCommands(t *testing.T, got []agentsdomain.LaunchRequest, cfg config.Config, expedition string) {
	t.Helper()

	for i, req := range got {
		if req.MissionID != expedition || req.Env["AGENTINK_MISSION_ID"] != expedition || req.Env["AGENTINK_BIN"] != cfg.InkBin || req.Env["AGENTINK_SOCKET"] != cfg.SocketPath {
			t.Fatalf("launch %d: mission %q env %v", i, req.MissionID, req.Env)
		}
	}

	if len(got) != 3 || !slices.Contains(got[0].Command, "--settings") {
		t.Fatalf("claude argv: %v", got)
	}

	if !slices.Contains(got[2].Command, "--extension") {
		t.Fatalf("pi argv missing --extension: %v", got[2].Command)
	}
}

func assertHookFileContains(t *testing.T, path, want string) {
	t.Helper()

	b, err := os.ReadFile(path) //nolint:gosec // the test's own temp dir
	if err != nil || !strings.Contains(string(b), want) {
		t.Fatalf("hook file %s: %s %v, want %q in it", path, b, err, want)
	}
}
