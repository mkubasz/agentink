// Package grpcapi is the transport of the host link (ADR 0022): the listener
// that serves one gRPC service to registered machines, and the way a machine
// dials it. It holds the limits, the keepalive, the shutdown, the panic catch
// and the access log. Who may call is the Guard's business.
package grpcapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"runtime/debug"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// Protocol is the version of the link. It goes up when an older daemon cannot
// read a change; added fields do not raise it.
const Protocol = 1

// Metadata keys of every call but Join.
const (
	MetaAuthorization = "authorization"
	MetaProtocol      = "x-agentink-protocol"
	MetaInstall       = "x-agentink-install"
)

// Limits of one message. MaxMessage leaves room for one item with every part full.
const (
	MaxMessage    = 4 << 20
	MaxBatchBytes = 2 << 20
	MaxBatchItems = 200
	MaxPartBytes  = 1 << 20
	MaxRestBytes  = 64 << 10

	maxHeaderBytes = 16 << 10
	maxStreams     = 32
	handshakeLimit = 5 * time.Second // also how long a silent connection can delay Shutdown
)

// Both sides ping a silent link. minPing is below pingEvery on purpose: with
// gRPC's default of five minutes the server drops a healthy link as "too many pings".
const (
	pingEvery   = 20 * time.Second
	pingTimeout = 10 * time.Second
	minPing     = 10 * time.Second
)

// Guard decides whether a call goes in. It is asked for every method but Join,
// and may add what it found to the context.
type Guard interface {
	Authorize(ctx context.Context, method string) (context.Context, error)
}

// Server is the listener's server. Make one with NewServer, run Serve once.
type Server struct {
	rpc     *grpc.Server
	guard   Guard
	logger  *slog.Logger
	closing chan struct{} // closed when Shutdown starts: open streams end

	mu      sync.Mutex
	running int
	sealed  bool          // no call goes in any more
	idle    chan struct{} // closed when sealed and nothing runs
	once    sync.Once
}

// NewServer returns a server of link and of nothing else.
func NewServer(link hostpb.HostLinkServer, guard Guard, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	s := &Server{guard: guard, logger: logger, closing: make(chan struct{}), idle: make(chan struct{})}
	s.rpc = grpc.NewServer(
		grpc.MaxRecvMsgSize(MaxMessage),
		grpc.MaxSendMsgSize(MaxMessage),
		grpc.MaxHeaderListSize(maxHeaderBytes),
		grpc.MaxConcurrentStreams(maxStreams),
		grpc.ConnectionTimeout(handshakeLimit),
		grpc.KeepaliveParams(keepalive.ServerParameters{Time: pingEvery, Timeout: pingTimeout}),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: minPing, PermitWithoutStream: true}),
		grpc.UnaryInterceptor(s.unary),
		grpc.StreamInterceptor(s.stream),
	)
	hostpb.RegisterHostLinkServer(s.rpc, link)

	return s
}

// Listen binds the port of the host link; only a loopback address is taken.
func Listen(ctx context.Context, addr string) (net.Listener, error) {
	local, err := config.LoopbackAddr(addr)
	if err != nil {
		return nil, err
	}

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", local)
	if err != nil {
		return nil, fmt.Errorf("grpcapi: listen %s: %w", local, err)
	}

	return ln, nil
}

// Serve answers on ln until Shutdown, which makes it return nil.
func (s *Server) Serve(ln net.Listener) error {
	if err := s.rpc.Serve(ln); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		return fmt.Errorf("grpcapi: serve: %w", err)
	}

	return nil
}

// Services names what the server answers.
func (s *Server) Services() []string {
	var out []string
	for name := range s.rpc.GetServiceInfo() {
		out = append(out, name)
	}

	return out
}

// Shutdown ends the open streams at once and lets running calls finish. When two
// thirds of ctx's time are gone the rest is cancelled. It returns nil only when
// no call runs, so the caller can close what the calls write to.
func (s *Server) Shutdown(ctx context.Context) error {
	s.once.Do(func() { close(s.closing) })

	graceful := make(chan struct{})

	go func() {
		defer close(graceful)

		s.rpc.GracefulStop()
	}()

	soft, cancel := softLimit(ctx)
	defer cancel()

	select {
	case <-graceful:
	case <-soft.Done():
		s.rpc.Stop()
	}

	s.seal()

	select {
	case <-s.idle:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("grpcapi: calls still running: %w", ctx.Err())
	}
}

