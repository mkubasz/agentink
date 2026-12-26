package recordchanges_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/telemetry"
	"github.com/mkubasz/agentink/internal/agents/recordchanges"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	mine   = "01MAEXPTCEW8VQENTWPM2P8PA0"
	theirs = "01MAEXPVCYGMW4YR154C5PXSX0"
	bash   = "Bash"
	group  = telemetry.ChangeGroupMission
	other  = "other unknown"
)

// stage plays missions in real folders on a clock of its own: times are seconds
// after the start of the first one.
type stage struct {
	t        *testing.T
	repo     string
	start    time.Time
	clock    atomic.Pointer[time.Time]
	missions *mission.Missions
	activity *activitylog.Store
	h        *recordchanges.Handler
	calls    int
	asked    func(api.MissionView) // runs when the hub asks for a mission's folder
}

func newStage(t *testing.T) *stage {
	t.Helper()

	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	s := &stage{
		t: t, repo: repo, start: time.Now().Add(-time.Hour).UTC().Truncate(time.Second),
		missions: mission.NewMissions(), activity: activitylog.New(t.TempDir()),
	}
	s.clock.Store(&s.start)
	s.h = s.open()

	s.git(repo, -100, "init", "-q", "-b", "main")
	s.write("a.go", "a\n", -100)
	s.commitAs(repo, "start", -100)

	return s
}

func (s *stage) open() *recordchanges.Handler {
	h := recordchanges.New(recordchanges.Options{
		Activity: s.activity, Missions: s.missions, Now: func() time.Time { return *s.clock.Load() },
		Workdir: func(m api.MissionView) (string, bool) {
			if s.asked != nil {
				s.asked(m)
			}

			dir, err := filepath.EvalSymlinks(m.Cwd)

			return dir, err == nil
		},
	})
	s.t.Cleanup(h.Close)

	return h
}

// settle waits for the looks that were queued.
func (s *stage) settle() {
	s.h.Close()
	s.h = s.open()
}

func (s *stage) at(sec float64) time.Time {
	return s.start.Add(time.Duration(sec * float64(time.Second)))
}

// tick moves the clock.
func (s *stage) tick(sec float64) time.Time {
	now := s.at(sec)
	s.clock.Store(&now)

	return now
}

