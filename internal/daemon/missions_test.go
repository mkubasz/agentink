package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cgi" //nolint:gosec // G504: the hole was closed in Go 1.6.3, and only this test calls it
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	agentactivity "github.com/mkubasz/agentink/internal/agents/domain/activity"
	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	agentprofiles "github.com/mkubasz/agentink/internal/agents/domain/profiles"
	agentrex "github.com/mkubasz/agentink/internal/agents/domain/rex"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/daemon"
	"github.com/mkubasz/agentink/internal/daemon/ledger"
	"github.com/mkubasz/agentink/internal/daemon/missions"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

const (
	project  = "agentink"
	macDir   = "/Users/somebody/Projects/agentink"
	owner    = "Ola Nowak"
	ownerTo  = "ola@example.com"
	specOne  = "INK-1"
	noteFile = "NOTES.md"
)

// TestMain keeps this machine's git settings out: a name in them would be the
// author, and a helper in them would answer for a password.
func TestMain(m *testing.M) {
	for key, value := range map[string]string{"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1"} {
		if err := os.Setenv(key, value); err != nil {
			panic(err)
		}
	}

	os.Exit(m.Run())
}

// fakeRex keeps what it was asked for. A mission runs until the test says otherwise,
// and the program of its pane is the profile's, with a pid of its own.
type fakeRex struct {
	launchErr, stopErr error
	cut                bool   // the answer to a launch is lost after Rex made the pane
	hide               bool   // Rex does not name the program of a pane
	unsure             string // a live pane with the label that Rex names no directory for

	mu       sync.Mutex
	launched []agentruntime.LaunchRequest
	stopped  []string
	typed    []string
	answer   func(id string) (agentruntime.InspectResult, error)
	children map[string]int            // pid of each block's program
	others   []agentruntime.OtherPanes // what each FindPane was told of the other missions
}

// childPIDs makes the pids of the programs; each test's fakes have their own.
var childPIDs atomic.Int64

// fakeMachine is the machine's identity of processes: one boot, and processes that
// run until the test ends them.
type fakeMachine struct {
	mu      sync.Mutex
	boot    string
	gone    map[int]bool
	again   map[int]bool // the pid was taken by another process
	parents map[int]int  // of the processes the test made up
}

func newMachine() *fakeMachine {
	return &fakeMachine{boot: "boot-1", gone: map[int]bool{}, again: map[int]bool{}, parents: map[int]int{}}
}

// Parent is the parent the test gave a process, or none.
func (f *fakeMachine) Parent(_ context.Context, pid int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.parents[pid], nil
}

// under makes the test's own process a child of pid: its hooks come from there.
func (f *fakeMachine) under(pid int) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.parents[os.Getpid()] = pid
}

// hookEnds is the end of the `agentink-cli hook` that called: it was a process of its own,
// which is gone once its call returned, and has no parent any more.
func (f *fakeMachine) hookEnds() {
	f.mu.Lock()
	defer f.mu.Unlock()

	delete(f.parents, os.Getpid())
}

func (f *fakeMachine) Boot(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.boot, nil
}

func (f *fakeMachine) Started(_ context.Context, pid int) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	switch {
	case f.gone[pid]:
		return "", nil
	case f.again[pid]:
		return "later-" + strconv.Itoa(pid), nil
	default:
		return "start-" + strconv.Itoa(pid), nil
	}
}

// restart is a start of the machine: every process is gone.
func (f *fakeMachine) restart() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.boot += "+"

	for pid := range int(childPIDs.Load()) + 1 {
		f.gone[pid] = true
	}
}

func (f *fakeRex) Kind() string { return agentrex.RuntimeKindRex }
func (f *fakeRex) Capabilities() agentruntime.RuntimeCapabilities {
	return agentruntime.RuntimeCapabilities{}
}

func (f *fakeRex) Launch(_ context.Context, req agentruntime.LaunchRequest) (agentruntime.LaunchHandle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.launchErr != nil {
		return agentruntime.LaunchHandle{}, f.launchErr
	}

	f.launched = append(f.launched, req)

	if f.children == nil {
		f.children = map[string]int{}
	}

	f.children["block:"+req.MissionID] = int(childPIDs.Add(1))

	if f.cut {
		return agentruntime.LaunchHandle{}, context.DeadlineExceeded
	}

	return agentruntime.LaunchHandle{RuntimeKind: agentrex.RuntimeKindRex, Data: map[string]string{"rex_block": "block:" + req.MissionID}}, nil
}

func (f *fakeRex) Inspect(_ context.Context, h agentruntime.LaunchHandle) (agentruntime.InspectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	res := agentruntime.InspectResult{State: agentruntime.InspectRunning}

	if f.answer != nil {
		var err error
		if res, err = f.answer(h.Data["rex_block"]); err != nil {
			return res, err
		}
	}

	if pid, ok := f.children[h.Data["rex_block"]]; ok && !f.hide && res.State == agentruntime.InspectRunning && res.Child == nil {
		res.Child = &agentruntime.InspectChild{PID: pid, Name: "claude"}
	}

	return res, nil
}

// FindPane finds the pane of a launch whose answer was lost, while it is open.
func (f *fakeRex) FindPane(_ context.Context, req agentruntime.LaunchRequest, others agentruntime.OtherPanes) (agentruntime.LaunchHandle, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.others = append(f.others, others)

	other := slices.ContainsFunc(others.Handles, func(h agentruntime.LaunchHandle) bool { return h.Data["rex_block"] == f.unsure })
	if f.unsure != "" && !other {
		return agentruntime.LaunchHandle{}, false, agentruntime.ErrPaneUnsure
	}

	block := "block:" + req.MissionID
	if _, ok := f.children[block]; !ok || slices.Contains(f.stopped, block) {
		return agentruntime.LaunchHandle{}, false, nil
	}

	return agentruntime.LaunchHandle{RuntimeKind: agentrex.RuntimeKindRex, Data: map[string]string{"rex_block": block}}, true, nil
}

