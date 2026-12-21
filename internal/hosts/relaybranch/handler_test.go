package relaybranch_test

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/hosts/relaybranch"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestBranch_PushesOnlyItsOwnBranch(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	// The clone has more than the branch: a tag, another branch, a change on main.
	commit := w.commit("change", map[string]string{fileA: goSource})
	gitIn(t, w.clone, "tag", "-a", "-m", "v", "v9", commit)
	gitIn(t, w.clone, "branch", "agentink/INK-31")
	gitIn(t, w.clone, "update-ref", "refs/heads/main", commit)
	before := w.onGitHub("refs/heads/main")

	got := w.push()

	wantState(t, got, api.BranchPushed)

	if w.onGitHub("refs/heads/"+branch) != commit || got.Commit != commit || got.Commits != 1 {
		t.Fatalf("GitHub has %q, the panel %+v; want %s", w.onGitHub("refs/heads/"+branch), got, commit)
	}

	if refs := w.refsOnGitHub(); !slices.Equal(refs, []string{"refs/heads/" + branch, "refs/heads/main"}) {
		t.Fatalf("GitHub has %v", refs)
	}

	if w.onGitHub("refs/heads/main") != before {
		t.Fatal("main moved on GitHub")
	}

	pushes := w.calls("push")
	if len(pushes) != 1 {
		t.Fatalf("pushes: %d", len(pushes))
	}

	args, _, _ := strings.Cut(pushes[0], "\n")
	if !strings.HasSuffix(args, " -- "+w.github+" "+commit+":refs/heads/"+branch) ||
		!strings.Contains(args, " --force-with-lease=refs/heads/"+branch+": ") || strings.Contains(args, "refs/tags") || strings.Contains(args, " --tags") {
		t.Fatalf("push: %s", args)
	}

	if w.commands.sent[0] != (settled{vps1, mission, commit, false}) {
		t.Fatalf("the machine was told %+v", w.commands.sent)
	}
}

func TestBranch_OnlyReportedCommitLeaves(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	reported := w.commit("turn", map[string]string{fileA: goSource})
	w.ready()

	// The agent goes on committing while the hub fetches: the ready ref stays.
	later := w.commit("in a turn", map[string]string{fileB: goSource})

	if got := w.report(vps1, mission, w.item(reported)); got.Refused != "" {
		t.Fatal(got.Refused)
	}

	wantState(t, w.drain(), api.BranchPushed)

	if w.onGitHub("refs/heads/"+branch) != reported {
		t.Fatalf("GitHub has %s", w.onGitHub("refs/heads/"+branch))
	}

	if w.onGitHub(later) != "" {
		t.Fatal("a commit of a turn that did not end reached GitHub")
	}

	// A ready ref newer than the item: the hub waits for the machine's report.
	w.ready()

	again := w.commit("next", map[string]string{"c.go": goSource})
	if got := w.report(vps1, mission, w.item(later)); got.Refused != "" {
		t.Fatal(got.Refused)
	}

	gitIn(t, w.clone, "update-ref", "refs/agentink/ready/"+branch, again)

	got := w.drain()
	wantState(t, got, api.BranchWaiting)

	if !strings.Contains(got.Error, "newer") || w.onGitHub("refs/heads/"+branch) != reported {
		t.Fatalf("%+v, GitHub at %s", got, w.onGitHub("refs/heads/"+branch))
	}
}

func TestBranch_HostNeverChoosesTheAddress(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	commit := w.commit("change", map[string]string{fileA: goSource})

	for _, dir := range []string{"-oProxyCommand=touch /tmp/x", "relative/dir", "/srv/../etc", "/srv/a b", "/srv/x;id", "ssh://evil.example/x", "/srv/./x", "/srv/x/"} {
		raw := []byte(`{"repo_dir":` + quote(dir) + `,"commit":"` + commit + `"}`)
		if got := w.report(vps1, mission, raw); got.Refused == "" {
			t.Fatalf("%q was taken", dir)
		}
	}

	if w.log("ssh") != "" || len(w.calls("fetch")) != 0 {
		t.Fatal("a refused item started a process")
	}

	w.ready()
	wantState(t, w.push(), api.BranchPushed)

	// The machine is reached where the owner said, and the branch goes to the
	// Mac project's origin.
	ssh := strings.Fields(w.log("ssh"))
	if !slices.Contains(ssh, "vps@vps-1.example") || !slices.Contains(ssh, "2222") {
		t.Fatalf("ssh: %v", ssh)
	}

	push, _, _ := strings.Cut(w.calls("push")[0], "\n")
	if !strings.Contains(push, " -- "+w.github+" ") {
		t.Fatalf("push: %s", push)
	}
}

