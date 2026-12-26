package deleteactivity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	mission     = "01M9Y214G4DYDY9KYJTMN4E51B"
	expedition  = "01M9Y214G4DYDY9KYJTMN4E51C"
	testProject = "agentink"
)

type fakeBus struct{ events []eventlog.Envelope }

func (b *fakeBus) Publish(_ context.Context, e eventlog.Envelope) error {
	b.events = append(b.events, e)

	return nil
}

func seed(t *testing.T, store *activitylog.Store, id string) {
	t.Helper()

	if _, err := store.Append(api.MissionActivity{MissionID: id, At: time.Now().UTC(), Agent: activity.AgentClaude, Kind: api.ActivityPrompt, Text: &api.ClippedText{Text: "secret work"}}); err != nil {
		t.Fatal(err)
	}
}

func del(t *testing.T, h *Handler, id string) int {
	t.Helper()

	mux := http.NewServeMux()
	mux.Handle("DELETE /v1/missions/{id}/activity", h)

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/v1/missions/"+id+"/activity", nil))

	return w.Code
}

// G5 (D4, Q6 A): "Delete history" removes the mission's file and leaves one
// milestone with no content in its project's log; an expedition's file goes
// with no event; a second delete is 404, a bad id 400.
func TestDeleteRemovesFileAndLogsMilestone(t *testing.T) {
	t.Parallel()

	store := activitylog.New(t.TempDir())
	missions := agentmission.NewMissions()
	raw, _ := json.Marshal(agentmission.MissionQueuedData{MissionID: mission, Project: testProject, Profile: activity.AgentClaude}) //nolint:errchkjson // static shape

	if err := missions.Apply(eventlog.Envelope{ID: eventlog.NewID(time.Now()), Type: agentmission.EventMissionQueued, Project: testProject, Subject: "mission/" + mission, Data: raw}); err != nil {
		t.Fatal(err)
	}

	bus := &fakeBus{}
	h := New(store, Options{Bus: bus, Missions: missions})

	seed(t, store, mission)
	seed(t, store, expedition)

	if code := del(t, h, mission); code != http.StatusNoContent {
		t.Fatalf("delete mission = %d", code)
	}

	if _, _, err := store.Read(mission, 0, 10); !errors.Is(err, activitylog.ErrNotFound) {
		t.Fatalf("file still there: %v", err)
	}

	if len(bus.events) != 1 || bus.events[0].Type != activity.EventMissionActivityDeleted || bus.events[0].Project != testProject ||
		bus.events[0].Subject != "mission/"+mission || string(bus.events[0].Data) != `{"mission_id":"`+mission+`"}` {
		t.Fatalf("events = %+v", bus.events)
	}

	if code := del(t, h, expedition); code != http.StatusNoContent || len(bus.events) != 1 {
		t.Fatalf("delete expedition = %d, events %d", code, len(bus.events))
	}

	if code := del(t, h, mission); code != http.StatusNotFound {
		t.Fatalf("second delete = %d", code)
	}

	if code := del(t, h, "not-a-ulid"); code != http.StatusBadRequest {
		t.Fatalf("bad id = %d", code)
	}
}

// An expedition has no project log: its delete is one slog line, with the id
// and no content (R18, P3), and no event.
func TestDeleteExpeditionLogsWithoutEvent(t *testing.T) {
	t.Parallel()

	store := activitylog.New(t.TempDir())
	bus := &fakeBus{}

	var logs bytes.Buffer

	h := New(store, Options{Bus: bus, Missions: agentmission.NewMissions(), Logger: slog.New(slog.NewTextHandler(&logs, nil))})

	seed(t, store, expedition)

	if code := del(t, h, expedition); code != http.StatusNoContent || len(bus.events) != 0 {
		t.Fatalf("delete expedition = %d, events %d", code, len(bus.events))
	}

	if !strings.Contains(logs.String(), "activity deleted") || !strings.Contains(logs.String(), "id="+expedition) {
		t.Fatalf("expedition delete not logged: %q", logs.String())
	}
}
