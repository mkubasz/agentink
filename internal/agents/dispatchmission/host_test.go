package dispatchmission_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	testHost   = "vps-1"
	profileAgy = "agy"

	noteCloning  = "cloning"
	noteStopping = "stop is waiting for vps-1"
)

// fakeHosts is a machine whose commands end when the test says so.
type fakeHosts struct {
	mu       sync.Mutex
	reach    runtime.HostReach
	granted  []string
	grantErr error
	stopErr  error
	sent     []runtime.HostCommand
	onGrant  func()
	onSend   func(runtime.HostCommand) // before Enqueue returns
	ended    chan runtime.HostOutcome
}

func (f *fakeHosts) Enqueue(ctx context.Context, _ string, cmd runtime.HostCommand) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	if cmd.Stop && f.stopErr != nil {
		return "", f.stopErr
	}

	f.mu.Lock()
	f.sent = append(f.sent, cmd)
	n, onSend := len(f.sent), f.onSend
	f.mu.Unlock()

	if onSend != nil {
		onSend(cmd)
	}

	return strconv.Itoa(n), nil
}

func (f *fakeHosts) Wait(ctx context.Context, _, _ string) (runtime.HostOutcome, error) {
	select {
	case out := <-f.ended:
		return out, nil
	case <-ctx.Done():
		return runtime.HostOutcome{}, runtime.ErrHostPending
	}
}

func (f *fakeHosts) Reach(host string) runtime.HostReach {
	f.mu.Lock()
	defer f.mu.Unlock()

	if host != testHost {
		return runtime.HostReach{}
	}

	return f.reach
}

func (f *fakeHosts) setReach(state string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.reach.State = state
}

func (f *fakeHosts) grant(_ context.Context, host, project string) error {
	if f.onGrant != nil {
		f.onGrant()
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.granted = append(f.granted, host+"/"+project)

	return f.grantErr
}

func (f *fakeHosts) commands() []runtime.HostCommand {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]runtime.HostCommand{}, f.sent...)
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // G204: the test's own arguments
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func setupHost(t *testing.T) (*dispatchmission.Handler, *fakeRuntime, *fakeHosts, string) {
	t.Helper()

	hosts := &fakeHosts{reach: runtime.HostReach{State: api.HostConnected, Limit: 2}, ended: make(chan runtime.HostOutcome, 1)}
	h, rt, repo := setupDispatchWith(t, true, 1, func(o *dispatchmission.Options) {
		o.Hosts = &dispatchmission.Hosts{Commander: hosts, Grant: hosts.grant, Wait: 50 * time.Millisecond}
		o.Modules = func(context.Context, string) profiles.ModuleContext {
			return profiles.ModuleContext{Full: "map with `agentink-cli module ls`", Brief: "map with `agentink-cli module ls`", Remote: "map of modules"}
		}
	})

	git(t, repo, "init", "-q")
	git(t, repo, "remote", "add", "origin", "git@github.com:owner/shop.git")
	git(t, repo, "config", "user.name", "Ola")
	git(t, repo, "config", "user.email", "ola@example.com")

	return h, rt, hosts, repo
}

func hostLaunchReq(spec string) api.LaunchMissionRequest {
	return api.LaunchMissionRequest{Project: testProjectAgentInk, SpecID: spec, Profile: "claude", Prompt: "do it", Host: testHost}
}

func report(t *testing.T, h *dispatchmission.Handler, id string, r api.HostMissionItem) {
	t.Helper()

	if err := h.ApplyHostReport(t.Context(), testHost, id, time.Now(), r); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, h *dispatchmission.Handler, id string) api.MissionView {
	t.Helper()

	for _, v := range h.List(mission.MissionFilter{}) {
		if v.MissionID == id {
			return v
		}
	}

	t.Fatalf("no mission %s", id)

	return api.MissionView{}
}

