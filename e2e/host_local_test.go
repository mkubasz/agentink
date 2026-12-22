//go:build e2e

package e2e_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
)

const (
	hostName    = "vps-1"
	hostProject = "app"
	hostOrigin  = "https://github.com/acme/app.git"
	macSecret   = "mac-only-secret-value"
	stateKey    = "running"
	flagProject = "--project"
	cmdMission  = "mission"
	verbLaunch  = "launch"
	flagHost    = "--host"

	stateStopped = "stopped"
	kindChoice   = "choice"

	specBranch = "refs/heads/agentink/S-1"
	vpsAddress = "owner@vps-1.example:2222" // what the owner types for the machine
)

// hostRex stands in for Rex. It keeps the request of every launch, and a block ends as
// the test writes it down in <block>.process. While <rex>/hold is there a launch waits,
// after it wrote asked.<n>. The agent's program is the process $REX_CHILD, which lives
// as long as the test, in the launch's directory. Each launch makes its pane in the
// project's session, as Rex does, so a launch whose answer was lost can be found.
// What is typed into a pane is kept in <block>.typed, one line a paste.
const hostRex = `#!/bin/sh
D="$(dirname "$0")/rex"
mkdir -p "$D"
field() { sed -n 's/.*"'"$1"'":"\([^"]*\)".*/\1/p' "$2" | head -n 1; }
case "$*" in
*session.list_blocks*)
  printf '{"blocks":['
  sep=
  for f in "$D"/b*.pane; do
    [ -f "$f" ] || continue
    B=$(basename "$f" .pane)
    [ -f "$D/$B.closed" ] && continue
    printf '%s%s' "$sep" "$(cat "$f")"
    sep=,
  done
  echo ']}' ;;
*session.list*)
  if [ -f "$D/session" ]; then echo "{\"sessions\":[{\"session_id\":\"session:s\",\"label\":\"$(cat "$D/session")\"}]}"; else echo '{"sessions":[]}'; fi ;;
*session.create*|*session.new_window*)
  N=$(ls "$D" | grep -c '^launch')
  cat >"$D/launch.$N.part"
  touch "$D/asked.$N"
  while [ -f "$D/hold" ]; do sleep 0.1; done
  sed -n 's/.*"label":"\(agentink[^"]*\)".*/\1/p' "$D/launch.$N.part" | head -n 1 >"$D/session.new"
  [ -s "$D/session.new" ] && mv "$D/session.new" "$D/session"
  field cwd "$D/launch.$N.part" >"$D/b$N.cwd"
  echo "{\"block_id\":\"block:b$N\",\"label\":\"$(field window_label "$D/launch.$N.part")\",\"window_id\":\"window:w$N\"}" >"$D/b$N.pane"
  mv "$D/launch.$N.part" "$D/launch.$N.json"
  case "$*" in
  *session.create*) echo "{\"session_id\":\"session:s\",\"initial_windows\":[{\"window_id\":\"window:w$N\",\"block_ids\":[\"block:b$N\"],\"revision\":1}]}" ;;
  *) echo "{\"window_id\":\"window:w$N\",\"block_ids\":[\"block:b$N\"],\"revision\":1}" ;;
  esac ;;
*block.method*)
  B=$(sed 's/.*"block_id":"block:\([a-z0-9]*\)".*/\1/')
  if [ -f "$D/$B.closed" ]; then echo 'Error: block target "block:'$B'" not found' >&2; exit 3; fi
  if [ -f "$D/$B.process" ]; then cat "$D/$B.process"; else echo '{"last_exit":null,"foreground":{"name":"claude"},"child":{"pid":'"${REX_CHILD:-$PPID}"',"name":"claude","cwd":"'"$(cat "$D/$B.cwd" 2>/dev/null)"'"}}'; fi ;;
*block.event*)
  IN=$(cat)
  B=$(echo "$IN" | sed 's/.*"block_id":"block:\([a-z0-9]*\)".*/\1/')
  echo "$IN" >>"$D/$B.typed" ;;
*block.close*)
  B=$(sed 's/.*"block_id":"block:\([a-z0-9]*\)".*/\1/')
  touch "$D/$B.closed"
  echo '{"revision":4}' ;;
esac
`

// hubSSH stands in for ssh on the hub, which finds it on its PATH as it finds the
// owner's. GitHub, git@github.com, is the repository under GITHUB_ROOT. A machine
// is this computer: it is reached only at the address that the owner typed, and
// only with the options that the hub has to force. Every call is in <hub>/ssh.log.
const hubSSH = `#!/bin/sh
H="$(cd "$(dirname "$0")/.." && pwd)"
printf '%s\n' "$*" >>"$H/ssh.log"
for last; do :; done
case "$last" in "git-upload-pack "*|"git-receive-pack "*) ;; *) echo "ssh: not a git command: $last" >&2; exit 255 ;; esac
case " $* " in *" git@github.com "*) cd "GITHUB_ROOT" && exec sh -c "$last" ;; esac
for o in BatchMode=yes ForwardAgent=no ClearAllForwardings=yes ForwardX11=no PermitLocalCommand=no; do
  case " $* " in *" -o $o "*) ;; *) echo "ssh: the hub did not force -o $o" >&2; exit 255 ;; esac
done
case " $* " in *" -p 2222 owner@vps-1.example "*) exec sh -c "$last" ;; esac
echo "ssh: Could not resolve hostname: $*" >&2
exit 255
`

// hubGH stands in for gh on the hub, so that no scenario reaches the owner's
// real gh and its login: it is never signed in, and every call is in <hub>/gh.log.
const hubGH = `#!/bin/sh
H="$(cd "$(dirname "$0")/.." && pwd)"
printf '%s\n' "$*" >>"$H/gh.log"
echo "gh: not signed in (the e2e hub's stand-in)" >&2
exit 1
`

// place is one of the two machines: programs that run there see only its own home,
// data and Rex, and find the programs in its bin before the system's.
type place struct {
	t    *testing.T
	home string
	env  []string
}

func newPlace(t *testing.T, root, name, profiles string, env ...string) *place {
	t.Helper()

	p := &place{t: t, home: filepath.Join(root, name)}
	p.write("rex.sh", hostRex, 0o700)
	p.write("data/profiles.json", profiles, 0o600)

	p.env = append([]string{
		"HOME=" + p.home, "PATH=" + p.path("bin") + string(os.PathListSeparator) + os.Getenv("PATH"), "TMPDIR=" + os.Getenv("TMPDIR"),
		"AGENTINK_DATA=" + p.path("data"), "AGENTINK_SOCKET=" + p.path("d.sock"), "AGENTINK_REX=" + p.path("rex.sh"),
		"AGENTINK_BIN=" + binary(t, "agentink-cli"), "GIT_CONFIG_NOSYSTEM=1", "REX_CHILD=" + strconv.Itoa(os.Getpid()),
	}, env...)

	return p
}

func (p *place) path(name string) string { return filepath.Join(p.home, name) }