func quote(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

func TestBranch_HoldsPushOnKeyInAnyCommit(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	w.commit("key", map[string]string{fileA: "package a\n\nconst x = 1\nconst key = \"" + awsKey + "\"\n"})
	w.commit("no key", map[string]string{fileA: goSource})

	got := w.push()
	wantState(t, got, api.BranchHeld)

	if len(got.Held) != 1 {
		t.Fatalf("held: %+v", got.Held)
	}

	f := got.Held[0]
	if f.Kind != api.FindingSecret || f.File != fileA || f.Line != 4 || f.Rule != "aws-access-key" || f.Commit != "" || f.Subject != "" {
		t.Fatalf("finding: %+v", f)
	}

	if w.onGitHub("refs/heads/"+branch) != "" || len(w.calls("push")) != 0 {
		t.Fatal("a held branch went out")
	}

	if got.Commits != 2 {
		t.Fatalf("commits: %d", got.Commits)
	}

	// The key's value is nowhere the hub writes or says.
	wantNowhere(t, w, awsKey)
}

// TestBranch_HoldsWhatItCannotCheck: a branch with more commits than the hub
// checks, or whose check runs out of time, is held with the reason and the
// number of its commits; the finding says nothing of what is in them. The
// owner may push them unchecked (DQ8).
func TestBranch_HoldsWhatItCannotCheck(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, first, reason string
		limit               func(g *relaybranch.Git)
	}{
		{"commits", "const key = \"" + awsKey + "\"\n", "3 commits new to GitHub, more than the 2 the hub checks: push some of them from the Mac yourself", func(g *relaybranch.Git) { g.MaxCommits = 2 }},
		{"time", goSource, "the check took longer than 1ns; the hub checks again later", func(g *relaybranch.Git) { g.CheckBudget = time.Nanosecond }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			tc.limit(w.git)

			w.commit("one", map[string]string{fileA: tc.first})
			w.commit("two", map[string]string{fileB: goSource})
			head := w.commit("three", map[string]string{fileA: goSource})

			got := w.push()
			wantState(t, got, api.BranchHeld)

			if !slices.Equal(kinds(got), []string{api.FindingUnchecked}) || got.Held[0].Final || !strings.Contains(got.Error, tc.reason) || got.Commits != 3 {
				t.Fatalf("held: %+v", got)
			}

			if w.onGitHub("refs/heads/"+branch) != "" || len(w.calls("push")) != 0 {
				t.Fatal("an unchecked branch went out")
			}

			wantNowhere(t, w, awsKey)

			if err := w.release(ids(got)...); err != nil {
				t.Fatalf("release: %v", err)
			}

			// Out, it says it went unchecked, and no more what to do about it.
			pushed := w.drain()
			wantState(t, pushed, api.BranchPushed)

			if !strings.HasPrefix(pushed.Error, "pushed with commits the hub did not check: ") ||
				strings.Contains(pushed.Error, "yourself") || strings.Contains(pushed.Error, "again later") {
				t.Fatalf("pushed says: %q", pushed.Error)
			}

			if w.onGitHub("refs/heads/"+branch) != head {
				t.Fatal("the released branch did not go out")
			}
		})
	}
}

// TestBranch_UncheckedReleaseKeepsOtherFindings: a release of commits the hub
// did not check lets out nothing that a check that runs finds.
func TestBranch_UncheckedReleaseKeepsOtherFindings(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.git.CheckBudget = time.Nanosecond
	w.commit("key", map[string]string{fileA: "const key = \"" + awsKey + "\"\n"})

	got := w.push()
	if !slices.Equal(kinds(got), []string{api.FindingUnchecked}) {
		t.Fatalf("held: %+v", got)
	}

	w.git.CheckBudget = 0

	if err := w.release(ids(got)...); err != nil {
		t.Fatal(err)
	}

	got = w.drain()
	wantState(t, got, api.BranchHeld)

	if !slices.Equal(kinds(got), []string{api.FindingSecret}) || len(w.calls("push")) != 0 {
		t.Fatalf("after the release: %+v", got)
	}
}

// TestBranch_UncheckedByTimeTriesAgain: a check that ran out of time is tried
// again on the schedule of a network failure, and at once when the owner asks.
func TestBranch_UncheckedByTimeTriesAgain(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.git.CheckBudget = time.Nanosecond
	w.commit("one", map[string]string{fileA: goSource})
	wantState(t, w.push(), api.BranchHeld)

	checks := len(w.calls("rev-list"))

	for _, wait := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour} {
		w.now = w.now.Add(wait - time.Second)
		w.drain()

		if len(w.calls("rev-list")) != checks {
			t.Fatalf("checked again before %s", wait)
		}

		w.now = w.now.Add(time.Second)
		wantState(t, w.drain(), api.BranchHeld)

		if checks++; len(w.calls("rev-list")) != checks {
			t.Fatalf("not checked again after %s", wait)
		}
	}

	w.git.CheckBudget = 0

	if err := w.release(); err != nil {
		t.Fatal(err)
	}

	wantState(t, w.drain(), api.BranchPushed)
}

// TestBranch_TooManyCommitsWaitForTheOwner: a retry cannot make a branch
// shorter, so the hub does not try one by itself; the owner's retry checks again.
func TestBranch_TooManyCommitsWaitForTheOwner(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.git.MaxCommits = 1
	w.commit("one", map[string]string{fileA: goSource})
	w.commit("two", map[string]string{fileB: goSource})
	wantState(t, w.push(), api.BranchHeld)

	checks := len(w.calls("rev-list"))
	w.now = w.now.Add(2 * time.Hour)
	wantState(t, w.drain(), api.BranchHeld)

	if len(w.calls("rev-list")) != checks {
		t.Fatal("checked again by itself")
	}

	w.git.MaxCommits = 0 // the owner pushed some of them by hand, say

	if err := w.release(); err != nil {
		t.Fatal(err)
	}

	wantState(t, w.drain(), api.BranchPushed)
}

