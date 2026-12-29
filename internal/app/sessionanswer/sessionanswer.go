// Package sessionanswer lets the session channel's inbox.answer command reach the inbox's own answer slice.
package sessionanswer

import (
	"context"
	"errors"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/inbox/confirmanswer"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/session"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// Answerer lets the session channel's `inbox.answer` command reach the inbox's own
// answer slice (confirmanswer), the one POST /v1/questions/{id}/answer uses. It adds no rule
// of its own: the slice's refusals become the command's rejection codes.
//
// The answer goes to the inbox of the profile whose channel carried the command (INK-69 H6).
// Answerer implements session.Answerer over a per-scope confirm function.
type Answerer struct {
	// Confirm returns the confirm slice of the scope's inbox and the release of the hold on its runtime.
	Confirm func(ctx context.Context, scope tenancy.Scope) (*confirmanswer.Handler, func(), error)
}

// Answer confirms the question in the inbox of a.Scope.
func (c Answerer) Answer(ctx context.Context, a session.Answer) error {
	req := api.ConfirmAnswerRequest{QuestionRev: a.QuestionRev, Words: a.Words, Actor: "channel:" + a.Actor}

	// The stamp is exactly the field the REST panel sends, and only when the command carried it.
	if a.Stamp {
		req.Fields = map[string]api.AnswerField{"stamp": {Kind: "stamp", Value: true, Confidence: 1, Confirmed: true}}
	}

	confirm, release, err := c.Confirm(ctx, a.Scope)
	if err != nil {
		return err
	}

	defer release()

	_, err = confirm.Handle(ctx, a.QuestionID, req)

	switch {
	case err == nil:
		return nil
	case errors.Is(err, confirmanswer.ErrNotFound):
		return &session.RefusalError{Code: "unknown_question", Message: "there is no such question"}
	case errors.Is(err, confirmanswer.ErrAlreadyAnswered):
		return &session.RefusalError{Code: "already_answered", Message: "the question is already answered or withdrawn"}
	case errors.Is(err, confirmanswer.ErrStaleRevision):
		return &session.RefusalError{Code: "stale_question", Message: "the question changed; reload it and answer again"}
	case errors.Is(err, confirmanswer.ErrCriticalStampRequired):
		return &session.RefusalError{Code: "stamp_required", Message: "a critical question needs the owner's stamp: send stamp true"}
	case errors.Is(err, confirmanswer.ErrBadRevision), errors.Is(err, confirmanswer.ErrEmptyWords), errors.Is(err, contracts.ErrInvalid):
		return &session.RefusalError{Code: "bad_answer", Message: "the answer does not match the question"}
	default:
		return err
	}
}