func (s *stage) git(dir string, sec float64, args ...string) string {
	s.t.Helper()

	cmd := exec.CommandContext(s.t.Context(), "git", append([]string{"-C", dir, "-c", "user.email=t@example.invalid", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...) //nolint:gosec // test-only git on a temp repo
	when := fmt.Sprintf("%d +0000", s.at(sec).Unix())
	cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+when, "GIT_AUTHOR_DATE="+when)

	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %v: %v: %s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

func (s *stage) commitAs(dir, msg string, sec float64, flags ...string) string {
	s.t.Helper()
	s.git(dir, sec, "add", "-A")
	s.git(dir, sec, append([]string{"commit", "-qm", msg}, flags...)...)

	return s.git(dir, sec, "rev-parse", "HEAD")
}

func (s *stage) write(name, body string, sec float64) {
	s.t.Helper()
	s.writeIn(s.repo, name, body, sec)
}

func (s *stage) writeIn(dir, name, body string, sec float64) {
	s.t.Helper()

	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		s.t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		s.t.Fatal(err)
	}

	if err := os.Chtimes(path, s.at(sec), s.at(sec)); err != nil {
		s.t.Fatal(err)
	}
}

func (s *stage) event(id, eventType string, sec float64, data any) {
	s.t.Helper()

	raw, err := json.Marshal(data)
	if err != nil {
		s.t.Fatal(err)
	}

	now := s.tick(sec)
	e := eventlog.Envelope{ID: eventlog.NewID(now), Type: eventType, At: now, Project: "p", Subject: "mission/" + id, Rev: 1, Data: raw}

	if err := errors.Join(s.missions.Apply(e), s.h.HandleEvent(s.t.Context(), e)); err != nil {
		s.t.Fatal(err)
	}
}

func (s *stage) launch(id, cwd string, sec float64) {
	s.t.Helper()

	head := s.git(cwd, sec, "rev-parse", "HEAD")
	s.event(id, mission.EventMissionQueued, sec-1, mission.MissionQueuedData{MissionID: id, Project: "p", Cwd: cwd, Profile: "claude"})
	s.event(id, mission.EventMissionLaunching, sec, mission.MissionLaunchingData{MissionID: id, StartCommit: head})
	s.event(id, mission.EventMissionRunning, sec+0.1, mission.MissionRunningData{MissionID: id})
	s.settle()
}

func (s *stage) finish(id string, sec float64) {
	s.t.Helper()
	s.event(id, mission.EventMissionFinished, sec, mission.MissionFinishedData{MissionID: id})
	s.settle()
}

func (s *stage) record(id, kind, tool string, sec float64, input map[string]string) {
	s.t.Helper()

	raw, err := json.Marshal(input)
	if err != nil {
		s.t.Fatal(err)
	}

	if _, err := s.activity.Append(api.MissionActivity{
		MissionID: id, Kind: kind, Tool: tool, ToolCallID: fmt.Sprintf("call%d", s.calls), At: s.at(sec), Input: &api.ClippedText{Text: string(raw)},
	}); err != nil {
		s.t.Fatal(err)
	}
}

func command(line string) map[string]string { return map[string]string{"command": line} }

// shell is a command of a mission that runs for a second and does work.
func (s *stage) shell(id, line string, sec float64, work func(sec float64)) {
	s.t.Helper()

	s.calls++
	s.record(id, api.ActivityToolStart, bash, sec, command(line))
	work(sec + 0.5)
	s.record(id, api.ActivityToolEnd, bash, sec+1, command(line))
	s.tick(sec + 1)
}

func (s *stage) current(id string) telemetry.ChangeLog {
	s.t.Helper()

	view, _ := s.missions.Get(id)

	log, err := s.h.Current(s.t.Context(), view)
	if err != nil {
		s.t.Fatal(err)
	}

	return log
}

// readsMeanwhile has somebody read the record of a mission, and lets them be done when
// the test says so.
func (s *stage) readsMeanwhile(id string) (done func()) {
	s.t.Helper()

	reading, gate := make(chan struct{}), make(chan struct{})
	first := sync.OnceFunc(func() {
		close(reading)
		<-gate
	})
	s.asked = func(api.MissionView) { first() }

	var read sync.WaitGroup

	view, _ := s.missions.Get(id)

	read.Go(func() { _, _ = s.h.Current(context.Background(), view) })
	<-reading

	return func() {
		close(gate)
		read.Wait()
	}
}

// kept is the record as it lies on disk.
func (s *stage) kept(id string) string {
	s.t.Helper()

	raw, err := os.ReadFile(filepath.Join(s.activity.Root(), id, "changes.json")) //nolint:gosec // a file of the test
	if err != nil {
		s.t.Fatal(err)
	}

	return string(raw)
}

// want compares the whole list with "path: group why".
func (s *stage) want(when, id string, want ...string) {
	s.t.Helper()

	log := s.current(id)

	var got []string

	for _, path := range log.Listed() {
		g, why := log.Group(path)
		got = append(got, strings.TrimSpace(path+": "+g+" "+why))
	}

	if !slices.Equal(got, want) {
		s.t.Errorf("%s: changes = %q, want %q", when, got, want)
	}
}

func TestRecord_FromTheStartToTheEnd(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.write("before.txt", "x\n", -50)
	s.launch(mine, s.repo, 0)
	s.want("at the start", mine, "before.txt: before")

	s.shell(mine, "printf b > b.go && git add b.go && git commit -m b", 10, func(sec float64) {
		s.write("b.go", "b\n", sec)
		s.git(s.repo, sec, "add", "b.go")
		s.git(s.repo, sec, "commit", "-qm", "b")
	})
	s.shell(mine, "sed -i '' s/a/z/ a.go", 20, func(sec float64) { s.write("a.go", "z\n", sec) })
	s.write("owner.txt", "x\n", 30)
	s.want("during a turn", mine, "a.go: "+group, "b.go: "+group, "before.txt: before", "owner.txt: "+other)

	s.tick(40)
	s.h.TurnEnded(mine)
	s.settle()

	// The owner commits everything by hand: the mission keeps its file.
	s.commitAs(s.repo, "all", 50)
	s.tick(51)
	s.want("after the owner's commit", mine, "a.go: "+group, "b.go: "+group, "before.txt: other commit_outside", "owner.txt: "+other)

	s.write("last.go", "x\n", 55)
	s.finish(mine, 60)

	list := []string{"a.go: " + group, "b.go: " + group, "before.txt: other commit_outside", "last.go: " + other, "owner.txt: " + other}
	s.want("at the end", mine, list...)

	// What happens later is not the mission's.
	s.write("a.go", "later\n", 70)
	s.write("later.go", "x\n", 70)
	s.commitAs(s.repo, "later", 80)

	kept := s.kept(mine)

	s.tick(90)
	s.h.TurnEnded(mine) // a hook that came late
	s.settle()
	s.want("later", mine, list...)

	if now := s.kept(mine); now != kept {
		t.Errorf("a look after the end changed the record:\n%s\n%s", kept, now)
	}

	// A reopened mission goes on from its old start.
	s.event(mine, mission.EventMissionReopened, 100, mission.MissionReopenedData{MissionID: mine})
	s.shell(mine, "touch again.go", 110, func(sec float64) { s.write("again.go", "x\n", sec) })
	s.want("reopened", mine, "a.go: "+group, "again.go: "+group, "b.go: "+group, "before.txt: other commit_outside",
		"last.go: "+other, "later.go: "+other, "owner.txt: "+other)
	s.finish(mine, 120)

	if log := s.current(mine); log.EndedAt == nil || !log.EndedAt.Equal(s.at(120)) || log.Incomplete {
		t.Errorf("the second end = %v, incomplete %v, want its own time and a whole record", log.EndedAt, log.Incomplete)
	}
}

// A mission in a worktree commits to the same repository, but changes nothing in
// the folder of the other.
func TestRecord_MissionInAnotherWorktree(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	tree := filepath.Join(t.TempDir(), "tree")
	s.git(s.repo, -50, "worktree", "add", "-q", "-b", "side", tree)
	s.launch(mine, s.repo, 0)
	s.launch(theirs, tree, 1)

	s.shell(theirs, "git commit -am side", 10, func(sec float64) {
		s.writeIn(tree, "side.go", "x\n", sec)
		s.commitAs(tree, "side", sec)
	})
	s.want("the other mission's folder", theirs, "side.go: "+group)
	s.want("this mission's folder", mine)

	// Once its branch is merged here, the file is here and is still theirs.
	s.git(s.repo, 30, "merge", "-q", "--no-ff", "-m", "merge", "side")
	s.tick(31)
	s.want("after the merge", mine, "side.go: other mission:"+theirs)
}

// launchOwn starts a mission in a directory of its own, which nobody has made yet.
func (s *stage) launchOwn(id, tree, head string) {
	s.t.Helper()
	s.event(id, mission.EventMissionQueued, -1, mission.MissionQueuedData{
		MissionID: id, Project: "p", Cwd: tree, Profile: "claude", Worktree: &mission.MissionWorktree{Dir: tree, Branch: "own"},
	})
	s.event(id, mission.EventMissionLaunching, 0, mission.MissionLaunchingData{MissionID: id, StartCommit: head})
}

// The hub makes a mission's own directory after the event that starts it: there is
// nothing to look at yet, and nothing that was there before.
func TestRecord_OwnDirectoryIsMadeAfterTheStart(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	tree := filepath.Join(s.repo, "trees", mine)
	head := s.git(s.repo, -50, "rev-parse", "HEAD")

	s.launchOwn(mine, tree, head)
	s.settle()

	// Git writes the files first and lists them in its index last.
	s.git(s.repo, 1, "worktree", "add", "-q", "--no-checkout", "-b", "own", tree, head)
	s.want("while it is made", mine)
	s.git(tree, 2, "reset", "-q", "--hard")

	s.event(mine, mission.EventMissionRunning, 3, mission.MissionRunningData{MissionID: mine})
	s.want("made", mine)
	s.shell(mine, "gen b.go", 10, func(sec float64) { s.writeIn(tree, "b.go", "b\n", sec) })
	s.writeIn(tree, "c.go", "c\n", 15) // while no command runs
	s.finish(mine, 20)
	s.want("at the end", mine, "b.go: "+group, "c.go: "+group)

	if log := s.current(mine); log.Incomplete || log.Before == nil {
		t.Errorf("incomplete = %v, before = %v, want a whole record from the start", log.Incomplete, log.Before)
	}
}

// The owner may stop a mission while git still writes its directory. The files that are
// not there yet are not files that it deleted.
func TestRecord_StoppedWhileItsDirectoryIsMade(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	tree := filepath.Join(s.repo, "trees", mine)
	head := s.git(s.repo, -50, "rev-parse", "HEAD")

	s.launchOwn(mine, tree, head)
	s.event(mine, mission.EventMissionStopped, 1, mission.MissionStoppedData{MissionID: mine, EndUnconfirmed: true})
	s.settle()
	s.want("before git began", mine)

	s.git(s.repo, 1, "worktree", "add", "-q", "--no-checkout", "--lock", "--reason", "initializing", "-b", "own", tree, head)
	s.want("while it is made", mine)

	s.git(tree, 2, "reset", "-q", "--hard")
	s.git(s.repo, 2, "worktree", "unlock", tree)
	s.event(mine, mission.EventMissionEndConfirmed, 3, mission.MissionEndConfirmedData{MissionID: mine, By: mission.EndConfirmedByRex})
	s.want("made", mine)

	if log := s.current(mine); log.Incomplete {
		t.Error("the record counts as incomplete")
	}
}

// A directory that is not there is still to come only when the agent never started.
func TestUnmade_StoppedMission(t *testing.T) {
	t.Parallel()

	view := api.MissionView{
		Status: mission.MissionStatusStopped, EndUnconfirmed: true, Worktree: &api.MissionWorktree{Dir: filepath.Join(t.TempDir(), "gone")},
	}
	if !recordchanges.Unmade(view) {
		t.Error("stopped before its agent started: want unmade")
	}

	view.Handle = map[string]string{"rex_block": "b1"}
	if recordchanges.Unmade(view) {
		t.Error("its agent had started there, and somebody removed the directory: want made")
	}
}

func TestRecord_CommitOnABranchTheFolderLeft(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.launch(mine, s.repo, 0)
	s.shell(mine, "git switch -c side && git commit -am side && git switch main", 10, func(sec float64) {
		s.git(s.repo, sec, "switch", "-qc", "side")
		s.write("side.go", "x\n", sec)
		s.commitAs(s.repo, "side", sec)
		s.git(s.repo, sec, "switch", "-q", "main")
	})
	// A stash is a commit too, on no branch.
	s.shell(mine, "sed -i '' s/a/z/ a.go && git stash && git commit --allow-empty -m x", 20, func(sec float64) {
		s.write("a.go", "stashed\n", sec)
		s.git(s.repo, sec, "stash", "-q")
	})

	s.want("back on main", mine, "side.go: "+group)
}

// As "head" does where names differ in case only.
func TestRecord_FileNamedHead(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.write("HEAD", "x\n", -5)
	s.commitAs(s.repo, "a file named HEAD", -5)
	s.launch(mine, s.repo, 0)
	s.shell(mine, "git commit -am mine", 10, func(sec float64) {
		s.write("mine.go", "x\n", sec)
		s.commitAs(s.repo, "mine", sec)
	})

	s.want("with a file named HEAD", mine, "mine.go: "+group)
}

// A branch without a commit has no history to ask about.
func TestRecord_BranchWithoutACommit(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.launch(mine, s.repo, 0)
	s.shell(mine, "git commit -am mine", 10, func(sec float64) {
		s.write("mine.go", "x\n", sec)
		s.commitAs(s.repo, "mine", sec)
	})
	s.git(s.repo, 20, "checkout", "-q", "--orphan", "empty")
	s.git(s.repo, 20, "rm", "-rqf", ".")
	s.write("new.go", "x\n", 21)
	s.tick(30)

	s.want("on a branch without a commit", mine, "mine.go: "+group, "new.go: "+other)
}

// A look that runs out of time names nobody: without the other missions the file
// would look like this one's.
func TestRecord_NoTimeToFindTheOtherMissions(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.launch(mine, s.repo, 0)
	s.launch(theirs, s.repo, 1)
	s.shell(mine, "make", 10, func(sec float64) {
		s.shell(theirs, "make", 10, func(float64) { s.write("both.go", "x\n", sec) })
	})
	s.settle() // the folders are found again

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	view, _ := s.missions.Get(mine)
	s.asked = func(m api.MissionView) {
		if m.MissionID == theirs {
			cancel()
		}
	}

	if _, err := s.h.Current(ctx, view); !errors.Is(err, context.Canceled) {
		t.Errorf("a look cut short = %v, want %v", err, context.Canceled)
	}

	s.asked = nil
	s.want("with time enough", mine, "both.go: "+other)
}

// A command may write its file while the hub looks: it still runs when the look is
// over.
func TestRecord_CommandWritesDuringTheLook(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.launch(mine, s.repo, 0)
	s.launch(theirs, s.repo, 1)
	s.record(mine, api.ActivityToolStart, bash, 10, command("make"))
	s.tick(20)
	s.settle() // the folders are found again

	s.write("late.go", "x\n", 22)
	s.asked = func(m api.MissionView) {
		if m.MissionID == theirs { // the files are read by now
			s.tick(23)
		}
	}
	s.want("written during the look", mine, "late.go: "+group)
}

// The mission works in a subfolder and names it through a link.
func TestRecord_SubfolderBehindALink(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.write("sub/x.go", "x\n", -50)
	s.commitAs(s.repo, "sub", -50)

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(s.repo, link); err != nil {
		t.Fatal(err)
	}

	s.launch(mine, filepath.Join(link, "sub"), 0)
	s.record(mine, api.ActivityToolStart, "Edit", 10, map[string]string{"file_path": filepath.Join(link, "sub", "x.go")})
	s.write("sub/x.go", "y\n", 10)
	s.write("a.go", "outside\n", 10)
	s.record(mine, api.ActivityToolEnd, "Edit", 11, map[string]string{"file_path": filepath.Join(link, "sub", "x.go")})
	s.tick(12)
	s.want("in the subfolder", mine, "sub/x.go: "+group)
}

func TestRecord_MissionWithoutARecord(t *testing.T) {
	t.Parallel()

	s := newStage(t)

	// One that an older hub launched has no recorded start, also when it ends now.
	s.event(mine, mission.EventMissionQueued, -1, mission.MissionQueuedData{MissionID: mine, Project: "p", Cwd: s.repo, Profile: "claude"})
	s.write("a.go", "z\n", 10)
	s.tick(20)
	s.h.TurnEnded(mine)
	s.finish(mine, 30)

	view, _ := s.missions.Get(mine)
	if _, err := s.h.Current(t.Context(), view); !errors.Is(err, recordchanges.ErrNoRecord) {
		t.Errorf("a mission with no start: %v, want ErrNoRecord", err)
	}

	// One whose record was deleted is read as it is, and nothing is written for it.
	s.launch(theirs, s.repo, 40)
	s.record(theirs, api.ActivityTurnEnd, "", 41, nil)

	if err := s.activity.Delete(theirs); err != nil {
		t.Fatal(err)
	}

	if log := s.current(theirs); !log.Incomplete || log.Before != nil {
		t.Errorf("a deleted record reads as whole: %+v", log)
	}

	if _, err := os.Stat(filepath.Join(s.activity.Root(), theirs)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("reading made the record again: %v", err)
	}
}

// Once the activity is deleted, what it said is forgotten, also when the agent has
// written more by the next look.
func TestRecord_ActivityDeletedWhileTheMissionRuns(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.launch(mine, s.repo, 0)
	s.shell(mine, "make", 10, func(sec float64) { s.write("old.go", "x\n", sec) })
	s.want("before", mine, "old.go: "+group)

	if err := s.activity.Delete(mine); err != nil {
		t.Fatal(err)
	}

	s.shell(mine, "make "+strings.Repeat("x", 2000), 20, func(sec float64) { s.write("new.go", "x\n", sec) })
	s.want("after", mine, "new.go: "+group, "old.go: "+other)
}

// A mission that was stopped takes its running command with it.
func TestRecord_CommandOfAStoppedMission(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.launch(mine, s.repo, 0)
	s.launch(theirs, s.repo, 1)
	s.record(theirs, api.ActivityToolStart, bash, 10, command("make"))
	s.event(theirs, mission.EventMissionStopped, 12, mission.MissionStoppedData{MissionID: theirs})
	s.settle()
	s.shell(mine, "make", 20, func(sec float64) { s.write("a.go", "x\n", sec) })
	s.want("after the stop", mine, "a.go: "+group)
}

// A permission that waited when its mission was stopped holds nobody back, whose
// ever the file is.
func TestRecord_PermissionOfAStoppedMission(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.launch(mine, s.repo, 0)
	s.launch(theirs, s.repo, 1)
	s.shell(theirs, "make", 5, func(sec float64) { s.write("theirs.go", "x\n", sec) })
	s.want("before", theirs, "theirs.go: "+group)
	s.want("before", mine, "theirs.go: other mission:"+theirs)
	s.record(theirs, api.ActivityToolStart, bash, 10, command("make"))
	s.record(theirs, api.ActivityPermissionRequest, bash, 10.1, nil)
	s.shell(mine, "make", 20, func(sec float64) { s.write("a.go", "x\n", sec) })
	s.write("theirs.go", "the owner's\n", 25)
	s.tick(26)
	s.want("while it waits", mine, "a.go: "+other, "theirs.go: other mission:"+theirs)

	s.event(theirs, mission.EventMissionStopped, 30, mission.MissionStoppedData{MissionID: theirs})
	s.settle()
	s.want("after the stop", mine, "a.go: "+group, "theirs.go: other mission:"+theirs)

	if got := s.current(theirs).Paths["theirs.go"]; !got.IsShared() {
		t.Errorf("theirs.go = %+v, want it shared with whoever saved it last", got)
	}
}

// What the owner saves between a stop and a reopen is not the work of the command
// that the stop cut off. A hub that started again in between knows it from the
// agent's new session.
func TestRecord_CommandCutOffBeforeAReopen(t *testing.T) {
	t.Parallel()

	for _, restarted := range []bool{false, true} {
		s := newStage(t)
		s.launch(mine, s.repo, 0)
		s.record(mine, api.ActivityToolStart, bash, 10, command("make"))
		s.write("cut.go", "x\n", 10)
		s.event(mine, mission.EventMissionStopped, 12, mission.MissionStoppedData{MissionID: mine})
		s.want("after the stop", mine, "cut.go: "+group)
		s.write("owner.go", "x\n", 20)
		s.event(mine, mission.EventMissionReopened, 30, mission.MissionReopenedData{MissionID: mine})

		if restarted {
			s.settle()
			s.record(mine, api.ActivitySessionStart, "", 31, nil)
		}

		s.tick(40)
		s.want(fmt.Sprintf("after the reopen, restarted=%v", restarted), mine, "cut.go: "+group, "owner.go: "+other)
	}
}

// An agent works on in a mission that the hub holds for ended, and another mission
// looks at the folder meanwhile: what the first one writes is still its own.
func TestRecord_AgentOutlivesItsMission(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.launch(mine, s.repo, 0)
	s.launch(theirs, s.repo, 1)
	s.finish(theirs, 10)
	s.calls++
	s.record(theirs, api.ActivityToolStart, bash, 20, command("make"))
	s.write("early.go", "x\n", 25)
	s.tick(30)
	s.want("during", mine, "early.go: other mission:"+theirs)

	s.shell(mine, "make", 40, func(sec float64) { s.write("both.go", "x\n", sec) })
	s.want("while both run", mine, "both.go: "+other, "early.go: other mission:"+theirs)

	s.calls--
	s.record(theirs, api.ActivityToolEnd, bash, 60, command("make"))
	s.write("late.go", "x\n", 55)
	s.tick(70)
	s.want("after", mine, "both.go: "+other, "early.go: other mission:"+theirs, "late.go: other mission:"+theirs)
}

// The owner deletes the timeline while the hub looks at the folder: the record
// that the look began with does not come back.
func TestRecord_DeletedDuringALook(t *testing.T) {
	t.Parallel()

	for name, look := range map[string]func(s *stage){
		"a reader's": func(s *stage) { s.current(mine) },
		"the hub's":  func(s *stage) { s.h.TurnEnded(mine); s.settle() },
	} {
		s := newStage(t)
		s.launch(mine, s.repo, 0)
		s.shell(mine, "make", 10, func(sec float64) { s.write("a.go", "x\n", sec) })
		s.want("before", mine, "a.go: "+group)
		s.settle()

		remove := sync.OnceFunc(func() {
			if err := s.activity.Delete(mine); err != nil {
				t.Error(err)
			}
		})
		s.asked = func(api.MissionView) { remove() }
		look(s)

		if log := s.current(mine); !log.Incomplete {
			t.Errorf("%s look: record = %+v, want a new one that says evidence may be missing", name, log)
		}

		s.want("after "+name+" look", mine, "a.go: "+other)
	}
}

// The worker's look keeps its own time while a reader has the folder.
func TestRecord_WaitsForAReader(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := newStage(t)
		s.launch(mine, s.repo, 0)
		s.launch(theirs, s.repo, 1)
		s.shell(mine, "make", 10, func(sec float64) { s.write("a.go", "x\n", sec) })
		s.settle()

		reading, gate := make(chan struct{}), make(chan struct{})
		first := sync.OnceFunc(func() {
			close(reading)
			<-gate
		})
		s.asked = func(api.MissionView) { first() }

		var read sync.WaitGroup

		read.Go(func() {
			view, _ := s.missions.Get(theirs)
			_, _ = s.h.Current(t.Context(), view)
		})

		<-reading
		s.h.TurnEnded(mine)
		time.Sleep(time.Minute)
		close(gate)
		read.Wait()
		s.settle()

		if got := s.kept(mine); !strings.Contains(got, "a.go") {
			t.Errorf("record = %s, want the look that waited for the reader", got)
		}
	})
}

