package relaybranch_test

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/hosts/relaybranch"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestBranch_NetworkFailureIsRetried(t *testing.T) {
	t.Parallel()

	t.Run("a fetch from the machine", retryFetchFromMachine)
	t.Run("a push to GitHub", retryPushToGitHub)
	t.Run("GitHub refuses", refusalIsNotRetried)
}

func retryFetchFromMachine(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.flag("ssh-down", true)
	w.commit("work", map[string]string{fileA: goSource})

	got := w.push()
	wantState(t, got, api.BranchWaiting)

	if !strings.Contains(got.Error, "Connection refused") || w.sshCalls() != 1 {
		t.Fatalf("%+v after %d calls", got, w.sshCalls())
	}

	// 1, 5 and 15 minutes, then every hour; nothing in between.
	for _, wait := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, time.Hour} {
		calls := w.sshCalls()

		w.now = w.now.Add(wait - time.Second)
		w.drain()

		if w.sshCalls() != calls {
			t.Fatalf("tried again before %s", wait)
		}

		w.now = w.now.Add(time.Second)
		w.drain()

		if w.sshCalls() != calls+1 {
			t.Fatalf("not tried again after %s", wait)
		}
	}

	// The machine connects: at once.
	w.h.Connected(vps1)
	w.drain()

	if w.sshCalls() != 7 {
		t.Fatalf("calls: %d", w.sshCalls())
	}

	w.flag("ssh-down", false)
	w.h.Connected(vps1)
	wantState(t, w.drain(), api.BranchPushed)
}

