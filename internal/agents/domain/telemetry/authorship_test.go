package telemetry_test

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/telemetry"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	thisMission  = "THIS"
	otherMission = "OTHER"
	repoRoot     = "/repo"
	shellTool    = "Bash"
	agyShellTool = "run_command"
	gitCommit    = "git add -A && git commit -m x"
	groupMine    = "mission"
	whyUnknown   = "other unknown"
	whyElsewhere = "other commit_outside"
	whyOther     = "other mission:" + otherMission
)

// folder plays a repository's folder from its missions' start: times are seconds
// after it.
type folder struct {
	t      *testing.T
	start  time.Time
	log    telemetry.ChangeLog
	traces map[string]*telemetry.MissionTrace
	calls  int
	own    bool // made for this mission alone
}

func newFolder(t *testing.T) *folder {
	t.Helper()

	start := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	f := &folder{t: t, start: start, log: telemetry.ChangeLog{StartedAt: start}, traces: map[string]*telemetry.MissionTrace{}}

	for _, id := range []string{thisMission, otherMission} {
		f.traces[id] = telemetry.NewMissionTrace(id, repoRoot)
	}

	return f
}

func (f *folder) at(sec float64) time.Time {
	return f.start.Add(time.Duration(sec * float64(time.Second)))
}

func (f *folder) record(mission, kind, tool, call string, sec float64, input map[string]string) {
	f.t.Helper()

	rec := api.MissionActivity{MissionID: mission, Kind: kind, Tool: tool, ToolCallID: call, At: f.at(sec), Seq: int64(sec*1000) + 1}

	if input != nil {
		raw, err := json.Marshal(input)
		if err != nil {
			f.t.Fatal(err)
		}

		rec.Input = &api.ClippedText{Text: string(raw)}
	}

	f.traces[mission].Add(rec)
}

func shellInput(command string) map[string]string { return map[string]string{"command": command} }

func (f *folder) command(mission, command string, from, to float64) {
	f.t.Helper()

	f.calls++
	call, input := "call"+strconv.Itoa(f.calls), shellInput(command)
	f.record(mission, api.ActivityToolStart, shellTool, call, from, input)
	f.record(mission, api.ActivityToolEnd, shellTool, call, to, input)
}

func (f *folder) fileTool(mission, path string, from, to float64) {
	f.t.Helper()

	f.calls++
	call, input := "call"+strconv.Itoa(f.calls), map[string]string{"file_path": path}
	f.record(mission, api.ActivityToolStart, "Edit", call, from, input)
	f.record(mission, api.ActivityToolEnd, "Edit", call, to, input)
}

// saved is a file that is not committed, with its content and its last write.
func (f *folder) saved(path, content string, sec float64) telemetry.FileLook {
	return telemetry.FileLook{Path: path, Status: telemetry.ChangeModified, Uncommitted: true, SHA256: content, ModTime: f.at(sec)}
}

// clean is the same file once it is committed.
func (f *folder) clean(path, content string, sec float64) telemetry.FileLook {
	look := f.saved(path, content, sec)
	look.Uncommitted = false

	return look
}

func (f *folder) commit(id string, sec float64, paths ...string) telemetry.CommitLook {
	files := map[string]string{}
	for _, p := range paths {
		files[p] = telemetry.ChangeModified
	}

	return telemetry.CommitLook{ID: id, At: f.at(sec).Truncate(time.Second), InHead: true, Files: files}
}

func (f *folder) look(sec float64, commits []telemetry.CommitLook, files ...telemetry.FileLook) {
	traces := []*telemetry.MissionTrace{f.traces[thisMission], f.traces[otherMission]}
	f.log.Observe(thisMission, telemetry.RepoLook{At: f.at(sec), Own: f.own, Roots: []string{repoRoot}, Files: files, Commits: commits}, traces, traces)
}

func (f *folder) want(path, group string, evidence ...string) {
	f.t.Helper()

	got, why := f.log.Group(path)
	if why != "" {
		got += " " + why
	}

	if p := f.log.Paths[path]; got != group || !slices.Equal(p.Evidence, evidence) {
		f.t.Errorf("%s is in %q with evidence %v, want %q with %v", path, got, p.Evidence, group, evidence)
	}
}

func (f *folder) wantShared(path string, want bool) {
	f.t.Helper()

	if got := f.log.Paths[path].IsShared(); got != want {
		f.t.Errorf("%s shared = %v, want %v", path, got, want)
	}
}

func TestAuthorship_ShellCommandWritesAndCommits(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.command(thisMission, "printf x > a.go && "+gitCommit, 10, 12)
	f.look(20, []telemetry.CommitLook{f.commit("c1", 11.9, "a.go")}, f.clean("a.go", "x", 10.4))

	f.want("a.go", groupMine, telemetry.EvidenceCommit, telemetry.EvidenceModTime)
	f.wantShared("a.go", false)

	if p := f.log.Paths["a.go"]; p.First != "c1" || p.Last != "c1" {
		t.Errorf("the mission's commits of a.go = %q to %q, want c1", p.First, p.Last)
	}
}

