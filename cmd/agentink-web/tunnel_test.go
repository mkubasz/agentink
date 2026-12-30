package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/desktop/shell/gateway"
	"github.com/mkubasz/agentink/desktop/shell/tunnel"
	"github.com/mkubasz/agentink/internal/platform/config"
)

const (
	anyPort     = "127.0.0.1:0"
	mine        = "mine" // the id of the definition in the tests
	checkHeader = "X-Checked-By"
	publicName  = "panel.example.com"
	serves      = "bin/third"

	flagTunnel       = "--tunnel"
	flagListen       = "--listen"
	flagTunnelListen = "--tunnel-listen"
	flagHub          = "--hub"
	flagTunnelHub    = "--tunnel-hub"
	nowhere          = "http://127.0.0.1:1"
)

func remoteListener(t *testing.T) string {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)

	return srv.URL
}

// definition writes <folder>/mine.json, which runs the stand-in testdata/<program>, and returns the
// folder.
func definition(t *testing.T, program string) string {
	t.Helper()

	path, err := filepath.Abs(filepath.Join("..", "..", "desktop", "shell", "tunnel", "testdata", program))
	if err != nil {
		t.Fatal(err)
	}

	raw, err := json.Marshal(map[string]any{
		"program": path, "args": []string{"serve", "--key=SECRETKEY", "{target}"}, "require_header": checkHeader,
		"host": publicName, "notice": "sign in to the vendor first",
	})
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, mine+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	return dir
}

func TestTunnel_ServesTheGatewayWhileTheProgramRuns(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	o := &tunnelOptions{id: mine, listen: anyPort, hub: remoteListener(t), dir: definition(t, serves)}

	var out syncBuffer

	done := make(chan error, 1)

	go func() { done <- o.serve(ctx, "", &out) }()

	// The stand-in prints this line once it runs, after the gateway's own line.
	for !strings.Contains(out.String(), "serving serve") {
		select {
		case err := <-done:
			t.Fatalf("ended early: %v\n%s", err, out.String())
		case <-time.After(10 * time.Millisecond):
		}
	}

	text, _, _ := strings.Cut(out.String(), "serving serve")
	for _, want := range []string{
		"https://" + publicName + "/ once the program below is connected", filepath.Join(o.dir, mine+".json"), "bin/third",
		"without " + checkHeader + " are refused", "note in the file: sign in to the vendor first",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the start does not say %q: %q", want, text)
		}
	}

	// An argument may hold a vendor's secret.
	if strings.Contains(text, "SECRETKEY") {
		t.Errorf("the start shows the program's arguments: %q", text)
	}

	_, after, _ := strings.Cut(out.String(), "(gateway ")
	gatewayURL, _, _ := strings.Cut(after, ",")

	unchecked, err := http.Get(gatewayURL + "/login") //nolint:noctx // the test ends the gateway
	if err != nil {
		t.Fatal(err)
	}

	_ = unchecked.Body.Close()

	if unchecked.StatusCode != http.StatusForbidden {
		t.Errorf("a request without %s = %d, want 403", checkHeader, unchecked.StatusCode)
	}

	res := send(t, http.MethodGet, gatewayURL, "/v1/status", "", nil) //nolint:bodyclose // send closes it

	// The hub answers 401 as well; only the gateway names the sign-in page.
	if res.StatusCode != http.StatusUnauthorized || res.Header.Get("X-AgentInk-Sign-In") != "/login" {
		t.Errorf("the published gateway without a session = %d %v, want its own 401", res.StatusCode, res.Header)
	}

	cancel()

	if err := <-done; err != nil {
		t.Errorf("serve = %v, want nil after the context ended", err)
	}
}

// patience is how long a test waits for a state it expects.
const patience = time.Minute

// streamingHub accepts any token and keeps its event stream open.
func streamingHub(t *testing.T) string {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.Header().Set("WWW-Authenticate", "Bearer")
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		if r.URL.Path == "/v1/events" {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(": hello\n"))
			_ = http.NewResponseController(w).Flush()

			<-r.Context().Done()
		}
	}))
	t.Cleanup(srv.Close)

	return srv.URL
}