// child is the pid of a mission's program.
func (f *fakeRex) child(mission string) int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.children["block:"+mission]
}

func (f *fakeRex) Focus(context.Context, agentruntime.LaunchHandle) (agentruntime.FocusResult, error) {
	return agentruntime.FocusResult{}, agentruntime.ErrUnsupportedOp
}

func (f *fakeRex) SendInput(_ context.Context, h agentruntime.LaunchHandle, text string) error {
	return f.typedIn(h, text)
}

func (f *fakeRex) SendKey(_ context.Context, h agentruntime.LaunchHandle, key string) error {
	return f.typedIn(h, "key "+key)
}

func (f *fakeRex) typedIn(h agentruntime.LaunchHandle, what string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.typed = append(f.typed, h.Data["rex_block"]+" "+what)

	return nil
}

func (f *fakeRex) Stop(_ context.Context, h agentruntime.LaunchHandle) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.stopErr != nil {
		return f.stopErr
	}

	f.stopped = append(f.stopped, h.Data["rex_block"])

	return nil
}

func (f *fakeRex) says(answer func(id string) (agentruntime.InspectResult, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.answer = answer
}

func (f *fakeRex) requests() []agentruntime.LaunchRequest {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.launched)
}

func (f *fakeRex) ended() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.stopped)
}

func launcher(rex agentruntime.Runtime) missions.Launcher {
	return launcherOn(rex, newMachine())
}

func launcherOn(rex agentruntime.Runtime, machine missions.Machine) missions.Launcher {
	return missions.Launcher{
		Runtime: rex, Profiles: agentprofiles.DefaultProfilesCatalog(), Skills: agentprofiles.EmptySkillsCatalog(nil),
		InkBin: "/home/ola/bin/agentink-cli", Poll: 20 * time.Millisecond, Machine: machine,
	}
}

// vpsWith is a machine that is connected and runs missions with rex.
func vpsWith(t *testing.T, rex agentruntime.Runtime) (*hub, *machine) {
	t.Helper()

	h := startHub(t)
	m := run(t, h.machine(), daemon.Config{Launcher: launcher(rex)})
	m.waitLink(api.HostConnected)

	return h, m
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()

	out, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...).CombinedOutput() //nolint:gosec // the test's own arguments
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

// origin is a repository with one commit on main, as GitHub would hold it.
func origin(t *testing.T) string {
	t.Helper()

	work, bare := t.TempDir(), filepath.Join(t.TempDir(), "agentink.git")
	gitIn(t, work, "init", "--quiet", "--initial-branch=main")
	must(t, os.WriteFile(filepath.Join(work, "README.md"), []byte("hello\n"), 0o600))
	gitIn(t, work, "add", ".")
	gitIn(t, work, "-c", "user.name=x", "-c", "user.email=x@example.com", "commit", "--quiet", "-m", "first")
	gitIn(t, work, "clone", "--quiet", "--bare", work, bare)

	return bare
}

// ownClone is a clone that the owner made and gave to the project.
func ownClone(t *testing.T, m *machine, url string) string {
	t.Helper()

	have := filepath.Join(t.TempDir(), "mine")
	gitIn(t, t.TempDir(), "clone", "--quiet", url, have)

	_, err := client.New(m.socket).AddHostProject(t.Context(), api.HostProjectRequest{Slug: project, Dir: have})
	must(t, err)

	return have
}

// wantWhole checks that dir has all its files and that git knows it and no other.
func wantWhole(t *testing.T, repo, dir string) {
	t.Helper()

	if got := gitIn(t, dir, "status", "--porcelain"); got != "" {
		t.Fatalf("the directory is not whole:\n%s", got)
	}

	if all := gitIn(t, repo, "worktree", "list"); strings.Count(all, "\n") != 1 || strings.Contains(all, "prunable") || !strings.Contains(all, dir+" ") {
		t.Fatalf("git knows:\n%s", all)
	}
}

func launchOf(mission, spec, url string) *hostpb.Launch {
	return &hostpb.Launch{
		MissionId: mission, Project: project, OriginUrl: url, SpecId: spec, Workflow: "spec-flow", Profile: "claude",
		Prompt: "Build the thing", AuthorName: owner, AuthorEmail: ownerTo,
	}
}

func (h *hub) start1(l *hostpb.Launch) string {
	h.t.Helper()

	return h.send(&hostpb.Command{Body: &hostpb.Command_Launch{Launch: l}})
}

func (h *hub) end(mission string) string {
	h.t.Helper()

	return h.send(&hostpb.Command{Body: &hostpb.Command_Stop{Stop: &hostpb.Stop{MissionId: mission, Project: project}}})
}

// heard returns what the machine reported about a mission, in order.
func (h *hub) heard(mission string) []api.HostMissionItem {
	h.mu.Lock()
	defer h.mu.Unlock()

	var out []api.HostMissionItem

	for _, it := range h.missions {
		if it.MissionID != mission {
			continue
		}

		var v api.HostMissionItem

		must(h.t, json.Unmarshal(it.Payload, &v))
		out = append(out, v)
	}

	return out
}

// waitState waits until the last report about a mission has the status.
func (h *hub) waitState(mission, status string) api.HostMissionItem {
	h.t.Helper()

	var last api.HostMissionItem

	eventually(h.t, mission+" "+status, func() bool {
		all := h.heard(mission)
		if len(all) > 0 {
			last = all[len(all)-1]
		}

		return last.Status == status
	})

	return last
}

