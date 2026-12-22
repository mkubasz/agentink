package hostd_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	agents "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/hostd"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

const (
	branchOne = "agentink/" + specOne
	readyOne  = "refs/agentink/ready/" + branchOne
)

// branchItem is one branch item that reached the hub, with its mission.
type branchItem struct {
	api.BranchItem

	mission string
}

func (h *hub) branchItems() []branchItem {
	h.mu.Lock()
	defer h.mu.Unlock()

	out := make([]branchItem, 0, len(h.branches))

	for _, it := range h.branches {
		var v api.BranchItem

		must(h.t, json.Unmarshal(it.Payload, &v))
		out = append(out, branchItem{BranchItem: v, mission: it.MissionID})
	}

	return out
}

// said posts what the agent's hook of mission saw.
func said(t *testing.T, c *client.Client, mission, kind string) {
	t.Helper()

	must(t, c.PostActivity(t.Context(), api.MissionActivity{
		MissionID: mission, At: time.Now(), Agent: agents.AgentClaude, AgentSessionID: "s1", Kind: kind,
	}))
}

// commitIn commits a new file in dir and returns the commit.
func commitIn(t *testing.T, dir, name string) string {
	t.Helper()

	must(t, os.WriteFile(filepath.Join(dir, name+".txt"), []byte(name+"\n"), 0o600))
	gitIn(t, dir, "add", name+".txt")
	gitIn(t, dir, "commit", "--quiet", "-m", name)

	return gitIn(t, dir, "rev-parse", "HEAD")
}

// turn is one turn of the agent of mission, which commits names in dir.
func turn(t *testing.T, c *client.Client, mission, dir string, names ...string) string {
	t.Helper()

	said(t, c, mission, api.ActivityPrompt)

	last := ""
	for _, name := range names {
		last = commitIn(t, dir, name)
	}

	said(t, c, mission, api.ActivityTurnEnd)

	return last
}

// cloneOf is the clone that holds the worktree dir.
func cloneOf(dir string) string { return filepath.Dir(filepath.Dir(filepath.Dir(dir))) }

// refIn is the commit of ref in repo; empty when there is no such ref.
func refIn(t *testing.T, repo, ref string) string {
	t.Helper()

	out, err := exec.CommandContext(t.Context(), "git", "-C", repo, "rev-parse", "--verify", "--quiet", ref).Output() //nolint:gosec // the test's own arguments
	if err != nil {
		return ""
	}

	return strings.TrimSpace(string(out))
}

// TestBranch_WaitsForSleepingMac: three turns with commits while the Mac sleeps
// give one item, with the last commit; what the agent commits in a turn that has
// not ended stays on the machine.
func TestBranch_WaitsForSleepingMac(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, m := vpsWith(t, rex)
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), hostd.StateDone)

	dir, c := rex.requests()[0].Cwd, client.New(m.socket)
	hub := h.cable.target()
	h.cable.plug("127.0.0.1:1")
	h.cable.cut()
	eventually(t, "the break", func() bool { return m.Status().Link != api.HostConnected })

	turn(t, c, "m1", dir, "one")
	turn(t, c, "m1", dir, "two")
	last := turn(t, c, "m1", dir, "three")

	said(t, c, "m1", api.ActivityPrompt)
	commitIn(t, dir, "half done")

	h.cable.plug(hub)
	m.waitLink(api.HostConnected)
	eventually(t, "the spool empty", func() bool { return m.Status().WaitingItems == 0 })

	got := h.branchItems()
	if len(got) != 1 || got[0].Commit != last || got[0].mission != "m1" || got[0].RepoDir != cloneOf(dir) || len(got[0].Outside) != 0 {
		t.Fatalf("the hub got %+v; want one item with %s", got, last)
	}

	if ready := refIn(t, cloneOf(dir), readyOne); ready != last {
		t.Fatalf("the ready ref is %q, want %s", ready, last)
	}
}

