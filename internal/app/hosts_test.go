package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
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

	"google.golang.org/grpc/metadata"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/daemon"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

const hostName = "vps-1"

// hostHub is a hub whose machines' port is open; it keeps everything it logs.
type hostHub struct {
	*client.Client

	app     *app.App
	dataDir string
	addr    string
	log     *lockedBuffer
	stop    func()
}

// lockedBuffer is the hub's log output: its gRPC handlers write it while a test reads.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

func startHostHub(t *testing.T) *hostHub {
	t.Helper()

	return startHostHubOn(t, t.TempDir())
}

func startHostHubOn(t *testing.T, dataDir string) *hostHub {
	t.Helper()

	h := &hostHub{dataDir: dataDir, log: &lockedBuffer{}}
	logger := slog.New(slog.NewJSONHandler(h.log, &slog.HandlerOptions{Level: slog.LevelDebug}))

	a, err := app.New(config.Config{DataDir: h.dataDir}, "test", logger)
	if err != nil {
		t.Fatal(err)
	}

	ln, err := grpcapi.Listen(t.Context(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	h.app, h.addr = a, ln.Addr().String()
	a.SetHostAddr(h.addr)

	srv, web, done := a.HostServer(), httptest.NewServer(a.Handler()), make(chan error, 1)

	go func() { done <- srv.Serve(ln) }()

	h.Client = client.NewHTTP(web.URL, web.Client())

	// The order agentinkd has: no call may write once the stores are closed.
	stopped := false
	h.stop = func() {
		if stopped {
			return
		}

		stopped = true
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)

		defer cancel()

		if err := srv.Shutdown(ctx); err != nil {
			t.Errorf("shutdown: %v", err)
		}

		if err := <-done; err != nil {
			t.Errorf("serve: %v", err)
		}

		web.Close()

		if err := a.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	}
	t.Cleanup(h.stop)

	return h
}

func (h *hostHub) addProject(t *testing.T, slug string) {
	t.Helper()

	if _, err := h.RegisterProject(t.Context(), api.RegisterProjectRequest{Slug: slug, Path: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
}

func TestHost_TokenNeverStoredOrLogged(t *testing.T) {
	t.Parallel()

	h := startHostHub(t)
	h.addProject(t, "agentink")

	added, err := h.AddHost(t.Context(), api.AddHostRequest{Name: hostName, Projects: []string{"agentink"}})
	if err != nil {
		t.Fatal(err)
	}

	if added.Listen != h.addr || added.Host.Reach != api.HostNeverJoined {
		t.Fatalf("added = %+v", added)
	}

	machine := t.TempDir()

	id, err := daemon.Join(t.Context(), machine, h.addr, added.Code, "v1")
	if err != nil {
		t.Fatal(err)
	}

	if id.Host != hostName || id.Token == "" {
		t.Fatalf("identity = %+v", id)
	}

	if _, err := daemon.Join(t.Context(), machine, h.addr, added.Code, "v1"); err == nil || !strings.Contains(err.Error(), "agentink-cli host add") {
		t.Fatalf("the code worked twice, or the refusal says nothing: %v", err)
	}

	// Only the account of the daemon reads the token on the machine.
	if info, err := os.Stat(filepath.Join(machine, "host", "identity.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("identity file: %v, %v", info, err)
	}

	h.stop()
	h.wantNowhere(t, added.Code, id.Token)

	// The check above looks where the machine is recorded.
	if fileWith(t, h.dataDir, id.InstallID) == "" {
		t.Error("no file of the hub names the installation")
	}
}

// wantNowhere fails when a secret is in the hub's files or in what it logged.
func (h *hostHub) wantNowhere(t *testing.T, secrets ...string) {
	t.Helper()

	for _, secret := range secrets {
		if strings.Contains(h.log.String(), secret) {
			t.Error("a secret is in the hub's log output")
		}

		if path := fileWith(t, h.dataDir, secret); path != "" {
			t.Errorf("a secret is in %s", path)
		}
	}
}

// fileWith returns a file under root that holds text.
func fileWith(t *testing.T, root, text string) string {
	t.Helper()

	found := ""

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		raw, err := os.ReadFile(path) //nolint:gosec // a file of the test's own directory
		if bytes.Contains(raw, []byte(text)) {
			found = path
		}

		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	return found
}

// TestHostsAPI_MatchesPanelFixtures keeps the panel's examples and the hub's
// answer the same shape: the panel's tests read the same files.
func TestHostsAPI_MatchesPanelFixtures(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob(filepath.Join("..", "..", "desktop", "ui", "tests", "fixtures", "hosts", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("fixtures: %v, %v", files, err)
	}

	reaches := map[string]api.Host{}

	for _, path := range files {
		raw, err := os.ReadFile(path) //nolint:gosec // a fixture of this repository
		if err != nil {
			t.Fatal(err)
		}

		var host api.Host

		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()

		if err := dec.Decode(&host); err != nil {
			t.Fatalf("%s: %v", path, err)
		}

		// Every field the hub would send is in the file, and none more.
		got, err := json.MarshalIndent(host, "", "  ")
		if err != nil {
			t.Fatal(err)
		}

		if want := bytes.TrimSpace(raw); !bytes.Equal(got, want) {
			t.Errorf("%s differs from what the hub sends:\n%s", path, got)
		}

		if len(host.Attention)+len(host.Warnings) == 0 {
			reaches[host.Reach] = host
		}
	}

	for _, reach := range []string{
		api.HostNeverJoined, api.HostConnected, api.HostReconnecting, api.HostUnknown, api.HostIncompatible, api.HostRevoked,
	} {
		if _, ok := reaches[reach]; !ok {
			t.Errorf("no fixture shows a machine that is %s", reach)
		}
	}

	// What the hub answers for a machine in two of these states.
	h := startHostHub(t)
	h.addProject(t, "agentink")

	want := reaches[api.HostNeverJoined]

	if _, err := h.AddHost(t.Context(), api.AddHostRequest{Name: want.Name, SSH: want.SSH, Projects: want.Projects}); err != nil {
		t.Fatal(err)
	}

	sameHost(t, h, want)

	want = reaches[api.HostRevoked]
	want.Version = "" // this one never joined

	if err := h.RevokeHost(t.Context(), want.Name, false); err != nil {
		t.Fatal(err)
	}

	sameHost(t, h, want)
}

func sameHost(t *testing.T, h *hostHub, want api.Host) {
	t.Helper()

	res, err := h.Hosts(t.Context())
	if err != nil || len(res.Hosts) != 1 {
		t.Fatalf("hosts: %+v, %v", res, err)
	}

	got, _ := json.Marshal(res.Hosts[0])
	if exp, _ := json.Marshal(want); !bytes.Equal(got, exp) {
		t.Errorf("the hub sends\n%s\nthe fixture has\n%s", got, exp)
	}
}

// TestHostRoutes_PanelOnlyReads: a page in the browser sees machines and cannot
// register one.
func TestHostRoutes_PanelOnlyReads(t *testing.T) {
	t.Parallel()

	h := startHostHub(t)
	if err := h.pushState(t, h.join(t, hostName), &hostpb.HostState{Refused: []*hostpb.Refused{{Id: "01A", Kind: "note"}}}); err != nil {
		t.Fatal(err)
	}

	web := httptest.NewServer(h.app.WebHandler())
	t.Cleanup(web.Close)

	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/v1/hosts", http.StatusOK},
		{http.MethodPost, "/v1/hosts", http.StatusMethodNotAllowed}, // the path exists for GET; with no "/" panel handler the mux says 405, not 404
		{http.MethodPost, "/v1/hosts/vps-1/projects/agentink", http.StatusNotFound},
		{http.MethodDelete, "/v1/hosts/vps-1", http.StatusNotFound},
		{http.MethodDelete, "/v1/hosts/vps-1/attention/01A", http.StatusNoContent},
		{http.MethodDelete, "/v1/hosts/vps-1/attention/01A", http.StatusNotFound}, // it is gone
	} {
		req, err := http.NewRequestWithContext(t.Context(), tc.method, web.URL+tc.path, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}

		req.Header.Set("Content-Type", "application/json")

		res, err := web.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}

		_ = res.Body.Close()

		if res.StatusCode != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, res.StatusCode, tc.want)
		}
	}
}

// TestHostRoutes_NotForTheNetwork: with --http-allow-any the panel's port answers
// the network: the list names SSH addresses and projects, and nobody from outside
// takes an entry off the owner's list. A DELETE that is let in finds no machine.
func TestHostRoutes_NotForTheNetwork(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		open         bool
		peer         string
		list, remove int
	}{
		{false, "127.0.0.1:5000", http.StatusOK, http.StatusNotFound},
		{false, "192.168.1.20:5000", http.StatusForbidden, http.StatusForbidden},
		{true, "192.168.1.20:5000", http.StatusForbidden, http.StatusForbidden},
	} {
		a, err := app.New(config.Config{DataDir: t.TempDir(), HTTPAllowAny: tc.open}, "test", nil)
		if err != nil {
			t.Fatal(err)
		}

		ask := func(method, path string) int {
			req := httptest.NewRequestWithContext(t.Context(), method, "http://127.0.0.1:8090"+path, nil)
			req.RemoteAddr = tc.peer
			req.Header.Set("Content-Type", "application/json")

			rec := httptest.NewRecorder()
			a.WebHandler().ServeHTTP(rec, req)

			return rec.Code
		}

		if list, remove := ask(http.MethodGet, "/v1/hosts"), ask(http.MethodDelete, "/v1/hosts/vps-1/attention/01A"); list != tc.list || remove != tc.remove {
			t.Errorf("%+v: got %d and %d", tc, list, remove)
		}

		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}
}