// TestBranch_SlowConnectIsNoLogin: curl's time in milliseconds may hold 403;
// a connect that GitHub did not answer is the network's, and is tried again.
// GitHub's own 403 is still a refused login.
func TestBranch_SlowConnectIsNoLogin(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		flag, state string
		login       bool
	}{
		{"ghssh-slow", api.BranchWaiting, false},
		{"ghssh-403", api.BranchFailed, true},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			w.overSSH()
			w.commit("work", map[string]string{fileA: goSource})
			w.flag(tc.flag, true)

			got := w.push()
			wantState(t, got, tc.state)

			if strings.Contains(got.Error, "gh auth login") != tc.login {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func retryPushToGitHub(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.overSSH()
	w.commit("work", map[string]string{fileA: goSource})
	w.flag("ghssh-down", true)

	got := w.push()
	wantState(t, got, api.BranchWaiting)

	if !strings.Contains(got.Error, "timed out") {
		t.Fatalf("%+v", got)
	}

	// GitHub answers the fetch, and the push is cut.
	w.flag("ghssh-down", false)
	w.flag("ghpush-down", true)
	w.now = w.now.Add(time.Minute)

	got = w.drain()
	wantState(t, got, api.BranchWaiting)

	if !strings.Contains(got.Error, "Connection closed") || len(w.calls("push")) != 1 {
		t.Fatalf("%+v", got)
	}

	w.flag("ghpush-down", false)
	w.now = w.now.Add(4 * time.Minute)
	w.drain()

	if len(w.calls("push")) != 1 {
		t.Fatal("the push was tried again before 5 minutes")
	}

	w.now = w.now.Add(time.Minute)
	w.now = w.now.Add(time.Minute)
	wantState(t, w.drain(), api.BranchPushed)
}

func refusalIsNotRetried(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.commit("work", map[string]string{fileA: goSource})
	script(t, filepath.Join(w.github, "hooks"), "pre-receive", "echo 'protected branch' >&2\nexit 1\n")

	got := w.push()
	wantState(t, got, api.BranchFailed)

	if !strings.Contains(got.Error, "protected branch") {
		t.Fatalf("%+v", got)
	}

	pushes := len(w.calls("push"))
	w.now = w.now.Add(2 * time.Hour)
	w.drain()

	if len(w.calls("push")) != pushes {
		t.Fatal("a refusal was tried again by itself")
	}

	// The owner tries again with an empty list.
	if err := os.Remove(filepath.Join(w.github, "hooks", "pre-receive")); err != nil {
		t.Fatal(err)
	}

	if err := w.release(); err != nil {
		t.Fatal(err)
	}

	wantState(t, w.drain(), api.BranchPushed)
}

// overSSH gives the project on the Mac a GitHub address over SSH, with its own
// ssh command, as a project with its own key has.
func (w *world) overSSH() {
	w.t.Helper()

	gitIn(w.t, w.mac, "remote", "set-url", "origin", "git@github.example:shop.git")
	gitIn(w.t, w.mac, "config", "core.sshCommand", filepath.Join(w.root, "ghssh"))
}

func TestBranch_HubRestartContinuesWaiting(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.commit("work", map[string]string{fileA: goSource})

	// The item is taken, and the hub stops before the worker gets to it.
	if got := w.report(vps1, mission, w.item(w.ready())); got.Refused != "" {
		t.Fatal(got.Refused)
	}

	w.start()

	w.h.Start()
	defer w.h.Close()

	deadline := time.Now().Add(time.Minute)
	for w.view().State != api.BranchPushed {
		if time.Now().After(deadline) {
			t.Fatalf("after a restart: %+v", w.view())
		}

		time.Sleep(20 * time.Millisecond)
	}

	w.h.Close()
	w.h.Close()

	// A branch waiting for a retry is tried when the hub starts, then on its
	// schedule again.
	w.flag("ssh-down", true)
	w.commit("more", map[string]string{fileB: goSource})
	wantState(t, w.push(), api.BranchWaiting)

	w.start()
	wantState(t, w.drain(), api.BranchWaiting)

	if w.sshCalls() != 3 {
		t.Fatalf("calls: %d", w.sshCalls())
	}

	w.flag("ssh-down", false)
	w.now = w.now.Add(time.Minute)
	w.drain()

	if w.sshCalls() != 3 {
		t.Fatal("the second retry came after a minute")
	}

	w.now = w.now.Add(4 * time.Minute)
	wantState(t, w.drain(), api.BranchPushed)
}

func TestBranch_RestoredHubLearnsBranches(t *testing.T) {
	t.Parallel()

	t.Run("the item comes again", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.commit("work", map[string]string{fileA: goSource})
		wantState(t, w.push(), api.BranchPushed)

		// The copy was made before the item: the hub knows nothing of the branch.
		w.restore("")
		wantState(t, w.view(), api.BranchNone)

		got := w.push()
		wantState(t, got, api.BranchPushed)
	})

	t.Run("the launch was lost too", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.commit("work", map[string]string{fileA: goSource})
		w.restore("")
		w.missions.set(mission, relaybranch.Mission{Host: vps1, Project: project, SpecID: spec, Origin: byPanel})

		got := w.push()
		wantState(t, got, api.BranchHeld)

		if !slices.Equal(kinds(got), []string{api.FindingNotLaunched}) {
			t.Fatalf("held: %+v", got.Held)
		}
	})

	t.Run("rewritten and pushed after the copy", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.commit("work", map[string]string{fileA: goSource})
		wantState(t, w.push(), api.BranchPushed)

		backup := w.backup()

		gitIn(t, w.clone, "commit", "--quiet", "--amend", "-m", "work, again")
		wantState(t, w.push(), api.BranchPushed)
		pushed := w.onGitHub("refs/heads/" + branch)

		w.restore(backup)
		gitIn(t, w.clone, "commit", "--quiet", "--amend", "-m", "work, a third time")

		got := w.push()
		wantState(t, got, api.BranchHeld)

		if got.Held[0].Kind != api.FindingRemote || got.Held[0].Commit != pushed {
			t.Fatalf("held: %+v", got.Held)
		}

		if err := w.release(ids(got)...); err != nil {
			t.Fatal(err)
		}

		wantState(t, w.drain(), api.BranchPushed)
	})
}

// backup copies the hub's folder, as a copy of the Mac would hold it.
func (w *world) backup() string {
	w.t.Helper()

	dir := filepath.Join(w.t.TempDir(), "copy")
	if err := os.CopyFS(dir, os.DirFS(w.data)); err != nil {
		w.t.Fatal(err)
	}

	return dir
}

