package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// changesStage is a mission that started an hour ago in a repository whose
// commits, saves and shell commands the test dates in seconds after that.
type changesStage struct {
	sinceRepo

	a     *app.App
	data  string // the hub's data folder
	id    string
	began time.Time
	calls int
}

const (
	stageStart = 0.0
	stageEnd   = 1000.0
	atStart    = "start" // the side a test compares with
)

// newChangesStage commits a file for each of names, "one\n" in it, before the
// mission starts; before runs just ahead of the start.
func newChangesStage(t *testing.T, before func(s *changesStage), names ...string) *changesStage {
	t.Helper()

	data := t.TempDir()

	s := &changesStage{sinceRepo: newSinceRepo(t), a: openChangesApp(t, data), data: data, began: time.Now().Add(-time.Hour).UTC().Truncate(time.Second)}
	for _, name := range names {
		s.save(name, "one\n", -600)
	}

	s.commit(s.at(-600), "before the mission")

	if before != nil {
		before(s)
	}

	reg, _ := json.Marshal(api.RegisterProjectRequest{Slug: changesProject, Name: changesProject, Path: s.dir})
	doJSONRequest(t, s.a.Handler(), http.MethodPost, "/v1/projects", string(reg), http.StatusCreated, nil)

	s.id = s.launch(s.dir)

	return s
}

func (s *changesStage) at(sec float64) time.Time {
	return s.began.Add(time.Duration(sec * float64(time.Second)))
}

func (s *changesStage) event(id, eventType string, sec float64, data any) eventlog.Envelope {
	s.t.Helper()

	raw, err := json.Marshal(data)
	if err != nil {
		s.t.Fatal(err)
	}

	e := eventlog.Envelope{
		ID: eventlog.NewID(s.at(sec)), Type: eventType, At: s.at(sec), Project: changesProject, Subject: "mission/" + id, Rev: 1, Data: raw,
	}
	if err := s.a.Bus().Publish(context.Background(), e); err != nil {
		s.t.Fatal(err)
	}

	return e
}

// launch starts a mission in cwd and waits for the first look at its folder.
func (s *changesStage) launch(cwd string) string {
	s.t.Helper()

	return s.launchAt(cwd, s.head())
}

func (s *changesStage) launchAt(cwd, start string) string {
	s.t.Helper()

	id := eventlog.NewID(s.at(stageStart))
	s.event(id, agentsdomain.EventMissionQueued, stageStart-1, agentsdomain.MissionQueuedData{
		MissionID: id, Project: changesProject, Cwd: cwd, Profile: testCLIClaude, RuntimeKind: agentsdomain.RuntimeKindRex,
	})
	s.looked(id, agentsdomain.EventMissionLaunching, stageStart, agentsdomain.MissionLaunchingData{
		MissionID: id, RuntimeKind: agentsdomain.RuntimeKindRex, StartCommit: start,
	})

	return id
}

// finish ends the mission with the folder where it is.
func (s *changesStage) finish(sec float64) {
	s.t.Helper()
	s.looked(s.id, agentsdomain.EventMissionFinished, sec, agentsdomain.MissionFinishedData{
		MissionID: s.id, EndState: agentsdomain.EndState{EndCommit: s.git(s.at(sec), "rev-parse", "HEAD")},
	})
}

// record is where the hub keeps what a mission changed.
func (s *changesStage) record(id string) string {
	return filepath.Join(s.data, "activity", id, "changes.json")
}

