package dispatchmission_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// closingRuntime does work while it closes a pane.
type closingRuntime struct {
	fakeRuntime

	closing func()
}

func (r *closingRuntime) Stop(ctx context.Context, handle runtime.LaunchHandle) error {
	r.closing()

	return r.fakeRuntime.Stop(ctx, handle)
}

// launchClosing launches a mission in rt; end writes its end the way the watcher does.
func launchClosing(t *testing.T, rt *closingRuntime) (h *dispatchmission.Handler, missions *mission.Missions, id string, end func()) {
	t.Helper()

	h, _, _ = setupDispatchWith(t, true, 1, func(o *dispatchmission.Options) { o.Runtime, missions = rt, o.Missions })

	m, _, err := h.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}

	return h, missions, m.MissionID, func() {
		now := time.Now()
		if err := missions.Apply(eventlog.Envelope{
			ID: eventlog.NewID(now), Type: mission.EventMissionFinished, At: now, Subject: "mission/" + m.MissionID, Data: []byte(`{}`),
		}); err != nil {
			t.Error(err)
		}
	}
}

// The pane closes before the mission is written down as stopped. Whoever sees it
// closed meanwhile does not end the mission another way.
func TestStop_NobodyElseEndsTheMissionMeanwhile(t *testing.T) {
	t.Parallel()

	var (
		missions *mission.Missions
		id       string
		taken    bool
	)

	rt := &closingRuntime{closing: func() { _, taken = missions.TryEnd(id) }}

	var h *dispatchmission.Handler

	h, missions, id, _ = launchClosing(t, rt)

	if m, err := h.Stop(t.Context(), id); err != nil || m.Status != mission.MissionStatusStopped {
		t.Fatalf("stopped = %+v, %v", m, err)
	}

	if taken {
		t.Error("somebody else could end the mission while its pane was closing")
	}
}

// Stop waits for an end that is being written, and then there is nothing to stop.
func TestStop_WaitsForAnEndUnderWay(t *testing.T) {
	t.Parallel()

	rt := &closingRuntime{closing: func() { t.Error("the pane of an ended mission was closed") }}
	h, missions, id, end := launchClosing(t, rt)

	release, ok := missions.TryEnd(id)
	if !ok {
		t.Fatal("a running mission cannot be ended")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := h.Stop(ctx, id); !errors.Is(err, context.Canceled) {
		t.Errorf("stop with no time to wait: %v", err)
	}

	stopped := make(chan error, 1)

	go func() {
		_, err := h.Stop(t.Context(), id)
		stopped <- err
	}()

	end()
	release()

	if err := <-stopped; !errors.Is(err, runtime.ErrMissionTerminal) {
		t.Errorf("stop after the end: %v, want %v", err, runtime.ErrMissionTerminal)
	}
}

// Two reviews of an ended mission may both ask for its agent: it starts once.
func TestReopen_TwoAtOnceStartOneAgent(t *testing.T) {
	t.Parallel()

	rt := &closingRuntime{closing: func() {}}
	h, _, id, end := launchClosing(t, rt)
	end()

	rt.launchStarted, rt.releaseLaunch = make(chan string, 2), make(chan struct{})
	errs := make(chan error, 2)

	for range cap(errs) {
		go func() {
			_, err := h.Reopen(t.Context(), id, api.ReopenMissionRequest{Prompt: "go on"})
			errs <- err
		}()
	}

	<-rt.launchStarted

	select {
	case <-rt.launchStarted:
		t.Error("two agents started")
	case <-time.After(200 * time.Millisecond):
	}

	close(rt.releaseLaunch)

	if first, second := <-errs, <-errs; (first == nil) == (second == nil) {
		t.Errorf("two at once = %v and %v, want one refused", first, second)
	}
}
