package domain_test

import (
	"testing"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventgolden"
)

func TestGolden_ProposalDecided(t *testing.T) {
	t.Parallel()

	eventgolden.Check(t, "events/orders/v1/proposal-decided", "proposal-decided", domain.ProposalDecided{
		RunID:    "01JTESTIMPROVERUN000000001",
		Proposal: 1,
		Decision: api.ProposalRejected,
		Reason:   "too broad for this milestone",
		SpecID:   "INK-70",
		OrderID:  "ord-spec-architect",
		OldText:  "Keep the old route open.",
		NewText:  "Remove the route.",
		Why:      "Reduces remote attack surface",
	})
}