// restore starts the hub from a copy; an empty one is a copy without the folder.
func (w *world) restore(from string) {
	w.t.Helper()

	if err := os.RemoveAll(w.data); err != nil {
		w.t.Fatal(err)
	}

	if from != "" {
		if err := os.CopyFS(w.data, os.DirFS(from)); err != nil {
			w.t.Fatal(err)
		}
	}

	w.start()
}

func TestBranch_InventedMissionIsHeld(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.commit("work", map[string]string{fileA: goSource})
	wantState(t, w.push(), api.BranchPushed)

	pushed := w.onGitHub("refs/heads/" + branch)
	commit := w.commit("more", map[string]string{fileB: goSource})
	w.ready()

	const invented = "01INVENTEDAAAAAAAAAAAAAAAA"

	w.missions.set(invented, relaybranch.Mission{Host: vps1, Project: project, SpecID: spec, Origin: byPanel})
	w.missions.set("01OTHERHOSTAAAAAAAAAAAAAAA", relaybranch.Mission{Host: vps2, Project: project, SpecID: spec, Origin: byPanel})
	w.missions.set("01TERMINALAAAAAAAAAAAAAAAA", relaybranch.Mission{Host: vps1, Project: project, Origin: "terminal"})
	w.missions.set("01OTHERSPECAAAAAAAAAAAAAAA", relaybranch.Mission{Host: vps1, Project: project, SpecID: "INK-31", Origin: byPanel})
	w.missions.launched["agentink/INK-31"] = vps2

	for id, why := range map[string]string{
		"01OTHERHOSTAAAAAAAAAAAAAAA": "another host's mission",
		"01TERMINALAAAAAAAAAAAAAAAA": "a terminal session",
		"01OTHERSPECAAAAAAAAAAAAAAA": "another host's branch",
		"01UNKNOWNAAAAAAAAAAAAAAAAA": "a mission nobody knows",
	} {
		if got := w.report(vps1, id, w.item(commit)); got.Refused == "" {
			t.Fatalf("%s was taken", why)
		}
	}

	if got, _ := w.h.Take(t.Context(), vps1, "01OTHERSPECAAAAAAAAAAAAAAA", project, w.item(commit)); !strings.Contains(got.Refused, "the branch is on "+vps2) {
		t.Fatalf("refused: %q", got.Refused)
	}

	if got := w.report(vps1, invented, w.item(commit)); got.Refused != "" {
		t.Fatal(got.Refused)
	}

	got := w.drain()
	wantState(t, got, api.BranchHeld)

	if !slices.Equal(kinds(got), []string{api.FindingNotLaunched}) || w.onGitHub("refs/heads/"+branch) != pushed {
		t.Fatalf("held: %+v", got.Held)
	}

	// The mission the hub launched reports the same commit: it is checked again,
	// and the invented mission's finding goes.
	if got := w.report(vps1, mission, w.item(commit)); got.Refused != "" || got.Duplicate {
		t.Fatalf("taken: %+v", got)
	}

	got = w.drain()
	wantState(t, got, api.BranchPushed)

	if len(got.Held) != 0 || w.onGitHub("refs/heads/"+branch) != commit {
		t.Fatalf("after the launched mission: %+v", got)
	}
}

