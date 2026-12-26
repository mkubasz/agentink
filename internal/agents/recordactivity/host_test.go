package recordactivity

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// TestRecordActivity_HostEntriesOnceAndInOrder: a machine sends its entries in the
// order it kept them, and again after a cut; some may have gone in a gap of a full
// spool. Each is on the timeline once, in the machine's order, also after a restart
// of the hub; one that comes after a later one is not put back before it.
func TestRecordActivity_HostEntriesOnceAndInOrder(t *testing.T) {
	t.Parallel()

	store := activitylog.New(t.TempDir())
	h := New(store, Options{})
	base := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	send := func(n uint64) {
		t.Helper()

		minutes := time.Duration(n%1000) * time.Minute

		rec := api.MissionActivity{
			At: base.Add(minutes), Agent: activity.AgentClaude, Kind: api.ActivityPrompt,
			Text: &api.ClippedText{Text: strconv.FormatUint(n, 10)},
		}
		if _, err := h.Handle(t.Context(), Record{ID: mission, Activity: rec, Origin: &api.OriginSeq{Epoch: "e1", N: n}}); err != nil {
			t.Fatal(err)
		}
	}

	for _, n := range []uint64{1, 2, 3, 2, 3, 5, 4} {
		send(n)
	}

	h = New(store, Options{})

	for _, n := range []uint64{5, 6} {
		send(n)
	}

	page, err := h.HandleRead(t.Context(), Read{ID: mission})
	if err != nil {
		t.Fatal(err)
	}

	got := make([]string, 0, len(page.Records))
	for _, r := range page.Records {
		got = append(got, r.Text.Text)
	}

	if want := []string{"1", "2", "3", "5", "6"}; !slices.Equal(got, want) {
		t.Fatalf("timeline %q, want %q", got, want)
	}
}

// TestRecordActivity_HubMarkerSkipsHostMissions: the hub marks when it was down on
// the runs it watches itself. A mission on a machine goes on while the hub is down,
// and the machine keeps its entries, so its timeline gets no marker.
func TestRecordActivity_HubMarkerSkipsHostMissions(t *testing.T) {
	t.Parallel()

	const onHost = "01M9Y214G4DYDY9KYJTMN4E51C"

	missions := agentmission.NewMissions()
	queued(t, missions)

	raw := []byte(`{"mission_id":"` + onHost + `","project":"` + testProject + `","profile":"claude","host":"vps-1","runtime_kind":"host"}`)
	if err := missions.Apply(eventlog.Envelope{
		ID: eventlog.NewID(time.Now()), Type: agentmission.EventMissionQueued, Project: testProject, Subject: "mission/" + onHost, Data: raw,
	}); err != nil {
		t.Fatal(err)
	}

	store := activitylog.New(t.TempDir())
	h := New(store, Options{Missions: missions, Bus: &fakeBus{missions: missions}})
	base := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	for _, id := range []string{mission, onHost} {
		rec := api.MissionActivity{At: base, Agent: activity.AgentClaude, Kind: api.ActivityPrompt}
		if _, err := h.Handle(context.Background(), Record{ID: id, Activity: rec}); err != nil {
			t.Fatal(err)
		}
	}

	if err := h.MarkHub(api.ActivityHubStopped, base.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	for id, want := range map[string]int{mission: 2, onHost: 1} {
		recs, err := store.All(id)
		if err != nil || len(recs) != want {
			t.Errorf("%s: %d records, want %d (%v)", id, len(recs), want, err)
		}
	}
}
