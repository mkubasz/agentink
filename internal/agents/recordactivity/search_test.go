package recordactivity_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/recordactivity"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestHandleRead_SearchQueryAndKindFilter(t *testing.T) {
	t.Parallel()

	store := activitylog.New(filepath.Join(t.TempDir(), "activity"))
	h := recordactivity.New(store, recordactivity.Options{})

	now := time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC)
	missionID := "01MA079MQF2W5R2XHS7C312XC8"

	records := []api.MissionActivity{
		{At: now, MissionID: missionID, Agent: "agy", Kind: api.ActivityPrompt, Text: &api.ClippedText{Text: "Build DuckPGQ decision graph"}},
		{At: now.Add(time.Second), MissionID: missionID, Agent: "agy", Kind: api.ActivityToolStart, Tool: "read_file", Input: &api.ClippedText{Text: `{"path":"internal/platform/duckindex/graph.go"}`}},
		{At: now.Add(2 * time.Second), MissionID: missionID, Agent: "agy", Kind: api.ActivityToolFailed, Tool: "run_command", Output: &api.ClippedText{Text: "exit status 1: duckpgq missing"}},
		{At: now.Add(3 * time.Second), MissionID: missionID, Agent: "agy", Kind: api.ActivityTurnEnd, Text: &api.ClippedText{Text: "Done implementing knowledge module"}},
	}

	for _, rec := range records {
		if _, err := h.Handle(context.Background(), recordactivity.Record{ID: missionID, Activity: rec}); err != nil {
			t.Fatalf("Handle %s: %v", rec.Kind, err)
		}
	}

	page, err := h.HandleRead(context.Background(), recordactivity.Read{ID: missionID, Query: "duckpgq"})
	if err != nil {
		t.Fatalf("HandleRead query: %v", err)
	}

	if !page.Filtered || page.TotalRecords != 4 || page.TotalMatched != 2 || len(page.Records) != 2 {
		t.Fatalf("unexpected search page: %+v", page)
	}

	errPage, err := h.HandleRead(context.Background(), recordactivity.Read{ID: missionID, Kind: "errors"})
	if err != nil {
		t.Fatalf("HandleRead kind=errors: %v", err)
	}

	if errPage.TotalMatched != 1 || len(errPage.Records) != 1 || errPage.Records[0].Kind != api.ActivityToolFailed {
		t.Fatalf("unexpected errors page: %+v", errPage)
	}
}
