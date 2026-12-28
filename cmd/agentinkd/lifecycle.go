package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/session"
)

const defaultShutdownTimeout = 15 * time.Second

type lifecycleUnit struct {
	name     string
	start    func() error
	stop     func(context.Context) error
	classify func(err error, shutdownRequested bool) error
}

func httpServerUnit(ctx context.Context, name string, ln net.Listener, handler http.Handler, logger *slog.Logger) lifecycleUnit {
	srv := httpapi.NewServer(ctx, handler, httpapi.WithLogger(logger))

	return lifecycleUnit{
		name:  name,
		start: func() error { return srv.Serve(ln) },
		stop:  srv.Shutdown,
		classify: func(err error, shutdownRequested bool) error {
			switch {
			case err == nil:
				return fmt.Errorf("%s listener stopped unexpectedly", name)
			case errors.Is(err, http.ErrServerClosed) && shutdownRequested:
				return nil
			case errors.Is(err, http.ErrServerClosed):
				return fmt.Errorf("%s listener stopped unexpectedly", name)
			default:
				return fmt.Errorf("%s listener: %w", name, err)
			}
		},
	}
}

// hostLinkUnit serves the machines' port. Its stop returns when no call runs any
// more, so the stores close after the last write.
func hostLinkUnit(name string, ln net.Listener, srv *grpcapi.Server) lifecycleUnit {
	return lifecycleUnit{
		name:  name,
		start: func() error { return srv.Serve(ln) },
		stop:  srv.Shutdown,
		classify: func(err error, shutdownRequested bool) error {
			switch {
			case err != nil:
				return fmt.Errorf("%s listener: %w", name, err)
			case !shutdownRequested:
				return fmt.Errorf("%s listener stopped unexpectedly", name)
			default:
				return nil
			}
		},
	}
}

// sessionHubUnit runs the WebSocket session channel's hub as a managed unit: it ends when the
// hub is asked to close, and stopping it ends every socket with `bye shutdown` and closes the
// activations and their logs (INK-68).
func sessionHubUnit(name string, hub *session.Hub) lifecycleUnit {
	return lifecycleUnit{
		name: name,
		start: func() error {
			hub.Wait()

			return nil
		},
		stop: hub.Close,
		classify: func(err error, shutdownRequested bool) error {
			switch {
			case err != nil:
				return fmt.Errorf("%s: %w", name, err)
			case !shutdownRequested:
				return fmt.Errorf("%s stopped unexpectedly", name)
			default:
				return nil
			}
		},
	}
}

func watchWorkerUnit(parent context.Context, name string, runFn func(context.Context)) lifecycleUnit {
	wCtx, cancel := context.WithCancel(parent)
	done := make(chan struct{})

	return lifecycleUnit{
		name: name,
		start: func() error {
			defer close(done)

			runFn(wCtx)

			return nil
		},
		stop: func(ctx context.Context) error {
			cancel()

			select {
			case <-done:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
		classify: func(err error, shutdownRequested bool) error {
			if wCtx.Err() != nil {
				shutdownRequested = true
			}

			switch {
			case err == nil && shutdownRequested:
				return nil
			case err == nil:
				return fmt.Errorf("%s worker stopped unexpectedly", name)
			default:
				return fmt.Errorf("%s worker: %w", name, err)
			}
		},
	}
}

// runLifecycle coordinates listeners, background workers, and closers under one
// shared bounded shutdownCtx so a stalled unit can never deadlock teardown.
func runLifecycle(ctx context.Context, units []lifecycleUnit, closers []func(context.Context) error, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = defaultShutdownTimeout
	}

	total := len(units)
	requested := make(chan struct{})

	var requestOnce sync.Once

	requestShutdown := func() { requestOnce.Do(func() { close(requested) }) }
	startResults := make(chan error, total)

	for _, u := range units {
		go func(unit lifecycleUnit) {
			err := unit.start()
			wasRequested := false

			select {
			case <-requested:
				wasRequested = true
			default:
			}

			startResults <- unit.classify(err, wasRequested)
		}(u)
	}

	var lifecycleErrors []error

	startCount := 0

	if total > 0 {
		select {
		case <-ctx.Done():
		case err := <-startResults:
			startCount++
			lifecycleErrors = appendError(lifecycleErrors, err)
		}
	} else {
		<-ctx.Done()
	}

	requestShutdown()

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()

	stopResults := make(chan error, total)

	for _, u := range units {
		go func(unit lifecycleUnit) {
			err := unit.stop(shutdownCtx)
			if err != nil {
				err = fmt.Errorf("shutdown %s: %w", unit.name, err)
			}

			stopResults <- err
		}(u)
	}

	stopCount := 0
	collectUntilDone(shutdownCtx, stopResults, total, &stopCount, &lifecycleErrors)
	collectUntilDone(shutdownCtx, startResults, total, &startCount, &lifecycleErrors)

	pending := runClosers(shutdownCtx, closers, &lifecycleErrors)

	collectAvailable(stopResults, total, &stopCount, &lifecycleErrors)
	collectAvailable(startResults, total, &startCount, &lifecycleErrors)

	for _, ch := range pending {
		select {
		case err := <-ch:
			lifecycleErrors = appendError(lifecycleErrors, err)
		default:
		}
	}

	if shutdownCtx.Err() != nil {
		lifecycleErrors = append(lifecycleErrors, errors.New("agentinkd: shutdown timeout"))
	}

	return errors.Join(lifecycleErrors...)
}

func runClosers(ctx context.Context, closers []func(context.Context) error, errs *[]error) []<-chan error {
	var pending []<-chan error

	for _, closeFn := range closers {
		res := startOperation(ctx, closeFn)
		if ok, err := awaitOperation(ctx, res); ok {
			*errs = appendError(*errs, err)
		} else {
			pending = append(pending, res)
		}
	}

	return pending
}

func startOperation(ctx context.Context, op func(context.Context) error) <-chan error {
	res := make(chan error, 1)
	started := make(chan struct{})

	go func() {
		close(started)

		res <- op(ctx)
	}()

	<-started

	return res
}

func awaitOperation(ctx context.Context, res <-chan error) (bool, error) {
	select {
	case err := <-res:
		return true, err
	case <-ctx.Done():
		select {
		case err := <-res:
			return true, err
		default:
			return false, nil
		}
	}
}

func collectUntilDone(ctx context.Context, results <-chan error, total int, count *int, errs *[]error) {
	for *count < total {
		select {
		case err := <-results:
			*count++
			*errs = appendError(*errs, err)
		case <-ctx.Done():
			collectAvailable(results, total, count, errs)

			return
		}
	}
}

func collectAvailable(results <-chan error, total int, count *int, errs *[]error) {
	for *count < total {
		select {
		case err := <-results:
			*count++
			*errs = appendError(*errs, err)
		default:
			return
		}
	}
}

func appendError(errs []error, err error) []error {
	if err != nil {
		return append(errs, err)
	}

	return errs
}
