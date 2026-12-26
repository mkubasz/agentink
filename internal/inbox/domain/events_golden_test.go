package domain_test

import (
	"encoding/json"
	"testing"

	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/eventgolden"
)

func TestGolden_QuestionAsked(t *testing.T) {
	t.Parallel()

	eventgolden.Check(t, "events/inbox/v1/question-asked", "question-asked", domain.Asked{
		Question:    json.RawMessage(`{"kind":"decision","title":"Which printer?","options":[{"key":"A","label":"Till","recommended":true},{"key":"B","label":"Any"}]}`),
		ContentHash: "3f2a9c1d7b5e8f0a1c2d3e4f5a6b7c8d",
		Host:        "vps-1",
	})
}