// wantOwn checks that a program found here is the place's own stand-in.
func (p *place) wantOwn(program string) {
	p.t.Helper()

	cmd := exec.CommandContext(p.t.Context(), "sh", "-c", `command -v "$1"`, "sh", program) //nolint:gosec // the test's own program name
	cmd.Env = p.env

	out, err := cmd.Output()
	if got := strings.TrimSpace(string(out)); err != nil || got != p.path("bin/"+program) {
		p.t.Fatalf("%s here is %q (%v), want %s", program, got, err, p.path("bin/"+program))
	}
}

func (p *place) write(name, content string, mode os.FileMode) {
	p.t.Helper()

	if err := os.MkdirAll(filepath.Dir(p.path(name)), 0o700); err != nil {
		p.t.Fatal(err)
	}

	if err := os.WriteFile(p.path(name), []byte(content), mode); err != nil {
		p.t.Fatal(err)
	}
}

// start runs a program here until stop, or until the test ends. It has to end in order
// at the signal.
func (p *place) start(end syscall.Signal, name, program string, args ...string) (process *os.Process, stop func()) {
	p.t.Helper()

	log, err := os.Create(p.path(name + ".log"))
	if err != nil {
		p.t.Fatal(err)
	}

	cmd := inkCmd(program, args...)
	cmd.Env, cmd.Dir, cmd.Stdout, cmd.Stderr = p.env, p.home, log, log

	if err := cmd.Start(); err != nil {
		p.t.Fatal(err)
	}

	stopped := false
	stop = func() {
		if stopped {
			return
		}

		stopped = true
		_ = cmd.Process.Signal(end)

		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()

		select {
		case err := <-done:
			if err != nil && !killed(cmd) {
				p.t.Errorf("%s: %v\n%s", name, err, mustRead(p.t, p.path(name+".log")))
			}
		case <-time.After(20 * time.Second):
			_ = cmd.Process.Kill()
			err := <-done

			p.t.Errorf("%s did not end at %s (%v)\n%s", name, end, err, mustRead(p.t, p.path(name+".log")))
		}

		_ = log.Close()
	}
	p.t.Cleanup(stop)

	return cmd.Process, stop
}

// killed is true for a process the test killed: nothing else sends SIGKILL.
func killed(cmd *exec.Cmd) bool {
	ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)

	return ok && ws.Signaled() && ws.Signal() == syscall.SIGKILL
}

func (p *place) ink(args ...string) string {
	p.t.Helper()

	return string(mustRun(p.t, inkCmd(binary(p.t, "agentink-cli"), args...), p.env, p.home))
}

// refused runs a command that has to fail and gives what it said.
func (p *place) refused(args ...string) string {
	p.t.Helper()

	cmd := inkCmd(binary(p.t, "agentink-cli"), args...)
	cmd.Env, cmd.Dir = p.env, p.home

	out, err := cmd.CombinedOutput()
	if err == nil {
		p.t.Fatalf("agentink-cli %v went through:\n%s", args, out)
	}

	return string(out)
}

// rexLaunch is one request that the stand-in took.
type rexLaunch struct {
	Command []string          `json:"command"`
	Cwd     string            `json:"cwd"`
	Env     map[string]string `json:"env"`
}

func (p *place) launches() []rexLaunch {
	p.t.Helper()

	files, _ := filepath.Glob(p.path("rex/launch.*.json"))
	out := make([]rexLaunch, 0, len(files))

	for i := range files {
		l, ok := findLaunch(mustRead(p.t, p.path(fmt.Sprintf("rex/launch.%d.json", i))))
		if !ok {
			p.t.Fatalf("launch %d has no command", i)
		}

		out = append(out, l)
	}

	return out
}

// findLaunch finds the pane's options wherever the request holds them.
func findLaunch(raw []byte) (rexLaunch, bool) {
	var l rexLaunch
	if json.Unmarshal(raw, &l) == nil && len(l.Command) > 0 {
		return l, true
	}

	var (
		object map[string]json.RawMessage
		list   []json.RawMessage
	)

	if json.Unmarshal(raw, &object) == nil {
		for _, v := range object {
			list = append(list, v)
		}
	} else if json.Unmarshal(raw, &list) != nil {
		return rexLaunch{}, false
	}

	for _, v := range list {
		if l, ok := findLaunch(v); ok {
			return l, true
		}
	}

	return rexLaunch{}, false
}

// hostRig is a hub and one registered machine, each in processes of its own, with a
// repository in the place of GitHub.
type hostRig struct {
	t        *testing.T
	root     string
	hub, vps *place
	repo     string // the project on the hub
	addr     string // where the hub takes machines
	opts     rigOptions
	daemon   *os.Process
	stopVPS  func()
	stopHub  func()
}

type rigOptions struct {
	cloneURL string // what git reads in the place of https://github.com/; empty is a local repository
	limit    int
	nohup    bool
	spoolMB  string // --spool-mb of the daemon; empty is its default
}

const hostProfiles = `{"profiles":[{"id":"claude","label":"Claude","binary":"claude","args":[],"prompt_flag":"-p","env":{"WHERE":%q}}]}`

func newHostRig(t *testing.T, opts rigOptions) *hostRig {
	t.Helper()

	// A socket's path has to stay short.
	root, err := os.MkdirTemp("/private/tmp", "ik-e2e-") //nolint:usetesting // t.TempDir is longer than a socket's path may be
	if err != nil {
		if root, err = os.MkdirTemp("/tmp", "ik-e2e-"); err != nil { //nolint:usetesting // as above, on Linux
			t.Fatal(err)
		}
	}

	t.Cleanup(func() { _ = os.RemoveAll(root) })

	r := &hostRig{t: t, root: root, repo: filepath.Join(root, "hub", "repos", hostProject)}
	r.hub = newPlace(t, root, "hub", fmt.Sprintf(hostProfiles, macSecret), "MAC_TOKEN="+macSecret)
	r.hub.write("bin/ssh", strings.ReplaceAll(hubSSH, "GITHUB_ROOT", filepath.Join(root, "github")), 0o700)
	r.hub.write("bin/gh", hubGH, 0o700)
	r.hub.wantOwn("gh")
	r.vps = newPlace(t, root, "vps", fmt.Sprintf(hostProfiles, hostName))
	r.seed(opts.cloneURL)

	r.addr, r.opts = freeAddr(t), opts
	r.startHub()

	r.hub.ink("project", "add", r.repo, "--slug", hostProject)

	var added api.AddHostResponse
	if err := json.Unmarshal([]byte(r.hub.ink("host", "add", hostName, "--json")), &added); err != nil {
		t.Fatal(err)
	}

	r.vps.ink("host", "join", "--hub", r.addr, "--code", added.Code)
	r.startVPS()

	return r
}