// A reader whose turn does not come gets the record as the last look left it.
func TestRecord_ReaderWithoutItsTurn(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.launch(mine, s.repo, 0)
	s.launch(theirs, s.repo, 1)
	s.shell(mine, "make", 10, func(sec float64) { s.write("a.go", "x\n", sec) })
	s.h.TurnEnded(mine)
	s.settle()

	view, _ := s.missions.Get(mine)
	defer s.readsMeanwhile(theirs)()

	soon, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	log, err := s.h.Current(soon, view)
	if _, listed := log.Paths["a.go"]; err == nil || !listed {
		t.Errorf("while another one reads = %+v, %v, want the last look and an error", log.Paths, err)
	}

	if _, err := s.h.Current(soon, api.MissionView{MissionID: "01MAEXPWCW68ACJNPWZXA2CWA6"}); !errors.Is(err, recordchanges.ErrNoRecord) {
		t.Errorf("a mission without a record = %v, want %v", err, recordchanges.ErrNoRecord)
	}
}

// Nothing more comes into the record of an ended mission: it is whole also for a
// reader whose turn did not come.
func TestRecord_ReaderOfAnEndedMission(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.launch(mine, s.repo, 0)
	s.launch(theirs, s.repo, 1)
	s.shell(mine, "make", 10, func(sec float64) { s.write("a.go", "x\n", sec) })
	s.finish(mine, 20)
	s.settle()

	view, _ := s.missions.Get(mine)
	defer s.readsMeanwhile(theirs)()

	over, cancel := context.WithCancel(t.Context())
	cancel()

	log, err := s.h.Current(over, view)
	if _, listed := log.Paths["a.go"]; err != nil || !listed {
		t.Errorf("record = %+v, %v, want it whole", log.Paths, err)
	}
}

