package dispatchmission_test

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	agentprofiles "github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// restart closes the hub and starts another one on the same log, as inkd does it.
func (f *folderHub) restart(t *testing.T, with func(*dispatchmission.Options)) {
	t.Helper()

	f.Close()
	f.start(t, with)
	f.Restore()
}

// asked is how often Rex was asked for a sign of life.
func (f *fakeRuntime) asked() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.lifeCalls
}

func (f *fakeRuntime) launches() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.launched)
}

func waitForLife(t *testing.T, rt *fakeRuntime, more int) {
	t.Helper()

	want := rt.asked() + more
	for deadline := time.Now().Add(time.Minute); rt.asked() < want; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("Rex was asked for life %d times, want %d", rt.asked(), want)
		}
	}
}

// A mission that waits when the hub goes down waits for the same after it is back,
// and the queue goes on in its old order, whatever project a mission is of.
func TestRestoreQueue_GoesOnInItsOrder(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	f.maxActive.Store(1)

	runs := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	first := f.launch(t, testProjectOther, api.LaunchMissionRequest{})
	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	third := f.launch(t, "", api.LaunchMissionRequest{})

	f.restart(t, nil)
	awaitView(t, f, first.MissionID, "past the wait for Rex", func(m api.MissionView) bool {
		return m.WaitsFor == nil || m.WaitsFor.Reason != mission.WaitsForRuntime
	})

	assertRunning(t, "the one that ran", f.view(t, runs.MissionID))
	assertWaits(t, "first", f.view(t, first.MissionID), mission.WaitsForSlots, "")
	assertWaits(t, "second", f.view(t, second.MissionID), mission.WaitsForFolder, runs.MissionID)
	assertWaits(t, "third", f.view(t, third.MissionID), mission.WaitsForSlots, "")

	for _, m := range []api.MissionView{runs, first, second, third} {
		waitForStatus(t, f.missions, m.MissionID, mission.MissionStatusRunning)
		f.stop(t, m.MissionID)
	}

	time.Sleep(20 * time.Millisecond)

	if got, want := f.rt.launches(), []string{first.MissionID, second.MissionID, third.MissionID}; !slices.Equal(got, want) {
		t.Errorf("launched %v, want each once: %v", got, want)
	}
}

// What the owner asked for is what starts, also after a restart.
func TestRestoreQueue_StartsWhatWasAskedFor(t *testing.T) {
	t.Parallel()

	skills, err := agentprofiles.ParseSkillsJSON([]byte(
		`{"rules":[{"id":"r1","match":{"tags":["careful"]},"items":[{"kind":"doc","path":"CLAUDE.md","label":"Rules"}]}]}`,
	), nil)
	if err != nil {
		t.Fatal(err)
	}

	withSkills := func(o *dispatchmission.Options) { o.Skills = skills }
	f := newFolderHub(t, withSkills)
	writeFile(t, f.here, "CLAUDE.md")

	asked := api.LaunchMissionRequest{
		Prompt: "count the tests", Profile: "claude", Model: "opus", Effort: "high", SpecID: "INK-7", Workflow: "spec-flow",
		Tags: []string{"careful"}, SkipPermissions: true, IdempotencyKey: "once",
	}

	at := f.launch(t, testProjectAgentInk, asked) // one that does not wait, to compare with
	want := f.rt.lastReq

	if all := strings.Join(want.Command, " "); !strings.Contains(all, "CLAUDE.md") || !strings.Contains(all, "opus") {
		t.Fatalf("the launch to compare with has no skills or model: %s", all)
	}

	asked.IdempotencyKey = "later"
	waits := f.launch(t, testProjectAgentInk, asked)

	f.restart(t, withSkills)

	again, created, err := f.Launch(t.Context(), testProjectAgentInk, asked)
	if err != nil || created || again.MissionID != waits.MissionID {
		t.Errorf("the same key = %s, created %v, %v, want the restored %s", again.MissionID, created, err, waits.MissionID)
	}

	f.stop(t, at.MissionID)
	waitForStatus(t, f.missions, waits.MissionID, mission.MissionStatusRunning)

	want.MissionID, want.IdempotencyKey = waits.MissionID, "later"
	if got := f.rt.lastReq; !reflect.DeepEqual(got, want) {
		t.Errorf("launched\n%+v, want\n%+v", got, want)
	}
}