func (h *hub) wantReason(id, part string) {
	h.t.Helper()

	ctx, cancel := context.WithTimeout(h.t.Context(), time.Minute)
	defer cancel()

	out, err := h.link.Wait(ctx, vps, id)
	if err != nil || out.State != ledger.StateRefused || !strings.Contains(out.Reason, part) {
		h.t.Fatalf("command ended %+v, %v; want refused with %q", out, err, part)
	}
}

func TestHostMission_BriefUsesHostPaths(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, m := vpsWith(t, rex)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)

	got := h.waitState("m1", agentmission.MissionStatusRunning)
	if notes := h.heard("m1"); notes[0].Note != "cloning" || notes[1].Note != "preparing the folder" {
		t.Fatalf("reported %+v", notes)
	}

	req := rex.requests()[0]
	if !strings.HasSuffix(req.Cwd, "/projects/agentink/.agentink/worktrees/INK-1") || got.RemoteDir != req.Cwd {
		t.Fatalf("the agent works in %s, the hub heard of %s", req.Cwd, got.RemoteDir)
	}

	if start := gitIn(t, req.Cwd, "rev-parse", "HEAD"); start != got.StartCommit {
		t.Fatalf("start commit %s, want %s", got.StartCommit, start)
	}

	if branch := gitIn(t, req.Cwd, "branch", "--show-current"); branch != "agentink/INK-1" {
		t.Fatalf("branch %s", branch)
	}

	wantBrief(t, req, m.socket)

	if status := gitIn(t, filepath.Dir(filepath.Dir(filepath.Dir(req.Cwd))), "status", "--porcelain"); status != "" {
		t.Fatalf("the clone shows %s", status)
	}
}

// wantBrief wants the goal and this machine's paths, and the mission's variables once.
func wantBrief(t *testing.T, req agentruntime.LaunchRequest, socket string) {
	t.Helper()

	brief := strings.Join(req.Command, "\n")
	if !strings.Contains(brief, req.Cwd) || !strings.Contains(brief, "Build the thing") || strings.Contains(brief, macDir) {
		t.Fatalf("brief:\n%s", brief)
	}

	if req.Env["AGENTINK_MISSION_ID"] != "m1" || req.Env["AGENTINK_SOCKET"] != socket {
		t.Fatalf("env %v", req.Env)
	}

	if strings.Contains(brief, "--settings") {
		t.Fatal("the command carries hooks of its own, so each event would come twice")
	}
}

func TestHostMission_SecondMissionOfSpecReusesItsDir(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, _ := vpsWith(t, rex)
	url := origin(t)

	h.wantEnd(h.start1(launchOf("m1", specOne, url)), ledger.StateDone)

	dir := rex.requests()[0].Cwd
	must(t, os.WriteFile(filepath.Join(dir, noteFile), []byte("half done"), 0o600))

	h.wantReason(h.start1(launchOf("m2", specOne, url)), "has a mission there already")
	h.wantEnd(h.end("m1"), ledger.StateDone)
	h.wantEnd(h.start1(launchOf("m3", specOne, url)), ledger.StateDone)

	if next := rex.requests()[1]; next.Cwd != dir {
		t.Fatalf("the next mission works in %s, not in %s", next.Cwd, dir)
	}

	if got, err := os.ReadFile(filepath.Join(dir, noteFile)); string(got) != "half done" { //nolint:gosec // the test's own directory
		t.Fatalf("what the first mission left is %q, %v", got, err)
	}

	// A mission without a spec has a directory of its own.
	h.wantEnd(h.start1(launchOf("m4", "", url)), ledger.StateDone)

	if free := rex.requests()[2].Cwd; filepath.Base(free) != "m4" {
		t.Fatalf("a mission without a spec works in %s", free)
	}
}

// TestHostMission_RemovedDirIsMadeAgain: git still holds the branch of a directory
// that somebody deleted, with the commits in it.
func TestHostMission_RemovedDirIsMadeAgain(t *testing.T) {
	t.Parallel()

	rex, url := &fakeRex{}, origin(t)
	h, _ := vpsWith(t, rex)

	h.wantEnd(h.start1(launchOf("m1", specOne, url)), ledger.StateDone)

	dir := rex.requests()[0].Cwd
	gitIn(t, dir, "commit", "--quiet", "--allow-empty", "-m", "by the first mission")
	h.wantEnd(h.end("m1"), ledger.StateDone)
	must(t, os.RemoveAll(dir))

	h.wantEnd(h.start1(launchOf("m2", specOne, url)), ledger.StateDone)

	if got := gitIn(t, dir, "log", "-1", "--format=%s"); got != "by the first mission" {
		t.Fatalf("the second mission starts from %q", got)
	}
}

// TestHostMission_BranchFromGitHubIsTakenUp: a new clone goes on with what the spec
// has on GitHub.
func TestHostMission_BranchFromGitHubIsTakenUp(t *testing.T) {
	t.Parallel()

	rex, url := &fakeRex{}, origin(t)
	h, _ := vpsWith(t, rex)

	other := t.TempDir()
	gitIn(t, other, "clone", "--quiet", url, ".")
	gitIn(t, other, "checkout", "--quiet", "-b", "agentink/INK-1")
	gitIn(t, other, "-c", "user.name=x", "-c", "user.email=x@example.com", "commit", "--quiet", "--allow-empty", "-m", "earlier")
	gitIn(t, other, "push", "--quiet", "origin", "agentink/INK-1")

	h.wantEnd(h.start1(launchOf("m1", specOne, url)), ledger.StateDone)

	if got := gitIn(t, rex.requests()[0].Cwd, "log", "-1", "--format=%s"); got != "earlier" {
		t.Fatalf("the mission starts from %q", got)
	}
}

