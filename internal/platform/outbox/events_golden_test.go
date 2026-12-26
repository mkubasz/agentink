package outbox_test

import (
	"encoding/json"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/eventgolden"
)

// The three outbox events are internal, but they are written to the log and
// read back after a restart, so their wire shape is frozen like any other.
func TestGolden_OutboxEvents(t *testing.T) {
	t.Parallel()

	eventgolden.Check(t, "events/platform/v1/outbox-intent-recorded", "outbox-intent-recorded", map[string]any{
		"kind": "answer-delivery", "key": "01JX0000000000000000000001", "target": "rex",
		"payload": json.RawMessage(`{"question_ids":["01JX0000000000000000000002"]}`),
	})
	eventgolden.Check(t, "events/platform/v1/outbox-attempted", "outbox-attempted", map[string]any{
		"intent_id": "01JX0000000000000000000003",
	})
	eventgolden.Check(t, "events/platform/v1/outbox-completed", "outbox-completed", map[string]any{
		"intent_id": "01JX0000000000000000000003", "outcome": "unknown", "reason": "outcome unknown after restart",
	})
}