func TestBranch_TwoMissionsShareOneState(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.commit("key", map[string]string{fileK: "const k = \"" + awsKey + "\"\n"})

	held := w.push()
	wantState(t, held, api.BranchHeld)

	const second = "01SECONDAAAAAAAAAAAAAAAAAA"

	w.missions.set(second, relaybranch.Mission{Host: vps1, Project: project, SpecID: spec, Origin: byPanel, Launched: true})
	commit := w.commit("second", map[string]string{fileB: goSource})

	if got := w.report(vps1, second, w.item(w.ready())); got.Refused != "" {
		t.Fatal(got.Refused)
	}

	got := w.drain()
	if !slices.Equal(ids(got), ids(held)) || got.Commits != 2 || got.Commit != commit {
		t.Fatalf("after the second mission: %+v", got)
	}

	if first, again := w.h.View(project, spec, mission), w.h.View(project, spec, second); first.State != again.State || first.Commit != again.Commit {
		t.Fatalf("%+v and %+v", first, again)
	}

	// Meanwhile a launch on another machine is refused: the branch is on vps-1.
	if got := w.h.Holder(project, branch); got != vps1 {
		t.Fatalf("holder of a held branch = %q", got)
	}

	if err := w.h.Release(t.Context(), relaybranch.Release{MissionID: second, Findings: ids(got)}); err != nil {
		t.Fatal(err)
	}

	wantState(t, w.drain(), api.BranchPushed)

	if w.onGitHub("refs/heads/"+branch) != commit {
		t.Fatal("both commits did not go out")
	}

	if got := w.h.Holder(project, branch); got != "" {
		t.Fatalf("holder of a pushed branch = %q", got)
	}
}

func TestBranch_DroppedByOwner(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.commit("key", map[string]string{fileK: "const k = \"" + awsKey + "\"\n"})

	got := w.push()
	wantState(t, got, api.BranchHeld)

	if err := w.h.Drop(t.Context(), relaybranch.Drop{MissionID: mission, Commit: strings.Repeat("0", 40)}); !errors.Is(err, relaybranch.ErrChanged) {
		t.Fatalf("drop of another commit: %v", err)
	}

	if err := w.h.Drop(t.Context(), relaybranch.Drop{MissionID: mission, Commit: got.Commit}); err != nil {
		t.Fatal(err)
	}

	wantState(t, w.view(), api.BranchDropped)

	if err := w.release(ids(got)...); !errors.Is(err, relaybranch.ErrChanged) {
		t.Fatalf("a release after the drop: %v", err)
	}

	if w.onGitHub("refs/heads/"+branch) != "" || len(w.calls("push")) != 0 {
		t.Fatal("a dropped branch went out")
	}

	if want := (settled{vps1, mission, got.Commit, true}); len(w.commands.sent) != 1 || w.commands.sent[0] != want {
		t.Fatalf("the machine was told %+v", w.commands.sent)
	}

	// A new commit brings it back.
	w.commit("more", map[string]string{fileB: goSource})
	wantState(t, w.push(), api.BranchHeld)
}

// TestBranch_OvertakenPushIsSettled: a drop or a new item that comes while the
// hub pushes does not hide the push: the machine learns that the commit is on
// GitHub, and a dropped branch that went out says pushed.
func TestBranch_OvertakenPushIsSettled(t *testing.T) {
	t.Parallel()

	t.Run("dropped meanwhile", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		pushed := w.pushOvertaken(func(commit string) {
			if err := w.h.Drop(t.Context(), relaybranch.Drop{MissionID: mission, Commit: commit}); err != nil {
				t.Error(err)
			}
		})

		wantState(t, w.view(), api.BranchPushed)

		if w.onGitHub("refs/heads/"+branch) != pushed {
			t.Fatal("the commit is not on GitHub")
		}

		if last := w.commands.sent[len(w.commands.sent)-1]; last != (settled{vps1, mission, pushed, false}) {
			t.Fatalf("the machine was told %+v", w.commands.sent)
		}
	})

	t.Run("new item meanwhile", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		pushed := w.pushOvertaken(func(string) {
			w.commit("more", map[string]string{fileB: goSource})
			w.report(vps1, mission, w.item(w.ready()))
		})

		if !slices.Contains(w.commands.sent, settled{vps1, mission, pushed, false}) {
			t.Fatalf("the machine was told %+v", w.commands.sent)
		}

		w.flag("push-hold", false)

		if got := w.drain(); got.State != api.BranchPushed || got.Commit == pushed {
			t.Fatalf("the new item: %+v", got)
		}
	})
}

