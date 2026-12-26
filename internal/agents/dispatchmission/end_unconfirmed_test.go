package dispatchmission_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
)

var (
	errRexIsGone  = errors.New("rex: the connection was lost")
	errRexRefuses = errors.New("rex: no such session")
	errCut        = &runtime.LaunchCutError{Err: errRexIsGone}
)

// says changes what Rex answers from now on.
func (f *fakeRuntime) says(change func(*fakeRuntime)) {
	f.mu.Lock()
	defer f.mu.Unlock()

	change(f)
}

func (f *fakeRuntime) inspected() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.inspectCalls
}

// release is the owner's word that the agent is gone.
func (f *folderHub) release(t *testing.T, id string) (int, api.MissionView) {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/missions/{id}/release", f.HandleRelease)

	rec := postMissionJSON(mux, "/v1/missions/"+id+"/release", "")

	var m api.MissionView
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("release %s: %d %s", id, rec.Code, rec.Body)
	}

	return rec.Code, m
}

// lost is a mission that was stopped while Rex did not answer.
func (f *folderHub) lost(t *testing.T) api.MissionView {
	t.Helper()

	m := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	f.rt.says(func(rt *fakeRuntime) { rt.stopErr = errRexIsGone })
	f.stop(t, m.MissionID)
	f.rt.says(func(rt *fakeRuntime) { rt.stopErr = nil })

	return f.view(t, m.MissionID)
}

// only is the one mission of a project.
func (f *folderHub) only(t *testing.T, project string) api.MissionView {
	t.Helper()

	all := f.List(mission.MissionFilter{Project: project})
	if len(all) != 1 {
		t.Fatalf("%d missions in %s, want one", len(all), project)
	}

	return all[0]
}

func assertEnded(t *testing.T, when string, m api.MissionView, status string, unconfirmed bool) {
	t.Helper()

	if m.Status != status || m.EndUnconfirmed != unconfirmed {
		t.Errorf("%s: %s, end unconfirmed %v, want %s, %v", when, m.Status, m.EndUnconfirmed, status, unconfirmed)
	}
}

// The owner's stop counts also when Rex does not close the pane; the folder waits.
func TestEndUnconfirmed_StopThatRexDidNotAnswer(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	other := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	f.stop(t, other.MissionID)
	assertEnded(t, "a pane that closed", f.view(t, other.MissionID), mission.MissionStatusStopped, false)

	lost := f.lost(t)
	assertEnded(t, "a pane that did not", lost, mission.MissionStatusStopped, true)

	next := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	assertWaits(t, "the next one", next, mission.WaitsForUnsureFolder, lost.MissionID)
	assertRunning(t, "one that shares the folder", f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{ShareFolder: true}))

	if _, err := f.Reopen(t.Context(), lost.MissionID, api.ReopenMissionRequest{ShareFolder: true}); !errors.Is(err, runtime.ErrEndUnconfirmed) {
		t.Errorf("reopening it = %v, want %v", err, runtime.ErrEndUnconfirmed)
	}
}

func TestEndUnconfirmed_HoldsTheFolderAgainstAReopen(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	other := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	f.stop(t, other.MissionID)

	lost := f.lost(t)

	var held *mission.FolderHeldError
	if _, err := f.Reopen(t.Context(), other.MissionID, api.ReopenMissionRequest{}); !errors.As(err, &held) || held.MissionID != lost.MissionID || !held.Unsure {
		t.Errorf("reopening another one = %v, want the unsure %s to hold the folder", err, lost.MissionID)
	}

	if _, err := f.Reopen(t.Context(), other.MissionID, api.ReopenMissionRequest{ShareFolder: true}); err != nil {
		t.Errorf("reopening it anyway = %v", err)
	}
}

