package hostlink_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

const (
	vps         = "vps-1"
	kindUnknown = "news"
	project     = "agentink"
	epochA      = "01MA00000000000000000000AA"
	epochB      = "01MA00000000000000000000BB"
	kind        = "activity"
)

// sink remembers what it applied and fails or refuses on demand.
type sink struct {
	mu      sync.Mutex
	applied []string
	answer  func(hostlink.Item) (hostlink.Outcome, error)
}

func (s *sink) Apply(_ context.Context, _ string, it hostlink.Item) (hostlink.Outcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.answer != nil {
		if out, err := s.answer(it); err != nil || out.State != hostlink.Accepted {
			return out, err
		}
	}

	s.applied = append(s.applied, fmt.Sprintf("%s:%d", it.Epoch[len(it.Epoch)-2:], it.N))

	return hostlink.Outcome{State: hostlink.Accepted}, nil
}

// hub is the slice behind a real gRPC server, with one registered machine.
type hub struct {
	*hostlink.Handler

	t      *testing.T
	dir    string
	hosts  *domain.Hosts
	sink   *sink
	logs   *bytes.Buffer // read it after stop
	client hostpb.HostLinkClient
	stop   func()

	mu        sync.Mutex
	now       time.Time
	ended     []string
	broken    error    // what the end of a command answers
	connected []string // the machines whose stream got its Hello
}

type service struct {
	hostpb.UnimplementedHostLinkServer

	link *hostlink.Handler
}

func (s service) Push(ctx context.Context, req *hostpb.PushRequest) (*hostpb.PushReply, error) {
	return s.link.Push(ctx, req)
}

func (s service) Commands(req *hostpb.CommandsRequest, out hostpb.HostLink_CommandsServer) error {
	return s.link.Commands(req, out)
}

type guard struct{}

func (guard) Authorize(ctx context.Context, _ string) (context.Context, error) {
	return domain.WithHost(ctx, vps), nil
}

func startHub(t *testing.T) *hub {
	t.Helper()

	h := &hub{t: t, dir: filepath.Join(t.TempDir(), "links"), hosts: domain.NewHosts(), sink: &sink{}, logs: &bytes.Buffer{}, now: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)}
	h.event(domain.EventHostAdded, domain.Added{Name: vps, CodeHash: "c"})
	h.event(domain.EventHostProjectsSet, domain.ProjectsSet{Name: vps, Projects: []string{project}})
	h.joined("t", "1")
	h.start()

	return h
}

// start opens the slice on the hub's directory, as a new start of agentink-service does.
func (h *hub) start() {
	h.t.Helper()

	l, err := hostlink.New(hostlink.Config{
		Hosts: h.hosts, Dir: h.dir, Sinks: map[string]hostlink.Sink{kind: h.sink, "changes": h.sink}, Settled: h.settled, Now: h.clock,
		Connected: func(host string) {
			h.mu.Lock()
			defer h.mu.Unlock()

			h.connected = append(h.connected, host)
		},
		Logger: slog.New(slog.NewTextHandler(h.logs, nil)),
	})
	if err != nil {
		h.t.Fatal(err)
	}

	ln, err := grpcapi.Listen(h.t.Context(), "127.0.0.1:0")
	if err != nil {
		h.t.Fatal(err)
	}

	srv, done := grpcapi.NewServer(service{link: l}, guard{}, slog.New(slog.DiscardHandler)), make(chan error, 1)

	go func() { done <- srv.Serve(ln) }()

	conn, err := grpcapi.Dial(ln.Addr().String())
	if err != nil {
		h.t.Fatal(err)
	}

	h.Handler, h.client = l, hostpb.NewHostLinkClient(conn)

	h.stop = sync.OnceFunc(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := errors.Join(srv.Shutdown(ctx), <-done, conn.Close()); err != nil {
			h.t.Error(err)
		}
	})
	h.t.Cleanup(h.stop)
}

func (h *hub) restart() {
	h.t.Helper()
	h.stop()
	h.start()
}

func (h *hub) clock() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.now
}

