// Package recordchanges keeps the record of what changed in a mission's folder:
// it looks at the start, at the end of each turn and at the end of the mission,
// and says which changes are the mission's (ADR 0034). It only reads the
// repository, and nothing waits for it.
package recordchanges

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/telemetry"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitworktree"
)

// LookTimeout bounds one look of the worker: the next mission waits for it. Only
// tests change it, before they start: a busy machine must not fail them.
var LookTimeout = 2 * time.Second

const (
	fileName = "changes.json"
	// closeTimeout bounds what the hub's stop waits for the looks still queued.
	closeTimeout = 3 * time.Second
)

// ErrNoRecord means that nobody recorded where the mission started.
var ErrNoRecord = errors.New("recordchanges: the mission has no recorded start")

// Options wires the slice.
type Options struct {
	Activity *activitylog.Store
	Missions *mission.Missions
	// Workdir is the mission's folder on this machine, and false when the hub may
	// not read it.
	Workdir func(api.MissionView) (string, bool)
	Logger  *slog.Logger
	Now     func() time.Time
}

// Handler looks at the missions' folders.
type Handler struct {
	activity *activitylog.Store
	missions *mission.Missions
	workdir  func(api.MissionView) (string, bool)
	logger   *slog.Logger
	now      func() time.Time

	// looking holds the one look under way; what follows is only read and
	// written by it.
	looking chan struct{}
	traces  map[string]*followed
	folders map[string]Folder // by mission

	mu     sync.Mutex
	queue  []string        // missions, in order
	start  map[string]bool // whether the queued look is the mission's first
	closed bool
	wake   chan struct{}
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// followed is a mission's trace, read up to a mark in its activity.
type followed struct {
	trace *telemetry.MissionTrace
	mark  activitylog.Mark
}

// New wires the slice and starts its worker; Close stops it.
func New(opts Options) *Handler {
	ctx, cancel := context.WithCancel(context.Background())
	h := &Handler{
		activity: opts.Activity, missions: opts.Missions, workdir: opts.Workdir, logger: opts.Logger, now: opts.Now,
		looking: make(chan struct{}, 1), traces: map[string]*followed{}, folders: map[string]Folder{},
		start: map[string]bool{}, wake: make(chan struct{}, 1), cancel: cancel,
	}

	if h.now == nil {
		h.now = time.Now
	}

	if h.logger == nil {
		h.logger = slog.New(slog.DiscardHandler)
	}

	h.wg.Go(func() { h.work(ctx) })

	return h
}

// HandleEvent queues a look for a mission that started or ended; bus.React gives
// it live events only.
func (h *Handler) HandleEvent(_ context.Context, e eventlog.Envelope) error {
	id := strings.TrimPrefix(e.Subject, "mission/")

	view, ok := h.missions.Get(id)
	if !ok || view.Host != "" {
		return nil
	}

	// Only the event that started the mission shows what was there before it: a
	// later one finds the mission's own work too.
	starts := view.StartedAt != nil && view.StartedAt.Equal(e.At)
	if starts || mission.IsTerminalMissionStatus(view.Status) {
		h.enqueue(id, starts)
	}

	return nil
}

// TurnEnded queues a look for a mission whose agent ended its turn.
func (h *Handler) TurnEnded(missionID string) {
	if view, ok := h.missions.Get(missionID); ok && view.Host == "" {
		h.enqueue(missionID, false)
	}
}

func (h *Handler) enqueue(missionID string, starts bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return
	}

	was, queued := h.start[missionID]
	h.start[missionID] = was || starts

	if !queued {
		h.queue = append(h.queue, missionID)
	}

	h.signal()
}

func (h *Handler) signal() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

func (h *Handler) next() (missionID string, starts, ok, closed bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.queue) == 0 {
		return "", false, false, h.closed
	}

	missionID, h.queue = h.queue[0], h.queue[1:]
	starts = h.start[missionID]
	delete(h.start, missionID)

	return missionID, starts, true, false
}

func (h *Handler) work(ctx context.Context) {
	for {
		missionID, starts, ok, closed := h.next()

		switch {
		case ok:
			h.record(ctx, missionID, starts)
		case closed:
			return
		default:
			select {
			case <-h.wake:
			case <-ctx.Done():
				return
			}
		}
	}
}

// Close finishes the looks still queued, for a bounded time, and stops the worker.
func (h *Handler) Close() {
	h.mu.Lock()
	h.closed = true
	h.signal()
	h.mu.Unlock()

	late := time.AfterFunc(closeTimeout, h.cancel)
	defer late.Stop()

	h.wg.Wait()
	h.cancel()
}