// Rex is asked again only for somebody who waits, and only its word that the agent is
// gone frees the folder.
func TestEndUnconfirmed_RexIsAskedWhileSomebodyWaits(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, func(o *dispatchmission.Options) { o.AskEvery = 5 * time.Millisecond })
	lost := f.lost(t)

	time.Sleep(40 * time.Millisecond)

	if n := f.rt.inspected(); n != 0 {
		t.Fatalf("Rex was asked %d times for nobody", n)
	}

	for name, answer := range map[string]func(*fakeRuntime){
		"no answer":        func(rt *fakeRuntime) { rt.inspectErr = errRexIsGone },
		"the agent runs":   func(rt *fakeRuntime) { rt.inspectState = runtime.InspectRunning },
		"it does not know": func(rt *fakeRuntime) { rt.inspectState = runtime.InspectUnknown },
	} {
		f.rt.says(func(rt *fakeRuntime) { rt.inspectErr = nil; answer(rt) })

		if f.QueueDepth() == 0 {
			f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{IdempotencyKey: "next"})
		}

		waitForAsks(t, f.rt, 3)

		next, _ := f.missions.FindByIdempotencyKey(testProjectAgentInk, "next")
		assertWaits(t, name, f.view(t, next.MissionID), mission.WaitsForUnsureFolder, lost.MissionID)
	}

	f.rt.says(func(rt *fakeRuntime) { rt.inspectErr, rt.inspectState = nil, runtime.InspectMissing })

	next, _ := f.missions.FindByIdempotencyKey(testProjectAgentInk, "next")
	waitForStatus(t, f.missions, next.MissionID, mission.MissionStatusRunning)
	assertEnded(t, "after Rex's word", f.view(t, lost.MissionID), mission.MissionStatusStopped, false)

	asked := f.rt.inspected()

	time.Sleep(40 * time.Millisecond)

	if n := f.rt.inspected(); n != asked {
		t.Errorf("Rex was asked %d times more for nobody", n-asked)
	}
}

func waitForAsks(t *testing.T, rt *fakeRuntime, more int) {
	t.Helper()

	waitUntilAsked(t, rt, rt.inspected()+more)
}

func waitUntilAsked(t *testing.T, rt *fakeRuntime, want int) {
	t.Helper()

	for deadline := time.Now().Add(time.Minute); rt.inspected() < want; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("Rex was asked %d times, want %d", rt.inspected(), want)
		}
	}
}

// An answer about the pane that a mission had says nothing about the one that it may
// have got since.
func TestEndUnconfirmed_LateAnswerAboutAnOldPane(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, func(o *dispatchmission.Options) { o.AskEvery = 5 * time.Millisecond })
	lost := f.lost(t)
	answer := make(chan struct{})
	letGo := sync.OnceFunc(func() { close(answer) })

	t.Cleanup(letGo) // or the hub would wait for the answer when it closes

	f.rt.says(func(rt *fakeRuntime) { rt.inspectState, rt.inspectHeld = runtime.InspectMissing, answer })
	f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	waitUntilAsked(t, f.rt, 1) // from the start: that ask is held, and no other comes

	f.release(t, lost.MissionID)
	f.rt.says(func(rt *fakeRuntime) { rt.launchErr = errCut })

	if _, err := f.Reopen(t.Context(), lost.MissionID, api.ReopenMissionRequest{ShareFolder: true}); !errors.Is(err, errRexIsGone) {
		t.Fatalf("reopen = %v, want %v", err, errRexIsGone)
	}

	letGo()
	time.Sleep(40 * time.Millisecond)
	assertEnded(t, "after the late answer", f.view(t, lost.MissionID), mission.MissionStatusFailed, true)
}

func TestEndUnconfirmed_CloseEndsTheAsking(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, func(o *dispatchmission.Options) { o.AskEvery = time.Millisecond })
	f.lost(t)
	f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	waitForAsks(t, f.rt, 1)
	f.Close()

	asked := f.rt.inspected()

	time.Sleep(20 * time.Millisecond)

	if n := f.rt.inspected(); n != asked {
		t.Errorf("Rex was asked %d times after the hub closed", n-asked)
	}
}

func TestEndUnconfirmed_OwnerFreesTheFolder(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	lost := f.lost(t)
	next := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	assertWaits(t, "before", next, mission.WaitsForUnsureFolder, lost.MissionID)

	code, freed := f.release(t, lost.MissionID)
	if code != http.StatusOK || freed.MissionID != lost.MissionID {
		t.Fatalf("release = %d %+v", code, freed)
	}

	assertEnded(t, "freed", freed, mission.MissionStatusStopped, false)
	waitForStatus(t, f.missions, next.MissionID, mission.MissionStatusRunning)

	for id, want := range map[string]int{
		lost.MissionID: http.StatusConflict, // its end is confirmed by now
		next.MissionID: http.StatusConflict, // it works there
		"nobody":       http.StatusNotFound,
	} {
		if code, _ := f.release(t, id); code != want {
			t.Errorf("release of %s = %d, want %d", id, code, want)
		}
	}

	f.stop(t, next.MissionID)

	if _, err := f.Reopen(t.Context(), lost.MissionID, api.ReopenMissionRequest{}); err != nil {
		t.Errorf("reopening the freed one = %v", err)
	}
}

