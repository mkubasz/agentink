package review_test

import (
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain/review"
	"github.com/mkubasz/agentink/internal/platform/eventgolden"
)

func TestGolden_ReviewEvents(t *testing.T) {
	t.Parallel()

	eventgolden.Check(t, "events/agents/v1/review-finished", "review-finished", review.ReviewFinishedData{
		MissionID: "01JX0000000000000000000001", Verdict: "changes_requested", Note: "tighten the tests", Comments: 2,
	})
	eventgolden.Check(t, "events/agents/v1/review-delivered", "review-delivered", review.ReviewDeliveredData{How: "typed"})
	eventgolden.Check(t, "events/agents/v1/review-delivery-failed", "review-delivery-failed", review.ReviewDeliveryFailedData{
		How: "typed", Reason: "the agent waits for an answer", HeldBy: "01JX0000000000000000000002",
	})
}