func TestHostJoin_RefusesPublicAddress(t *testing.T) {
	t.Parallel()

	for _, addr := range []string{"0.0.0.0:7443", "192.0.2.1:7443", "vps.example:7443", "127.0.0.1"} {
		dir := t.TempDir()
		if _, err := daemon.Join(t.Context(), dir, addr, "CODE", "v1"); err == nil {
			t.Errorf("%s: joined", addr)
		}

		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("%s: a refused join left %v", addr, entries)
		}
	}
}

// TestHosts_SurviveRestart: a hub that forgot its machines would cut them all off.
func TestHosts_SurviveRestart(t *testing.T) {
	t.Parallel()

	h := startHostHub(t)
	tokens := map[string]daemon.Identity{}

	for _, name := range []string{hostName, "vps-2"} {
		added, err := h.AddHost(t.Context(), api.AddHostRequest{Name: name})
		if err != nil {
			t.Fatal(err)
		}

		if tokens[name], err = daemon.Join(t.Context(), t.TempDir(), h.addr, added.Code, "v1"); err != nil {
			t.Fatal(err)
		}
	}

	if err := h.RevokeHost(t.Context(), "vps-2", false); err != nil {
		t.Fatal(err)
	}

	h.stop()
	h = startHostHubOn(t, h.dataDir)

	if err := push(t, h.addr, tokens[hostName]); err != nil {
		t.Errorf("the machine's token after a restart: %v", err)
	}

	if err := push(t, h.addr, tokens["vps-2"]); grpcapi.Reason(err) != grpcapi.ReasonHostRevoked {
		t.Errorf("the revoked token after a restart: %v", err)
	}
}