func (h *hub) advance(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.now = h.now.Add(d)
}

func (h *hub) settled(_ context.Context, _ string, cmd *hostpb.Command, out hostlink.Outcome) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.broken != nil {
		return h.broken
	}

	h.ended = append(h.ended, cmd.GetId()+" "+out.State+" "+out.Reason)

	return nil
}

// event does what the bus does: the projection first, then the slice.
func (h *hub) event(typ string, data any) {
	h.t.Helper()

	raw, err := json.Marshal(data)
	if err != nil {
		h.t.Fatal(err)
	}

	e := eventlog.Envelope{Type: typ, Data: raw, At: h.clock()}
	if err := h.hosts.Apply(e); err != nil {
		h.t.Fatal(err)
	}

	if h.Handler == nil {
		return
	}

	if err := h.HandleEvent(h.t.Context(), e); err != nil {
		h.t.Fatal(err)
	}
}

func item(epoch string, n uint64) *hostpb.Item {
	return &hostpb.Item{Seq: &hostpb.Seq{Epoch: epoch, N: n}, Kind: kind, Project: project, Payload: []byte(`{}`)}
}

func (h *hub) push(items ...*hostpb.Item) string {
	h.t.Helper()

	reply, err := h.client.Push(h.t.Context(), &hostpb.PushRequest{Items: items})
	if err != nil {
		h.t.Fatal(err)
	}

	states := make([]string, 0, len(reply.GetResults()))
	for _, r := range reply.GetResults() {
		states = append(states, r.GetState())
	}

	return strings.Join(states, ",")
}

func (h *hub) connect(done ...*hostpb.Seq) hostpb.HostLink_CommandsClient {
	h.t.Helper()

	s, err := h.client.Commands(h.t.Context(), &hostpb.CommandsRequest{Done: done, State: &hostpb.HostState{Version: "2", Limit: 3}})
	if err != nil {
		h.t.Fatal(err)
	}

	return s
}

func (h *hub) recv(s hostpb.HostLink_CommandsClient) *hostpb.Command {
	h.t.Helper()

	c, err := s.Recv()
	if err != nil {
		h.t.Fatal(err)
	}

	return c
}

func (h *hub) enqueue(c *hostpb.Command) string {
	h.t.Helper()

	id, err := h.Enqueue(h.t.Context(), vps, c)
	if err != nil {
		h.t.Fatal(err)
	}

	return id
}

func launch(mission string) *hostpb.Command {
	return &hostpb.Command{Body: &hostpb.Command_Launch{Launch: &hostpb.Launch{MissionId: mission}}}
}

func outcome(n uint64, command, state string) *hostpb.Item {
	it := item(epochA, n)
	it.Kind, it.Project = "outcome", ""
	it.Payload, _ = json.Marshal(map[string]string{"command_id": command, "state": state, "reason": "because"})

	return it
}

func (h *hub) view() api.Host {
	v := h.hosts.View(vps)
	h.Fill(&v)

	return v
}

func (h *hub) waitReach(want string) {
	h.t.Helper()

	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		got := h.view().Reach
		if got == want {
			return
		}

		if time.Now().After(end) {
			h.t.Fatalf("reach = %q, want %q", got, want)
		}
	}
}

func TestHostLink_ReplayedBatchAppliesOnce(t *testing.T) {
	t.Parallel()

	h := startHub(t)

	if got := h.push(item(epochA, 1), item(epochA, 3)); got != "accepted,accepted" {
		t.Fatalf("first time: %s", got)
	}

	// The reply was lost, the hub was started again, and one item is new.
	h.restart()

	if got := h.push(item(epochA, 1), item(epochA, 3), item(epochA, 4)); got != "duplicate,duplicate,accepted" {
		t.Fatalf("second time: %s", got)
	}

	if want := []string{"AA:1", "AA:3", "AA:4"}; !slices.Equal(h.sink.applied, want) {
		t.Fatalf("applied %v, want %v", h.sink.applied, want)
	}
}

