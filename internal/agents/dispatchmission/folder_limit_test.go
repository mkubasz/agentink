package dispatchmission_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const testProjectOther = "other"

var errDiskFull = errors.New("no space left on device")

// refusingBus writes no event of the type it refuses.
type refusingBus struct {
	*bus.Bus

	mu      sync.Mutex
	refused string
	left    int
	first   map[string]func() // what happens just before the first event of a type
	then    map[string]func() // and just after it
}

func (b *refusingBus) before(eventType string, do func()) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.first[eventType] = do
}

func (b *refusingBus) after(eventType string, do func()) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.then[eventType] = do
}

func (b *refusingBus) refuse(eventType string, times int) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.refused, b.left = eventType, times
}

func (b *refusingBus) Publish(ctx context.Context, e eventlog.Envelope) error {
	b.once(b.first, e.Type)

	if b.refuses(e.Type) {
		return errDiskFull
	}

	err := b.Bus.Publish(ctx, e)
	b.once(b.then, e.Type)

	return err
}

func (b *refusingBus) refuses(eventType string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	if eventType != b.refused || b.left == 0 {
		return false
	}

	b.left--

	return true
}

func (b *refusingBus) once(what map[string]func(), eventType string) {
	b.mu.Lock()
	do := what[eventType]
	delete(what, eventType)
	b.mu.Unlock()

	if do != nil {
		do()
	}
}

// folderHub is a hub with two registered projects.
type folderHub struct {
	*dispatchmission.Handler

	store     *eventlog.Store
	missions  *mission.Missions
	bus       *refusingBus
	rt        *fakeRuntime
	maxActive *atomic.Int32
	here      string // the folder of testProjectAgentInk
	there     string // and of testProjectOther
	dataDir   string
}

func newFolderHub(t *testing.T, with func(*dispatchmission.Options)) *folderHub {
	t.Helper()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	f := &folderHub{store: store, maxActive: &atomic.Int32{}, here: t.TempDir(), there: t.TempDir(), dataDir: t.TempDir()}
	f.maxActive.Store(10)
	f.start(t, with)

	return f
}

// start runs a hub on what the store holds.
func (f *folderHub) start(t *testing.T, with func(*dispatchmission.Options)) {
	t.Helper()

	f.missions, f.rt = mission.NewMissions(), &fakeRuntime{}
	f.bus = &refusingBus{
		Bus:   bus.New(f.store, slog.New(slog.DiscardHandler)),
		first: map[string]func(){}, then: map[string]func(){},
	}

	if err := f.store.ReplayAll(f.missions.Apply); err != nil {
		t.Fatal(err)
	}

	missions, maxActive := f.missions, f.maxActive
	f.bus.Subscribe("agents.missions", func(_ context.Context, e eventlog.Envelope) error { return missions.Apply(e) })

	opts := dispatchmission.Options{
		Bus: f.bus,
		Projects: stubProjects{items: []api.Project{
			{Slug: testProjectAgentInk, Path: f.here}, {Slug: testProjectOther, Path: f.there},
		}},
		Missions: f.missions, Runtime: f.rt, EnableLaunch: true, QueueEnabled: true,
		MaxActiveFn: func() int { return int(maxActive.Load()) },
		DataDir:     f.dataDir,
	}
	if with != nil {
		with(&opts)
	}

	f.Handler = dispatchmission.New(opts)
	f.bus.React("agents.dispatchmission", f.HandleEvent, dispatchmission.WakeEvents()...)
	t.Cleanup(f.Close)
}

func (f *folderHub) launch(t *testing.T, project string, req api.LaunchMissionRequest) api.MissionView {
	t.Helper()

	if req.Prompt == "" {
		req.Prompt = "go"
	}

	m, created, err := f.Launch(t.Context(), project, req)
	if err != nil || !created {
		t.Fatalf("launch in %q = %+v, %v, %v", project, m, created, err)
	}

	return m
}

