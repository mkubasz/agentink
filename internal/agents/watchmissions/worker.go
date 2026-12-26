// Package watchmissions observes active launched agent missions on a bounded,
// active-only polling loop (0 Runtime calls when idle), reconciles orphaned
// runs after startup replay, and emits MissionFinished / MissionFailed without
// ever overwriting sticky terminal states (ADR 0013).
package watchmissions

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

const (
	defaultPollInterval     = 3 * time.Second
	defaultMissThreshold    = 3
	defaultWatchConcurrency = 12
	emitTimeout             = 5 * time.Second

	reasonRestart = "interrupted during hub restart"
)

// Publisher emits mission lifecycle events to the event bus.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Options configures the mission watcher worker.
type Options struct {
	Bus                Publisher
	Missions           *mission.Missions
	Runtime            agentruntime.Runtime
	PollInterval       time.Duration
	MissThreshold      int
	Concurrency        int
	Logger             *slog.Logger
	OnTelemetryChanged func(missionID, project string, at time.Time)
	Now                func() time.Time
}

// Worker polls active missions and reconciles startups.
type Worker struct {
	bus                Publisher
	missions           *mission.Missions
	runtime            agentruntime.Runtime
	pollInterval       time.Duration
	missThreshold      int
	concurrency        int
	logger             *slog.Logger
	onTelemetryChanged func(missionID, project string, at time.Time)
	now                func() time.Time

	mu     sync.Mutex
	closed bool
	misses map[string]int

	notify chan struct{}
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// New starts the active-only mission watcher goroutine. While ActiveCount == 0
// it sleeps on its notification channel and makes zero Runtime.Inspect calls.
func New(opts Options) *Worker {
	interval := opts.PollInterval
	if interval <= 0 {
		interval = defaultPollInterval
	}

	threshold := opts.MissThreshold
	if threshold <= 0 {
		threshold = defaultMissThreshold
	}

	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = defaultWatchConcurrency
	}

	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	now := opts.Now
	if now == nil {
		now = time.Now
	}

	ctx, cancel := context.WithCancel(context.Background())

	w := &Worker{
		bus:                opts.Bus,
		missions:           opts.Missions,
		runtime:            opts.Runtime,
		pollInterval:       interval,
		missThreshold:      threshold,
		concurrency:        concurrency,
		logger:             logger,
		onTelemetryChanged: opts.OnTelemetryChanged,
		now:                now,
		misses:             map[string]int{},
		notify:             make(chan struct{}, 1),
		cancel:             cancel,
	}

	w.wg.Add(1)

	go w.loop(ctx)

	return w
}

// Handle reacts to live MissionRunning and MissionReopened events (via bus.React)
// to wake the poller.
func (w *Worker) Handle(_ context.Context, e eventlog.Envelope) error {
	if e.Type != mission.EventMissionRunning && e.Type != mission.EventMissionReopened {
		return nil
	}

	w.wake()

	return nil
}

// ReconcileOnce inspects any active missions left over after startup replay:
// one caught in its launch fails, one that waits goes on waiting when the queue can
// launch it, and running missions are inspected concurrently via a bounded worker
// pool. That look is the poll's first: a Rex that starts after the hub ends nothing.
func (w *Worker) ReconcileOnce(ctx context.Context) {
	if w.missions == nil {
		return
	}

	active := w.missions.Active()
	if len(active) == 0 {
		return
	}

	toInspect := w.settleRestartLeftovers(ctx, active)

	if len(toInspect) == 0 {
		return
	}

	var (
		mu          sync.Mutex
		stillActive bool
	)

	w.runPool(ctx, toInspect, func(m api.MissionView) {
		res, err := w.runtime.Inspect(ctx, mission.HandleFromView(m))
		if err != nil {
			w.handlePollError(ctx, m, err)
		}

		if err != nil || w.applyInspectResult(ctx, m, res) {
			mu.Lock()
			stillActive = true
			mu.Unlock()
		}
	})

	if stillActive {
		w.wake()
	}
}

