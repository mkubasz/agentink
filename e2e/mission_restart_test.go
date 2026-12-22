//go:build e2e

package e2e_test

import (
	"context"
	"encoding/json"
	"net"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	stateQueued = "queued"
	silentRex   = "#!/bin/sh\nexit 1\n"
)

// startInkd starts the hub on this place's data, also again, and waits until it answers.
func (p *place) startInkd(args ...string) (stop func()) {
	p.t.Helper()

	_, stop = p.start(syscall.SIGTERM, "inkd", binary(p.t, "inkd"), p.inkdArgs(args...)...)
	waitFor(p.t, 20*time.Second, func() bool { // the file is there at bind, before listen
		c, err := (&net.Dialer{}).DialContext(p.t.Context(), "unix", p.path("d.sock"))
		if err == nil {
			_ = c.Close()
		}

		return err == nil
	})

	return stop
}

func (p *place) inkdArgs(args ...string) []string {
	return append([]string{
		"--http-listen", freeAddr(p.t), "--webdav-listen", e2eModeOff, "--render", e2eModeOff, "--obsidian-backup", e2eModeOff, "--steward-offline",
	}, args...)
}

// waitingHub is a hub in a process of its own, with two projects and a stand-in for Rex.
type waitingHub struct {
	*place

	stop func()
}

func newWaitingHub(t *testing.T) *waitingHub {
	t.Helper()

	p := newPlace(t, shortDir(t), "hub", `{"profiles":[{"id":"claude","label":"Claude","binary":"claude","args":[],"prompt_flag":"-p"}]}`)
	p.write("bin/gh", hubGH, 0o700)

	h := &waitingHub{place: p}
	h.restart("--enable-agent-launch", "--max-active-missions", "1")

	for _, slug := range []string{"demo", "other"} {
		p.write(slug+"/README.md", "# "+slug+"\n", 0o600)
		mustRun(t, inkCmd("git", "init", "-q", "-b", "main", p.path(slug)), p.env, p.home)
		p.ink("project", "add", p.path(slug), "--slug", slug)
	}

	return h
}

func (h *waitingHub) restart(args ...string) {
	h.t.Helper()

	if h.stop != nil {
		h.stop()
	}

	h.stop = h.startInkd(args...)
}

func (h *waitingHub) launch(project, prompt string) string {
	h.t.Helper()

	var m api.MissionView

	out := h.ink(cmdMission, verbLaunch, flagProject, project, "--json", "--prompt", prompt, "--idempotency-key", prompt)
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		h.t.Fatalf("%v\n%s", err, out)
	}

	return m.MissionID
}

// state is a mission's status, with the reason when it waits.
func (h *waitingHub) state(id string) string {
	h.t.Helper()

	var list []api.MissionView
	if err := json.Unmarshal([]byte(h.ink(cmdMission, "ls", "--json")), &list); err != nil {
		h.t.Fatal(err)
	}

	i := slices.IndexFunc(list, func(m api.MissionView) bool { return m.MissionID == id })
	if i < 0 {
		h.t.Fatalf("the hub does not list %s", id)
	}

	if list[i].WaitsFor != nil {
		return list[i].Status + " " + list[i].WaitsFor.Reason
	}

	return list[i].Status
}

// wait gives the hub the time to ask Rex twice: on a busy machine one answer may come too
// late.
func (h *waitingHub) wait(id, want string) {
	h.t.Helper()

	const patience = 45 * time.Second

	for deadline := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
		got := h.state(id)
		if got == want {
			return
		}

		if time.Now().After(deadline) {
			h.t.Fatalf("mission %s is %q, want %q", id, got, want)
		}
	}
}

// wantStarted checks what Rex was asked to start since the test began, in that order.
func (h *waitingHub) wantStarted(prompts ...string) {
	h.t.Helper()

	got := h.launches()
	if len(got) != len(prompts) {
		h.t.Fatalf("Rex was asked for %d missions, want %d: %v", len(got), len(prompts), got)
	}

	for i, prompt := range prompts {
		if !strings.Contains(strings.Join(got[i].Command, " "), prompt) {
			h.t.Fatalf("start %d is %q, want the mission asked to %q", i, got[i].Command, prompt)
		}
	}
}

// TestE2E_WaitingMissionSurvivesRestart: missions that wait go on waiting in every hub
// that is started on the data, and each starts once, in its order, when it can.
func TestE2E_WaitingMissionSurvivesRestart(t *testing.T) {
	t.Parallel()

	h := newWaitingHub(t)
	works := h.launch("demo", "fix the price")
	next := h.launch("demo", "test the price")
	last := h.launch("other", "write the notes")
	unwanted := h.launch("other", "never mind")

	h.wait(works, stateKey)
	h.wait(next, stateQueued+" folder")

	h.restart("--max-active-missions", "1") // launching off
	h.wait(next, stateQueued+" launching_off")
	h.ink(cmdMission, "stop", unwanted)
	h.wait(unwanted, stateStopped)

	h.restart("--enable-agent-launch", "--max-active-missions", "1")
	h.wait(next, stateQueued+" folder")
	h.wantSecondRefused("--enable-agent-launch", "--max-active-missions", "4")

	if again := h.launch("demo", "test the price"); again != next {
		t.Fatalf("the same key gave %s, want the mission that waits, %s", again, next)
	}

	h.wantStarted("fix the price")
	h.ink(cmdMission, "stop", works)
	h.wait(next, stateKey)
	h.wait(last, stateQueued+" slots")
	h.wantStarted("fix the price", "test the price")

	h.write("rex.sh", silentRex, 0o700)
	h.restart("--enable-agent-launch", "--max-active-missions", "4")
	h.wait(last, stateQueued+" runtime")
	h.wantStarted("fix the price", "test the price")

	h.write("rex.sh", hostRex, 0o700)
	h.restart("--enable-agent-launch", "--max-active-missions", "4")
	h.wait(last, stateKey)
	h.wantStarted("fix the price", "test the price", "write the notes")
}

// wantSecondRefused starts one more hub on the same data, which has to give up.
func (h *waitingHub) wantSecondRefused(args ...string) {
	h.t.Helper()

	ctx, cancel := context.WithTimeout(h.t.Context(), 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, binary(h.t, "inkd"), h.inkdArgs(args...)...) //nolint:gosec // G204: our own test-built bin/inkd
	cmd.Env, cmd.Dir = h.env, h.home

	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		h.t.Fatalf("a second hub runs on the same data\n%s", out)
	}

	if err == nil || !strings.Contains(string(out), "another inkd works on the data") {
		h.t.Fatalf("a second hub on the same data ended with %v\n%s", err, out)
	}
}
