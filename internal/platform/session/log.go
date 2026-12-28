package session

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/activation"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// subject of every envelope the channel writes. An event with an audience restriction carries it
// after a slash, as the comma-separated token kinds that may see it (`session/client`): the
// envelope has no spare field, and the channel log is the channel's own file (Clarify Q4), so
// the schema of the project logs does not change. A bare `session` is an event of INK-68 and is
// visible to every kind.
const logSubject = "session"

// subjectFor is the envelope subject of an event with the given audience.
func subjectFor(audience []string) string {
	if len(audience) == 0 {
		return logSubject
	}

	return logSubject + "/" + strings.Join(audience, ",")
}

// audienceOf reads the audience back from an envelope subject.
func audienceOf(subject string) []string {
	rest, ok := strings.CutPrefix(subject, logSubject+"/")
	if !ok || rest == "" {
		return nil
	}

	return strings.Split(rest, ",")
}

// eventKey is the idempotency key of a channel event: the same domain fact makes the same key,
// so a second emit is dropped. It is derived from the event's own data (name, question id,
// revision), never from the id or the sequence number. An event with no key is not deduplicated.
func eventKey(name string, data json.RawMessage) string {
	switch name {
	case EventAnswerRecorded, EventQuestionAsked:
	default:
		return ""
	}

	var d struct {
		QuestionID  string `json:"question_id"`
		QuestionRev int    `json:"question_rev"`
	}

	if err := json.Unmarshal(data, &d); err != nil || d.QuestionID == "" || d.QuestionRev < 1 {
		return ""
	}

	return fmt.Sprintf("%s/%s/%d", name, d.QuestionID, d.QuestionRev)
}

// fileLog is the activation's [activation.Log] on the append-only JSONL event log of
// the profile (ADR 0005): the same envelope and ULID ids as the project logs, in a file
// of its own (Clarify Q4). A device may resume from a cursor at most window events behind
// the head; an older or unknown cursor is answered with a refetch. It also holds the keys of
// the events it holds, so the feed can refuse a fact it already announced.
type fileLog struct {
	profile string
	path    string
	window  int
	log     *eventlog.Log

	mu   sync.Mutex
	keys map[string]struct{}
	last string
}

func openFileLog(path, profile string, window int) (*fileLog, error) {
	l, err := eventlog.Open(path)
	if err != nil {
		return nil, fmt.Errorf("session: open log: %w", err)
	}

	f := &fileLog{profile: profile, path: path, window: window, log: l, keys: map[string]struct{}{}}

	if err := f.index(); err != nil {
		_ = l.Close()

		return nil, err
	}

	return f, nil
}

// index reads the log once: the id of the last event and the keys of all of them.
func (f *fileLog) index() error {
	if _, err := eventlog.Read(f.path, func(e eventlog.Envelope) error {
		f.last = e.ID

		if k := eventKey(e.Type, e.Data); k != "" {
			f.keys[k] = struct{}{}
		}

		return nil
	}); err != nil {
		return fmt.Errorf("session: read log: %w", err)
	}

	return nil
}

// Append writes the events, one fsynced line each.
func (f *fileLog) Append(_ context.Context, events []activation.Event) error {
	for _, ev := range events {
		env := eventlog.Envelope{
			ID: ev.ID, Type: ev.Name, At: timeOf(ev.ID), Project: f.profile, Subject: subjectFor(ev.Audience), Data: ev.Data,
		}

		if err := f.log.Append(env); err != nil {
			return fmt.Errorf("session: append: %w", err)
		}

		f.mu.Lock()
		f.last = ev.ID

		if k := eventKey(ev.Name, ev.Data); k != "" {
			f.keys[k] = struct{}{}
		}
		f.mu.Unlock()
	}

	return nil
}

// hasKey says whether an event with the key is in the log.
func (f *fileLog) hasKey(key string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	_, ok := f.keys[key]

	return ok
}

// lastID is the id of the last event, or "" for an empty log.
func (f *fileLog) lastID() string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.last
}

// ReadAfter returns the events after afterID, or all of them when it is empty. It returns
// [activation.ErrCursorUnknown] for an id the log does not hold or that is out of the window.
func (f *fileLog) ReadAfter(_ context.Context, afterID string) ([]activation.Event, error) {
	var all []activation.Event

	if _, err := eventlog.Read(f.path, func(e eventlog.Envelope) error {
		all = append(all, activation.Event{ID: e.ID, Name: e.Type, Data: e.Data, Audience: audienceOf(e.Subject)})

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

// holds says whether the log holds an event with the id.
func (f *fileLog) holds(id string) (bool, error) {
	found := false

	if _, err := eventlog.Read(f.path, func(e eventlog.Envelope) error {
		found = found || e.ID == id

		return nil
	}); err != nil {
		return false, fmt.Errorf("session: read log: %w", err)
	}

	return found, nil
}

func (f *fileLog) Close() error { return f.log.Close() }
