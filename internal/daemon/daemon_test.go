package daemon_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/daemon"
	"github.com/mkubasz/agentink/internal/daemon/ledger"
	"github.com/mkubasz/agentink/internal/hosts/enrollhost"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

func TestDaemon_CommandRunsAtMostOnce(t *testing.T) {
	t.Parallel()

	h := startHub(t)

	started, finish := make(chan struct{}, 8), make(chan struct{})
	exec := &executor{do: func(ctx context.Context, _ *hostpb.Command) ledger.Outcome {
		started <- struct{}{}

		select {
		case <-finish:
			return ledger.Outcome{State: ledger.StateDone}
		case <-ctx.Done():
			return ledger.Outcome{State: ledger.StateUncertain}
		}
	}}
	first := run(t, h.machine(), daemon.Config{Executor: exec})
	first.waitLink(api.HostConnected)

	id := h.launch("m1")

	<-started

	// The link breaks while the command runs: the hub sends it again.
	h.cable.cut()
	eventually(t, "the break", func() bool { return first.Status().Link != api.HostConnected })
	first.waitLink(api.HostConnected)

	close(finish)
	h.wantEnd(id, ledger.StateDone)

	// A second run of the first command would come before this one.
	h.wantEnd(h.launch("m1"), ledger.StateDone)

	if got := exec.list(); !slices.Equal(got, []string{launchM1, launchM1}) {
		t.Fatalf("ran %v", got)
	}
}

// TestDaemon_CrashMakesACommandUncertain: the hub hears about it by itself, when
// it sends the command again.
func TestDaemon_CrashMakesACommandUncertain(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	id := h.launch("m1")

	started := make(chan struct{})
	m := run(t, dir, daemon.Config{Executor: &executor{do: func(ctx context.Context, _ *hostpb.Command) ledger.Outcome {
		close(started)
		<-ctx.Done()

		return ledger.Outcome{State: ledger.StateDone}
	}}})

	<-started

	died := copyDir(t, dir)

	h.cable.cut()
	must(t, m.stop())

	after := &executor{}
	run(t, died, daemon.Config{Executor: after})
	h.wantEnd(id, ledger.StateUncertain)

	if got := after.list(); len(got) != 0 {
		t.Fatalf("ran again: %v", got)
	}
}

func TestDaemon_OrderInsideOneMission(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	finish := make(chan struct{})
	exec := &executor{do: func(_ context.Context, c *hostpb.Command) ledger.Outcome {
		if c.GetLaunch() != nil {
			<-finish
		}

		return ledger.Outcome{State: ledger.StateDone}
	}}
	m := run(t, h.machine(), daemon.Config{Executor: exec})
	m.waitLink(api.HostConnected)

	first, again := h.launch("m1"), h.launch("m1")

	// Every place is taken, and a stop still goes through.
	for _, mission := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"} {
		h.launch(mission)
	}

	eventually(t, "eight at once", func() bool { return len(exec.list()) == 8 })
	h.wantEnd(h.send(&hostpb.Command{Body: &hostpb.Command_Stop{Stop: &hostpb.Stop{MissionId: "m1"}}}), ledger.StateDone)

	if got := exec.list(); len(got) != 9 || got[8] != "stop m1" {
		t.Fatalf("ran %v", got)
	}

	if n := len(slices.DeleteFunc(exec.list(), func(s string) bool { return s != launchM1 })); n != 1 {
		t.Fatalf("%d commands of one mission at once", n)
	}

	close(finish)
	h.wantEnd(first, ledger.StateDone)
	h.wantEnd(again, ledger.StateDone)
}

// TestHostLink_RestoredHubStillLaunches: the hub's directory came back from a copy,
// so its numbers are old; the machine must take new commands and not old ones.
func TestHostLink_RestoredHubStillLaunches(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()

	// The copy is made before the machine connects, when nothing writes to the directory.
	old := h.launch("m0")
	backup := copyDir(t, h.dir) // holds the launch of m0

	exec := &executor{}
	m := run(t, dir, daemon.Config{Executor: exec})

	h.wantEnd(old, ledger.StateDone)

	for _, mission := range []string{"m1", "m2"} {
		h.wantEnd(h.launch(mission), ledger.StateDone)
	}

	h.stop()
	h.dir = backup
	h.start()
	m.waitLink(api.HostConnected)

	h.wantEnd(old, ledger.StateDone)
	h.wantEnd(h.launch("m3"), ledger.StateDone)

	if got := exec.list(); !slices.Equal(got, []string{"launch m0", launchM1, "launch m2", "launch m3"}) {
		t.Fatalf("ran %v", got)
	}
}

