package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mkubasz/agentink/internal/daemon"
	"github.com/mkubasz/agentink/internal/daemon/ledger"
	"github.com/mkubasz/agentink/internal/daemon/spool"
	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/hosts/enrollhost"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

const (
	vps      = "vps-1"
	launchM1 = "launch m1" // as executor notes it
)

type memLog struct {
	mu     sync.Mutex
	events []eventlog.Envelope
}

func (l *memLog) Append(e eventlog.Envelope) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.events = append(l.events, e)

	return nil
}

// hub is the hub's real side of the link. Between it and the machine runs a cable
// that can be cut, as the SSH tunnel can.
type hub struct {
	hostpb.UnimplementedHostLinkServer

	t     *testing.T
	dir   string
	log   *memLog
	cable *cable

	enroll *enrollhost.Handler
	link   *hostlink.Handler
	hosts  *domain.Hosts
	stop   func()

	failing atomic.Int64 // Push calls that still fail
	failed  atomic.Int64
	losing  atomic.Int64           // replies to Push that still get lost
	slow    atomic.Int64           // nanoseconds before a Push is looked at
	mute    atomic.Bool            // no Hello
	refuses atomic.Bool            // questions are refused
	revoked atomic.Pointer[func()] // done once, before a revoked token gets its answer

	mu       sync.Mutex
	applied  []string
	times    []time.Time // of each activity applied
	missions []hostlink.Item
	branches []hostlink.Item
	lists    [][]*hostpb.HostMission // the machine's missions, at each connect
}

func (h *hub) Join(ctx context.Context, req *hostpb.JoinRequest) (*hostpb.JoinReply, error) {
	return h.enroll.JoinRPC(ctx, req)
}

// Authorize is the hub's guard.
func (h *hub) Authorize(ctx context.Context, method string) (context.Context, error) {
	ctx, err := h.enroll.Authorize(ctx, method)
	if grpcapi.Reason(err) == grpcapi.ReasonHostRevoked {
		if do := h.revoked.Swap(nil); do != nil {
			(*do)()
		}
	}

	return ctx, err
}

func (h *hub) Push(ctx context.Context, req *hostpb.PushRequest) (*hostpb.PushReply, error) {
	if len(req.GetItems()) > 0 && h.failing.Add(-1) >= 0 {
		h.failed.Add(1)

		return nil, status.Error(codes.Unavailable, "the disk is full")
	}

	select {
	case <-time.After(time.Duration(h.slow.Load())):
	case <-ctx.Done():
		return nil, status.FromContextError(ctx.Err()).Err()
	}

	reply, err := h.link.Push(ctx, req)
	if len(req.GetItems()) > 0 && h.losing.Add(-1) >= 0 {
		return nil, status.Error(codes.Unavailable, "the reply was lost")
	}

	return reply, err
}

func (h *hub) Commands(req *hostpb.CommandsRequest, out hostpb.HostLink_CommandsServer) error {
	if h.mute.Load() {
		<-out.Context().Done()

		return nil
	}

	h.mu.Lock()
	h.lists = append(h.lists, req.GetMissions())
	h.mu.Unlock()

	return h.link.Commands(req, out)
}

// Apply is the hub's sink of activity and of missions.
func (h *hub) Apply(_ context.Context, _ string, it hostlink.Item) (hostlink.Outcome, error) {
	if it.Kind == "question" && h.refuses.Load() {
		return hostlink.Outcome{State: hostlink.Refused, Reason: "the mission is not of this machine"}, nil
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	switch it.Kind {
	case "mission":
		h.missions = append(h.missions, it)
	case "branch":
		h.branches = append(h.branches, it)
	default:
		h.applied = append(h.applied, string(it.Payload))
		h.times = append(h.times, it.At)
	}

	return hostlink.Outcome{State: hostlink.Accepted}, nil
}

func (h *hub) got() []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return append([]string{}, h.applied...)
}

func startHub(t *testing.T) *hub {
	t.Helper()

	h := &hub{t: t, dir: t.TempDir(), log: &memLog{}, cable: layCable(t)}
	h.start()

	return h
}

