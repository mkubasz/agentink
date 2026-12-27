package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const flowSpecDoc = "---\nid: INK-21\ntitle: Flow through ink\nstep: analyst\nstatus: todo\nmode: session\nbranch: main\nrepo: shop\nupdated: 2026-12-15\ntags: [spec/INK-21, step/analyst, branch/main, status/todo]\n---\n<!-- spec-card -->\n\n# INK-21 — Flow through ink\n\n## Log\n- 2026-12-15 10:00 — spec opened\n"

// R13, R16 (D6): /spec-new's file is registered by `agentink-cli spec new`, the level
// by `agentink-cli spec level`, a move by `agentink-cli spec move --origin flow`; the hub
// lists each at once.
func TestSpecNewLevelAndMoveThroughInk(t *testing.T) {
	t.Parallel()

	socket, _ := hubDaemon(t)
	repo, spec := flowRepo(t, socket)

	if r := ink(socket, nil, repo, "", "spec", "new", "docs/specs/INK-21-flow-through-ink.md", "--project", "shop", "--origin", "flow"); r.code != clikit.ExitOK || !strings.Contains(r.stdout, "INK-21") {
		t.Fatalf("spec new: %+v", r)
	}

	if r := ink(socket, nil, repo, "", "spec", "level", "INK-21", "medium", "--note", "spec: one area", "--origin", "flow"); r.code != clikit.ExitOK {
		t.Fatalf("spec level: %+v", r)
	}

	if r := ink(socket, nil, repo, "", "spec", "level", "INK-21", "huge", "--note", "x"); r.code != clikit.ExitError {
		t.Fatalf("bad level: %+v", r)
	}

	if r := ink(socket, nil, repo, "", "spec", "move", "INK-21", "analyst", "--status", "doing", "--note", "analyst: work started", "--origin", "flow"); r.code != clikit.ExitOK {
		t.Fatalf("spec move: %+v", r)
	}

	b, _ := os.ReadFile(spec) //nolint:gosec // the test's own file
	text := string(b)

	if !strings.Contains(text, "\nlevel: medium\nbranch: main\n") || !strings.Contains(text, " — level medium — spec: one area\n") ||
		!strings.HasSuffix(text, " — analyst: work started\n") || !strings.Contains(text, "\nstep: analyst\nstatus: doing\n") {
		t.Fatalf("spec:\n%s", text)
	}

	if r := ink(socket, nil, repo, "", "spec", "new", "README.md", "--project", "shop"); r.code != clikit.ExitError {
		t.Fatalf("spec new outside specs: %+v", r)
	}
}

func flowRepo(t *testing.T, socket string) (repo, spec string) {
	t.Helper()

	repo = t.TempDir()
	if r := ink(socket, nil, repo, "", "project", "add", repo, "--slug", "shop"); r.code != clikit.ExitOK {
		t.Fatalf("project add: %+v", r)
	}

	spec = filepath.Join(repo, "docs", "specs", "INK-21-flow-through-ink.md")
	if err := os.MkdirAll(filepath.Dir(spec), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(spec, []byte(flowSpecDoc), 0o600); err != nil {
		t.Fatal(err)
	}

	return repo, spec
}

// R16: `--timeout` bounds every call; a hub that accepts and never answers
// is exit 3, as one that is down, so flow.sh writes locally.
func TestGlobalTimeoutIsUnreachable(t *testing.T) {
	t.Parallel()

	sock := filepath.Join(t.TempDir(), "hang.sock")

	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = l.Close() })

	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}

			t.Cleanup(func() { _ = c.Close() })
		}
	}()

	if r := ink(sock, nil, "/", "", "--timeout", "300ms", "status"); r.code != clikit.ExitUnreachable || !strings.Contains(r.stderr, "did not answer within 300ms") {
		t.Fatalf("hung hub: %+v", r)
	}

	if r := ink(sock, nil, "/", "", "--timeout", "soon", "status"); r.code != clikit.ExitUsage {
		t.Fatalf("bad timeout: %+v", r)
	}
}