func TestAuthorship_OwnersCommitKeepsTheFileWithTheMission(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.command(thisMission, "sed -i s/a/b/ a.css", 10, 11)
	f.look(20, nil, f.saved("a.css", "x", 10.5))
	f.want("a.css", groupMine, telemetry.EvidenceModTime)

	f.look(60, []telemetry.CommitLook{f.commit("owner", 50, "a.css")}, f.clean("a.css", "x", 10.5))
	f.want("a.css", groupMine, telemetry.EvidenceModTime)
	f.wantShared("a.css", false)

	// Also when nobody looked between the write and the commit.
	late := newFolder(t)
	late.command(thisMission, "sed -i s/a/b/ a.css", 10, 11)
	late.look(60, []telemetry.CommitLook{late.commit("owner", 50, "a.css")}, late.clean("a.css", "x", 10.5))
	late.want("a.css", groupMine, telemetry.EvidenceModTime)
}

func TestAuthorship_SaveInAnEditorIsNobodys(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.command(thisMission, gitCommit, 10, 11)
	f.look(20, nil, f.saved("b.go", "x", 15))
	f.want("b.go", whyUnknown)

	f.look(60, []telemetry.CommitLook{f.commit("owner", 50, "b.go")}, f.clean("b.go", "x", 15))
	f.want("b.go", whyUnknown)

	late := newFolder(t)
	late.look(60, []telemetry.CommitLook{late.commit("owner", 50, "b.go")}, late.clean("b.go", "x", 15))
	late.want("b.go", whyUnknown)
}

// Nobody else was meant to write in a directory made for the mission, so what no
// record explains there is its own: a file moved in keeps its old time, and a command
// longer than ten minutes says nothing.
func TestAuthorship_OwnDirectory(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.own = true
	f.command(thisMission, "gen a.go", 10, 11)
	f.command(thisMission, "git merge main", 30, 31)
	f.fileTool(otherMission, "/repo/c.go", 12, 12.2)
	f.look(40, []telemetry.CommitLook{f.commit("elsewhere", 20, "main.go"), f.commit("by-hand", 26, "d.go")},
		f.saved("a.go", "x", 10.5), f.saved("b.go", "x", 25), f.saved("moved.go", "x", -100), f.saved("c.go", "x", 12.1),
		f.clean("main.go", "x", 30.5), f.clean("d.go", "x", 25))

	f.want("a.go", groupMine, telemetry.EvidenceModTime)
	f.want("b.go", groupMine, telemetry.EvidenceOwnDirectory)
	f.want("moved.go", groupMine, telemetry.EvidenceOwnDirectory)
	f.want("d.go", groupMine, telemetry.EvidenceOwnDirectory)
	f.want("main.go", whyElsewhere)
	f.want("c.go", groupMine, telemetry.EvidenceOwnDirectory)
	f.wantShared("c.go", true) // a mission that somebody opened there by hand

	f.look(60, nil, f.saved("a.go", "y", 55), f.saved("b.go", "y", 55))
	f.wantShared("a.go", false)
	f.wantShared("b.go", false)

	if own := f.log.Paths["b.go"].Own; own != "y" { // or a version on another branch would be shown for it
		t.Errorf("the mission's own content of b.go is %q, want what is on disk", own)
	}
}

// The hub may look before it has heard of the command that writes.
func TestAuthorship_OwnDirectoryUntilSomethingExplainsIt(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.own = true
	f.look(11, nil, f.saved("a.go", "x", 10.5))
	f.want("a.go", groupMine, telemetry.EvidenceOwnDirectory)

	f.command(thisMission, "gen a.go", 10, 12)
	f.look(40, nil, f.saved("a.go", "x", 10.5))
	f.want("a.go", groupMine, telemetry.EvidenceModTime)
}

func TestAuthorship_TwoMissionsFitSoNeitherIsNamed(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.command(thisMission, "make && "+gitCommit, 10, 40)
	f.command(otherMission, gitCommit, 20, 22)
	f.look(60, []telemetry.CommitLook{f.commit("c1", 21, "d.go")}, f.saved("c.go", "x", 21), f.clean("d.go", "y", 21))

	f.want("c.go", whyUnknown)
	f.want("d.go", whyUnknown)

	// Only the other one runs a command that commits.
	apart := newFolder(t)
	apart.command(thisMission, "make", 10, 40)
	apart.command(otherMission, gitCommit, 20, 22)
	apart.look(60, []telemetry.CommitLook{apart.commit("c1", 21, "d.go")}, apart.clean("d.go", "y", 5))
	apart.want("d.go", whyOther)
}