// A look that fails neither stops the hub nor passes for a whole record.
func TestRecord_FailedLookIsMarked(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.launch(mine, s.repo, 0)

	git := filepath.Join(s.repo, ".git")
	if err := os.Rename(git, git+".away"); err != nil {
		t.Fatal(err)
	}

	s.h.TurnEnded(mine)
	s.settle()

	if err := os.Rename(git+".away", git); err != nil {
		t.Fatal(err)
	}

	s.write("a.go", "z\n", 10)
	s.tick(20)

	if log := s.current(mine); !log.Incomplete || !slices.Equal(log.Listed(), []string{"a.go"}) {
		t.Errorf("after a failed look: incomplete %v, listed %v, want true and a.go", log.Incomplete, log.Listed())
	}
}

// A mission that ends while the hub cannot look is looked at later, as of its end.
func TestRecord_LookAfterTheEnd(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.launch(mine, s.repo, 0)
	s.shell(mine, "touch b.go", 10, func(sec float64) { s.write("b.go", "b\n", sec) })
	s.h.Close()
	s.event(mine, mission.EventMissionFinished, 60, mission.MissionFinishedData{MissionID: mine})

	s.write("later.go", "x\n", 70)
	s.commitAs(s.repo, "later", 70)
	s.tick(80)
	s.h = s.open()

	// The commit is later than the end, so b.go is no longer a change of its time.
	s.want("after the end", mine)

	if log := s.current(mine); log.EndedAt == nil || !log.EndedAt.Equal(s.at(60)) {
		t.Errorf("ended at %v, want the mission's end", log.EndedAt)
	}
}