// TestHostMission_OwnAuthorStays: a name that the owner set in the clone is not the
// hub's to change.
func TestHostMission_OwnAuthorStays(t *testing.T) {
	t.Parallel()

	rex, url := &fakeRex{}, origin(t)
	h, m := vpsWith(t, rex)

	have := filepath.Join(t.TempDir(), "mine")
	gitIn(t, t.TempDir(), "clone", "--quiet", url, have)
	gitIn(t, have, "config", "user.name", "Somebody Else")

	_, err := client.New(m.socket).AddHostProject(t.Context(), api.HostProjectRequest{Slug: project, Dir: have})
	must(t, err)
	h.wantEnd(h.start1(launchOf("m1", specOne, url)), ledger.StateDone)

	dir := rex.requests()[0].Cwd
	if name, mail := gitIn(t, dir, "config", "user.name"), gitIn(t, dir, "config", "user.email"); name != "Somebody Else" || mail != ownerTo {
		t.Fatalf("the author is %s <%s>", name, mail)
	}
}

// TestHostMission_SaysWhatItLeftOut: a map of modules that the prompt has no room for
// is left out, and the owner hears of it.
func TestHostMission_SaysWhatItLeftOut(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, _ := vpsWith(t, rex)

	l := launchOf("m1", specOne, origin(t))
	l.ModulesBlock = "the map " + strings.Repeat("x", agentprofiles.MaxPromptBytes)
	h.wantEnd(h.start1(l), ledger.StateDone)

	got := h.waitState("m1", agentmission.MissionStatusRunning)
	if len(got.Skipped) != 1 || !strings.Contains(got.Skipped[0], "map of modules") {
		t.Fatalf("left out: %q", got.Skipped)
	}

	if brief := strings.Join(rex.requests()[0].Command, "\n"); strings.Contains(brief, "the map xx") || !strings.Contains(brief, "Build the thing") {
		t.Fatal("the brief still has the map, or lost its goal")
	}
}

// TestHostMission_ReasonsHaveNoSecrets: git repeats an address, and an address can
// hold a token.
func TestHostMission_ReasonsHaveNoSecrets(t *testing.T) {
	t.Parallel()

	const secret = "ghp_0123456789abcdefghijklmnopqrstuvwxyz"

	h, _ := vpsWith(t, &fakeRex{})
	h.wantReason(h.start1(launchOf("m1", specOne, filepath.Join(t.TempDir(), secret))), "git clone")

	if got := h.waitState("m1", agentmission.MissionStatusFailed); got.Reason == "" || strings.Contains(got.Reason, secret) {
		t.Fatalf("failed because %q", got.Reason)
	}
}

// TestDaemon_ClearsHalfAClone that a daemon before it was killed over.
func TestDaemon_ClearsHalfAClone(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	half := filepath.Join(dir, "projects", ".clone-agentink-1")
	must(t, os.MkdirAll(filepath.Join(half, "objects"), 0o700))

	run(t, dir, daemon.Config{Launcher: launcher(&fakeRex{})}).waitLink(api.HostConnected)

	if _, err := os.Stat(half); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("half a clone stays: %v", err)
	}
}

func TestHostMission_CommitsHaveOwnerAsAuthor(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, _ := vpsWith(t, rex)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)

	dir := rex.requests()[0].Cwd
	gitIn(t, dir, "commit", "--quiet", "--allow-empty", "-m", "work")

	if got := gitIn(t, dir, "log", "-1", "--format=%an <%ae>"); got != owner+" <"+ownerTo+">" {
		t.Fatalf("the author is %s", got)
	}
}

// hanging is a git server that never answers. It tells when somebody came, and when
// they left.
func hanging(t *testing.T) (url string, came, left chan struct{}) {
	t.Helper()

	came, left = make(chan struct{}, 8), make(chan struct{}, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		came <- struct{}{}

		<-r.Context().Done()

		left <- struct{}{}
	}))
	t.Cleanup(srv.Close)

	return srv.URL + "/agentink.git", came, left
}

func TestHostMission_StopWhileCloning(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h := startHub(t)
	dir := h.machine()
	m := run(t, dir, daemon.Config{Launcher: launcher(rex)})
	m.waitLink(api.HostConnected)

	url, came, left := hanging(t)
	launch := h.start1(launchOf("m1", specOne, url))

	<-came

	stop := h.end("m1")

	<-left // the programs of the clone are gone too
	h.wantEnd(stop, ledger.StateDone)
	h.wantEnd(launch, ledger.StateDone)

	if last := h.waitState("m1", agentmission.MissionStatusStopped); last.Reason != "" {
		t.Fatalf("stopped because %q", last.Reason)
	}

	if len(rex.requests()) != 0 {
		t.Fatal("an agent started after the stop")
	}

	if entries, err := os.ReadDir(filepath.Join(dir, "projects")); err != nil || len(entries) != 0 {
		t.Fatalf("half a clone stays: %v, %v", entries, err)
	}
}

// TestHostMission_FailedStopEndsNothing: the agent still works, so the mission runs.
func TestHostMission_FailedStopEndsNothing(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{stopErr: errors.New("Rex is away")}
	h, _ := vpsWith(t, rex)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.wantReason(h.end("m1"), "Rex is away")
	h.wantReason(h.start1(launchOf("m2", specOne, "")), "has a mission there already")

	if all := h.heard("m1"); all[len(all)-1].Status != agentmission.MissionStatusRunning {
		t.Fatalf("reported %+v", all)
	}
}

