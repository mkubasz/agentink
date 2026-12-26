package app_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/observed"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// G10: the command written into the hooks file answers `{}` with exit 0 even
// when the agentink-cli binary is old (no `hook`, exit 2) or missing.
func TestHookAlwaysExitsZeroWithOldOrMissingBinary(t *testing.T) {
	t.Parallel()

	old := filepath.Join(t.TempDir(), "agentink-cli")
	if err := os.WriteFile(old, []byte("#!/bin/sh\necho 'ink: unknown command hook' >&2\nexit 2\n"), 0o700); err != nil { //nolint:gosec // an executable test double
		t.Fatal(err)
	}

	for name, bin := range map[string]string{"old binary": old, "missing binary": filepath.Join(t.TempDir(), "none"), "unset": ""} {
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", observed.HookCommand(activity.AgentClaude)) //nolint:gosec // the hub's own constant command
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
		MissionID: id, Agent: testCLIClaude, Kind: api.ActivityToolEnd, Tool: "Bash", At: time.Now().UTC(),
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

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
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
	rec := api.MissionActivity{MissionID: id, Agent: testCLIClaude, Kind: api.ActivityPrompt, At: time.Now().UTC(), Text: &api.ClippedText{Text: "hi"}}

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
	rec := api.MissionActivity{MissionID: id, Agent: testCLIClaude, Kind: api.ActivityPrompt, At: time.Now().UTC(), Text: &api.ClippedText{Text: "go"}}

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

	if read(filepath.Join(sub, ".agents", "hooks.json")) != string(observed.AgyHookFile()) {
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

func TestPiHookExtensionExecutesAndDeduplicatesInNode(t *testing.T) {
	t.Parallel()

	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}

	dir := t.TempDir()

	// Two copies at two paths: the global hook and the one a managed launch
	// passes with --extension (INK-15). Uses the real shipped extension limits.
	for _, name := range []string{"pi-agentink-hook.mjs", "pi-agentink-hook-injected.mjs"} {
		if err := os.WriteFile(filepath.Join(dir, name), observed.PiHookExtension(), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	logPath := filepath.Join(dir, "captured.jsonl")
	fakeInk := filepath.Join(dir, "fake-ink.sh")

	// Simulate a slow `agentink-cli hook pi` (120ms per event) so reload + shutdown must
	// serialize on one shared queue and flush all 9/9 events in exact order.
	fakeScript := "#!/bin/sh\nif [ \"$1\" = \"hook\" ] && [ \"$2\" = \"pi\" ]; then\n  sleep 0.12\n  cat >> " + logPath + "\n  printf '\\n' >> " + logPath + "\nfi\necho '{}'\n"
	if err := os.WriteFile(fakeInk, []byte(fakeScript), 0o700); err != nil { //nolint:gosec // executable test double
		t.Fatal(err)
	}

	driver := filepath.Join(dir, "driver.mjs")

	driverSrc := `import ext from "./pi-agentink-hook.mjs";
import injected from "./pi-agentink-hook-injected.mjs";

const handlers = new Map();
// pi gives each extension its own api object and events wrapper.
const apiFor = () => ({
  events: {},
  on(name, fn) {
    const list = handlers.get(name) || [];
    list.push(fn);
    handlers.set(name, list);
  },
});

// Global + --extension in one process: only one may report.
ext(apiFor());
injected(apiFor());

const ctx = {
  cwd: "/tmp/demo",
  model: { provider: "google-ai-ultra", id: "gemini-4-neon" },
  sessionManager: { getSessionId: () => "pi-session-42", getCwd: () => "/tmp/demo" },
};

async function emit(name, ev) {
  for (const fn of handlers.get(name) || []) {
    await fn(ev, ctx);
  }
}

await emit("session_start", { type: "session_start", reason: "startup" });
await emit("input", { type: "input", text: "run tests", source: "interactive" });
await emit("message_end", {
  type: "message_end",
  message: {
    role: "assistant",
    content: [
      { type: "thinking", thinking: "look at the image first" },
      { type: "thinking", thinking: "", redacted: true, thinkingSignature: "opaque" },
      { type: "text", text: "Reading the image." },
      { type: "toolCall", id: "t1", name: "read", arguments: { path: "img.png" } },
    ],
  },
});
await emit("tool_execution_start", { type: "tool_execution_start", toolCallId: "t1", toolName: "read", args: { path: "img.png" } });
await emit("tool_execution_end", {
  type: "tool_execution_end",
  toolCallId: "t1",
  toolName: "read",
  isError: false,
  result: { content: [{ type: "image", mimeType: "image/png", data: "AAAA_BASE64_BLOB" }] },
});
await emit("message_end", { type: "message_end", message: { role: "user", content: [{ type: "text", text: "ignored" }] } });
await emit("message_end", {
  type: "message_end",
  message: { role: "assistant", content: [{ type: "thinking", thinking: "all tests pass" }, { type: "text", text: "All green." }] },
});
await emit("agent_settled", { type: "agent_settled", aborted: false });
// Reload must clear the guard without emitting session_shutdown.
await emit("session_shutdown", { type: "session_shutdown", reason: "reload" });
handlers.clear();
ext(apiFor());
await emit("session_shutdown", { type: "session_shutdown", reason: "quit" });
`
	if err := os.WriteFile(driver, []byte(driverSrc), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.CommandContext(t.Context(), nodeBin, driver) //nolint:gosec // controlled test script

	cmd.Env = append(os.Environ(), "AGENTINK_BIN="+fakeInk)

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node driver failed: %v\n%s", err, out)
	}

	raw, err := os.ReadFile(logPath) //nolint:gosec // test output file
	if err != nil {
		t.Fatalf("read captured hooks: %v", err)
	}

	assertPiCapturedHooks(t, raw)
}

func assertPiCapturedHooks(t *testing.T, raw []byte) {
	t.Helper()

	lines := bytes.Split(bytes.TrimSpace(raw), []byte{'\n'})

	wantEvents := []string{"session_start", "user_prompt", "thinking", "assistant_message", "tool_start", "tool_end", "thinking", "agent_settled", "session_shutdown"}
	if len(lines) != len(wantEvents) {
		t.Fatalf("captured %d hook events, want %d:\n%s", len(lines), len(wantEvents), string(raw))
	}

	for i, wantEv := range wantEvents {
		var obj map[string]any
		if err := json.Unmarshal(lines[i], &obj); err != nil {
			t.Fatalf("line %d invalid json: %v (%s)", i, err, lines[i])
		}

		if obj["event"] != wantEv || obj["session_id"] != "pi-session-42" || obj["model"] != "google-ai-ultra/gemini-4-neon" {
			t.Fatalf("line %d = %+v, want event=%s", i, obj, wantEv)
		}
	}

	if bytes.Contains(raw, []byte("AAAA_BASE64_BLOB")) {
		t.Fatalf("image base64 blob leaked into hook payload: %s", string(raw))
	}

	if !bytes.Contains(raw, []byte("[image: image/png]")) {
		t.Fatalf("expected image placeholder in tool_end payload: %s", string(raw))
	}

	assertPiMessages(t, raw, lines)
}

// assertPiMessages checks the thinking and message records (INK-15).
func assertPiMessages(t *testing.T, raw []byte, lines [][]byte) {
	t.Helper()

	field := func(i int, key string) any {
		var obj map[string]any

		_ = json.Unmarshal(lines[i], &obj)

		return obj[key]
	}

	for i, want := range map[int]string{2: "look at the image first", 3: "Reading the image.", 6: "all tests pass"} {
		if got := field(i, "text"); got != want {
			t.Fatalf("line %d text = %v, want %q", i, got, want)
		}
	}

	if got := field(7, "last_assistant_message"); got != "All green." {
		t.Fatalf("turn reply = %v, want text only", got)
	}

	if bytes.Contains(raw, []byte("opaque")) || bytes.Contains(raw, []byte("ignored")) {
		t.Fatalf("signature or a user message leaked: %s", string(raw))
	}
}

func TestNotifyMissionRuntimeTrailingFlush(t *testing.T) {
	t.Parallel()

	a, err := app.New(config.Config{DataDir: t.TempDir()}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)

	missionID := registerMissionForHooksTest(t, srv, "trail-sess-1")

	gotUpdates, cancelSSE := subscribeMissionRuntimeSSE(t, srv)
	defer cancelSSE()

	time.Sleep(50 * time.Millisecond)

	postSubagentActivity(t, srv, missionID, api.ActivitySubagentStart)
	time.Sleep(30 * time.Millisecond)
	postSubagentActivity(t, srv, missionID, api.ActivitySubagentStop)

	for i := range 2 {
		select {
		case <-gotUpdates:
		case <-time.After(time.Minute):
			t.Fatalf("received only %d MissionRuntimeUpdated SSE events, want 2 (leading + trailing flush)", i)
		}
	}
}

func registerMissionForHooksTest(t *testing.T, srv *httptest.Server, sessID string) string {
	t.Helper()

	regBody := `{"agent":"claude","agent_session_id":"` + sessID + `","cwd":"/tmp","event":"session_start"}`

	regReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/v1/missions/register", strings.NewReader(regBody))
	if err != nil {
		t.Fatal(err)
	}

	regResp, err := srv.Client().Do(regReq)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = regResp.Body.Close() }()

	var reg api.RegisterMissionResponse
	if err := json.NewDecoder(regResp.Body).Decode(&reg); err != nil {
		t.Fatal(err)
	}

	return reg.MissionID
}

func subscribeMissionRuntimeSSE(t *testing.T, srv *httptest.Server) (<-chan api.EventStreamMessage, context.CancelFunc) {
	t.Helper()

	sseCtx, cancel := context.WithTimeout(t.Context(), time.Minute)

	sseReq, err := http.NewRequestWithContext(sseCtx, http.MethodGet, srv.URL+"/v1/events", nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	sseResp, err := srv.Client().Do(sseReq)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = sseResp.Body.Close() })

	ch := make(chan api.EventStreamMessage, 8)

	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			line := sc.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}

			var msg api.EventStreamMessage
			if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &msg) == nil && msg.Type == "MissionRuntimeUpdated" {
				ch <- msg
			}
		}
	}()

	return ch, cancel
}

func postSubagentActivity(t *testing.T, srv *httptest.Server, missionID, kind string) {
	t.Helper()

	rec := api.MissionActivity{
		At:           time.Now().UTC(),
		MissionID:    missionID,
		Agent:        activity.AgentClaude,
		Kind:         kind,
		SubagentID:   "sub-trail-1",
		SubagentType: "Explore",
	}
	raw, _ := json.Marshal(rec)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/v1/missions/"+missionID+"/activity", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}

	_ = resp.Body.Close()
}