// looked publishes an event that makes the hub look at the mission's folder, and waits
// for that look. The hub gives up one that takes over two seconds, with a mark in the
// record or with none: then the test has it look again.
func (s *changesStage) looked(id, eventType string, sec float64, data any) {
	s.t.Helper()

	const mark = `,"incomplete":true`

	said, asked := s.event(id, eventType, sec, data), time.Now()

	for deadline := asked.Add(time.Minute); ; time.Sleep(5 * time.Millisecond) {
		incomplete := slices.Contains(missionChanges(s.t, s.a, id).Notes, "incomplete")
		raw, err := os.ReadFile(s.record(id))

		gaveUp := strings.Contains(string(raw), mark)
		if err == nil && !gaveUp && !incomplete {
			return
		}

		if time.Now().After(deadline) {
			s.t.Fatal("the hub kept no record of the mission's folder")
		}

		if gaveUp {
			err = os.WriteFile(s.record(id), []byte(strings.Replace(string(raw), mark, "", 1)), 0o600) //nolint:gosec // a file of the test
			if err != nil {
				s.t.Fatal(err)
			}
		} else if err == nil || time.Since(asked) < 3*time.Second {
			continue
		}

		if err := s.a.LookAgain(s.t.Context(), said); err != nil {
			s.t.Fatal(err)
		}

		asked = time.Now()
	}
}

func (s *changesStage) save(name, body string, sec float64) {
	s.t.Helper()
	s.write(name, body)

	if err := os.Chtimes(filepath.Join(s.dir, filepath.FromSlash(name)), s.at(sec), s.at(sec)); err != nil {
		s.t.Fatal(err)
	}
}

// shell is a command of the mission that starts at sec and runs for two seconds.
func (s *changesStage) shell(id, command string, sec float64, work func(sec float64)) {
	s.t.Helper()
	s.calls++

	call := fmt.Sprintf("call%d", s.calls)
	input, _ := json.Marshal(map[string]string{"command": command})
	post := func(kind string, sec float64) {
		body, _ := json.Marshal(api.MissionActivity{
			At: s.at(sec), MissionID: id, Project: changesProject, Agent: testCLIClaude, Kind: kind, Tool: "Bash",
			ToolCallID: call, Input: &api.ClippedText{Text: string(input)},
		})
		doJSONRequest(s.t, s.a.Handler(), http.MethodPost, "/v1/missions/"+id+"/activity", string(body), http.StatusAccepted, nil)
	}

	post(api.ActivityToolStart, sec)
	work(sec + 1)
	post(api.ActivityToolEnd, sec+2)
}

// does is a shell command of the stage's mission that writes the files and
// commits them.
func (s *changesStage) does(sec float64, body string, names ...string) string {
	s.t.Helper()
	s.shell(s.id, "gen && git commit -am work", sec, func(sec float64) { s.commits(sec, body, names...) })

	return s.head()
}

// commits writes the files and commits them, by nobody the hub knows.
func (s *changesStage) commits(sec float64, body string, names ...string) string {
	s.t.Helper()

	for _, name := range names {
		s.save(name, body, sec)
	}

	s.git(s.at(sec), append([]string{"add", "--"}, names...)...)
	s.git(s.at(sec), append([]string{"commit", "-qm", "work", "--"}, names...)...)

	return s.head()
}

// row is one file of a list: its lines, its group with the reason or the
// evidence, its marks and its two sides, by the name the test gave a commit.
func (s *changesStage) row(f api.MissionChangedFile, names map[string]string) string {
	name := func(commit, none string) string {
		switch {
		case commit == "":
			return none
		case names[commit] != "":
			return names[commit]
		default:
			return "?" + commit
		}
	}

	group := f.Group
	if why := f.Why + strings.Join(slices.Sorted(slices.Values(f.Evidence)), ","); why != "" {
		group += "(" + why + ")"
	}

	if f.Shared {
		group += " shared"
	}

	if f.ChangedAfterEnd {
		group += " changed"
	}

	if f.Branch != "" {
		group += " on " + f.Branch
	}

	return fmt.Sprintf("%s %s +%d -%d %s %s..%s", f.Path, f.Status, f.Additions, f.Deletions, group, name(f.Base, "none"), name(f.At, "disk"))
}