// TestHostMission_StopWhileFillingTheDir: the directory of a spec is whole or is not
// there, so the next mission does not take missing files for deleted ones.
func TestHostMission_StopWhileFillingTheDir(t *testing.T) {
	t.Parallel()

	rex, url := &fakeRex{}, origin(t)
	h, m := vpsWith(t, rex)

	have := ownClone(t, m, url)

	// A filter that hangs holds git in the middle of writing the files. It does not
	// listen to a request to end.
	came := filepath.Join(t.TempDir(), "came")
	must(t, os.WriteFile(filepath.Join(have, ".git", "info", "attributes"), []byte("* filter=slow\n"), 0o600))
	gitIn(t, have, "config", "filter.slow.smudge", "trap '' TERM; echo $$ > '"+came+"'; sleep 300")

	launch := h.start1(launchOf("m1", specOne, url))

	var filter int

	eventually(t, "git writes the files", func() bool {
		raw, _ := os.ReadFile(came) //nolint:gosec // the test's own file
		filter, _ = strconv.Atoi(strings.TrimSpace(string(raw)))

		return filter != 0
	})
	h.wantEnd(h.end("m1"), ledger.StateDone)
	h.wantEnd(launch, ledger.StateDone)
	eventually(t, "nothing of it runs on", func() bool { return errors.Is(syscall.Kill(filter, 0), syscall.ESRCH) })

	gitIn(t, have, "config", "filter.slow.smudge", "cat")
	h.wantEnd(h.start1(launchOf("m2", specOne, url)), ledger.StateDone)

	wantWhole(t, have, rex.requests()[0].Cwd)
}

// TestHostMission_HalfMadeDirIsMadeAgain: the machine went down while the directory was
// made, which nobody can tell from the mission's own deletions later.
func TestHostMission_HalfMadeDirIsMadeAgain(t *testing.T) {
	t.Parallel()

	rex, url := &fakeRex{}, origin(t)
	h, m := vpsWith(t, rex)
	have := ownClone(t, m, url)
	all := filepath.Join(have, ".agentink", "worktrees")
	dir, mark := filepath.Join(all, "INK-1"), filepath.Join(all, ".clone-INK-1")

	h.wantEnd(h.start1(launchOf("m1", specOne, url)), ledger.StateDone)
	h.wantEnd(h.end("m1"), ledger.StateDone)

	// Not marked, it is a mission's work.
	must(t, os.Remove(filepath.Join(dir, "README.md")))
	h.wantEnd(h.start1(launchOf("m2", specOne, url)), ledger.StateDone)
	h.wantEnd(h.end("m2"), ledger.StateDone)

	if got := gitIn(t, dir, "status", "--porcelain"); got != "D README.md" {
		t.Fatalf("what the last mission did is gone: %q", got)
	}

	// With .git cut as well, so that git itself cannot read it.
	gitIn(t, have, "worktree", "lock", "--reason", "initializing", dir)
	must(t, os.WriteFile(filepath.Join(dir, ".git"), nil, 0o600))
	must(t, os.WriteFile(mark, nil, 0o600))
	h.wantEnd(h.start1(launchOf("m3", specOne, url)), ledger.StateDone)
	wantWhole(t, have, dir)

	if _, err := os.Stat(mark); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the mark stays: %v", err)
	}
}

// TestHostMission_FailedHookIsNotWhole: the owner's hook loads what the files need, and
// git calls the directory ready before it runs.
func TestHostMission_FailedHookIsNotWhole(t *testing.T) {
	t.Parallel()

	rex, url := &fakeRex{}, origin(t)
	h, m := vpsWith(t, rex)
	have := ownClone(t, m, url)
	hook := filepath.Join(have, ".git", "hooks", "post-checkout")

	must(t, os.WriteFile(hook, []byte("#!/bin/sh\ntouch half\necho no packages >&2\nexit 1\n"), 0o700)) //nolint:gosec // a hook has to be executable
	h.wantReason(h.start1(launchOf("m1", specOne, url)), "no packages")
	h.wantReason(h.start1(launchOf("m2", specOne, url)), "the next launch makes "+filepath.Join(have, ".agentink", "worktrees", "INK-1")+" again")

	must(t, os.Remove(hook))
	h.wantEnd(h.start1(launchOf("m3", specOne, url)), ledger.StateDone)
	wantWhole(t, have, rex.requests()[0].Cwd)
	h.wantEnd(h.end("m3"), ledger.StateDone)

	// The owner emptied it by hand, and git still has it in its list.
	dir := rex.requests()[0].Cwd
	must(t, os.RemoveAll(dir))
	must(t, os.Mkdir(dir, 0o700))
	h.wantEnd(h.start1(launchOf("m4", specOne, url)), ledger.StateDone)
	wantWhole(t, have, dir)
}

// TestHostMission_FailedFilesLeaveNoDir: git fails at a file, for one because the disk
// is full, and takes away what it made. What the owner puts there then is theirs.
func TestHostMission_FailedFilesLeaveNoDir(t *testing.T) {
	t.Parallel()

	rex, url := &fakeRex{}, origin(t)
	h, m := vpsWith(t, rex)
	have := ownClone(t, m, url)

	must(t, os.WriteFile(filepath.Join(have, ".git", "info", "attributes"), []byte("* filter=slow\n"), 0o600))
	gitIn(t, have, "config", "filter.slow.required", "true")
	gitIn(t, have, "config", "filter.slow.clean", "cat")
	gitIn(t, have, "config", "filter.slow.smudge", "false")
	h.wantReason(h.start1(launchOf("m1", specOne, url)), "smudge filter")

	if left, err := os.ReadDir(filepath.Join(have, ".agentink", "worktrees")); err != nil || len(left) != 0 {
		t.Fatalf("there stays %v, %v", left, err)
	}

	gitIn(t, have, "config", "filter.slow.smudge", "cat")
	h.wantEnd(h.start1(launchOf("m2", specOne, url)), ledger.StateDone)
	wantWhole(t, have, rex.requests()[0].Cwd)
}

