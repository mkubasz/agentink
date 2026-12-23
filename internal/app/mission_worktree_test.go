package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitworktree"
)

// What the agent of these tests finds, leaves, and where.
const (
	textBefore = "one\n"
	textAfter  = "one\ntwo\n"
	atEnd      = "end"
	corePath   = "core"
)

const noteDirGone = "dir_gone"

// inWorktree is a mission of the stage's project in a directory of its own: what the
// stage writes and commits from here on lies there.
func (s *changesStage) inWorktree() *changesStage {
	s.t.Helper()

	id, start := eventlog.NewID(s.at(stageStart)), s.head()

	// As the hub knows the project: with its links resolved.
	root, err := filepath.EvalSymlinks(s.dir)
	if err != nil {
		s.t.Fatal(err)
	}

	w := gitworktree.At(root, id)

	s.event(id, agentsdomain.EventMissionQueued, stageStart-1, agentsdomain.MissionQueuedData{
		MissionID: id, Project: changesProject, Cwd: w.Dir, Profile: testCLIClaude, RuntimeKind: agentsdomain.RuntimeKindRex,
		Worktree: &agentsdomain.MissionWorktree{Dir: w.Dir, Branch: w.Branch},
	})
	s.looked(id, agentsdomain.EventMissionLaunching, stageStart, agentsdomain.MissionLaunchingData{
		MissionID: id, RuntimeKind: agentsdomain.RuntimeKindRex, StartCommit: start,
	})

	// The hub makes it once it has said that the mission starts.
	if err := gitworktree.Create(s.t.Context(), root, w, start); err != nil {
		s.t.Fatal(err)
	}

	s.looked(id, agentsdomain.EventMissionRunning, stageStart, agentsdomain.MissionRunningData{MissionID: id})

	own := *s
	own.dir, own.id = w.Dir, id

	return &own
}

// removeWorktree presses the button in the panel.
func (s *changesStage) removeWorktree(remote string, want int) {
	s.t.Helper()

	req := httptest.NewRequestWithContext(s.t.Context(), http.MethodDelete, "http://127.0.0.1:8090/v1/missions/"+s.id+"/worktree", nil)
	req.RemoteAddr = remote
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	s.a.WebHandler().ServeHTTP(rec, req)

	if rec.Code != want {
		s.t.Fatalf("status %d, want %d: %s", rec.Code, want, rec.Body)
	}
}

func (s *changesStage) wantNotes(resp api.MissionChangesResponse, want ...string) {
	s.t.Helper()

	if !slices.Equal(resp.Notes, want) || resp.Root != s.dir {
		s.t.Errorf("notes %v in %s, want %v in %s", resp.Notes, resp.Root, want, s.dir)
	}
}

