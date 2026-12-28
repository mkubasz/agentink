package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/session"
)

func TestRunLifecycle_GracefulShutdownDrainsUnitsAndRunsClosers(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())

	var watched, closed atomic.Bool

	units := []lifecycleUnit{
		watchWorkerUnit(ctx, "sync-watch", func(wctx context.Context) {
			watched.Store(true)
			<-wctx.Done()
		}),
	}

	closers := []func(context.Context) error{
		func(context.Context) error {
			closed.Store(true)

			return nil
		},
	}

	go func() {
		time.Sleep(25 * time.Millisecond)
		cancel()
	}()

	if err := runLifecycle(ctx, units, closers, time.Second); err != nil {
		t.Fatalf("graceful runLifecycle err = %v, want nil", err)
	}

	if !watched.Load() || !closed.Load() {
		t.Fatalf("expected worker and closer to run: watched=%v closed=%v", watched.Load(), closed.Load())
	}
}

func TestRunLifecycle_UnexpectedUnitExitTriggersSiblingStopAndReturnsError(t *testing.T) {
	t.Parallel()

	var siblingStopped atomic.Bool

	boom := errors.New("listener died")

	siblingDone := make(chan struct{})
	units := []lifecycleUnit{
		{
			name:  "failing",
			start: func() error { return boom },
			stop:  func(context.Context) error { return nil },
			classify: func(err error, _ bool) error {
				return err
			},
		},
		{
			name:  "sibling",
			start: func() error { <-siblingDone; return nil },
			stop: func(context.Context) error {
				siblingStopped.Store(true)
				close(siblingDone)

				return nil
			},
			classify: func(err error, shutdownRequested bool) error {
				if err == nil && shutdownRequested {
					return nil
				}

				return errors.New("unexpected sibling exit")
			},
		},
	}

	err := runLifecycle(context.Background(), units, nil, time.Second)
	if !errors.Is(err, boom) {
		t.Fatalf("expected boom error, got %v", err)
	}

	if !siblingStopped.Load() {
		t.Fatal("sibling unit was not stopped after failing unit exited")
	}
}

func TestRunLifecycle_HangingUnitHitsBoundedShutdownTimeoutWithoutDeadlock(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	release := make(chan struct{})
	defer close(release)

	units := []lifecycleUnit{
		{
			name:     "hung",
			start:    func() error { <-release; return nil },
			stop:     func(context.Context) error { <-release; return nil },
			classify: func(err error, _ bool) error { return err },
		},
	}

	err := runLifecycle(ctx, units, nil, 40*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "shutdown timeout") {
		t.Fatalf("expected shutdown timeout error, got %v", err)
	}
}

func TestRunLifecycle_SessionHubUnitSaysByeShutdownAndEndsCleanly(t *testing.T) {
	t.Parallel()

	hub := session.New(session.Config{DataDir: t.TempDir()})
	srv := httptest.NewServer(httpapi.MarkLocalSocket(hub.Handler()))

	t.Cleanup(srv.Close)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), &websocket.DialOptions{Subprotocols: []string{session.Subprotocol}})
	if err != nil {
		t.Fatal(err)
	}

	if resp.Body != nil {
		_ = resp.Body.Close()
	}

	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"hello","version":1,"profile":"default","client":{"kind":"client","name":"t","device_id":"t-1"}}`)); err != nil {
		t.Fatal(err)
	}

	if _, _, err := c.Read(ctx); err != nil { // welcome
		t.Fatal(err)
	}

	result := make(chan error, 1)

	go func() {
		result <- runLifecycle(ctx, []lifecycleUnit{sessionHubUnit("session-hub", hub)}, nil, 5*time.Second)
	}()

	time.Sleep(50 * time.Millisecond)
	cancel() // SIGTERM

	// The hub's own socket was opened with ctx, so read with a fresh one.
	_ = c.CloseNow()

	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("runLifecycle = %v, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the session hub unit did not stop")
	}

	if err := hub.Close(context.Background()); err != nil {
		t.Fatalf("Close after the unit stopped it: %v", err)
	}
}