// TestHostMission_OtherWorktreesAreLeftAlone: the clone may be the owner's, with
// directories of their own, and what lies in the mission's place is kept.
func TestHostMission_OtherWorktreesAreLeftAlone(t *testing.T) {
	t.Parallel()

	rex, url := &fakeRex{}, origin(t)
	h, m := vpsWith(t, rex)
	root := t.TempDir()
	first, x, second := filepath.Join(root, "first"), filepath.Join(root, "x"), filepath.Join(root, "copy")

	gitIn(t, root, "clone", "--quiet", url, first)
	gitIn(t, first, "worktree", "add", "--quiet", "-b", "x", x)
	must(t, os.CopyFS(second, os.DirFS(first)))

	// On a disk that is not there at this moment.
	away := filepath.Join(root, "away")
	gitIn(t, second, "worktree", "add", "--quiet", "-b", "away", away)
	must(t, os.Rename(away, away+"-unmounted"))

	_, err := client.New(m.socket).AddHostProject(t.Context(), api.HostProjectRequest{Slug: project, Dir: second})
	must(t, err)

	dir := filepath.Join(second, ".agentink", "worktrees", "INK-1")
	must(t, os.MkdirAll(dir, 0o700))
	must(t, os.WriteFile(filepath.Join(dir, noteFile), []byte("x"), 0o600))
	h.wantReason(h.start1(launchOf("m1", specOne, url)), "no git repository")

	must(t, os.Remove(filepath.Join(dir, noteFile))) // also proves that it was kept
	h.wantEnd(h.start1(launchOf("m2", specOne, url)), ledger.StateDone)

	if got := gitIn(t, x, "rev-parse", "--path-format=absolute", "--git-common-dir"); !strings.HasSuffix(got, "/first/.git") {
		t.Fatalf("the owner's directory belongs to %s now", got)
	}

	must(t, os.Rename(away+"-unmounted", away))
	gitIn(t, away, "status")
}

// TestHostMission_OwnSSHCommandIsUsed: a project may have a key of its own.
func TestHostMission_OwnSSHCommandIsUsed(t *testing.T) {
	t.Parallel()

	rex, url := &fakeRex{}, origin(t)
	h, m := vpsWith(t, rex)

	have := filepath.Join(t.TempDir(), "mine")
	gitIn(t, t.TempDir(), "clone", "--quiet", url, have)
	gitIn(t, have, "remote", "set-url", "origin", "git@work-key:acme/agentink.git")
	gitIn(t, have, "config", "ssh.variant", "simple")
	gitIn(t, have, "config", "core.sshCommand", "git-upload-pack '"+url+"' #")

	_, err := client.New(m.socket).AddHostProject(t.Context(), api.HostProjectRequest{Slug: project, Dir: have})
	must(t, err)
	h.wantEnd(h.start1(launchOf("m1", specOne, "https://github.com/acme/agentink.git")), ledger.StateDone)
}

// TestHostMission_AnotherRepositoryIsRefused: its branch would go to the project's
// GitHub, where everybody can read it.
func TestHostMission_AnotherRepositoryIsRefused(t *testing.T) {
	t.Parallel()

	rex, url := &fakeRex{}, origin(t)
	h, m := vpsWith(t, rex)

	have := filepath.Join(t.TempDir(), "mine")
	gitIn(t, t.TempDir(), "clone", "--quiet", url, have)

	_, err := client.New(m.socket).AddHostProject(t.Context(), api.HostProjectRequest{Slug: project, Dir: have})
	must(t, err)
	h.wantReason(h.start1(launchOf("m1", specOne, "https://github.com/acme/shop.git")), "another repository")

	if len(rex.requests()) != 0 {
		t.Fatal("an agent started in another project's repository")
	}
}

func TestHostMission_StopBeforeLaunch(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, _ := vpsWith(t, rex)

	h.wantEnd(h.end("m1"), ledger.StateDone)

	if last := h.waitState("m1", agentmission.MissionStatusStopped); !strings.Contains(last.Reason, "does not know") {
		t.Fatalf("reported %+v", last)
	}

	before := len(h.heard("m1"))

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	eventually(t, "the hub hears again how it is", func() bool { return len(h.heard("m1")) > before })

	if last := h.waitState("m1", agentmission.MissionStatusStopped); len(rex.requests()) != 0 {
		t.Fatalf("an agent started after the stop: %+v", last)
	}
}

func TestHostMission_UnknownProfileIsRefused(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h := startHub(t)
	dir := h.machine()
	run(t, dir, daemon.Config{Launcher: launcher(rex)}).waitLink(api.HostConnected)

	l := launchOf("m1", specOne, origin(t))
	l.Profile = "my-own"
	h.wantReason(h.start1(l), `my-own`)

	for _, made := range []string{"projects", "host/missions"} {
		if _, err := os.Stat(filepath.Join(dir, made)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s is there: %v", made, err)
		}
	}
}

func TestHostMission_RefusesWhatItCannotHold(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h := startHub(t)
	run(t, h.machine(), daemon.Config{Limit: 1, Launcher: launcher(rex)}).waitLink(api.HostConnected)

	url := origin(t)

	bad := launchOf("m0", "../../etc", url)
	h.wantReason(h.start1(bad), "not a name")

	h.wantEnd(h.start1(launchOf("m1", specOne, url)), ledger.StateDone)
	h.wantReason(h.start1(launchOf("m2", "INK-2", url)), "as many missions as it may: 1")
	h.wantReason(h.start1(launchOf("m1", specOne, url)), "there already: running")
}