// TestHosts_RevokeSurvivesACrash: the hub stopped between the event and the
// machine's commands; the name's next registration must not get the old ones.
func TestHosts_RevokeSurvivesACrash(t *testing.T) {
	t.Parallel()

	h := startHostHub(t)
	h.join(t, hostName)

	link := filepath.Join(h.dataDir, "hosts", "links", hostName, "link.json")
	queue := filepath.Join(h.dataDir, "hosts", "links", hostName, "commands")

	if _, err := h.app.HostLink().Enqueue(t.Context(), hostName, &hostpb.Command{Body: &hostpb.Command_Stop{Stop: &hostpb.Stop{MissionId: "m1"}}}); err != nil {
		t.Fatal(err)
	}

	waiting := t.TempDir()
	if err := os.CopyFS(waiting, os.DirFS(filepath.Dir(link))); err != nil {
		t.Fatal(err)
	}

	if err := h.RevokeHost(t.Context(), hostName, false); err != nil {
		t.Fatal(err)
	}

	if left, _ := os.ReadDir(queue); len(left) != 0 {
		t.Fatalf("a revoke left %v", left)
	}

	h.stop()

	if err := errors.Join(os.RemoveAll(filepath.Dir(link)), os.CopyFS(filepath.Dir(link), os.DirFS(waiting))); err != nil {
		t.Fatal(err)
	}

	if left, _ := os.ReadDir(queue); len(left) != 1 {
		t.Fatalf("the copy holds %v", left)
	}

	h = startHostHubOn(t, h.dataDir)

	if left, _ := os.ReadDir(queue); len(left) != 0 {
		t.Fatalf("still waiting: %v", left)
	}

	// The revoke stays in the log. A later start reads it again, and the commands of
	// the registration that came after it are not its business.
	h.join(t, hostName)

	if _, err := h.app.HostLink().Enqueue(t.Context(), hostName, &hostpb.Command{Body: &hostpb.Command_Stop{Stop: &hostpb.Stop{MissionId: "m2"}}}); err != nil {
		t.Fatal(err)
	}

	h.stop()
	startHostHubOn(t, h.dataDir)

	if left, _ := os.ReadDir(queue); len(left) != 1 {
		t.Fatalf("a replayed revoke left %v", left)
	}
}