// startHub starts agentink-service on the hub's data, also again.
func (r *hostRig) startHub() {
	r.t.Helper()

	_ = os.Remove(r.hub.path("d.sock"))
	_, r.stopHub = r.hub.start(syscall.SIGTERM, "agentink-service", binary(r.t, "agentink-service"), "--host-listen", r.addr, "--http-listen", freeAddr(r.t), "--webdav-listen", "off",
		"--render", "off", "--obsidian-backup", "off", "--steward-offline", "--enable-agent-launch")
	waitFor(r.t, 20*time.Second, func() bool { // the file is there at bind, before listen
		c, err := (&net.Dialer{}).DialContext(r.t.Context(), "unix", r.hub.path("d.sock"))
		if err == nil {
			_ = c.Close()
		}

		return err == nil
	})
}

// startVPS starts the daemon, also again, and waits for the hub to see it.
func (r *hostRig) startVPS() {
	t, opts := r.t, r.opts
	t.Helper()

	limit := opts.limit
	if limit == 0 {
		limit = 2
	}

	run := []string{binary(t, "agentink-cli"), "host", "run", "--limit", strconv.Itoa(limit)}
	if opts.spoolMB != "" {
		run = append(run, "--spool-mb", opts.spoolMB)
	}

	switch {
	case opts.nohup:
		nohup, err := exec.LookPath("nohup")
		if err != nil {
			t.Skip("no nohup here")
		}

		r.daemon, r.stopVPS = r.vps.start(syscall.SIGTERM, "daemon", nohup, run...)
	case signal.Ignored(syscall.SIGHUP): // the tests run under nohup, and so does the daemon
		r.daemon, r.stopVPS = r.vps.start(syscall.SIGTERM, "daemon", run[0], run[1:]...)
	default:
		r.daemon, r.stopVPS = r.vps.start(syscall.SIGHUP, "daemon", run[0], run[1:]...) // as when ssh goes away
	}

	r.connected()
}

func (r *hostRig) connected() {
	r.t.Helper()

	waitFor(r.t, 20*time.Second, func() bool { return r.host().Reach == api.HostConnected })
}

// host is the machine as the panel sees it.
func (r *hostRig) host() api.Host {
	r.t.Helper()

	status, body := r.get("/v1/hosts")
	if status != http.StatusOK {
		r.t.Fatalf("hosts: %d %s", status, body)
	}

	var list api.HostsResponse
	if err := json.Unmarshal([]byte(body), &list); err != nil || len(list.Hosts) != 1 {
		r.t.Fatalf("hosts: %v %s", err, body)
	}

	return list.Hosts[0]
}

// launchAside starts a launch that may wait for long, and gives what it printed.
func (r *hostRig) launchAside(args ...string) <-chan string {
	r.t.Helper()

	out := make(chan string, 1)
	cmd := inkCmd(binary(r.t, "agentink-cli"), append([]string{cmdMission, verbLaunch, flagProject, hostProject, flagHost, hostName, "--profile", "claude", "--json"}, args...)...)
	cmd.Env, cmd.Dir = r.hub.env, r.hub.home

	go func() {
		b, _ := cmd.CombinedOutput()
		out <- string(b)
	}()

	return out
}

// held waits until Rex has the n-th launch and holds it: the mission that is not one
// of the n before it.
func (r *hostRig) held(n int, before ...string) api.MissionView {
	r.t.Helper()

	waitFor(r.t, 20*time.Second, func() bool { return exists(r.vps.path(fmt.Sprintf("rex/asked.%d", n))) })

	var m api.MissionView

	waitFor(r.t, 20*time.Second, func() bool {
		list := r.missions()
		for _, v := range list {
			if !slices.Contains(before, v.MissionID) {
				m = v
			}
		}

		return len(list) == n+1
	})

	return m
}

// seed makes the project: "GitHub", and the hub's clone with one commit that only the
// hub has. The machine reads GitHub's HTTPS addresses as the local repository; the
// owner's Mac reaches GitHub over SSH, as many do, which hubSSH answers.
func (r *hostRig) seed(cloneURL string) {
	r.t.Helper()

	gitHub := r.gitHub()
	r.vps.write(".gitconfig", fmt.Sprintf("[url %q]\n\tinsteadOf = https://github.com/\n", cmp.Or(cloneURL, filepath.Join(r.root, "github")+"/")), 0o600)
	r.hub.write(".gitconfig", "[url \"git@github.com:\"]\n\tinsteadOf = https://github.com/\n", 0o600)
	r.hub.write("repos/app/README.md", "from GitHub\n", 0o600)
	r.hub.write("repos/app/docs/specs/S-1-thing.md", "---\nid: S-1\ntitle: Thing\nstep: developer\nstatus: doing\n---\n# S-1 — Thing\n", 0o600)

	r.git("init", "-q", "-b", "main")
	r.git("config", "user.name", "Owner")
	r.git("config", "user.email", "owner@example.invalid")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "first")

	if err := os.MkdirAll(filepath.Dir(gitHub), 0o700); err != nil {
		r.t.Fatal(err)
	}

	r.git("clone", "-q", "--bare", ".", gitHub)
	r.git("remote", "add", "origin", hostOrigin)
	r.hub.write("repos/app/README.md", "only on the hub\n", 0o600)
	r.git("commit", "-q", "-am", "second")
}

// gitHub is the repository that stands in for GitHub's.
func (r *hostRig) gitHub() string { return filepath.Join(r.root, "github", "acme", "app.git") }

func (r *hostRig) git(args ...string) string {
	r.t.Helper()

	cmd := exec.CommandContext(r.t.Context(), "git", args...) //nolint:gosec // G204: the test's own arguments

	return strings.TrimSpace(string(mustRun(r.t, cmd, r.hub.env, r.repo)))
}

func (r *hostRig) launch(args ...string) api.MissionView {
	r.t.Helper()

	return r.decode(r.hub.ink(append([]string{cmdMission, verbLaunch, flagProject, hostProject, "--json"}, args...)...))
}

func (r *hostRig) decode(out string) api.MissionView {
	r.t.Helper()

	var m api.MissionView
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		r.t.Fatalf("%v\n%s", err, out)
	}

	return m
}

func (r *hostRig) mission(id string) api.MissionView {
	r.t.Helper()

	list := r.missions()

	i := slices.IndexFunc(list, func(m api.MissionView) bool { return m.MissionID == id })
	if i < 0 {
		r.t.Fatalf("the hub does not list %s", id)
	}

	return list[i]
}

func (r *hostRig) missions() []api.MissionView {
	r.t.Helper()

	var list []api.MissionView
	if err := json.Unmarshal([]byte(r.hub.ink(cmdMission, "ls", flagProject, hostProject, "--json")), &list); err != nil {
		r.t.Fatal(err)
	}

	return list
}

func (r *hostRig) wait(id, status string) api.MissionView {
	r.t.Helper()

	var m api.MissionView

	waitFor(r.t, 20*time.Second, func() bool {
		m = r.mission(id)

		return m.Status == status
	})

	return m
}

