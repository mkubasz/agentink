package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/mkubasz/agentink/internal/platform/activation"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// Answer is what `inbox.answer` hands to the inbox slice. Words are the owner's text as data;
// the slice never reads them as an instruction (brief section 7).
type Answer struct {
	QuestionID  string
	QuestionRev int
	Words       string
	// Stamp is true only when the command said so; the slice needs it for a critical question.
	Stamp bool
	// Actor is the device that sent the command.
	Actor string
}

// Answerer records an answer through the inbox's own slice (confirmanswer). The hub reimplements
// none of its rules: the slice decides, the channel carries the outcome.
type Answerer interface {
	Answer(ctx context.Context, a Answer) error
}

// RefusalError is the error an [Answerer] returns when the slice refuses the answer on its merits
// (unknown or answered question, stale revision, a critical question that needs a stamp). The
// command is acked as rejected with Code and Message; any other error fails the command.
type RefusalError struct{ Code, Message string }

func (r *RefusalError) Error() string { return "session: answer refused: " + r.Code + ": " + r.Message }

// effect records the accepted command's side effect: the answer, through the [Answerer].
func (h *Hub) effect(ctx context.Context, cmd activation.Command, _ []activation.Event) error {
	if cmd.Name != CommandInboxAnswer {
		return nil
	}

	if h.cfg.Answerer == nil {
		return &activation.RejectionError{Code: "not_available", Message: "answering is not available on this hub"}
	}

	p, rej := parseAnswer(cmd.Payload)
	if rej != nil {
		return rej
	}

	err := h.cfg.Answerer.Answer(ctx, Answer{QuestionID: p.QuestionID, QuestionRev: p.QuestionRev, Words: p.Words, Stamp: p.Stamp, Actor: cmd.Device})

	var refusal *RefusalError
	if errors.As(err, &refusal) {
		return &activation.RejectionError{Code: refusal.Code, Message: refusal.Message}
	}

	return err
}

// RecordAnswer announces on the channel of scope that a question was confirmed by another
// source (the browser panel, the CLI, the e-ink reader): the first bridge of a domain event
// onto the channel. Devices learn the question id and its revision, never the words. It is
// ordered with the commands, so the event is live for connected devices and a replay for the
// others. It is at most once: nothing is replayed to the bridge after a restart.
func (h *Hub) RecordAnswer(ctx context.Context, scope tenancy.Scope, questionID string, rev int) error {
	rt, release, err := h.registry.Acquire(ctx, scope)
	if err != nil {
		return fmt.Errorf("session: bridge answer: %w", err)
	}
	defer release()

	var buildErr error

	err = rt.act.Emit(ctx, func(version uint64) []activation.Event {
		ev, err := rt.dec.answerRecorded(version, questionID, rev)
		if err != nil {
			buildErr = err

			return nil
		}

		return []activation.Event{ev}
	})

	return errors.Join(err, buildErr)
}
