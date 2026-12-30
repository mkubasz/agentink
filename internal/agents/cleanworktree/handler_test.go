package cleanworktree_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/agents/cleanworktree"
	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/observed"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitworktree"
)

const (
	testProject = "agentink"
	// What git ignores in the fixture's repository.
	ignoredFolder = "deps/"
	ignoredFile   = "run.log"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()

	fixed := []string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}

	out, err := exec.CommandContext(t.Context(), "git", append(fixed, args...)...).CombinedOutput() //nolint:gosec // the test's own arguments
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

func write(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

type fixture struct {
	t        *testing.T
	bus      *bus.Bus
	store    *eventlog.Store
	missions *agentmission.Missions
	mux      *http.ServeMux
	looked   []string // the directories that were there at the last look
	atLook   func()   // what else happens then
	repo     string
	mission  string
	own      gitworktree.Worktree
}

// newFixture is the slice over a real log, a repository, and a mission that works in a
// directory of its own there.
func newFixture(t *testing.T) *fixture {
	t.Helper()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	git(t, repo, "init", "-q", "-b", "main")
	write(t, filepath.Join(repo, ".gitignore"), "deps/\n*.log\n")
	write(t, filepath.Join(repo, "a.txt"), "a\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "base")

	f := &fixture{t: t, bus: bus.New(store, slog.New(slog.DiscardHandler)), store: store, missions: agentmission.NewMissions(), mux: http.NewServeMux(), repo: repo}
	f.bus.Subscribe("agents.missions", func(_ context.Context, e eventlog.Envelope) error { return f.missions.Apply(e) })

	h := cleanworktree.New(cleanworktree.Options{Bus: f.bus, Missions: f.missions, LastLook: func(_ context.Context, m api.MissionView) {
		if _, err := os.Stat(m.Cwd); err == nil {
			f.looked = append(f.looked, m.Cwd)
		}

		if f.atLook != nil {
			f.atLook()
		}
	}})
	f.mux.HandleFunc("DELETE /v1/missions/{id}/worktree", h.HandleRemove)

	f.mission = eventlog.NewID(time.Now())
	f.own = gitworktree.At(repo, f.mission)

	if err := gitworktree.Create(t.Context(), repo, f.own, git(t, repo, "rev-parse", "HEAD")); err != nil {
		t.Fatal(err)
	}

	f.start(f.mission, f.own.Dir, &agentmission.Worktree{Dir: f.own.Dir, Branch: f.own.Branch})

	return f
}

func (f *fixture) publish(id, eventType string, data any) {
	f.t.Helper()

	raw, err := json.Marshal(data)
	if err != nil {
		f.t.Fatal(err)
	}

	now := time.Now().UTC()
	if err := f.bus.Publish(context.Background(), eventlog.Envelope{
		ID: eventlog.NewID(now), Type: eventType, At: now, Project: testProject, Subject: "mission/" + id, Rev: 1, Data: raw,
	}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) start(id, cwd string, own *agentmission.Worktree) {
	f.t.Helper()

	f.publish(id, agentmission.EventMissionQueued, agentmission.QueuedData{
		MissionID: id, Project: testProject, Cwd: cwd, Profile: "claude", RuntimeKind: rex.RuntimeKindRex, Worktree: own,
	})
	f.publish(id, agentmission.EventMissionLaunching, agentmission.LaunchingData{MissionID: id, RuntimeKind: rex.RuntimeKindRex})
	f.publish(id, agentmission.EventMissionRunning, agentmission.RunningData{
		MissionID: id, RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{"rex_session": "s", "rex_block": "b-" + id},
	})
}

func (f *fixture) stop(id string, unconfirmed bool) {
	f.t.Helper()
	f.publish(id, agentmission.EventMissionStopped, agentmission.StoppedData{MissionID: id, EndUnconfirmed: unconfirmed})
}

func newEnded(t *testing.T) *fixture {
	t.Helper()

	f := newFixture(t)
	f.stop(f.mission, false)

	return f
}

// remove presses the button; query is what the owner confirmed.
func (f *fixture) remove(query string, want int, out any) {
	f.t.Helper()

	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, httptest.NewRequestWithContext(f.t.Context(), http.MethodDelete, "/v1/missions/"+f.mission+"/worktree"+query, nil))

	if rec.Code != want {
		f.t.Fatalf("status %d, want %d: %s", rec.Code, want, rec.Body)
	}

	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fixture) refused(query string) api.WorktreeRefusal {
	f.t.Helper()

	var got api.WorktreeRefusal

	f.remove(query, http.StatusConflict, &got)

	if f.gone() || f.events() != nil {
		f.t.Errorf("a refusal took the directory: gone %v, events %+v", f.gone(), f.events())
	}

	if got.Error == "" {
		f.t.Error("the refusal has no words")
	}

	return got
}

func (f *fixture) gone() bool {
	_, err := os.Lstat(f.own.Dir)

	return errors.Is(err, fs.ErrNotExist)
}

// events are the removals in the log; each is valid by the contract.
func (f *fixture) events() []agentmission.WorktreeRemovedData {
	f.t.Helper()

	var out []agentmission.WorktreeRemovedData

	if err := f.store.ReplayAll(func(e eventlog.Envelope) error {
		if e.Type != agentmission.EventMissionWorktreeRemoved {
			return nil
		}

		raw, err := json.Marshal(e)
		if err != nil {
			return err
		}

		if err := contracts.Validate(contracts.Event, raw); err != nil {
			f.t.Errorf("the event breaks the contract: %v", err)
		}

		var d agentmission.WorktreeRemovedData
		if err := json.Unmarshal(e.Data, &d); err != nil {
			return err
		}

		out = append(out, d)

		return nil
	}); err != nil {
		f.t.Fatal(err)
	}

	return out
}

func TestRemove_EndedMission(t *testing.T) {
	t.Parallel()

	f := newEnded(t)
	head := git(t, f.repo, "rev-parse", "HEAD")
	write(t, filepath.Join(f.own.Dir, ".agents", "hooks.json"), `{"`+observed.AgyHookGroup+`":{}}`) // the hub's own

	if err := gitworktree.Exclude(f.own.Dir, ".agents/hooks.json"); err != nil {
		t.Fatal(err)
	}

	var got api.MissionView

	f.remove("", http.StatusOK, &got)

	want := api.MissionWorktree{Dir: f.own.Dir, Branch: f.own.Branch, Removed: true, Commit: head}
	if got.Worktree == nil || *got.Worktree != want || !f.gone() {
		t.Errorf("worktree = %+v, gone %v, want %+v", got.Worktree, f.gone(), want)
	}

	event := agentmission.WorktreeRemovedData{MissionID: f.mission, Dir: f.own.Dir, Branch: f.own.Branch, BranchDeleted: true, Commit: head}
	if events := f.events(); !reflect.DeepEqual(events, []agentmission.WorktreeRemovedData{event}) {
		t.Errorf("events = %+v, want %+v", events, event)
	}

	if !reflect.DeepEqual(f.looked, []string{f.own.Dir}) {
		t.Errorf("looked at %v, want one last look while the files were there", f.looked)
	}

	f.remove("", http.StatusOK, &got) // pressed twice

	if len(f.events()) != 1 || !got.Worktree.Removed {
		t.Errorf("a second press: %+v, %d events", got.Worktree, len(f.events()))
	}
}

func TestRemove_WorkInIt(t *testing.T) {
	t.Parallel()

	f := newEnded(t)
	write(t, filepath.Join(f.own.Dir, "b.txt"), "b\n")
	git(t, f.own.Dir, "add", "b.txt")
	git(t, f.own.Dir, "commit", "-q", "-m", "b")
	write(t, filepath.Join(f.own.Dir, "a.txt"), "changed\n")
	write(t, filepath.Join(f.own.Dir, "c.txt"), "new\n")
	write(t, filepath.Join(f.own.Dir, ignoredFile), "ignored\n")

	want := []api.WorktreeReason{
		{Reason: agentmission.KeptForUncommitted, Count: 1}, {Reason: agentmission.KeptForUntracked, Count: 1}, {Reason: agentmission.KeptForUnmerged, Count: 1},
	}

	for _, query := range []string{"", "?ignored=ok"} {
		if got := f.refused(query); !reflect.DeepEqual(got.Reasons, want) || got.Ignored != nil {
			t.Errorf("%q: %+v, want only %+v", query, got, want)
		}
	}
}

func TestRemove_AgentMayStillRun(t *testing.T) {
	t.Parallel()

	f := newFixture(t)

	if got := f.refused("").Reasons; !reflect.DeepEqual(got, []api.WorktreeReason{{Reason: agentmission.KeptForLiveMission, MissionID: f.mission}}) {
		t.Errorf("a live mission: %+v", got)
	}

	f.stop(f.mission, true)

	if got := f.refused("").Reasons; !reflect.DeepEqual(got, []api.WorktreeReason{{Reason: agentmission.KeptForUnconfirmedEnd, MissionID: f.mission}}) {
		t.Errorf("an end that nobody confirmed: %+v", got)
	}

	f.publish(f.mission, agentmission.EventMissionEndConfirmed, agentmission.EndConfirmedData{MissionID: f.mission, By: agentmission.EndConfirmedByOwner})

	guest := eventlog.NewID(time.Now())
	f.start(guest, filepath.Join(f.own.Dir, "sub"), nil)

	if got := f.refused("").Reasons; !reflect.DeepEqual(got, []api.WorktreeReason{{Reason: agentmission.KeptForLiveMission, MissionID: guest}}) {
		t.Errorf("another mission in the directory: %+v", got)
	}

	f.stop(guest, false)
	f.start(eventlog.NewID(time.Now()), f.repo, nil) // in the project's own folder
	f.remove("", http.StatusOK, nil)
}

// The owner agrees to the files that they saw, not to those that came later.
func TestRemove_IgnoredFilesNeedTheOwnersWord(t *testing.T) {
	t.Parallel()

	f := newEnded(t)
	write(t, filepath.Join(f.own.Dir, "deps", "x.txt"), "x\n")

	for _, step := range []struct {
		name, query, add string
		want             []string
	}{
		{name: "a word before the list", query: "?ignored=ok", want: []string{ignoredFolder}},
		{name: "a file came since", query: "?ignored=ok", add: ignoredFile, want: []string{ignoredFolder, ignoredFile}},
		{name: "no word", want: []string{ignoredFolder, ignoredFile}},
		{name: "another word", query: "?ignored=yes", want: []string{ignoredFolder, ignoredFile}},
	} {
		if step.add != "" {
			write(t, filepath.Join(f.own.Dir, step.add), "later\n")
		}

		if got := f.refused(step.query); !reflect.DeepEqual(got.Ignored, step.want) || got.Reasons != nil {
			t.Errorf("%s: %+v, want the list %v", step.name, got, step.want)
		}
	}

	f.remove("?ignored=ok", http.StatusOK, nil)

	if !f.gone() {
		t.Error("the directory is still there")
	}
}

// An answer that did not name the files is no list that the owner has seen.
func TestRemove_IgnoredFilesThatNoAnswerNamed(t *testing.T) {
	t.Parallel()

	f := newEnded(t)
	write(t, filepath.Join(f.own.Dir, "deps", "x.txt"), "x\n")
	f.refused("")

	write(t, filepath.Join(f.own.Dir, ignoredFile), "later\n")
	write(t, filepath.Join(f.own.Dir, "new.txt"), "untracked\n")

	if got := f.refused("?ignored=ok"); got.Ignored != nil || len(got.Reasons) != 1 {
		t.Fatalf("refusal = %+v, want only the untracked file", got)
	}

	if err := os.Remove(filepath.Join(f.own.Dir, "new.txt")); err != nil {
		t.Fatal(err)
	}

	if got := f.refused("?ignored=ok"); !reflect.DeepEqual(got.Ignored, []string{ignoredFolder, ignoredFile}) {
		t.Errorf("refusal = %+v, want the list with the new file", got)
	}
}

// Git has forgotten the directory, so the mission has none, whatever still lies there.
func TestRemove_Leftovers(t *testing.T) {
	t.Parallel()

	f := newEnded(t)
	around := filepath.Dir(f.own.Dir)

	if err := os.Chmod(around, 0o500); err != nil { //nolint:gosec // nothing can be deleted from it
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.Chmod(around, 0o700) }) //nolint:gosec // the test's own folder

	for range 2 { // the second press changes nothing
		var got api.MissionView

		f.remove("", http.StatusOK, &got)

		if !got.Worktree.Removed || !got.Worktree.Leftovers {
			t.Errorf("worktree = %+v, want it removed with leftovers", got.Worktree)
		}
	}

	if got := f.events(); len(got) != 1 || !got[0].Leftovers || !got[0].BranchDeleted {
		t.Errorf("events = %+v, want one with leftovers", got)
	}
}

// A hooks file that somebody else wrote, or changed, is theirs.
func TestRemove_HooksOfOthersCount(t *testing.T) {
	t.Parallel()

	f := newEnded(t)
	write(t, filepath.Join(f.own.Dir, ".agents", "hooks.json"), `{"`+observed.AgyHookGroup+`":{},"mine":{}}`)

	if err := gitworktree.Exclude(f.own.Dir, ".agents/hooks.json"); err != nil {
		t.Fatal(err)
	}

	if got := f.refused(""); !reflect.DeepEqual(got.Ignored, []string{".agents/hooks.json"}) {
		t.Errorf("refusal = %+v, want the hooks file listed", got)
	}
}

func TestRemove_GitRefuses(t *testing.T) {
	t.Parallel()

	f := newEnded(t)
	git(t, f.repo, "worktree", "lock", "--reason", "KEPT BY HAND", f.own.Dir)

	got := f.refused("").Reasons
	if len(got) != 1 || got[0].Reason != agentmission.KeptByGit || !strings.Contains(got[0].Detail, "KEPT BY HAND") {
		t.Errorf("reasons = %+v, want git's own words", got)
	}
}

// What a person removed by hand is only written down.
func TestRemove_AlreadyGone(t *testing.T) {
	t.Parallel()

	f := newEnded(t)
	head := git(t, f.repo, "rev-parse", "HEAD")

	if err := os.RemoveAll(f.own.Dir); err != nil {
		t.Fatal(err)
	}

	var got api.MissionView

	f.remove("", http.StatusOK, &got)

	if !got.Worktree.Removed || got.Worktree.Commit != head || strings.Contains(git(t, f.repo, "worktree", "list"), f.mission) {
		t.Errorf("worktree = %+v, git remembers %s", got.Worktree, git(t, f.repo, "worktree", "list"))
	}
}

// The owner who closes the page does not leave a directory half removed, or one that
// is gone and nobody wrote down.
func TestRemove_OwnerLeavesThePage(t *testing.T) {
	t.Parallel()

	f := newEnded(t)

	ctx, leave := context.WithCancel(t.Context())
	f.atLook = leave
	f.mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodDelete, "/v1/missions/"+f.mission+"/worktree", nil))

	if !f.gone() || len(f.events()) != 1 {
		t.Errorf("gone %v with %d events, want the removal finished and written down", f.gone(), len(f.events()))
	}
}