// The mission's work stays readable from its commits once its directory is gone, and
// the project's own files are not taken for it.
func TestMissionWorktree_ChangesAfterRemoval(t *testing.T) {
	t.Parallel()

	project := newChangesStage(t, nil, reviewedFile, "b.go", "c.go")
	s := project.inWorktree()
	names := map[string]string{s.head(): atStart}

	names[s.does(10, textAfter, reviewedFile)] = atEnd
	s.shell(s.id, "gen b.go c.go", 20, func(sec float64) {
		s.save("b.go", "one\nleft\n", sec)
		s.save("c.go", "one\nleft\n", sec)
	})
	s.finish(stageEnd)

	// The owner commits what the agent left, one file as it was, and merges.
	s.save("c.go", "one\nowner\n", 1100)
	names[s.commits(1100, "one\nleft\n", "b.go")] = "b"
	s.git(s.at(1200), "commit", "-qam", "c")
	names[s.head()] = "last"
	project.git(s.at(1300), "merge", "-q", "--ff-only", "agentink/"+s.id)
	project.save(reviewedFile, "THE PROJECT'S OWN\n", 1400)

	s.want("before the removal", names,
		"a.go modified +1 -0 mission(commit,mtime) start..end",
		"b.go modified +1 -0 mission(mtime) start..disk",
		"c.go modified +1 -0 mission(mtime) changed start..disk",
	)
	s.removeWorktree("192.0.2.7:4000", http.StatusForbidden)
	s.removeWorktree("127.0.0.1:4000", http.StatusOK)

	if _, err := os.Stat(s.dir); err == nil {
		t.Fatal("the directory is still there")
	}

	resp := s.want("after it", names,
		"a.go modified +1 -0 mission(commit,mtime) start..end",
		"b.go modified +1 -0 mission(mtime) start..last",
		"c.go modified +1 -0 mission(mtime) changed start..last",
	)
	s.wantNotes(resp, noteDirGone)

	for i, want := range []string{textAfter, "one\nleft\n", "one\nowner\n"} {
		if got := s.read(resp.Files[i], http.StatusOK); got.Content != want || got.Original != textBefore {
			t.Errorf("%s = %q from %q, want %q", resp.Files[i].Path, got.Content, got.Original, want)
		}
	}

	if resp.Files[2].SHA256 != hashOfText("one\nowner\n") {
		t.Errorf("c.go has the hash %s of another version", resp.Files[2].SHA256)
	}

	// A comment on a line of it still finds its place.
	s.comment(s.id, agentsdomain.ReviewCommentPutData{
		CommentID: onNewSide, Path: reviewedFile, Side: agentsdomain.ReviewSideNew, StartLine: 2, EndLine: 2, SHA256: hashOfText(textAfter), Quote: "two",
	})
	s.wantPlaces("after the removal", s.read(resp.Files[0], http.StatusOK), map[string]api.ReviewCommentPlace{onNewSide: {StartLine: 2, EndLine: 2}})

	// Something makes the folder again, inside the project's own checkout.
	s.save("a.go", "SOMETHING ELSE\n", 1500)
	s.wantNotes(s.want("in a folder made again", names,
		"a.go modified +1 -0 mission(commit,mtime) start..end",
		"b.go modified +1 -0 mission(mtime) start..last",
		"c.go modified +1 -0 mission(mtime) changed start..last",
	), noteDirGone)
}

// Nobody asked the hub: what was not committed is lost, and the branch may be too.
func TestMissionWorktree_RemovedByHand(t *testing.T) {
	t.Parallel()

	project := newChangesStage(t, nil, reviewedFile, "b.go")
	s := project.inWorktree()
	names := map[string]string{s.head(): atStart}

	names[s.does(10, textAfter, reviewedFile)] = atEnd
	s.shell(s.id, "gen b.go", 20, func(sec float64) { s.save("b.go", "one\nlost\n", sec) })
	s.want("before", names, "a.go modified +1 -0 mission(commit,mtime) start..disk", "b.go modified +1 -0 mission(mtime) start..disk")

	if err := os.RemoveAll(s.dir); err != nil {
		t.Fatal(err)
	}

	committed := "a.go modified +1 -0 mission(commit,mtime) start..end"
	s.wantNotes(s.want("while it runs", names, committed), "incomplete", noteDirGone)
	s.event(s.id, agentsdomain.EventMissionFinished, stageEnd, agentsdomain.MissionFinishedData{MissionID: s.id})
	s.wantNotes(s.want("after its end", names, committed), "incomplete", noteDirGone)

	project.git(s.at(1100), "worktree", "prune")
	project.git(s.at(1100), "branch", "-D", "agentink/"+s.id)
	s.wantNotes(s.want("without its branch", names, committed), "incomplete", noteDirGone)
}

// Git may forget the directory while files of it still lie there.
func TestMissionWorktree_ForgottenByGit(t *testing.T) {
	t.Parallel()

	project := newChangesStage(t, nil, reviewedFile)
	s := project.inWorktree()
	names := map[string]string{s.head(): atStart}
	names[s.does(10, textAfter, reviewedFile)] = atEnd
	s.finish(stageEnd)

	if err := os.RemoveAll(filepath.Join(project.dir, ".git", "worktrees")); err != nil {
		t.Fatal(err)
	}

	s.wantNotes(s.want("after it", names, "a.go modified +1 -0 mission(commit,mtime) start..end"), noteDirGone)
}

