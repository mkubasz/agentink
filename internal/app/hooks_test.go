package app_test

import (
	"bytes"
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// G10: the command written into the hooks file answers `{}` with exit 0 even
// when the ink binary is old (no `hook`, exit 2) or missing.
func TestHookAlwaysExitsZeroWithOldOrMissingBinary(t *testing.T) {
	t.Parallel()

	old := filepath.Join(t.TempDir(), "ink")
	if err := os.WriteFile(old, []byte("#!/bin/sh\necho 'ink: unknown command hook' >&2\nexit 2\n"), 0o700); err != nil { //nolint:gosec // an executable test double
		t.Fatal(err)
	}

	for name, bin := range map[string]string{"old binary": old, "missing binary": filepath.Join(t.TempDir(), "none"), "unset": ""} {
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", agentsdomain.HookCommand(agentsdomain.AgentClaude)) //nolint:gosec // the hub's own constant command
		cmd.Env = []string{"AGENTINK_BIN=" + bin, "PATH=/usr/bin:/bin"}

		out, err := cmd.Output()
		if err != nil || string(out) != "{}\n" {
			t.Fatalf("%s: out=%q err=%v", name, out, err)
		}
	}
}

// G9: a zero-value config launches nothing and writes no hooks file.
func TestZeroConfigInjectsNoHooks(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()

	a, err := app.New(config.Config{DataDir: dataDir}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	if _, err := os.Stat(filepath.Join(dataDir, "hooks")); !os.IsNotExist(err) {
		t.Fatalf("hooks dir exists on a zero config: %v", err)
	}
}

// G11 (Must not 4): a credential in an agent's record reaches neither the
// event log nor slog, and the activity file holds it masked.
func TestActivitySecretsNeverInEventLogOrSlog(t *testing.T) {
	t.Parallel()

	const secret = "ghp_ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

	dataDir := t.TempDir()

	var logs bytes.Buffer

	a, err := app.New(config.Config{DataDir: dataDir, RenderOff: true}, "test", slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)

	id := eventlog.NewID(time.Now())
	rec := api.MissionActivity{
		MissionID: id, Agent: "claude", Kind: api.ActivityToolEnd, Tool: "Bash", At: time.Now().UTC(),
		Input:  &api.ClippedText{Text: "git push https://x:" + secret + "@github.com/o/r"},
		Output: &api.ClippedText{Text: "GITHUB_TOKEN=" + secret},
	}

	if err := client.NewHTTP(srv.URL, srv.Client()).PostActivity(t.Context(), rec); err != nil {
		t.Fatal(err)
	}

	var seen []string

	_ = filepath.WalkDir(dataDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err //nolint:wrapcheck // walking the test's own dir
		}

		b, _ := os.ReadFile(p) //nolint:gosec // the test's own data dir
		if bytes.Contains(b, []byte(secret)) {
			t.Errorf("secret on disk in %s", p)
		}

		seen = append(seen, filepath.Base(p))

		return nil
	})

	if !slices.Contains(seen, "activity.jsonl") {
		t.Fatalf("no activity file written: %v", seen)
	}

	if bytes.Contains(logs.Bytes(), []byte(secret)) {
		t.Fatalf("secret in slog: %s", logs.String())
	}
}

func activityStatus(t *testing.T, h http.Handler, method, path string) int {
	t.Helper()

	srv := httptest.NewServer(h)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(ctx, method, srv.URL+path, nil)
	req.Header.Set("Content-Type", "application/json")

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}

	_ = resp.Body.Close()

	return resp.StatusCode
}

