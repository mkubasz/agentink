package improve

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// decided is the event of the owner's decision. A rejected change is a case for
// the runs after this one.
func decided(run api.ImproveRun, p api.ImproveProposal, decision, reason string, now time.Time) (eventlog.Envelope, error) {
	was, fresh, why := domain.DecidedTexts(p)

	payload, err := json.Marshal(domain.ProposalDecided{
		RunID: run.ID, Proposal: p.N, Decision: decision, Reason: reason, SpecID: run.SpecID, OrderID: run.OrderID,
		OldText: was, NewText: fresh, Why: why,
	})
	if err != nil {
		return eventlog.Envelope{}, fmt.Errorf("orders: marshal event: %w", err)
	}

	subject := "project/" + run.Project
	if run.SpecID != "" {
		subject = "spec/" + run.SpecID
	}

	id := eventlog.NewID(now)

	return eventlog.Envelope{
		ID: id, Type: domain.EventProposalDecided, At: now.UTC(), Project: run.Project,
		Subject: subject, Rev: 1, CorrelationID: id, Data: payload,
	}, nil
}
