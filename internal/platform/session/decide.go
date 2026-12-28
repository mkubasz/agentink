package session

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/oklog/ulid/v2"

	"github.com/mkubasz/agentink/internal/platform/activation"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// Command and event names of the first real command (Clarify Q5).
const (
	CommandNoteAdd = "note.add"
	EventNoteAdded = "note_added"
	maxNoteRunes   = 2000
)

// decider turns commands into events. It runs on the mailbox goroutine, one command at a
// time, so it holds the last event id without a lock. Besides the clock and the id
// generator it does no I/O.
type decider struct {
	now  func() time.Time
	last string
}

func (d *decider) decide(_ context.Context, version uint64, cmd activation.Command) ([]activation.Event, error) {
	switch cmd.Name {
	case CommandNoteAdd:
		return d.noteAdd(version, cmd)
	default:
		return nil, &activation.RejectionError{Code: "unknown_command", Message: "the hub does not know this command"}
	}
}

func (d *decider) noteAdd(version uint64, cmd activation.Command) ([]activation.Event, error) {
	var p struct {
		Text string `json:"text"`
	}

	if err := json.Unmarshal(cmd.Payload, &p); err != nil || strings.TrimSpace(p.Text) == "" {
		return nil, &activation.RejectionError{Code: "bad_payload", Message: `note.add needs {"text": a non-empty string}`}
	}

	if utf8.RuneCountInString(p.Text) > maxNoteRunes {
		return nil, &activation.RejectionError{Code: "note_too_long", Message: "a note holds at most 2000 characters"}
	}

	data, err := json.Marshal(struct {
		Text string `json:"text"`
		Seq  uint64 `json:"seq"`
	}{Text: p.Text, Seq: version + 1})
	if err != nil {
		return nil, err //nolint:wrapcheck // a string and a number always marshal
	}

	d.last = eventlog.NewIDAfter(d.last, d.now())

	return []activation.Event{{ID: d.last, Name: EventNoteAdded, Data: data}}, nil
}

// timeOf is the time a ULID carries; the envelope's `at` is the moment the id was made.
func timeOf(id string) time.Time {
	u, err := ulid.ParseStrict(id)
	if err != nil {
		return time.Now().UTC()
	}

	return ulid.Time(u.Time()).UTC()
}