func TestHostLink_OldProtocolIsIncompatible(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	spooled(t, dir, activity, 1)

	id := h.launch("m1")
	exec := &executor{}
	m := run(t, dir, daemon.Config{Executor: exec, Protocol: 99})

	if st := m.waitLink(api.HostIncompatible); !strings.Contains(st.Problem, "the same version") || st.WaitingItems != 1 {
		t.Fatalf("status = %+v", st)
	}

	if got := h.reach(); got != api.HostIncompatible {
		t.Fatalf("reach = %s", got)
	}

	must(t, m.stop())

	if len(exec.list())+len(h.got()) != 0 {
		t.Fatalf("an incompatible machine ran %v and sent %v", exec.list(), h.got())
	}

	// The same machine after an update.
	run(t, dir, daemon.Config{Executor: exec}).waitLink(api.HostConnected)
	h.wantEnd(id, ledger.StateDone)
	eventually(t, "the item", func() bool { return len(h.got()) == 1 })
}

func TestHostLink_UnknownTokenStopsNothing(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	started, finish := make(chan struct{}), make(chan struct{})
	m := run(t, dir, daemon.Config{Executor: &executor{do: func(ctx context.Context, _ *hostpb.Command) ledger.Outcome {
		close(started)

		select {
		case <-finish:
			return ledger.Outcome{State: ledger.StateDone}
		case <-ctx.Done():
			return ledger.Outcome{State: ledger.StateUncertain}
		}
	}}})

	id := h.launch("m1")

	<-started

	// The hub comes back without its registrations, and later with them.
	known := h.log

	h.stop()
	h.log = &memLog{}
	h.start()

	if st := m.waitLink(api.LinkTokenUnknown); !strings.Contains(st.Problem, "agentink-cli host add") {
		t.Fatalf("status = %+v", st)
	}

	close(finish)
	eventually(t, "the outcome waits", func() bool { return m.Status().WaitingItems == 1 })

	h.stop()
	h.log = known
	h.start()
	m.waitLink(api.HostConnected)
	h.wantEnd(id, ledger.StateDone)
}

func TestHostLink_FailedCallsSetNothingAside(t *testing.T) {
	t.Parallel()

	const calls = 6 // as many replies that end before an item set it aside

	h := startHub(t)
	dir := h.machine()
	spooled(t, dir, activity, 1)
	h.failing.Store(calls)

	m := run(t, dir, daemon.Config{})
	eventually(t, "the item", func() bool { return slices.Equal(h.got(), []string{"1"}) })

	if n := h.failed.Load(); n != calls {
		t.Fatalf("%d calls failed", n)
	}

	if st := m.Status(); len(st.Refused) != 0 {
		t.Fatalf("set aside: %+v", st.Refused)
	}
}

// TestHostLink_SilentPeerIsNoticed: the network goes and nobody closes anything.
func TestHostLink_SilentPeerIsNoticed(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	m := run(t, h.machine(), daemon.Config{})
	m.waitLink(api.HostConnected)
	h.cable.hush()

	began := time.Now()
	hubSaw, machineSaw := false, false

	for !hubSaw || !machineSaw {
		time.Sleep(100 * time.Millisecond)

		hubSaw = hubSaw || h.reach() == api.HostReconnecting
		machineSaw = machineSaw || m.Status().Link != api.HostConnected

		if time.Since(began) > 45*time.Second {
			t.Fatalf("after %s: hub %v, machine %v", time.Since(began), hubSaw, machineSaw)
		}
	}
}