// TestBranch_PushesAtMissionEnd: a mission that ends in the middle of a turn
// reports its last commit; the hub's word that it is on GitHub makes it pushed here.
func TestBranch_PushesAtMissionEnd(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, m := vpsWith(t, rex)
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), hostd.StateDone)

	dir, c := rex.requests()[0].Cwd, client.New(m.socket)
	first := turn(t, c, "m1", dir, "one")

	eventually(t, "the first item", func() bool { return len(h.branchItems()) == 1 })

	said(t, c, "m1", api.ActivityPrompt)
	last := commitIn(t, dir, "two")
	said(t, c, "m1", api.ActivityToolEnd)

	h.wantEnd(h.end("m1"), hostd.StateDone)

	eventually(t, "the item of the end", func() bool { return len(h.branchItems()) == 2 })

	got := h.branchItems()
	if got[0].Commit != first || got[1].Commit != last || len(got[1].Outside) != 0 {
		t.Fatalf("the hub got %+v", got)
	}

	h.wantEnd(h.send(&hostpb.Command{Body: &hostpb.Command_BranchSettled{BranchSettled: &hostpb.BranchSettled{MissionId: "m1", Commit: last}}}), hostd.StateDone)

	if on := refIn(t, cloneOf(dir), "refs/remotes/origin/"+branchOne); on != last {
		t.Fatalf("the clone has %q of GitHub's branch, want %s", on, last)
	}

	// A connect sends again only what is not on GitHub.
	h.cable.cut()
	m.waitLink(api.HostConnected)
	eventually(t, "the spool empty", func() bool { return m.Status().WaitingItems == 0 })

	if n := len(h.branchItems()); n != 2 {
		t.Fatalf("the hub got %d items, want 2", n)
	}
}

// TestBranch_ConnectSendsWaitingAgain: a branch the hub took but did not settle
// is sent again at the next connect, with the same commit.
func TestBranch_ConnectSendsWaitingAgain(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, m := vpsWith(t, rex)
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), hostd.StateDone)

	dir, c := rex.requests()[0].Cwd, client.New(m.socket)
	one := turn(t, c, "m1", dir, "one")

	eventually(t, "the hub took the item", func() bool {
		return len(h.branchItems()) == 1 && m.Status().WaitingItems == 0
	})

	h.cable.cut()
	eventually(t, "the item again", func() bool { return len(h.branchItems()) == 2 })

	if got := h.branchItems(); got[0].Commit != one || got[1].Commit != one {
		t.Fatalf("the hub got %+v; want %s twice", got, one)
	}
}

// TestBranch_StartReportsWhatCameMeanwhile: a commit made by hand while the
// daemon was stopped is reported, as outside, when it starts again.
func TestBranch_StartReportsWhatCameMeanwhile(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h := startHub(t)
	data := h.machine()
	m := run(t, data, hostd.Config{Launcher: launcher(rex)})
	m.waitLink(api.HostConnected)
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), hostd.StateDone)

	dir, c := rex.requests()[0].Cwd, client.New(m.socket)
	turn(t, c, "m1", dir, "one")

	eventually(t, "the first item", func() bool { return len(h.branchItems()) == 1 })
	must(t, m.stop())

	byHand := commitIn(t, dir, "by hand")

	run(t, data, hostd.Config{Launcher: launcher(rex)}).waitLink(api.HostConnected)
	eventually(t, "the item of the start", func() bool {
		got := h.branchItems()

		return got[len(got)-1].Commit == byHand
	})

	got := h.branchItems()
	if named := got[len(got)-1].Outside; len(named) != 1 || named[0].Commit != byHand {
		t.Fatalf("outside = %+v, want %s", named, byHand)
	}
}

// TestBranch_MissionEndCountsUpToTheLastTool: a mission that ends in the middle
// of a turn made only what its tools left (D27): a commit made after its last
// tool is outside, as after a lost Stop.
func TestBranch_MissionEndCountsUpToTheLastTool(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, m := vpsWith(t, rex)
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), hostd.StateDone)

	dir, c := rex.requests()[0].Cwd, client.New(m.socket)

	said(t, c, "m1", api.ActivityPrompt)
	commitIn(t, dir, "agent")
	said(t, c, "m1", api.ActivityToolEnd)

	byHand := commitIn(t, dir, "by hand")

	h.wantEnd(h.end("m1"), hostd.StateDone)

	eventually(t, "the item of the end", func() bool { return len(h.branchItems()) == 1 })

	it := h.branchItems()[0]
	if it.Commit != byHand || len(it.Outside) != 1 || it.Outside[0].Commit != byHand {
		t.Fatalf("the hub got %+v; want %s, outside only it", it, byHand)
	}
}