// A clone longer than the wait is no failure: the dialog gets a launching mission
// and the Mac can start its own meanwhile.
func TestHostMission_SlowCloneStaysLaunching(t *testing.T) {
	t.Parallel()

	h, rt, hosts, repo := setupHost(t)

	v, created, err := h.Launch(t.Context(), "", hostLaunchReq("INK-1"))
	if err != nil || !created || v.Status != mission.MissionStatusLaunching || v.HostNote != "waiting for vps-1" || v.Host != testHost {
		t.Fatalf("launch = %+v, %v, %v", v, created, err)
	}

	report(t, h, v.MissionID, api.HostMissionItem{Status: "launching", Note: noteCloning})

	if v = get(t, h, v.MissionID); v.HostNote != noteCloning {
		t.Fatalf("note = %q", v.HostNote)
	}

	mac := hostLaunchReq("INK-2")
	mac.Host, mac.Profile = "", profileAgy

	if _, created, err := h.Launch(t.Context(), "", mac); err != nil || !created || rt.launchCalls != 1 {
		t.Fatalf("the Mac's own mission: created %v, %v", created, err)
	}

	wantPlainLaunch(t, hosts.commands(), v.MissionID, repo)
}

// wantPlainLaunch wants one launch command with the project's address and author, and
// nothing of this machine's folders.
func wantPlainLaunch(t *testing.T, sent []runtime.HostCommand, id, repo string) {
	t.Helper()

	if len(sent) != 1 || sent[0].MissionID != id || sent[0].Launch == nil {
		t.Fatalf("sent = %+v", sent)
	}

	l := sent[0].Launch
	if l.OriginURL != "https://github.com/owner/shop.git" || l.AuthorName != "Ola" || l.AuthorEmail != "ola@example.com" || l.ModulesBlock != "map of modules" {
		t.Fatalf("launch = %+v", l)
	}

	if strings.Contains(fmt.Sprintf("%+v", *l), repo) {
		t.Fatalf("a folder of this machine goes out: %+v", *l)
	}
}

func TestHostMission_LaunchGrantsProject(t *testing.T) {
	t.Parallel()

	h, _, hosts, _ := setupHost(t)
	hosts.onSend = func(runtime.HostCommand) {
		hosts.mu.Lock()
		defer hosts.mu.Unlock()

		if len(hosts.granted) != 1 || hosts.granted[0] != testHost+"/"+testProjectAgentInk {
			t.Errorf("granted before the launch went out: %v", hosts.granted)
		}
	}

	if _, _, err := h.Launch(t.Context(), "", hostLaunchReq("")); err != nil {
		t.Fatal(err)
	}

	hosts.grantErr = errors.New("disk full")

	if _, _, err := h.Launch(t.Context(), "", hostLaunchReq("")); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("err = %v", err)
	}

	if n := len(hosts.commands()); n != 1 {
		t.Fatalf("a launch went out for a project the machine may not see: %d", n)
	}

	for _, v := range h.List(mission.MissionFilter{}) {
		if v.Status == mission.MissionStatusFailed && strings.Contains(v.Reason, "disk full") {
			return
		}
	}

	t.Fatal("the mission that was not sent is not failed")
}

func TestHostMission_OfflineLaunchStartsNothing(t *testing.T) {
	t.Parallel()

	h, _, hosts, _ := setupHost(t)

	for state, want := range map[string]error{
		api.HostUnknown: runtime.ErrHostOffline, api.HostReconnecting: runtime.ErrHostOffline,
		api.HostIncompatible: runtime.ErrHostIncompatible, api.HostRevoked: runtime.ErrUnknownHost,
	} {
		hosts.setReach(state)

		if _, _, err := h.Launch(t.Context(), "", hostLaunchReq("")); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", state, err, want)
		}
	}

	// A machine makes a directory for each mission itself.
	own := hostLaunchReq("INK-1")
	own.Worktree = true

	body, err := json.Marshal(own)
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	h.HandleLaunch(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/missions", bytes.NewReader(body)))

	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "a machine makes a directory") {
		t.Errorf("a worktree on a machine: %d %s", rec.Code, rec.Body)
	}

	if len(hosts.commands()) != 0 || len(h.List(mission.MissionFilter{})) != 0 {
		t.Fatal("a refused launch left a command or a mission")
	}
}

