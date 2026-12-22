package grpcapi_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"

	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// link is a HostLink whose calls the test steers.
type link struct {
	hostpb.UnimplementedHostLinkServer

	push   func(context.Context, *hostpb.PushRequest) (*hostpb.PushReply, error)
	opened chan struct{}
}

func (l *link) Push(ctx context.Context, req *hostpb.PushRequest) (*hostpb.PushReply, error) {
	return l.push(ctx, req)
}

func (l *link) Commands(_ *hostpb.CommandsRequest, stream hostpb.HostLink_CommandsServer) error {
	if err := stream.Send(&hostpb.Command{Id: "hello"}); err != nil {
		return err
	}

	close(l.opened)
	<-stream.Context().Done()

	return nil
}

// openGuard lets every call in under one host's name.
type openGuard struct{}

func (openGuard) Authorize(ctx context.Context, _ string) (context.Context, error) {
	grpcapi.NameHost(ctx, "vps-1")

	return ctx, nil
}

type closedGuard struct{}

func (closedGuard) Authorize(ctx context.Context, _ string) (context.Context, error) {
	return ctx, grpcapi.Fail(codes.Unauthenticated, grpcapi.ReasonTokenUnknown, "this hub does not know the token")
}

// syncBuffer is a log sink that the server and the test share.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

type running struct {
	srv    *grpcapi.Server
	client hostpb.HostLinkClient
	addr   string
	log    *syncBuffer
	served chan error
}

func serve(t *testing.T, l hostpb.HostLinkServer, g grpcapi.Guard) *running {
	t.Helper()

	ln, err := grpcapi.Listen(t.Context(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	r := &running{addr: ln.Addr().String(), log: &syncBuffer{}, served: make(chan error, 1)}
	r.srv = grpcapi.NewServer(l, g, slog.New(slog.NewTextHandler(r.log, &slog.HandlerOptions{Level: slog.LevelDebug})))

	go func() { r.served <- r.srv.Serve(ln) }()

	conn, err := grpcapi.Dial(r.addr)
	if err != nil {
		t.Fatal(err)
	}

	r.client = hostpb.NewHostLinkClient(conn)

	t.Cleanup(func() {
		_ = conn.Close()

		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()

		_ = r.srv.Shutdown(ctx)
	})

	return r
}

func TestHostListener_ServesOnlyHostLink(t *testing.T) {
	t.Parallel()

	r := serve(t, &link{}, closedGuard{})

	// No method but Join answers without a token.
	ctx := t.Context()
	calls := map[string]func() error{
		"Push":  func() error { _, err := r.client.Push(ctx, &hostpb.PushRequest{}); return err },
		"Spec":  func() error { _, err := r.client.Spec(ctx, &hostpb.SpecRequest{}); return err },
		"Notes": func() error { _, err := r.client.Notes(ctx, &hostpb.NotesRequest{}); return err },
		"Commands": func() error {
			s, err := r.client.Commands(ctx, &hostpb.CommandsRequest{})
			if err != nil {
				return err
			}

			_, err = s.Recv()

			return err
		},
	}

	for name, call := range calls {
		if err := call(); status.Code(err) != codes.Unauthenticated || grpcapi.Reason(err) != grpcapi.ReasonTokenUnknown {
			t.Errorf("%s without a token: %v, reason %q", name, err, grpcapi.Reason(err))
		}
	}

	// Join reaches the service: it is the link above that does not have it.
	if _, err := r.client.Join(ctx, &hostpb.JoinRequest{}); status.Code(err) != codes.Unimplemented {
		t.Errorf("Join was stopped before the service: %v", err)
	}

	// No other gRPC service: no health, no reflection.
	conn, err := grpcapi.Dial(r.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close() //nolint:errcheck // the test is over

	if _, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{}); status.Code(err) != codes.Unimplemented {
		t.Errorf("another service answers: %v", err)
	}

	if services := r.srv.Services(); len(services) != 1 || services[0] != "agentink.host.v1.HostLink" {
		t.Errorf("services = %v", services)
	}

	// The panel and the Inbox do not answer here.
	for _, path := range []string{"/", "/v1/inbox", "/v1/missions", "/v1/hosts", "/healthz/live"} {
		if resp := plainHTTP(t, r.addr, path); resp != "" {
			t.Errorf("GET %s over HTTP/1.1 answered %q", path, resp)
		}
	}
}

// plainHTTP sends an HTTP/1.1 request and returns the status line, if any.
func plainHTTP(t *testing.T, addr, path string) string {
	t.Helper()

	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close() //nolint:errcheck // the test is over

	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\n\r\n", path, addr)

	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		return ""
	}
	defer resp.Body.Close() //nolint:errcheck // the test is over

	return resp.Status
}

func TestHostListener_RefusesPublicAddress(t *testing.T) {
	t.Parallel()

	for _, addr := range []string{"0.0.0.0:0", ":0", "[::]:0", "192.168.1.4:8091", "example.com:8091", "127.0.0.1", ""} {
		ln, err := grpcapi.Listen(t.Context(), addr)
		if err == nil {
			_ = ln.Close()

			t.Errorf("Listen(%q) was allowed", addr)
		}
	}
}

func TestHostListener_ShutdownWithOpenStream(t *testing.T) {
	t.Parallel()

	l := &link{opened: make(chan struct{})}
	r := serve(t, l, openGuard{})

	stream, err := r.client.Commands(t.Context(), &hostpb.CommandsRequest{})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := stream.Recv(); err != nil {
		t.Fatal(err)
	}

	<-l.opened

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	start := time.Now()

	if err := r.srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("an open stream held the shutdown for %v", took)
	}

	if _, err := stream.Recv(); err == nil {
		t.Fatal("the stream went on after the shutdown")
	}

	if err := <-r.served; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

// TestHostListener_ShutdownWithSilentConnection: a connection that never says
// anything must not hold the stop for as long as the stop may take.
func TestHostListener_ShutdownWithSilentConnection(t *testing.T) {
	t.Parallel()

	r := serve(t, &link{}, openGuard{})

	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close() //nolint:errcheck // the test is over

	time.Sleep(100 * time.Millisecond) // until the server has accepted it

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	began := time.Now()

	if err := r.srv.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}

	if took := time.Since(began); took > 8*time.Second {
		t.Fatalf("the stop took %s", took)
	}
}

