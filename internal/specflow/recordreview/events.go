package recordreview

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

func recorded(project string, data domain.ReviewRoundRecordedData, now time.Time) (eventlog.Envelope, error) {
	payload, err := json.Marshal(data)
	if err != nil {
		return eventlog.Envelope{}, fmt.Errorf("recordreview: marshal event: %w", err)
	}

	id := eventlog.NewID(now)

	return eventlog.Envelope{
		ID: id, Type: domain.EventReviewRoundRecorded, At: now.UTC(), Project: project,
		Subject: "spec/" + data.SpecID, Rev: 1, CorrelationID: id, Data: payload,
	}, nil
}