// TestBranch_HubGitCallsAreBounded: a git call on the hub's own repository that
// runs out of its time is tried again later, and says so; nothing goes out.
func TestBranch_HubGitCallsAreBounded(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.git.LocalTimeout = 5 * time.Second
	w.gitDoes("slow", "* rev-parse --verify --quiet refs/hosts/*")
	w.commit("one", map[string]string{fileA: goSource})

	got := w.push()
	wantState(t, got, api.BranchWaiting)

	if !strings.Contains(got.Error, "took too long") || strings.Contains(got.Error, "newer commit") || len(w.calls("push")) != 0 {
		t.Fatalf("past its time: %+v", got)
	}

	// It is tried again by itself.
	w.flag("git-slow", false)
	w.now = w.now.Add(time.Minute)
	wantState(t, w.drain(), api.BranchPushed)
}

// TestBranch_UnreadableWorkflowsHold: when git cannot read a .github or where
// the branch left main, the check does not take it for none; a new or deleted
// workflow never goes out unseen. Each lookup fails on its own.
func TestBranch_UnreadableWorkflowsHold(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		noCI   bool // GitHub's main has no .github
		files  map[string]string
		hidden func(w *world, commit string) string
	}{
		{"the commit's", true, map[string]string{workflowX: "on: pull_request\n"}, func(_ *world, commit string) string { return "*" + commit + ":.github *" }},
		{"main's", false, map[string]string{workflowCI: ""}, func(w *world, _ string) string { return "*" + w.onGitHub("refs/heads/main") + ":.github *" }},
		{"merge-base", false, map[string]string{workflowCI: ""}, func(*world, string) string { return "* merge-base --all *" }},
		{"default-branch", false, map[string]string{workflowCI: ""}, func(*world, string) string { return "*refs/remotes/origin/HEAD^*" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)

			if tc.noCI {
				w.commit("no ci", map[string]string{workflowCI: ""})
				gitIn(t, w.clone, "push", "--quiet", "origin", "HEAD:main")
			}

			w.gitDoes("fail", tc.hidden(w, w.commit("ci", tc.files)))

			got := w.push()
			wantState(t, got, api.BranchFailed)

			if !strings.Contains(got.Error, "cannot read") || len(w.calls("push")) != 0 {
				t.Fatalf("%+v", got)
			}
		})
	}
}

// TestBranch_MacGitCallsAreBounded: the hub's own git calls that read the
// project on the Mac, or make the hub's repository, end in their time and are
// tried again later.
func TestBranch_MacGitCallsAreBounded(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ name, slow string }{
		{"origin", "* config --get remote.origin.url *"},
		{"settings", "* config -z --get-regexp *"},
		{"init", "* init --quiet --bare *"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			w.git.LocalTimeout = 5 * time.Second
			w.gitDoes("slow", tc.slow)
			w.commit("one", map[string]string{fileA: goSource})

			got := w.push()
			wantState(t, got, api.BranchWaiting)

			if !strings.Contains(got.Error, "took too long") {
				t.Fatalf("%+v", got)
			}

			w.flag("git-slow", false)
			w.now = w.now.Add(time.Minute)
			wantState(t, w.drain(), api.BranchPushed)
		})
	}
}

// TestBranch_WaitingSaysWhereTheCommitsAre: a waiting branch says whether the
// hub holds its commit yet, or the commits are on the machine only.
func TestBranch_WaitingSaysWhereTheCommitsAre(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.overSSH()
	w.flag("ssh-down", true)
	w.commit("one", map[string]string{fileA: goSource})

	got := w.push()
	if got.State != api.BranchWaiting || got.Copied {
		t.Fatalf("the machine out of reach: %+v", got)
	}

	// The hub has the commit, and its check ran out of time.
	w.flag("ssh-down", false)
	w.git.LocalTimeout = 5 * time.Second
	w.gitDoes("slow", "* rev-list *")
	w.now = w.now.Add(time.Minute)

	got = w.drain()
	if got.State != api.BranchWaiting || !got.Copied || !strings.Contains(got.Error, "took too long") {
		t.Fatalf("the check out of time: %+v", got)
	}

	// GitHub out of reach: the hub still has it.
	w.flag("git-slow", false)
	w.flag("ghssh-down", true)
	w.now = w.now.Add(5 * time.Minute)

	got = w.drain()
	if got.State != api.BranchWaiting || !got.Copied || !strings.HasPrefix(got.Error, "GitHub: ") {
		t.Fatalf("GitHub out of reach: %+v", got)
	}

	// A new commit is on the machine only until the hub fetches it.
	w.commit("two", map[string]string{fileB: goSource})
	w.report(vps1, mission, w.item(w.ready()))

	if got = w.view(); got.State != api.BranchWaiting || got.Copied {
		t.Fatalf("a new commit: %+v", got)
	}
}