// Git may take longer for a large directory than the hub gives an answer.
func TestRemove_AnswersAfterALongRemoval(t *testing.T) {
	t.Parallel()

	f := newEnded(t)

	srv := httptest.NewUnstartedServer(f.mux)
	srv.Config.WriteTimeout = time.Millisecond
	srv.Start()
	t.Cleanup(srv.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodDelete, srv.URL+"/v1/missions/"+f.mission+"/worktree", nil)
	if err != nil {
		t.Fatal(err)
	}

	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("no answer: %v; the directory is gone: %v", err, f.gone())
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK || !f.gone() {
		t.Errorf("status %d, gone %v, want the removal and its answer", res.StatusCode, f.gone())
	}
}

// A mission that is being reopened or ended keeps its files.
func TestRemove_WaitsForAReopen(t *testing.T) {
	t.Parallel()

	f := newEnded(t)

	release, err := f.missions.Claim(t.Context(), f.mission)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()

	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodDelete, "/v1/missions/"+f.mission+"/worktree", nil))

	if rec.Code == http.StatusOK || f.gone() || f.looked != nil {
		t.Errorf("status %d, gone %v, want nothing done while the mission is reopened", rec.Code, f.gone())
	}

	release()
	f.remove("", http.StatusOK, nil)
}

func TestRemove_NothingToRemove(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.mission = eventlog.NewID(time.Now())
	f.remove("", http.StatusNotFound, nil)

	f.start(f.mission, f.repo, nil)
	f.stop(f.mission, false)
	f.remove("", http.StatusNotFound, nil)

	if _, err := os.Stat(filepath.Join(f.repo, "a.txt")); err != nil {
		t.Errorf("the project's folder: %v", err)
	}
}