func TestAuthorship_CommandStillRunningCountsInATie(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.record(thisMission, api.ActivityToolStart, shellTool, "open", 10, shellInput("make"))
	f.look(30, nil, f.saved("a.go", "x", 20))
	f.want("a.go", groupMine, telemetry.EvidenceModTime)

	tie := newFolder(t)
	tie.record(otherMission, api.ActivityToolStart, shellTool, "open", 10, shellInput("make"))
	tie.command(thisMission, "make", 15, 25)
	tie.look(30, nil, tie.saved("a.go", "x", 20))
	tie.want("a.go", whyUnknown)
}

func TestAuthorship_ClippedCommandStillHasItsTime(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.command(thisMission, "python3 - <<EOF … the commit was cut out", 10, 20)
	f.fileTool(thisMission, "/repo/named.go", 5, 5.1)
	f.look(60, []telemetry.CommitLook{f.commit("c1", 19, "written.go", "old.go")},
		f.clean("written.go", "x", 12), f.clean("old.go", "y", -100), f.saved("named.go", "z", 5.05))

	f.want("written.go", groupMine, telemetry.EvidenceModTime)
	f.want("named.go", groupMine, telemetry.EvidenceHook)
	f.want("old.go", whyElsewhere)
}

func TestAuthorship_CommandOverTenMinutesSaysNothing(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.command(thisMission, "just dev; "+gitCommit, 10, 611)
	f.command(otherMission, "make", 100, 102)
	f.look(700, []telemetry.CommitLook{f.commit("c1", 200, "b.go")}, f.saved("a.go", "x", 300), f.clean("b.go", "y", -5), f.saved("c.go", "z", 101))

	f.want("a.go", whyUnknown)
	f.want("b.go", whyElsewhere)
	f.want("c.go", whyOther) // the long one does not even make a tie

	limit := newFolder(t)
	limit.command(thisMission, "just gate", 10, 610)
	limit.look(700, nil, limit.saved("a.go", "x", 300))
	limit.want("a.go", groupMine, telemetry.EvidenceModTime)
}

func TestAuthorship_SlackIsSmall(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.command(thisMission, gitCommit, 10, 12)
	f.look(60, []telemetry.CommitLook{f.commit("near", 13, "near.go"), f.commit("far", 14, "far.go")},
		f.clean("near.go", "x", -5), f.clean("far.go", "x", -5), f.saved("just.go", "x", 12.4), f.saved("after.go", "x", 12.6))

	f.want("near.go", groupMine, telemetry.EvidenceCommit)
	f.want("far.go", whyElsewhere)
	f.want("just.go", groupMine, telemetry.EvidenceModTime)
	f.want("after.go", whyUnknown)
}

func TestAuthorship_RewrittenCommitsAreStillTheMissions(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.command(thisMission, gitCommit, 10, 11)
	f.look(20, []telemetry.CommitLook{f.commit("c1", 10.5, "a.go")}, f.clean("a.go", "x", -5))
	f.command(thisMission, "git -c core.editor=true commit --amend --no-edit", 30, 31)
	f.look(40, []telemetry.CommitLook{f.commit("c2", 30.5, "a.go", "b.go")}, f.clean("a.go", "x", -5), f.clean("b.go", "y", -5))

	for _, path := range []string{"a.go", "b.go"} {
		f.want(path, groupMine, telemetry.EvidenceCommit)

		if p := f.log.Paths[path]; p.First != "c2" || p.Last != "c2" {
			t.Errorf("%s: the mission's commits = %q to %q, want the amended one", path, p.First, p.Last)
		}
	}
}

// Another branch changes nothing in the folder, unless the mission itself
// committed there.
func TestAuthorship_CommitsOfAnotherBranch(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.command(thisMission, gitCommit, 10, 11)
	f.command(otherMission, gitCommit, 20, 21)

	mine, theirs := f.commit("mine", 10.5, "mine.go", "both.go"), f.commit("theirs", 20.5, "theirs.go", "both.go")
	mine.InHead, theirs.InHead = false, false
	f.look(30, []telemetry.CommitLook{theirs, mine}, f.clean("mine.go", "x", -5), f.clean("theirs.go", "x", -5), f.clean("both.go", "x", -5))

	f.want("mine.go", groupMine, telemetry.EvidenceCommit)
	f.wantShared("both.go", false)

	if got := f.log.Listed(); !slices.Equal(got, []string{"both.go", "mine.go"}) {
		t.Errorf("listed = %v, want the paths of the mission's own commit", got)
	}
}