// TestBranch_CopyOfALaterReportCounts: the copy the hub fetched of a commit
// newer than the one reported holds the commit the machine reports next.
func TestBranch_CopyOfALaterReportCounts(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	first := w.commit("one", map[string]string{fileA: goSource})
	second := w.commit("two", map[string]string{fileB: goSource})
	w.ready()
	w.report(vps1, mission, w.item(first))

	got := w.drain()
	if got.State != api.BranchWaiting || got.Copied || !strings.Contains(got.Error, "newer commit") {
		t.Fatalf("a newer commit: %+v", got)
	}

	w.git.LocalTimeout = 5 * time.Second
	w.gitDoes("slow", "* rev-list *")
	w.report(vps1, mission, w.item(second))

	got = w.drain()
	if got.State != api.BranchWaiting || !got.Copied || w.sshCalls() != 1 {
		t.Fatalf("its report: %+v, %d fetches", got, w.sshCalls())
	}
}

// TestBranch_FailedInitLeavesNoRepository: an init that fails leaves no folder
// that would pass for the hub's repository next time.
func TestBranch_FailedInitLeavesNoRepository(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	repo := filepath.Join(w.data, "git", project+".git")
	w.gitDoes("fail", "* init --quiet --bare *")
	w.commit("one", map[string]string{fileA: goSource})

	got := w.push()
	wantState(t, got, api.BranchFailed)

	if !strings.HasPrefix(got.Error, "the hub's repository: ") {
		t.Fatalf("%+v", got)
	}

	if _, err := os.Stat(repo); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a failed init left %s: %v", repo, err)
	}

	w.flag("git-fail", false)

	if err := w.release(); err != nil {
		t.Fatal(err)
	}

	wantState(t, w.drain(), api.BranchPushed)
}

// TestBranch_FailedInitKeepsTheRepository: a repository that lost its HEAD is
// made again in place; when that fails, it stays, with the machines' copies in
// it (a revoked machine's may be the only one).
func TestBranch_FailedInitKeepsTheRepository(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.commit("one", map[string]string{fileA: goSource})
	wantState(t, w.push(), api.BranchPushed)

	repo := filepath.Join(w.data, "git", project+".git")
	copyRef := "refs/hosts/" + vps1 + "/" + branch
	had := gitIn(t, repo, "rev-parse", copyRef)

	if err := os.Remove(filepath.Join(repo, "HEAD")); err != nil {
		t.Fatal(err)
	}

	w.gitDoes("fail", "* init --quiet --bare *")
	w.commit("two", map[string]string{fileB: goSource})
	wantState(t, w.push(), api.BranchFailed)

	if err := os.WriteFile(filepath.Join(repo, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatalf("the repository is gone: %v", err)
	}

	if kept := gitIn(t, repo, "rev-parse", copyRef); kept != had {
		t.Fatalf("the copy is %q, was %q", kept, had)
	}
}

// TestBranch_NoOriginWaitsForTheOwner: a project on the Mac without an origin
// fails and says so; no retry can give it one.
func TestBranch_NoOriginWaitsForTheOwner(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	gitIn(t, w.mac, "remote", "remove", "origin")
	w.commit("one", map[string]string{fileA: goSource})

	got := w.push()
	wantState(t, got, api.BranchFailed)

	if got.Error != "the project on the Mac: git names no origin" {
		t.Fatalf("%+v", got)
	}
}

// TestBranch_TerminalCommitsAreInTheBudget: the commits made outside a turn are
// part of the one check: past its budget, the branch is unchecked, and what was
// found holds all the same.
func TestBranch_TerminalCommitsAreInTheBudget(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.git.CheckBudget = 5 * time.Second
	w.gitDoes("slow", "* log -1 --format=%s *")

	mine := w.commit("by hand", map[string]string{fileB: goSource})

	got := w.push(api.OutsideCommit{Commit: mine, Patch: w.patchOf(mine)})
	wantState(t, got, api.BranchHeld)

	// The budget cut the reading of its subject.
	if !slices.Equal(kinds(got), []string{api.FindingTerminal, api.FindingUnchecked}) || got.Held[0].Subject != "" || !strings.Contains(got.Error, "longer than") {
		t.Fatalf("held: %+v", got)
	}
}

// TestBranch_FoundBeforeTheBudgetEndHolds: what the check found before its
// budget ran out holds; a release of the unchecked commits alone lets out nothing.
func TestBranch_FoundBeforeTheBudgetEndHolds(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.git.CheckBudget = 5 * time.Second
	w.gitDoes("slow", "* merge-base --all *")
	w.commit("key", map[string]string{fileK: "const k = \"" + awsKey + "\"\n"})

	got := w.push()
	if !slices.Equal(kinds(got), []string{api.FindingSecret, api.FindingUnchecked}) {
		t.Fatalf("held: %+v", got)
	}

	if err := w.release(got.Held[1].Finding); !errors.Is(err, relaybranch.ErrChanged) {
		t.Fatalf("release: %v", err)
	}

	if len(w.calls("push")) != 0 {
		t.Fatal("the key went out")
	}

	wantNowhere(t, w, awsKey)
}

// TestBranch_UncheckedReleaseIsForItsCommit: the owner's word on unchecked
// commits is for the commit shown; a later one is held again.
func TestBranch_UncheckedReleaseIsForItsCommit(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.git.MaxCommits = 1
	w.commit("one", map[string]string{fileA: goSource})
	w.commit("two", map[string]string{fileB: goSource})

	if err := w.release(ids(w.push())...); err != nil {
		t.Fatal(err)
	}

	wantState(t, w.drain(), api.BranchPushed)

	w.commit("three", map[string]string{fileA: goSource + "// 3\n"})
	w.commit("four", map[string]string{fileB: goSource + "// 4\n"})

	got := w.push()
	if !slices.Equal(kinds(got), []string{api.FindingUnchecked}) || len(w.calls("push")) != 1 {
		t.Fatalf("the later commit: %+v", got)
	}
}

// TestBranch_HeldRetryWaitsItsTime: a branch held for a check that ran out of
// time is checked again when its retry is due, not when a machine connects.
func TestBranch_HeldRetryWaitsItsTime(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.git.CheckBudget = time.Nanosecond
	w.commit("one", map[string]string{fileA: goSource})
	w.report(vps1, mission, w.item(w.ready()))
	w.gitDoes("hold", "* rev-list *")

	done := make(chan struct{})

	go func() { defer close(done); w.h.Drain(t.Context()) }()

	for end := time.Now().Add(30 * time.Second); !fileIn(w.logs, "holding"); {
		if time.Now().After(end) {
			t.Fatal("the hub did not check")
		}

		time.Sleep(10 * time.Millisecond)
	}

	w.h.Connected(vps1) // during the check
	w.flag("go", true)
	<-done

	wantState(t, w.view(), api.BranchHeld)

	if n := len(w.calls("rev-list")); n != 1 {
		t.Fatalf("checked %d times in one drain", n)
	}
}

// TestBranch_ReleasedUncheckedStillSaysWhy: after a release of unchecked
// commits, a check that finds something new says it did not finish.
func TestBranch_ReleasedUncheckedStillSaysWhy(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, reason string
		limit        func(g *relaybranch.Git)
	}{
		{"time", "longer than", func(g *relaybranch.Git) { g.CheckBudget = time.Nanosecond }},
		{"commits", "more than the 1", func(g *relaybranch.Git) { g.MaxCommits = 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			tc.limit(w.git)
			w.commit("one", map[string]string{fileA: goSource})
			w.commit("two", map[string]string{fileB: goSource})

			if err := w.release(ids(w.push())...); err != nil {
				t.Fatal(err)
			}

			// Someone pushes to GitHub's branch meanwhile.
			other := filepath.Join(t.TempDir(), "other")
			gitIn(t, t.TempDir(), "clone", "--quiet", w.github, other)
			gitIn(t, other, "commit", "--quiet", "--allow-empty", "-m", "theirs")
			gitIn(t, other, "push", "--quiet", "origin", "HEAD:refs/heads/"+branch)

			got := w.drain()
			if !slices.Equal(kinds(got), []string{api.FindingRemote}) || !strings.Contains(got.Error, tc.reason) {
				t.Fatalf("held: %+v", got)
			}
		})
	}
}

