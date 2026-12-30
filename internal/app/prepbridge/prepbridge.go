// Package prepbridge adapts the inbox slices and read-only preclarify runner
// for dispatchmission without creating cross-context or sibling-slice imports
// (ADR 0001, ADR 0077).
package prepbridge

import (
	"context"
	"errors"
	"slices"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	agentprofiles "github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/preclarify"
	"github.com/mkubasz/agentink/internal/inbox/askquestion"
	inboxdomain "github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/inbox/withdrawquestion"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// Questions bridges inbox Ask/Withdraw/Questions for both dispatchmission and preclarify.
type Questions struct {
	Qs       *inboxdomain.Questions
	AskH     *askquestion.Handler
	Withdraw *withdrawquestion.Handler
}

var (
	_ dispatchmission.PrepQuestions = (*Questions)(nil)
	_ preclarify.Questions          = preclarifyQuestions{}
	_ dispatchmission.PrepRunner    = (*preclarify.Runner)(nil)
)

// Wire constructs both the PrepRunner and PrepQuestions adapters for dispatchmission.
func Wire(
	bus preclarify.Publisher,
	profiles *agentprofiles.Catalog,
	qs *inboxdomain.Questions,
	askH *askquestion.Handler,
	withdraw *withdrawquestion.Handler,
) (dispatchmission.PrepRunner, dispatchmission.PrepQuestions) {
	q := &Questions{Qs: qs, AskH: askH, Withdraw: withdraw}
	r := preclarify.New(preclarify.Options{
		Bus:       bus,
		Profiles:  profiles,
		Questions: q.PreclarifyAdapter(),
	})

	return r, q
}

// Ask satisfies dispatchmission.PrepQuestions.
func (q *Questions) Ask(ctx context.Context, req dispatchmission.PrepAskRequest) (string, error) {
	return q.ask(ctx, req.Project, req.Cwd, req.Question)
}

// PreclarifyAdapter returns a preclarify.Questions view backed by q.
func (q *Questions) PreclarifyAdapter() preclarify.Questions {
	return preclarifyQuestions{q: q}
}

type preclarifyQuestions struct{ q *Questions }

func (p preclarifyQuestions) Ask(ctx context.Context, req preclarify.AskRequest) (string, error) {
	return p.q.ask(ctx, req.Project, req.Cwd, req.Question)
}

func (q *Questions) ask(ctx context.Context, project, cwd string, raw []byte) (string, error) {
	if q == nil || q.AskH == nil {
		return "", errors.New("prepbridge: ask handler unavailable")
	}

	res, err := q.AskH.Handle(ctx, api.AskRequest{
		Project:  project,
		Cwd:      cwd,
		Question: raw,
	})
	if err != nil {
		return "", err
	}

	return res.QuestionID, nil
}

// OpenCount returns the count of pending (unanswered) questions for missionID.
func (q *Questions) OpenCount(missionID string) int {
	if q == nil || q.Qs == nil || missionID == "" {
		return 0
	}

	return len(q.Qs.Rows(inboxdomain.InboxFilter{MissionID: missionID, Status: "pending"}, nil))
}

// ConfirmedIDs returns sorted question IDs of answered questions for missionID.
func (q *Questions) ConfirmedIDs(missionID string) []string {
	if q == nil || q.Qs == nil || missionID == "" {
		return nil
	}

	rows := q.Qs.Rows(inboxdomain.InboxFilter{MissionID: missionID, Status: "answered"}, nil)
	ids := make([]string, 0, len(rows))

	for _, r := range rows {
		ids = append(ids, r.QuestionID)
	}

	slices.Sort(ids)

	return ids
}

// WithdrawRound withdraws all still-pending questions belonging to (project, roundID).
func (q *Questions) WithdrawRound(ctx context.Context, project, roundID string) error {
	if q == nil || q.Qs == nil || q.Withdraw == nil || roundID == "" {
		return nil
	}

	rows := q.Qs.Rows(inboxdomain.InboxFilter{Project: project, RoundID: roundID, Status: "pending"}, nil)

	var errs error

	for _, r := range rows {
		if _, err := q.Withdraw.Handle(ctx, r.QuestionID, api.WithdrawQuestionRequest{
			Actor:  "hub",
			Reason: "pre-clarification retried",
		}); err != nil && !errors.Is(err, withdrawquestion.ErrNotPending) {
			errs = errors.Join(errs, err)
		}
	}

	return errs
}