// The list compares a path with the mission's commit where it is not the folder's
// own, and with the parent of the oldest one that holds it.
func TestAuthorship_CommitsThatBoundAPath(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.command(thisMission, gitCommit, 10, 11)
	f.command(thisMission, gitCommit, 20, 21)

	first, left, theirs := f.commit("first", 10.5, "a.go", "b.go"), f.commit("left", 20.5, "a.go"), f.commit("theirs", 25, "b.go", "c.go")
	left.InHead = false
	a, b, c := f.clean("a.go", "x", -5), f.clean("b.go", "x", -5), f.clean("c.go", "x", -5)
	f.look(30, []telemetry.CommitLook{theirs, left, first}, a, b, c)

	for path, want := range map[string]struct {
		newest, oldest, last string
		left                 bool
	}{
		"a.go": {newest: "left", oldest: "first", last: "left", left: true},
		"b.go": {newest: "theirs", oldest: "first", last: "first"},
		"c.go": {newest: "theirs", oldest: "theirs"},
	} {
		p := f.log.Paths[path]
		if p.Commit != want.newest || p.Oldest != want.oldest || p.Last != want.last || p.LeftAt(p.Last) != want.left {
			t.Errorf("%s: commits %q to %q, the mission's last %q, left there %v; want %+v", path, p.Oldest, p.Commit, p.Last, p.LeftAt(p.Last), want)
		}

		if p.LeftAt("first") {
			t.Errorf("%s: counted as left at a commit that is in the folder", path)
		}
	}

	// The branch is merged: its commit is now the folder's too.
	left.InHead = true
	f.look(40, []telemetry.CommitLook{theirs, left, first}, a, b, c)

	if p := f.log.Paths["a.go"]; p.LeftAt("left") {
		t.Error("a.go still counts as left on another branch after the merge")
	}
}

// A checkout or a pull writes files too: the time of that write is not the
// author's.
func TestAuthorship_CheckoutDoesNotClaimWhatItBringsIn(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.command(thisMission, "git checkout main", 30, 31)
	f.look(60, []telemetry.CommitLook{f.commit("elsewhere", 20, "a.go")}, f.clean("a.go", "x", 30.5))

	f.want("a.go", whyElsewhere)
}

// The file tool that names the path explains its last write; a command that ran
// beside it does not.
func TestAuthorship_FileToolOutweighsACommand(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.command(thisMission, "just gate", 10, 60)
	f.fileTool(otherMission, "pkg/a.go", 20, 20.2)
	f.look(70, nil, f.saved("pkg/a.go", "x", 20.1))

	f.want("pkg/a.go", whyOther)
}

// A file tool call that nobody saw end may have been refused: it counts only for
// a file that was written just then.
func TestAuthorship_FileToolWithoutAnEnd(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	for i, path := range []string{"refused.go", "written.go", "failed.go"} {
		f.record(thisMission, api.ActivityToolStart, "Edit", path, 10+float64(i), map[string]string{"file_path": path})
	}

	f.record(thisMission, api.ActivityToolFailed, "Edit", "failed.go", 12.1, nil)
	f.look(60, nil, f.saved("refused.go", "x", 40), f.saved("written.go", "x", 11.2), f.saved("failed.go", "x", 12.05))

	f.want("refused.go", whyUnknown)
	f.want("written.go", groupMine, telemetry.EvidenceHook)
	f.want("failed.go", whyUnknown)
}

func TestAuthorship_WhatWasThereBefore(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.log.Start(telemetry.RepoLook{Files: []telemetry.FileLook{f.saved("kept.go", "x", -50), f.saved("grown.go", "x", -50), {Path: "gone.go", Uncommitted: true}}})
	f.command(thisMission, "make", 10, 11)
	f.look(20, nil, f.saved("kept.go", "x", -50), f.saved("grown.go", "xy", 10.5), telemetry.FileLook{Path: "gone.go", Uncommitted: true}, f.saved("moved.go", "z", -50))

	f.want("kept.go", telemetry.ChangeGroupBefore)
	f.want("gone.go", telemetry.ChangeGroupBefore)
	f.want("grown.go", groupMine, telemetry.EvidenceModTime)
	f.want("moved.go", whyUnknown) // an old file put here since

	// The look at the start comes a moment late: what the agent wrote by then did
	// not stand there before.
	late := newFolder(t)
	late.log.Start(telemetry.RepoLook{Files: []telemetry.FileLook{late.saved("kept.go", "x", 0), late.saved("fast.go", "x", 0.4)}})
	late.look(20, nil, late.saved("kept.go", "x", 0), late.saved("fast.go", "x", 0.4))
	late.want("kept.go", telemetry.ChangeGroupBefore)
	late.want("fast.go", whyUnknown)

	// Written again with what it held (git stash, a formatter), it is as it was.
	again := newFolder(t)
	again.log.Start(telemetry.RepoLook{Files: []telemetry.FileLook{again.saved("a.go", "x", -50)}})
	again.command(thisMission, "git stash && git stash pop", 10, 11)
	again.look(20, nil, again.saved("a.go", "x", 10.5))
	again.want("a.go", telemetry.ChangeGroupBefore, telemetry.EvidenceModTime)
	again.look(30, nil, again.saved("a.go", "xy", 25))
	again.want("a.go", groupMine, telemetry.EvidenceModTime)

	unseen := newFolder(t)
	unseen.look(20, nil, unseen.saved("old.go", "x", -50), unseen.saved("new.go", "x", 5))
	unseen.want("old.go", telemetry.ChangeGroupBefore)
	unseen.want("new.go", whyUnknown)
}