func (s *changesStage) want(when string, names map[string]string, want ...string) api.MissionChangesResponse {
	s.t.Helper()

	resp := missionChanges(s.t, s.a, s.id)

	got := []string{}
	for _, f := range resp.Files {
		got = append(got, s.row(f, names))
	}

	if !slices.Equal(got, want) {
		s.t.Errorf("%s:\n got %s\nwant %s", when, strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}

	return resp
}

func (s *changesStage) head() string {
	s.t.Helper()

	return s.git(s.began, "rev-parse", "HEAD")
}

// read asks for a file of the list the way the panel does.
func (s *changesStage) read(f api.MissionChangedFile, status int) api.FileContentResponse {
	s.t.Helper()

	query := url.Values{"path": {filepath.Join(s.dir, f.Path)}, missionKind: {s.id}}
	for key, value := range map[string]string{"base": f.Base, "at": f.At} {
		if value != "" {
			query.Set(key, value)
		}
	}

	var content api.FileContentResponse

	into := any(&content)
	if status != http.StatusOK {
		into = nil
	}

	doJSONRequest(s.t, s.a.Handler(), http.MethodGet, "/v1/files/content?"+query.Encode(), "", status, into)

	return content
}

func TestMissionChanges_GroupsWithReasons(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, func(s *changesStage) { s.save("draft.md", "mine\n", -60) }, "a.go", "a.css", "b.go", "d.go", "e.go", "both.go")
	start := s.head()
	names := map[string]string{start: atStart}

	s.does(10, "one\ntwo\n", "a.go", "new.go")
	s.shell(s.id, "sed -i s/one/two/ a.css", 20, func(sec float64) { s.save("a.css", "two\n", sec) })
	s.save("b.go", "one\nowner\n", 30)

	other := s.launch(s.dir)
	s.shell(other, "gen d.go", 40, func(sec float64) { s.save("d.go", "one\nother\n", sec) })
	s.shell(s.id, "gen both.go", 50, func(sec float64) {
		s.shell(other, "gen both.go", 50, func(float64) { s.save("both.go", "one\nwho\n", sec) })
	})

	want := []string{
		"a.css modified +1 -1 mission(mtime) start..disk",
		"a.go modified +1 -0 mission(commit,mtime) start..disk",
		"new.go added +2 -0 mission(commit,mtime) none..disk",
		"b.go modified +1 -0 other(unknown) start..disk",
		"both.go modified +1 -0 other(unknown) start..disk",
		"d.go modified +1 -0 other(mission:" + other + ") start..disk",
		"draft.md added +1 -0 before none..disk",
	}

	// What was there before is nobody's work here: the totals leave it out.
	resp := s.want("before the owner's commit", names, want...)
	if resp.StartCommit != start || resp.Notes != nil || resp.AgentFiles != 3 || resp.Additions != 7 || resp.Deletions != 1 {
		t.Errorf("resp = %+v, want start %s, no notes, 3 files of the mission, +7 -1", resp, start)
	}

	// Who commits a file by hand says nothing about who wrote it.
	s.git(s.at(60), "commit", "-qm", "the owner's", "--", "a.css", "b.go")
	s.want("after the owner's commit", names, want...)

	// A file two sides changed is the mission's, and says so.
	s.save("a.go", "one\ntwo\nowner\n", 70)

	want[1] = "a.go modified +2 -0 mission(commit,mtime) shared start..disk"
	s.want("after the owner's save", names, want...)
}