// pushOvertaken reports a commit and drains, and calls meanwhile while the
// hub pushes it; it returns the commit.
func (w *world) pushOvertaken(meanwhile func(commit string)) string {
	w.t.Helper()

	w.commit("work", map[string]string{fileA: goSource})
	commit := w.ready()
	w.report(vps1, mission, w.item(commit))
	w.flag("push-hold", true)

	done := make(chan struct{})

	go func() { defer close(done); w.h.Drain(w.t.Context()) }()

	for end := time.Now().Add(time.Minute); !fileIn(w.logs, "pushing"); {
		if time.Now().After(end) {
			w.t.Fatal("the hub did not push")
		}

		time.Sleep(10 * time.Millisecond)
	}

	meanwhile(commit)
	w.flag("push-go", true)
	<-done

	return commit
}

func fileIn(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))

	return err == nil
}

func TestBranch_RevokeNamesWhatStays(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	// One branch held on the Mac, one waiting on the machine.
	w.commit("key", map[string]string{fileK: "const k = \"" + awsKey + "\"\n"})
	held := w.push()
	wantState(t, held, api.BranchHeld)

	const other = "01OTHERAAAAAAAAAAAAAAAAAAA"

	w.missions.set(other, relaybranch.Mission{Host: vps1, Project: project, SpecID: "INK-31", Origin: byPanel, Launched: true})
	gitIn(t, w.clone, "switch", "--quiet", "-c", "agentink/INK-31", "main")
	commit := w.commit("other", map[string]string{"o.go": goSource})
	gitIn(t, w.clone, "update-ref", "refs/agentink/ready/agentink/INK-31", commit)
	w.flag("ssh-down", true)

	if got := w.report(vps1, other, w.item(commit)); got.Refused != "" {
		t.Fatal(got.Refused)
	}

	w.drain()

	if got := w.h.NotOut(vps1); len(got) != 2 || !strings.Contains(got[0], branch) || !strings.Contains(got[1], "agentink/INK-31") {
		t.Fatalf("named: %v", got)
	}

	calls := w.sshCalls()
	w.apply(domain.EventHostRevoked, domain.Revoked{Name: vps1})

	if err := w.h.Revoked(t.Context(), vps1); err != nil {
		t.Fatal(err)
	}

	waiting := w.h.View(project, "INK-31", other)
	wantState(t, waiting, api.BranchFailed)

	if waiting.Error != "the commits stay on "+vps1 {
		t.Fatalf("error: %q", waiting.Error)
	}

	// The held one still goes out, from the Mac's copy.
	if err := w.release(ids(held)...); err != nil {
		t.Fatal(err)
	}

	wantState(t, w.drain(), api.BranchPushed)

	// Trying the other again opens no connection either.
	if err := w.h.Release(t.Context(), relaybranch.Release{MissionID: other}); err != nil {
		t.Fatal(err)
	}

	w.h.Connected(vps1)
	wantState(t, w.drain(), api.BranchPushed)
	wantState(t, w.h.View(project, "INK-31", other), api.BranchFailed)

	if w.sshCalls() != calls {
		t.Fatal("the hub connected to a revoked machine")
	}

	if got := w.h.NotOut(vps1); len(got) != 0 {
		t.Fatalf("still named: %v", got)
	}
}

func TestBranch_AddressSetContinuesWaiting(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.hosts = domain.NewHosts()
	w.addHost(vps1, "")
	w.start()

	w.commit("work", map[string]string{fileA: goSource})

	got := w.push()
	wantState(t, got, api.BranchWaiting)

	if !strings.Contains(got.Error, "agentink-cli host ssh "+vps1) {
		t.Fatalf("error: %q", got.Error)
	}

	// No address, no timer.
	w.now = w.now.Add(2 * time.Hour)
	w.drain()

	if w.sshCalls() != 0 {
		t.Fatal("the hub connected without an address")
	}

	e := w.apply(domain.EventHostAddressSet, domain.AddressSet{Name: vps1, SSH: address})
	if err := w.h.HandleEvent(t.Context(), e); err != nil {
		t.Fatal(err)
	}

	wantState(t, w.drain(), api.BranchPushed)
}

