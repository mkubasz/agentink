package deliveranswer

import (
	"testing"

	"github.com/mkubasz/agentink/internal/platform/eventgolden"
)

func TestGolden_DeliveryOutcomes(t *testing.T) {
	t.Parallel()

	const q = "01JX0000000000000000000002"

	eventgolden.Check(t, "events/agents/v1/answer-delivered", "answer-delivered",
		outcomeData{Orchestrator: "rex", QuestionID: q, BatchID: "01JX0000000000000000000009"})
	eventgolden.Check(t, "events/agents/v1/delivery-failed", "delivery-failed",
		outcomeData{Orchestrator: "rex", QuestionID: q, Reason: "delivery queue full"})
}