func TestMissionChanges_FolderChangesItsBranch(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, func(s *changesStage) {
		s.git(s.began, "branch", "-M", "main")
		s.commits(-500, "main only\n", "released.go")
		s.git(s.began, "switch", "-qc", "develop", "HEAD~1")
		s.commits(-400, "develop only\n", "planned.go")
	}, "a.go", "b.go", "c.go")
	start := s.head()
	s.does(10, "one\ntwo\n", "a.go")

	// The mission moves to main, which does not have its start.
	s.git(s.at(20), "switch", "-q", "main")
	onMain := s.head()
	s.does(30, "one\nthree\n", "b.go")
	s.save("c.go", "one\nowner\n", 40)

	// Nothing that came with main alone is listed, and each file is compared
	// with what its change was made on.
	names := map[string]string{start: atStart, onMain: "main", s.git(s.began, "rev-parse", "develop"): "develop", s.head(): "head"}
	resp := s.want("on main", names,
		"a.go modified +1 -0 mission(commit) on develop start..develop",
		"b.go modified +1 -0 mission(commit,mtime) main..disk",
		"c.go modified +1 -0 other(unknown) head..disk",
	)

	if got := s.read(resp.Files[0], http.StatusOK); got.Content != "one\ntwo\n" || got.Original != "one\n" || !got.HasDiff || got.RelPath != "a.go" {
		t.Errorf("a.go = %+v, want the version of develop beside the one of the start", got)
	}

	// The branch is deleted, and the mission's only commit of the file with it.
	s.git(s.at(50), "branch", "-qD", "develop")
	s.finish(stageEnd)

	for _, f := range missionChanges(t, s.a, s.id).Files {
		if f.Path == "a.go" {
			t.Errorf("a.go = %+v, want it gone with its only commit", f)
		}
	}
}

// Each version of a file left on another branch has its own name, so what was
// viewed is viewed no more once it changed.
func TestMissionChanges_VersionsLeftOnABranch(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, func(s *changesStage) { s.git(s.began, "branch", "-M", "main") }, "a.go")
	seen := map[string]int{}

	s.git(s.at(1), "branch", "side")

	for i, body := range []string{"side\n", "side again\n", ""} {
		sec := float64(10 * (i + 1))
		s.shell(s.id, "git switch side && gen && git commit -am work && git switch main", sec, func(sec float64) {
			s.git(s.at(sec), "switch", "-q", "side")

			if body != "" {
				s.commits(sec, body, "a.go", "new.go")
			}

			s.git(s.at(sec), "commit", "-q", "--allow-empty", "-m", "empty")
			s.git(s.at(sec), "switch", "-q", "main")
		})

		for _, f := range missionChanges(t, s.a, s.id).Files {
			if f.SHA256 == "" || f.Branch != "side" {
				t.Errorf("%s = %+v, want its content named, on side", f.Path, f)
			}

			seen[f.Path+" "+f.SHA256]++
		}
	}

	if len(seen) != 4 {
		t.Errorf("contents = %v, want two of each file: the third commit changed nothing", seen)
	}
}

func TestMissionChanges_RewrittenCommits(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, nil, "a.go", "b.go")
	start := s.head()
	s.does(10, "one\ntwo\n", "a.go")
	s.does(20, "one\ntwo\n", "b.go")
	s.want("before", map[string]string{start: atStart},
		"a.go modified +1 -0 mission(commit,mtime) start..disk", "b.go modified +1 -0 mission(commit,mtime) start..disk")

	// Somebody else's commit goes under the mission's two.
	s.git(s.at(30), "switch", "-qc", "upstream", start)
	base := s.commits(30, "theirs\n", "theirs.go")
	s.git(s.at(30), "switch", "-q", "-")
	s.shell(s.id, "git rebase upstream", 40, func(sec float64) { s.git(s.at(sec), "rebase", "-q", "upstream") })

	s.want("after the rebase", map[string]string{start: atStart, base: "base"},
		"a.go modified +1 -0 mission(commit,mtime) start..disk",
		"b.go modified +1 -0 mission(commit,mtime) start..disk",
		"theirs.go added +1 -0 other(commit_outside) none..disk",
	)

	// It also amends its last commit back to what was there: no change is left.
	s.shell(s.id, "git commit --amend", 50, func(sec float64) {
		s.save("b.go", "one\n", sec)
		s.git(s.at(sec), "add", "b.go")
		s.git(s.at(sec), "commit", "-q", "--amend", "--allow-empty", "-m", "nothing")
	})
	s.want("after the amend", map[string]string{start: atStart},
		"a.go modified +1 -0 mission(commit,mtime) start..disk", "theirs.go added +1 -0 other(commit_outside) none..disk")

	// Nor of a file that a later commit puts back.
	s.does(60, "one\n", "a.go")
	s.want("after the revert", nil, "theirs.go added +1 -0 other(commit_outside) none..disk")
}