func TestHostMission_RexRefusesTheLaunch(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{launchErr: errors.New("no Rex server")}
	h, _ := vpsWith(t, rex)

	url := origin(t)

	h.wantReason(h.start1(launchOf("m1", specOne, url)), "no Rex server")
	h.waitState("m1", agentmission.MissionStatusFailed)

	rex.mu.Lock()
	rex.launchErr = context.DeadlineExceeded
	rex.mu.Unlock()

	// Nobody knows if the agent runs, so nothing says that it failed.
	h.wantEnd(h.start1(launchOf("m2", specOne, url)), ledger.StateUncertain)

	if all := h.heard("m2"); all[len(all)-1].Status != agentmission.MissionStatusLaunching {
		t.Fatalf("reported %+v", all)
	}

	// Until it ends, its directory is not left to a second agent beside the first.
	h.wantReason(h.start1(launchOf("m3", "ink-1", url)), "has a mission there already")
}

func TestHostMission_EndsAsRexSays(t *testing.T) {
	t.Parallel()

	code := func(n int) *int { return &n }
	says := map[string]agentruntime.InspectResult{
		"block:ok":   {State: agentruntime.InspectExited, ExitCode: code(0)},
		"block:bad":  {State: agentruntime.InspectExited, ExitCode: code(3)},
		"block:gone": {State: agentruntime.InspectMissing},
	}

	rex, url := &fakeRex{}, origin(t)
	h := startHub(t)
	run(t, h.machine(), daemon.Config{Limit: 4, Launcher: launcher(rex)}).waitLink(api.HostConnected)

	for _, id := range []string{"ok", "bad", "gone", "mute"} {
		h.wantEnd(h.start1(launchOf(id, "", url)), ledger.StateDone)
	}

	var mute atomic.Int32

	rex.says(func(id string) (agentruntime.InspectResult, error) {
		if res, ok := says[id]; ok {
			return res, nil
		}

		mute.Add(1)

		return agentruntime.InspectResult{}, errors.New("no answer")
	})

	if got := h.waitState("ok", agentmission.MissionStatusFinished); got.ExitCode == nil || *got.ExitCode != 0 || got.Reason != "" {
		t.Errorf("ok: %+v", got)
	}

	if got := h.waitState("bad", agentmission.MissionStatusFailed); got.ExitCode == nil || *got.ExitCode != 3 {
		t.Errorf("bad: %+v", got)
	}

	if got := h.waitState("gone", agentmission.MissionStatusFailed); got.ExitCode != nil || got.Reason == "" {
		t.Errorf("gone: %+v", got)
	}

	eventually(t, "three questions without an answer", func() bool { return mute.Load() > 3 })

	if got := h.heard("mute"); got[len(got)-1].Status != agentmission.MissionStatusRunning {
		t.Errorf("a Rex that does not answer ended a mission: %+v", got)
	}
}

func TestHostMission_Input(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, _ := vpsWith(t, rex)

	input := func(id, text, key string) string {
		return h.send(&hostpb.Command{Body: &hostpb.Command_Input{Input: &hostpb.Input{MissionId: id, Text: text, Key: key}}})
	}

	h.wantReason(input("m1", "hello", ""), "does not run")
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.wantEnd(input("m1", "hello", ""), ledger.StateDone)
	h.wantEnd(input("m1", "", "esc"), ledger.StateDone)
	h.wantEnd(h.end("m1"), ledger.StateDone)
	h.wantReason(input("m1", "more", ""), "does not run")

	if want := []string{"block:m1 hello", "block:m1 key esc"}; !slices.Equal(rex.typed, want) {
		t.Fatalf("typed %v", rex.typed)
	}

	if !slices.Equal(rex.ended(), []string{"block:m1"}) {
		t.Fatalf("stopped %v", rex.ended())
	}
}

// TestHostMission_DaemonEndsWhilePreparing: no agent runs and none will, and the
// next daemon finds its missions where they were.
func TestHostMission_DaemonEndsWhilePreparing(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h := startHub(t)
	dir := h.machine()
	m := run(t, dir, daemon.Config{Launcher: launcher(rex)})
	m.waitLink(api.HostConnected)

	h.wantEnd(h.start1(launchOf("m1", "", origin(t))), ledger.StateDone)

	must(t, m.stop())

	// The daemon was killed: its last words did not get to the disk.
	path := filepath.Join(dir, "host", "missions", "m2.json")
	must(t, os.WriteFile(path, fmt.Appendf(nil, `{"id":"m2","project":%q,"status":"launching","note":"cloning","told":true}`, project), 0o600))

	run(t, dir, daemon.Config{Launcher: launcher(rex)}).waitLink(api.HostConnected)

	if got := h.waitState("m2", agentmission.MissionStatusFailed); !strings.Contains(got.Reason, "while it prepared") || got.Note != "" {
		t.Fatalf("reported %+v", got)
	}

	h.wantEnd(h.end("m1"), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusStopped)

	if !slices.Equal(rex.ended(), []string{"block:m1"}) {
		t.Fatalf("stopped %v", rex.ended())
	}
}