// TestBranch_HeldRetryKeepsItsHoldOffline: a scheduled check of a held branch
// that cannot reach GitHub keeps the hold and its buttons, and tries again later.
func TestBranch_HeldRetryKeepsItsHoldOffline(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.overSSH()
	w.git.CheckBudget = time.Nanosecond
	w.commit("one", map[string]string{fileA: goSource})

	held := w.push()
	wantState(t, held, api.BranchHeld)

	w.flag("ghssh-down", true)
	w.now = w.now.Add(time.Minute)

	// The hold and its findings stay; the reason is the new one.
	got := w.drain()
	if got.State != api.BranchHeld || !slices.Equal(ids(got), ids(held)) {
		t.Fatalf("offline: %+v", got)
	}

	if !strings.Contains(got.Error, "GitHub: ") || !strings.HasSuffix(got.Error, "; the hub checks again later") ||
		strings.Contains(got.Error, "took longer") {
		t.Fatalf("offline says: %q", got.Error)
	}

	// The next try is on the schedule: five minutes on.
	w.flag("ghssh-down", false)
	w.git.CheckBudget = 0
	w.now = w.now.Add(5*time.Minute - time.Second)
	wantState(t, w.drain(), api.BranchHeld)

	w.now = w.now.Add(time.Second)
	wantState(t, w.drain(), api.BranchPushed)
}

// wantNowhere checks that text is in no event, record or answer of the hub.
func wantNowhere(t *testing.T, w *world, text string) {
	t.Helper()

	for _, e := range w.bus.events {
		if strings.Contains(string(e.Data), text) {
			t.Fatalf("%s holds it: %s", e.Type, e.Data)
		}
	}

	_ = filepath.WalkDir(filepath.Join(w.data, "branches"), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			raw, _ := os.ReadFile(path) //nolint:gosec // the test's own folder
			if strings.Contains(string(raw), text) {
				t.Fatalf("%s holds it", path)
			}
		}

		return nil
	})
}