func (f *folderHub) stop(t *testing.T, id string) {
	t.Helper()

	if _, err := f.Stop(t.Context(), id); err != nil {
		t.Fatalf("stop %s: %v", id, err)
	}
}

// view is the mission as a page reads it.
func (f *folderHub) view(t *testing.T, id string) api.MissionView {
	t.Helper()

	for _, m := range f.List(mission.MissionFilter{Limit: mission.MaxMissionsLimit}) {
		if m.MissionID == id {
			return m
		}
	}

	t.Fatalf("mission %s is not listed", id)

	return api.MissionView{}
}

func assertRunning(t *testing.T, when string, m api.MissionView) {
	t.Helper()

	if m.Status != mission.MissionStatusRunning || m.WaitsFor != nil {
		t.Errorf("%s: %s, waits for %+v, want it running", when, m.Status, m.WaitsFor)
	}
}

func assertWaits(t *testing.T, when string, m api.MissionView, reason, holder string) {
	t.Helper()

	if m.Status != mission.MissionStatusQueued || m.WaitsFor == nil || m.WaitsFor.Reason != reason || m.WaitsFor.MissionID != holder {
		t.Errorf("%s: %s, waits for %+v, want it queued for %s %s", when, m.Status, m.WaitsFor, reason, holder)
	}
}

// Two agents never write in one folder unless the owner says so; a mission for
// another folder does not wait for them.
func TestFolderLimit_TheNextOneWaitsAndAnotherFolderOvertakes(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)

	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	assertRunning(t, "first", first)

	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	assertWaits(t, "second, as launched", second, mission.WaitsForFolder, first.MissionID)
	assertWaits(t, "second, as listed", f.view(t, second.MissionID), mission.WaitsForFolder, first.MissionID)

	assertRunning(t, "another folder", f.launch(t, testProjectOther, api.LaunchMissionRequest{}))

	f.stop(t, first.MissionID)
	waitForStatus(t, f.missions, second.MissionID, mission.MissionStatusRunning)
	assertRunning(t, "second, after the first", f.view(t, second.MissionID))
}

// A project is one folder: a subfolder of it and a link to it are the same place.
func TestFolderLimit_ASubfolderAndALinkAreTheSameProject(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)

	sub := filepath.Join(f.here, "web", "assets")
	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(sub, link); err != nil {
		t.Fatal(err)
	}

	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Cwd: sub})

	assertWaits(t, "the project's root", f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{}), mission.WaitsForFolder, first.MissionID)
	assertWaits(t, "a link, without the project's name", f.launch(t, "", api.LaunchMissionRequest{Cwd: link}), mission.WaitsForFolder, first.MissionID)
	assertRunning(t, "a folder of no project", f.launch(t, "", api.LaunchMissionRequest{Cwd: filepath.Dir(link)}))
}

// A project inside another one has its own folder.
func TestFolderLimit_AProjectInsideAProjectIsItsOwn(t *testing.T) {
	t.Parallel()

	var inner string

	f := newFolderHub(t, func(o *dispatchmission.Options) {
		projects := o.Projects.(stubProjects).items //nolint:errcheck,forcetypeassert // the hub above sets it
		inner = filepath.Join(projects[0].Path, "vendor", "inner")

		if err := os.MkdirAll(inner, 0o750); err != nil {
			t.Fatal(err)
		}

		o.Projects = stubProjects{items: append(projects, api.Project{Slug: "inner", Path: inner})}
	})

	assertRunning(t, "outer", f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{}))

	in := f.launch(t, "inner", api.LaunchMissionRequest{})
	assertRunning(t, "inner", in)
	assertWaits(t, "inner again", f.launch(t, "", api.LaunchMissionRequest{Cwd: inner}), mission.WaitsForFolder, in.MissionID)
}

