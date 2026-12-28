package app

import (
	"context"
	"errors"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/inbox/confirmanswer"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/session"
)

// channelAnswerer lets the session channel's `inbox.answer` command reach the inbox's own
// answer slice (confirmanswer), the one POST /v1/questions/{id}/answer uses. It adds no rule
// of its own: the slice's refusals become the command's rejection codes.
type channelAnswerer struct{ confirm *confirmanswer.Handler }

func (c channelAnswerer) Answer(ctx context.Context, a session.Answer) error {
	_, err := c.confirm.Handle(ctx, a.QuestionID, api.ConfirmAnswerRequest{
		QuestionRev: a.QuestionRev, Words: a.Words, Actor: "channel:" + a.Actor,
	})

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
		return &session.RefusalError{Code: "stamp_required", Message: "a critical question needs a stamp, answer it on the owner's own screen"}
	case errors.Is(err, confirmanswer.ErrBadRevision), errors.Is(err, confirmanswer.ErrEmptyWords), errors.Is(err, contracts.ErrInvalid):
		return &session.RefusalError{Code: "bad_answer", Message: "the answer does not match the question"}
	default:
		return err
	}
}