// gitHub serves origin over HTTP as GitHub does; a private one asks for a password.
func gitHub(t *testing.T, private bool) string {
	t.Helper()

	bare := origin(t)
	must(t, os.WriteFile(filepath.Join(bare, "git-daemon-export-ok"), nil, 0o600))

	backend := &cgi.Handler{
		Path: filepath.Join(gitIn(t, bare, "--exec-path"), "git-http-backend"),
		Env:  []string{"GIT_PROJECT_ROOT=" + filepath.Dir(bare)},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if private {
			w.Header().Set("WWW-Authenticate", `Basic realm="GitHub"`)
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	return srv.URL + "/agentink.git"
}

func TestHostMission_ClonesPublicProjectWithoutKey(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, _ := vpsWith(t, rex)

	h.wantReason(h.start1(launchOf("m1", specOne, gitHub(t, true))), "could not read Username")
	h.wantEnd(h.start1(launchOf("m2", specOne, gitHub(t, false))), ledger.StateDone)

	if _, err := os.Stat(filepath.Join(rex.requests()[0].Cwd, "README.md")); err != nil {
		t.Fatal(err)
	}
}

func TestHostActivity_DropsSessionsItDidNotStart(t *testing.T) {
	t.Parallel()

	h, m := vpsWith(t, &fakeRex{})
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)

	c, ctx := client.New(m.socket), t.Context()
	rec := func(mission string) api.MissionActivity {
		return api.MissionActivity{
			MissionID: mission, Project: "of-another", At: time.Now(), Agent: agentactivity.AgentClaude, AgentSessionID: "s1", Kind: api.ActivitySessionStart,
		}
	}

	if _, err := c.RegisterMission(ctx, api.RegisterMissionRequest{MissionID: "mine", Cwd: t.TempDir()}); err == nil {
		t.Error("a session opened by hand got a mission")
	}

	if err := c.PostActivity(ctx, rec("mine")); err == nil {
		t.Error("a session opened by hand left an entry")
	}

	if got, err := c.RegisterMission(ctx, api.RegisterMissionRequest{MissionID: "m1"}); err != nil || got.Project != project {
		t.Errorf("registered %+v, %v", got, err)
	}

	bad := rec("m1")
	bad.Kind = "of-no-kind"

	if err := c.PostActivity(ctx, bad); err == nil {
		t.Error("the hook did not hear that the hub would refuse its entry")
	}

	must(t, c.PostActivity(ctx, rec("m1")))
	eventually(t, "the entry", func() bool { return len(h.got()) > 0 })

	var got api.MissionActivity

	must(t, json.Unmarshal([]byte(h.got()[0]), &got))

	if len(h.got()) != 1 || got.MissionID != "m1" || got.Project != project || got.AgentSessionID != "s1" {
		t.Errorf("the hub got %+v", h.got())
	}
}

func TestDaemon_AddsAProject(t *testing.T) {
	t.Parallel()

	_, m := vpsWith(t, &fakeRex{})
	c, ctx, url := client.New(m.socket), t.Context(), origin(t)

	have := filepath.Join(t.TempDir(), "mine")
	gitIn(t, t.TempDir(), "clone", "--quiet", url, have)

	got, err := c.AddHostProject(ctx, api.HostProjectRequest{Slug: project, Dir: have})
	if err != nil || got.Dir != have || !got.Allowed {
		t.Fatalf("added %+v, %v", got, err)
	}

	// Half a clone of a daemon that was killed lies beside the directory.
	second := filepath.Join(filepath.Dir(have), "second")
	// Another project's, such as second-api, may be loading there at this moment.
	neighbour := filepath.Join(filepath.Dir(have), ".clone-second-api")
	must(t, os.Mkdir(neighbour, 0o700))
	must(t, os.MkdirAll(filepath.Join(filepath.Dir(have), ".clone-second", "objects"), 0o700))

	got, err = c.AddHostProject(ctx, api.HostProjectRequest{Slug: "other", Dir: second, URL: url})
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(have), ".clone-*")); len(left) != 1 || left[0] != neighbour {
		t.Errorf("half a clone stays, or a neighbour's went: %v", left)
	}

	if err != nil || got.Allowed || got.Dir != second {
		t.Fatalf("cloned %+v, %v", got, err)
	}

	all, err := c.Projects(ctx)
	if err != nil || len(all) != 2 || all[0].Slug != project || all[0].Path != have {
		t.Fatalf("projects %+v, %v", all, err)
	}
}

func TestDaemon_RefusesABadProject(t *testing.T) {
	t.Parallel()

	_, m := vpsWith(t, &fakeRex{})
	c, ctx, url := client.New(m.socket), t.Context(), origin(t)

	have := filepath.Join(t.TempDir(), "mine")
	gitIn(t, t.TempDir(), "clone", "--quiet", url, have)

	_, err := c.AddHostProject(ctx, api.HostProjectRequest{Slug: project, Dir: have})
	must(t, err)

	full := t.TempDir()
	must(t, os.WriteFile(filepath.Join(full, noteFile), []byte("x"), 0o600))

	// The same name with another provider, where the project may be private.
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	gitIn(t, t.TempDir(), "clone", "--quiet", url, elsewhere)
	gitIn(t, elsewhere, "remote", "set-url", "origin", "git@gitlab.com:acme/agentink.git")

	// A token stands where an alias would.
	token := filepath.Join(t.TempDir(), "token")
	gitIn(t, t.TempDir(), "clone", "--quiet", url, token)
	gitIn(t, token, "remote", "set-url", "origin", "https://oauth2:s3cret@gitlab.com/acme/agentink.git")

	for name, req := range map[string]api.HostProjectRequest{
		"another directory":  {Slug: project, Dir: full},
		"another repository": {Slug: "fourth", Dir: have, URL: "https://github.com/acme/shop.git"},
		"is at gitlab.com":   {Slug: "fourth", Dir: elsewhere, URL: "https://github.com/acme/agentink.git"},
		"is at gitlab.com,":  {Slug: "fourth", Dir: token, URL: "https://github.com/acme/agentink.git"},
		"no git repository":  {Slug: "third", Dir: full},
		"--url":              {Slug: "third"},
		"absolute":           {Slug: "third", Dir: "/tmp/a b", URL: url},
		"not a name":         {Slug: "../x", URL: url},
	} {
		if _, err := c.AddHostProject(ctx, req); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}

	all, err := c.Projects(ctx)
	if err != nil || len(all) != 1 || all[0].Slug != project || all[0].Path != have {
		t.Fatalf("projects %+v, %v", all, err)
	}
}