func TestBranch_ReleasedFindingGoesOut(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	w.commit("key", map[string]string{fileA: "const key = \"" + awsKey + "\"\n"})
	w.commit("ci", map[string]string{workflowX: "on: pull_request\n"})

	got := w.push()
	wantState(t, got, api.BranchHeld)

	if !slices.Equal(kinds(got), []string{api.FindingCIFile, api.FindingSecret}) {
		t.Fatalf("held: %+v", got.Held)
	}

	// Only exactly the list shown releases.
	if err := w.release(got.Held[0].Finding); !errors.Is(err, relaybranch.ErrChanged) {
		t.Fatalf("a part of the list: %v", err)
	}

	if err := w.release(append(ids(got), "other")...); !errors.Is(err, relaybranch.ErrChanged) {
		t.Fatalf("a longer list: %v", err)
	}

	if err := w.release(ids(got)...); err != nil {
		t.Fatal(err)
	}

	if err := w.release(ids(got)...); !errors.Is(err, relaybranch.ErrChanged) {
		t.Fatalf("a second release: %v", err)
	}

	got = w.drain()
	wantState(t, got, api.BranchPushed)

	if w.onGitHub("refs/heads/"+branch) != got.Commit {
		t.Fatal("not on GitHub")
	}

	// The released workflow stays different from main's: the agent's next commit,
	// code only, goes out without a new release.
	w.commit("code", map[string]string{fileB: goSource})

	if got = w.push(); got.State != api.BranchPushed {
		t.Fatalf("a commit after a released one: %+v", got)
	}

	// A new commit with the same key in the same file stays released.
	w.commit("key again", map[string]string{fileA: "const key = \"" + awsKey + "\"\n\nconst other = 1\n"})

	if got = w.push(); got.State != api.BranchPushed {
		t.Fatalf("the same key in the same file: %+v", got)
	}

	// A changed workflow is held again.
	w.commit("ci again", map[string]string{workflowX: "on: push\njobs: {}\n"})

	got = w.push()
	wantState(t, got, api.BranchHeld)

	if !slices.Equal(kinds(got), []string{api.FindingCIFile}) {
		t.Fatalf("held: %+v", got.Held)
	}
}

func TestBranch_HoldsPushWithWorkflowFile(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	w.commit("ci", map[string]string{workflowX: "on: push\n"})

	got := w.push()
	wantState(t, got, api.BranchHeld)

	if len(got.Held) != 1 || got.Held[0].Kind != api.FindingCIFile || got.Held[0].File != workflowX {
		t.Fatalf("held: %+v", got.Held)
	}
}

func TestBranch_HoldsWorkflowWithAnyName(t *testing.T) {
	t.Parallel()

	t.Run("a name git would quote", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.commit("ci", map[string]string{".github/workflows/ż.yml": "on: push\n"})

		got := w.push()
		wantState(t, got, api.BranchHeld)

		if got.Held[0].File != ".github/workflows/ż.yml" {
			t.Fatalf("held: %+v", got.Held)
		}
	})

	t.Run("a deleted .github", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.commit("no ci", map[string]string{workflowCI: ""})

		got := w.push()
		wantState(t, got, api.BranchHeld)

		if got.Held[0].Kind != api.FindingCIFile || got.Held[0].File != workflowCI {
			t.Fatalf("held: %+v", got.Held)
		}
	})

	t.Run("a merge that brings an older file back", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)

		// GitHub's main changes its workflow; the branch merges it, keeping its own.
		w.onMain(map[string]string{workflowCI: "on: [push, pull_request]\n"})
		gitIn(t, w.clone, "fetch", "--quiet", "origin")
		gitIn(t, w.clone, "merge", "--quiet", "-s", "ours", "-m", "merge main", "origin/main")

		got := w.push()
		wantState(t, got, api.BranchHeld)

		if got.Held[0].Kind != api.FindingCIFile {
			t.Fatalf("held: %+v", got.Held)
		}
	})
}

// onMain is a commit someone else pushed to GitHub's main.
func (w *world) onMain(files map[string]string) string {
	w.t.Helper()

	other := filepath.Join(w.t.TempDir(), "other")
	gitIn(w.t, w.t.TempDir(), "clone", "--quiet", w.github, other)

	for name, text := range files {
		write(w.t, other, name, text)
		gitIn(w.t, other, "add", "--", name)
	}

	gitIn(w.t, other, "commit", "--quiet", "-m", "on main")
	gitIn(w.t, other, "push", "--quiet", "origin", "main")

	return gitIn(w.t, other, "rev-parse", "HEAD")
}

// TestBranch_AddedPlusLineIsNoHeader: an added line that reads as a file's
// header in the patch (+++ ...) is the file's text; a key after it is found, in
// the file it is in, in a commit and in a merge.
func TestBranch_AddedPlusLineIsNoHeader(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ name, line string }{
		{"commit-no-file", "++ /dev/null"},
		{"commit-other-file", "++ b/x.go"},
		{"merge-no-file", "+ /dev/null"},
		{"merge-other-file", "+ b/x.go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			text := goSource + tc.line + "\nconst key = \"" + awsKey + "\"\n"

			if strings.HasPrefix(tc.name, "merge") {
				w.commit("work", map[string]string{"b.go": goSource})
				w.onMain(map[string]string{"m.txt": "m\n"})
				gitIn(t, w.clone, "fetch", "--quiet", "origin")
				gitIn(t, w.clone, "merge", "--quiet", "--no-commit", "--no-ff", "origin/main")
			}

			w.commit("key", map[string]string{fileA: text})

			got := w.push()
			wantState(t, got, api.BranchHeld)

			if f := got.Held; len(f) != 1 || f[0].Kind != api.FindingSecret || f[0].File != fileA || f[0].Line != 3 {
				t.Fatalf("held: %+v", f)
			}
		})
	}
}