func TestAuthorship_SharedPath(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.fileTool(thisMission, "a.go", 10, 10.2)
	f.fileTool(thisMission, "b.go", 11, 11.2)
	f.fileTool(thisMission, "c.go", 12, 12.2)
	f.look(20, nil, f.saved("a.go", "1", 10.1), f.saved("b.go", "1", 14), f.saved("c.go", "1", 12.1))
	f.wantShared("a.go", false)
	f.wantShared("b.go", false) // a formatter of the agent's own ran after the write

	f.fileTool(otherMission, "c.go", 30, 30.2)
	f.look(40, nil, f.saved("a.go", "2", 35), f.saved("b.go", "1", 14), f.saved("c.go", "2", 30.1))

	f.wantShared("a.go", true) // somebody saved it while nothing of the mission ran
	f.wantShared("b.go", false)
	f.wantShared("c.go", true)
	f.want("c.go", groupMine, telemetry.EvidenceHook)
}

func TestAuthorship_EvidenceOutlivesTheChange(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.command(thisMission, "make", 10, 11)
	f.look(20, nil, f.saved("a.go", "x", 10.5))
	f.look(30, nil)

	if got := f.log.Listed(); len(got) != 0 {
		t.Errorf("listed after the change was undone = %v, want none", got)
	}

	f.look(40, nil, f.saved("a.go", "x", 35)) // git stash pop, by somebody
	f.want("a.go", groupMine, telemetry.EvidenceModTime)

	if got := f.log.Listed(); !slices.Equal(got, []string{"a.go"}) {
		t.Errorf("listed = %v, want a.go", got)
	}
}

func TestAuthorship_LostEndOfACommandIsTheEndOfTheTurn(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.record(thisMission, api.ActivityToolStart, shellTool, "lost", 10, shellInput("make"))
	f.record(thisMission, api.ActivityTurnEnd, "", "", 20, nil)
	f.look(60, nil, f.saved("a.go", "x", 15), f.saved("b.go", "x", 30))

	f.want("a.go", groupMine, telemetry.EvidenceModTime)
	f.want("b.go", whyUnknown)
}

// A command that asked for a permission has not run until its end says so: the
// owner may refuse it, and nothing tells the hub.
func TestAuthorship_CommandThatWasRefused(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.record(thisMission, api.ActivityToolStart, shellTool, "asked", 10, shellInput("make"))
	f.record(thisMission, api.ActivityPermissionRequest, shellTool, "", 10.1, nil)
	f.fileTool(thisMission, "mine.go", 12, 12.1)
	f.look(13, nil, f.saved("mine.go", "1", 12))

	files := []telemetry.FileLook{f.saved("a.go", "x", 30), f.saved("mine.go", "2", 30)}
	f.look(40, nil, files...)
	f.want("a.go", whyUnknown)
	f.wantShared("mine.go", false)

	f.record(thisMission, api.ActivityPrompt, "", "", 50, nil)
	f.record(thisMission, api.ActivityTurnEnd, "", "", 60, nil)
	f.look(70, nil, files...)
	f.want("a.go", whyUnknown)
	f.wantShared("mine.go", true)

	allowed := newFolder(t)
	allowed.record(thisMission, api.ActivityToolStart, shellTool, "asked", 10, shellInput("make"))
	allowed.record(thisMission, api.ActivityPermissionRequest, shellTool, "", 10.1, nil)
	allowed.record(thisMission, api.ActivityToolEnd, shellTool, "asked", 20, nil)
	allowed.look(40, nil, allowed.saved("a.go", "x", 15))
	allowed.want("a.go", groupMine, telemetry.EvidenceModTime)
}