// TestHostLink_PingIntervalIsAllowedByHub: the hub drops a client whose pings come
// too often, at the fourth one, so the link has to stay idle for longer than that.
func TestHostLink_PingIntervalIsAllowedByHub(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	m := run(t, h.machine(), daemon.Config{})
	m.waitLink(api.HostConnected)

	for began := time.Now(); time.Since(began) < 90*time.Second; time.Sleep(10 * time.Millisecond) {
		if st := m.Status(); st.Link != api.HostConnected {
			t.Fatalf("after %s: %+v", time.Since(began), st)
		}
	}
}

func TestDaemon_RevokeEndsIt(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	spooled(t, dir, untaken, 1) // the hub refuses it, so it stays here

	m := run(t, dir, daemon.Config{})
	eventually(t, "the refusal", func() bool { return len(m.Status().Refused) == 1 })
	must(t, h.enroll.Revoke(t.Context(), vps, false))

	if err := <-m.done; !errors.Is(err, daemon.ErrRevoked) {
		t.Fatalf("ended with %v", err)
	}

	m.done <- nil

	id, err := daemon.LoadIdentity(dir)
	if err != nil || id.Token != "" || id.InstallID == "" {
		t.Fatalf("identity = %+v, %v", id, err)
	}

	if r := openSpool(t, dir).Refused(); len(r) != 1 {
		t.Fatalf("the refused item went too: %v", r)
	}

	if _, err := daemon.Open(daemon.Config{DataDir: dir}); !errors.Is(err, daemon.ErrNotJoined) {
		t.Fatalf("a new start: %v", err)
	}
}

func TestDaemon_OnlyOneRuns(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	m := run(t, dir, daemon.Config{})
	m.waitLink(api.HostConnected)

	if _, err := daemon.Open(daemon.Config{DataDir: dir}); !errors.Is(err, daemon.ErrRunning) {
		t.Fatalf("a second daemon: %v", err)
	}

	// One with its own data, on the same socket.
	other, err := daemon.Open(daemon.Config{DataDir: copyDir(t, dir), Socket: m.socket})
	must(t, err)

	defer other.Close() //nolint:errcheck // the end of the test

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	if err := other.Run(ctx); err == nil || !strings.Contains(err.Error(), "already answers") {
		t.Fatalf("a taken socket: %v", err)
	}

	if _, err := client.New(m.socket).Self(t.Context()); err != nil {
		t.Fatalf("the first one lost its socket: %v", err)
	}
}

// TestDaemon_AnswersOnItsSocket: what `agentink-cli` gets on a machine.
func TestDaemon_AnswersOnItsSocket(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	m := run(t, h.machine(), daemon.Config{Limit: 5})
	m.waitLink(api.HostConnected)

	c := client.New(m.socket)

	if st, err := c.Self(t.Context()); err != nil || st.Host != vps || st.Link != api.HostConnected || st.LastContact == "" || st.Limit != 5 {
		t.Fatalf("status = %+v, %v", st, err)
	}

	if _, err := c.Hosts(t.Context()); err == nil || !strings.Contains(err.Error(), "not on a host") || errors.Is(err, client.ErrUnknownRoute) {
		t.Fatalf("a route of the hub: %v", err)
	}

	for want, req := range map[string]api.HostRetryRequest{"name one": {}, "no such refused": {ID: "nope"}} {
		if _, err := c.RetryRefused(t.Context(), req); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("retry %+v: %v", req, err)
		}
	}
}

// TestDaemon_KnowsItsGrantsWithoutTheHub also checks that the hub hears of a refused
// item by itself.
func TestDaemon_KnowsItsGrantsWithoutTheHub(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	spooled(t, dir, untaken, 1)

	m := run(t, dir, daemon.Config{Limit: 5})
	eventually(t, "the hub knows the refusal", func() bool {
		v := h.hosts.View(vps)
		h.link.Fill(&v)

		return len(v.Attention) == 1 && v.Limit == 5 && v.WaitingItems == 0
	})

	must(t, h.enroll.Allow(t.Context(), vps, "other"))
	eventually(t, "the new project", func() bool { return slices.Contains(m.Status().Projects, "other") })
	must(t, m.stop())
	h.stop()

	m = run(t, dir, daemon.Config{})
	eventually(t, "the reason", func() bool { return strings.Contains(m.Status().Problem, "no hub answers") })

	if st := m.Status(); st.Link != api.LinkConnecting || !slices.Contains(st.Projects, "other") || st.LastContact == "" {
		t.Fatalf("status = %+v", st)
	}
}

