package relaybranch_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/hosts/relaybranch"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	vps1    = "vps-1"
	vps2    = "vps-2"
	project = "shop"
	spec    = "INK-30"
	branch  = "agentink/INK-30"
	mission = "01MISSIONAAAAAAAAAAAAAAAAA"
	address = "vps@vps-1.example:2222"
	awsKey  = "AKIAABCDEFGHIJKLMNOP"

	fileA      = "a.go"
	fileB      = "b.go"
	fileK      = "k.go"
	workflowCI = ".github/workflows/ci.yml"
	workflowX  = ".github/workflows/x.yml"
	byPanel    = "panel"
	goSource   = "package a\n"
)

// TestMain keeps this machine's git settings out of every git the tests run.
func TestMain(m *testing.M) {
	for key, value := range map[string]string{"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1"} {
		if err := os.Setenv(key, value); err != nil {
			panic(err)
		}
	}

	os.Exit(m.Run())
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir, "-c", "user.name=Ola", "-c", "user.email=ola@example.com"}, args...)...) //nolint:gosec // the test's own arguments
	cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE=2026-12-20T08:00:00Z", "GIT_AUTHOR_DATE=2026-12-20T08:00:00Z")

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func script(t *testing.T, dir, name, body string) string {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil { //nolint:gosec // a program of the test
		t.Fatal(err)
	}

	return path
}

type fakeMissions struct {
	mu       sync.Mutex
	missions map[string]relaybranch.Mission
	launched map[string]string // branch -> host
}

func (f *fakeMissions) Mission(_ context.Context, id string) (relaybranch.Mission, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	m, ok := f.missions[id]
	if !ok {
		return relaybranch.Mission{}, relaybranch.ErrUnknownMission
	}

	return m, nil
}

func (f *fakeMissions) LastLaunch(_ context.Context, _, branch string) string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.launched[branch]
}

func (f *fakeMissions) set(id string, m relaybranch.Mission) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.missions[id] = m
	if m.Launched {
		f.launched[api.HostBranch(m.SpecID, id)] = m.Host
	}
}

type fakeProjects struct {
	checkout string
	closed   map[string]bool
}

func (f *fakeProjects) Checkout(context.Context, string) (string, error) { return f.checkout, nil }
func (f *fakeProjects) SpecsDir(string) string                           { return "docs/specs" }
func (f *fakeProjects) SpecClosed(_, spec string) bool                   { return f.closed[spec] }

type settled struct {
	host, mission, commit string
	dropped               bool
}

type fakeCommands struct {
	mu   sync.Mutex
	sent []settled
}

func (f *fakeCommands) BranchSettled(_ context.Context, host, missionID, commit string, dropped bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.sent = append(f.sent, settled{host, missionID, commit, dropped})

	return nil
}

type fakeBus struct {
	mu     sync.Mutex
	events []eventlog.Envelope
}

func (f *fakeBus) Publish(_ context.Context, e eventlog.Envelope) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.events = append(f.events, e)

	return nil
}

// world is a hub with GitHub, the project on the Mac and a machine's clone, all
// repositories in the test's folders; ssh and git are programs that write down
// how they were called.
type world struct {
	t        *testing.T
	root     string
	data     string
	github   string // the bare repository GitHub holds
	mac      string // the project on the Mac
	clone    string // the machine's clone
	logs     string
	hosts    *domain.Hosts
	missions *fakeMissions
	projects *fakeProjects
	commands *fakeCommands
	bus      *fakeBus
	git      *relaybranch.Git
	now      time.Time
	h        *relaybranch.Handler
}