// Rex starts with the machine too. Until it answers once, a restored mission neither
// starts nor fails, and holds up only the ones behind it.
func TestRestoreQueue_WaitsForRex(t *testing.T) {
	t.Parallel()

	quick := func(o *dispatchmission.Options) { o.AskEvery = 5 * time.Millisecond }
	f := newFolderHub(t, quick)
	runs := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	waits := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	f.Close()
	f.start(t, quick)
	f.rt.says(func(rt *fakeRuntime) { rt.lifeErr = errRexIsGone })
	f.Restore()
	f.stop(t, runs.MissionID)
	waitForLife(t, f.rt, 3)

	assertWaits(t, "Rex is silent", f.view(t, waits.MissionID), mission.WaitsForRuntime, "")

	if code, _ := f.requeue(t, waits.MissionID, shareFolder); code != http.StatusOK {
		t.Errorf("requeue = %d", code)
	}

	assertWaits(t, "Rex is silent, the folder is shared", f.view(t, waits.MissionID), mission.WaitsForRuntime, "")
	assertWaits(t, "a new one of the same folder", f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{}), mission.WaitsForFolder, waits.MissionID)
	assertRunning(t, "a new one of another folder", f.launch(t, testProjectOther, api.LaunchMissionRequest{}))

	f.rt.says(func(rt *fakeRuntime) { rt.lifeErr = nil })
	waitForStatus(t, f.missions, waits.MissionID, mission.MissionStatusRunning)

	asked := f.rt.asked()

	time.Sleep(40 * time.Millisecond)

	if n := f.rt.asked(); n != asked {
		t.Errorf("Rex was asked %d times more after its answer", n-asked)
	}
}

// Nobody asks Rex for life when nothing was restored, or when the hub is closed.
func TestRestoreQueue_AsksOnlyForSomebody(t *testing.T) {
	t.Parallel()

	quick := func(o *dispatchmission.Options) { o.AskEvery = time.Millisecond }
	f := newFolderHub(t, quick)
	runs := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	f.restart(t, quick)
	f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{}) // it waits, and is not restored
	time.Sleep(20 * time.Millisecond)

	if n := f.rt.asked(); n != 0 {
		t.Errorf("Rex was asked %d times for nobody", n)
	}

	f.Close()
	f.start(t, quick)
	f.rt.says(func(rt *fakeRuntime) { rt.lifeErr = errRexIsGone })
	f.Restore()
	waitForLife(t, f.rt, 2)
	f.Close()

	asked := f.rt.asked()

	time.Sleep(20 * time.Millisecond)

	if n := f.rt.asked(); n != asked {
		t.Errorf("Rex was asked %d times after the hub closed", n-asked)
	}

	assertRunning(t, "the one that ran", f.view(t, runs.MissionID))
}