// hook plays an agent on the machine: its account's hook, with the variables that the
// launch gave it.
func (r *hostRig) hook(env map[string]string, event string) {
	r.t.Helper()

	cmd := inkCmd(binary(r.t, "agentink-cli"), "hook", "claude")
	cmd.Stdin = bytes.NewReader(mustRead(r.t, filepath.Join("..", "cmd", "agentink-cli", "testdata", "hooks", "claude", event)))

	all := slices.Clone(r.vps.env)
	for k, v := range env {
		all = append(all, k+"="+v)
	}

	mustRun(r.t, cmd, all, r.vps.home)
}

func (r *hostRig) timeline(id string) []api.MissionActivity {
	r.t.Helper()

	var page api.MissionActivityPage
	if err := json.Unmarshal([]byte(r.hub.ink(cmdMission, "show", id, "--json")), &page); err != nil {
		r.t.Fatal(err)
	}

	return page.Records
}

func freeAddr(t *testing.T) string {
	t.Helper()

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = ln.Close() }()

	return ln.Addr().String()
}

func exists(path string) bool {
	_, err := os.Lstat(path)

	return err == nil
}

// grep names the files under a directory that hold a text.
func grep(t *testing.T, dir, text string) []string {
	t.Helper()

	var found []string

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}

		if bytes.Contains(mustRead(t, path), []byte(text)) {
			found = append(found, path)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return found
}

// TestE2E_HostMissionLaunchToStop: a mission of a spec starts on the machine from
// GitHub's main, its agent's entries come into the hub's timeline, and it ends by Stop
// or by itself.
func TestE2E_HostMissionLaunchToStop(t *testing.T) {
	t.Parallel()

	r := newHostRig(t, rigOptions{})
	m := r.launch(flagHost, hostName, "--profile", "claude", "--spec-id", "S-1", "do the thing")

	if m.Status != stateKey || m.Host != hostName || m.Cwd != "" {
		t.Fatalf("launched: %+v", m)
	}

	started := r.vps.launches()
	if len(started) != 1 || len(r.hub.launches()) != 0 {
		t.Fatalf("%d agents on the machine, %d on the hub", len(started), len(r.hub.launches()))
	}

	pane := started[0]
	r.wantPane(pane, m)

	r.hook(pane.Env, "01-SessionStart.json")
	r.hook(pane.Env, "03-PreToolUse.json")
	r.hook(nil, "03-PreToolUse.json") // an agent that nobody launched from the hub

	waitFor(t, 20*time.Second, func() bool { return len(r.timeline(m.MissionID)) >= 2 })

	if len(grep(t, r.hub.path("data/projects"), "PreToolUse")) != 0 {
		t.Error("an agent's entry is in the event log")
	}

	if out := r.hub.refused(cmdMission, verbLaunch, flagProject, hostProject, flagHost, hostName, "--profile", "claude", "--spec-id", "S-1", "again"); !strings.Contains(out, "S-1") {
		t.Errorf("a second mission of a busy spec: %s", out)
	}

	if m := r.decode(r.hub.ink(cmdMission, "stop", m.MissionID, "--json")); m.Status != stateStopped {
		t.Fatalf("after Stop: %+v", m)
	}

	if !exists(r.vps.path("rex/b0.closed")) {
		t.Fatal("the agent's pane is open after Stop")
	}

	second := r.launch(flagHost, hostName, "--profile", "claude", "--spec-id", "S-1", "go on")
	r.vps.write("rex/b1.process", `{"last_exit":{"exit_code":0}}`, 0o600)

	if m := r.wait(second.MissionID, "finished"); m.ExitCode == nil || *m.ExitCode != 0 || m.RemoteDir != pane.Cwd {
		t.Fatalf("after its end: %+v", m)
	}
}

// wantPane wants the agent in the machine's own copy of what GitHub has.
func (r *hostRig) wantPane(pane rexLaunch, m api.MissionView) {
	r.t.Helper()

	if m.RemoteDir != pane.Cwd || !strings.HasPrefix(pane.Cwd, r.vps.path("data/projects/app/")) {
		r.t.Fatalf("the agent is in %s, the hub says %s", pane.Cwd, m.RemoteDir)
	}

	if got := string(mustRead(r.t, filepath.Join(pane.Cwd, "README.md"))); got != "from GitHub\n" {
		r.t.Fatalf("the mission works on %q", got)
	}

	if len(pane.Command) == 0 || !strings.Contains(strings.Join(pane.Command, " "), "do the thing") {
		r.t.Fatalf("command: %q", pane.Command)
	}
}

// TestE2E_HostLocal holds the scenarios that `just qa-host-local <name>` runs one at a time.
func TestE2E_HostLocal(t *testing.T) {
	t.Parallel()

	for name, scenario := range map[string]func(*testing.T){
		"stop-clone":      qaStopClone,
		"launch-refused":  qaLaunchRefused,
		"mac-paths":       qaMacPaths,
		"no-secrets":      qaNoSecrets,
		"mac-unchanged":   qaMacUnchanged,
		"revoke":          qaRevoke,
		"nohup":           qaNohup,
		"overflow":        qaOverflow,
		"launch-cut":      qaLaunchCut,
		"uncertain":       qaUncertain,
		"question-cut":    qaQuestionCut,
		"push-held":       qaPushHeld,
		"missing-commits": qaMissingCommits,
		"relay":           qaRelay,
		"ci-file":         qaCIFile,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			scenario(t)
		})
	}
}

// qaNohup: a daemon under nohup stays when the owner's ssh goes away.
func qaNohup(t *testing.T) {
	t.Helper()

	r := newHostRig(t, rigOptions{nohup: true})

	if err := r.daemon.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}

	time.Sleep(500 * time.Millisecond) // it would be gone by then

	m := r.launch(flagHost, hostName, "--profile", "claude", "do the thing")
	t.Logf("after SIGHUP: %s", r.wait(m.MissionID, "running").Status)
}

// slowGitHub takes a clone and answers nothing until the test ends.
func slowGitHub(t *testing.T) (url string, asked <-chan struct{}) {
	t.Helper()

	first, end := make(chan struct{}, 16), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		first <- struct{}{}

		select {
		case <-r.Context().Done():
		case <-end:
		}
	}))

	t.Cleanup(func() { close(end); srv.Close() })

	return srv.URL + "/", first
}

func qaStopClone(t *testing.T) {
	t.Helper()

	url, asked := slowGitHub(t)
	r := newHostRig(t, rigOptions{cloneURL: url})

	var m api.MissionView

	launched := make(chan struct{})

	go func() {
		defer close(launched)

		// This waits for the clone, which Stop ends.
		cmd := inkCmd(binary(t, "agentink-cli"), cmdMission, verbLaunch, flagProject, hostProject, flagHost, hostName, "--profile", "claude", "--json", "wait")
		cmd.Env, cmd.Dir = r.hub.env, r.hub.home
		_ = cmd.Run()
	}()

	select {
	case <-asked:
	case <-time.After(20 * time.Second):
		t.Fatal("the machine never asked for the clone")
	}

	waitFor(t, 20*time.Second, func() bool {
		if list := r.missions(); len(list) == 1 {
			m = list[0]
		}

		return m.HostNote != ""
	})
	t.Logf("during the clone: %s (%s)", m.Status, m.HostNote)

	if m.Status != "launching" {
		t.Fatalf("during the clone: %+v", m)
	}

	if m = r.decode(r.hub.ink(cmdMission, "stop", m.MissionID, "--json")); m.Status != stateStopped {
		t.Fatalf("after Stop: %+v", m)
	}

	<-launched

	if n := len(r.vps.launches()); n != 0 {
		t.Fatalf("%d agents started", n)
	}

	if left, _ := filepath.Glob(r.vps.path("data/projects/*")); len(left) != 0 {
		t.Fatalf("the cut clone left %v", left)
	}
}