func newWorld(t *testing.T) *world {
	t.Helper()

	root := t.TempDir()
	w := &world{
		t: t, root: root, data: filepath.Join(root, "data"), github: filepath.Join(root, "github", "shop.git"),
		mac: filepath.Join(root, "mac"), clone: filepath.Join(root, "vps", "shop"), logs: filepath.Join(root, "logs"),
		hosts: domain.NewHosts(), missions: &fakeMissions{missions: map[string]relaybranch.Mission{}, launched: map[string]string{}},
		commands: &fakeCommands{}, bus: &fakeBus{}, now: time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC),
	}

	for _, dir := range []string{w.logs, filepath.Dir(w.github), filepath.Dir(w.clone)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	seed := filepath.Join(root, "seed")
	gitIn(t, root, "init", "--quiet", "--initial-branch=main", seed)
	write(t, seed, "README.md", "hello\n")
	write(t, seed, workflowCI, "on: push\n")
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "--quiet", "-m", "first")
	gitIn(t, root, "clone", "--quiet", "--bare", seed, w.github)
	gitIn(t, root, "clone", "--quiet", w.github, w.mac)
	gitIn(t, root, "clone", "--quiet", w.github, w.clone)
	gitIn(t, w.clone, "switch", "--quiet", "-c", branch)

	// ssh runs the command it was given here, as the machine would.
	ssh := script(t, root, "ssh", `L=`+w.logs+`
{ echo CALL; printf '%s\n' "$@"; } >> $L/ssh
if [ -f $L/ssh-down ]; then echo "ssh: connect to host vps-1.example port 2222: Connection refused" >&2; exit 255; fi
for last; do :; done
if [ -f $L/ssh-cut ]; then
  sh -c "$last" | perl -e '`+cut200k+`'
  echo "Connection reset by 203.0.113.7 port 2222" >&2
  exit 255
fi
if [ -f $L/ssh-slow ]; then
  sh -c "$last" | perl -e 'while (sysread(STDIN, $b, 4096)) { syswrite(STDOUT, $b); select(undef,undef,undef,0.02) }'
  exit 0
fi
exec sh -c "$last"
`)
	// GitHub over SSH, for a project whose origin is an SSH address.
	script(t, root, "ghssh", `L=`+w.logs+`
{ echo CALL; printf '%s\n' "$@"; } >> $L/ghssh
if [ -f $L/ghssh-down ]; then echo "ssh: connect to host github.example port 22: Operation timed out" >&2; exit 255; fi
if [ -f $L/ghssh-403 ]; then echo "fatal: unable to access 'https://github.example/o/shop.git/': The requested URL returned error: 403" >&2; exit 128; fi
if [ -f $L/ghssh-slow ]; then echo "fatal: unable to access 'https://github.example/o/shop.git/': Failed to connect to github.example port 443 after 75403 ms: Couldn't connect to server" >&2; exit 128; fi
for last; do :; done
case "$last" in git-receive-pack*) if [ -f $L/ghpush-down ]; then echo "Connection closed by 140.82.121.4 port 22" >&2; exit 255; fi;; esac
cd `+filepath.Dir(w.github)+` || exit 255
if [ -f $L/ghssh-cut ]; then
  sh -c "$last" | perl -e '`+cut200k+`'
  echo "Connection closed by 140.82.121.4 port 22" >&2
  exit 255
fi
exec sh -c "$last"
`)
	// git; with <logs>/race holding a commit, someone moves GitHub's branch to it
	// just before the hub's next push; holding "delete", GitHub deletes it, as after
	// a merged pull request. With push-hold, a push says pushing and waits for push-go.
	// A call whose arguments match a line of git-fail fails, of git-slow sleeps, and
	// of git-hold says holding and waits for go (gitDoes).
	gitBin := script(t, root, "git", `L=`+w.logs+`
{ printf 'ARGS'; printf ' %s' "$@"; printf '\n'; env | grep -E '^(GIT_|SSH_ASKPASS)' | sort; } >> $L/git
for f in fail slow hold; do
  [ -f $L/git-$f ] || continue
  while IFS= read -r p; do
    case " $* " in $p)
      case $f in
        fail) echo "fatal: cannot read what the test hides" >&2; exit 128;;
        slow) sleep 20;;
        hold) : > $L/holding; n=0; while [ ! -f $L/go ] && [ $n -lt 1500 ]; do sleep 0.02; n=$((n+1)); done;;
      esac;;
    esac
  done < $L/git-$f
done
case " $* " in *" push "*)
  if [ -f $L/race ]; then
    to="$(cat $L/race)"; rm -f $L/race
    case "$to" in
      delete) git -C `+w.github+` update-ref -d refs/heads/`+branch+`;;
      *) git -C `+w.github+` update-ref refs/heads/`+branch+` "$to";;
    esac
  fi
  if [ -f $L/push-hold ]; then : > $L/pushing; n=0; while [ ! -f $L/push-go ] && [ $n -lt 1500 ]; do sleep 0.02; n=$((n+1)); done; fi;;
esac
exec git "$@"
`)

	w.git = &relaybranch.Git{Bin: gitBin, SSH: ssh, Poll: 10 * time.Millisecond}
	w.projects = &fakeProjects{checkout: w.mac, closed: map[string]bool{}}
	w.addHost(vps1, address)
	w.missions.set(mission, relaybranch.Mission{Host: vps1, Project: project, SpecID: spec, Origin: byPanel, Launched: true})
	w.start()

	return w
}

func (w *world) start() {
	w.t.Helper()

	h, err := relaybranch.New(relaybranch.Config{
		Dir: w.data, Hosts: w.hosts, Missions: w.missions, Projects: w.projects, Commands: w.commands,
		Bus: w.bus, Git: w.git, Now: func() time.Time { return w.now },
	})
	if err != nil {
		w.t.Fatal(err)
	}

	w.h = h
}

func (w *world) apply(typ string, payload any) eventlog.Envelope {
	w.t.Helper()

	data, _ := json.Marshal(payload)

	e := eventlog.Envelope{ID: eventlog.NewID(w.now), Type: typ, Data: data, At: w.now}
	if err := w.hosts.Apply(e); err != nil {
		w.t.Fatal(err)
	}

	return e
}

func (w *world) addHost(name, ssh string) {
	w.apply(domain.EventHostAdded, domain.Added{Name: name, CodeHash: "x", SSH: ssh})
	w.apply(domain.EventHostProjectsSet, domain.ProjectsSet{Name: name, Projects: []string{project}})
}