// softLimit ends after two thirds of the time ctx has left.
func softLimit(ctx context.Context) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}

	return context.WithTimeout(ctx, time.Until(deadline)*2/3)
}

// enter counts a call in. After seal it lets nothing in: gRPC may have accepted
// a call whose handler has not started yet.
func (s *Server) enter() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.sealed {
		return false
	}

	s.running++

	return true
}

func (s *Server) leave() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.running--
	if s.sealed && s.running == 0 {
		close(s.idle)
	}
}

func (s *Server) seal() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.sealed {
		return
	}

	s.sealed = true
	if s.running == 0 {
		close(s.idle)
	}
}

type callKey struct{}

// call is what the access log learns about a call on its way.
type call struct{ host string }

// NameHost tells the access log whose call this is. The Guard calls it, also
// before it refuses a machine that it recognised.
func NameHost(ctx context.Context, host string) {
	if c, ok := ctx.Value(callKey{}).(*call); ok {
		c.host = host
	}
}

func (s *Server) unary(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
	var reply any

	err := s.around(ctx, info.FullMethod, func(ctx context.Context) error {
		if err := checkLimits(req); err != nil {
			return err
		}

		var err error

		reply, err = next(ctx, req)

		return err
	})

	return reply, err
}

func (s *Server) stream(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) error {
	ctx, cancel := context.WithCancel(ss.Context())
	defer cancel()

	go func() {
		select {
		case <-s.closing:
			cancel()
		case <-ctx.Done():
		}
	}()

	return s.around(ctx, info.FullMethod, func(ctx context.Context) error {
		return next(srv, &boundStream{ServerStream: ss, ctx: ctx})
	})
}

// boundStream gives a handler the context that Shutdown ends.
type boundStream struct {
	grpc.ServerStream

	ctx context.Context //nolint:containedctx // grpc.ServerStream hands its context out by a method
}

func (b *boundStream) Context() context.Context { return b.ctx }

// around is what every call goes through: count, access log, panic catch, guard.
func (s *Server) around(ctx context.Context, method string, run func(context.Context) error) (err error) {
	if !s.enter() {
		return status.Error(codes.Unavailable, "the hub is shutting down")
	}
	defer s.leave()

	c := &call{}
	start := time.Now()

	defer func() {
		s.logger.Info("host call",
			slog.Group("request", slog.String("method", method), slog.String("host", c.host)),
			slog.Group("response", slog.String("code", status.Code(err).String()), slog.Int64("duration_ms", time.Since(start).Milliseconds())),
		)
	}()

	defer func() {
		if rec := recover(); rec != nil {
			s.logger.Error("host call panicked", slog.String("method", method), slog.Any("panic", rec), slog.String("stack", string(debug.Stack())))

			err = status.Error(codes.Internal, "internal error")
		}
	}()

	ctx = context.WithValue(ctx, callKey{}, c)

	if method != hostpb.HostLink_Join_FullMethodName {
		if ctx, err = s.guard.Authorize(ctx, method); err != nil {
			return err
		}
	}

	return run(ctx)
}

// checkLimits holds a push to the sizes both sides agreed on. A batch over the
// limit is sent again item by item, so one item alone may be larger than a batch.
func checkLimits(req any) error {
	push, ok := req.(*hostpb.PushRequest)
	if !ok {
		return nil
	}

	items, total := push.GetItems(), 0

	for _, it := range items {
		parts := len(it.GetPayload()) + len(it.GetText()) + len(it.GetBase())
		size := proto.Size(it)
		total += size

		if max(len(it.GetPayload()), len(it.GetText()), len(it.GetBase())) > MaxPartBytes || size-parts > MaxRestBytes {
			return Fail(codes.ResourceExhausted, ReasonTooLarge, "an item is over its limit")
		}
	}

	if len(items) > MaxBatchItems || (len(items) > 1 && total > MaxBatchBytes) {
		return Fail(codes.ResourceExhausted, ReasonTooLarge, "the batch is over its limit: send the items one by one")
	}

	return nil
}