// The commit the mission started from is not its change, even one of that second.
func TestRecord_StartCommitOfTheSameSecond(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.write("just.go", "x\n", 0.1)
	s.commitAs(s.repo, "just before", 0.1)
	s.launch(mine, s.repo, 0.5)
	s.want("at the start", mine)
}

// Only missions of the same folder can have written in it, and only those of the
// same repository can have committed to it.
func TestRecord_CompanyIsOfTheSamePlace(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	tree := filepath.Join(t.TempDir(), "tree")
	s.git(s.repo, -50, "worktree", "add", "-q", "-b", "side", tree)

	elsewhere := t.TempDir()
	s.git(elsewhere, -50, "init", "-q")
	s.commitAs(elsewhere, "start", -50, "--allow-empty")

	const third = "01MAEXPWCW68ACJNPWZXA2CWA6"

	s.launch(mine, s.repo, 0)
	s.launch(theirs, tree, 1)
	s.launch(third, elsewhere, 2)

	s.shell(theirs, "make", 10, func(float64) {})
	s.shell(mine, "touch a.txt", 10, func(sec float64) { s.write("a.txt", "x\n", sec) })
	s.want("while a mission of another worktree ran a command", mine, "a.txt: "+group)

	s.shell(third, "git commit -am x", 20, func(float64) {})
	s.shell(mine, "git add -A && git commit -m a", 20, func(sec float64) { s.commitAs(s.repo, "a", sec) })
	s.want("while a mission of another repository committed", mine, "a.txt: "+group)

	if p := s.current(mine).Paths["a.txt"]; !slices.Contains(p.Evidence, telemetry.EvidenceCommit) {
		t.Errorf("evidence = %v, want the commit too", p.Evidence)
	}
}