// flag turns a behaviour of the fake programs on or off.
// cut200k passes on the first 200000 bytes, as they come, and ends: the network
// is cut in the middle of a pack. (head would hold them in its buffer.)
const cut200k = `$n = 200000; while ($n > 0 && ($r = sysread(STDIN, $b, $n < 65536 ? $n : 65536))) { syswrite(STDOUT, $b); $n -= $r }`

func (w *world) flag(name string, on bool) {
	w.t.Helper()

	path := filepath.Join(w.logs, name)
	if !on {
		_ = os.Remove(path)

		return
	}

	if err := os.WriteFile(path, nil, 0o600); err != nil {
		w.t.Fatal(err)
	}
}

// sshCalls is how many times the hub connected to a machine.
// gitDoes makes the hub's git fail, sleep or hold on every call whose arguments
// match the shell pattern; flag("git-"+what, false) ends it.
func (w *world) gitDoes(what, pattern string) {
	w.t.Helper()

	f, err := os.OpenFile(filepath.Join(w.logs, "git-"+what), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the test's own folder
	if err != nil {
		w.t.Fatal(err)
	}

	_, err = f.WriteString(pattern + "\n")
	if err = errors.Join(err, f.Close()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) sshCalls() int {
	return strings.Count(w.log("ssh"), "CALL\n")
}

// commit makes a commit in the machine's clone and returns its id.
func (w *world) commit(msg string, files map[string]string) string {
	w.t.Helper()

	for name, text := range files {
		if text == "" {
			gitIn(w.t, w.clone, "rm", "--quiet", name)

			continue
		}

		write(w.t, w.clone, name, text)
		gitIn(w.t, w.clone, "add", "--", name)
	}

	gitIn(w.t, w.clone, "commit", "--quiet", "--allow-empty", "-m", msg)

	return gitIn(w.t, w.clone, "rev-parse", "HEAD")
}

// ready is what the daemon does after a turn: the ready ref on the branch's last commit.
func (w *world) ready() string {
	w.t.Helper()

	head := gitIn(w.t, w.clone, "rev-parse", "HEAD")
	gitIn(w.t, w.clone, "update-ref", "refs/agentink/ready/"+branch, head)

	return head
}

func (w *world) item(commit string, outside ...api.OutsideCommit) []byte {
	raw, _ := json.Marshal(api.BranchItem{RepoDir: w.clone, Commit: commit, Outside: outside})

	return raw
}

// report is a machine's branch item, accepted.
func (w *world) report(host, missionID string, payload []byte) relaybranch.Taken {
	w.t.Helper()

	got, err := w.h.Take(w.t.Context(), host, missionID, project, payload)
	if err != nil {
		w.t.Fatal(err)
	}

	return got
}

func (w *world) push(outside ...api.OutsideCommit) api.MissionBranch {
	w.t.Helper()

	commit := w.ready()
	if got := w.report(vps1, mission, w.item(commit, outside...)); got.Refused != "" {
		w.t.Fatalf("refused: %s", got.Refused)
	}

	return w.drain()
}

func (w *world) drain() api.MissionBranch {
	w.t.Helper()
	w.h.Drain(w.t.Context())

	return w.view()
}

func (w *world) view() api.MissionBranch {
	return w.h.View(project, spec, mission)
}

func (w *world) onGitHub(ref string) string {
	w.t.Helper()

	out, err := exec.CommandContext(w.t.Context(), "git", "-C", w.github, "rev-parse", "--verify", "--quiet", ref+"^{commit}").Output() //nolint:gosec // the test's own arguments
	if err != nil {
		return ""
	}

	return strings.TrimSpace(string(out))
}

func (w *world) refsOnGitHub() []string {
	w.t.Helper()

	return strings.Split(gitIn(w.t, w.github, "for-each-ref", "--format=%(refname)"), "\n")
}

func (w *world) log(name string) string {
	raw, _ := os.ReadFile(filepath.Join(w.logs, name)) //nolint:gosec // the test's own folder

	return string(raw)
}

// calls are the git commands of the hub with this word, each with its environment.
func (w *world) calls(word string) []string {
	var out []string

	for _, c := range strings.Split(w.log("git"), "ARGS")[1:] {
		args, _, _ := strings.Cut(c, "\n")
		if slices.Contains(strings.Fields(args), word) {
			out = append(out, c)
		}
	}

	return out
}

func wantState(t *testing.T, got api.MissionBranch, state string) {
	t.Helper()

	if got.State != state {
		t.Fatalf("state = %s, want %s: %+v", got.State, state, got)
	}
}

func kinds(b api.MissionBranch) []string {
	var out []string
	for _, f := range b.Held {
		out = append(out, f.Kind)
	}

	slices.Sort(out)

	return out
}

func ids(b api.MissionBranch) []string {
	var out []string
	for _, f := range b.Held {
		out = append(out, f.Finding)
	}

	return out
}

func (w *world) release(findings ...string) error {
	return w.h.Release(w.t.Context(), relaybranch.Release{MissionID: mission, Findings: findings})
}