func TestEndUnconfirmed_ReleaseWithLaunchingOff(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, func(o *dispatchmission.Options) { o.EnableLaunch = false })
	if code, _ := f.release(t, "any"); code != http.StatusForbidden {
		t.Errorf("release with launching off = %d, want 403", code)
	}
}

// The owner is told to close the window first, so Rex shows it.
func TestEndUnconfirmed_ItsWindowCanBeShown(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	lost := f.lost(t)

	if _, err := f.Focus(t.Context(), lost.MissionID); err != nil {
		t.Errorf("focus of a mission whose agent may still run = %v", err)
	}

	if code, _ := f.release(t, lost.MissionID); code != http.StatusOK {
		t.Fatalf("release = %d", code)
	}

	if _, err := f.Focus(t.Context(), lost.MissionID); !errors.Is(err, runtime.ErrMissionNotActive) {
		t.Errorf("focus after its end = %v, want %v", err, runtime.ErrMissionNotActive)
	}

	f.rt.says(func(rt *fakeRuntime) { rt.launchErr = &runtime.LaunchCutError{Err: errRexIsGone} })

	_, _, _ = f.Launch(t.Context(), testProjectOther, api.LaunchMissionRequest{Prompt: "go"})

	cut := f.only(t, testProjectOther)
	assertEnded(t, "a launch that was cut", cut, mission.MissionStatusFailed, true)

	if _, err := f.Focus(t.Context(), cut.MissionID); !errors.Is(err, runtime.ErrMissionNotActive) {
		t.Errorf("focus of a window that nobody knows = %v, want %v", err, runtime.ErrMissionNotActive)
	}
}

// An agent may start before the hub has written down that it was reopened.
func TestEndUnconfirmed_AgentThatStartsBeforeItsReopenIsWritten(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	m := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	f.stop(t, m.MissionID)

	f.rt.launchStarted, f.rt.releaseLaunch = make(chan string, 1), make(chan struct{})
	reopened := make(chan error, 1)

	go func() {
		_, err := f.Reopen(t.Context(), m.MissionID, api.ReopenMissionRequest{})
		reopened <- err
	}()

	<-f.rt.launchStarted

	got, err := f.Register(t.Context(), api.RegisterMissionRequest{
		Agent: m.Profile, MissionID: m.MissionID, AgentSessionID: testClaudeSessionID, Cwd: f.here,
		Event: api.ActivitySessionStart, RexBlock: "block:" + m.MissionID, RexSession: testRexSession,
	})
	if err != nil || !got.Reopened {
		t.Errorf("the agent's word = %+v, %v, want the mission reopened", got, err)
	}

	close(f.rt.releaseLaunch)

	if err := <-reopened; err != nil {
		t.Errorf("reopen = %v", err)
	}

	if now := f.view(t, m.MissionID); now.Status != mission.MissionStatusRunning || now.AgentSessionID != testClaudeSessionID {
		t.Errorf("after Rex's answer = %+v, want it running with the agent's session", now)
	}
}

// A mission stopped while Rex opens its pane: Rex's late answer says whether its agent
// runs.
func TestEndUnconfirmed_StoppedDuringItsLaunch(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		answer      func(*fakeRuntime)
		unconfirmed bool
		handle      bool // Rex can be asked about the pane
	}{
		"the pane opened and closed":    {func(*fakeRuntime) {}, false, false},
		"the pane opened and stays":     {func(rt *fakeRuntime) { rt.stopErr = errRexIsGone }, true, true},
		"Rex refused to open it":        {func(rt *fakeRuntime) { rt.launchErr = errRexRefuses }, false, false},
		"nobody knows whether it opens": {func(rt *fakeRuntime) { rt.launchErr = errCut }, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFolderHub(t, nil)
			f.rt.launchStarted, f.rt.releaseLaunch = make(chan string, 2), make(chan struct{})
			tc.answer(f.rt)

			answered := make(chan struct{})

			go func() {
				defer close(answered)

				_, _, _ = f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"})
			}()

			id := <-f.rt.launchStarted
			f.stop(t, id)
			assertEnded(t, "while Rex opens the pane", f.view(t, id), mission.MissionStatusStopped, true)

			if code, _ := f.release(t, id); code != http.StatusConflict {
				t.Errorf("release before Rex has answered = %d, want 409", code)
			}

			close(f.rt.releaseLaunch)
			<-answered

			m := f.view(t, id)
			assertEnded(t, "after its answer", m, mission.MissionStatusStopped, tc.unconfirmed)

			if got := len(m.Handle) > 0; got != tc.handle {
				t.Errorf("its pane is known: %v, want %v", got, tc.handle)
			}
		})
	}
}