func TestMissionChanges_AfterTheEnd(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, nil, "a.go", "b.go", "c.go", "d.go", "gone.go")
	start := s.head()
	s.does(10, "one\ntwo\n", "a.go")
	s.shell(s.id, "gen", 20, func(sec float64) {
		s.save("b.go", "one\ntwo\n", sec)
		s.save("c.go", "one\ntwo\n", sec)
		s.save("new.go", "new\n", sec)
		s.git(s.at(sec), "rm", "-q", "gone.go")
	})

	names := map[string]string{start: atStart, s.head(): "end"}
	s.finish(100.0004567) // the log keeps milliseconds

	want := []string{
		"a.go modified +1 -0 mission(commit,mtime) start..end",
		"b.go modified +1 -0 mission(mtime) start..disk",
		"c.go modified +1 -0 mission(mtime) start..disk",
		"new.go added +1 -0 mission(mtime) none..disk",
		"gone.go deleted +0 -1 other(unknown) start..disk",
	}
	before := s.want("at the end", names, want...)

	// The owner goes on in the same folder.
	s.commits(200, "one\ntwo\nowner\n", "a.go")
	s.commits(210, "one\ntwo\n", "c.go")
	s.commits(220, "one\nowner\n", "d.go")
	s.save("b.go", "one\ntwo\nowner\n", 230)
	s.save("new.go", "new\n", 240) // the same content again

	want[1] = "b.go modified +2 -0 mission(mtime) changed start..disk"
	after := s.want("after the owner's work", names, want...)

	if got := s.read(after.Files[0], http.StatusOK); got.Content != "one\ntwo\n" || got.Original != "one\n" {
		t.Errorf("a.go = %+v, want it as the mission left it", got)
	}

	for i, moved := range []bool{false, true, false, false, false} {
		if (before.Files[i].SHA256 != after.Files[i].SHA256) != moved {
			t.Errorf("%s went from %q to %q, want another content: %v", after.Files[i].Path, before.Files[i].SHA256, after.Files[i].SHA256, moved)
		}
	}

	if err := s.a.Close(); err != nil {
		t.Fatal(err)
	}

	s.a = openChangesApp(t, s.data)
	s.want("after a restart of the hub", names, want...)

	// The owner takes b.go back. It is still what the mission left, no longer there.
	s.save("b.go", "one\n", 250)

	want[1] = "b.go modified +0 -0 mission(mtime) changed start..disk"
	s.want("after the owner took it back", names, want...)

	// The folder goes to a branch that shares nothing with the mission's.
	s.git(s.at(260), "checkout", "-q", "--orphan", "elsewhere")
	s.want("after the owner changed the branch", names, want...)
}

func TestMissionChanges_ReopenedMission(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, nil, "a.go", "b.go", "c.go")
	names := map[string]string{s.head(): atStart}
	s.does(10, "one\ntwo\n", "a.go")
	s.finish(100)
	s.commits(200, "one\nowner\n", "b.go")

	s.event(s.id, agentsdomain.EventMissionReopened, 300, agentsdomain.MissionReopenedData{MissionID: s.id})
	s.does(310, "one\ntwo\n", "c.go")
	s.want("after the reopen", names,
		"a.go modified +1 -0 mission(commit,mtime) start..disk",
		"c.go modified +1 -0 mission(commit,mtime) start..disk",
		"b.go modified +1 -0 other(unknown) start..disk",
	)
}