func TestHostLink_RestoredHostStillDelivers(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	h.push(item(epochA, 500))

	// A machine brought back from a copy counts from one again, in a new epoch.
	if got := h.push(item(epochB, 1), item(epochB, 2)); got != "accepted,accepted" {
		t.Fatalf("results = %s", got)
	}

	// What was still in its spool keeps its old epoch.
	if got := h.push(item(epochA, 499), item(epochA, 501)); got != "duplicate,accepted" {
		t.Fatalf("results = %s", got)
	}
}

func TestHostLink_BatchStopsAtFirstError(t *testing.T) {
	t.Parallel()

	for name, fail := range map[string]func() (hostlink.Outcome, error){
		"error":       func() (hostlink.Outcome, error) { return hostlink.Outcome{}, errors.New("disk") },
		"panic":       func() (hostlink.Outcome, error) { panic("boom") },
		"odd outcome": func() (hostlink.Outcome, error) { return hostlink.Outcome{State: "maybe"}, nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h, broken := startHub(t), true
			h.sink.answer = func(it hostlink.Item) (hostlink.Outcome, error) {
				if it.N == 2 && broken {
					return fail()
				}

				return hostlink.Outcome{State: hostlink.Accepted}, nil
			}

			if got := h.push(item(epochA, 1), item(epochA, 2), item(epochA, 3)); got != hostlink.Accepted {
				t.Fatalf("results = %q, want only the first", got)
			}

			broken = false

			if got := h.push(item(epochA, 2), item(epochA, 3)); got != "accepted,accepted" {
				t.Fatalf("after the repair: %q", got)
			}

			if want := []string{"AA:1", "AA:2", "AA:3"}; !slices.Equal(h.sink.applied, want) {
				t.Fatalf("applied %v", h.sink.applied)
			}
		})
	}
}

func TestHostLink_RefusedItemDoesNotBlockQueue(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	h.sink.answer = func(it hostlink.Item) (hostlink.Outcome, error) {
		if it.N == 1 {
			return hostlink.Outcome{State: hostlink.Refused, Reason: "bad"}, nil
		}

		return hostlink.Outcome{State: hostlink.Accepted}, nil
	}

	unknown := item(epochA, 2)
	unknown.Kind = kindUnknown

	if got := h.push(item(epochA, 1), unknown, item("short", 3), item(epochA, 4)); got != "refused,refused,refused,accepted" {
		t.Fatalf("results = %s", got)
	}

	// A refusal is final, and the machine may not have heard of it: it hears the same
	// again, also after a restart, and the sink is not asked.
	h.sink.answer = nil
	h.restart()

	reply, err := h.client.Push(t.Context(), &hostpb.PushRequest{Items: []*hostpb.Item{item(epochA, 1), item(epochA, 4)}})
	if err != nil {
		t.Fatal(err)
	}

	if r := reply.GetResults(); r[0].GetState() != hostlink.Refused || r[0].GetReason() != "bad" || r[1].GetState() != hostlink.Duplicate {
		t.Fatalf("again: %v", r)
	}
}

// TestHostLink_RefusalSurvivesAFailedSave: the machine gets an error instead of the
// refusal, and asks again when there is space.
func TestHostLink_RefusalSurvivesAFailedSave(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	h.push(item(epochA, 1))

	unknown := item(epochA, 2)
	unknown.Kind = kindUnknown

	h.full(true)

	if _, err := h.client.Push(t.Context(), &hostpb.PushRequest{Items: []*hostpb.Item{unknown}}); status.Code(err) != codes.Unavailable {
		t.Fatalf("push on a full disk: %v", err)
	}

	h.full(false)

	if got := h.push(unknown); got != hostlink.Refused {
		t.Fatalf("again: %s", got)
	}
}