// Whoever asked first gets the folder, also when it waits only for a slot.
func TestFolderLimit_ALaunchWaitsBehindAnOlderOne(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	f.maxActive.Store(1)

	busy := f.launch(t, testProjectOther, api.LaunchMissionRequest{})
	older := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	younger := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	assertWaits(t, "older", f.view(t, older.MissionID), mission.WaitsForSlots, "")
	assertWaits(t, "younger", younger, mission.WaitsForFolder, older.MissionID)

	f.maxActive.Store(10)
	f.NotifyCapacityChanged()
	waitForStatus(t, f.missions, older.MissionID, mission.MissionStatusRunning)
	assertWaits(t, "younger, with room for all", f.view(t, younger.MissionID), mission.WaitsForFolder, older.MissionID)
	assertRunning(t, "the other folder", f.view(t, busy.MissionID))
}

func TestFolderLimit_TheOwnerCanShareTheFolder(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	assertRunning(t, "shared", f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{ShareFolder: true}))
	assertWaits(t, "the next one", f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{}), mission.WaitsForFolder, first.MissionID)
}

// A mission stopped while Rex opens its pane may still get one: its folder is not
// free before Rex has answered.
func TestFolderLimit_HeldUntilRexHasAnswered(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	f.rt.launchStarted, f.rt.releaseLaunch = make(chan string, 2), make(chan struct{})

	launched := make(chan error, 1)

	go func() {
		_, _, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "one"})
		launched <- err
	}()

	first := <-f.rt.launchStarted
	f.stop(t, first)

	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	assertWaits(t, "while Rex opens the first one's pane", second, mission.WaitsForFolder, first)

	close(f.rt.releaseLaunch)

	if err := <-launched; err != nil {
		t.Fatal(err)
	}

	waitForStatus(t, f.missions, second.MissionID, mission.MissionStatusRunning)
}

// The same of a mission that the queue started. Nor is it started once more: it could
// end with two panes.
func TestFolderLimit_HeldUntilRexHasAnsweredTheQueue(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	f.rt.launchStarted, f.rt.releaseLaunch = make(chan string, 2), make(chan struct{})
	f.stop(t, first.MissionID)
	<-f.rt.launchStarted
	f.stop(t, second.MissionID)

	third := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	assertWaits(t, "while Rex opens the second one's pane", third, mission.WaitsForFolder, second.MissionID)

	if _, err := f.Reopen(t.Context(), second.MissionID, api.ReopenMissionRequest{ShareFolder: true}); !errors.Is(err, runtime.ErrEndUnconfirmed) {
		t.Errorf("reopen meanwhile = %v, want %v", err, runtime.ErrEndUnconfirmed)
	}

	close(f.rt.releaseLaunch)
	waitForStatus(t, f.missions, third.MissionID, mission.MissionStatusRunning)
}

// Reopening is a start too: it answers who works in the folder.
func TestFolderLimit_ReopenOfATakenFolder(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	ended := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	f.stop(t, ended.MissionID)

	holder := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	calls := f.rt.launchCalls

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/missions/{id}/reopen", f.HandleReopen)

	rec := postMissionJSON(mux, "/v1/missions/"+ended.MissionID+"/reopen", `{}`)

	var refusal api.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &refusal); err != nil {
		t.Fatal(err)
	}

	if rec.Code != http.StatusConflict || refusal.MissionID != holder.MissionID || f.rt.launchCalls != calls {
		t.Fatalf("reopen = %d %+v after %d launches, want 409 that names %s", rec.Code, refusal, f.rt.launchCalls-calls, holder.MissionID)
	}

	if rec := postMissionJSON(mux, "/v1/missions/"+ended.MissionID+"/reopen", `{"share_folder":true}`); rec.Code != http.StatusOK {
		t.Fatalf("reopen anyway = %d %s", rec.Code, rec.Body)
	}

	f.stop(t, holder.MissionID)
	assertWaits(t, "after the reopened one", f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{}), mission.WaitsForFolder, ended.MissionID)
}