// A mission that was stopped in the queue starts when it is reopened.
func TestMissionChanges_ReopenedAfterAStopInTheQueue(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, nil, "a.go", "b.go", "c.go")
	s.finish(5)

	s.id = eventlog.NewID(s.at(10))
	s.event(s.id, agentsdomain.EventMissionQueued, 10, agentsdomain.MissionQueuedData{
		MissionID: s.id, Project: changesProject, Cwd: s.dir, Profile: testCLIClaude, RuntimeKind: agentsdomain.RuntimeKindRex,
	})
	s.event(s.id, agentsdomain.EventMissionStopped, 20, agentsdomain.MissionStoppedData{MissionID: s.id})
	s.commits(30, "one\nowner\n", "b.go")
	s.save("c.go", "one\nowner\n", 40)

	start := s.head()
	s.looked(s.id, agentsdomain.EventMissionReopened, 100, agentsdomain.MissionReopenedData{
		MissionID: s.id, StartCommit: start, StartDirty: 1, Reason: agentsdomain.ReopenedByOwner,
	})

	s.does(110, "one\ntwo\n", "a.go")
	s.want("after the reopen", map[string]string{start: atStart},
		"a.go modified +1 -0 mission(commit,mtime) start..disk",
		"c.go modified +1 -0 before start..disk",
	)
}

func TestMissionChanges_FirstCommitOfTheRepository(t *testing.T) {
	t.Parallel()

	data := t.TempDir()
	s := &changesStage{sinceRepo: newSinceRepo(t), a: openChangesApp(t, data), data: data, began: time.Now().Add(-time.Hour).UTC().Truncate(time.Second)}

	reg, _ := json.Marshal(api.RegisterProjectRequest{Slug: changesProject, Name: changesProject, Path: s.dir})
	doJSONRequest(t, s.a.Handler(), http.MethodPost, "/v1/projects", string(reg), http.StatusCreated, nil)

	s.id = s.launchAt(s.dir, "")
	s.shell(s.id, "gen", 5, func(sec float64) {
		s.save("staged.go", "one\n", sec)
		s.git(s.at(sec), "add", "staged.go")
		s.save("new.go", "one\ntwo\n", sec)
	})
	s.want("with no commit", nil, "new.go added +2 -0 mission(mtime) none..disk", "staged.go added +1 -0 mission(mtime) none..disk")

	s.does(10, "one\n", "staged.go", "new.go")
	resp := s.want("after the first one", nil,
		"new.go added +1 -0 mission(commit,mtime) none..disk", "staged.go added +1 -0 mission(commit,mtime) none..disk")

	if resp.StartCommit != "" || resp.Notes != nil {
		t.Errorf("resp = %+v, want no start and no note", resp)
	}
}

func TestMissionChanges_NotesOfWhatIsMissing(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, nil, "a.go", "b.go")
	names := map[string]string{s.head(): "head"}

	// A mission from before the hub kept where one starts.
	old := startChangesMission(t, s.a, s.dir, "a.go")
	begun, _ := json.Marshal(api.MissionActivity{
		At: time.Now().UTC(), MissionID: old, Project: changesProject, Agent: testCLIClaude,
		Kind: api.ActivityToolStart, Tool: "Write", Input: &api.ClippedText{Text: `{"file_path":"b.go"}`}, // and nothing says that it wrote
	})
	doJSONRequest(t, s.a.Handler(), http.MethodPost, "/v1/missions/"+old+"/activity", string(begun), http.StatusAccepted, nil)
	s.save("a.go", "one\ntwo\n", 10)
	s.save("b.go", "one\ntwo\n", 10)

	s.id = old
	if resp := s.want("no start", names,
		"a.go modified +1 -0 mission(hook) none..disk", "b.go modified +1 -0 other(unknown) none..disk"); !slices.Equal(resp.Notes, []string{"no_start"}) {
		t.Errorf("notes = %q, want no_start", resp.Notes)
	}

	// The start went away with a rewrite of the history.
	s.id = s.launchAt(s.dir, strings.Repeat("ab", 20))
	names[s.commits(20, "one\ntwo\n", "a.go")] = "new head"

	if resp := s.want("the start is gone", names, "b.go modified +1 -0 other(unknown) new head..disk"); !slices.Equal(resp.Notes, []string{"base_gone"}) || resp.StartCommit != "" {
		t.Errorf("notes = %q, start = %q, want base_gone and no start", resp.Notes, resp.StartCommit)
	}
}