// TestHostLink_RecordIsBounded: whatever numbers a machine makes up, the hub's file
// about it stays small, and the epoch in use is not forgotten.
func TestHostLink_RecordIsBounded(t *testing.T) {
	t.Parallel()

	h := startHub(t)

	var items []*hostpb.Item

	for i := range 1100 {
		it := item(fmt.Sprintf("01MB%022d", i), 1)
		it.Kind = kindUnknown
		items = append(items, it)
	}

	for chunk := range slices.Chunk(items, grpcapi.MaxBatchItems) {
		h.push(chunk...)
	}

	// The clock of the machine was set back: its new epoch is the lowest.
	if got := h.push(item(epochA, 1)); got != hostlink.Accepted {
		t.Fatalf("results = %s", got)
	}

	if got := h.push(item(epochA, 1)); got != hostlink.Duplicate {
		t.Fatalf("again: %s", got)
	}

	var stored struct {
		Cursors  map[string]uint64 `json:"cursors"`
		Refusals []any             `json:"refusals"`
	}

	raw, err := os.ReadFile(filepath.Join(h.dir, vps, "link.json"))
	if err = errors.Join(err, json.Unmarshal(raw, &stored)); err != nil || len(stored.Cursors) != 1000 || len(stored.Refusals) != 200 {
		t.Fatalf("%d cursors, %d refusals, %v", len(stored.Cursors), len(stored.Refusals), err)
	}

	for _, epoch := range []string{strings.Repeat("\x1b", 26), strings.ToLower(epochA), strings.Repeat("Z", 26)} {
		if got := h.push(item(epoch, 1)); got != hostlink.Refused {
			t.Errorf("epoch %q: %s", epoch, got)
		}
	}
}

// full takes the space from the machine's record.
func (h *hub) full(on bool) {
	h.t.Helper()

	mode := os.FileMode(0o700)
	if on {
		mode = 0o500
	}

	if err := os.Chmod(filepath.Join(h.dir, vps), mode); err != nil {
		h.t.Fatal(err)
	}
}

func TestHost_UngrantedProjectIsRefused(t *testing.T) {
	t.Parallel()

	h := startHub(t)

	other, none, changes := item(epochA, 1), item(epochA, 2), item(epochA, 3)
	other.Project, none.Project = "secret", ""
	changes.Kind, changes.Project = "changes", ""

	// Only what can belong to a session outside any project comes without one.
	if got := h.push(other, none, changes); got != "refused,accepted,refused" {
		t.Fatalf("results = %s", got)
	}

	if want := []string{"AA:2"}; !slices.Equal(h.sink.applied, want) {
		t.Fatalf("applied %v", h.sink.applied)
	}
}

func TestHostLink_SkippedItemIsRecorded(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	it := item(epochA, 7)
	it.Kind, it.Project, it.Payload = "skipped", "", []byte(`{"kind":"activity","reason":"hub error"}`)

	if got := h.push(it); got != hostlink.Accepted {
		t.Fatalf("results = %s", got)
	}

	if got := h.push(item(epochA, 7)); got != hostlink.Duplicate {
		t.Fatalf("the cursor did not pass the skipped item: %s", got)
	}

	h.stop()

	if got := h.logs.String(); !strings.Contains(got, "set an item aside") || !strings.Contains(got, "kind=activity") || !strings.Contains(got, "n=7") {
		t.Fatalf("log: %s", got)
	}
}

func TestHostLink_FullDiskFailsTheCall(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	h.push(item(epochA, 1))

	h.full(true)

	_, err := h.client.Push(t.Context(), &hostpb.PushRequest{Items: []*hostpb.Item{item(epochA, 2)}})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("push on a full disk: %v", err)
	}

	h.full(false)

	// It was applied, so it is not applied again.
	if got := h.push(item(epochA, 2)); got != hostlink.Duplicate {
		t.Fatalf("again: %s", got)
	}
}