func TestBranch_MergedMainIsNotChecked(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	// The branch starts from the older main and commits once.
	w.commit("work", map[string]string{fileA: goSource})

	// main changes its workflow and holds a key of its own (a test fixture, say).
	w.onMain(map[string]string{
		workflowCI:         "on: [push, pull_request]\n",
		"fixtures/key.txt": awsKey + "\n",
	})

	got := w.push()
	wantState(t, got, api.BranchPushed) // made from an older main: not held

	// main merged into the branch.
	gitIn(t, w.clone, "fetch", "--quiet", "origin")
	gitIn(t, w.clone, "merge", "--quiet", "--no-edit", "origin/main")

	got = w.push()
	wantState(t, got, api.BranchPushed)

	if got.Commits != 1 {
		t.Fatalf("commits checked: %d, want the merge only", got.Commits)
	}
}

func TestBranch_HoldsPushWithSpecFile(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	w.commit("spec", map[string]string{"docs/specs/INK-30-shop.md": "# INK-30\n", "docs/other/INK-30.md": "x\n"})

	got := w.push()
	wantState(t, got, api.BranchHeld)

	// The panel learns from the hub that no release lets it out.
	if len(got.Held) != 1 || got.Held[0].Kind != api.FindingSpecFile || got.Held[0].File != "docs/specs/INK-30-shop.md" || !got.Held[0].Final {
		t.Fatalf("held: %+v", got.Held)
	}

	if err := w.release(ids(got)...); !errors.Is(err, relaybranch.ErrSpecFile) {
		t.Fatalf("release: %v", err)
	}

	// The agent takes the file out of the commit: the branch goes out.
	gitIn(t, w.clone, "reset", "--quiet", "--hard", "HEAD~1")
	w.commit("no spec", map[string]string{fileB: goSource})

	wantState(t, w.push(), api.BranchPushed)
}

// patchOf is the machine's patch id of a commit.
func (w *world) patchOf(commit string) string {
	w.t.Helper()

	show := exec.CommandContext(w.t.Context(), "git", "-C", w.clone, "show", commit) //nolint:gosec // the test's own arguments

	out, err := show.Output()
	if err != nil {
		w.t.Fatal(err)
	}

	id := exec.CommandContext(w.t.Context(), "git", "-C", w.clone, "patch-id", "--stable") //nolint:gosec // the test's own arguments
	id.Stdin = strings.NewReader(string(out))

	got, err := id.Output()
	if err != nil {
		w.t.Fatal(err)
	}

	return strings.Fields(string(got))[0]
}

func TestBranch_TerminalCommitWaitsForOwner(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	mine := w.commit("próba", map[string]string{"t.go": goSource})
	w.commit("turn", map[string]string{fileA: goSource})

	got := w.push(api.OutsideCommit{Commit: mine, Patch: w.patchOf(mine), Subject: "ignored: the hub reads its own"})
	wantState(t, got, api.BranchHeld)

	f := got.Held[0]
	if len(got.Held) != 1 || f.Kind != api.FindingTerminal || f.Commit != mine || f.Subject != "próba" {
		t.Fatalf("held: %+v", got.Held)
	}

	if err := w.release(ids(got)...); err != nil {
		t.Fatal(err)
	}

	wantState(t, w.drain(), api.BranchPushed)
}

func TestBranch_ReleaseSurvivesRebase(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	mine := w.commit("próba", map[string]string{"t.go": goSource})
	w.commit("key", map[string]string{fileK: "const k = \"" + awsKey + "\"\n"})

	got := w.push(api.OutsideCommit{Commit: mine, Patch: w.patchOf(mine)})
	wantState(t, got, api.BranchHeld)

	if err := w.release(ids(got)...); err != nil {
		t.Fatal(err)
	}

	// Before the push, main moves and the agent rebases: every commit is new.
	w.onMain(map[string]string{"README.md": "hello again\n"})
	gitIn(t, w.clone, "fetch", "--quiet", "origin")
	gitIn(t, w.clone, "rebase", "--quiet", "origin/main")

	rebased := gitIn(t, w.clone, "rev-parse", "HEAD~1")
	if rebased == mine {
		t.Fatal("the rebase kept the commit")
	}

	got = w.push(api.OutsideCommit{Commit: rebased, Patch: w.patchOf(rebased)})
	wantState(t, got, api.BranchPushed)
}

func TestBranch_RewrittenBranchUsesLease(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	first := w.commit("first", map[string]string{fileA: goSource})
	wantState(t, w.push(), api.BranchPushed)

	// The agent rewrites the branch: what GitHub has is the commit last pushed.
	gitIn(t, w.clone, "commit", "--quiet", "--amend", "-m", "first, again")

	got := w.push()
	wantState(t, got, api.BranchPushed)

	if w.onGitHub("refs/heads/"+branch) != got.Commit || got.Commit == first {
		t.Fatal("the rewritten branch is not on GitHub")
	}

	pushes := w.calls("push")
	if args, _, _ := strings.Cut(pushes[len(pushes)-1], "\n"); !strings.Contains(args, "--force-with-lease=refs/heads/"+branch+":"+first+" ") {
		t.Fatalf("push: %s", args)
	}
}