func (h *hostHub) join(t *testing.T, name string) daemon.Identity {
	t.Helper()

	added, err := h.AddHost(t.Context(), api.AddHostRequest{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	id, err := daemon.Join(t.Context(), t.TempDir(), h.addr, added.Code, "v1")
	if err != nil {
		t.Fatal(err)
	}

	return id
}

func push(t *testing.T, addr string, id daemon.Identity) error {
	t.Helper()

	return (&hostHub{addr: addr}).pushState(t, id, nil)
}

func (h *hostHub) pushState(t *testing.T, id daemon.Identity, state *hostpb.HostState) error {
	t.Helper()

	conn, err := grpcapi.Dial(h.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close() //nolint:errcheck // one call

	ctx := metadata.AppendToOutgoingContext(t.Context(), grpcapi.MetaAuthorization, "Bearer "+id.Token,
		grpcapi.MetaInstall, id.InstallID, grpcapi.MetaProtocol, "1")
	_, err = hostpb.NewHostLinkClient(conn).Push(ctx, &hostpb.PushRequest{State: state})

	return err //nolint:wrapcheck // the test reads its code
}

// TestHostJoin_KeepsInstallWhenHubIsAway: when the answer is lost, the next try
// must come from the same installation.
func TestHostJoin_KeepsInstallWhenHubIsAway(t *testing.T) {
	t.Parallel()

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	addr := ln.Addr().String()
	_ = ln.Close()
	dir := t.TempDir()

	if _, err := daemon.Join(t.Context(), dir, addr, "CODE", "v1"); err == nil || !strings.Contains(err.Error(), "tunnel") {
		t.Fatalf("join with no hub: %v", err)
	}

	before, err := daemon.LoadIdentity(dir)
	if err != nil || before.InstallID == "" || before.Token != "" {
		t.Fatalf("identity after a failed join = %+v, %v", before, err)
	}

	h := startHostHub(t)

	added, err := h.AddHost(t.Context(), api.AddHostRequest{Name: hostName})
	if err != nil {
		t.Fatal(err)
	}

	after, err := daemon.Join(t.Context(), dir, h.addr, added.Code, "v1")
	if err != nil || after.InstallID != before.InstallID {
		t.Fatalf("join again = %+v, %v", after, err)
	}
}