func TestHostListener_ShutdownWaitsForPush(t *testing.T) {
	t.Parallel()

	inside, release := make(chan struct{}), make(chan struct{})
	l := &link{push: func(context.Context, *hostpb.PushRequest) (*hostpb.PushReply, error) {
		close(inside)
		<-release

		return &hostpb.PushReply{Results: []*hostpb.ItemResult{{State: "accepted"}}}, nil
	}}
	r := serve(t, l, openGuard{})

	type answer struct {
		reply *hostpb.PushReply
		err   error
	}

	pushed := make(chan answer, 1)

	go func() {
		reply, err := r.client.Push(context.Background(), &hostpb.PushRequest{})
		pushed <- answer{reply, err}
	}()

	<-inside

	down := make(chan error, 1)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		down <- r.srv.Shutdown(ctx)
	}()

	select {
	case err := <-down:
		t.Fatalf("Shutdown returned while a push was running: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	close(release)

	if err := <-down; err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	if got := <-pushed; got.err != nil || len(got.reply.GetResults()) != 1 {
		t.Fatalf("the running push was lost: %+v", got)
	}
}

// A call that does not end by itself is cancelled while there is still time, and
// Shutdown returns only when it is out: the stores close after that.
func TestHostListener_ShutdownCancelsStuckPush(t *testing.T) {
	t.Parallel()

	inside, out := make(chan struct{}), make(chan struct{})
	l := &link{push: func(ctx context.Context, _ *hostpb.PushRequest) (*hostpb.PushReply, error) {
		close(inside)
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond)
		close(out)

		return nil, ctx.Err()
	}}
	r := serve(t, l, openGuard{})

	go func() { _, _ = r.client.Push(context.Background(), &hostpb.PushRequest{}) }()

	<-inside

	ctx, cancel := context.WithTimeout(context.Background(), 900*time.Millisecond)
	defer cancel()

	if err := r.srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	select {
	case <-out:
	default:
		t.Fatal("Shutdown returned while the call was still running")
	}
}

