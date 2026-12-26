package confirmanswer

import (
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventgolden"
)

func TestGolden_AnswerConfirmed(t *testing.T) {
	t.Parallel()

	eventgolden.Check(t, "events/inbox/v1/answer-confirmed", "answer-confirmed", browserAnswer{
		QuestionID: "01JBQ4P9V7G3ZK8XW2M5N6C7D8", QuestionRev: 1, Status: "confirmed",
		Source: browserSource{Kind: "browser", Actor: "owner"},
		Fields: map[string]api.AnswerField{
			"choice": {Kind: "choice", Value: "A", Confidence: 1, Confirmed: true},
			"note":   {Kind: "text", Value: "loopback only", Confidence: 1, Confirmed: true, Crop: "crops/note.png"},
		},
		Words: "A — loopback only", ConfirmedAt: "2026-12-15T12:00:00.000Z",
		RoundID: "01JBQ4PB2D6G0J3K4M5N6P7Q8T", BatchID: "01JBQ4PB2D6G0J3K4M5N6P7Q8S", DeliveryMode: "batch",
	})
}

func TestGolden_AnswerBatchConfirmed(t *testing.T) {
	t.Parallel()

	// The same shape commitBatch publishes.
	eventgolden.Check(t, "events/inbox/v1/answer-batch-confirmed", "answer-batch-confirmed", map[string]any{
		"batch_id": "01JBQ4PB2D6G0J3K4M5N6P7Q8S", "question_ids": []string{"01JBQ4P9V7G3ZK8XW2M5N6C7D8"}, "round_id": "01JBQ4PB2D6G0J3K4M5N6P7Q8T",
	})
}