func qaLaunchRefused(t *testing.T) {
	t.Helper()

	r := newHostRig(t, rigOptions{limit: 1})
	launch := []string{cmdMission, verbLaunch, flagProject, hostProject, flagHost, hostName, "--profile", "claude"}

	before := r.vps.homeFiles()
	for why, args := range map[string][]string{
		"unknown machine": {cmdMission, verbLaunch, flagProject, hostProject, flagHost, "vps-9", "x"},
		"unknown profile": {cmdMission, verbLaunch, flagProject, hostProject, flagHost, hostName, "--profile", "nope", "x"},
	} {
		t.Logf("%s: %s", why, strings.TrimSpace(r.hub.refused(args...)))
	}

	r.git("remote", "set-url", "origin", "https://github.com/acme/gone.git")
	t.Logf("no repository: %s", strings.TrimSpace(r.hub.refused(append(slices.Clone(launch), "x")...)))

	if list := r.missions(); list[0].Status != "failed" || list[0].Reason == "" {
		t.Fatalf("a clone that did not come: %+v", list[0])
	}

	r.git("remote", "set-url", "origin", hostOrigin)

	m := r.launch(append(slices.Clone(launch[4:]), "--json", "one")...)

	if out := r.hub.refused(append(slices.Clone(launch), "two")...); !strings.Contains(out, hostName) {
		t.Fatalf("over the limit: %s", out)
	} else {
		t.Logf("full: %s", strings.TrimSpace(out))
	}

	r.hub.ink(cmdMission, "stop", m.MissionID)
	r.stopVPS()
	waitFor(t, 20*time.Second, func() bool { return strings.Contains(r.hub.ink("host", "ls"), "reconnecting") })
	t.Logf("offline: %s", strings.TrimSpace(r.hub.refused(append(slices.Clone(launch), "three")...)))

	if len(r.hub.launches()) != 0 || len(r.vps.launches()) != 1 {
		t.Fatalf("%d agents on the hub, %d on the machine", len(r.hub.launches()), len(r.vps.launches()))
	}

	if after := r.vps.homeFiles(); !slices.Equal(after, before) {
		t.Fatalf("the machine's home had %v and has %v", before, after)
	}
}

// homeFiles lists the home's own entries; data, logs and Rex are the programs'.
func (p *place) homeFiles() []string {
	p.t.Helper()

	entries, err := os.ReadDir(p.home)
	if err != nil {
		p.t.Fatal(err)
	}

	var names []string

	for _, e := range entries {
		if n := e.Name(); n != "rex" && n != "d.sock" && !strings.HasSuffix(n, ".log") {
			names = append(names, n)
		}
	}

	return names
}

func (r *hostRig) get(path string) (int, string) {
	r.t.Helper()

	return r.call(http.MethodGet, path, "")
}

// call asks the hub on its socket, as the panel's server does.
func (r *hostRig) call(method, path, payload string) (int, string) {
	r.t.Helper()

	client := http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", r.hub.path("d.sock"))
	}}, Timeout: 10 * time.Second}

	req, err := http.NewRequestWithContext(r.t.Context(), method, "http://hub"+path, strings.NewReader(payload))
	if err != nil {
		r.t.Fatal(err)
	}

	if payload != "" {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := client.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}

	defer func() { _ = resp.Body.Close() }()

	var body bytes.Buffer

	_, _ = body.ReadFrom(resp.Body)

	return resp.StatusCode, body.String()
}

func qaMacPaths(t *testing.T) {
	t.Helper()

	r := newHostRig(t, rigOptions{})
	m := r.launch(flagHost, hostName, "--profile", "claude", "work")

	// The project here has a change that is not the mission's.
	r.hub.write("repos/app/README.md", "changed on the hub\n", 0o600)

	status, body := r.get("/v1/missions/" + m.MissionID + "/changes")
	t.Logf("changes: %d %s", status, strings.TrimSpace(body))

	if status == http.StatusOK || strings.Contains(body, "README") || !strings.Contains(body, hostName) {
		t.Errorf("the hub's own tree was shown: %d %s", status, body)
	}

	// The machine says that the mission is in a directory which the hub has too.
	if status, body := r.get("/v1/files/content?project=" + hostProject + "&path=" + m.RemoteDir + "/README.md"); status == http.StatusOK {
		t.Errorf("the hub opened the mission's directory: %s", body)
	}

	r.hub.ink(cmdMission, "stop", m.MissionID)

	out := r.hub.refused(cmdMission, "reopen", m.MissionID)
	t.Logf("reopen: %s", strings.TrimSpace(out))

	if len(r.hub.launches()) != 0 {
		t.Fatal("reopening started an agent on the hub")
	}
}

func qaNoSecrets(t *testing.T) {
	t.Helper()

	r := newHostRig(t, rigOptions{})
	m := r.launch(flagHost, hostName, "--profile", "claude", "--spec-id", "S-1", "work")

	if got := r.vps.launches()[0].Env["WHERE"]; got != hostName {
		t.Fatalf("the agent's profile is of %q", got)
	}

	r.hub.ink(cmdMission, "stop", m.MissionID)

	if found := grep(t, r.vps.home, macSecret); len(found) != 0 {
		t.Errorf("the hub's variables are on the machine: %v", found)
	}

	if found := grep(t, filepath.Join(r.hub.home, "data", "hosts"), macSecret); len(found) != 0 {
		t.Errorf("the hub's variables are in its queue: %v", found)
	}

	var identity struct {
		Token string `json:"token"`
	}

	if err := json.Unmarshal(mustRead(t, r.vps.path("data/host/identity.json")), &identity); err != nil || identity.Token == "" {
		t.Fatalf("the machine's token: %v", err)
	}

	if found := grep(t, r.root, identity.Token); len(found) != 1 {
		t.Errorf("the token is in %v", found)
	}
}