// record is one look of the worker. A look that fails leaves a mark: what was
// written before it may have lost its evidence.
func (h *Handler) record(ctx context.Context, missionID string, starts bool) {
	// Its own time starts after this wait: a reader holds the folder for a bounded
	// time, and a look given up here would leave no mark.
	release, err := h.acquire(ctx)
	if err != nil {
		h.logger.WarnContext(ctx, "mission changes: the hub stopped before a look at the folder", "mission_id", missionID)

		return
	}

	defer release()

	ctx, cancel := context.WithTimeout(ctx, LookTimeout)
	defer cancel()

	view, ok := h.missions.Get(missionID)
	if !ok {
		return
	}

	log, read, err := h.load(view)
	kept := err == nil

	switch {
	case errors.Is(err, activitylog.ErrNotFound) && view.StartCommit == "" && !starts:
		return // a mission from before the hub kept this record
	case errors.Is(err, activitylog.ErrNotFound):
		log.Incomplete = !starts
	case err != nil:
		h.logger.WarnContext(ctx, "mission changes: the record cannot be read", "mission_id", missionID, "err", err)

		return
	case ended(log, view):
		return
	}

	if err := h.look(ctx, view, &log, starts); err != nil {
		if errors.Is(err, errNoRepository) && !kept {
			return // it never was in one
		}

		h.logger.WarnContext(ctx, "mission changes: a look at the folder failed", "mission_id", missionID, "err", err)

		log.Incomplete = true
	}

	h.save(ctx, missionID, log, read)
}

// save keeps the record, unless it was deleted since it was read: then the next
// look begins a new one.
func (h *Handler) save(ctx context.Context, missionID string, log telemetry.ChangeLog, read activitylog.Mark) {
	if err := h.activity.SaveBeside(missionID, fileName, log, read); err != nil && !errors.Is(err, activitylog.ErrBegunAgain) {
		h.logger.WarnContext(ctx, "mission changes: the record was not kept", "mission_id", missionID, "err", err)
	}
}

func (h *Handler) acquire(ctx context.Context) (release func(), err error) {
	select {
	case h.looking <- struct{}{}:
		return func() { <-h.looking }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("recordchanges: %w", ctx.Err())
	}
}

// Current is the record of a mission as of now, or as of its end. It is
// ErrNoRecord for a mission from before the hub kept one. With another error the
// record holds what the last look found.
func (h *Handler) Current(ctx context.Context, view api.MissionView) (telemetry.ChangeLog, error) {
	release, busy := h.acquire(ctx)
	if busy == nil {
		defer release()
	}

	log, read, err := h.load(view)
	kept := err == nil

	switch {
	case errors.Is(err, activitylog.ErrNotFound) && view.StartCommit == "":
		return log, ErrNoRecord
	case errors.Is(err, activitylog.ErrNotFound):
		log.Incomplete = true
	case err != nil:
		return log, err
	case ended(log, view):
		return log, nil
	}

	if busy != nil {
		return log, busy
	}

	if err := h.look(ctx, view, &log, false); err != nil {
		return log, err
	}

	// A record that is not there was deleted, or its first look is still to
	// come: a reader makes none.
	if kept {
		h.save(ctx, view.MissionID, log, read)
	}

	return log, nil
}

// Kept is the record as the last look left it.
func (h *Handler) Kept(view api.MissionView) (telemetry.ChangeLog, error) {
	log, _, err := h.load(view)
	if errors.Is(err, activitylog.ErrNotFound) {
		return log, ErrNoRecord
	}

	return log, err
}

// ended reports whether the record already holds this end of the mission; a
// reopened one ends again. The event log keeps milliseconds, so the same end is
// less exact once the hub has started again.
func ended(log telemetry.ChangeLog, view api.MissionView) bool {
	return mission.IsTerminalMissionStatus(view.Status) && log.EndedAt != nil && view.FinishedAt != nil &&
		log.EndedAt.Truncate(time.Millisecond).Equal(view.FinishedAt.Truncate(time.Millisecond))
}

func (h *Handler) load(view api.MissionView) (telemetry.ChangeLog, activitylog.Mark, error) {
	var log telemetry.ChangeLog

	read, err := h.activity.LoadBeside(view.MissionID, fileName, &log)
	if err != nil {
		return telemetry.ChangeLog{StartedAt: mission.MissionStart(view)}, read, err
	}

	return log, read, nil
}