// What a mission needs may be gone by its turn. It ends and says why, and the queue
// goes on.
func TestRestoreQueue_CannotStartAnyMore(t *testing.T) {
	t.Parallel()

	profiles, err := agentprofiles.ParseProfilesJSON([]byte(`{"profiles":[{"id":"claude","binary":"claude"},{"id":"mine","binary":"claude"}]}`))
	if err != nil {
		t.Fatal(err)
	}

	f := newFolderHub(t, func(o *dispatchmission.Options) { o.Profiles = profiles })
	f.maxActive.Store(1)

	gone := filepath.Join(f.here, "sub")
	if err := os.Mkdir(gone, 0o750); err != nil {
		t.Fatal(err)
	}

	runs := f.launch(t, testProjectOther, api.LaunchMissionRequest{})
	noProject := f.launch(t, testProjectOther, api.LaunchMissionRequest{ShareFolder: true})
	noFolder := f.launch(t, "", api.LaunchMissionRequest{Cwd: gone})
	noProfile := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Profile: "mine"})
	good := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Profile: "claude"})

	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}

	f.restart(t, func(o *dispatchmission.Options) {
		o.Projects = stubProjects{items: []api.Project{{Slug: testProjectAgentInk, Path: f.here}}}
	})
	f.bus.refuse(mission.EventMissionFailed, 1) // the first end is written at the second try
	f.stop(t, runs.MissionID)

	for id, why := range map[string]error{
		noProject.MissionID: dispatchmission.ErrProjectNotFound,
		noFolder.MissionID:  runtime.ErrInvalidCwd,
		noProfile.MissionID: runtime.ErrUnknownProfile,
	} {
		waitForStatus(t, f.missions, id, mission.MissionStatusFailed)

		if m := f.view(t, id); !strings.Contains(m.Reason, why.Error()) || m.EndUnconfirmed {
			t.Errorf("%s ended with %q, unconfirmed %v, want %q", id, m.Reason, m.EndUnconfirmed, why)
		}
	}

	waitForStatus(t, f.missions, good.MissionID, mission.MissionStatusRunning)

	if got, want := f.rt.launches(), []string{good.MissionID}; !slices.Equal(got, want) {
		t.Errorf("launched %v, want %v", got, want)
	}
}

// With launching off a waiting mission stays as it is: it can be stopped, and starts
// when launching is on again.
func TestRestoreQueue_LaunchingOff(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	runs := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	stopped := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	waits := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	f.restart(t, func(o *dispatchmission.Options) { o.EnableLaunch, o.QueueEnabled, o.Runtime = false, false, nil })

	assertWaits(t, "launching is off", f.view(t, waits.MissionID), mission.WaitsForLaunching, "")
	f.stop(t, stopped.MissionID)

	if m := f.view(t, stopped.MissionID); m.Status != mission.MissionStatusStopped {
		t.Errorf("stopped: %s", m.Status)
	}

	if _, err := f.Stop(t.Context(), runs.MissionID); !errors.Is(err, runtime.ErrLaunchDisabled) {
		t.Errorf("stop of one that runs = %v, want %v", err, runtime.ErrLaunchDisabled)
	}

	if code, _ := f.requeue(t, waits.MissionID, shareFolder); code != http.StatusForbidden {
		t.Errorf("requeue with launching off = %d, want 403", code)
	}

	f.restart(t, nil)
	f.stop(t, runs.MissionID)
	waitForStatus(t, f.missions, waits.MissionID, mission.MissionStatusRunning)

	if got, want := f.rt.launches(), []string{waits.MissionID}; !slices.Equal(got, want) {
		t.Errorf("launched %v, want %v", got, want)
	}
}

// Left alone: a mission that an older hub queued without saying all that its launch
// needs, and one of another machine.
func TestRestoreQueue_OnlyWhatIsWholeAndHere(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)

	for id, data := range map[string]string{
		"old":   `{"project":"agentink","cwd":"` + f.here + `","profile":"claude","prompt":"go"}`,
		"there": `{"project":"agentink","cwd":"` + f.here + `","profile":"claude","prompt":"go","host":"mini","restorable":true}`,
	} {
		now := time.Now().UTC()
		if err := f.bus.Publish(t.Context(), eventlog.Envelope{
			ID: eventlog.NewID(now), Type: mission.EventMissionQueued, At: now, Project: testProjectAgentInk,
			Subject: "mission/" + id, Rev: 1, Data: []byte(data),
		}); err != nil {
			t.Fatal(err)
		}
	}

	f.restart(t, nil)
	time.Sleep(20 * time.Millisecond)

	if n := f.QueueDepth(); n != 0 || len(f.rt.launches()) != 0 {
		t.Errorf("%d in the queue, launched %v, want nothing", n, f.rt.launches())
	}
}