// TestBranch_OutsideCommitIsNamed: a commit made between two turns is named, and
// stays named by its patch when a turn rebases it.
func TestBranch_OutsideCommitIsNamed(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, m := vpsWith(t, rex)
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), hostd.StateDone)

	dir, c := rex.requests()[0].Cwd, client.New(m.socket)
	turn(t, c, "m1", dir, "one")

	byHand := commitIn(t, dir, "by hand")
	two := turn(t, c, "m1", dir, "two")

	eventually(t, "two items", func() bool { return len(h.branchItems()) == 2 })

	named := h.branchItems()[1].Outside
	if len(named) != 1 || named[0].Commit != byHand || named[0].Patch == "" || named[0].Subject != "by hand" {
		t.Fatalf("outside = %+v, want %s", named, byHand)
	}

	// In a turn the agent moves the commit by hand to the end of the branch.
	said(t, c, "m1", api.ActivityPrompt)
	gitIn(t, dir, "reset", "--quiet", "--hard", "HEAD~2")
	gitIn(t, dir, "cherry-pick", two)
	gitIn(t, dir, "cherry-pick", byHand)
	said(t, c, "m1", api.ActivityTurnEnd)

	eventually(t, "three items", func() bool { return len(h.branchItems()) == 3 })

	moved := h.branchItems()[2].Outside
	if len(moved) != 1 || moved[0].Commit == byHand || moved[0].Patch != named[0].Patch {
		t.Fatalf("after the rebase outside = %+v, want the patch %s", moved, named[0].Patch)
	}
}

// TestBranch_InterruptedTurnStaysTheAgents: the owner interrupts a turn after
// the agent committed in a tool (no Stop comes); the next prompt does not make
// that commit one made outside a turn. A commit made by hand after the agent's
// last tool, while no Stop came, is outside.
func TestBranch_InterruptedTurnStaysTheAgents(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, m := vpsWith(t, rex)
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), hostd.StateDone)

	dir, c := rex.requests()[0].Cwd, client.New(m.socket)

	said(t, c, "m1", api.ActivityPrompt)
	said(t, c, "m1", api.ActivityToolStart)
	commitIn(t, dir, "interrupted")
	said(t, c, "m1", api.ActivityToolEnd)

	byHand := commitIn(t, dir, "by hand")
	turn(t, c, "m1", dir, "next")

	eventually(t, "an item", func() bool { return len(h.branchItems()) == 1 })

	if named := h.branchItems()[0].Outside; len(named) != 1 || named[0].Commit != byHand {
		t.Fatalf("outside = %+v, want only %s", named, byHand)
	}
}

// TestBranch_MissionEndKeepsItsOwnCommit: while the branches' git is busy, a
// mission of a spec ends and the next one commits in a turn; the end reports
// the commit it ended at, and the next turn's commit is the agent's.
func TestBranch_MissionEndKeepsItsOwnCommit(t *testing.T) {
	t.Parallel()

	rex, url := &fakeRex{}, origin(t)
	h, m := vpsWith(t, rex)
	h.wantEnd(h.start1(launchOf("m1", specOne, url)), hostd.StateDone)

	dir, c := rex.requests()[0].Cwd, client.New(m.socket)
	first := turn(t, c, "m1", dir, "one")

	eventually(t, "the first item", func() bool { return len(h.branchItems()) == 1 })

	release := m.HoldBranches()

	h.wantEnd(h.end("m1"), hostd.StateDone)
	h.wantEnd(h.start1(launchOf("m2", specOne, url)), hostd.StateDone)

	last := turn(t, c, "m2", dir, "two")

	release()

	eventually(t, "the item of the second turn", func() bool {
		got := h.branchItems()

		return got[len(got)-1].Commit == last
	})

	got := h.branchItems()
	if it := got[len(got)-1]; len(it.Outside) != 0 || it.mission != "m2" || got[0].Commit != first {
		t.Fatalf("the hub got %+v; want %s of m2 with nothing outside", got, last)
	}
}