// Unmade reports whether git may still be writing the mission's own directory: the hub
// makes it after the event that starts the mission, and the owner may stop the mission
// meanwhile.
func Unmade(view api.MissionView) bool {
	switch {
	case view.Worktree == nil:
		return false
	case view.Status == mission.MissionStatusLaunching:
		return true
	default:
		return view.EndUnconfirmed && len(view.Handle) == 0 && !gitworktree.Made(view.Worktree.Dir)
	}
}

// look adds one look to the record; the first also keeps what was there before.
func (h *Handler) look(ctx context.Context, view api.MissionView, log *telemetry.ChangeLog, starts bool) error {
	if starts && view.Worktree != nil && log.Before == nil {
		log.Start(telemetry.RepoLook{}) // a directory of its own is made clean
	}

	// git lists the files there only when all of them are written.
	if Unmade(view) {
		return nil
	}

	folder, err := h.folder(ctx, view)
	if err != nil {
		return err
	}

	until, end := h.now, (*time.Time)(nil)
	if mission.IsTerminalMissionStatus(view.Status) && view.FinishedAt != nil {
		until, end = func() time.Time { return *view.FinishedAt }, view.FinishedAt
	}

	log.EndedAt = nil

	found, truncated, err := folder.look(ctx, view.StartCommit, log, end)
	if err != nil {
		return err
	}

	log.Truncated = truncated

	if starts && log.Before == nil {
		log.Start(found)
	}

	writers, committers, roots, err := h.company(ctx, folder, log.StartedAt, until())
	if err != nil {
		return err
	}

	// A command that still runs may have written its file during the look.
	found.At, found.Roots, found.Own = until(), roots, view.Worktree != nil
	log.Observe(view.MissionID, found, writers, committers)
	log.EndedAt = end

	return nil
}

// company is the traces of the missions that worked while this one did: those in
// the same folder and those that could commit to the same repository, with every
// spelling of the folder that they use.
func (h *Handler) company(ctx context.Context, folder Folder, from, until time.Time) (writers, committers []*telemetry.MissionTrace, roots []string, err error) {
	needed := map[string]bool{}

	for _, other := range h.missions.Working(from, until) {
		place, err := h.folder(ctx, other)
		if ctx.Err() != nil {
			return nil, nil, nil, fmt.Errorf("recordchanges: %w", ctx.Err())
		}

		if err != nil || place.common != folder.common {
			continue // its folder is gone, or it works elsewhere
		}

		trace, err := h.follow(other)
		if err != nil {
			return nil, nil, nil, err
		}

		committers = append(committers, trace)
		needed[other.MissionID] = true

		if place.Root == folder.Root {
			writers = append(writers, trace)
			roots = append(roots, place.Spellings(other.Cwd)...)
		}
	}

	h.forget(needed)

	return writers, committers, roots, nil
}

// follow is the mission's trace, with the records written since the last look. What
// a deleted activity said is forgotten.
func (h *Handler) follow(view api.MissionView) (*telemetry.MissionTrace, error) {
	f, ok := h.traces[view.MissionID]
	if !ok {
		f = &followed{trace: telemetry.NewMissionTrace(view.MissionID, view.Cwd)}
		h.traces[view.MissionID] = f
	}

	mark, err := h.activity.Follow(view.MissionID, f.mark, f.trace.Add)
	if errors.Is(err, activitylog.ErrBegunAgain) {
		f.trace = telemetry.NewMissionTrace(view.MissionID, view.Cwd)
		mark, err = h.activity.Follow(view.MissionID, mark, f.trace.Add)
	}

	switch {
	case errors.Is(err, activitylog.ErrNotFound): // none yet, or none any more
		f.trace = telemetry.NewMissionTrace(view.MissionID, view.Cwd)
	case err != nil:
		return nil, fmt.Errorf("recordchanges: %w", err)
	}

	f.mark = mark
	if mission.IsTerminalMissionStatus(view.Status) && view.FinishedAt != nil {
		f.trace.End(*view.FinishedAt)
	}

	return f.trace, nil
}

// forget drops the traces of ended missions that this look did not need.
func (h *Handler) forget(needed map[string]bool) {
	for id := range h.traces {
		if view, ok := h.missions.Get(id); !needed[id] && (!ok || mission.IsTerminalMissionStatus(view.Status)) {
			delete(h.traces, id)
		}
	}
}