// A command that asked for a permission may have got one: while it runs, nobody is
// named by time, and a path of the mission is not yet somebody else's too.
func TestAuthorship_LookWhileACommandThatAskedRuns(t *testing.T) {
	t.Parallel()

	ask := func(f *folder, mission, command string) {
		f.record(mission, api.ActivityToolStart, shellTool, "asked", 10, shellInput(command))
		f.record(mission, api.ActivityPermissionRequest, shellTool, "", 10.1, nil)
	}

	f := newFolder(t)
	f.fileTool(thisMission, "a.go", 5, 5.1)
	f.look(6, nil, f.saved("a.go", "1", 5))
	ask(f, thisMission, "make")

	files := []telemetry.FileLook{f.saved("a.go", "2", 30), f.saved("b.go", "x", 30)}
	f.look(40, nil, files...)
	f.wantShared("a.go", false)
	f.want("b.go", whyUnknown)

	f.record(thisMission, api.ActivityToolEnd, shellTool, "asked", 50, nil)
	f.look(60, nil, files...)
	f.wantShared("a.go", false)
	f.want("b.go", groupMine, telemetry.EvidenceModTime)

	for name, c := range map[string]struct {
		end  string // of the command that asked
		want string
	}{
		"allowed": {api.ActivityToolEnd, whyUnknown}, // two commands fit
		"refused": {api.ActivityTurnEnd, whyOther},
	} {
		f := newFolder(t)
		ask(f, thisMission, gitCommit)
		f.command(otherMission, gitCommit, 20, 40)

		files, commits := []telemetry.FileLook{f.saved("a.go", "x", 30), f.clean("b.go", "x", 30)}, []telemetry.CommitLook{f.commit("c1", 30, "b.go")}
		f.look(41, commits, files...)
		f.want("a.go", whyUnknown)
		f.want("b.go", whyUnknown)

		tool := shellTool
		if c.end == api.ActivityTurnEnd {
			tool = ""
		}

		f.record(thisMission, c.end, tool, "asked", 50, nil)
		f.look(60, commits, files...)

		for _, file := range files {
			if got, why := f.log.Group(file.Path); strings.TrimSpace(got+" "+why) != c.want {
				t.Errorf("%s: %s is in %q %q, want %q", name, file.Path, got, why, c.want)
			}
		}
	}
}

// agy has no hook that tells of a permission: the call itself says that it needs one.
func TestAuthorship_AgyCommandOutsideTheSandbox(t *testing.T) {
	t.Parallel()

	for input, want := range map[string]string{
		`{"BypassSandbox":true,"CommandLine":"make"}`: whyUnknown,
		`{"CommandLine":"make"}`:                      groupMine,
	} {
		f := newFolder(t)
		f.traces[thisMission].Add(api.MissionActivity{
			MissionID: thisMission, Agent: activity.AgentAgy, Kind: api.ActivityToolStart, Tool: agyShellTool, ToolCallID: "c", At: f.at(10), Input: &api.ClippedText{Text: input},
		})
		f.look(40, nil, f.saved("owner.go", "x", 30))

		if got, why := f.log.Group("owner.go"); strings.TrimSpace(got+" "+why) != want {
			t.Errorf("%s: owner.go is in %q %q, want %q", input, got, why, want)
		}
	}
}

// A permission may wait for hours: past the longest command nobody waits for the
// answer any more.
func TestAuthorship_CommandThatAskedLongAgo(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.record(otherMission, api.ActivityToolStart, shellTool, "asked", 10, shellInput("make"))
	f.record(otherMission, api.ActivityPermissionRequest, shellTool, "", 10.1, nil)
	f.command(thisMission, "make", 620, 622)
	f.look(630, nil, f.saved("a.go", "x", 621))
	f.want("a.go", groupMine, telemetry.EvidenceModTime)
}

// A commit by a command that may have got its permission is not yet somebody
// else's, also when git wrote the file again since.
func TestAuthorship_CommitWhileACommandThatAskedRuns(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.fileTool(thisMission, "a.go", 5, 5.1)
	f.look(6, nil, f.saved("a.go", "1", 5))
	f.record(thisMission, api.ActivityToolStart, shellTool, "asked", 10, shellInput(gitCommit))
	f.record(thisMission, api.ActivityPermissionRequest, shellTool, "", 10.1, nil)

	commits := []telemetry.CommitLook{f.commit("c1", 20, "a.go")}
	f.look(40, commits, f.clean("a.go", "2", 30))
	f.wantShared("a.go", false)

	f.record(thisMission, api.ActivityTurnEnd, "", "", 50, nil)
	f.look(60, commits, f.clean("a.go", "2", 30))
	f.wantShared("a.go", true)
}

// The commands of a mission that was stopped ended with it. One that asked for a
// permission never got it, so it stands in nobody's way.
func TestAuthorship_CommandOfAStoppedMission(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.record(otherMission, api.ActivityToolStart, shellTool, "asked", 8, shellInput("make"))
	f.record(otherMission, api.ActivityPermissionRequest, shellTool, "", 8.1, nil)
	f.record(otherMission, api.ActivityToolStart, shellTool, "ran", 10, shellInput("make"))
	f.traces[otherMission].End(f.at(12))
	f.command(thisMission, "make", 20, 22)
	f.look(30, nil, f.saved("a.go", "x", 21), f.saved("theirs.go", "x", 11))

	f.want("a.go", groupMine, telemetry.EvidenceModTime)
	f.want("theirs.go", "other mission:"+otherMission)
}