func TestHostMission_OverLimitIsRefusedAndMacStillLaunches(t *testing.T) {
	t.Parallel()

	h, _, _, _ := setupHost(t)

	for _, spec := range []string{"INK-1", "INK-2"} {
		if _, _, err := h.Launch(t.Context(), "", hostLaunchReq(spec)); err != nil {
			t.Fatal(err)
		}
	}

	if _, _, err := h.Launch(t.Context(), "", hostLaunchReq("INK-3")); !errors.Is(err, runtime.ErrHostLimit) {
		t.Fatalf("a third mission: %v", err)
	}

	prev, err := h.Preview(t.Context(), "", api.MissionPreviewRequest{
		Project: testProjectAgentInk, SpecID: "INK-1", Prompt: "do it", Host: testHost,
	})
	if err != nil || prev.HostPreview == nil || !prev.HostPreview.LimitFull || !prev.HostPreview.SpecBusy || prev.Cwd != "" {
		t.Fatalf("preview = %+v, %v", prev, err)
	}

	mac := hostLaunchReq("")
	mac.Host, mac.Profile = "", profileAgy

	if _, created, err := h.Launch(t.Context(), "", mac); err != nil || !created {
		t.Fatalf("the Mac has a place of its own: %v, %v", created, err)
	}
}

// Launches at once each see a free place before any of them takes it.
func TestHostMission_LaunchesAtOnceKeepTheLimit(t *testing.T) {
	t.Parallel()

	h, _, hosts, _ := setupHost(t)

	var (
		wg   sync.WaitGroup
		full atomic.Int32
	)

	for i := range 12 {
		wg.Go(func() {
			if _, _, err := h.Launch(t.Context(), "", hostLaunchReq(fmt.Sprintf("INK-%d", i))); errors.Is(err, runtime.ErrHostLimit) {
				full.Add(1)
			}
		})
	}

	wg.Wait()

	if sent := len(hosts.commands()); sent != 2 || full.Load() != 10 {
		t.Fatalf("%d launches sent, %d refused", sent, full.Load())
	}
}

// A window closed in the browser does not leave half a launch.
func TestHostMission_ClosedWindowStillSendsTheLaunch(t *testing.T) {
	t.Parallel()

	h, _, hosts, _ := setupHost(t)
	ctx, cancel := context.WithCancel(t.Context())
	hosts.onGrant = cancel

	v, _, err := h.Launch(ctx, "", hostLaunchReq("INK-1"))
	if err != nil || len(hosts.commands()) != 1 {
		t.Fatalf("launched %+v, %v; sent %d", v, err, len(hosts.commands()))
	}

	if got := get(t, h, v.MissionID); got.Status != mission.MissionStatusLaunching {
		t.Fatalf("the mission is %s: %s", got.Status, got.Reason)
	}
}

// The same click twice is one mission, also when the machine is full by then.
func TestHostMission_SameKeyIsOneMission(t *testing.T) {
	t.Parallel()

	h, _, hosts, _ := setupHost(t)
	hosts.reach.Limit = 1

	req := hostLaunchReq("INK-1")
	req.IdempotencyKey = "click-1"

	first, _, err := h.Launch(t.Context(), "", req)
	if err != nil {
		t.Fatal(err)
	}

	again, created, err := h.Launch(t.Context(), "", req)
	if err != nil || created || again.MissionID != first.MissionID || len(hosts.commands()) != 1 {
		t.Fatalf("again = %+v, %v, %v", again, created, err)
	}
}

func TestHostMission_RefusedLaunchFails(t *testing.T) {
	t.Parallel()

	h, _, hosts, _ := setupHost(t)
	out := runtime.HostOutcome{State: runtime.HostRefused, Reason: "no profile named opus"}
	hosts.onSend = func(c runtime.HostCommand) {
		if err := h.SettleHostLaunch(t.Context(), c.MissionID, out); err != nil {
			t.Error(err)
		}

		hosts.ended <- out
	}

	v, _, err := h.Launch(t.Context(), "", hostLaunchReq(""))
	if !errors.Is(err, runtime.ErrHostRefused) || !strings.Contains(err.Error(), "no profile named opus") {
		t.Fatalf("err = %v", err)
	}

	if v.Status != mission.MissionStatusFailed || !strings.Contains(v.Reason, "no profile named opus") {
		t.Fatalf("mission = %+v", v)
	}
}