// The folder is taken before Rex is asked, and is free again when Rex refuses.
func TestFolderLimit_ReopenTakesTheFolderFirst(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	ended := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	f.stop(t, ended.MissionID)

	f.rt.launchStarted, f.rt.releaseLaunch = make(chan string, 2), make(chan struct{})
	f.rt.launchErr = runtime.ErrRuntimeUnavailable

	reopened := make(chan error, 1)

	go func() {
		_, err := f.Reopen(t.Context(), ended.MissionID, api.ReopenMissionRequest{})
		reopened <- err
	}()

	<-f.rt.launchStarted

	next := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	assertWaits(t, "while Rex opens the reopened one's pane", next, mission.WaitsForFolder, ended.MissionID)

	f.rt.mu.Lock()
	f.rt.launchErr = nil
	f.rt.mu.Unlock()
	close(f.rt.releaseLaunch)

	if err := <-reopened; !errors.Is(err, runtime.ErrRuntimeUnavailable) {
		t.Fatalf("reopen = %v, want %v", err, runtime.ErrRuntimeUnavailable)
	}

	waitForStatus(t, f.missions, next.MissionID, mission.MissionStatusRunning)
}

// Nobody tells the hub when a session in a plain terminal is over, so it holds nothing.
func TestFolderLimit_ATerminalSessionHoldsNothing(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)

	if _, err := f.Register(t.Context(), api.RegisterMissionRequest{
		Agent: testProfileClaude, AgentSessionID: testClaudeSessionID, Cwd: f.here, Event: api.ActivitySessionStart,
	}); err != nil {
		t.Fatal(err)
	}

	mine := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	assertRunning(t, "beside a session opened by hand", mine)
	f.stop(t, mine.MissionID)

	if _, err := f.Register(t.Context(), api.RegisterMissionRequest{
		Agent: mine.Profile, MissionID: mine.MissionID, Cwd: f.here, Event: api.ActivitySessionStart,
	}); err != nil {
		t.Fatal(err)
	}

	assertRunning(t, "beside a mission resumed in a plain terminal", f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{}))
}

// The one that waits is not left behind when the ended mission it waits for goes on
// outside Rex, where it holds nothing.
func TestFolderLimit_ResumedOutsideRex(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	lost := f.lost(t)
	next := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	time.Sleep(50 * time.Millisecond) // the queue has nothing to do until it is told

	assertWaits(t, "before", f.view(t, next.MissionID), mission.WaitsForUnsureFolder, lost.MissionID)

	if _, err := f.Register(t.Context(), api.RegisterMissionRequest{
		Agent: lost.Profile, MissionID: lost.MissionID, Cwd: f.here, Event: api.ActivitySessionStart,
	}); err != nil {
		t.Fatal(err)
	}

	waitForStatus(t, f.missions, next.MissionID, mission.MissionStatusRunning)
}

// A stop that could not be written down changes nothing: the mission goes on waiting
// in its place, and its turn comes.
func TestFolderLimit_AnUnwrittenStopKeepsItsPlace(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	third := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	f.bus.refuse(mission.EventMissionStopped, 1)

	if _, err := f.Stop(t.Context(), second.MissionID); !errors.Is(err, errDiskFull) {
		t.Fatalf("stop = %v, want %v", err, errDiskFull)
	}

	assertWaits(t, "the one that was not stopped", f.view(t, second.MissionID), mission.WaitsForFolder, first.MissionID)
	f.stop(t, first.MissionID)
	waitForStatus(t, f.missions, second.MissionID, mission.MissionStatusRunning)
	assertWaits(t, "the one behind it", f.view(t, third.MissionID), mission.WaitsForFolder, second.MissionID)
}

// The same when its turn comes while the stop is being written.
func TestFolderLimit_AnUnwrittenStopMissesNoTurn(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	f.bus.before(mission.EventMissionStopped, func() {
		f.stop(t, first.MissionID)
		time.Sleep(50 * time.Millisecond) // the queue has looked, and passed it by
		f.bus.refuse(mission.EventMissionStopped, 1)
	})

	if _, err := f.Stop(t.Context(), second.MissionID); !errors.Is(err, errDiskFull) {
		t.Fatalf("stop = %v, want %v", err, errDiskFull)
	}

	waitForStatus(t, f.missions, second.MissionID, mission.MissionStatusRunning)
}