// start is a start of agentinkd: the registrations come from the log, the rest from
// the directory.
func (h *hub) start() {
	h.t.Helper()

	h.hosts = domain.NewHosts()

	b := bus.New(h.log, slog.New(slog.DiscardHandler))
	b.Subscribe("hosts", func(_ context.Context, e eventlog.Envelope) error { return h.hosts.Apply(e) })

	for _, e := range h.log.events {
		b.Replay(h.t.Context(), e)
	}

	h.enroll = enrollhost.New(b, h.hosts, nil, func(string) bool { return true }, nil, nil)

	link, err := hostlink.New(hostlink.Config{Hosts: h.hosts, Dir: h.dir, Sinks: map[string]hostlink.Sink{activity: h, "mission": h, "question": h, "withdraw": h, "branch": h}})
	must(h.t, err)

	h.link = link
	b.React("link", link.HandleEvent, domain.EventHostProjectsSet, domain.EventHostJoined, domain.EventHostRevoked)

	ln, err := grpcapi.Listen(h.t.Context(), "127.0.0.1:0")
	must(h.t, err)

	srv, done := grpcapi.NewServer(h, h, nil), make(chan error, 1)

	go func() { done <- srv.Serve(ln) }()

	h.cable.plug(ln.Addr().String())

	h.stop = sync.OnceFunc(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		if err := errors.Join(srv.Shutdown(ctx), <-done); err != nil {
			h.t.Error(err)
		}
	})
	h.t.Cleanup(h.stop)
}

// machine registers a new machine and returns its data directory.
func (h *hub) machine() string {
	h.t.Helper()

	dir := h.t.TempDir()
	h.join(dir, h.cable.addr)

	return dir
}

// join registers the machine of dir, which reaches the hub at addr.
func (h *hub) join(dir, addr string) {
	h.t.Helper()

	c, err := h.enroll.Add(h.t.Context(), enrollhost.Add{Name: vps, Projects: []string{"agentink"}})
	must(h.t, err)

	_, err = daemon.Join(h.t.Context(), dir, addr, c.Secret, "v1")
	must(h.t, err)
}

func (h *hub) launch(mission string) string {
	h.t.Helper()

	return h.send(&hostpb.Command{Body: &hostpb.Command_Launch{Launch: &hostpb.Launch{MissionId: mission}}})
}

func (h *hub) send(c *hostpb.Command) string {
	h.t.Helper()

	id, err := h.link.Enqueue(h.t.Context(), vps, c)
	must(h.t, err)

	return id
}

// wantEnd waits for a command and checks how it ended.
func (h *hub) wantEnd(id, state string) {
	h.t.Helper()

	ctx, cancel := context.WithTimeout(h.t.Context(), time.Minute)
	defer cancel()

	out, err := h.link.Wait(ctx, vps, id)
	if err != nil || out.State != state {
		h.t.Fatalf("command %s ended %+v, %v; want %s", id, out, err, state)
	}
}

func (h *hub) reach() string {
	v := h.hosts.View(vps)
	h.link.Fill(&v)

	return v.Reach
}

// cable carries connections to the hub, whose port changes at each start.
type cable struct {
	addr string

	mu     sync.Mutex
	hub    string
	silent bool
	conns  []net.Conn
}

func layCable(t *testing.T) *cable {
	t.Helper()

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	must(t, err)

	c := &cable{addr: ln.Addr().String()}

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}

			go c.carry(conn)
		}
	}()

	t.Cleanup(func() { _ = ln.Close(); c.cut() })

	return c
}

func (c *cable) carry(near net.Conn) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.conns = append(c.conns, near)

	far, err := (&net.Dialer{Timeout: time.Minute}).DialContext(context.Background(), "tcp", c.hub)
	if err != nil {
		_ = near.Close()

		return
	}

	c.conns = append(c.conns, far)

	go c.copy(near, far)
	go c.copy(far, near)
}

func (c *cable) copy(to, from net.Conn) {
	defer c.drop(to) // one end gone, the other goes

	buf := make([]byte, 64<<10)

	for {
		n, err := from.Read(buf)

		c.mu.Lock()
		silent := c.silent
		c.mu.Unlock()

		if n > 0 && !silent {
			if _, err := to.Write(buf[:n]); err != nil {
				return
			}
		}

		if err != nil {
			return
		}
	}
}

// drop closes one end, unless the network is gone: then nobody hears of the other.
func (c *cable) drop(conn net.Conn) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.silent {
		_ = conn.Close()
	}
}

func (c *cable) plug(hub string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.hub = hub
}