// TestBranch_HookDoesNotWaitForGit: while the branches' git is busy, the
// agent's hook is answered at once (G32), and the turn is still counted.
func TestBranch_HookDoesNotWaitForGit(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, m := vpsWith(t, rex)
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), hostd.StateDone)

	dir, c := rex.requests()[0].Cwd, client.New(m.socket)
	hook := func(kind string) {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()

		if err := c.PostActivity(ctx, api.MissionActivity{
			MissionID: "m1", At: time.Now(), Agent: agents.AgentClaude, AgentSessionID: "s1", Kind: kind,
		}); err != nil {
			t.Errorf("the hook waited for the branches' git: %v", err)
		}
	}

	release := m.HoldBranches()

	hook(api.ActivityPrompt)
	commitIn(t, dir, "work")
	hook(api.ActivityTurnEnd)
	release()

	if t.Failed() {
		return
	}

	eventually(t, "an item", func() bool { return len(h.branchItems()) == 1 })

	if named := h.branchItems()[0].Outside; len(named) != 0 {
		t.Fatalf("outside = %+v, want none", named)
	}
}

// TestBranch_LongQueueEndsInTime: the daemon ends within its bound while the
// branches' git has a long queue; what is left goes, and the next start
// reports the branches again.
func TestBranch_LongQueueEndsInTime(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	m := run(t, h.machine(), hostd.Config{})
	m.waitLink(api.HostConnected)

	m.QueueBranchWork(1000, time.Minute)

	start := time.Now()

	must(t, m.stop())

	if took := time.Since(start); took > 15*time.Second {
		t.Fatalf("the daemon took %s to end", took)
	}
}

// TestWorktree_RemovedWithoutCommits: a mission that committed nothing leaves no
// directory for good: its last commit is on GitHub, so the directory goes when its
// spec is closed, or 7 days after a mission without a spec ended. One with a commit
// that GitHub does not have stays.
func TestWorktree_RemovedWithoutCommits(t *testing.T) {
	t.Parallel()

	var later atomic.Int64

	rex, url, h := &fakeRex{}, origin(t), startHub(t)
	m := run(t, h.machine(), hostd.Config{Launcher: launcher(rex), Limit: 3, Now: func() time.Time { return time.Now().Add(time.Duration(later.Load())) }})
	m.waitLink(api.HostConnected)

	h.wantEnd(h.start1(launchOf("m1", "", url)), hostd.StateDone)
	h.wantEnd(h.start1(launchOf("m2", "", url)), hostd.StateDone)
	h.wantEnd(h.start1(launchOf("m3", specOne, url)), hostd.StateDone)

	empty, kept, spec := rex.requests()[0].Cwd, rex.requests()[1].Cwd, rex.requests()[2].Cwd
	commitIn(t, kept, "work")

	for _, id := range []string{"m1", "m2", "m3"} {
		h.wantEnd(h.end(id), hostd.StateDone)
		h.waitState(id, agents.MissionStatusStopped)
	}

	gone := func(dir string) bool { _, err := os.Stat(dir); return os.IsNotExist(err) }

	m.Closed(t.Context(), project, specOne)

	if !gone(spec) || gone(empty) {
		t.Fatalf("after the spec closed: %s gone %v, %s gone %v", spec, gone(spec), empty, gone(empty))
	}

	later.Store(int64(7*24*time.Hour + time.Minute))
	h.cable.cut()
	eventually(t, "the directory without commits gone", func() bool { return gone(empty) })

	if gone(kept) {
		t.Fatalf("%s with a commit not on GitHub is gone", kept)
	}

	eventually(t, "agentink-cli host status names what stays", func() bool { return len(m.Status().Kept) > 0 })

	if st := m.Status().Kept; len(st) != 1 || st[0].Dir != kept || st[0].Branch != "agentink/m2" || st[0].Reason != "1 commit is not on GitHub" {
		t.Fatalf("agentink-cli host status names %+v", st)
	}

	if all := gitIn(t, cloneOf(empty), "worktree", "list"); strings.Contains(all, empty) || strings.Contains(all, spec) {
		t.Fatalf("git still knows them:\n%s", all)
	}
}