// An agent whose start could not be written down has a pane that nobody could close:
// it is closed at once.
func TestFolderLimit_AnUnwrittenStart(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		stopErr error
		unsure  bool
	}{"its pane closes": {nil, false}, "it stays": {errRexIsGone, true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFolderHub(t, nil)
			f.rt.stopErr = tc.stopErr
			f.bus.refuse(mission.EventMissionRunning, 1)

			_, _, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"})
			if !errors.Is(err, errDiskFull) || !errors.Is(err, tc.stopErr) && tc.stopErr != nil {
				t.Fatalf("launch = %v, want %v and %v", err, errDiskFull, tc.stopErr)
			}

			m := f.only(t, testProjectAgentInk)
			assertEnded(t, name, m, mission.MissionStatusFailed, tc.unsure)

			if (len(m.Handle) > 0) != tc.unsure {
				t.Errorf("handle = %v, want one that Rex can be asked about when the pane stays", m.Handle)
			}

			if want := "block:" + m.MissionID; f.rt.lastStopData[testKeyRexBlock] != want {
				t.Errorf("closed %v, want %s", f.rt.lastStopData, want)
			}
		})
	}
}

// Its failure could not be written either, and its pane stays: the agent runs, and the
// owner can stop it.
func TestFolderLimit_AnUnwrittenStartAndFailure(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	f.rt.stopErr = errRexIsGone
	f.bus.refuse(mission.EventMissionRunning, 1)
	f.bus.before(mission.EventMissionFailed, func() { f.bus.refuse(mission.EventMissionFailed, 1) })

	if _, _, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"}); !errors.Is(err, errDiskFull) {
		t.Fatalf("launch = %v, want %v", err, errDiskFull)
	}

	m := f.only(t, testProjectAgentInk)
	assertRunning(t, "its pane stays", m)

	if len(m.Handle) == 0 {
		t.Error("nobody knows its pane")
	}
}

// The owner stopped it while Rex opened that pane: once the pane is closed, the folder
// is free.
func TestFolderLimit_AnUnwrittenStartOfAStoppedMission(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)

	f.bus.before(mission.EventMissionRunning, func() {
		f.stop(t, f.only(t, testProjectAgentInk).MissionID)
		f.bus.refuse(mission.EventMissionRunning, 1)
	})

	if _, _, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"}); !errors.Is(err, errDiskFull) {
		t.Fatalf("launch = %v, want %v", err, errDiskFull)
	}

	assertEnded(t, "its pane is closed", f.only(t, testProjectAgentInk), mission.MissionStatusStopped, false)
}

// It was stopped just before its start was written, and its pane stays: that start names
// the pane already, so it is not written again.
func TestFolderLimit_APaneThatIsKnownIsWrittenOnce(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	f.rt.stopErr = errRexIsGone
	f.bus.before(mission.EventMissionRunning, func() { _, _ = f.Stop(t.Context(), f.only(t, testProjectAgentInk).MissionID) })

	if _, _, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"}); err != nil {
		t.Fatal(err)
	}

	assertEnded(t, "its pane stays", f.only(t, testProjectAgentInk), mission.MissionStatusStopped, true)

	starts := 0

	if err := f.store.ReplayAll(func(e eventlog.Envelope) error {
		if e.Type == mission.EventMissionRunning {
			starts++
		}

		return nil
	}); err != nil || starts != 1 {
		t.Errorf("starts written = %d, %v, want 1", starts, err)
	}
}

