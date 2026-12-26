package daemon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

type peerKey struct{}

// withPeer keeps, with a connection of `agentink-cli`, which process opened it: a hook
// from under a resumed session names its new program by it.
func withPeer(ctx context.Context, c net.Conn) context.Context {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return ctx
	}

	raw, err := uc.SyscallConn()
	if err != nil {
		return ctx
	}

	pid := 0

	if err := raw.Control(func(fd uintptr) { pid = peerPID(fd) }); err != nil {
		return ctx
	}

	return context.WithValue(ctx, peerKey{}, pid)
}

// peerOf is the process that sent a request on the socket; 0 when unknown.
func peerOf(ctx context.Context) int {
	pid, _ := ctx.Value(peerKey{}).(int)

	return pid
}

// serve runs the socket until ctx ends, then lets the requests end.
func (d *Daemon) serve(ctx context.Context, ln net.Listener) error {
	srv := httpapi.NewServer(ctx, d.handler(), httpapi.WithLogger(d.logger))
	srv.ConnContext = withPeer

	errc := make(chan error, 1)

	go func() { errc <- srv.Serve(ln) }()

	select {
	case <-ctx.Done():
		d.closeQuestions()

		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopWait)
		defer cancel()

		if err := srv.Shutdown(stop); err != nil {
			return fmt.Errorf("daemon: socket: %w", err)
		}

		return nil
	case err := <-errc:
		d.closeQuestions()

		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}

		return fmt.Errorf("daemon: socket: %w", err)
	}
}