// What somebody committed on the branch before they removed the directory is found there.
func TestMissionWorktree_CommittedThenRemovedByHand(t *testing.T) {
	t.Parallel()

	project := newChangesStage(t, nil, "b.go")
	s := project.inWorktree()
	names := map[string]string{s.head(): atStart}

	s.shell(s.id, "gen b.go", 20, func(sec float64) { s.save("b.go", textAfter, sec) })
	s.finish(stageEnd)
	names[s.commits(1100, textAfter, "b.go")] = "owner"

	if err := os.RemoveAll(s.dir); err != nil {
		t.Fatal(err)
	}

	s.wantNotes(s.want("after it", names, "b.go modified +1 -0 mission(mtime) start..owner"), noteDirGone)
}

// Git stores another content than the disk has when the repository converts line ends:
// that is no change of a file that the mission committed.
func TestMissionWorktree_ConvertedLineEnds(t *testing.T) {
	t.Parallel()

	project := newChangesStage(t, nil, "b.txt")
	project.commits(-10, "*.txt text eol=crlf\n", ".gitattributes")

	s := project.inWorktree()
	names := map[string]string{s.head(): atStart}
	names[s.does(10, "one\r\ntwo\r\n", "b.txt")] = atEnd
	s.finish(stageEnd)
	project.git(s.at(1100), "merge", "-q", "--ff-only", "agentink/"+s.id)
	s.removeWorktree("127.0.0.1:4000", http.StatusOK)
	s.want("after the removal", names, "b.txt modified +1 -0 mission(commit,mtime) start..end")
}

// Nothing says what a mission from before the hub kept records did in a directory that
// is gone; the project's files are not shown in its place.
func TestMissionWorktree_WithoutARecord(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, nil, reviewedFile)
	s.save(reviewedFile, "one\nthe owner's\n", 10)

	id := eventlog.NewID(s.at(stageStart))
	w := gitworktree.At(s.dir, id)

	for sec, e := range []struct {
		kind string
		data any
	}{
		{agentsdomain.EventMissionQueued, agentsdomain.MissionQueuedData{
			MissionID: id, Project: changesProject, Cwd: w.Dir, Profile: testCLIClaude, RuntimeKind: agentsdomain.RuntimeKindRex,
			Worktree: &agentsdomain.MissionWorktree{Dir: w.Dir, Branch: w.Branch},
		}},
		{agentsdomain.EventMissionLaunching, agentsdomain.MissionLaunchingData{MissionID: id, RuntimeKind: agentsdomain.RuntimeKindRex}},
		{agentsdomain.EventMissionRunning, agentsdomain.MissionRunningData{MissionID: id}},
		{agentsdomain.EventMissionFinished, agentsdomain.MissionFinishedData{MissionID: id}},
	} {
		raw, err := json.Marshal(e.data)
		if err != nil {
			t.Fatal(err)
		}

		if err := s.a.ApplyOld(missionEvent(id, e.kind, s.at(float64(sec)), raw)); err != nil {
			t.Fatal(err)
		}
	}

	own := *s
	own.id, own.dir = id, w.Dir
	own.wantNotes(own.want("without a record", nil), "no_start", noteDirGone)
}

// A mission whose directory could not be made has no files of its own; the project's
// are not shown as its work.
func TestMissionWorktree_NeverMade(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, nil, reviewedFile)
	s.save(reviewedFile, "one\nthe owner's\n", 10)

	id := eventlog.NewID(s.at(stageStart))
	dir := filepath.Join(s.dir, ".agentink", "worktrees", id)
	s.event(id, agentsdomain.EventMissionQueued, 20, agentsdomain.MissionQueuedData{
		MissionID: id, Project: changesProject, Cwd: dir, Profile: testCLIClaude, RuntimeKind: agentsdomain.RuntimeKindRex,
		Worktree: &agentsdomain.MissionWorktree{Dir: dir, Branch: "agentink/" + id},
	})

	own := *s
	own.id, own.dir = id, dir
	own.wantNotes(own.want("a mission that waits", nil), "not_started")
	s.event(id, agentsdomain.EventMissionLaunching, 21, agentsdomain.MissionLaunchingData{MissionID: id, RuntimeKind: agentsdomain.RuntimeKindRex})
	own.wantNotes(own.want("while git makes its directory", nil), "not_started")
	s.event(id, agentsdomain.EventMissionFailed, 22, agentsdomain.MissionFailedData{MissionID: id, Reason: "the directory cannot be made"})
	own.wantNotes(own.want("a mission without a directory", nil), "incomplete", noteDirGone)
	s.commits(30, "one\nthe owner's\n", reviewedFile)
	own.wantNotes(own.want("after a commit of the owner", nil), "incomplete", noteDirGone)
	own.removeWorktree("127.0.0.1:4000", http.StatusOK)
}