// send asks the gateway at base as the tunnel does, under the public host name.
func send(t *testing.T, method, base, path, body string, cookies []*http.Cookie) *http.Response {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	req.Host = publicName
	req.Header.Set("Origin", "https://"+publicName)
	req.Header.Set(checkHeader, "someone")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	if strings.HasPrefix(path, "/v1/") {
		req.Header.Set("Content-Type", "application/json")
	}

	for _, c := range cookies {
		req.AddCookie(c)
	}

	res, err := http.DefaultTransport.RoundTrip(req) // a redirect is an answer here
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = res.Body.Close() })

	return res
}

// TestTunnel_StopCutsStreamsBeforeTheProgramEnds: a vendor's program may wait for its open
// connections, so the gateway closes them before the program is told to stop.
func TestTunnel_StopCutsStreamsBeforeTheProgramEnds(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	started, release := make(chan string, 1), make(chan struct{})
	o := &tunnelOptions{
		id: mine, listen: anyPort, hub: streamingHub(t), dir: definition(t, serves),
		run: func(ctx context.Context, e tunnel.Endpoint, _ io.Writer) error {
			target := e.Args[len(e.Args)-1]
			started <- target

			<-ctx.Done()

			<-release

			return nil
		},
	}

	done := make(chan error, 1)

	go func() { done <- o.serve(ctx, "", io.Discard) }()

	var target string

	select {
	case target = <-started:
	case err := <-done:
		t.Fatalf("ended early: %v", err)
	}

	in := send(t, http.MethodPost, target, "/login", "token=any", nil) //nolint:bodyclose // send closes it
	if in.StatusCode != http.StatusSeeOther {
		t.Fatalf("sign-in = %d", in.StatusCode)
	}

	events := send(t, http.MethodGet, target, "/v1/events", "", in.Cookies()) //nolint:bodyclose // send closes it
	if first, err := events.Body.Read(make([]byte, 1)); events.StatusCode != http.StatusOK || first != 1 {
		t.Fatalf("event stream = %d, %v", events.StatusCode, err)
	}

	ended := make(chan struct{})

	go func() {
		defer close(ended)

		_, _ = io.Copy(io.Discard, events.Body)
	}()

	cancel()

	select {
	case <-ended:
	case <-time.After(patience):
		t.Error("the event stream is open while the program is still ending")
	}

	close(release)

	if err := <-done; err != nil {
		t.Errorf("serve = %v, want nil after the context ended", err)
	}
}

// slowListener takes until release to close.
type slowListener struct {
	net.Listener

	closing chan struct{}
	release chan struct{}
	once    sync.Once
}

func (l *slowListener) Close() error {
	l.once.Do(func() { close(l.closing) })
	<-l.release

	return l.Listener.Close()
}

// TestTunnel_TellsTheProgramToStopLast: the program hears of a stop only once the gateway is closed.
func TestTunnel_TellsTheProgramToStopLast(t *testing.T) {
	t.Parallel()

	inner, err := new(net.ListenConfig).Listen(t.Context(), "tcp", anyPort)
	if err != nil {
		t.Fatal(err)
	}

	ln := &slowListener{Listener: inner, closing: make(chan struct{}), release: make(chan struct{})}
	running := make(chan context.Context, 1)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan error, 1)

	go func() {
		done <- publish(ctx, ln, http.NotFoundHandler(), slog.New(slog.DiscardHandler), func(ctx context.Context) error {
			running <- ctx

			<-ctx.Done()

			return nil
		})
	}()

	program := <-running

	cancel()
	<-ln.closing

	if program.Err() != nil {
		t.Error("the program was told to stop while the gateway was still closing")
	}

	close(ln.release)

	if err := <-done; err != nil {
		t.Errorf("publish = %v, want nil after the context ended", err)
	}
}

// TestTunnel_CtrlCIsNotAFailure: a terminal sends Ctrl-C to the vendor's program too, which may
// then end before it is told to.
func TestTunnel_CtrlCIsNotAFailure(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	o := &tunnelOptions{
		id: mine, listen: anyPort, hub: remoteListener(t), dir: definition(t, serves),
		run: func(context.Context, tunnel.Endpoint, io.Writer) error {
			cancel()

			return tunnel.ErrEnded
		},
	}

	if err := o.serve(ctx, "", io.Discard); err != nil {
		t.Errorf("serve = %v, want nil", err)
	}
}

