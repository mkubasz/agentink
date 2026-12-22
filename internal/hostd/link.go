package hostd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strconv"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

const (
	maxPause  = 10 * time.Second
	helloWait = 30 * time.Second
	pushWait  = time.Minute

	identityLook = time.Second // between two looks for a new registration
)

// ErrRevoked means that the hub took this machine off.
var ErrRevoked = errors.New("hostd: the hub revoked this machine")

var (
	errRejoined = errors.New("hostd: the machine joined again")
	errNotTaken = errors.New("hostd: a command could not be written down")
)

// pause is the wait before try n, from 0: 1, 2, 4 … 10 s, up to a fifth less.
func pause(n int) time.Duration {
	d := min(time.Second<<min(n, 10), maxPause)

	return d - rand.N(d/5+1) //nolint:gosec // only spreads the tries
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-t.C:
	case <-ctx.Done():
	}
}

// keepLinked holds the link until ctx ends or the hub revokes the machine. No
// other answer ends it: the missions here go on without the hub. A new `agentink-cli host
// join` is taken up as it comes.
func (d *Daemon) keepLinked(ctx context.Context) error {
	for {
		id := d.identity()
		err := d.linkAs(ctx, id)

		if errors.Is(err, ErrRevoked) {
			err = d.forget(id.Token)
		}

		if !errors.Is(err, errRejoined) {
			return err
		}
	}
}

// forget takes the revoked token off the disk, unless a newer one is there.
func (d *Daemon) forget(token string) error {
	id, err := changeIdentity(d.dataDir, func(id *Identity) {
		if id.Token == token {
			id.Token = ""
		}
	})
	if err != nil {
		return err
	}

	d.setIdentity(id)

	if id.Token != "" {
		return errRejoined
	}

	return ErrRevoked
}

// watchIdentity ends the link when a join beside the daemon stored something new.
func (d *Daemon) watchIdentity(ctx context.Context, id Identity, end context.CancelCauseFunc) {
	said := false

	for sleep(ctx, identityLook); ctx.Err() == nil; sleep(ctx, identityLook) {
		now, err := LoadIdentity(d.dataDir)
		if err != nil {
			if !said {
				d.logger.Warn("the identity was not read", slog.Any("error", err))
			}

			said = true

			continue
		}

		said = false

		if now != id && now.Token != "" {
			d.setIdentity(now)
			end(errRejoined)
		}
	}
}

// linkAs holds the link under one registration.
func (d *Daemon) linkAs(ctx context.Context, id Identity) error {
	conn, err := grpcapi.Dial(id.Hub)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // every call on it has ended

	ctx = metadata.AppendToOutgoingContext(ctx,
		grpcapi.MetaAuthorization, "Bearer "+id.Token,
		grpcapi.MetaInstall, id.InstallID,
		grpcapi.MetaProtocol, strconv.Itoa(d.protocol))
	ctx, end := context.WithCancelCause(ctx)

	var watch sync.WaitGroup

	watch.Go(func() { d.watchIdentity(ctx, id, end) })

	defer watch.Wait()
	defer end(nil)

	client := hostpb.NewHostLinkClient(conn)

	for try := 0; ; try++ {
		d.setLink(api.LinkConnecting, "", conn.GetState)

		began := time.Now()
		err := d.session(ctx, client)

		if errors.Is(context.Cause(ctx), errRejoined) {
			return errRejoined
		}

		if ctx.Err() != nil {
			return nil
		}

		if grpcapi.Reason(err) == grpcapi.ReasonHostRevoked {
			return ErrRevoked
		}

		// A link that held is no failed try; two daemons that take the stream from
		// each other must not do it at full speed.
		if time.Since(began) > 2*maxPause {
			try = 0
		}

		link, problem := explain(err)
		d.setLink(link, problem, nil)
		d.logger.Info("the link to the hub ended", slog.String("link", link), slog.Any("error", err))
		sleep(ctx, d.pause(try))
	}
}

// explain says what the owner can do about a broken link.
func explain(err error) (link, problem string) {
	switch grpcapi.Reason(err) {
	case grpcapi.ReasonTokenUnknown:
		return api.LinkTokenUnknown, "the hub does not know this machine's token: `agentink-cli host add` on the Mac gives a code for `agentink-cli host join`"
	case grpcapi.ReasonInstallMismatch:
		return api.LinkInstallMismatch, "the hub knows another installation under this machine's token"
	case grpcapi.ReasonProtocolMismatch:
		return api.HostIncompatible, status.Convert(err).Message() + ", this daemon another: install the same version on both"
	default:
		return api.LinkConnecting, status.Convert(err).Message()
	}
}