func qaMacUnchanged(t *testing.T) {
	t.Helper()

	r := newHostRig(t, rigOptions{limit: 1})
	head, status := r.git("rev-parse", "HEAD"), r.git("status", "--porcelain")

	remote := r.launch(flagHost, hostName, "--profile", "claude", "--spec-id", "S-1", "there")
	local := r.launch("--profile", "claude", "--spec-id", "S-1", "here")

	if local.Status != stateKey || local.Host != "" || local.Cwd == "" || len(r.hub.launches()) != 1 {
		t.Fatalf("the hub's own mission: %+v", local)
	}

	if got := r.hub.launches()[0]; got.Env["WHERE"] != macSecret || got.Cwd != local.Cwd {
		t.Fatalf("the hub's own agent: %+v", got)
	}

	r.hub.ink(cmdMission, "stop", local.MissionID)

	if m := r.mission(remote.MissionID); m.Status != stateKey {
		t.Fatalf("the machine's mission: %+v", m)
	}

	r.hub.ink(cmdMission, "stop", remote.MissionID)

	if got := r.git("rev-parse", "HEAD"); got != head {
		t.Fatalf("the hub's branch moved from %s to %s", head, got)
	}

	if got := r.git("status", "--porcelain"); got != status {
		t.Fatalf("the hub's tree: %q, was %q", got, status)
	}
}

func qaRevoke(t *testing.T) {
	t.Helper()

	r := newHostRig(t, rigOptions{})
	m := r.launch(flagHost, hostName, "--profile", "claude", "work")

	t.Logf("without --stop: %s", strings.TrimSpace(r.hub.refused("host", "revoke", hostName)))
	r.hub.ink("host", "revoke", hostName, "--stop")

	if m = r.mission(m.MissionID); m.Status != stateStopped || !exists(r.vps.path("rex/b0.closed")) {
		t.Fatalf("after the revoke: %+v", m)
	}

	t.Logf("a launch after it: %s", strings.TrimSpace(r.hub.refused(cmdMission, verbLaunch, flagProject, hostProject, flagHost, hostName, "--profile", "claude", "x")))

	away := newHostRig(t, rigOptions{})
	m = away.launch(flagHost, hostName, "--profile", "claude", "work")
	away.stopVPS()
	away.hub.ink("host", "revoke", hostName, "--stop")

	m = away.mission(m.MissionID)
	t.Logf("a machine that is away: %s, %s", m.Status, m.Reason)

	if m.Status != "failed" || !strings.Contains(m.Reason, "state unknown") {
		t.Fatalf("a machine that is away: %+v", m)
	}
}

// qaOverflow (G8): while the hub is away the machine's spool fills. The oldest
// activity goes, one gap with its count stands in, and the hub shows it; what is not
// activity, the end of the mission, still comes.
func qaOverflow(t *testing.T) {
	t.Helper()

	r := newHostRig(t, rigOptions{spoolMB: "0.02"})
	m := r.launch(flagHost, hostName, "--profile", "claude", "busy")
	env := r.vps.launches()[0].Env

	r.hook(env, "01-SessionStart.json")
	waitFor(t, 20*time.Second, func() bool { return len(r.timeline(m.MissionID)) >= 1 })

	r.stopHub()

	const entries = 60
	for range entries {
		r.hook(env, "04-PostToolUse.json")
	}

	r.vps.write("rex/b0.process", `{"last_exit":{"exit_code":0}}`, 0o600)
	time.Sleep(2 * time.Second) // the daemon looks at its panes every second

	r.startHub()
	r.connected()

	got := r.wait(m.MissionID, "finished")

	var gap api.HostAttention

	waitFor(t, 20*time.Second, func() bool {
		for _, a := range r.host().Attention {
			if a.Kind == "activity_gap" {
				gap = a
			}
		}

		return gap.Kind != ""
	})

	t.Logf("the mission: %s; the gap: %s", got.Status, gap.Reason)

	if !strings.Contains(gap.Reason, " activity entries ") || strings.Contains(gap.Reason, " 0 activity") {
		t.Fatalf("the gap: %+v", gap)
	}
}

// qaLaunchCut (G30): the link breaks after the launch went out. The mission is not
// failed: it waits, and then runs, with one agent.
func qaLaunchCut(t *testing.T) {
	t.Helper()

	r := newHostRig(t, rigOptions{})
	r.vps.write("rex/hold", "", 0o600)

	out := r.launchAside("cut")
	m := r.held(0)

	r.stopHub()
	<-out
	r.startHub()

	m = r.mission(m.MissionID)
	t.Logf("after the cut: %s (%s)", m.Status, m.HostNote)

	if m.Status != "launching" {
		t.Fatalf("after the cut: %+v", m)
	}

	if err := os.Remove(r.vps.path("rex/hold")); err != nil {
		t.Fatal(err)
	}

	r.connected()
	m = r.wait(m.MissionID, stateKey)

	r.stopVPS()
	r.startVPS()
	time.Sleep(2 * time.Second) // a launch sent again would have come by now

	if n := len(r.vps.launches()); n != 1 || r.mission(m.MissionID).Status != stateKey {
		t.Fatalf("%d agents, the mission %+v", n, r.mission(m.MissionID))
	}
}

// qaUncertain (G41): the daemon dies while Rex starts the agent. Started again, it
// does not know whether the agent runs: the mission is uncertain, nothing starts it a
// second time, and Stop finds the pane Rex made and closes it. A pane the owner closed
// by hand is nothing to close: that Stop ends the mission at once.
func qaUncertain(t *testing.T) {
	t.Helper()

	r := newHostRig(t, rigOptions{})
	m := r.crashLaunch(0)

	r.stopVPS()
	r.startVPS()
	time.Sleep(2 * time.Second) // a launch sent again would have come by now

	if n := len(r.vps.launches()); n != 1 {
		t.Fatalf("%d agents", n)
	}

	m = r.decode(r.hub.ink(cmdMission, "stop", m.MissionID, "--json"))
	t.Logf("after Stop: %s, %q", m.Status, m.Reason)

	if m.Status != stateStopped || m.Reason != "" || !exists(r.vps.path("rex/b0.closed")) {
		t.Fatalf("after Stop: %+v; the pane closed: %v", m, exists(r.vps.path("rex/b0.closed")))
	}

	other := r.crashLaunch(1, m.MissionID)
	r.vps.write("rex/b1.closed", "", 0o600) // the owner closed the pane

	other = r.decode(r.hub.ink(cmdMission, "stop", other.MissionID, "--json"))
	t.Logf("after Stop of a closed pane: %s, %q", other.Status, other.Reason)

	if other.Status != stateStopped || !strings.Contains(other.Reason, "no pane") {
		t.Fatalf("after Stop: %+v", other)
	}
}

// crashLaunch kills the daemon while Rex holds the n-th launch, and starts it again
// after Rex made the pane: the mission it returns is uncertain.
func (r *hostRig) crashLaunch(n int, before ...string) api.MissionView {
	r.t.Helper()

	r.vps.write("rex/hold", "", 0o600)

	out := r.launchAside("crash")
	m := r.held(n, before...)

	if err := r.daemon.Kill(); err != nil {
		r.t.Fatal(err)
	}

	r.stopVPS()

	if err := os.Remove(r.vps.path("rex/hold")); err != nil {
		r.t.Fatal(err)
	}

	waitFor(r.t, 20*time.Second, func() bool { return exists(r.vps.path(fmt.Sprintf("rex/b%d.pane", n))) })
	r.startVPS()
	r.t.Logf("the launch said: %s", strings.TrimSpace(<-out))

	waitFor(r.t, 20*time.Second, func() bool {
		m = r.mission(m.MissionID)

		return m.HostNote == "uncertain"
	})
	r.t.Logf("after the crash: %s (%s)", m.Status, m.HostNote)

	return m
}

