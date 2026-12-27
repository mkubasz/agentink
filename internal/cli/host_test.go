package cli

import (
	"context"
	"encoding/json"
	"log/slog"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/cli/host"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/daemon/spool"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

const ownProject = "agentink"

func TestHostCLI_AddAllowLsRevoke(t *testing.T) {
	t.Parallel()

	socket, _ := hubDaemon(t)
	run := func(want int, args ...string) result {
		t.Helper()

		r := ink(socket, map[string]string{config.EnvData: t.TempDir()}, "/", "", append([]string{"host"}, args...)...)
		if r.code != want {
			t.Fatalf("agentink-cli host %v: code=%d\n%s%s", args, r.code, r.stdout, r.stderr)
		}

		return r
	}

	for _, slug := range []string{ownProject, "other"} {
		if r := ink(socket, nil, "/", "", "project", "add", t.TempDir(), "--slug", slug); r.code != clikit.ExitOK {
			t.Fatalf("project add: %+v", r)
		}
	}

	if r := run(clikit.ExitOK, "ls"); !strings.Contains(r.stdout, "no machines") {
		t.Fatalf("ls on an empty hub: %q", r.stdout)
	}

	r := run(clikit.ExitOK, "add", "vps-1", "--project", ownProject, "--ssh", "vps@vps-1.example")
	if !strings.Contains(r.stdout, "code: ") || !strings.Contains(r.stdout, "--host-listen") {
		t.Fatalf("add: %q", r.stdout)
	}

	if r := run(clikit.ExitOK, "ls"); !strings.Contains(r.stdout, "vps-1") || !strings.Contains(r.stdout, "never_joined") || strings.Contains(r.stdout, "other") {
		t.Fatalf("ls: %q", r.stdout)
	}

	run(clikit.ExitOK, "allow", "vps-1", "other")
	run(clikit.ExitError, "allow", "vps-1", "nope")
	run(clikit.ExitError, "allow", "vps-9", "other")

	if r := run(clikit.ExitOK, "ls"); !strings.Contains(r.stdout, "agentink, other") {
		t.Fatalf("ls after allow: %q", r.stdout)
	}

	run(clikit.ExitOK, "revoke", "vps-1", "--stop")

	if r := run(clikit.ExitOK, "ls"); !strings.Contains(r.stdout, "revoked") || strings.Contains(r.stdout, ownProject) {
		t.Fatalf("ls after revoke: %q", r.stdout)
	}

	run(clikit.ExitError, "revoke", "vps-9")
	run(clikit.ExitUsage)
	run(clikit.ExitUsage, "add")
	run(clikit.ExitUsage, "join", "--hub", "127.0.0.1:1")
	run(clikit.ExitError, "join", "--hub", "0.0.0.0:7443", "--code", "X")
}

// TestHostCLI_SSHAddress: the owner, not the machine, says where the hub reaches
// a machine over SSH.
func TestHostCLI_SSHAddress(t *testing.T) {
	t.Parallel()

	const name = "vps-1"

	socket, _ := hubDaemon(t)
	env := map[string]string{config.EnvData: t.TempDir()}

	if r := ink(socket, nil, "/", "", "project", "add", t.TempDir(), "--slug", ownProject); r.code != clikit.ExitOK {
		t.Fatalf("project add: %+v", r)
	}

	for _, c := range []struct {
		want int
		args []string
		out  string
	}{
		{clikit.ExitOK, []string{"add", name, "--project", ownProject}, "code: "},
		{clikit.ExitOK, []string{"ssh", name, "deploy@vps-1.example:2222"}, "deploy@vps-1.example:2222"},
		{clikit.ExitError, []string{"ssh", name, "-oProxyCommand=x@y"}, ""},
		{clikit.ExitUsage, []string{"ssh", name}, ""},
	} {
		r := ink(socket, env, "/", "", append([]string{"host"}, c.args...)...)
		if r.code != c.want || !strings.Contains(r.stdout, c.out) {
			t.Fatalf("agentink-cli host %v: code=%d\n%s%s", c.args, r.code, r.stdout, r.stderr)
		}
	}
}

// hubWithPort is agentinkd with the machines' port open; it returns its socket and port.
func hubWithPort(t *testing.T) (socket, addr string) {
	t.Helper()

	// gRPC takes a logger only before its first use, which in this process is the
	// hub's; `agentink-cli host run` alone in its process has no such trouble.
	host.GRPCLogger.Do(func() {})

	socket = filepath.Join(shortSocketDir(t), "d.sock")

	a, err := app.New(config.Config{DataDir: t.TempDir(), SocketPath: socket}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	ln, err := grpcapi.Listen(t.Context(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	a.SetHostAddr(ln.Addr().String())

	srv, done := a.HostServer(), make(chan error, 1)

	go func() { done <- srv.Serve(ln) }()

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		if err := srv.Shutdown(ctx); err != nil {
			t.Error(err)
		}

		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	serveOn(t, socket, a.Handler())

	return socket, ln.Addr().String()
}

// terminal runs `agentink-cli` of one machine: its socket and its data.
type terminal struct {
	t      *testing.T
	socket string
	env    map[string]string
}

func (c terminal) ok(args ...string) string {
	c.t.Helper()

	r := ink(c.socket, c.env, "/", "", args...)
	if r.code != clikit.ExitOK {
		c.t.Fatalf("agentink-cli %v: code=%d\n%s%s", args, r.code, r.stdout, r.stderr)
	}

	return r.stdout
}

func (c terminal) fails(code int, text string, args ...string) {
	c.t.Helper()

	if r := ink(c.socket, c.env, "/", "", args...); r.code != code || !strings.Contains(r.stderr, text) {
		c.t.Fatalf("agentink-cli %v: code=%d\n%s%s", args, r.code, r.stdout, r.stderr)
	}
}

// waitStatus waits until `agentink-cli host status` shows every one of these texts.
func (c terminal) waitStatus(want ...string) {
	c.t.Helper()

	var r result

	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		r = ink(c.socket, c.env, "/", "", "host", "status")

		if !slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(r.stdout, w) }) {
			return
		}
	}

	c.t.Fatalf("status never had %q:\n%s%s", want, r.stdout, r.stderr)
}

func (c terminal) json(out any, args ...string) {
	c.t.Helper()

	if err := json.Unmarshal([]byte(c.ok(append(args, "--json")...)), out); err != nil {
		c.t.Fatal(err)
	}
}

func machineTerminal(t *testing.T) terminal {
	t.Helper()

	return terminal{t, filepath.Join(shortSocketDir(t), "h.sock"), map[string]string{config.EnvData: t.TempDir()}}
}

func TestHostCLI_WrongPlaceOrArguments(t *testing.T) {
	t.Parallel()

	socket, _ := hubDaemon(t)
	hub, here := terminal{t, socket, nil}, machineTerminal(t)

	here.fails(clikit.ExitUnreachable, "agentink-cli host run", "host", "status")
	here.fails(clikit.ExitError, "agentink-cli host join", "host", "run")
	hub.fails(clikit.ExitError, "this is the hub", "host", "status")
	hub.fails(clikit.ExitError, "this is the hub", "host", "retry", "01A")

	for _, args := range [][]string{
		{"run", "x"}, {"run", "--limit", "0"}, {"run", "--limit", "101"}, {"status", "x"}, {"retry"}, {"retry", "a", "b"}, {"retry", "a", "--project", "b"},
	} {
		here.fails(clikit.ExitUsage, "host", append([]string{"host"}, args...)...)
	}
}

// TestHostCLI_StatusAndRetry follows a machine from its registration to its revoke,
// with the hub and the machine on sockets of their own.
func TestHostCLI_StatusAndRetry(t *testing.T) {
	t.Parallel()

	socket, addr := hubWithPort(t)
	hub, here := terminal{t, socket, nil}, machineTerminal(t)

	var added api.AddHostResponse

	hub.json(&added, "host", "add", "vps-1")
	here.ok("host", "join", "--hub", addr, "--code", added.Code)

	held, err := spool.OpenSpool(here.env[config.EnvData], time.Now)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := held.Add(&hostpb.Item{Kind: "note", Project: ownProject, Payload: []byte("{}")}, ""); err != nil {
		t.Fatal(err)
	}

	ran := make(chan result, 1)

	go func() { ran <- ink(here.socket, here.env, "/", "", "host", "run", "--limit", "4") }()

	here.waitStatus("vps-1", "at most 4 missions", addr+": connected", "projects none", "waiting  0", "note: the machine may not see this project")
	hub.ok("project", "add", t.TempDir(), "--slug", ownProject)
	hub.ok("host", "allow", "vps-1", ownProject)
	here.waitStatus("projects " + ownProject)
	here.fails(clikit.ExitError, "no such refused", "host", "retry", "nope")

	if out := here.ok("host", "retry", "--project", ownProject); out != "1 sent again\n" {
		t.Fatalf("retry: %q", out)
	}

	// Let through now, and this hub has no use for a note yet.
	here.waitStatus("note: this hub does not take such items")

	var self api.HostSelf

	here.json(&self, "host", "status")

	if len(self.Refused) != 1 {
		t.Fatalf("refused: %+v", self.Refused)
	}

	if out := here.ok("host", "retry", self.Refused[0].ID); out != "1 sent again\n" {
		t.Fatalf("retry of one: %q", out)
	}

	hub.ok("host", "revoke", "vps-1")

	if r := <-ran; r.code != clikit.ExitOK || !strings.Contains(r.stdout, "revoked this machine") {
		t.Fatalf("run ended with %+v", r)
	}

	here.fails(clikit.ExitError, "agentink-cli host join", "host", "run")
}

// TestHostCLI_ProjectAdd: a repository that is on the machine already is taken as it
// is, from a path of the caller's own directory, and the hub's say is shown.
func TestHostCLI_ProjectAdd(t *testing.T) {
	t.Parallel()

	socket, addr := hubWithPort(t)
	hub, here := terminal{t, socket, nil}, machineTerminal(t)

	var added api.AddHostResponse

	hub.json(&added, "host", "add", "vps-1")
	here.fails(clikit.ExitUnreachable, "agentink-cli host run", "host", "project", "add", ownProject, "--dir", "/tmp")
	here.ok("host", "join", "--hub", addr, "--code", added.Code)

	ran := make(chan result, 1)

	go func() { ran <- ink(here.socket, here.env, "/", "", "host", "run") }()

	here.waitStatus(addr + ": connected")

	dir := filepath.Join(shortSocketDir(t), "repo")
	if out, err := exec.CommandContext(t.Context(), "git", "init", "-q", dir).CombinedOutput(); err != nil { //nolint:gosec // G204: the test's own directory
		t.Fatalf("%v\n%s", err, out)
	}

	// `agentink-cli` runs in "/" here.
	out := here.ok("host", "project", "add", ownProject, "--dir", strings.TrimPrefix(dir, "/"))
	if !strings.Contains(out, ownProject+" is in "+dir+"\n") || !strings.Contains(out, "agentink-cli host allow <machine> "+ownProject) {
		t.Fatalf("project add: %q", out)
	}

	hub.ok("project", "add", t.TempDir(), "--slug", ownProject)
	hub.ok("host", "allow", "vps-1", ownProject)
	here.waitStatus("projects " + ownProject)

	if out := here.ok("host", "project", "add", ownProject, "--dir", dir); strings.Contains(out, "host allow") {
		t.Fatalf("project add after allow: %q", out)
	}

	here.fails(clikit.ExitUsage, "host project takes", "host", "project", "add")
	here.fails(clikit.ExitError, "--url", "host", "project", "add", "other")
	hub.fails(clikit.ExitError, "this is the hub", "host", "project", "add", ownProject, "--dir", dir)
	hub.ok("host", "revoke", "vps-1")
	<-ran
}

// ADR 0022: AgentInk never writes Claude's folder trust, so `project add` ends
// with the one step the owner does by hand, naming the clone.
func TestHostProjectAdd_PrintsTrustStep(t *testing.T) {
	t.Parallel()

	socket, addr := hubWithPort(t)
	hub, here := terminal{t, socket, nil}, machineTerminal(t)

	var added api.AddHostResponse

	hub.json(&added, "host", "add", "vps-1")
	here.ok("host", "join", "--hub", addr, "--code", added.Code)

	ran := make(chan result, 1)

	go func() { ran <- ink(here.socket, here.env, "/", "", "host", "run") }()

	here.waitStatus(addr + ": connected")

	dir := filepath.Join(shortSocketDir(t), "repo")
	if out, err := exec.CommandContext(t.Context(), "git", "init", "-q", dir).CombinedOutput(); err != nil { //nolint:gosec // G204: the test's own directory
		t.Fatalf("%v\n%s", err, out)
	}

	out := here.ok("host", "project", "add", ownProject, "--dir", dir)
	want := "last step, by hand, once on this machine: run `claude` in " + dir + " and trust the folder; AgentInk never writes that consent into Claude's settings\n"

	if !strings.HasSuffix(out, want) {
		t.Fatalf("project add does not end with the trust step:\n%s", out)
	}

	var res api.HostProjectResponse

	here.json(&res, "host", "project", "add", ownProject, "--dir", dir)

	if res.Dir != dir {
		t.Fatalf("--json: %+v", res)
	}

	hub.ok("host", "revoke", "vps-1")
	<-ran
}