func (c *cable) target() string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.hub
}

// hush swallows everything from now on, and nobody is told: a network that is gone.
func (c *cable) hush() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.silent = true
}

func (c *cable) cut() {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, conn := range c.conns {
		_ = conn.Close()
	}

	c.conns = nil
}

// executor runs what the test tells it to, and remembers the order.
type executor struct {
	do func(ctx context.Context, c *hostpb.Command) ledger.Outcome

	mu  sync.Mutex
	ran []string
}

func (e *executor) Execute(ctx context.Context, c *hostpb.Command) ledger.Outcome {
	what := "launch " + c.GetLaunch().GetMissionId()
	if s := c.GetStop(); s != nil {
		what = "stop " + s.GetMissionId()
	}

	if i := c.GetInput(); i != nil {
		what = "input " + i.GetText()
	}

	e.mu.Lock()
	e.ran = append(e.ran, what)
	e.mu.Unlock()

	if e.do != nil {
		return e.do(ctx, c)
	}

	return ledger.Outcome{State: ledger.StateDone}
}

func (e *executor) list() []string {
	e.mu.Lock()
	defer e.mu.Unlock()

	return append([]string{}, e.ran...)
}

type machine struct {
	*daemon.Daemon

	t      *testing.T
	socket string
	end    context.CancelFunc
	done   chan error
}

func quick(int) time.Duration { return 20 * time.Millisecond }

func socketPath(t *testing.T) string {
	t.Helper()

	dir, err := os.MkdirTemp("", "hd") //nolint:usetesting // a macOS socket path has at most 104 bytes
	must(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	return filepath.Join(dir, "d.sock")
}

// run starts the daemon on dir; stop ends it, and so does the test's end.
func run(t *testing.T, dir string, cfg daemon.Config) *machine {
	t.Helper()

	cfg.DataDir, cfg.Version, cfg.Socket = dir, "v1", socketPath(t)
	if cfg.Pause == nil {
		cfg.Pause = quick
	}

	// A git that another test forks holds a copy of the lock's descriptor until its exec,
	// so a daemon opened again at once may find the lock of the one just stopped.
	d, err := daemon.Open(cfg)
	for end := time.Now().Add(time.Minute); errors.Is(err, daemon.ErrRunning) && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)

		d, err = daemon.Open(cfg)
	}

	must(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	m := &machine{Daemon: d, t: t, socket: cfg.Socket, end: cancel, done: make(chan error, 1)}

	go func() { m.done <- errors.Join(d.Run(ctx), d.Close()) }()

	t.Cleanup(func() { _ = m.stop() })

	return m
}

func (m *machine) stop() error {
	m.end()

	select {
	case err := <-m.done:
		m.done <- err

		return err
	case <-time.After(time.Minute):
		m.t.Error("the daemon did not stop")

		return nil
	}
}

func (m *machine) waitLink(want string) api.HostSelf {
	m.t.Helper()

	var st api.HostSelf

	eventually(m.t, "link "+want, func() bool { st = m.Status(); return st.Link == want })

	return st
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()

	for end := time.Now().Add(time.Minute); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not in time: %s", what)
		}
	}
}

// spooled puts an item into the spool of a machine whose daemon does not run.
func spooled(t *testing.T, dir, kind string, payload any) {
	t.Helper()

	raw, err := json.Marshal(payload)
	must(t, err)

	sp := openSpool(t, dir)
	_, err = sp.Add(&hostpb.Item{Kind: kind, Project: "agentink", MissionId: "m1", Payload: raw}, "")
	must(t, err)
}

const (
	activity = "activity"
	branch   = "branch"
	question = "question"
	untaken  = "wish" // a kind that no hub takes
	accepted = "accepted"
)

func openSpool(t *testing.T, dir string) *spool.Spool {
	t.Helper()

	s, err := spool.OpenSpool(dir, nil)
	must(t, err)

	return s
}

// copyDir copies a directory whose owner may be writing: a temporary file that was listed can be renamed before
// it is read, and then the copy starts again.
func copyDir(t *testing.T, from string) string {
	t.Helper()

	_, err := os.Stat(from)
	must(t, err)

	for {
		to := t.TempDir()

		err := os.CopyFS(to, os.DirFS(from))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}

		must(t, err)

		return to
	}
}

func must(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}