// Stop shows that it waits; only the machine's word ends the mission.
func TestHostMission_StopWhileCloning(t *testing.T) {
	t.Parallel()

	h, _, hosts, _ := setupHost(t)

	v, _, err := h.Launch(t.Context(), "", hostLaunchReq(""))
	if err != nil {
		t.Fatal(err)
	}

	report(t, h, v.MissionID, api.HostMissionItem{Status: "launching", Note: noteCloning})

	hosts.ended <- runtime.HostOutcome{State: runtime.HostDone}

	v, err = h.Stop(t.Context(), v.MissionID)
	if err != nil || v.Status != mission.MissionStatusLaunching || v.HostNote != noteStopping {
		t.Fatalf("after Stop: %+v, %v", v, err)
	}

	if sent := hosts.commands(); len(sent) != 2 || !sent[1].Stop || sent[1].MissionID != v.MissionID {
		t.Fatalf("sent = %+v", sent)
	}

	report(t, h, v.MissionID, api.HostMissionItem{Status: "stopped"})

	if v = get(t, h, v.MissionID); v.Status != mission.MissionStatusStopped {
		t.Fatalf("after the machine's word: %+v", v)
	}
}

func TestHostMission_ReportsOfOthersAreRefused(t *testing.T) {
	t.Parallel()

	h, _, _, _ := setupHost(t)

	v, _, err := h.Launch(t.Context(), "", hostLaunchReq(""))
	if err != nil {
		t.Fatal(err)
	}

	stopped := api.HostMissionItem{Status: "stopped"}

	if err := h.ApplyHostReport(t.Context(), "vps-2", v.MissionID, time.Now(), stopped); !errors.Is(err, runtime.ErrMissionNotFound) {
		t.Fatalf("another machine's report: %v", err)
	}

	if err := h.ApplyHostReport(t.Context(), testHost, "01NOTHERE", time.Now(), stopped); err != nil {
		t.Fatalf("a deleted mission's report: %v", err)
	}

	if v = get(t, h, v.MissionID); v.Status != mission.MissionStatusLaunching {
		t.Fatalf("status = %s", v.Status)
	}
}

func TestHostMission_NeedsAnOriginOnGitHub(t *testing.T) {
	t.Parallel()

	h, _, hosts, repo := setupHost(t)

	for origin, want := range map[string]string{
		"https://github.com/owner/shop":         "https://github.com/owner/shop.git",
		"ssh://git@github.com/owner/shop.git":   "https://github.com/owner/shop.git",
		"https://user:tok@github.com/owner/one": "https://github.com/owner/one.git",
		"https://gitlab.com/owner/shop.git":     "",
		"/srv/git/shop.git":                     "",
		"https://github.com/owner":              "",
	} {
		git(t, repo, "remote", "set-url", "origin", origin)

		hosts.mu.Lock()
		hosts.reach.Limit, hosts.sent = 100, nil
		hosts.mu.Unlock()

		_, _, err := h.Launch(t.Context(), "", hostLaunchReq(""))
		if want == "" {
			if !errors.Is(err, dispatchmission.ErrNoGitHubOrigin) || len(hosts.commands()) != 0 {
				t.Errorf("%s: %v", origin, err)
			}

			continue
		}

		if err != nil || hosts.commands()[0].Launch.OriginURL != want {
			t.Errorf("%s: %v, %+v", origin, err, hosts.commands())
		}
	}
}