// G11b (P8): the timeline holds full tool inputs and results, so with
// --http-allow-any TCP refuses to read, stream or delete it; the socket mux
// serves it.
func TestActivityReadGuardedOnTCP(t *testing.T) {
	t.Parallel()

	a, err := app.New(config.Config{DataDir: t.TempDir(), RenderOff: true, HTTPAllowAny: true}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	id := eventlog.NewID(time.Now())
	rec := api.MissionActivity{MissionID: id, Agent: "claude", Kind: api.ActivityPrompt, At: time.Now().UTC(), Text: &api.ClippedText{Text: "hi"}}

	sock := httptest.NewServer(a.Handler())
	t.Cleanup(sock.Close)

	if err := client.NewHTTP(sock.URL, sock.Client()).PostActivity(t.Context(), rec); err != nil {
		t.Fatal(err)
	}

	base := "/v1/missions/" + id + "/activity"
	for _, c := range []struct{ method, path string }{{http.MethodGet, base}, {http.MethodGet, base + "/stream"}, {http.MethodDelete, base}, {http.MethodPost, base}} {
		if code := activityStatus(t, a.WebHandler(), c.method, c.path); code != http.StatusForbidden && (c.method != http.MethodPost || code < 400) {
			t.Errorf("TCP %s %s = %d, want refused", c.method, c.path, code)
		}
	}

	if code := activityStatus(t, a.Handler(), http.MethodGet, base); code != http.StatusOK {
		t.Errorf("socket GET = %d", code)
	}
}

// G6 through the app: Close marks the live timeline hub_stopped, the next
// start marks it hub_started.
func TestHubRestartMarksLiveTimeline(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	id := eventlog.NewID(time.Now())

	a, err := app.New(config.Config{DataDir: dir, RenderOff: true}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(a.Handler())
	rec := api.MissionActivity{MissionID: id, Agent: "claude", Kind: api.ActivityPrompt, At: time.Now().UTC(), Text: &api.ClippedText{Text: "go"}}

	if err := client.NewHTTP(srv.URL, srv.Client()).PostActivity(t.Context(), rec); err != nil {
		t.Fatal(err)
	}

	srv.Close()

	if err := a.Close(); err != nil {
		t.Fatal(err)
	}

	b, err := app.New(config.Config{DataDir: dir, RenderOff: true}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = b.Close() })

	srv2 := httptest.NewServer(b.Handler())
	t.Cleanup(srv2.Close)

	page, err := client.NewHTTP(srv2.URL, srv2.Client()).Activity(t.Context(), id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}

	var kinds []string
	for _, r := range page.Records {
		kinds = append(kinds, r.Kind)
	}

	if !slices.Equal(kinds, []string{api.ActivityPrompt, api.ActivityHubStopped, api.ActivityHubStarted}) {
		t.Fatalf("timeline = %v", kinds)
	}
}

// DP3 A: the hub writes agy's workspace hooks file and keeps it out of git
// status through info/exclude, in a checkout and in a worktree; it never
// overwrites a file someone else wrote, and a folder with no git gets the
// file alone.
func TestAgyWorkspaceHooksWrittenAndExcluded(t *testing.T) {
	t.Parallel()

	mkdir := func(p string) {
		if err := os.MkdirAll(p, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, s string) {
		mkdir(filepath.Dir(p))

		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(p string) string {
		b, _ := os.ReadFile(p) //nolint:gosec // the test's own dir

		return string(b)
	}

	root := t.TempDir()
	main := filepath.Join(root, "main")
	mkdir(filepath.Join(main, ".git", "info"))
	sub := filepath.Join(main, "sub")
	mkdir(sub)

	for range 2 {
		if err := app.EnsureAgyHooks(sub); err != nil {
			t.Fatal(err)
		}
	}

	if read(filepath.Join(sub, ".agents", "hooks.json")) != string(agentsdomain.AgyHookFile()) {
		t.Fatal("hooks file not written")
	}

	if got := read(filepath.Join(main, ".git", "info", "exclude")); got != "/sub/.agents/hooks.json\n" {
		t.Fatalf("exclude = %q", got)
	}

	wt := filepath.Join(root, "wt")
	write(filepath.Join(main, ".git", "worktrees", "wt", "commondir"), "../..\n")
	write(filepath.Join(wt, ".git"), "gitdir: "+filepath.Join(main, ".git", "worktrees", "wt")+"\n")

	if err := app.EnsureAgyHooks(wt); err != nil {
		t.Fatal(err)
	}

	if got := read(filepath.Join(main, ".git", "info", "exclude")); got != "/sub/.agents/hooks.json\n/.agents/hooks.json\n" {
		t.Fatalf("worktree exclude = %q", got)
	}

	foreign := filepath.Join(root, "foreign")
	write(filepath.Join(foreign, ".agents", "hooks.json"), `{"mine":{}}`)

	if err := app.EnsureAgyHooks(foreign); err == nil || read(filepath.Join(foreign, ".agents", "hooks.json")) != `{"mine":{}}` {
		t.Fatalf("foreign file: err=%v", err)
	}

	bare := filepath.Join(root, "nogit")
	mkdir(bare)

	if err := app.EnsureAgyHooks(bare); err != nil || read(filepath.Join(bare, ".agents", "hooks.json")) == "" {
		t.Fatalf("no git: %v", err)
	}
}