func TestHostLink_CommandsWaitInOrder(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	first := h.enqueue(launch("m1"))

	// The clock is set back between two starts: the order is the one they were made in.
	h.restart()
	h.advance(-time.Hour)

	second := h.enqueue(launch("m2"))
	s := h.connect()

	hello := h.recv(s)
	if b := hello.GetHello(); b == nil || hello.GetSeq() != nil || !slices.Equal(b.GetProjects(), []string{project}) || b.GetZone() == "" || b.GetHubTime() == "" {
		t.Fatalf("hello = %v", hello)
	}

	a, b := h.recv(s), h.recv(s)
	if a.GetId() != first || b.GetId() != second {
		t.Fatalf("got %v then %v", a, b)
	}

	h.restart()
	s = h.connect()
	h.recv(s)

	if a, b := h.recv(s), h.recv(s); a.GetId() != first || b.GetId() != second || a.GetSeq().GetEpoch() == b.GetSeq().GetEpoch() {
		t.Fatalf("after a restart: %v then %v", a, b)
	}

	// One made while the stream is open comes at once, and nothing comes twice.
	third := h.enqueue(launch("m3"))
	if c := h.recv(s); c.GetId() != third {
		t.Fatalf("got %v, want the third", c)
	}

	h.event(domain.EventHostProjectsSet, domain.ProjectsSet{Name: vps, Projects: []string{project, "notes"}})

	if g := h.recv(s).GetGrants(); !slices.Equal(g.GetProjects(), []string{project, "notes"}) {
		t.Fatalf("grants = %v", g)
	}
}

func TestHostLink_OutcomeEndsCommand(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	id := h.enqueue(launch("m1"))

	short, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()

	if _, err := h.Wait(short, vps, id); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait without an outcome: %v", err)
	}

	got := make(chan hostlink.Outcome, 1)

	go func() {
		out, _ := h.Wait(t.Context(), vps, id)
		got <- out
	}()

	time.Sleep(10 * time.Millisecond)

	if res := h.push(outcome(1, id, "done"), outcome(2, id, "done"), outcome(3, id, "perhaps")); res != "accepted,duplicate,refused" {
		t.Fatalf("results = %s", res)
	}

	want := hostlink.Outcome{State: hostlink.Done, Reason: "because"}
	if out := <-got; out != want {
		t.Fatalf("outcome = %+v", out)
	}

	if out, err := h.Wait(t.Context(), vps, id); err != nil || out != want {
		t.Fatalf("late wait = %+v, %v", out, err)
	}

	if _, err := h.Wait(t.Context(), vps, "nothing"); !errors.Is(err, hostlink.ErrNoCommand) {
		t.Fatalf("unknown command: %v", err)
	}

	// It is gone for good, also after a restart.
	h.restart()

	s := h.connect()
	h.recv(s)

	next := h.enqueue(launch("m2"))
	if c := h.recv(s); c.GetId() != next {
		t.Fatalf("an ended command came again: %v", c)
	}
}

func TestHostLink_LateCommandsDoNotRun(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	input := h.enqueue(&hostpb.Command{Body: &hostpb.Command_Input{Input: &hostpb.Input{MissionId: "m0"}}})
	received, missed := h.enqueue(launch("m1")), ""

	s := h.connect()
	h.recv(s)
	h.recv(s)
	seq := h.recv(s).GetSeq()

	missed = h.enqueue(launch("m2"))
	stop := h.enqueue(&hostpb.Command{Body: &hostpb.Command_Stop{Stop: &hostpb.Stop{MissionId: "m2"}}})

	h.advance(11 * time.Minute)

	// The machine has the first two; the others were lost on the way.
	s = h.connect(seq)
	h.recv(s)

	if c := h.recv(s); c.GetId() != input {
		t.Fatalf("got %v, want the received input", c)
	}

	if c := h.recv(s); c.GetId() != received {
		t.Fatalf("got %v, want the received launch", c)
	}

	if c := h.recv(s); c.GetId() != stop {
		t.Fatalf("got %v, want the stop", c)
	}

	if want := []string{missed + " refused did not reach vps-1"}; !slices.Equal(h.ended, want) {
		t.Fatalf("ended %v, want %v", h.ended, want)
	}
}

func TestHostLink_SecondStreamReplacesFirst(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	first := h.connect()
	h.recv(first)

	second := h.connect()
	h.recv(second)

	if _, err := first.Recv(); status.Code(err) != codes.Aborted {
		t.Fatalf("the first stream: %v", err)
	}

	// The end of the first one does not make the machine look away.
	time.Sleep(20 * time.Millisecond)
	h.waitReach(api.HostConnected)

	id := h.enqueue(launch("m1"))
	if c := h.recv(second); c.GetId() != id {
		t.Fatalf("got %v", c)
	}
}