func TestBranch_ProjectGitSettingsAreUsed(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.overSSH()
	gitIn(t, w.mac, "config", "credential.helper", "store --file=/nonexistent")
	gitIn(t, w.mac, "config", "push.followTags", "true")

	commit := w.commit("work", map[string]string{fileA: goSource})
	gitIn(t, w.clone, "tag", "-a", "-m", "v", "v1", commit)

	wantState(t, w.push(), api.BranchPushed)

	if w.onGitHub("refs/heads/"+branch) != commit || slices.ContainsFunc(w.refsOnGitHub(), func(r string) bool { return strings.HasPrefix(r, "refs/tags/") }) {
		t.Fatalf("GitHub: %v", w.refsOnGitHub())
	}

	// The project's own ssh command, without prompts; its settings in the
	// environment, never in argv.
	gh := w.log("ghssh")
	if !strings.Contains(gh, "BatchMode=yes") || !strings.Contains(gh, "git@github.example") {
		t.Fatalf("GitHub's ssh: %s", gh)
	}

	push := w.calls("push")[0]
	args, env, _ := strings.Cut(push, "\n")

	if strings.Contains(args, "credential") || !strings.Contains(env, "credential.helper") || !strings.Contains(env, "GIT_TERMINAL_PROMPT=0") ||
		!strings.Contains(env, "GIT_CONFIG_GLOBAL=/dev/null") {
		t.Fatalf("push: %s", push)
	}
}

func TestBranch_FetchForwardsNothing(t *testing.T) {
	// The hub's own git and ssh settings in its environment stay out.
	t.Setenv("GIT_SSH_COMMAND", "/nonexistent/ssh")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file:ext")

	w := newWorld(t)
	commit := w.commit("work", map[string]string{fileA: goSource})
	gitIn(t, w.clone, "tag", "v1", commit)

	wantState(t, w.push(), api.BranchPushed)

	ssh := w.log("ssh")
	for _, want := range []string{"BatchMode=yes", "ForwardAgent=no", "ClearAllForwardings=yes", "ForwardX11=no"} {
		if !strings.Contains(ssh, want) {
			t.Fatalf("ssh without %s: %s", want, ssh)
		}
	}

	var fetch string

	for _, c := range w.calls("fetch") {
		if strings.Contains(c, "ssh://") {
			fetch = c
		}
	}

	args, env, _ := strings.Cut(fetch, "\n")
	for _, want := range []string{
		"transfer.fsckObjects=true", "core.hooksPath=/dev/null", "--no-tags", "--no-recurse-submodules", "ssh://" + address + w.clone,
		"+refs/agentink/ready/" + branch + ":refs/hosts/" + vps1 + "/" + branch,
	} {
		if !strings.Contains(args, want) {
			t.Fatalf("fetch without %s: %s", want, args)
		}
	}

	for _, want := range []string{"GIT_ALLOW_PROTOCOL=ssh\n", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"} {
		if !strings.Contains(env, want) {
			t.Fatalf("fetch without %s: %s", want, env)
		}
	}

	if strings.Contains(env, "/nonexistent/ssh") {
		t.Fatal("the hub's own GIT_SSH_COMMAND reached the fetch")
	}

	repo := filepath.Join(w.data, "git", project+".git")
	if tags := gitIn(t, repo, "tag"); tags != "" {
		t.Fatalf("tags came from the machine: %s", tags)
	}

	if refs := gitIn(t, repo, "for-each-ref", "--format=%(refname)", "refs/hosts"); refs != "refs/hosts/"+vps1+"/"+branch {
		t.Fatalf("refs from the machine: %s", refs)
	}
}

