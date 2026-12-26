package dispatchmission_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const shareFolder = `{"share_folder":true}`

func (f *folderHub) requeue(t *testing.T, id, body string) (int, api.MissionView) {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/missions/{id}/requeue", f.HandleRequeue)

	rec := postMissionJSON(mux, "/v1/missions/"+id+"/requeue", body)

	var m api.MissionView
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("requeue %s: %d %s", id, rec.Code, rec.Body)
	}

	return rec.Code, m
}

// "Start it anyway": the waiting mission itself starts, beside the one that works there.
func TestRequeue_StartsBesideTheHolder(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{IdempotencyKey: "k"})

	time.Sleep(50 * time.Millisecond) // the queue has nothing to do until it is told

	if code, m := f.requeue(t, second.MissionID, shareFolder); code != http.StatusOK || m.MissionID != second.MissionID {
		t.Fatalf("requeue = %d %+v, want the same mission", code, m)
	}

	waitForStatus(t, f.missions, second.MissionID, mission.MissionStatusRunning)
	assertRunning(t, "the holder", f.view(t, first.MissionID))

	if again, created, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go", IdempotencyKey: "k"}); err != nil || created || again.MissionID != second.MissionID {
		t.Errorf("same key = %s, %v, %v, want the requeued mission", again.MissionID, created, err)
	}
}

// It lifts only the folder's limit, and the mission keeps its place.
func TestRequeue_StillWaitsForASlotInItsPlace(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	f.maxActive.Store(1)

	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	third := f.launch(t, testProjectOther, api.LaunchMissionRequest{})

	code, m := f.requeue(t, second.MissionID, shareFolder)
	if code != http.StatusOK {
		t.Fatalf("requeue = %d", code)
	}

	assertWaits(t, "requeued", m, mission.WaitsForSlots, "")

	if code, _ := f.requeue(t, second.MissionID, shareFolder); code != http.StatusOK {
		t.Errorf("a second press = %d, want 200", code)
	}

	f.stop(t, first.MissionID)
	waitForStatus(t, f.missions, second.MissionID, mission.MissionStatusRunning)
	assertWaits(t, "the one behind it", f.view(t, third.MissionID), mission.WaitsForSlots, "")
}

func TestRequeue_Refusals(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	running := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	waiting := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	stopping := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	ended := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	f.stop(t, ended.MissionID)

	release, err := f.missions.Claim(t.Context(), stopping.MissionID) // as Stop does
	if err != nil {
		t.Fatal(err)
	}

	defer release()

	for name, tc := range map[string]struct {
		id, body string
		want     int
	}{
		"nothing asked for": {waiting.MissionID, `{}`, http.StatusBadRequest},
		"unknown":           {"01MAF3E2AACV1HCB4Z2QR4SN92", shareFolder, http.StatusNotFound},
		"in a pane":         {running.MissionID, shareFolder, http.StatusConflict},
		"ended":             {ended.MissionID, shareFolder, http.StatusConflict},
		"being stopped":     {stopping.MissionID, shareFolder, http.StatusConflict},
	} {
		if code, _ := f.requeue(t, tc.id, tc.body); code != tc.want {
			t.Errorf("%s: %d, want %d", name, code, tc.want)
		}
	}

	assertWaits(t, "after them all", f.view(t, waiting.MissionID), mission.WaitsForFolder, running.MissionID)

	off := newFolderHub(t, func(o *dispatchmission.Options) { o.EnableLaunch = false })
	if code, _ := off.requeue(t, waiting.MissionID, shareFolder); code != http.StatusForbidden {
		t.Errorf("launching off: %d, want 403", code)
	}
}

// The queue decides, not the page that still shows the mission as waiting.
func TestRequeue_OfAMissionThatStarts(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	f.rt.launchStarted, f.rt.releaseLaunch = make(chan string, 1), make(chan struct{})
	f.stop(t, first.MissionID)
	<-f.rt.launchStarted

	if code, _ := f.requeue(t, second.MissionID, shareFolder); code != http.StatusConflict {
		t.Errorf("requeue of a starting mission = %d, want 409", code)
	}

	close(f.rt.releaseLaunch)
	waitForStatus(t, f.missions, second.MissionID, mission.MissionStatusRunning)
}

func TestRequeue_UnwrittenChangesNothing(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	f.bus.refuse(mission.EventMissionRequeued, 1)

	if code, _ := f.requeue(t, second.MissionID, shareFolder); code != http.StatusInternalServerError {
		t.Errorf("requeue = %d, want 500", code)
	}

	assertWaits(t, "after it", f.view(t, second.MissionID), mission.WaitsForFolder, first.MissionID)
}
