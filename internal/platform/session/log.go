package session

import (
	"context"
	"fmt"

	"github.com/mkubasz/agentink/internal/platform/activation"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// subject of every envelope the channel writes.
const logSubject = "session"

// fileLog is the activation's [activation.Log] on the append-only JSONL event log of
// the profile (ADR 0005): the same envelope and ULID ids as the project logs, in a file
// of its own (Clarify Q4). A device may resume from a cursor at most window events behind
// the head; an older or unknown cursor is answered with a refetch.
type fileLog struct {
	profile string
	path    string
	window  int
	log     *eventlog.Log
}

func openFileLog(path, profile string, window int) (*fileLog, error) {
	l, err := eventlog.Open(path)
	if err != nil {
		return nil, fmt.Errorf("session: open log: %w", err)
	}

	return &fileLog{profile: profile, path: path, window: window, log: l}, nil
}

// Append writes the events, one fsynced line each.
func (f *fileLog) Append(_ context.Context, events []activation.Event) error {
	for _, ev := range events {
		env := eventlog.Envelope{
			ID: ev.ID, Type: ev.Name, At: timeOf(ev.ID), Project: f.profile, Subject: logSubject, Data: ev.Data,
		}

		if err := f.log.Append(env); err != nil {
			return fmt.Errorf("session: append: %w", err)
		}
	}

	return nil
}

// ReadAfter returns the events after afterID, or all of them when it is empty. It returns
// [activation.ErrCursorUnknown] for an id the log does not hold or that is out of the window.
func (f *fileLog) ReadAfter(_ context.Context, afterID string) ([]activation.Event, error) {
	var all []activation.Event

	if _, err := eventlog.Read(f.path, func(e eventlog.Envelope) error {
		all = append(all, activation.Event{ID: e.ID, Name: e.Type, Data: e.Data})

		return nil
	}); err != nil {
		return nil, fmt.Errorf("session: read log: %w", err)
	}

	if afterID == "" {
		return all, nil
	}

	for i, ev := range all {
		if ev.ID != afterID {
			continue
		}

		if missed := len(all) - (i + 1); missed > f.window {
			return nil, activation.ErrCursorUnknown
		}

		return all[i+1:], nil
	}

	return nil, activation.ErrCursorUnknown
}

func (f *fileLog) lastID() (string, error) {
	events, err := f.ReadAfter(context.Background(), "")
	if err != nil || len(events) == 0 {
		return "", err
	}

	return events[len(events)-1].ID, nil
}

func (f *fileLog) Close() error { return f.log.Close() }
