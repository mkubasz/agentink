package session

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/oklog/ulid/v2"

	"github.com/mkubasz/agentink/internal/platform/activation"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// The one command a client device may send over the channel, and the event it makes
// (Clarify Q5). Mission launch and control, and host files, are not available over the
// channel: ADR 0068 Q7 gives a `client` token no part in them.
const (
	CommandInboxAnswer  = "inbox.answer"
	EventAnswerRecorded = "answer_recorded"
	maxAnswerRunes      = 4000 // contracts/answer.schema.json: words
)

// KindClient is the token kind of a client device (ink domain KindClient); the channel is its
// transport, so it is the kind of every subscriber until a second kind may open it.
const KindClient = "client"

// Rejection codes of a command.
const (
	codeNotAllowed = "command_not_allowed"
	codeBadPayload = "bad_payload"
)

var questionIDRe = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)

// answerPayload is the payload of `inbox.answer`: the same data POST /v1/questions/{id}/answer
// takes (the question id, its revision, the owner's words). Words are data, never an instruction.
type answerPayload struct {
	QuestionID  string `json:"question_id"`
	QuestionRev int    `json:"question_rev"`
	Words       string `json:"words"`
	// Stamp is the owner's stamp on a critical question. Absent is false; it is never defaulted
	// and never taken from the token (a token is not a stamp).
	Stamp bool `json:"stamp"`
}

// parseAnswer checks the payload shape.
func parseAnswer(raw json.RawMessage) (answerPayload, *activation.RejectionError) {
	var p answerPayload

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	bad := func(msg string) (answerPayload, *activation.RejectionError) {
		return answerPayload{}, &activation.RejectionError{Code: codeBadPayload, Message: msg}
	}

	if err := dec.Decode(&p); err != nil {
		return bad(`inbox.answer needs {"question_id", "question_rev", "words"} and an optional boolean "stamp", nothing else`)
	}

	switch {
	case !questionIDRe.MatchString(p.QuestionID):
		return bad("question_id is a 26-character ULID")
	case p.QuestionRev < 1:
		return bad("question_rev must be at least 1")
	case strings.TrimSpace(p.Words) == "":
		return bad("words must not be empty")
	case utf8.RuneCountInString(p.Words) > maxAnswerRunes:
		return bad("words hold at most 4000 characters")
	}

	return p, nil
}

// decider turns commands into events. It runs on the mailbox goroutine, one command at a
// time, so it holds the last event id without a lock. Besides the clock and the id
// generator it does no I/O: recording the answer in the inbox is the activation's effect.
type decider struct {
	now  func() time.Time
	last string
}

func (d *decider) decide(_ context.Context, version uint64, cmd activation.Command) ([]activation.Event, error) {
	if cmd.Name != CommandInboxAnswer {
		return nil, &activation.RejectionError{Code: codeNotAllowed, Message: "this command is not available over the session channel"}
	}

	p, rej := parseAnswer(cmd.Payload)
	if rej != nil {
		return nil, rej
	}

	ev, err := d.answerRecorded(version, p.QuestionID, p.QuestionRev)
	if err != nil {
		return nil, err
	}

	return []activation.Event{ev}, nil
}

// answerRecorded makes the event of an answered question made by a command of a client.
func (d *decider) answerRecorded(version uint64, questionID string, rev int) (activation.Event, error) {
	return d.event(version, EventAnswerRecorded, questionID, rev, []string{KindClient})
}

// event makes a channel event about a question: its id, its revision and the position in the log,
// never the words. It names the question, not the answer: other devices refetch the inbox, and the
// words stay in the project's own log and the owner's inbox. Both a command and the feed use it,
// always on the mailbox goroutine.
func (d *decider) event(version uint64, name, questionID string, rev int, audience []string) (activation.Event, error) {
	data, err := json.Marshal(struct {
		QuestionID  string `json:"question_id"`
		QuestionRev int    `json:"question_rev"`
		Seq         uint64 `json:"seq"`
	}{questionID, rev, version + 1})
	if err != nil {
		return activation.Event{}, err //nolint:wrapcheck // strings and numbers always marshal
	}

	d.last = eventlog.NewIDAfter(d.last, d.now())

	return activation.Event{ID: d.last, Name: name, Data: data, Audience: audience}, nil
}

// timeOf is the time a ULID carries; the envelope's `at` is the moment the id was made.
func timeOf(id string) time.Time {
	u, err := ulid.ParseStrict(id)
	if err != nil {
		return time.Now().UTC()
	}

	return ulid.Time(u.Time()).UTC()
}