// A stopped mission is off the queue at once: nobody waits behind it.
func TestFolderLimit_AStoppedMissionLeavesTheQueue(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	f.stop(t, f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{}).MissionID)

	if n := f.QueueDepth(); n != 0 {
		t.Errorf("in the queue = %d, want none", n)
	}

	assertWaits(t, "the next one", f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{}), mission.WaitsForFolder, first.MissionID)
}

// A directory is one place until a project is registered inside it.
func TestFolderLimit_AProjectRegisteredMeanwhile(t *testing.T) {
	t.Parallel()

	projects := &growingProjects{}
	f := newFolderHub(t, func(o *dispatchmission.Options) {
		projects.stubProjects = o.Projects.(stubProjects) //nolint:errcheck,forcetypeassert // the hub above sets it
		o.Projects = projects
	})

	inner := filepath.Join(f.here, "inner")
	if err := os.Mkdir(inner, 0o750); err != nil {
		t.Fatal(err)
	}

	outer := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	in := f.launch(t, "", api.LaunchMissionRequest{Cwd: inner})
	assertWaits(t, "a subfolder", in, mission.WaitsForFolder, outer.MissionID)

	projects.add(api.Project{Slug: "inner", Path: inner})
	f.NotifyCapacityChanged()
	waitForStatus(t, f.missions, in.MissionID, mission.MissionStatusRunning)
}

// A link is followed each time: it may lead elsewhere by now.
func TestFolderLimit_ALinkThatWasMoved(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(f.here, link); err != nil {
		t.Fatal(err)
	}

	f.stop(t, f.launch(t, "", api.LaunchMissionRequest{Cwd: link}).MissionID)

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(f.there, link); err != nil {
		t.Fatal(err)
	}

	holder := f.launch(t, testProjectOther, api.LaunchMissionRequest{})
	assertWaits(t, "through the link", f.launch(t, "", api.LaunchMissionRequest{Cwd: link}), mission.WaitsForFolder, holder.MissionID)
}

// growingProjects takes new projects while the hub runs.
type growingProjects struct {
	mu sync.Mutex
	stubProjects
}

func (p *growingProjects) add(project api.Project) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.items = append(p.items, project)
}

func (p *growingProjects) List() []api.Project {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.stubProjects.List()
}

// Missions without a project all work in the hub's own folder.
func TestFolderLimit_TheHubsOwnFolderHasNone(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)

	assertRunning(t, "first", f.launch(t, "", api.LaunchMissionRequest{}))

	second := f.launch(t, "", api.LaunchMissionRequest{})
	assertRunning(t, "second", second)
	f.stop(t, second.MissionID)
	f.assertHolder(t, "of the hub's own folder", second.MissionID, "", false)
}

func (f *folderHub) assertHolder(t *testing.T, when, missionID, want string, unsure bool) {
	t.Helper()

	holder, held := f.FolderHolder(missionID)
	if held != (want != "") || holder != (mission.Holder{MissionID: want, Unsure: unsure}) {
		t.Errorf("holder %s = %+v, %v, want %q", when, holder, held, want)
	}
}

// Who keeps an ended mission from being reopened is worked out as it is now.
func TestFolderLimit_HolderOfAnEndedMission(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	ended := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	f.stop(t, ended.MissionID)
	f.assertHolder(t, "of a free folder", ended.MissionID, "", false)
	f.assertHolder(t, "for a mission that nobody knows", "nobody", "", false)

	next := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	f.assertHolder(t, "while another one works", ended.MissionID, next.MissionID, false)
	f.assertHolder(t, "for the one that works", next.MissionID, "", false)
	f.stop(t, next.MissionID)

	lost := f.lost(t)
	f.assertHolder(t, "while an agent may still run", ended.MissionID, lost.MissionID, true)
}