// TestHostLink_RefusalSurvivesALostReply: the item has to end among the refused
// ones, where the owner sees it, and not leave without a trace.
func TestHostLink_RefusalSurvivesALostReply(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	spooled(t, dir, untaken, 1) // this hub takes no such items
	h.losing.Store(1)

	m := run(t, dir, daemon.Config{})
	eventually(t, "the spool is empty", func() bool { return h.losing.Load() < 0 && m.Status().WaitingItems == 0 })

	if st := m.Status(); len(st.Refused) != 1 || !strings.Contains(st.Refused[0].Reason, "does not take such items") {
		t.Fatalf("refused %+v", st.Refused)
	}
}

// TestDaemon_TakesUpANewJoin: what the status tells the owner to do has to work
// while the daemon runs.
func TestDaemon_TakesUpANewJoin(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	m := run(t, dir, daemon.Config{})
	m.waitLink(api.HostConnected)

	h.stop()
	h.log = &memLog{}
	h.start()
	m.waitLink(api.LinkTokenUnknown)

	h.join(dir, h.cable.addr)
	m.waitLink(api.HostConnected)

	// The tunnel gets another port: the old one leads nowhere.
	other := layCable(t)
	other.plug(h.cable.target())
	h.cable.plug("127.0.0.1:1")
	h.cable.cut()
	eventually(t, "the break", func() bool { return m.Status().Link != api.HostConnected })

	h.join(dir, other.addr)

	if st := m.waitLink(api.HostConnected); st.Hub != other.addr {
		t.Fatalf("status = %+v", st)
	}
}

// TestDaemon_RevokeSparesANewerJoin: the machine is registered again while the
// answer to its old token is on the way.
func TestDaemon_RevokeSparesANewerJoin(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	must(t, h.enroll.Revoke(t.Context(), vps, false))

	again := func() { h.join(dir, h.cable.addr) }
	h.revoked.Store(&again)

	m := run(t, dir, daemon.Config{})
	m.waitLink(api.HostConnected)

	if id, err := daemon.LoadIdentity(dir); err != nil || id.Token == "" || h.revoked.Load() != nil {
		t.Fatalf("identity = %+v, %v", id, err)
	}
}

// TestHostLink_FullDiskStillSends: what waits in the spool needs no space to go,
// and the command that cannot be written down runs when there is some again.
func TestHostLink_FullDiskStillSends(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	spooled(t, dir, activity, 1)

	id := h.launch("m1")
	h.slow.Store(int64(600 * time.Millisecond)) // longer than the link holds

	exec := &executor{}
	m := run(t, dir, daemon.Config{Executor: exec, Pause: func(int) time.Duration { return 100 * time.Millisecond }})
	full(t, dir, true)

	eventually(t, "the item", func() bool { return len(h.got()) == 1 })

	if got := exec.list(); len(got) != 0 {
		t.Fatalf("ran %v without a record", got)
	}

	full(t, dir, false)
	h.wantEnd(id, ledger.StateDone)
	must(t, m.stop())
}

// full takes the space for the ledger and for what the hub said; the spool has a
// directory of its own.
func full(t *testing.T, dir string, on bool) {
	t.Helper()

	mode := os.FileMode(0o700)
	if on {
		mode = 0o500
	}

	must(t, os.Chmod(filepath.Join(dir, "host"), mode))
}

// onMessage calls do when the daemon logs this message.
type onMessage struct {
	message string
	do      func()
}

func (onMessage) Enabled(context.Context, slog.Level) bool { return true }
func (h onMessage) WithAttrs([]slog.Attr) slog.Handler     { return h }
func (h onMessage) WithGroup(string) slog.Handler          { return h }

func (h onMessage) Handle(_ context.Context, r slog.Record) error {
	if r.Message == h.message {
		h.do()
	}

	return nil
}

