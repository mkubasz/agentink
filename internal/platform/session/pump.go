package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/activation"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// FeedSource is where the domain events of one profile are read from: the profile's event store
// (the project logs are the durable queue, the bus is only a doorbell).
type FeedSource interface {
	ReadAllAfter(cursors map[string]eventlog.Anchor, fn func(e eventlog.Envelope, end int64) error) (map[string]eventlog.ReadAfterResult, error)
}

// Backoff bounds of a pass that finds the mailbox full.
const (
	retryFirst = 5 * time.Millisecond
	retryMax   = 250 * time.Millisecond
)

// pump is the single consumer of a profile's domain event stream (ADR 0069). One pass reads the
// project logs after the saved anchors, announces the allowed events on the channel through the
// activation (idempotent by key), and then, only then, saves the cursor. A crash anywhere in
// between re-derives the same events, which the key drops. It runs one pass at a time.
type pump struct {
	src    FeedSource
	cursor cursorStore
	act    *activation.Activation
	dec    *decider
	log    *fileLog
	logger *slog.Logger

	mu    sync.Mutex // one pass at a time; guards st, dirty and baseline
	st    cursorState
	dirty bool
	// baseline is true on the very first start of the feed (no cursor.json and an empty channel
	// log, Clarify Q14): the first pass moves every anchor to the end of its log and announces
	// nothing, because a device gets the history through `refetch`.
	baseline bool
}

func newPump(src FeedSource, cursorPath string, act *activation.Activation, dec *decider, log *fileLog, logger *slog.Logger) (*pump, error) {
	p := &pump{src: src, cursor: newCursorStore(cursorPath), act: act, dec: dec, log: log, logger: logger}

	st, how := p.cursor.load()

	// A cursor that names a channel head the channel log does not hold belongs to another log
	// (restored from a backup, deleted): start from the beginning; keys make that safe.
	if how == loadOK && st.ChannelHead != "" {
		held, err := log.holds(st.ChannelHead)
		if err != nil {
			return nil, err
		}

		if !held {
			how = loadRescan
		}
	}

	// The first start of the feed: nothing was ever announced and nothing remembered. A missing
	// file next to a channel log that holds events is not a first start (the cursor was lost):
	// that rescans, and the keys make it safe.
	if how == loadMissing && log.lastID() == "" {
		p.baseline = true
	}

	if how == loadRescan {
		logger.Warn("session feed: cursor unusable, rescanning every project", "path", cursorPath)

		st = emptyCursor()
	}

	p.st = st

	return p, nil
}

// pass catches up: it announces what the project logs hold after the saved anchors. It returns
// when everything is announced and the cursor is saved, or at the first error, after saving the
// progress made so far.
func (p *pump) pass(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	_, err := p.src.ReadAllAfter(p.st.Projects, func(e eventlog.Envelope, end int64) error {
		if proj, ok := projectAll(e); ok && !p.baseline {
			if err := p.announce(ctx, proj); err != nil {
				return err
			}
		}

		// The anchor moves past every event, allowed or not; it is saved only after the pass.
		if a := p.st.Projects[e.Project]; a.ID != e.ID {
			p.st.Projects[e.Project] = eventlog.Anchor{ID: e.ID, Offset: end}
			p.dirty = true
		}

		return nil
	})

	// The baseline ends with a pass that read everything; the cursor is saved even when no
	// project exists yet, so a restart is not a first start again and skips nothing that comes
	// later.
	if p.baseline && err == nil {
		p.baseline = false
		p.dirty = true
	}

	return errors.Join(err, p.saveLocked())
}

// announce puts one channel event in the mailbox and waits until it is appended, retrying with
// backoff while the mailbox is full. A duplicate (its key is already in the channel log) is
// dropped inside the mailbox, in order with the commands.
func (p *pump) announce(ctx context.Context, proj Projection) error {
	build := func(version uint64) []activation.Event {
		if p.log.hasKey(proj.Key) {
			return nil
		}

		ev, err := p.dec.event(version, proj.Name, proj.QuestionID, proj.Rev, proj.Audience)
		if err != nil {
			p.logger.Error("session feed: event not built", "event", proj.String(), "err", err)

			return nil
		}

		return []activation.Event{ev}
	}

	delay := retryFirst

	for {
		err := p.act.Emit(ctx, build)
		if !errors.Is(err, activation.ErrMailboxFull) {
			return err //nolint:wrapcheck // the activation's own errors
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("session feed: %w", ctx.Err())
		case <-time.After(delay):
		}

		delay = min(delay*2, retryMax)
	}
}

// saveLocked writes the cursor when it moved. The channel log already holds every event the
// anchors stand for: the append came first.
func (p *pump) saveLocked() error {
	if !p.dirty {
		return nil
	}

	st := p.st
	st.ChannelHead = p.log.lastID()

	if err := p.cursor.save(st); err != nil {
		return fmt.Errorf("session feed: save cursor: %w", err)
	}

	p.dirty = false

	return nil
}

// close saves a last checkpoint. The runtime closes the activation after it.
func (p *pump) close() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.saveLocked()
}
