package recordcheck

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

func recorded(project string, data domain.CheckRecordedData, now time.Time) (eventlog.Envelope, error) {
	return onSpec(domain.EventCheckRecorded, project, data.SpecID, data, now)
}

func waiverAsked(project string, data domain.CheckWaiverAskedData, now time.Time) (eventlog.Envelope, error) {
	return onSpec(domain.EventCheckWaiverAsked, project, data.SpecID, data, now)
}

func onSpec(kind, project, specID string, data any, now time.Time) (eventlog.Envelope, error) {
	payload, err := json.Marshal(data)
	if err != nil {
		return eventlog.Envelope{}, fmt.Errorf("recordcheck: marshal event: %w", err)
	}

	id := eventlog.NewID(now)

	return eventlog.Envelope{
		ID: id, Type: kind, At: now.UTC(), Project: project,
		Subject: "spec/" + specID, Rev: 1, CorrelationID: id, Data: payload,
	}, nil
}