// An agent may work on in a mission that the hub holds for ended. The end closes
// nothing that began after it, and a command that did end says itself when.
func TestAuthorship_CommandOutlivesTheMission(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.record(otherMission, api.ActivityToolStart, shellTool, "before", 10, shellInput("make"))
	f.record(otherMission, api.ActivityToolStart, shellTool, "asked", 11, shellInput("make"))
	f.record(otherMission, api.ActivityPermissionRequest, shellTool, "", 11.1, nil)
	f.traces[otherMission].End(f.at(12))
	f.record(otherMission, api.ActivityToolStart, shellTool, "after", 40, shellInput("make"))
	f.traces[otherMission].End(f.at(12))
	f.look(50, nil, f.saved("during.go", "x", 45))
	f.want("during.go", whyOther)

	f.record(otherMission, api.ActivityToolEnd, shellTool, "before", 20, nil)
	f.record(otherMission, api.ActivityToolEnd, shellTool, "asked", 30, nil)
	f.record(otherMission, api.ActivityToolEnd, shellTool, "after", 60, nil)
	f.look(70, nil, f.saved("before.go", "x", 18), f.saved("asked.go", "x", 28), f.saved("after.go", "x", 58), f.saved("owner.go", "x", 65))

	for _, path := range []string{"before.go", "asked.go", "after.go"} {
		f.want(path, whyOther)
	}

	f.want("owner.go", whyUnknown)
}

// session adds a record of one agent session of this mission.
func (f *folder) session(session, kind, tool, call string, sec float64, text string) {
	f.traces[thisMission].Add(api.MissionActivity{
		MissionID: thisMission, AgentSessionID: session, Kind: kind, Tool: tool, ToolCallID: call, At: f.at(sec), Text: &api.ClippedText{Text: text},
	})
}

// A command cut off by the end of its session does not run on in the next one: it
// ended by the last record of its own session. Another session that it started, or
// one that only made its context shorter, ends nothing.
func TestAuthorship_CommandFromBeforeTheSession(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		session, source, want string
	}{
		"resumed":   {"s1", "resume", whyUnknown},
		"compacted": {"s1", "compact", groupMine},
		"nested":    {"s2", "startup", groupMine},
	} {
		f := newFolder(t)
		f.session("s1", api.ActivityToolStart, shellTool, "", 10, "")
		f.session("s1", api.ActivityNotification, "", "", 12, "")
		f.session("", api.ActivityHubStarted, "", "", 35, "")
		f.session("s2", api.ActivityNotification, "", "", 36, "")
		f.session("s1", api.ActivityAssistantMessage, "", "", 9, "written late")
		f.session(c.session, api.ActivitySessionStart, "", "", 40, c.source)
		f.session("s2", api.ActivityTurnEnd, "", "", 41, "")
		f.look(50, nil, f.saved("owner.go", "x", 30), f.saved("cut.go", "x", 11))

		if got, why := f.log.Group("owner.go"); strings.TrimSpace(got+" "+why) != c.want {
			t.Errorf("%s: owner.go is in %q %q, want %q", name, got, why, c.want)
		}

		if got, _ := f.log.Group("cut.go"); got != groupMine {
			t.Errorf("%s: cut.go is in %q, want the mission's", name, got)
		}
	}
}

// A new start of the agent ends the commands of its subagents too.
func TestAuthorship_SubagentsCommandFromBeforeTheSession(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.traces[thisMission].Add(api.MissionActivity{
		MissionID: thisMission, AgentSessionID: "s1", SubagentID: "sub", Kind: api.ActivityToolStart, Tool: shellTool, At: f.at(10),
	})
	f.session("s1", api.ActivitySessionStart, "", "", 40, "resume")
	f.look(50, nil, f.saved("owner.go", "x", 30))
	f.want("owner.go", whyUnknown)
}

// A command of the agent may start another agent. The turn that the command
// belongs to does not end before it, so an agent that was killed in the middle of
// its own command does not run on after that turn.
func TestAuthorship_NestedAgentThatWasKilled(t *testing.T) {
	t.Parallel()

	for _, asked := range []bool{false, true} {
		f := newFolder(t)
		f.session("s1", api.ActivityToolStart, shellTool, "outer", 10, "")
		f.session("s2", api.ActivitySessionStart, "", "", 11, "startup")
		f.session("s2", api.ActivityToolStart, shellTool, "inner", 12, "")

		if asked {
			f.session("s2", api.ActivityPermissionRequest, shellTool, "", 12.1, "")
		}

		f.look(16, nil, f.saved("outer.go", "x", 15))
		f.want("outer.go", map[bool]string{false: groupMine, true: whyUnknown}[asked], map[bool][]string{false: {telemetry.EvidenceModTime}}[asked]...)

		f.session("s1", api.ActivityToolFailed, shellTool, "outer", 20, "")
		f.session("s1", api.ActivityTurnEnd, "", "", 30, "")
		f.session("s1", api.ActivityToolStart, shellTool, "next", 70, "")
		f.session("s1", api.ActivityToolEnd, shellTool, "next", 72, "")
		f.look(100, nil, f.saved("owner.go", "x", 60), f.saved("next.go", "x", 71))
		f.want("owner.go", whyUnknown)
		f.want("next.go", groupMine, telemetry.EvidenceModTime)
	}
}

