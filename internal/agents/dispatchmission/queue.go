package dispatchmission

import (
	"context"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

const (
	defaultLaunchConcurrency = 8
	defaultMaxQueueSize      = 1000
)

type queuedMission struct {
	missionID  string
	streamProj string
	req        domain.LaunchRequest
}

// HandleEvent reacts to terminal mission events via bus.React and wakes the
// queued mission dispatcher so waiting missions claim newly freed slots.
func (h *Handler) HandleEvent(_ context.Context, e eventlog.Envelope) error {
	switch e.Type {
	case domain.EventMissionFinished, domain.EventMissionFailed, domain.EventMissionStopped:
		h.signalDispatch()
	}

	return nil
}

// NotifyCapacityChanged wakes the queued mission dispatcher after a live
// max_active_missions change in the profile.
func (h *Handler) NotifyCapacityChanged() {
	h.signalDispatch()
}

// QueueDepth returns the number of missions currently waiting in the FIFO queue.
func (h *Handler) QueueDepth() int {
	h.mu.Lock()
	defer h.mu.Unlock()

	return len(h.queue)
}

// Close stops the queued mission dispatcher and waits for in-flight background
// launches to finish cleanly. Close is idempotent.
func (h *Handler) Close() {
	h.closeOnce.Do(func() {
		h.mu.Lock()
		h.closed = true
		h.mu.Unlock()

		if h.cancel != nil {
			h.cancel()
		}

		h.wg.Wait()
	})
}

func (h *Handler) effectiveMaxActive() int {
	if h.maxActiveFn != nil {
		if n := h.maxActiveFn(); n > 0 {
			return n
		}
	}

	if h.maxActive > 0 {
		return h.maxActive
	}

	return defaultMaxActive
}

func (h *Handler) signalDispatch() {
	if h.dispatchNotify == nil {
		return
	}

	select {
	case h.dispatchNotify <- struct{}{}:
	default:
	}
}

func (h *Handler) removeQueued(missionID string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.queue) == 0 {
		return
	}

	out := h.queue[:0]
	for _, item := range h.queue {
		if item.missionID != missionID {
			out = append(out, item)
		}
	}

	for i := len(out); i < len(h.queue); i++ {
		h.queue[i] = queuedMission{}
	}

	if len(out) == 0 {
		h.queue = nil
	} else {
		h.queue = out
	}
}

func (h *Handler) dispatchLoop(ctx context.Context) {
	defer h.wg.Done()

	for {
		select {
		case <-ctx.Done():
			return
		case <-h.dispatchNotify:
			h.drainQueue(ctx)
		}
	}
}

func (h *Handler) drainQueue(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}

		item, ok := h.popNextLaunchable(ctx)
		if !ok {
			return
		}

		go h.runQueuedLaunch(ctx, item)
	}
}

// popNextLaunchable takes the next waiting mission whose turn has come and says
// that it launches. Git is read between two looks at the queue, outside its lock.
func (h *Handler) popNextLaunchable(ctx context.Context) (queuedMission, bool) {
	for {
		next, ok := h.peekLaunchable(ctx)
		if !ok {
			return queuedMission{}, false
		}

		item, ok, again := h.takeLaunchable(ctx, next.missionID, gitrepo.ReadState(ctx, next.req.Cwd))
		if !again {
			return item, ok
		}
	}
}

func (h *Handler) peekLaunchable(ctx context.Context) (queuedMission, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.headLocked(ctx)
}

// headLocked is the first waiting mission that may launch now; the ended ones
// before it are dropped.
func (h *Handler) headLocked(ctx context.Context) (queuedMission, bool) {
	for len(h.queue) > 0 {
		if h.closed || ctx.Err() != nil {
			return queuedMission{}, false
		}

		cur, exists := h.missions.Get(h.queue[0].missionID)
		if !exists || domain.IsTerminalMissionStatus(cur.Status) {
			h.popHeadLocked()

			continue
		}

		if maxActive := h.effectiveMaxActive(); maxActive > 0 && h.missions.InFlightCount() >= maxActive {
			return queuedMission{}, false
		}

		return h.queue[0], true
	}

	return queuedMission{}, false
}

// takeLaunchable takes the mission off the queue when it is still first; again
// asks for another look, because another one is first by now.
func (h *Handler) takeLaunchable(ctx context.Context, missionID string, start gitrepo.State) (item queuedMission, ok, again bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	item, ok = h.headLocked(ctx)
	if !ok || item.missionID != missionID {
		return queuedMission{}, false, ok
	}

	select {
	case h.launchSem <- struct{}{}:
	default:
		return queuedMission{}, false, false
	}

	h.popHeadLocked()

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	if err := h.publish(pubCtx, item.streamProj, item.missionID, domain.EventMissionLaunching, domain.MissionLaunchingData{
		MissionID:   item.missionID,
		RuntimeKind: h.runtime.Kind(),
		StartCommit: start.Head,
		StartDirty:  start.Dirty,
	}); err != nil {
		<-h.launchSem

		return queuedMission{}, false, false
	}

	h.wg.Add(1)

	return item, true, false
}

func (h *Handler) popHeadLocked() {
	h.queue[0] = queuedMission{}
	h.queue = h.queue[1:]

	if len(h.queue) == 0 {
		h.queue = nil
	}
}

func (h *Handler) runQueuedLaunch(ctx context.Context, item queuedMission) {
	defer func() {
		<-h.launchSem
		h.signalDispatch()
		h.wg.Done()
	}()

	handle, launchErr := h.runtime.Launch(ctx, item.req)

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	_, _, _ = h.finalizeLaunch(pubCtx, item.streamProj, item.missionID, handle, launchErr)
}