func TestBranch_BrokenObjectFails(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	// A commit without an author's address, which git's fsck refuses.
	tree := gitIn(t, w.clone, "rev-parse", "HEAD^{tree}")
	head := gitIn(t, w.clone, "rev-parse", "HEAD")
	body := "tree " + tree + "\nparent " + head + "\nauthor nobody 1700000000 +0000\ncommitter nobody <n@example.com> 1700000000 +0000\n\nbroken\n"

	path := filepath.Join(t.TempDir(), "commit")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	broken := gitIn(t, w.clone, "hash-object", "-t", "commit", "-w", "--literally", path)
	gitIn(t, w.clone, "update-ref", "refs/heads/"+branch, broken)

	got := w.push()
	wantState(t, got, api.BranchFailed)

	repo := filepath.Join(w.data, "git", project+".git")
	if refs := gitIn(t, repo, "for-each-ref", "refs/hosts"); refs != "" {
		t.Fatalf("a broken object was taken: %s, %+v", refs, got)
	}

	// Not tried again by itself.
	calls := w.sshCalls()
	w.now = w.now.Add(2 * time.Hour)
	w.drain()

	if w.sshCalls() != calls {
		t.Fatal("tried again")
	}
}

func TestBranch_FetchStopsAtSizeLimit(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.git.Limit = 256 << 10

	big := make([]byte, 4<<20)
	if _, err := rand.Read(big); err != nil {
		t.Fatal(err)
	}

	w.commit("big", map[string]string{"big.bin": string(big)})
	w.flag("ssh-slow", true)

	repo := filepath.Join(w.data, "git", project+".git")
	got := w.push()

	wantState(t, got, api.BranchFailed)

	if !strings.Contains(got.Error, "over") {
		t.Fatalf("%+v", got)
	}

	if refs := gitIn(t, repo, "for-each-ref", "refs/hosts"); refs != "" {
		t.Fatalf("refs: %s", refs)
	}

	var left int64

	_ = filepath.WalkDir(filepath.Join(repo, "objects"), func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				left += info.Size()
			}
		}

		return nil
	})

	if left > 256<<10 {
		t.Fatalf("%d bytes left in the hub's repository", left)
	}
}

// TestBranch_CutFetchLeavesNothing: a fetch from the machine cut by the
// network or stopped at its time limit leaves no part of a pack behind, so
// hourly tries cannot fill the Mac's disk.
func TestBranch_CutFetchLeavesNothing(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ name, flag, said string }{
		{"network", "ssh-cut", "Connection reset"},
		{"time limit", "ssh-slow", "took too long"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			// Let the network fixture cut the pack before the fetch deadline.
			if tc.flag == "ssh-slow" {
				w.git.HostTimeout = 2 * time.Second
			}

			big := make([]byte, 4<<20)
			if _, err := rand.Read(big); err != nil {
				t.Fatal(err)
			}

			w.commit("big", map[string]string{"big.bin": string(big)})
			w.flag(tc.flag, true)

			repo := filepath.Join(w.data, "git", project+".git")
			got := w.push()
			wantState(t, got, api.BranchWaiting)

			if !strings.Contains(got.Error, tc.said) {
				t.Fatalf("error = %q, want it to say %q", got.Error, tc.said)
			}

			if left := partsIn(repo); len(left) != 0 {
				t.Fatalf("%+v left %v", got, left)
			}
		})
	}
}

// TestBranch_CutGitHubFetchLeavesNothing: a fetch from GitHub cut by the network
// leaves no part of a pack behind either; the next try gets it whole.
func TestBranch_CutGitHubFetchLeavesNothing(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.overSSH()

	big := make([]byte, 4<<20)
	if _, err := rand.Read(big); err != nil {
		t.Fatal(err)
	}

	// Over a hundred objects, as any project on GitHub has: git keeps them as a
	// pack, and not loose.
	files := map[string]string{"big.bin": string(big)}
	for i := range 150 {
		files[fmt.Sprintf("f%03d.txt", i)] = strconv.Itoa(i) + "\n"
	}

	gitIn(t, w.clone, "switch", "--quiet", "-c", "big", "main")
	w.commit("big", files)
	gitIn(t, w.clone, "push", "--quiet", "origin", "big")
	gitIn(t, w.clone, "switch", "--quiet", branch)
	w.commit("work", map[string]string{fileA: goSource})
	w.flag("ghssh-cut", true)

	got := w.push()
	wantState(t, got, api.BranchWaiting)

	if !strings.Contains(got.Error, "Connection closed") {
		t.Fatalf("error = %q, want the cut", got.Error)
	}

	if left := partsIn(filepath.Join(w.data, "git", project+".git")); len(left) != 0 {
		t.Fatalf("%+v left %v", got, left)
	}

	w.flag("ghssh-cut", false)
	w.now = w.now.Add(time.Minute)
	wantState(t, w.drain(), api.BranchPushed)
}