// The message names the limit that hit: the client's per-request limit only
// when the client says so, else the --timeout of the whole command.
func TestDeadlineMessageNamesTheLimitThatHit(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		timeout time.Duration
		err     error
		want    string
	}{
		{2 * time.Second, context.DeadlineExceeded, "within 2s (raise --timeout)"},
		{2 * time.Minute, context.DeadlineExceeded, "within 2m0s (raise --timeout)"},
		{2 * time.Minute, fmt.Errorf("%w: %w", client.ErrRequestTimeout, context.DeadlineExceeded), "within 30s (the limit of one request)"},
	} {
		var stderr strings.Builder

		cl := &clikit.Env{Stderr: &stderr, Timeout: c.timeout}
		if code := cl.Exit(fmt.Errorf("call: %w", c.err)); code != clikit.ExitUnreachable || !strings.Contains(stderr.String(), c.want) {
			t.Fatalf("%s: %d %q", c.timeout, code, stderr.String())
		}
	}
}

// A route the running agentinkd does not have (it predates this ink) exits 3, so
// spec-flow writes locally instead of reading it as a refusal (exit 1).
func TestUnknownRouteExitsAsUnreachable(t *testing.T) {
	t.Parallel()

	var stderr strings.Builder

	cl := &clikit.Env{Stderr: &stderr}

	err := fmt.Errorf("spec level: %w", &client.APIError{Status: 404, Msg: "Not Found", UnknownRoute: true})
	if code := cl.Exit(err); code != clikit.ExitUnreachable || !strings.Contains(stderr.String(), "restart agentinkd") {
		t.Fatalf("%d %q", code, stderr.String())
	}
}

// An agentinkd older than the withdraw route answers it with the mux's plain 404:
// that is "restart agentinkd" (exit 3), never "unknown question" (exit 1).
func TestWithdrawOnOlderInkdExits3(t *testing.T) {
	t.Parallel()

	socket := filepath.Join(t.TempDir(), "old.sock")

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", socket)
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/questions/{id}", func(w http.ResponseWriter, _ *http.Request) {
		httpapi.WriteError(w, http.StatusNotFound, errors.New("unknown question"))
	})

	srv := &http.Server{Handler: mux, ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(ln) }()

	t.Cleanup(func() { _ = srv.Close() })

	if r := ink(socket, nil, "/", "", "withdraw", "01M9Z0SMAF0WJFWQNKF70R63NM"); r.code != clikit.ExitUnreachable || !strings.Contains(r.stderr, "restart agentinkd") {
		t.Fatalf("withdraw on an older agentinkd: %+v", r)
	}

	if r := ink(socket, nil, "/", "", "answer", "01M9Z0SMAF0WJFWQNKF70R63NM"); r.code != clikit.ExitError || !strings.Contains(r.stderr, "unknown question 01M9Z0SMAF0WJFWQNKF70R63NM") {
		t.Fatalf("answer of an unknown question: %+v", r)
	}
}

// An id that is no path segment (empty or a dot) would reach another route
// or none: a usage error, sent nowhere, never "restart agentinkd".
func TestEmptyOrDotIDIsAUsageError(t *testing.T) {
	t.Parallel()

	for _, id := range []string{"", ".", ".."} {
		for _, cmd := range [][]string{{"answer", id}, {"withdraw", id}, {"mission", "show", id}, {"mission", "focus", id}, {"mission", "stop", id}, {"device", "revoke", id}} {
			if r := ink("/tmp/ink-nope.sock", nil, "/", "", cmd...); r.code != clikit.ExitUsage || !strings.Contains(r.stderr, "not an id") {
				t.Errorf("%q: %+v", cmd, r)
			}
		}
	}
}

// Several ids are all checked before the first request: `withdraw Q1 ""`
// withdraws nothing; `answer --wait` with a bad id is a usage error, not a
// timeout.
func TestBadIDSendsNothing(t *testing.T) {
	t.Parallel()

	socket := filepath.Join(t.TempDir(), "count.sock")

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", socket)
	if err != nil {
		t.Fatal(err)
	}

	var hits atomic.Int32

	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		httpapi.WriteError(w, http.StatusNotFound, errors.New("unknown question"))
	}), ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(ln) }()

	t.Cleanup(func() { _ = srv.Close() })

	if r := ink(socket, nil, "/", "", "withdraw", "01M9Z0SMAF0WJFWQNKF70R63NM", ""); r.code != clikit.ExitUsage {
		t.Fatalf("withdraw good and empty: %+v", r)
	}

	if r := ink(socket, nil, "/", "", "answer", "--wait", "1ns", ""); r.code != clikit.ExitUsage {
		t.Fatalf("answer --wait 1ns empty: %+v", r)
	}

	if n := hits.Load(); n != 0 {
		t.Fatalf("%d requests sent for a bad id", n)
	}
}