// The stop and Rex's answer cross: whichever is written first, the end is known.
func TestEndUnconfirmed_StopCrossesTheAnswer(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		written string // the event of the launch that the stop comes just before
		answer  func(*fakeRuntime)
	}{
		"the pane":  {mission.EventMissionRunning, func(*fakeRuntime) {}},
		"a refusal": {mission.EventMissionFailed, func(rt *fakeRuntime) { rt.launchErr = errRexRefuses }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFolderHub(t, nil)
			f.rt.launchStarted = make(chan string, 1)
			tc.answer(f.rt)

			var id string

			f.bus.before(tc.written, func() {
				id = <-f.rt.launchStarted
				f.stop(t, id)
			})

			_, _, _ = f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"})
			assertEnded(t, name, f.view(t, id), mission.MissionStatusStopped, false)
		})
	}
}

// The other way round: the pane is written down while the stop is.
func TestEndUnconfirmed_AnswerCrossesTheStop(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		stopErr     error
		unconfirmed bool
	}{"the pane closes": {nil, false}, "it stays": {errRexIsGone, true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFolderHub(t, nil)
			f.rt.launchStarted, f.rt.releaseLaunch = make(chan string, 1), make(chan struct{})
			f.rt.stopErr = tc.stopErr

			answered := make(chan struct{})

			go func() {
				defer close(answered)

				_, _, _ = f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"})
			}()

			id := <-f.rt.launchStarted

			f.bus.before(mission.EventMissionStopped, func() {
				close(f.rt.releaseLaunch)
				<-answered
			})
			f.stop(t, id)

			m := f.view(t, id)
			assertEnded(t, name, m, mission.MissionStatusStopped, tc.unconfirmed)

			if tc.unconfirmed && len(m.Handle) == 0 {
				t.Error("nobody can ask Rex about its pane")
			}
		})
	}
}

// A mission that is stopped in the queue is not started, also when its folder gets free
// just before the stop is written: the next one is.
func TestEndUnconfirmed_StoppedInTheQueue(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	holder := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	waiting := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	next := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	f.bus.before(mission.EventMissionStopped, func() {
		f.stop(t, holder.MissionID)
		waitForStatus(t, f.missions, next.MissionID, mission.MissionStatusRunning)
	})
	f.stop(t, waiting.MissionID)
	assertEnded(t, "waiting", f.view(t, waiting.MissionID), mission.MissionStatusStopped, false)
}

func TestEndUnconfirmed_LaunchThatWasCut(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		err         error
		unconfirmed bool
	}{"cut": {errCut, true}, "refused": {errRexRefuses, false}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFolderHub(t, nil)
			f.rt.launchErr = tc.err

			if _, _, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"}); !errors.Is(err, tc.err) {
				t.Fatalf("launch = %v, want %v", err, tc.err)
			}

			m := f.only(t, testProjectAgentInk)
			assertEnded(t, name, m, mission.MissionStatusFailed, tc.unconfirmed)

			if m.Reason != tc.err.Error() {
				t.Errorf("reason = %q, want %q", m.Reason, tc.err)
			}
		})
	}
}