// TestWorktree_RemovedOnlyWhenPushed: a closed spec's directory goes when it is
// clean and its last commit is on GitHub, and the ready ref with it.
func TestWorktree_RemovedOnlyWhenPushed(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, m := vpsWith(t, rex)
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), hostd.StateDone)

	dir, c := rex.requests()[0].Cwd, client.New(m.socket)
	last := turn(t, c, "m1", dir, "one")

	h.wantEnd(h.end("m1"), hostd.StateDone)
	h.waitState("m1", agents.MissionStatusStopped)

	m.Closed(t.Context(), project, specOne)

	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("a directory not on GitHub is gone: %v", err)
	}

	must(t, os.WriteFile(filepath.Join(dir, noteFile), []byte("not committed"), 0o600))
	h.wantEnd(h.send(&hostpb.Command{Body: &hostpb.Command_BranchSettled{BranchSettled: &hostpb.BranchSettled{MissionId: "m1", Commit: last}}}), hostd.StateDone)

	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("a directory with a file not committed is gone: %v", err)
	}

	if st := m.Status().Kept; len(st) != 1 || st[0].Reason != "a file is not committed" {
		t.Fatalf("agentink-cli host status names %+v", st)
	}

	must(t, os.Remove(filepath.Join(dir, noteFile)))
	m.Closed(t.Context(), project, specOne)

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the directory stays: %v", err)
	}

	if ready := refIn(t, cloneOf(dir), readyOne); ready != "" {
		t.Fatalf("the ready ref stays at %s", ready)
	}

	if st := m.Status().Kept; len(st) != 0 {
		t.Fatalf("agentink-cli host status still names %+v", st)
	}
}

// TestUninstall_NamesUnpushedBranches: a branch whose commits no branch_settled
// named is on this machine only, and is named; a settled one is not.
func TestUninstall_NamesUnpushedBranches(t *testing.T) {
	t.Parallel()

	rex, url := &fakeRex{}, origin(t)
	h := startHub(t)
	data := h.machine()
	m := run(t, data, hostd.Config{Launcher: launcher(rex)})
	m.waitLink(api.HostConnected)

	h.wantEnd(h.start1(launchOf("m1", specOne, url)), hostd.StateDone)
	h.wantEnd(h.start1(launchOf("m2", "INK-2", url)), hostd.StateDone)
	h.wantEnd(h.end("m1"), hostd.StateDone) // two run at once
	h.wantEnd(h.start1(launchOf("m3", "INK-3", url)), hostd.StateDone)

	c := client.New(m.socket)
	pushed := turn(t, c, "m1", rex.requests()[0].Cwd, "one")
	turn(t, c, "m2", rex.requests()[1].Cwd, "two", "three")
	dropped := turn(t, c, "m3", rex.requests()[2].Cwd, "four")

	h.wantEnd(h.send(&hostpb.Command{Body: &hostpb.Command_BranchSettled{BranchSettled: &hostpb.BranchSettled{MissionId: "m1", Commit: pushed}}}), hostd.StateDone)
	h.wantEnd(h.send(&hostpb.Command{Body: &hostpb.Command_BranchSettled{BranchSettled: &hostpb.BranchSettled{MissionId: "m3", Commit: dropped, Dropped: true}}}), hostd.StateDone)
	must(t, m.stop())

	got, err := hostd.UnpushedBranches(t.Context(), data)
	must(t, err)

	if len(got) != 1 || got[0] != (hostd.Unpushed{Project: project, Branch: "agentink/INK-2", Commits: 2}) {
		t.Fatalf("unpushed = %+v", got)
	}
}
