package hostlink

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// Why the hub ends a stream that works.
var (
	errReplaced = status.Error(codes.Aborted, "the machine opened a newer stream")
	errRevoked  = grpcapi.Fail(codes.PermissionDenied, grpcapi.ReasonHostRevoked, "the machine was revoked")
)

// stream is one open Commands call.
type stream struct {
	wake chan struct{} // something to send
	end  context.CancelCauseFunc
}

// signal says that there may be something to send; a closed link has no stream.
func (s *stream) signal() {
	if s == nil {
		return
	}

	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (l *link) endStream(cause error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.stream != nil {
		l.stream.end(cause)
	}
}

// Commands is a machine's open stream: Hello first, then everything that waits
// for it, then each command as it is made. A second stream ends the first, since
// the machine opens one only when it lost the other.
func (h *Handler) Commands(req *hostpb.CommandsRequest, out hostpb.HostLink_CommandsServer) error {
	host := domain.CallingHost(out.Context())

	ctx, end := context.WithCancelCause(out.Context())
	defer end(nil)

	l := h.link(host)
	s := &stream{wake: make(chan struct{}, 1), end: end}

	if err := h.attach(host, l, s, req.GetState()); err != nil {
		return err
	}
	defer h.detach(host, l, s)

	if err := h.endOverdue(ctx, host, l, req.GetDone()); err != nil {
		h.logger.Error("old commands of a machine were not ended", slog.String("host", host), slog.Any("error", err))

		return status.Error(codes.Unavailable, "the hub cannot store now")
	}

	r, _ := h.hosts.Get(host)
	if r.Revoked { // after the call was let in and before the stream was known
		return errRevoked
	}

	h.compare(ctx, host, l, req.GetMissions())

	hello := &hostpb.Hello{HubTime: h.now().UTC().Format(api.HostTime), Projects: r.Projects, Zone: zoneName()}
	if err := out.Send(&hostpb.Command{Body: &hostpb.Command_Hello{Hello: hello}}); err != nil {
		return err //nolint:wrapcheck // a gRPC status
	}

	if h.connected != nil {
		h.connected(host)
	}

	return h.sendAll(ctx, host, l, s, r.Projects, out)
}

func (h *Handler) sendAll(ctx context.Context, host string, l *link, s *stream, granted []string, out hostpb.HostLink_CommandsServer) error {
	var sent uint64

	for {
		if r, _ := h.hosts.Get(host); !slices.Equal(r.Projects, granted) {
			granted = r.Projects

			if err := out.Send(&hostpb.Command{Body: &hostpb.Command_Grants{Grants: &hostpb.Grants{Projects: granted}}}); err != nil {
				return err //nolint:wrapcheck // a gRPC status
			}
		}

		l.mu.Lock()
		waiting, last := l.queue.After(sent)
		l.mu.Unlock()

		for _, c := range waiting {
			if ctx.Err() != nil {
				break
			}

			if err := out.Send(c.Command); err != nil {
				return err //nolint:wrapcheck // a gRPC status
			}
		}

		sent = last

		select {
		case <-s.wake:
		case <-ctx.Done():
			return endCause(ctx)
		}
	}
}

// endCause tells the machine why its stream ended.
func endCause(ctx context.Context) error {
	cause := context.Cause(ctx)
	if _, ours := status.FromError(cause); ours {
		return cause //nolint:wrapcheck // a gRPC status
	}

	return status.Error(codes.Unavailable, "the stream was closed")
}

func (h *Handler) attach(host string, l *link, s *stream, st *hostpb.HostState) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	h.see(l, st)

	if err := h.save(host, l); err != nil {
		h.logger.Error("the state of a machine was not stored", slog.String("host", host), slog.Any("error", err))

		return status.Error(codes.Unavailable, "the hub cannot store now")
	}

	if l.stream != nil {
		l.stream.end(errReplaced)
	}

	l.stream = s

	return nil
}

func (h *Handler) detach(host string, l *link, s *stream) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.stream != s {
		return // a newer one took over
	}

	l.stream = nil
	h.see(l, nil)

	if err := h.save(host, l); err != nil {
		h.logger.Warn("when a machine was last seen was not stored", slog.String("host", host), slog.Any("error", err))
	}
}

// endOverdue ends the commands that came too late for a machine that never got
// them. Only the machine's own list can tell, so this is done nowhere else.
func (h *Handler) endOverdue(ctx context.Context, host string, l *link, done []*hostpb.Seq) error {
	received := domain.Cursors{}
	for _, s := range done {
		received.Settle(s.GetEpoch(), s.GetN())
	}

	l.settling.Lock()
	defer l.settling.Unlock()

	if err := h.endLeft(ctx, host, l); err != nil {
		return err
	}

	l.mu.Lock()
	late := l.queue.Overdue(received, h.now())
	l.mu.Unlock()

	return h.endAll(ctx, host, l, idsOf(late), "did not reach "+host)
}

// compare hands the machine's list to the hub. A list that cannot be taken now is
// taken at the next connect; the link goes on meanwhile.
func (h *Handler) compare(ctx context.Context, host string, l *link, missions []*hostpb.HostMission) {
	if h.listed == nil {
		return
	}

	l.mu.Lock()
	all, _ := l.queue.After(0)
	l.mu.Unlock()

	waiting := map[string]bool{}

	for _, c := range all {
		if id := missionOf(c.Command); id != "" {
			waiting[id] = true
		}
	}

	if err := h.listed(ctx, host, missions, waiting); err != nil {
		h.logger.Warn("the missions a machine listed were not compared", slog.String("host", host), slog.Any("error", err))
	}
}

// missionOf is the mission a launch or a stop is about.
func missionOf(c *hostpb.Command) string {
	if l := c.GetLaunch(); l != nil {
		return l.GetMissionId()
	}

	return c.GetStop().GetMissionId()
}

// zoneName is the name of this computer's time zone, which Go only knows as "Local".
func zoneName() string {
	if tz := os.Getenv("TZ"); tz != "" { //nolint:forbidigo // the zone is the system's, not a setting of agentink-service
		return tz
	}

	path, err := filepath.EvalSymlinks("/etc/localtime")
	if err != nil {
		return "UTC"
	}

	if _, name, ok := strings.Cut(path, "zoneinfo/"); ok {
		return name
	}

	return "UTC"
}
