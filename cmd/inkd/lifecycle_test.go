package main

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

	start := time.Now()
	err := runLifecycle(ctx, units, nil, 40*time.Millisecond)

	if err == nil || !strings.Contains(err.Error(), "shutdown timeout") {
		t.Fatalf("expected shutdown timeout error, got %v", err)
	}

	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("bounded shutdown took too long: %v", elapsed)
	}
}