func TestRemove_KeptForQueuedDependent(t *testing.T) {
	t.Parallel()

	f := newEnded(t)
	dep := eventlog.NewID(time.Now())
	f.publish(dep, agentmission.EventMissionQueued, agentmission.QueuedData{
		MissionID: dep, Project: testProject, Cwd: f.repo, Profile: "claude", RuntimeKind: rex.RuntimeKindRex,
		DependsOn: []string{f.mission},
	})

	if got := f.refused("").Reasons; !reflect.DeepEqual(got, []api.WorktreeReason{{Reason: agentmission.KeptForDependent, MissionID: dep}}) {
		t.Fatalf("queued dependent refusal = %+v, want KeptForDependent(%s)", got, dep)
	}

	// Launching dependent still holds the parent worktree.
	f.publish(dep, agentmission.EventMissionLaunching, agentmission.LaunchingData{MissionID: dep, RuntimeKind: rex.RuntimeKindRex})

	if got := f.refused("").Reasons; !reflect.DeepEqual(got, []api.WorktreeReason{{Reason: agentmission.KeptForDependent, MissionID: dep}}) {
		t.Fatalf("launching dependent refusal = %+v, want KeptForDependent(%s)", got, dep)
	}

	// Once dependent is running (its own worktree already created), parent worktree can be removed.
	f.publish(dep, agentmission.EventMissionRunning, agentmission.RunningData{MissionID: dep, RuntimeKind: rex.RuntimeKindRex})
	f.remove("", http.StatusOK, nil)

	if !f.gone() {
		t.Fatalf("parent worktree was not removed after dependent started running")
	}
}