// qaQuestionCut (the local G6 and G7): the agent on the machine asks while the link is
// down; the question is there once when it is back. The owner answers in the Inbox
// while the daemon is away; when it is back, the answer wakes the same pane once, with
// the question's id and not the owner's words, and a restart wakes it no more.
func qaQuestionCut(t *testing.T) {
	t.Helper()

	const words = "port 8090, owner-only-words"

	r := newHostRig(t, rigOptions{})
	m := r.launch(flagHost, hostName, "--profile", "claude", "work")
	pane := r.vps.launches()[0].Env

	r.stopHub()

	r.vps.write("q.json", `{"kind":"decision","title":"Which port?","options":[{"key":"A","label":"8090"},{"key":"B","label":"8091"}]}`, 0o600)

	var asked api.AskResponse
	if out := r.agent(pane, "ask", "q.json", "--json"); json.Unmarshal([]byte(out), &asked) != nil || asked.QuestionID == "" {
		t.Fatalf("agentink-cli ask while the hub is away: %s", out)
	}

	r.startHub()
	r.connected()

	hub := client.New(r.hub.path("d.sock"))

	var q api.Question

	waitFor(t, 20*time.Second, func() bool {
		q, _ = hub.Question(t.Context(), asked.QuestionID)

		return q.Status == "asked"
	})

	if q.Host != hostName || q.MissionID != m.MissionID {
		t.Fatalf("on the hub: %+v", q)
	}

	r.stopHub() // the spool sends again what the hub did not say it took
	r.startHub()
	r.connected()
	time.Sleep(2 * time.Second)

	if n := r.inboxed(hub, asked.QuestionID); n != 1 {
		t.Fatalf("the question is %d times in the Inbox", n)
	}

	r.stopVPS()

	choice := map[string]api.AnswerField{kindChoice: {Kind: kindChoice, Value: "A", Confidence: 1, Confirmed: true}}
	if _, err := hub.ConfirmAnswer(t.Context(), asked.QuestionID, api.ConfirmAnswerRequest{QuestionRev: 1, Words: words, Fields: choice}); err != nil {
		t.Fatal(err)
	}

	time.Sleep(time.Second)

	if exists(r.vps.path("rex/b0.typed")) {
		t.Fatal("a pane was typed into while its daemon was away")
	}

	r.startVPS()

	waitFor(t, 20*time.Second, func() bool {
		q, _ = hub.Question(t.Context(), asked.QuestionID)

		return q.Status == "delivered"
	})

	r.stopVPS()
	r.startVPS()
	time.Sleep(2 * time.Second) // a wake sent again would have come by now

	typed := strings.Split(strings.TrimSpace(string(mustRead(t, r.vps.path("rex/b0.typed")))), "\n")
	t.Logf("the pane got %d wake(s): %s", len(typed), typed[0])

	if len(typed) != 1 || !strings.Contains(typed[0], asked.QuestionID) || !strings.Contains(typed[0], "agentink-cli answer") || strings.Contains(typed[0], "owner-only-words") {
		t.Fatalf("typed into the pane: %q", typed)
	}

	if got := r.mission(m.MissionID); got.Status != stateKey {
		t.Fatalf("the mission after the answer: %+v", got)
	}
}

// agent runs ink on the machine as the agent in a pane: with the variables its launch
// gave it.
func (r *hostRig) agent(pane map[string]string, args ...string) string {
	r.t.Helper()

	all := slices.Clone(r.vps.env)
	for k, v := range pane {
		all = append(all, k+"="+v)
	}

	return string(mustRun(r.t, inkCmd(binary(r.t, "agentink-cli"), args...), all, r.vps.home))
}

// inboxed counts the question's rows in the hub's Inbox.
func (r *hostRig) inboxed(hub *client.Client, id string) int {
	r.t.Helper()

	rows, err := hub.Inbox(r.t.Context(), hostProject)
	if err != nil {
		r.t.Fatal(err)
	}

	n := 0

	for _, row := range rows {
		if row.QuestionID == id {
			n++
		}
	}

	return n
}

// commitAs commits files in a mission's directory on the machine, as its agent does.
func (r *hostRig) commitAs(dir, msg string, files map[string]string) string {
	r.t.Helper()

	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			r.t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			r.t.Fatal(err)
		}
	}

	r.vpsGit(dir, "add", "-A")
	r.vpsGit(dir, "-c", "user.name=Agent", "-c", "user.email=agent@example.invalid", "commit", "-q", "-m", msg)

	return r.vpsGit(dir, "rev-parse", "HEAD")
}

func (r *hostRig) vpsGit(dir string, args ...string) string {
	r.t.Helper()

	cmd := exec.CommandContext(r.t.Context(), "git", args...) //nolint:gosec // G204: the test's own arguments

	return strings.TrimSpace(string(mustRun(r.t, cmd, r.vps.env, dir)))
}

// turn is one turn of the agent in pane: its prompt, its work, its Stop.
func (r *hostRig) turn(pane rexLaunch, work func()) {
	r.t.Helper()

	r.hook(pane.Env, "02-UserPromptSubmit.json")
	work()
	r.hook(pane.Env, "05-Stop.json")
}

// branch waits until the panel shows the mission's branch in state.
func (r *hostRig) branch(id, state string) api.MissionBranch {
	r.t.Helper()

	var b api.MissionBranch

	for end := time.Now().Add(90 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if m := r.mission(id); m.Branch != nil {
			b = *m.Branch
		}

		if b.State == state {
			return b
		}

		if time.Now().After(end) {
			r.t.Fatalf("the branch is not %s: %+v\n%s", state, b, mustRead(r.t, r.hub.path("agentink-service.log")))
		}
	}
}

// release is the owner's button: exactly the findings shown.
func (r *hostRig) release(id string, b api.MissionBranch) {
	r.t.Helper()

	ids := make([]string, 0, len(b.Held))
	for _, f := range b.Held {
		ids = append(ids, f.Finding)
	}

	body, _ := json.Marshal(api.PushReleaseRequest{Findings: ids})
	if status, out := r.call(http.MethodPost, "/v1/missions/"+id+"/push/release", string(body)); status/100 != 2 {
		r.t.Fatalf("release: %d %s", status, out)
	}
}

// onGitHub is the commit of ref on "GitHub"; empty when there is none.
func (r *hostRig) onGitHub(ref string) string {
	r.t.Helper()

	out, err := exec.CommandContext(r.t.Context(), "git", "-C", r.gitHub(), "rev-parse", "--verify", "--quiet", ref+"^{commit}").Output() //nolint:gosec // G204: the test's own arguments
	if err != nil {
		return ""
	}

	return strings.TrimSpace(string(out))
}