// procReceive answers a push as GitHub does to a token without the workflow
// scope: the reason stands in the ref's own status line.
const procReceive = `#!/usr/bin/perl
use strict;
$| = 1;
sub rd { my $h; return undef if read(STDIN, $h, 4) != 4; my $n = hex($h); return "" if $n == 0; my $d; read(STDIN, $d, $n - 4); $d =~ s/\n$//; return $d; }
sub wr { my $s = shift; printf "%04x%s", length($s) + 4, $s; }
while (defined(my $l = rd())) { last if $l eq ""; }
wr("version=1\n"); print "0000";
my @refs;
while (defined(my $l = rd())) { last if $l eq ""; my @f = split / /, $l; push @refs, $f[2]; }
wr("ng $_ refusing to allow an OAuth App to create or update workflow ` + "`.github/workflows/x.yml`" + ` without ` + "`workflow`" + ` scope\n") for @refs;
print "0000";
`

// TestBranch_PushRefusalSaysWhy: GitHub's reason for refusing a ref reaches the
// panel, and a token without the workflow scope says what is missing (§8.7).
func TestBranch_PushRefusalSaysWhy(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	gitIn(t, w.github, "config", "receive.procReceiveRefs", "refs/heads/agentink")

	if err := os.WriteFile(filepath.Join(w.github, "hooks", "proc-receive"), []byte(procReceive), 0o700); err != nil { //nolint:gosec // a program of the test
		t.Fatal(err)
	}

	w.commit("code", map[string]string{fileA: goSource})

	got := w.push()
	wantState(t, got, api.BranchFailed)

	if !strings.Contains(got.Error, "`workflow` scope") || !strings.Contains(got.Error, "gh auth refresh -s workflow") {
		t.Fatalf("error: %q", got.Error)
	}
}

// TestBranch_LostLeaseRaceIsChecked: GitHub's branch moves between the hub's
// fetch and its push; the lease refuses, and the hub checks again at once, so
// the commit it would overwrite is named (§8.5).
func TestBranch_LostLeaseRaceIsChecked(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, t.TempDir(), "clone", "--quiet", w.github, other)
	write(t, other, "fix.go", goSource)
	gitIn(t, other, "add", ".")
	gitIn(t, other, "commit", "--quiet", "-m", "someone else")
	gitIn(t, other, "push", "--quiet", "origin", "HEAD:refs/heads/elsewhere")
	theirs := gitIn(t, other, "rev-parse", "HEAD")

	write(t, w.logs, "race", theirs)
	w.commit("code", map[string]string{fileA: goSource})

	got := w.push()
	wantState(t, got, api.BranchHeld)

	if f := got.Held[0]; len(got.Held) != 1 || f.Kind != api.FindingRemote || f.Commit != theirs {
		t.Fatalf("held: %+v", got.Held)
	}

	if w.onGitHub("refs/heads/"+branch) != theirs {
		t.Fatal("the lease let the push overwrite GitHub's commit")
	}
}

// TestBranch_PushAfterARaceSaysNoError: GitHub deletes the branch after its pull
// request is merged, between the hub's fetch and its push; the second try goes
// out, and the panel shows pushed without the race's error.
func TestBranch_PushAfterARaceSaysNoError(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.commit("first", map[string]string{fileA: goSource})
	wantState(t, w.push(), api.BranchPushed)

	write(t, w.logs, "race", "delete")
	last := w.commit("second", map[string]string{fileB: goSource})

	got := w.push()
	wantState(t, got, api.BranchPushed)

	if got.Error != "" || w.onGitHub("refs/heads/"+branch) != last {
		t.Fatalf("pushed with error %q; GitHub has %q, want %s", got.Error, w.onGitHub("refs/heads/"+branch), last)
	}
}

func TestBranch_RemoteChangedNeedsRelease(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	w.commit("first", map[string]string{fileA: goSource})
	wantState(t, w.push(), api.BranchPushed)

	// Someone fixes the branch on GitHub; the agent's next commit does not have it.
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, t.TempDir(), "clone", "--quiet", "--branch", branch, w.github, other)
	write(t, other, "fix.go", goSource)
	gitIn(t, other, "add", ".")
	gitIn(t, other, "commit", "--quiet", "-m", "poprawka")
	gitIn(t, other, "push", "--quiet", "origin", branch)
	theirs := gitIn(t, other, "rev-parse", "HEAD")

	w.commit("second", map[string]string{fileB: goSource})

	got := w.push()
	wantState(t, got, api.BranchHeld)

	if f := got.Held[0]; len(got.Held) != 1 || f.Kind != api.FindingRemote || f.Commit != theirs || f.Subject != "poprawka" {
		t.Fatalf("held: %+v", got.Held)
	}

	// GitHub moves once more after the release: the release was for that commit only.
	if err := w.release(ids(got)...); err != nil {
		t.Fatal(err)
	}

	write(t, other, "fix.go", "package a\n\n// again\n")
	gitIn(t, other, "commit", "--quiet", "-am", "jeszcze")
	gitIn(t, other, "push", "--quiet", "origin", branch)
	again := gitIn(t, other, "rev-parse", "HEAD")

	got = w.drain()
	wantState(t, got, api.BranchHeld)

	if got.Held[0].Commit != again || w.onGitHub("refs/heads/"+branch) != again {
		t.Fatalf("held: %+v", got.Held)
	}

	if err := w.release(ids(got)...); err != nil {
		t.Fatal(err)
	}

	got = w.drain()
	wantState(t, got, api.BranchPushed)

	if w.onGitHub("refs/heads/"+branch) != got.Commit {
		t.Fatal("the released branch is not on GitHub")
	}
}