// A mission that Rex has just refused may be reopened only when its launch is over: the
// end of that launch frees the folder.
func TestFolderLimit_ReopenBeforeTheLaunchIsOver(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	f.rt.launchErr = errRexRefuses

	var err error

	f.bus.after(mission.EventMissionFailed, func() {
		_, err = f.Reopen(t.Context(), f.only(t, testProjectAgentInk).MissionID, api.ReopenMissionRequest{ShareFolder: true})
	})

	_, _, _ = f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"})

	if !errors.Is(err, runtime.ErrMissionAlreadyActive) {
		t.Errorf("reopen = %v, want %v", err, runtime.ErrMissionAlreadyActive)
	}
}

// A hub that stops does not wait for Rex to open a pane, and starts nothing more.
func TestFolderLimit_CloseWhileRexOpensAPane(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	third := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	f.rt.launchStarted, f.rt.releaseLaunch = make(chan string, 1), make(chan struct{})
	f.stop(t, first.MissionID)
	<-f.rt.launchStarted

	closed := make(chan struct{})

	go func() {
		defer close(closed)

		f.Close()
	}()

	select {
	case <-closed:
	case <-time.After(time.Minute):
		close(f.rt.releaseLaunch)
		t.Fatal("the hub waits for Rex")
	}

	assertEnded(t, "the launch that was cut", f.view(t, second.MissionID), mission.MissionStatusFailed, true)

	if code, _ := f.requeue(t, third.MissionID, shareFolder); code != http.StatusConflict {
		t.Errorf("requeue in a hub that has stopped = %d, want 409", code)
	}
}

// A launch that could not be written down is not lost: it is tried again.
func TestFolderLimit_AnUnwrittenLaunchKeepsItsPlace(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	f.bus.refuse(mission.EventMissionLaunching, 2)

	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	waitForStatus(t, f.missions, first.MissionID, mission.MissionStatusRunning)

	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	third := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	f.bus.refuse(mission.EventMissionLaunching, 1)
	f.stop(t, first.MissionID)
	waitForStatus(t, f.missions, second.MissionID, mission.MissionStatusRunning)
	assertWaits(t, "the one behind it", f.view(t, third.MissionID), mission.WaitsForFolder, second.MissionID)
}

// Git is read for one mission while the queue moves on: what it said is not written
// down for another one.
func TestFolderLimit_AnotherOneIsNextByNow(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	f.maxActive.Store(1)

	f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	next := f.launch(t, testProjectOther, api.LaunchMissionRequest{})
	later := f.launch(t, testProjectOther, api.LaunchMissionRequest{})
	f.maxActive.Store(3) // nothing tells the queue

	if ok, again, err := f.TakeLaunchable(t.Context(), later.MissionID); ok || !again || err != nil {
		t.Errorf("take = %v, again %v, %v, want another look", ok, again, err)
	}

	if got := f.view(t, next.MissionID); got.Status != mission.MissionStatusQueued {
		t.Errorf("the next one is %s, want it still queued", got.Status)
	}
}

func TestFolderLimit_WithoutAQueueItIsRefused(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, func(o *dispatchmission.Options) { o.QueueEnabled = false })
	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	_, _, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "two"})

	var held *mission.FolderHeldError
	if !errors.As(err, &held) || held.MissionID != first.MissionID {
		t.Errorf("second launch = %v, want the folder held by %s", err, first.MissionID)
	}
}

// Many launches at once into one folder run one after another.
func TestFolderLimit_ManyAtOnceRunOneByOne(t *testing.T) {
	t.Parallel()

	const count = 12

	f := newFolderHub(t, nil)

	var wg sync.WaitGroup

	for range count {
		wg.Go(func() {
			if _, _, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"}); err != nil {
				t.Error(err)
			}
		})
	}

	wg.Wait()

	for ended := range count {
		deadline := time.Now().Add(time.Minute)
		for f.missions.RunningCount() == 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}

		live := f.missions.InFolders()
		if len(live) != 1 {
			t.Fatalf("%d missions work in the folder after %d ended, want 1", len(live), ended)
		}

		f.stop(t, live[0].MissionID)
	}

	if f.rt.launchCalls != count {
		t.Errorf("%d agents started, want %d", f.rt.launchCalls, count)
	}
}