// specMission launches a mission of S-1 on the machine, whose address the owner gave.
func (r *hostRig) specMission() (api.MissionView, rexLaunch) {
	r.t.Helper()

	r.hub.ink("host", "ssh", hostName, vpsAddress)
	m := r.launch(flagHost, hostName, "--profile", "claude", "--spec-id", "S-1", "work")

	return m, r.vps.launches()[0]
}

// qaPushHeld (G12): of a turn's two commits one holds a key. The push is held, and
// the panel names the file and the rule, never the key; released, it goes out.
func qaPushHeld(t *testing.T) {
	t.Helper()

	const key = "AKIAABCDEFGHIJKLMNOP"

	r := newHostRig(t, rigOptions{})
	m, pane := r.specMission()

	var tip string

	r.turn(pane, func() {
		r.commitAs(pane.Cwd, "code", map[string]string{"a.go": "package a\n"})
		tip = r.commitAs(pane.Cwd, "config", map[string]string{"k.go": "package a\n\nconst k = \"" + key + "\"\n"})
	})

	b := r.branch(m.MissionID, api.BranchHeld)
	t.Logf("held: %+v", b.Held)

	if f := b.Held; len(f) != 1 || f[0].Kind != api.FindingSecret || f[0].File != "k.go" || f[0].Rule == "" || b.Commit != tip || b.Commits != 2 {
		t.Fatalf("held: %+v", b)
	}

	if _, body := r.get("/v1/missions"); strings.Contains(body, key) || !strings.Contains(body, "k.go") {
		t.Fatalf("the panel's missions: %s", body)
	}

	for _, dir := range []string{r.hub.path("data/projects"), r.hub.path("data/hosts/branches")} {
		if found := grep(t, dir, key); len(found) != 0 {
			t.Fatalf("the key is in %v", found)
		}
	}

	if r.onGitHub(specBranch) != "" {
		t.Fatal("the branch went out before the release")
	}

	r.release(m.MissionID, b)
	r.branch(m.MissionID, api.BranchPushed)

	if r.onGitHub(specBranch) != tip {
		t.Fatal("the released branch is not on GitHub")
	}
}

// qaMissingCommits (G14): the window of a mission on a machine says how many
// commits of the Mac's main GitHub lacks at the start point; the agent works
// without them, and once they are pushed none are missing.
func qaMissingCommits(t *testing.T) {
	t.Helper()

	r := newHostRig(t, rigOptions{})
	r.git("fetch", "-q", "origin")

	preview := func() api.HostPreview {
		var p api.MissionPreviewResponse

		out := r.hub.ink(cmdMission, "preview", flagProject, hostProject, flagHost, hostName, "--profile", "claude", "--spec-id", "S-1", "work", "--json")
		if err := json.Unmarshal([]byte(out), &p); err != nil || p.HostPreview == nil {
			t.Fatalf("preview: %v %s", err, out)
		}

		return *p.HostPreview
	}

	p := preview()
	t.Logf("preview: %d commit(s) missing at %s", p.MissingCommits, p.StartRef)

	if p.MissingCommits != 1 || p.StartRef != "origin/main" {
		t.Fatalf("preview: %+v", p)
	}

	m := r.launch(flagHost, hostName, "--profile", "claude", "--spec-id", "S-1", "do the thing")
	r.wantPane(r.vps.launches()[0], m)
	r.hub.ink(cmdMission, "stop", m.MissionID)

	r.git("push", "-q", "origin", "main")
	r.git("fetch", "-q", "origin")

	if p := preview(); p.MissingCommits != 0 {
		t.Fatalf("after the push: %+v", p)
	}
}

// qaRelay (G52): what the agent committed while the hub was away is on GitHub when
// it is back, through the hub; the machine's main, tag and other branches are not.
func qaRelay(t *testing.T) {
	t.Helper()

	r := newHostRig(t, rigOptions{})
	m, pane := r.specMission()
	before := r.onGitHub("refs/heads/main")

	r.stopHub()

	var tip string

	r.turn(pane, func() {
		r.commitAs(pane.Cwd, "one", map[string]string{"a.go": "package a\n"})
		tip = r.commitAs(pane.Cwd, "two", map[string]string{"b.go": "package a\n"})

		// What the machine would like out besides: its main, a tag, a branch, and a
		// ready ref of a branch of no mission.
		r.vpsGit(pane.Cwd, "update-ref", "refs/heads/main", tip)
		r.vpsGit(pane.Cwd, "tag", "v9", tip)
		r.vpsGit(pane.Cwd, "branch", "other", tip)
		r.vpsGit(pane.Cwd, "update-ref", "refs/agentink/ready/agentink/other", tip)
	})

	time.Sleep(time.Second) // the item waits in the machine's spool

	r.startHub()
	r.connected()

	b := r.branch(m.MissionID, api.BranchPushed)
	t.Logf("after the hub came back: %s %s, %d commit(s)", b.State, b.Commit, b.Commits)

	if b.Commit != tip || r.onGitHub(specBranch) != tip {
		t.Fatalf("on GitHub %q, the branch %+v", r.onGitHub(specBranch), b)
	}

	list := exec.CommandContext(t.Context(), "git", "-C", r.gitHub(), "for-each-ref", "--format=%(refname)") //nolint:gosec // G204: the test's own arguments
	refs := strings.Fields(strings.TrimSpace(string(mustRun(t, list, r.hub.env, r.root))))

	if !slices.Equal(refs, []string{specBranch, "refs/heads/main"}) || r.onGitHub("refs/heads/main") != before {
		t.Fatalf("GitHub has %v, main %s (was %s)", refs, r.onGitHub("refs/heads/main"), before)
	}

	calls := string(mustRead(t, r.hub.path("ssh.log")))
	if !strings.Contains(calls, "-p 2222 owner@vps-1.example git-upload-pack '"+r.vps.path("data/projects/")) {
		t.Fatalf("the hub's ssh calls:\n%s", calls)
	}
}

// qaCIFile (G53): a commit that changes .github/ is held, and the panel says why;
// released, it goes out.
func qaCIFile(t *testing.T) {
	t.Helper()

	r := newHostRig(t, rigOptions{})
	m, pane := r.specMission()

	var tip string

	r.turn(pane, func() {
		tip = r.commitAs(pane.Cwd, "ci", map[string]string{".github/workflows/ci.yml": "on: push\njobs: {}\n"})
	})

	b := r.branch(m.MissionID, api.BranchHeld)
	t.Logf("held: %+v", b.Held)

	if f := b.Held; len(f) != 1 || f[0].Kind != api.FindingCIFile || f[0].File != ".github/workflows/ci.yml" {
		t.Fatalf("held: %+v", b)
	}

	if r.onGitHub(specBranch) != "" {
		t.Fatal("the workflow went out before the release")
	}

	r.release(m.MissionID, b)
	r.branch(m.MissionID, api.BranchPushed)

	if r.onGitHub(specBranch) != tip {
		t.Fatal("the released workflow is not on GitHub")
	}
}