// The owner may delete what the hub kept about a mission. Its list then names
// nobody, and still opens every file it lists.
func TestMissionChanges_ActivityDeleted(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, nil, "a.go")
	start := s.head()
	names := map[string]string{start: atStart, s.does(10, "one\ntwo\n", "a.go"): "end"}
	s.finish(100)
	doJSONRequest(t, s.a.Handler(), http.MethodDelete, "/v1/missions/"+s.id+"/activity", "", http.StatusNoContent, nil)

	resp := s.want("with the activity deleted", names, "a.go modified +1 -0 other(unknown) start..end")
	if !slices.Equal(resp.Notes, []string{"incomplete"}) {
		t.Errorf("notes = %q, want incomplete", resp.Notes)
	}

	if got := s.read(resp.Files[0], http.StatusOK); got.Content != "one\ntwo\n" || got.Original != "one\n" {
		t.Errorf("a.go = %+v, want both its sides", got)
	}
}

func TestMissionChanges_MissionInASubfolder(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, nil, "sub/a.go", "sub/[id].go", "top.go")
	start := s.head()
	s.id = s.launchAt(filepath.Join(s.dir, "sub"), start)
	s.does(10, "one\ntwo\n", "sub/a.go", "sub/[id].go", "top.go")

	s.want("in sub", map[string]string{start: atStart},
		"sub/[id].go modified +1 -0 mission(commit,mtime) start..disk", "sub/a.go modified +1 -0 mission(commit,mtime) start..disk")
}

func TestMissionChanges_ReadsOnlyTheCommitItNames(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, nil, "a.go", "b.go")
	start := s.head()
	s.does(10, "one\ntwo\n", "a.go")
	s.does(20, strings.Repeat("x", 2<<20)+"\n", "big.txt")
	s.does(30, "\x00\x01", "app.bin")
	s.finish(100)

	files := map[string]api.MissionChangedFile{}
	for _, f := range missionChanges(t, s.a, s.id).Files {
		files[f.Path] = f
	}

	a := files["a.go"]
	s.read(a, http.StatusOK)
	s.read(files["big.txt"], http.StatusRequestEntityTooLarge)
	s.read(files["app.bin"], http.StatusUnsupportedMediaType)

	for what, change := range map[string]func(f *api.MissionChangedFile){
		"another commit":       func(f *api.MissionChangedFile) { f.At = start },
		"a file not listed":    func(f *api.MissionChangedFile) { f.Path = "b.go" },
		"a path out of there":  func(f *api.MissionChangedFile) { f.Path = "../a.go" },
		"a name of a commit":   func(f *api.MissionChangedFile) { f.At = "main" },
		"an option for git":    func(f *api.MissionChangedFile) { f.At = "--textconv" },
		"an old side not hash": func(f *api.MissionChangedFile) { f.Base = "HEAD~1" },
	} {
		asked := a
		change(&asked)

		t.Log(what)
		s.read(asked, http.StatusBadRequest)
	}

	// Without its old side a file reads as unchanged, so a read that failed says so.
	b := api.MissionChangedFile{Path: "b.go", Base: strings.Repeat("ab", 20)}
	s.read(b, http.StatusInternalServerError)

	s.save("big.txt", "new\n", 200)

	b.Path, b.Base = "big.txt", start
	if got := s.read(b, http.StatusOK); got.HasDiff || got.Content != "new\n" {
		t.Errorf("a file its old side did not have = %+v, want it with no old side", got)
	}

	s.id = "nobody"
	s.read(a, http.StatusBadRequest)
}
