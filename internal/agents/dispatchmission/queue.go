package dispatchmission

import (
	"context"
	"slices"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	defaultLaunchConcurrency = 8
	defaultMaxQueueSize      = 1000
	// launchRetryAfter is how soon a launch that could not be written down is tried
	// again.
	launchRetryAfter = time.Second
)

// queuedMission is what a waiting mission was launched with; its command is made when
// its turn comes.
type queuedMission struct {
	mission.MissionQueuedData

	restored bool // it waited already before the hub was restarted
	stopping bool // its stop is being written: it does not start, and nobody waits for it
}

// WakeEvents are the events after which a folder or a slot may be free: a mission
// ended, or an ended one went on outside Rex, where it holds nothing.
func WakeEvents() []string {
	return []string{
		mission.EventMissionFinished, mission.EventMissionFailed, mission.EventMissionStopped, mission.EventMissionReopened,
	}
}

// HandleEvent wakes the dispatcher of the queue. It reacts to WakeEvents via bus.React.
func (h *Handler) HandleEvent(context.Context, eventlog.Envelope) error {
	h.signalDispatch()

	return nil
}

// NotifyCapacityChanged wakes the queued mission dispatcher after a live
// max_active_missions change in the profile.
func (h *Handler) NotifyCapacityChanged() {
	h.signalDispatch()
}

// QueueDepth returns the number of missions currently waiting in the queue.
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

// passQueued makes the queue pass a mission by while its stop is written. After that the
// queue drops it, or takes it back in its place when the stop could not be written.
func (h *Handler) passQueued(missionID string, stopping bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if cur, _ := h.missions.Get(missionID); mission.IsTerminalMissionStatus(cur.Status) {
		h.removeQueuedLocked(missionID)
	}

	if i := slices.IndexFunc(h.queue, func(q queuedMission) bool { return q.MissionID == missionID }); i >= 0 {
		h.queue[i].stopping = stopping
	}
}

func (h *Handler) removeQueuedLocked(missionID string) {
	h.queue = slices.DeleteFunc(h.queue, func(q queuedMission) bool { return q.MissionID == missionID })
}

func (h *Handler) dispatchLoop(ctx context.Context) {
	defer h.wg.Done()

	var again <-chan time.Time

	for {
		select {
		case <-ctx.Done():
			return
		case <-h.dispatchNotify:
		case <-again:
		}

		again = nil

		if err := h.drainQueue(ctx); err != nil {
			again = time.After(launchRetryAfter)
		}
	}
}

// drainQueue starts every mission whose turn has come. The error says that one is
// still in the queue only because its launch could not be written down.
func (h *Handler) drainQueue(ctx context.Context) error {
	for {
		next, ok, err := h.popNextLaunchable(ctx)
		if !ok {
			return err
		}

		go h.runQueuedLaunch(ctx, next)
	}
}

// popNextLaunchable takes the next waiting mission whose turn has come and says
// that it launches. Between two looks at the queue, outside its lock, git is read and
// the command is made; a mission that has none any more ends.
func (h *Handler) popNextLaunchable(ctx context.Context) (turn, bool, error) {
	for {
		next, ok := h.peekLaunchable(ctx)
		if !ok {
			return turn{}, false, nil
		}

		t, refusal := h.composeQueued(ctx, next)

		ok, again, err := h.takeLaunchable(ctx, t, refusal)
		if !again {
			return t, ok, err
		}
	}
}

// composeQueued makes the launch of a waiting mission. Much may have changed since it
// was asked for: its project, its folder and its profile may be gone.
func (h *Handler) composeQueued(ctx context.Context, q queuedMission) (turn, error) {
	t := turn{order: q.MissionQueuedData}

	var proj api.Project

	if q.Project != "" {
		var err error
		if proj, err = h.lookupProject(q.Project); err != nil {
			return t, err
		}
	}

	if err := checkProjectDir(q.Home()); err != nil {
		return t, err
	}

	var err error
	if t.start, err = startOf(ctx, q.MissionQueuedData); err != nil {
		return t, err
	}

	c, err := h.compose(ctx, proj, q.MissionQueuedData)
	t.launch = c.launch

	return t, err
}

func (h *Handler) peekLaunchable(ctx context.Context) (queuedMission, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.nextLocked(ctx)
}

// nextLocked is the first mission of the queue that waits for nothing; the ended
// ones are dropped.
func (h *Handler) nextLocked(ctx context.Context) (queuedMission, bool) {
	if h.closed || ctx.Err() != nil {
		return queuedMission{}, false
	}

	h.queue = slices.DeleteFunc(h.queue, func(q queuedMission) bool {
		cur, exists := h.missions.Get(q.MissionID)

		return !exists || mission.IsTerminalMissionStatus(cur.Status)
	})

	if len(h.queue) == 0 {
		return queuedMission{}, false
	}

	waits := h.waitsLocked()

	i := slices.IndexFunc(h.queue, func(q queuedMission) bool {
		_, wait := waits[q.MissionID]

		return !wait && !q.stopping
	})
	if i < 0 {
		return queuedMission{}, false
	}

	return h.queue[i], true
}

// takeLaunchable takes the mission off the queue when its turn is still now; a refusal,
// why it cannot be launched, ends it. again asks for another look, because another one
// is next by now, or the owner gave this one another directory.
func (h *Handler) takeLaunchable(ctx context.Context, t turn, refusal error) (ok, again bool, err error) {
	missionID := t.order.MissionID

	h.mu.Lock()
	defer h.mu.Unlock()

	item, ok := h.nextLocked(ctx)
	if !ok || item.MissionID != missionID || item.Cwd != t.order.Cwd {
		return false, ok, nil
	}

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	streamProj := mission.StreamProject(item.Project)

	if refusal != nil {
		if err := h.publish(pubCtx, streamProj, missionID, mission.EventMissionFailed, mission.MissionFailedData{
			MissionID: missionID, Reason: refusal.Error(),
		}); err != nil {
			return false, false, err
		}

		h.removeQueuedLocked(missionID)

		return false, true, nil
	}

	select {
	case h.launchSem <- struct{}{}:
	default:
		return false, false, nil
	}

	if err := h.publish(pubCtx, streamProj, missionID, mission.EventMissionLaunching, mission.MissionLaunchingData{
		MissionID:   missionID,
		RuntimeKind: h.runtime.Kind(),
		StartCommit: t.start.Head,
		StartDirty:  t.start.Dirty,
	}); err != nil {
		<-h.launchSem

		return false, false, err
	}

	h.removeQueuedLocked(missionID)
	h.opening[missionID] = item.Cwd
	h.wg.Add(1)

	return true, false, nil
}

func (h *Handler) runQueuedLaunch(ctx context.Context, t turn) {
	defer func() {
		<-h.launchSem
		h.opened(t.launch.MissionID)
		h.wg.Done()
	}()

	handle, launchErr := h.open(ctx, t)

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	_, _, _ = h.finalizeLaunch(pubCtx, t.launch.Project, t.launch.MissionID, handle, launchErr)

	if launchErr != nil {
		h.neverMade(pubCtx, t)
	}
}
