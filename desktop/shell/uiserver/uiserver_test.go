package uiserver_test

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mkubasz/agentink/desktop/shell/uiserver"
)

// fakeHub serves h on a private Unix socket, the way agentinkd serves web.sock.
func fakeHub(t *testing.T, h http.Handler) string {
	t.Helper()

	dir, err := os.MkdirTemp("", "uis") //nolint:usetesting // unix socket paths are limited to ~104 bytes; t.TempDir embeds the test name
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	sock := filepath.Join(dir, "web.sock")

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}

	srv := &http.Server{Handler: h, ReadHeaderTimeout: time.Second}

	go func() { _ = srv.Serve(ln) }()

	t.Cleanup(func() { _ = srv.Close() })

	return sock
}

func newShell(t *testing.T, sock string) *httptest.Server {
	t.Helper()

	h := uiserver.Handler(uiserver.Options{HubSocket: sock, Fonts: fstest.MapFS{}})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	return srv
}

type reply struct {
	StatusCode int
	Header     http.Header
}

func get(t *testing.T, url string, hdr map[string]string) (reply, string) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}

	for k, v := range hdr {
		if k == "Host" {
			req.Host = v

			continue
		}

		req.Header.Set(k, v)
	}

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer res.Body.Close() //nolint:errcheck // test

	var sb strings.Builder

	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		sb.WriteString(sc.Text() + "\n")
	}

	return reply{StatusCode: res.StatusCode, Header: res.Header}, sb.String()
}

func TestHandler_ServesTheUIWithItsCSP(t *testing.T) {
	t.Parallel()

	shell := newShell(t, fakeHub(t, http.NotFoundHandler()))

	res, body := get(t, shell.URL+"/", nil)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "<html") {
		t.Fatalf("GET / = %d, body has html: %v", res.StatusCode, strings.Contains(body, "<html"))
	}

	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "connect-src 'self'") {
		t.Fatalf("CSP = %q", csp)
	}

	if res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff")
	}

	if res, _ := get(t, shell.URL+"/assets/%2e%2e/web.go", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("encoded traversal = %d, want 404", res.StatusCode)
	}
}

func TestHandler_ProxiesTheAPIToTheHubSocketKeepingTheHost(t *testing.T) {
	t.Parallel()

	var gotHost, gotPath string

	sock := fakeHub(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost, gotPath = r.Host, r.URL.RequestURI()

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"test"}`))
	}))
	shell := newShell(t, sock)

	res, body := get(t, shell.URL+"/v1/status?x=1", nil)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"version":"test"`) {
		t.Fatalf("GET /v1/status = %d %q", res.StatusCode, body)
	}

	if gotPath != "/v1/status?x=1" || gotHost != strings.TrimPrefix(shell.URL, "http://") {
		t.Fatalf("hub saw path %q host %q", gotPath, gotHost)
	}

	if res, _ := get(t, shell.URL+"/healthz/live", nil); res.StatusCode != http.StatusOK {
		t.Fatalf("healthz/live = %d, want it proxied (200)", res.StatusCode)
	}
}

func TestHandler_StreamsServerSentEventsWithoutBuffering(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})

	var once sync.Once

	sock := fakeHub(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")

		fl, _ := w.(http.Flusher)
		for i := range 3 {
			_, _ = w.Write([]byte("event: tick\ndata: " + string(rune('1'+i)) + "\n\n"))

			fl.Flush()
		}

		// Hold the stream open: a proxy that buffers would never show the events.
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	shell := newShell(t, sock)
	t.Cleanup(func() { once.Do(func() { close(release) }) })

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, shell.URL+"/v1/events", nil)

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer res.Body.Close() //nolint:errcheck // test

	sc := bufio.NewScanner(res.Body)
	data := 0

	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "data: ") {
			if data++; data == 3 {
				break
			}
		}
	}

	if data != 3 {
		t.Fatalf("read %d events before the stream was still open, want 3: %v", data, sc.Err())
	}
}

func TestHandler_NeverForwardsSocketOnlyRoutesOrForeignHosts(t *testing.T) {
	t.Parallel()

	calls := 0

	sock := fakeHub(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls++; w.WriteHeader(http.StatusOK) }))
	shell := newShell(t, sock)

	for _, p := range []string{"/v1/devices", "/v1/devices/abc", "/v1/devices/abc/revoke"} {
		if res, _ := get(t, shell.URL+p, nil); res.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, res.StatusCode)
		}
	}

	if res, _ := get(t, shell.URL+"/v1/status", map[string]string{"Host": "evil.example:80"}); res.StatusCode != http.StatusForbidden {
		t.Errorf("foreign Host = %d, want 403", res.StatusCode)
	}

	if res, _ := get(t, shell.URL+"/v2/anything", nil); res.StatusCode != http.StatusNotFound {
		t.Errorf("unknown route = %d, want 404", res.StatusCode)
	}

	if calls != 0 {
		t.Fatalf("the hub was called %d times, want 0", calls)
	}
}

func TestHandler_AnswersBadGatewayWhenTheHubIsDown(t *testing.T) {
	t.Parallel()

	shell := newShell(t, filepath.Join(t.TempDir(), "gone.sock"))

	if res, _ := get(t, shell.URL+"/v1/status", nil); res.StatusCode != http.StatusBadGateway {
		t.Fatalf("hub down = %d, want 502", res.StatusCode)
	}
}

func TestHandler_ProxiesToLoopbackHubURLKeepingHost(t *testing.T) {
	t.Parallel()

	var gotHost, gotPath string

	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost, gotPath = r.Host, r.URL.RequestURI()

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"http-hub"}`))
	}))
	t.Cleanup(hub.Close)

	shell := httptest.NewServer(uiserver.Handler(uiserver.Options{HubURL: hub.URL, Fonts: fstest.MapFS{}}))
	t.Cleanup(shell.Close)

	res, body := get(t, shell.URL+"/v1/status", nil)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"version":"http-hub"`) {
		t.Fatalf("GET /v1/status = %d %q", res.StatusCode, body)
	}

	if gotPath != "/v1/status" || gotHost != strings.TrimPrefix(shell.URL, "http://") {
		t.Fatalf("hub saw path %q host %q", gotPath, gotHost)
	}

	if res, _ := get(t, shell.URL+"/v1/devices", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /v1/devices over HubURL = %d, want 404", res.StatusCode)
	}
}