// lastConn takes until release to close.
type lastConn struct {
	net.Conn

	closing chan struct{}
	release chan struct{}
	once    *sync.Once
}

func (c lastConn) Close() error {
	c.once.Do(func() { close(c.closing) })
	<-c.release

	return c.Conn.Close()
}

// wrapListener hands out its connections through wrap.
type wrapListener struct {
	net.Listener

	wrap func(net.Conn) net.Conn
}

func (l wrapListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}

	return l.wrap(c), nil
}

// TestTunnel_WaitsForItsConnectionsBeforeTheProgram: the listener is closed before the connections
// are, and the program hears of the stop only after both.
func TestTunnel_WaitsForItsConnectionsBeforeTheProgram(t *testing.T) {
	t.Parallel()

	inner, err := new(net.ListenConfig).Listen(t.Context(), "tcp", anyPort)
	if err != nil {
		t.Fatal(err)
	}

	closing, release, once := make(chan struct{}), make(chan struct{}), &sync.Once{}
	ln := wrapListener{inner, func(c net.Conn) net.Conn { return lastConn{c, closing, release, once} }}
	running := make(chan context.Context, 1)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan error, 1)

	go func() {
		done <- publish(ctx, ln, http.NotFoundHandler(), slog.New(slog.DiscardHandler), func(ctx context.Context) error {
			running <- ctx

			<-ctx.Done()

			return nil
		})
	}()

	program := <-running
	_ = send(t, http.MethodGet, "http://"+inner.Addr().String(), "/", "", nil) //nolint:bodyclose // send closes it

	cancel()
	<-closing

	if program.Err() != nil {
		t.Error("the program was told to stop while a connection was still open")
	}

	close(release)

	if err := <-done; err != nil {
		t.Errorf("publish = %v, want nil after the context ended", err)
	}
}

func TestTunnel_IdleConnectionsEndAndLongAnswersDoNot(t *testing.T) {
	t.Parallel()

	srv := gatewayServer(http.NotFoundHandler(), slog.New(slog.DiscardHandler))
	if srv.IdleTimeout <= 0 || srv.ReadHeaderTimeout <= 0 {
		t.Errorf("an idle connection stays for %v, a header may take %v; both need a limit", srv.IdleTimeout, srv.ReadHeaderTimeout)
	}

	if srv.ReadTimeout != 0 || srv.WriteTimeout != 0 {
		t.Error("a limit on whole requests cuts event streams")
	}
}

func TestTunnel_FindsTheHubBesideIt(t *testing.T) {
	for listen, want := range map[string]string{
		"":                  "http://127.0.0.1:11976",
		"off":               "http://127.0.0.1:11976",
		"localhost:9443":    "http://localhost:9443",
		"[::1]:9443":        "http://[::1]:9443",
		"0.0.0.0:9443":      "http://127.0.0.1:9443",
		"[::]:9443":         "http://127.0.0.1:9443",
		":9443":             "http://127.0.0.1:9443",
		"192.168.1.10:9443": "http://192.168.1.10:9443", // refused later, as before
	} {
		t.Run(listen, func(t *testing.T) {
			t.Setenv(config.EnvRemoteListen, listen)

			if o := tunnelFlags(flag.NewFlagSet("", flag.ContinueOnError)); o.hub != want {
				t.Errorf("a hub that listens on %q: --tunnel-hub = %q, want %q", listen, o.hub, want)
			}
		})
	}
}

func TestTunnel_RefusesAWrongLogSetting(t *testing.T) {
	for _, name := range []string{config.EnvLogLevel, config.EnvLogFormat} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "loud")

			o := &tunnelOptions{
				id: mine, listen: anyPort, hub: remoteListener(t), dir: definition(t, serves),
				run: func(context.Context, tunnel.Endpoint, io.Writer) error { return nil },
			}

			if err := o.serve(t.Context(), "", io.Discard); err == nil || !strings.Contains(err.Error(), "loud") {
				t.Errorf("serve = %v, want a refusal of %q", err, "loud")
			}
		})
	}
}