// TestDaemon_FailedStartKeepsTheOrder: the disk is full when the second command of
// a mission is due and free again a moment later; the third must not go first.
func TestDaemon_FailedStartKeepsTheOrder(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	started, finish := make(chan struct{}, 8), make(chan struct{})

	var waits atomic.Int64

	exec := &executor{do: func(context.Context, *hostpb.Command) ledger.Outcome {
		started <- struct{}{}

		<-finish

		return ledger.Outcome{State: ledger.StateDone}
	}}
	m := run(t, dir, daemon.Config{Executor: exec, Logger: slog.New(onMessage{"a command of the hub has to wait", func() {
		if waits.Add(1) == 1 {
			full(t, dir, false)
		}
	}})})
	m.waitLink(api.HostConnected)

	h.launch("m1")
	<-started

	input := func(text string) string {
		return h.send(&hostpb.Command{Body: &hostpb.Command_Input{Input: &hostpb.Input{MissionId: "m1", Text: text}}})
	}
	second, third := input("2"), input("3")

	eventually(t, "both are there", func() bool {
		raw, _ := os.ReadFile(filepath.Join(dir, "host", "ledger.json")) //nolint:gosec // the test's own file

		return strings.Contains(string(raw), second) && strings.Contains(string(raw), third)
	})

	full(t, dir, true)
	close(finish)
	h.wantEnd(third, ledger.StateDone)

	if got := exec.list(); !slices.Equal(got, []string{launchM1, "input 2", "input 3"}) || waits.Load() == 0 {
		t.Fatalf("ran %v, waited %d times", got, waits.Load())
	}
}

// TestHostLink_SilentHubIsLeft: a hub that takes the call and says nothing.
func TestHostLink_SilentHubIsLeft(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	h.mute.Store(true)

	// The hub writes to its disk before it answers: on a busy machine half a second.
	m := run(t, h.machine(), daemon.Config{Hello: 3 * time.Second})
	eventually(t, "the reason", func() bool { return strings.Contains(m.Status().Problem, "did not say hello") })

	h.mute.Store(false)
	m.waitLink(api.HostConnected)
}

// TestHostJoin_ChangesOneByOne: a join beside the daemon must not write over what
// the daemon writes, nor the other way round.
func TestHostJoin_ChangesOneByOne(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()

	lock, err := os.Open(filepath.Join(dir, "host", "identity.lock")) //nolint:gosec // the test's own file
	must(t, err)
	must(t, syscall.Flock(int(lock.Fd()), syscall.LOCK_SH))

	c, err := h.enroll.Add(t.Context(), enrollhost.Add{Name: vps, Projects: []string{"agentink"}})
	must(t, err)

	joined := make(chan error, 1)

	go func() {
		_, err := daemon.Join(t.Context(), dir, h.cable.addr, c.Secret, "v1")
		joined <- err
	}()

	select {
	case err := <-joined:
		t.Fatalf("it did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}

	must(t, lock.Close())
	must(t, <-joined)
}

// TestHostLink_FullDiskWhileIdle: nothing waits in the spool, so no push ends by
// itself, and the command still runs when there is space again.
func TestHostLink_FullDiskWhileIdle(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	m := run(t, dir, daemon.Config{Executor: &executor{}, Pause: func(int) time.Duration { return 50 * time.Millisecond }})
	m.waitLink(api.HostConnected)
	full(t, dir, true)

	id := h.launch("m1")

	eventually(t, "the reason", func() bool { return strings.Contains(m.Status().Problem, "could not be written down") })

	full(t, dir, false)
	h.wantEnd(id, ledger.StateDone)
}

// TestHostLink_HubHearsOfARemovedItem: the owner took the file of a refused item
// away by hand.
func TestHostLink_HubHearsOfARemovedItem(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	spooled(t, dir, untaken, 1)

	m := run(t, dir, daemon.Config{})
	listed := func() int {
		v := h.hosts.View(vps)
		h.link.Fill(&v)

		return len(v.Attention)
	}

	eventually(t, "the hub lists it", func() bool { return listed() == 1 })

	id := m.Status().Refused[0].ID
	must(t, os.Remove(filepath.Join(dir, "host", "refused", id+".item")))

	if _, err := client.New(m.socket).RetryRefused(t.Context(), api.HostRetryRequest{ID: id}); err == nil {
		t.Fatal("a missing item was sent again")
	}

	eventually(t, "the hub lists nothing", func() bool { return listed() == 0 })
}