// session is one stream, from its opening to its end.
func (d *Daemon) session(parent context.Context, client hostpb.HostLinkClient) error {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)

	state := d.state()

	// Waits for as long as there is no hub: gRPC dials again by itself.
	stream, err := client.Commands(ctx, &hostpb.CommandsRequest{
		Done: d.ledger.Done(), Missions: d.missions.listed(d.branches.waits), State: state,
	}, grpc.WaitForReady(true))
	if err != nil {
		return err //nolint:wrapcheck // the caller reads its status
	}

	silent := time.AfterFunc(d.hello, func() { cancel(errors.New("hostd: the hub did not say hello")) })
	first, err := stream.Recv()

	silent.Stop()

	if err != nil {
		return why(ctx, err)
	}

	hello := first.GetHello()
	if hello == nil {
		return errors.New("hostd: the hub did not say hello first")
	}

	d.met(hello)
	d.branches.again(ctx) // before the push: an item that did not leave is replaced

	d.setSession(cancel)
	defer d.setSession(nil)

	d.setLink(api.HostConnected, "", nil)
	d.logger.Info("connected to the hub")

	pushed := make(chan struct{})
	more, last := context.WithCancel(ctx)

	defer last()

	go func() {
		defer close(pushed)

		cancel(d.push(ctx, more, client, state))
	}()

	if err = d.receive(stream); errors.Is(err, errNotTaken) {
		// The link is well, so one push ends first: on a full disk the spool still goes
		// out, and gives some space back.
		last()
		<-pushed
	}

	cancel(err)
	<-pushed

	return why(ctx, err)
}

// why prefers the reason a session was ended here over gRPC's "canceled".
func why(ctx context.Context, err error) error {
	if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
		return cause //nolint:wrapcheck // the caller reads its status
	}

	return err
}

func (d *Daemon) receive(stream hostpb.HostLink_CommandsClient) error {
	for {
		c, err := stream.Recv()
		if err != nil {
			return err //nolint:wrapcheck // the caller reads its status
		}

		d.contact()

		if g := c.GetGrants(); g != nil {
			d.granted(g.GetProjects())

			continue
		}

		if err := d.runner.take(c); err != nil {
			// The commands behind it have to wait for it too, so the stream ends.
			return fmt.Errorf("%w: %w", errNotTaken, err)
		}
	}
}

// push sends what waits in the spool, and the machine's state when it changed. It
// returns when the session is over. Once more has ended, it stops after the push
// under way, and it always makes one.
func (d *Daemon) push(ctx, more context.Context, client hostpb.HostLinkClient, told *hostpb.HostState) error {
	for failed, first := 0, true; first || more.Err() == nil; first = false {
		ok, err := d.pushOnce(ctx, more, client, &told)

		switch {
		case grpcapi.Reason(err) == grpcapi.ReasonHostRevoked:
			return err
		case ok:
			failed = 0
		case ctx.Err() == nil:
			if err != nil {
				d.logger.Warn("a batch of items was not settled", slog.Any("error", err))
			}

			sleep(more, d.pause(failed))
			failed++
		}
	}

	return nil
}

// pushOnce sends one batch, or waits until there is something to send. ok means
// that the next one may follow at once.
// maxSkew is how far the clocks may disagree before the times of items are moved.
const maxSkew = 2 * time.Second

// correct moves the times of items by the clocks' difference. The spool keeps them
// as this machine said them: the next hub may be another clock.
func (d *Daemon) correct(batch []*hostpb.Item) {
	d.mu.Lock()
	skew := d.skew
	d.mu.Unlock()

	if skew == 0 {
		return
	}

	for _, it := range batch {
		if at, err := time.Parse(time.RFC3339Nano, it.GetAt()); err == nil {
			it.At = at.Add(skew).UTC().Format(api.HostTime)
		}
	}
}

func (d *Daemon) pushOnce(ctx, more context.Context, client hostpb.HostLinkClient, told **hostpb.HostState) (ok bool, err error) {
	batch, err := d.spool.Batch()
	if err != nil {
		return false, err
	}

	d.correct(batch)

	state := d.state()

	if len(batch) == 0 && sameState(state, *told) {
		select {
		case <-d.spool.Wake():
		case <-more.Done():
		}

		return true, nil
	}

	callCtx, cancel := context.WithTimeout(ctx, pushWait)
	defer cancel()

	reply, err := client.Push(callCtx, &hostpb.PushRequest{Items: batch, State: state})

	switch {
	case status.Code(err) == codes.ResourceExhausted:
		err = d.spool.TooLarge(batch)

		return err == nil, err
	case err != nil:
		return false, err //nolint:wrapcheck // the caller reads its status
	}

	*told = state

	d.contact()

	if err := d.spool.Settle(batch, reply.GetResults()); err != nil {
		return false, err
	}

	return len(reply.GetResults()) == len(batch), nil
}

// sameState leaves out the count of waiting items: the hub follows it by itself.
func sameState(a, b *hostpb.HostState) bool {
	x, y := proto.CloneOf(a), proto.CloneOf(b)
	x.WaitingItems, y.WaitingItems = 0, 0

	return proto.Equal(x, y)
}

// noHub is the problem while gRPC cannot get through to anything.
func noHub(hub string, state connectivity.State) string {
	if state != connectivity.TransientFailure {
		return ""
	}

	return fmt.Sprintf("no hub answers at %s: is the tunnel up, and does agentink-service run with --host-listen?", hub)
}