// partsIn names what is in the packs of repo besides whole packs.
func partsIn(repo string) []string {
	var left []string

	_ = filepath.WalkDir(filepath.Join(repo, "objects", "pack"), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasPrefix(filepath.Base(path), "pack-") {
			left = append(left, filepath.Base(path))
		}

		return nil
	})

	return left
}

// reportOn is a mission's commit on its own branch from main, made ready and reported.
func (w *world) reportOn(id, name string, files map[string]string) {
	w.t.Helper()

	gitIn(w.t, w.clone, "switch", "--quiet", "-c", name, "main")

	c := w.commit(id, files)
	gitIn(w.t, w.clone, "update-ref", "refs/agentink/ready/"+name, c)

	if got := w.report(vps1, id, w.item(c)); got.Refused != "" {
		w.t.Fatal(got.Refused)
	}
}

func TestBranch_Sweep(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.commit("work", map[string]string{fileA: goSource})
	wantState(t, w.push(), api.BranchPushed)

	// A mission without a spec, and one still held.
	const loose, heldID = "01LOOSEAAAAAAAAAAAAAAAAAAA", "01HELDAAAAAAAAAAAAAAAAAAAA"

	w.missions.set(loose, relaybranch.Mission{Host: vps1, Project: project, Origin: byPanel, Launched: true})
	w.missions.set(heldID, relaybranch.Mission{Host: vps1, Project: project, SpecID: "INK-32", Origin: byPanel, Launched: true})

	w.reportOn(loose, "agentink/"+loose, map[string]string{"l.go": goSource})
	w.reportOn(heldID, "agentink/INK-32", map[string]string{fileK: "const k = \"" + awsKey + "\"\n"})
	w.drain()

	records := func() int {
		files, _ := filepath.Glob(filepath.Join(w.data, "branches", project, "*.json"))

		return len(files)
	}

	if records() != 3 {
		t.Fatalf("records: %d", records())
	}

	// A day later the spec is closed: its branch goes, the others stay.
	w.projects.closed[spec] = true
	w.now = w.now.Add(25 * time.Hour)
	w.drain()

	if records() != 2 || w.view().State != api.BranchNone {
		t.Fatalf("records: %d, %+v", records(), w.view())
	}

	repo := filepath.Join(w.data, "git", project+".git")
	if refs := gitIn(t, repo, "for-each-ref", "--format=%(refname)", "refs/hosts"); strings.Contains(refs, "/"+branch+"\n") || strings.HasSuffix(refs, "/"+branch) {
		t.Fatalf("refs: %s", refs)
	}

	// 30 days after its last change the branch without a spec goes; the held one stays.
	w.now = w.now.Add(30 * 24 * time.Hour)
	w.drain()

	if records() != 1 || w.h.View(project, "INK-32", heldID).State != api.BranchHeld {
		t.Fatalf("records: %d", records())
	}

	// The machine is revoked and the held branch dropped: the repository goes once nothing needs it.
	w.apply(domain.EventHostRevoked, domain.Revoked{Name: vps1})

	if err := w.h.Drop(t.Context(), relaybranch.Drop{MissionID: heldID, Commit: w.h.View(project, "INK-32", heldID).Commit}); err != nil {
		t.Fatal(err)
	}

	w.projects.closed["INK-32"] = true
	w.now = w.now.Add(25 * time.Hour)
	w.drain()

	if _, err := os.Stat(repo); !os.IsNotExist(err) || records() != 0 {
		t.Fatalf("the repository stays: %v, records %d", err, records())
	}
}