// settleRestartLeftovers finishes or fails the active missions that cannot be
// inspected after a restart and returns the ones that can.
func (w *Worker) settleRestartLeftovers(ctx context.Context, active []api.MissionView) []api.MissionView {
	toInspect := make([]api.MissionView, 0, len(active))

	for _, m := range active {
		if m.Host != "" {
			continue // a restart here ends nothing on another machine, which reports for itself
		}

		if m.Status == mission.MissionStatusRunning && len(m.Handle) == 0 && m.RuntimeKind == agentruntime.RuntimeKindExternal {
			if m.ActivityState == activity.ActivityEnded {
				w.emitFinished(ctx, m, 0)
			}

			continue
		}

		switch {
		case m.Status == mission.MissionStatusQueued:
			if !w.missions.IsWaiting(m.MissionID) {
				w.emitFailed(ctx, m, nil, reasonRestart)
			}
		case m.Status == mission.MissionStatusLaunching, len(m.Handle) == 0:
			w.emitLost(ctx, m, reasonRestart)
		case w.runtime == nil:
			w.emitLost(ctx, m, "agent runtime unavailable on restart")
		default:
			toInspect = append(toInspect, m)
		}
	}

	return toInspect
}

// Close stops the watcher goroutine and waits for it to exit cleanly.
func (w *Worker) Close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()

		return
	}

	w.closed = true
	w.mu.Unlock()

	w.cancel()
	w.wg.Wait()
}

func (w *Worker) wake() {
	select {
	case w.notify <- struct{}{}:
	default:
	}
}

func (w *Worker) loop(ctx context.Context) {
	defer w.wg.Done()

	for {
		if w.activeRunningCount() == 0 {
			select {
			case <-ctx.Done():
				return
			case <-w.notify:
			}

			continue
		}

		timer := time.NewTimer(w.pollInterval)

		select {
		case <-ctx.Done():
			timer.Stop()

			return
		case <-w.notify:
			timer.Stop()
		case <-timer.C:
			w.pollOnce(ctx)
		}
	}
}

func (w *Worker) activeRunningCount() int {
	if w.missions == nil {
		return 0
	}

	return w.missions.RunningCount()
}

func (w *Worker) pollOnce(ctx context.Context) {
	if w.missions == nil || w.runtime == nil {
		return
	}

	running := w.missions.Running()
	if len(running) == 0 {
		w.pruneMisses(nil)

		return
	}

	liveIDs := make(map[string]struct{}, len(running))
	targets := make([]api.MissionView, 0, len(running))

	for _, m := range running {
		liveIDs[m.MissionID] = struct{}{}
		if len(m.Handle) > 0 {
			targets = append(targets, m)
		}
	}

	w.pruneMisses(liveIDs)

	if len(targets) == 0 {
		return
	}

	w.runPool(ctx, targets, func(m api.MissionView) {
		res, err := w.runtime.Inspect(ctx, mission.HandleFromView(m))
		if err != nil {
			w.handlePollError(ctx, m, err)

			return
		}

		w.resetMisses(m.MissionID)
		w.applyInspectResult(ctx, m, res)
	})
}

func (w *Worker) runPool(ctx context.Context, items []api.MissionView, fn func(api.MissionView)) {
	workers := min(w.concurrency, len(items))
	if workers <= 1 {
		for _, m := range items {
			if ctx.Err() != nil {
				return
			}

			fn(m)
		}

		return
	}

	jobs := make(chan api.MissionView, len(items))
	for _, m := range items {
		jobs <- m
	}

	close(jobs)

	var wg sync.WaitGroup
	wg.Add(workers)

	for range workers {
		go func() {
			defer wg.Done()

			for m := range jobs {
				if ctx.Err() != nil {
					return
				}

				fn(m)
			}
		}()
	}

	wg.Wait()
}

func (w *Worker) pruneMisses(liveIDs map[string]struct{}) {
	w.mu.Lock()
	defer w.mu.Unlock()

	for id := range w.misses {
		if _, ok := liveIDs[id]; !ok {
			delete(w.misses, id)
		}
	}
}

func (w *Worker) handlePollError(ctx context.Context, m api.MissionView, err error) {
	w.mu.Lock()
	w.misses[m.MissionID]++
	count := w.misses[m.MissionID]
	w.mu.Unlock()

	w.logger.Warn("watchmissions: inspect failed", "mission", m.MissionID, "attempt", count, "err", err)

	if count >= w.missThreshold {
		w.resetMisses(m.MissionID)
		w.emitLost(ctx, m, fmt.Sprintf("runtime unreachable (%d consecutive poll misses): %v", count, err))
	}
}

func (w *Worker) resetMisses(missionID string) {
	w.mu.Lock()
	delete(w.misses, missionID)
	w.mu.Unlock()
}