func TestHostMission_RefusalsHaveTheirStatus(t *testing.T) {
	t.Parallel()

	h, _, hosts, _ := setupHost(t)
	mux := newGlobalMissionMux(h)

	hosts.setReach(api.HostUnknown)

	if rec := postMissionJSON(mux, "/v1/missions", `{"project":"agentink","prompt":"do it","host":"vps-1"}`); rec.Code != http.StatusConflict {
		t.Fatalf("an offline machine: %d %s", rec.Code, rec.Body)
	}

	if rec := postMissionJSON(mux, "/v1/missions", `{"project":"agentink","prompt":"do it","host":"nobody"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("an unknown machine: %d %s", rec.Code, rec.Body)
	}
}

// A machine that loses its place is asked to stop everything at once. What it
// confirms is stopped; the rest is failed, and nobody waits for it any more.
func TestHostMission_EndOnHost(t *testing.T) {
	t.Parallel()

	h, _, hosts, _ := setupHost(t)

	ids := make([]string, 0, 2)

	for _, spec := range []string{"INK-1", "INK-2"} {
		v, _, err := h.Launch(t.Context(), "", hostLaunchReq(spec))
		if err != nil {
			t.Fatal(err)
		}

		report(t, h, v.MissionID, api.HostMissionItem{Status: "running"})

		ids = append(ids, v.MissionID)
	}

	if n := h.LiveOnHost(testHost); n != 2 {
		t.Fatalf("%d live missions", n)
	}

	// Nobody waits past both Stops being sent: the second is never answered. The
	// deadline only bounds a run in which they are not.
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	var stops atomic.Int32

	hosts.onSend = func(cmd runtime.HostCommand) {
		if !cmd.Stop {
			return
		}

		if cmd.MissionID == ids[0] {
			if err := h.ApplyHostReport(context.Background(), testHost, ids[0], time.Now(), api.HostMissionItem{Status: "stopped"}); err != nil {
				t.Error(err)
			}
		}

		if stops.Add(1) == 2 {
			cancel()
		}
	}

	if err := h.EndOnHost(ctx, testHost); err != nil {
		t.Fatal(err)
	}

	if v := get(t, h, ids[0]); v.Status != mission.MissionStatusStopped {
		t.Errorf("confirmed: %+v", v)
	}

	if v := get(t, h, ids[1]); v.Status != mission.MissionStatusFailed || v.Reason != "host revoked, state unknown" {
		t.Errorf("not confirmed: %+v", v)
	}

	if n := h.LiveOnHost(testHost); n != 0 {
		t.Errorf("%d missions are still live", n)
	}
}

// A machine that refuses to stop a mission goes on with it, so the note that a stop
// waits goes away.
func TestHostMission_RefusedStopWaitsForNothing(t *testing.T) {
	t.Parallel()

	h, _, _, _ := setupHost(t)

	v, _, err := h.Launch(t.Context(), "", hostLaunchReq(""))
	if err != nil {
		t.Fatal(err)
	}

	report(t, h, v.MissionID, api.HostMissionItem{Status: "running"})

	if v, err = h.Stop(t.Context(), v.MissionID); err != nil || v.HostNote != noteStopping {
		t.Fatalf("after Stop: %+v, %v", v, err)
	}

	for _, step := range []struct{ state, note string }{{runtime.HostDone, noteStopping}, {runtime.HostRefused, ""}} {
		if err := h.SettleHostStop(t.Context(), v.MissionID, runtime.HostOutcome{State: step.state}); err != nil {
			t.Fatal(err)
		}

		if v = get(t, h, v.MissionID); v.Status != mission.MissionStatusRunning || v.HostNote != step.note {
			t.Fatalf("after %s: %+v", step.state, v)
		}
	}
}

// A stop that could not be sent does not look as if it were on its way.
func TestHostMission_UnsentStopLeavesNoNote(t *testing.T) {
	t.Parallel()

	h, _, hosts, _ := setupHost(t)

	v, _, err := h.Launch(t.Context(), "", hostLaunchReq(""))
	if err != nil {
		t.Fatal(err)
	}

	report(t, h, v.MissionID, api.HostMissionItem{Status: "launching", Note: noteCloning})

	hosts.stopErr = errors.New("the disk is full")
	if _, err := h.Stop(t.Context(), v.MissionID); !errors.Is(err, hosts.stopErr) {
		t.Fatalf("Stop: %v", err)
	}

	if v = get(t, h, v.MissionID); v.Status != mission.MissionStatusLaunching || v.HostNote != noteCloning || v.Reason != "" {
		t.Fatalf("after it: %s, %q, %q", v.Status, v.HostNote, v.Reason)
	}

	// One that was sent is still on its way, also when a second cannot be sent.
	report(t, h, v.MissionID, api.HostMissionItem{Status: "running"})

	hosts.stopErr = nil

	if _, err := h.Stop(t.Context(), v.MissionID); err != nil {
		t.Fatal(err)
	}

	hosts.stopErr = errors.New("the disk is full")
	if _, err := h.Stop(t.Context(), v.MissionID); !errors.Is(err, hosts.stopErr) {
		t.Fatalf("second Stop: %v", err)
	}

	if v = get(t, h, v.MissionID); v.HostNote != noteStopping || v.Reason != "" {
		t.Fatalf("after the second: %q, %q", v.HostNote, v.Reason)
	}
}

// TestHostMission_OnlyTheMachinesRefusalIsShown: the reason beside a mission that goes
// on is the machine's, in its words; the hub's own trouble is the caller's error.
func TestHostMission_OnlyTheMachinesRefusalIsShown(t *testing.T) {
	t.Parallel()

	const why = "rex has a live pane with the agent's label: pane block:b7"

	h, _, hosts, _ := setupHost(t)

	v, _, err := h.Launch(t.Context(), "", hostLaunchReq(""))
	if err != nil {
		t.Fatal(err)
	}

	report(t, h, v.MissionID, api.HostMissionItem{Status: mission.MissionStatusRunning})

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := h.Stop(ctx, v.MissionID); err == nil {
		t.Fatal("a Stop nobody waits for was sent")
	}

	if v = get(t, h, v.MissionID); v.Status != mission.MissionStatusRunning || v.Reason != "" {
		t.Fatalf("after the hub's trouble: %s %q", v.Status, v.Reason)
	}

	hosts.ended <- runtime.HostOutcome{State: runtime.HostRefused, Reason: why}

	if _, err := h.Stop(t.Context(), v.MissionID); !errors.Is(err, runtime.ErrHostRefused) {
		t.Fatalf("Stop: %v", err)
	}

	if v = get(t, h, v.MissionID); v.Status != mission.MissionStatusRunning || v.Reason != why {
		t.Fatalf("after the machine's refusal: %s %q", v.Status, v.Reason)
	}
}

// Nobody knows how an uncertain mission is, also after a machine refused to stop it.
func TestHostMission_RefusedStopOfUncertainStaysUncertain(t *testing.T) {
	t.Parallel()

	h, _, _, _ := setupHost(t)

	v, _, err := h.Launch(t.Context(), "", hostLaunchReq(""))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := h.Stop(t.Context(), v.MissionID); err != nil {
		t.Fatal(err)
	}

	if err := h.SettleHostStop(t.Context(), v.MissionID, runtime.HostOutcome{State: runtime.HostRefused}); err != nil {
		t.Fatal(err)
	}

	if v = get(t, h, v.MissionID); v.Status != mission.MissionStatusLaunching || v.HostNote != runtime.HostNoteUncertain {
		t.Fatalf("after it: %s, %q", v.Status, v.HostNote)
	}
}

// A hook on this machine that names another machine's mission does not take it over.
func TestHostMission_HookHereDoesNotTakeIt(t *testing.T) {
	t.Parallel()

	h, _, _, repo := setupHost(t)

	v, _, err := h.Launch(t.Context(), "", hostLaunchReq("INK-1"))
	if err != nil {
		t.Fatal(err)
	}

	got, err := h.Register(t.Context(), api.RegisterMissionRequest{
		MissionID: v.MissionID, Agent: activity.AgentClaude, AgentSessionID: "s1", Cwd: repo, Event: api.ActivitySessionStart, RexBlock: "block:1",
	})
	if !errors.Is(err, runtime.ErrMissionNotFound) {
		t.Fatalf("registered %+v, %v", got, err)
	}

	if now := get(t, h, v.MissionID); now.RuntimeKind != runtime.RuntimeKindHost || now.Status != mission.MissionStatusLaunching || len(now.Handle) != 0 {
		t.Fatalf("the mission became %+v", now)
	}
}

// D14 A: the machine starts from GitHub's main as the Mac knows it, and the dialog
// says how many of the Mac's commits that leaves out; a spec whose branch is on
// GitHub goes on from that branch.
func TestDispatch_HostPreviewCountsMissingCommits(t *testing.T) {
	t.Parallel()

	h, _, _, repo := setupHost(t)
	commit := func(msg string) {
		t.Helper()
		git(t, repo, "commit", "-q", "--allow-empty", "-m", msg)
	}

	git(t, repo, "checkout", "-q", "-b", "main")
	commit("one")
	git(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	git(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	commit("two")
	commit("three")
	git(t, repo, "update-ref", "refs/remotes/origin/agentink/INK-7", "HEAD~1")

	preview := func(spec string) api.HostPreview {
		t.Helper()

		prev, err := h.Preview(t.Context(), "", api.MissionPreviewRequest{Project: testProjectAgentInk, SpecID: spec, Prompt: "build it", Host: testHost})
		if err != nil || prev.HostPreview == nil {
			t.Fatalf("preview = %+v, %v", prev, err)
		}

		return *prev.HostPreview
	}

	if got := preview("INK-1"); got.StartRef != "origin/main" || got.MissingCommits != 2 {
		t.Fatalf("a new spec: %+v", got)
	}

	if got := preview("INK-7"); got.StartRef != "origin/agentink/INK-7" || got.MissingCommits != 1 {
		t.Fatalf("a spec whose branch is on GitHub: %+v", got)
	}
}

// INK-19 scenario 33: a spec whose commits wait on vps-2 is not launched on vps-1.
func TestHostMission_BranchOnAnotherHostIsRefused(t *testing.T) {
	t.Parallel()

	hosts := &fakeHosts{reach: runtime.HostReach{State: api.HostConnected, Limit: 2}, ended: make(chan runtime.HostOutcome, 1)}
	h, _, repo := setupDispatchWith(t, true, 1, func(o *dispatchmission.Options) {
		o.Hosts = &dispatchmission.Hosts{Commander: hosts, Grant: hosts.grant, Wait: 50 * time.Millisecond, Branch: func(project, branch string) string {
			if project == testProjectAgentInk && branch == "agentink/INK-30" {
				return "vps-2"
			}

			return ""
		}}
	})

	git(t, repo, "init", "-q")
	git(t, repo, "remote", "add", "origin", "git@github.com:owner/shop.git")

	if _, _, err := h.Launch(t.Context(), "", hostLaunchReq("INK-30")); !errors.Is(err, runtime.ErrHostBranch) || !strings.Contains(err.Error(), "vps-2") {
		t.Fatalf("launch: %v", err)
	}

	prev, err := h.Preview(t.Context(), "", api.MissionPreviewRequest{Project: testProjectAgentInk, SpecID: "INK-30", Prompt: "build it", Host: testHost})
	if err != nil || !slices.ContainsFunc(prev.Warnings, func(w string) bool { return strings.Contains(w, "vps-2") }) {
		t.Fatalf("preview: %+v, %v", prev.Warnings, err)
	}

	if _, created, err := h.Launch(t.Context(), "", hostLaunchReq("INK-31")); err != nil || !created {
		t.Fatalf("another spec: %v", err)
	}
}

// INK-19 §8: a mission on a machine shows its branch in the list; one on the Mac
// has none.
func TestHostMission_ListShowsTheBranch(t *testing.T) {
	t.Parallel()

	hosts := &fakeHosts{reach: runtime.HostReach{State: api.HostConnected, Limit: 2}, ended: make(chan runtime.HostOutcome, 1)}
	h, _, repo := setupDispatchWith(t, true, 1, func(o *dispatchmission.Options) {
		o.Hosts = &dispatchmission.Hosts{
			Commander: hosts, Grant: hosts.grant, Wait: 50 * time.Millisecond,
			BranchView: func(_, specID, missionID string) api.MissionBranch {
				return api.MissionBranch{Name: api.HostBranch(specID, missionID), State: api.BranchHeld}
			},
		}
	})

	git(t, repo, "init", "-q")
	git(t, repo, "remote", "add", "origin", "git@github.com:owner/shop.git")

	v, _, err := h.Launch(t.Context(), "", hostLaunchReq("INK-30"))
	if err != nil {
		t.Fatal(err)
	}

	if got := get(t, h, v.MissionID).Branch; got == nil || got.Name != "agentink/INK-30" || got.State != api.BranchHeld {
		t.Fatalf("branch = %+v", got)
	}

	mac := hostLaunchReq("")
	mac.Host, mac.Profile = "", profileAgy

	m, _, err := h.Launch(t.Context(), "", mac)
	if err != nil {
		t.Fatal(err)
	}

	if got := get(t, h, m.MissionID).Branch; got != nil {
		t.Fatalf("a mission on the Mac: %+v", got)
	}
}