func TestHostLink_ConnectedIsToldAfterHello(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	s := h.connect()

	if c := h.recv(s); c.GetHello() == nil {
		t.Fatalf("first: %v", c)
	}

	deadline := time.Now().Add(5 * time.Second)

	for {
		h.mu.Lock()
		got := slices.Clone(h.connected)
		h.mu.Unlock()

		if slices.Equal(got, []string{vps}) {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("told: %v", got)
		}

		time.Sleep(5 * time.Millisecond)
	}
}

func TestHostLink_RevokeEndsStreamAndCommands(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	s := h.connect()
	h.recv(s)

	id := h.enqueue(launch("m1"))
	h.recv(s)
	h.event(domain.EventHostRevoked, domain.Revoked{Name: vps})

	if _, err := s.Recv(); status.Code(err) != codes.PermissionDenied || grpcapi.Reason(err) != grpcapi.ReasonHostRevoked {
		t.Fatalf("the stream: %v", err)
	}

	if want := []string{id + " refused host revoked"}; !slices.Equal(h.ended, want) {
		t.Fatalf("ended %v", h.ended)
	}

	if _, err := h.Enqueue(t.Context(), vps, launch("m2")); !errors.Is(err, hostlink.ErrNoHost) {
		t.Fatalf("a command for a revoked machine: %v", err)
	}

	if _, err := h.connect().Recv(); grpcapi.Reason(err) != grpcapi.ReasonHostRevoked {
		t.Fatalf("a new stream: %v", err)
	}
}

func TestHostLink_Reach(t *testing.T) {
	t.Parallel()

	h := startHub(t)

	if v := h.view(); v.Reach != api.HostUnknown || v.LastSeen != "" {
		t.Fatalf("before the first call: %+v", v)
	}

	h.recv(h.connect())

	if v := h.view(); v.Reach != api.HostConnected || v.Limit != 3 || v.Version != "2" {
		t.Fatalf("connected: %+v", v)
	}

	h.restart()

	if v := h.view(); v.Reach != api.HostReconnecting || v.LastSeen != "2026-12-20T09:00:00.000Z" {
		t.Fatalf("just gone: %+v", v)
	}

	h.advance(time.Minute)

	if v := h.view(); v.Reach != api.HostUnknown || v.LastSeen == "" {
		t.Fatalf("a minute later: %+v", v)
	}
}

func TestHostLink_LargestItemFits(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	it, full := item(epochA, 1), make([]byte, 1<<20)
	it.Payload, it.Text, it.Base = full, full, full

	if got := h.push(it); got != hostlink.Accepted {
		t.Fatalf("results = %s", got)
	}
}

func TestHostsAPI_DismissAttention(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	refused := []*hostpb.Refused{
		{Id: "01A", Kind: "spec", Reason: "no \x1b[31msuch\nproject", At: "2026-12-20T08:00:00.000Z"},
		{Kind: "note", Reason: "nobody could dismiss it"},
		{Id: "01B", Kind: "note", Reason: strings.Repeat("x", 5000), At: "yesterday"},
	}
	push := func() {
		if _, err := h.client.Push(t.Context(), &hostpb.PushRequest{State: &hostpb.HostState{Refused: refused, Warnings: []string{"a\nb\u202ec\u2028d"}}}); err != nil {
			t.Fatal(err)
		}
	}
	push()

	v := h.view()
	if len(v.Attention) != 2 || v.Attention[0].Reason != "no  [31msuch project" || len(v.Attention[1].Reason) != 300 ||
		v.Attention[1].At != "2026-12-20T09:00:00.000Z" || !slices.Equal(v.Warnings, []string{"a b c d"}) {
		t.Fatalf("view = %+v", v)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("DELETE /v1/hosts/{name}/attention/{id}", h.HandleDismiss)

	dismiss := func(path string) int {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodDelete, path, nil))

		return rec.Code
	}

	for path, want := range map[string]int{
		"/v1/hosts/vps-1/attention/01C": http.StatusNotFound, "/v1/hosts/vps-9/attention/01A": http.StatusNotFound,
	} {
		if got := dismiss(path); got != want {
			t.Errorf("%s = %d, want %d", path, got, want)
		}
	}

	if got := dismiss("/v1/hosts/vps-1/attention/01A"); got != http.StatusNoContent {
		t.Fatalf("dismiss = %d", got)
	}

	// The machine goes on listing it, also under a new registration, and the hub may
	// be started again.
	push()
	h.joined("t", "1")
	h.restart()
	push()

	if a := h.view().Attention; len(a) != 1 || a[0].ID != "01B" {
		t.Fatalf("attention = %+v", a)
	}
}