func TestTunnel_EndsWithAnErrorWhenTheProgramDoes(t *testing.T) {
	t.Parallel()

	o := &tunnelOptions{id: mine, listen: anyPort, hub: remoteListener(t), dir: definition(t, "failing/cloudflared")}

	var out syncBuffer
	if err := o.serve(t.Context(), "", &out); !errors.Is(err, tunnel.ErrEnded) {
		t.Errorf("serve = %v, want ErrEnded", err)
	}
}

func TestTunnel_RefusesTheLocalWebAPIAndOtherMachines(t *testing.T) {
	t.Parallel()

	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) }))
	t.Cleanup(local.Close)

	var out syncBuffer

	err := run(t.Context(), []string{flagTunnel, mine, flagTunnelListen, anyPort, flagTunnelHub, local.URL}, &out)
	if !errors.Is(err, gateway.ErrHubNotGated) {
		t.Errorf("local web API: err = %v, want ErrHubNotGated", err)
	}

	if err := run(t.Context(), []string{flagTunnel, mine, flagTunnelHub, "http://192.168.1.10:11976"}, &out); err == nil {
		t.Error("a hub on another machine was accepted")
	}

	if err := run(t.Context(), []string{flagTunnel, mine, flagTunnelListen, "0.0.0.0:0", flagTunnelHub, remoteListener(t)}, &out); err == nil {
		t.Error("a gateway off loopback was accepted")
	}
}

func TestTunnel_RefusesSettingsThatDoNotApply(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		args []string
		want string // "" when they are allowed together
	}{
		{[]string{flagTunnel, mine, flagListen, anyPort}, flagListen},
		{[]string{flagTunnel, mine, flagHub, nowhere}, flagHub},
		{[]string{flagTunnel, mine, "--web-socket", "/tmp/s"}, "--web-socket"},
		{[]string{flagListen, anyPort, flagTunnelListen, anyPort}, flagTunnelListen},
		{[]string{flagTunnelHub, nowhere}, flagTunnelHub},
		{[]string{flagTunnel, mine, flagTunnelListen, anyPort, flagTunnelHub, nowhere, "--ui-dir", "."}, ""},
		{[]string{flagListen, anyPort, flagHub, nowhere, "--web-socket", "", "--ui-dir", "."}, ""},
	} {
		fs, _ := flags()
		if err := fs.Parse(tc.args); err != nil {
			t.Fatal(err)
		}

		err := checkTogether(fs)
		if (err == nil) != (tc.want == "") || err != nil && !strings.HasPrefix(err.Error(), tc.want+" ") {
			t.Errorf("%q: err = %v, want it to name %q", tc.args, err, tc.want)
		}
	}

	// Without the check this would serve the local panel, which is not for a tunnel.
	if err := run(t.Context(), []string{flagTunnelHub, nowhere, flagListen, "wrong"}, io.Discard); err == nil || !strings.Contains(err.Error(), "--tunnel-hub needs --tunnel") {
		t.Errorf("run = %v, want a refusal of --tunnel-hub", err)
	}

	err := run(t.Context(), []string{flagTunnel, "", flagTunnelListen, anyPort, flagTunnelHub, remoteListener(t)}, io.Discard)
	if !errors.Is(err, tunnel.ErrNoDefinition) {
		t.Errorf("an empty --tunnel: err = %v, want ErrNoDefinition", err)
	}
}

func TestTunnel_FindsDefinitionsInTheDataFolder(t *testing.T) {
	data := t.TempDir()
	t.Setenv(config.EnvData, data)

	err := run(t.Context(), []string{flagTunnel, mine, flagTunnelListen, anyPort, flagTunnelHub, remoteListener(t)}, io.Discard)
	if want := filepath.Join(data, "instance", "tunnels", mine+".json"); !errors.Is(err, tunnel.ErrNoDefinition) || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want ErrNoDefinition with %s", err, want)
	}

	t.Setenv(config.EnvData, "")
	t.Setenv("XDG_DATA_HOME", data)

	if dir, err := definitions(); err != nil || dir != filepath.Join(data, "agentink", "instance", "tunnels") {
		t.Errorf("the default folder is %q, %v", dir, err)
	}
}