// Over the limit new files go first: a build writes them by the thousand.
func TestRecord_Limits(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.write("z.go", "z\n", -50)
	s.commitAs(s.repo, "z", -50)
	s.launch(mine, s.repo, 0)

	s.shell(mine, "touch zz.txt", 5, func(sec float64) { s.write("zz.txt", "x", sec) })
	s.want("before the build", mine, "zz.txt: "+group)

	for i := range 2001 {
		s.write(fmt.Sprintf("many/%04d", i), "x", 8)
	}

	s.shell(mine, "echo x > z.go", 10, func(sec float64) { s.write("z.go", "x\n", sec) })

	log := s.current(mine)
	if !log.Truncated || len(log.Listed()) != 2000 {
		t.Errorf("listed %d paths, truncated %v, want 2000 and true", len(log.Listed()), log.Truncated)
	}

	for _, path := range []string{"z.go", "zz.txt"} {
		if !log.Paths[path].Listed {
			t.Errorf("%s was dropped before the new files", path)
		}
	}
}

// A file too big to read is known by its size and time.
func TestRecord_BigFile(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.launch(mine, s.repo, 0)
	s.shell(mine, "mkfile 33m big", 10, func(sec float64) {
		s.write("big", "", sec)

		if err := errors.Join(os.Truncate(filepath.Join(s.repo, "big"), 33<<20), os.Chtimes(filepath.Join(s.repo, "big"), s.at(sec), s.at(sec))); err != nil {
			t.Fatal(err)
		}
	})
	s.want("with a big file", mine, "big: "+group)

	if log := s.current(mine); !log.Truncated || !strings.HasPrefix(log.Paths["big"].SHA256, "stat:") {
		t.Errorf("truncated %v, content %q, want true and its size and time", log.Truncated, log.Paths["big"].SHA256)
	}
}

func TestClose_EndsTheQueuedLooksAndTakesNoMore(t *testing.T) {
	t.Parallel()

	s := newStage(t)
	s.launch(mine, s.repo, 0)
	s.write("a.go", "z\n", 10)
	s.tick(20)
	s.h.TurnEnded(mine)
	s.h.Close()
	s.h.Close()
	s.h.TurnEnded(mine)

	var log telemetry.ChangeLog
	if _, err := s.activity.LoadBeside(mine, "changes.json", &log); err != nil || !slices.Equal(log.Listed(), []string{"a.go"}) {
		t.Errorf("the record after Close = %v, %v, want a.go", log.Listed(), err)
	}

	if err := s.h.HandleEvent(context.Background(), eventlog.Envelope{Subject: "mission/unknown"}); err != nil {
		t.Error(err)
	}
}