func TestHostLink_DamagedCursorStopsTheStart(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	h.push(item(epochA, 1))
	h.stop()

	if err := os.WriteFile(filepath.Join(h.dir, vps, "link.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := hostlink.New(hostlink.Config{Hosts: h.hosts, Dir: h.dir}); err == nil || !strings.Contains(err.Error(), vps) {
		t.Fatalf("err = %v", err)
	}
}

// TestHostLink_WaitingCountsWhatIsLeft: the machine counts before the batch is settled.
func TestHostLink_WaitingCountsWhatIsLeft(t *testing.T) {
	t.Parallel()

	h := startHub(t)

	for n, want := range []int{2, 1, 0} {
		if _, err := h.client.Push(t.Context(), &hostpb.PushRequest{
			Items: []*hostpb.Item{item(epochA, uint64(n+1))}, State: &hostpb.HostState{WaitingItems: uint64(want + 1)}, //nolint:gosec // small
		}); err != nil {
			t.Fatal(err)
		}

		if v := h.view(); v.WaitingItems != want {
			t.Fatalf("waiting %d, want %d", v.WaitingItems, want)
		}
	}
}

// TestHostLink_RecoverEndsOldCommands: the hub stopped after the event of a revoke
// and before its commands ended.
func TestHostLink_RecoverEndsOldCommands(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	id := h.enqueue(launch("m1"))

	if err := h.Recover(t.Context()); err != nil || len(h.ended) != 0 {
		t.Fatalf("a registered machine lost %v, %v", h.ended, err)
	}

	raw, _ := json.Marshal(domain.Revoked{Name: vps})
	if err := h.hosts.Apply(eventlog.Envelope{Type: domain.EventHostRevoked, Data: raw, At: h.clock()}); err != nil {
		t.Fatal(err)
	}

	h.restart()

	if err := h.Recover(t.Context()); err != nil || !slices.Equal(h.ended, []string{id + " refused host revoked"}) {
		t.Fatalf("ended %v, %v", h.ended, err)
	}

	h.rejoin()

	s := h.connect()
	h.recv(s)

	if fresh := h.enqueue(launch("m2")); h.recv(s).GetId() != fresh {
		t.Fatal("the new registration got an old command")
	}
}

// TestHostLink_FailedRevokeIsFinishedFirst: the commands could not be ended when the
// machine was revoked, and then another one took the name.
func TestHostLink_FailedRevokeIsFinishedFirst(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	id := h.enqueue(launch("m1"))
	h.breakEnds(errors.New("disk"))

	raw, _ := json.Marshal(domain.Revoked{Name: vps})
	e := eventlog.Envelope{Type: domain.EventHostRevoked, Data: raw, At: h.clock()}

	if err := errors.Join(h.hosts.Apply(e)); err != nil {
		t.Fatal(err)
	}

	if err := h.HandleEvent(t.Context(), e); err == nil {
		t.Fatal("the revoke says that it ended the commands")
	}

	h.rejoin()
	h.restart() // the hub has only its disk to know whose the command was

	fresh := h.enqueue(launch("m2"))

	if _, err := h.connect().Recv(); status.Code(err) != codes.Unavailable {
		t.Fatalf("a stream before the old commands ended: %v", err)
	}

	h.breakEnds(nil)

	s := h.connect()
	h.recv(s)

	if c := h.recv(s); c.GetId() != fresh || !slices.Equal(h.ended, []string{id + " refused host revoked"}) {
		t.Fatalf("got %v, ended %v", c, h.ended)
	}
}

func (h *hub) breakEnds(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.broken = err
}

// rejoin registers a machine under the same name.
func (h *hub) rejoin() {
	h.t.Helper()
	h.event(domain.EventHostAdded, domain.Added{Name: vps, CodeHash: "d"})
	h.event(domain.EventHostProjectsSet, domain.ProjectsSet{Name: vps, Projects: []string{project}})
	h.joined("u", "1")
}

// TestHostLink_JoinStartsAgain: the stream of the token before is ended, and what
// the machine said under it is not shown as the new one's. Its items stay settled.
func TestHostLink_JoinStartsAgain(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	h.push(item(epochA, 1))

	unknown := item(epochA, 2)
	unknown.Kind = kindUnknown
	h.push(unknown)

	s := h.connect()
	h.recv(s)
	h.joined("u", "9")

	if _, err := s.Recv(); status.Code(err) != codes.Aborted {
		t.Fatalf("the old stream: %v", err)
	}

	if v := h.view(); v.Limit != 0 || v.Version != "9" {
		t.Fatalf("view = %+v", v)
	}

	if got := h.push(item(epochA, 1)); got != hostlink.Duplicate {
		t.Fatalf("again: %s", got)
	}

	if got := h.push(unknown); got != hostlink.Refused {
		t.Fatalf("a refusal after the join: %s", got)
	}
}

func (h *hub) joined(tokenHash, version string) {
	h.t.Helper()
	h.event(domain.EventHostJoined, domain.Joined{Name: vps, InstallID: "0123456789abcdef", TokenHash: tokenHash, Version: version})
}

// TestHostLink_RevokeInsideABatch: the rest stays with the machine, and no refusal
// is left behind for the next registration.
func TestHostLink_RevokeInsideABatch(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	h.sink.answer = func(hostlink.Item) (hostlink.Outcome, error) {
		raw, _ := json.Marshal(domain.Revoked{Name: vps})

		return hostlink.Outcome{State: hostlink.Accepted}, h.hosts.Apply(eventlog.Envelope{Type: domain.EventHostRevoked, Data: raw, At: h.clock()})
	}

	if _, err := h.client.Push(t.Context(), &hostpb.PushRequest{Items: []*hostpb.Item{item(epochA, 1), item(epochA, 2)}}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("push = %v", err)
	}

	h.sink.answer = nil
	h.rejoin()

	if got := h.push(item(epochA, 1)) + " " + h.push(item(epochA, 2)); got != hostlink.Duplicate+" "+hostlink.Accepted {
		t.Fatalf("after the next join: %s", got)
	}
}

// TestHostLink_GapGoesOnTheAttentionList: the activity a full spool dropped is not
// lost silently. The owner sees how much and when, once, also after a restart.
func TestHostLink_GapGoesOnTheAttentionList(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	it := item(epochA, 3)
	it.Kind, it.Project, it.Payload = "gap", "", []byte(`{"from":"2026-12-20T08:00:00Z","to":"2026-12-20T09:00:00Z","count":42}`)

	if got := h.push(it); got != hostlink.Accepted {
		t.Fatalf("results = %s", got)
	}

	h.restart()

	a := h.view().Attention
	if len(a) != 1 || a[0].Kind != "activity_gap" || a[0].At != "2026-12-20T09:00:00.000Z" || !strings.Contains(a[0].Reason, "42 activity entries") {
		t.Fatalf("attention = %+v", a)
	}

	// The panel says it in its own words: the numbers come apart.
	if a[0].Count != 42 || a[0].From != "2026-12-20T08:00:00.000Z" || a[0].To != a[0].At {
		t.Fatalf("count %d, from %q, to %q", a[0].Count, a[0].From, a[0].To)
	}
}