// A launch that ends before Rex is asked for the pane has started nothing.
func TestEndUnconfirmed_CancelledBeforeRexWasAsked(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, func(o *dispatchmission.Options) { o.LaunchConcurrency = 1 })
	f.rt.launchStarted, f.rt.releaseLaunch = make(chan string, 1), make(chan struct{})

	answered := make(chan struct{})

	go func() {
		defer close(answered)

		_, _, _ = f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"})
	}()

	<-f.rt.launchStarted

	ctx, cancel := context.WithCancel(t.Context())
	f.bus.before(mission.EventMissionLaunching, cancel)

	if _, _, err := f.Launch(ctx, testProjectOther, api.LaunchMissionRequest{Prompt: "go"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("launch = %v, want it cancelled", err)
	}

	assertEnded(t, "cancelled", f.only(t, testProjectOther), mission.MissionStatusFailed, false)

	close(f.rt.releaseLaunch)
	<-answered
}

// A cut reopen may have opened a new pane; the old one says nothing about it.
func TestEndUnconfirmed_ReopenThatWasCut(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	m := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	f.stop(t, m.MissionID)

	f.rt.says(func(rt *fakeRuntime) { rt.launchErr = errRexRefuses })

	if _, err := f.Reopen(t.Context(), m.MissionID, api.ReopenMissionRequest{}); !errors.Is(err, errRexRefuses) {
		t.Fatalf("reopen = %v, want %v", err, errRexRefuses)
	}

	assertEnded(t, "refused", f.view(t, m.MissionID), mission.MissionStatusStopped, false)

	f.rt.says(func(rt *fakeRuntime) { rt.launchErr = errCut })

	if _, err := f.Reopen(t.Context(), m.MissionID, api.ReopenMissionRequest{}); !errors.Is(err, errRexIsGone) {
		t.Fatalf("reopen = %v, want %v", err, errRexIsGone)
	}

	cut := f.view(t, m.MissionID)
	assertEnded(t, "cut", cut, mission.MissionStatusFailed, true)

	if len(cut.Handle) != 0 || cut.Reason != errRexIsGone.Error() {
		t.Errorf("handle %v, reason %q, want no handle and %q", cut.Handle, cut.Reason, errRexIsGone)
	}

	assertWaits(t, "the next one", f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{}), mission.WaitsForUnsureFolder, m.MissionID)
}

// Nor is one that could not be written down lost: its pane is closed, or it holds the
// folder.
func TestEndUnconfirmed_ReopenThatWasNotWritten(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		stopErr error
		status  string
		unsure  bool
	}{
		"its pane closes": {nil, mission.MissionStatusStopped, false},
		"it stays":        {errRexIsGone, mission.MissionStatusFailed, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFolderHub(t, nil)
			m := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
			f.stop(t, m.MissionID)

			f.rt.says(func(rt *fakeRuntime) { rt.stopErr = tc.stopErr })
			f.bus.refuse(mission.EventMissionReopened, 1)

			if _, err := f.Reopen(t.Context(), m.MissionID, api.ReopenMissionRequest{}); !errors.Is(err, errDiskFull) {
				t.Fatalf("reopen = %v, want %v", err, errDiskFull)
			}

			got := f.view(t, m.MissionID)
			assertEnded(t, name, got, tc.status, tc.unsure)

			if len(got.Handle) == 0 {
				t.Error("nobody can ask Rex about its pane")
			}
		})
	}
}

// The agent of a mission that was stopped while Rex opened its pane says that it has
// started: the stop still counts, and the pane is closed.
func TestEndUnconfirmed_AgentThatStartsAfterTheStop(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, nil)
	f.rt.launchStarted, f.rt.releaseLaunch = make(chan string, 1), make(chan struct{})

	answered := make(chan struct{})

	go func() {
		defer close(answered)

		_, _, _ = f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"})
	}()

	id := <-f.rt.launchStarted
	f.stop(t, id)

	got, err := f.Register(t.Context(), api.RegisterMissionRequest{
		Agent: testProfileClaude, MissionID: id, AgentSessionID: testClaudeSessionID, Cwd: f.here,
		Event: api.ActivitySessionStart, RexBlock: "block:" + id, RexSession: testRexSession,
	})
	if err != nil || got.Reopened {
		t.Errorf("the agent's word = %+v, %v, want nothing reopened", got, err)
	}

	close(f.rt.releaseLaunch)
	<-answered

	assertEnded(t, "after Rex's answer", f.view(t, id), mission.MissionStatusStopped, false)

	if f.rt.stopCalls != 1 {
		t.Errorf("%d panes closed, want one", f.rt.stopCalls)
	}
}