// The critical modules of a project below the repository's root are found by the
// project's folder, also when the mission's is gone.
func TestMissionWorktree_ProjectInsideARepository(t *testing.T) {
	t.Parallel()

	repo := newSinceRepo(t)
	repo.write("backend/core/log.go", "package core\n")
	start := repo.commit(time.Now().Add(-time.Hour), "before the mission")

	root, err := filepath.EvalSymlinks(repo.dir)
	if err != nil {
		t.Fatal(err)
	}

	data := t.TempDir()
	a := openChangesApp(t, data)
	project, id := filepath.Join(root, "backend"), eventlog.NewID(time.Now())
	w := gitworktree.At(project, id)
	seedChangesMission(t, a, project, project)
	putModulesOf(t, a, changesProject, http.StatusOK, api.SetProjectModulesRequest{Modules: []api.ProjectModule{{Path: corePath, Name: eventLogModule, Importance: levelHigh}}})

	if err := gitworktree.Create(t.Context(), root, w, start); err != nil {
		t.Fatal(err)
	}

	s := &changesStage{sinceRepo: sinceRepo{t: t, dir: w.Dir}, a: a, data: data, id: id, began: time.Now().Add(-time.Minute).UTC().Truncate(time.Second)}
	s.event(id, agentsdomain.EventMissionQueued, stageStart-1, agentsdomain.MissionQueuedData{
		MissionID: id, Project: changesProject, Cwd: filepath.Join(w.Dir, "backend"), Profile: testCLIClaude, RuntimeKind: agentsdomain.RuntimeKindRex,
		Worktree: &agentsdomain.MissionWorktree{Dir: w.Dir, Branch: w.Branch},
	})
	s.looked(id, agentsdomain.EventMissionLaunching, stageStart, agentsdomain.MissionLaunchingData{
		MissionID: id, RuntimeKind: agentsdomain.RuntimeKindRex, StartCommit: start,
	})
	s.commits(10, "package core\n", "backend/core/new.go")
	s.finish(20)

	want := []string{`backend/core/new.go "Event log" agent`}
	if got := markedRows(missionChanges(t, a, id)); !slices.Equal(got, want) {
		t.Errorf("marked files = %q, want %q", got, want)
	}

	repo.git(time.Now(), "merge", "-q", "--ff-only", w.Branch)
	s.removeWorktree("127.0.0.1:4000", http.StatusOK)

	resp := missionChanges(t, a, id)
	s.wantNotes(resp, noteDirGone)

	if got := markedRows(resp); !slices.Equal(got, want) {
		t.Errorf("after the removal = %q, want %q", got, want)
	}

	if got := s.read(resp.Files[0], http.StatusOK); got.Content != "package core\n" {
		t.Errorf("the file reads %q", got.Content)
	}
}

// The page may be closed while the hub looks once more: the directory goes all the same.
func TestMissionWorktree_LastLookOutlivesThePage(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, nil, reviewedFile).inWorktree()
	s.does(10, textAfter, reviewedFile)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s.a.LastLook(ctx, s.id)

	if kept, err := os.ReadFile(s.record(s.id)); err != nil || !strings.Contains(string(kept), reviewedFile) {
		t.Errorf("the record = %s, %v, want %s in it", kept, err, reviewedFile)
	}
}