func TestHostListener_PanicIsContained(t *testing.T) {
	t.Parallel()

	first := true
	l := &link{push: func(context.Context, *hostpb.PushRequest) (*hostpb.PushReply, error) {
		if first {
			first = false

			panic("boom")
		}

		return &hostpb.PushReply{}, nil
	}}
	r := serve(t, l, openGuard{})

	_, err := r.client.Push(t.Context(), &hostpb.PushRequest{})
	if status.Code(err) != codes.Internal || strings.Contains(err.Error(), "boom") {
		t.Fatalf("after a panic: %v", err)
	}

	if _, err := r.client.Push(t.Context(), &hostpb.PushRequest{}); err != nil {
		t.Fatalf("the server did not survive the panic: %v", err)
	}

	if log := r.log.String(); !strings.Contains(log, "boom") || !strings.Contains(log, "server_test.go") {
		t.Fatalf("the panic or its stack is not in the log:\n%s", log)
	}
}

func TestHostListener_LimitsAndAccessLog(t *testing.T) {
	t.Parallel()

	const mib = 1 << 20

	l := &link{push: func(context.Context, *hostpb.PushRequest) (*hostpb.PushReply, error) { return &hostpb.PushReply{}, nil }}
	r := serve(t, l, openGuard{})
	blob := func(n int) []byte { return bytes.Repeat([]byte("x"), n) }
	many := make([]*hostpb.Item, 201)

	for i := range many {
		many[i] = &hostpb.Item{Kind: "activity"}
	}

	cases := map[string]struct {
		items []*hostpb.Item
		ok    bool
	}{
		"one full item":     {[]*hostpb.Item{{Payload: blob(mib), Text: blob(mib), Base: blob(mib)}}, true},
		"payload too large": {[]*hostpb.Item{{Payload: blob(mib + 1)}}, false},
		"text too large":    {[]*hostpb.Item{{Text: blob(mib + 1)}}, false},
		"base too large":    {[]*hostpb.Item{{Base: blob(mib + 1)}}, false},
		"rest too large":    {[]*hostpb.Item{{Kind: string(blob(64<<10 + 1))}}, false},
		"200 items":         {many[:200], true},
		"201 items":         {many, false},
		"batch over 2 MiB":  {[]*hostpb.Item{{Text: blob(mib)}, {Text: blob(mib)}, {Text: blob(1)}}, false},
	}

	for name, tc := range cases {
		_, err := r.client.Push(t.Context(), &hostpb.PushRequest{Items: tc.items})
		if tc.ok && err != nil {
			t.Errorf("%s: %v", name, err)
		}

		if !tc.ok && (status.Code(err) != codes.ResourceExhausted || grpcapi.Reason(err) != grpcapi.ReasonTooLarge) {
			t.Errorf("%s: %v, reason %q", name, err, grpcapi.Reason(err))
		}
	}

	log := r.log.String()
	for _, want := range []string{"request.method=/agentink.host.v1.HostLink/Push", "request.host=vps-1", "response.code=ResourceExhausted", "response.duration_ms="} {
		if !strings.Contains(log, want) {
			t.Errorf("the access log lacks %q:\n%s", want, log)
		}
	}

	if strings.Contains(log, "xxxx") {
		t.Error("a payload is in the log")
	}
}

func TestReason_OfOtherErrors(t *testing.T) {
	t.Parallel()

	for _, err := range []error{nil, io.EOF, errors.New("x"), status.Error(codes.Internal, "x")} {
		if got := grpcapi.Reason(err); got != "" {
			t.Errorf("Reason(%v) = %q", err, got)
		}
	}
}