// Only the turn around a command ends it: not the turn of a subagent, of another
// agent, or the parent's for a subagent that works on in the background.
func TestAuthorship_TurnsThatEndNoCommand(t *testing.T) {
	t.Parallel()

	for name, end := range map[string]api.MissionActivity{
		"a subagent":            {AgentSessionID: "s1", SubagentID: "other", Kind: api.ActivitySubagentStop},
		"an agent not seen yet": {AgentSessionID: "s9", Kind: api.ActivityTurnEnd},
		"the parent":            {AgentSessionID: "s1", Kind: api.ActivityTurnEnd},
	} {
		f := newFolder(t)
		f.session("s0", api.ActivityPrompt, "", "", 4, "")
		f.session("s1", api.ActivityPrompt, "", "", 5, "")
		f.traces[thisMission].Add(api.MissionActivity{
			MissionID: thisMission, AgentSessionID: "s1", SubagentID: "sub", Kind: api.ActivityToolStart, Tool: shellTool, At: f.at(10),
		})

		end.At = f.at(20)
		f.traces[thisMission].Add(end)
		f.look(40, nil, f.saved("a.go", "x", 30))

		if got, why := f.log.Group("a.go"); got != groupMine {
			t.Errorf("the turn of %s: a.go is in %q %q, want the mission's", name, got, why)
		}
	}
}

// An agent that does not number its calls runs another command after one that lost
// its end: the second one's end is not the first one's.
func TestAuthorship_CommandsWithoutNumbers(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.session("s1", api.ActivityToolStart, shellTool, "", 10, "")
	f.session("s1", api.ActivityTurnEnd, "", "", 12, "")
	f.session("s1", api.ActivityToolStart, shellTool, "", 20, "")
	f.session("s1", api.ActivityToolEnd, shellTool, "", 22, "")
	f.look(30, nil, f.saved("first.go", "x", 11), f.saved("owner.go", "x", 16), f.saved("second.go", "x", 21))
	f.want("first.go", groupMine, telemetry.EvidenceModTime)
	f.want("owner.go", whyUnknown)
	f.want("second.go", groupMine, telemetry.EvidenceModTime)
}

// The permission that a nested agent asks for says nothing about the command that
// started it.
func TestAuthorship_NestedAgentAsks(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.session("s1", api.ActivityToolStart, shellTool, "outer", 10, "")
	f.session("s2", api.ActivityPermissionRequest, shellTool, "", 12, "")
	f.look(20, nil, f.saved("a.go", "x", 15))
	f.want("a.go", groupMine, telemetry.EvidenceModTime)
}

// What lies on disk is another version than the one the mission left on its
// branch, so it is not the mission's last content.
func TestAuthorship_VersionLeftOnABranchIsNotTheOneOnDisk(t *testing.T) {
	t.Parallel()

	f := newFolder(t)
	f.command(thisMission, gitCommit, 10, 11)

	left := f.commit("left", 10.5, "a.go")
	left.InHead = false
	f.look(30, []telemetry.CommitLook{left}, f.clean("a.go", "main's", 10.8))

	if got := f.log.Paths["a.go"]; got.Own != "" || got.IsShared() {
		t.Errorf("a.go = %+v, want no content of the mission's known, and nobody else in it", got)
	}
}

func TestAuthorship_WhichCommandsCommit(t *testing.T) {
	t.Parallel()

	for command, want := range map[string]bool{
		"git commit -m x":                               true,
		"make\ngit pull --rebase":                       true,
		"cd a && git -C 'my dir' -c user.name=t rebase": true,
		`git -C "/a b/c" --no-pager cherry-pick abc`:    true,
		"/usr/bin/git merge main":                       true,
		"git log --grep commit":                         false,
		"git commit-tree abc":                           false,
		"ls .git commit":                                false,
		"git status":                                    false,
	} {
		f := newFolder(t)
		f.command(thisMission, command, 10, 11)
		f.look(20, []telemetry.CommitLook{f.commit("c1", 10.5, "a.go")}, f.clean("a.go", "x", -5))

		if group, _ := f.log.Group("a.go"); (group == groupMine) != want {
			t.Errorf("%q commits = %v, want %v", command, group == groupMine, want)
		}
	}
}