// applyInspectResult emits terminal events when a mission exited or vanished
// and returns true if the mission is still running.
func (w *Worker) applyInspectResult(ctx context.Context, m api.MissionView, res agentruntime.InspectResult) bool {
	switch res.State {
	case agentruntime.InspectRunning:
		if w.missions != nil && w.missions.UpdateRuntimeTelemetry(m.MissionID, res) {
			if w.onTelemetryChanged != nil {
				w.onTelemetryChanged(m.MissionID, m.Project, w.now().UTC())
			}
		}

		return true
	case agentruntime.InspectExited:
		w.applyExit(ctx, m, res)

		return false
	case agentruntime.InspectMissing:
		reason := res.Reason
		if reason == "" {
			reason = "mission block closed or missing"
		}

		w.emitFailed(ctx, m, nil, reason)

		return false
	case agentruntime.InspectUnknown:
		return true
	default:
		return true
	}
}

// applyExit emits MissionFinished for a clean exit and MissionFailed otherwise.
func (w *Worker) applyExit(ctx context.Context, m api.MissionView, res agentruntime.InspectResult) {
	code := 0
	if res.ExitCode != nil {
		code = *res.ExitCode
	}

	if code == 0 {
		w.emitFinished(ctx, m, 0)

		return
	}

	reason := res.Reason
	if reason == "" {
		if code == 127 {
			reason = "exited with status 127 (command not found — verify the agent CLI binary is installed and on PATH)"
		} else {
			reason = fmt.Sprintf("exited with status %d", code)
		}
	}

	w.emitFailed(ctx, m, &code, reason)
}

func (w *Worker) emitFinished(ctx context.Context, m api.MissionView, exitCode int) {
	release, ok := w.tryEnd(m)
	if !ok {
		return
	}

	defer release()

	w.publish(ctx, mission.StreamProject(m.Project), m.MissionID, mission.EventMissionFinished, mission.MissionFinishedData{
		MissionID: m.MissionID,
		ExitCode:  exitCode,
		EndState:  endState(ctx, m),
	})
}

// tryEnd lets the watcher end the mission it asked about: not one that has ended,
// that somebody else is about to end, or that got a new pane since.
func (w *Worker) tryEnd(asked api.MissionView) (release func(), ok bool) {
	release, ok = w.missions.TryEnd(asked.MissionID)
	if !ok {
		return nil, false
	}

	if now, _ := w.missions.Get(asked.MissionID); !maps.Equal(now.Handle, asked.Handle) {
		release()

		return nil, false
	}

	return release, true
}

// endState is where the mission's folder stands now that the mission has ended.
func endState(ctx context.Context, m api.MissionView) mission.EndState {
	if m.Host != "" {
		return mission.EndState{} // the folder is on that machine
	}

	end := gitrepo.ReadState(ctx, m.Cwd)

	return mission.EndState{EndCommit: end.Head, EndDirty: end.Dirty}
}

func (w *Worker) emitFailed(ctx context.Context, m api.MissionView, exitCode *int, reason string) {
	w.fail(ctx, m, mission.MissionFailedData{ExitCode: exitCode, Reason: reason})
}

// emitLost fails a mission that the hub knows nothing more about: its agent may still
// run, so the mission keeps its folder.
func (w *Worker) emitLost(ctx context.Context, m api.MissionView, reason string) {
	w.fail(ctx, m, mission.MissionFailedData{Reason: reason, EndUnconfirmed: true})
}

func (w *Worker) fail(ctx context.Context, m api.MissionView, data mission.MissionFailedData) {
	release, ok := w.tryEnd(m)
	if !ok {
		return
	}

	defer release()

	data.MissionID, data.EndState = m.MissionID, endState(ctx, m)

	w.publish(ctx, mission.StreamProject(m.Project), m.MissionID, mission.EventMissionFailed, data)
}

func (w *Worker) publish(ctx context.Context, project, missionID, eventType string, payload any) {
	if w.bus == nil {
		return
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}

	now := w.now().UTC()
	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), emitTimeout)

	defer cancel()

	env := eventlog.Envelope{
		ID:            eventlog.NewID(now),
		Type:          eventType,
		At:            now,
		Project:       project,
		Subject:       "mission/" + missionID,
		Rev:           1,
		CorrelationID: missionID,
		Data:          raw,
	}

	if err := w.bus.Publish(pubCtx, env); err != nil {
		w.logger.Warn("watchmissions: failed to publish mission event", "type", eventType, "mission", missionID, "err", err)
	}
}
