package ledger_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/daemon/ledger"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

const epoch = "01MA00000000000000000000AA"

func openLedger(t *testing.T, dir string) *ledger.Ledger {
	t.Helper()

	l, err := ledger.OpenLedger(dir)
	if err != nil {
		t.Fatal(err)
	}

	return l
}

func command(n uint64) *hostpb.Command {
	return &hostpb.Command{Id: "c" + strconv.FormatUint(n, 10), Seq: &hostpb.Seq{Epoch: epoch, N: n}}
}

// receive checks what the ledger says about a command that came.
func receive(t *testing.T, l *ledger.Ledger, n uint64, wantRun bool, wantState string) {
	t.Helper()

	run, out, err := l.Receive(command(n))
	if err != nil || run != wantRun || out.State != wantState {
		t.Fatalf("command %d: run=%v, %+v, %v; want run=%v %q", n, run, out, err, wantRun, wantState)
	}
}

func must(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

// TestLedger_EachCommandRunsOnce follows commands through a restart at every step.
func TestLedger_EachCommandRunsOnce(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	l := openLedger(t, dir)

	for n := range uint64(4) {
		receive(t, l, n+1, true, "")
	}

	receive(t, l, 1, false, "") // sent again while it waits

	must(t, l.Start("c1"))
	must(t, l.Finish("c1", ledger.Outcome{State: ledger.StateDone}))
	must(t, l.Start("c2"))
	must(t, l.Start("c3"))
	l.Release("c4")

	receive(t, l, 1, false, ledger.StateDone)
	receive(t, l, 2, false, "")
	receive(t, l, 4, true, "") // given back unstarted

	must(t, l.Finish("c3", ledger.Outcome{State: ledger.StateRefused, Reason: "no"}))

	l = openLedger(t, dir)

	if done := l.Done(); len(done) != 1 || done[0].GetEpoch() != epoch || done[0].GetN() != 4 {
		t.Fatalf("received: %v", done)
	}

	receive(t, l, 1, false, ledger.StateDone)
	receive(t, l, 2, false, ledger.StateUncertain) // it had started
	receive(t, l, 3, false, ledger.StateRefused)
	receive(t, l, 4, true, "") // it had not
}

// TestLedger_FullDiskRunsNothing: a command that could not be written down must
// not run, and can when the hub sends it again.
func TestLedger_FullDiskRunsNothing(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	l := openLedger(t, dir)
	receive(t, l, 1, true, "")

	full := func(on bool) {
		mode := os.FileMode(0o700)
		if on {
			mode = 0o500
		}

		must(t, os.Chmod(filepath.Join(dir, "host"), mode))
	}
	full(true)

	if _, _, err := l.Receive(command(2)); err == nil {
		t.Fatal("received without a record")
	}

	if done := l.Done(); done[0].GetN() != 1 {
		t.Fatalf("the hub would hear of %v", done)
	}

	if err := l.Start("c1"); err == nil {
		t.Fatal("started without a record")
	}

	full(false)
	receive(t, l, 1, false, "") // it still waits for its start
	receive(t, l, 2, true, "")

	// The next save says nothing of the start that failed: after a crash the command
	// runs, it is not uncertain.
	receive(t, openLedger(t, dir), 1, true, "")
	must(t, l.Start("c1"))
}

func TestLedger_ForgetsTheOldestEnded(t *testing.T) {
	t.Parallel()

	// A full ledger: the first command never ended, 999 after it did.
	entries := []string{`{"id":"c1","state":"received"}`}
	for n := 2; n <= 1000; n++ {
		entries = append(entries, fmt.Sprintf(`{"id":"c%d","state":"done"}`, n))
	}

	dir := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(dir, "host"), 0o700))
	must(t, os.WriteFile(filepath.Join(dir, "host", "ledger.json"),
		fmt.Appendf(nil, `{"done":{%q:1000},"commands":[%s]}`, epoch, strings.Join(entries, ",")), 0o600))

	l := openLedger(t, dir)
	receive(t, l, 2, false, ledger.StateDone)
	receive(t, l, 1001, true, "")

	receive(t, l, 1, true, "")
	receive(t, l, 2, false, ledger.StateUncertain) // forgotten, and still not run again
	receive(t, l, 3, false, ledger.StateDone)
}

func TestLedger_DamagedFileStopsTheStart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(dir, "host"), 0o700))
	must(t, os.WriteFile(filepath.Join(dir, "host", "ledger.json"), []byte("{"), 0o600))

	if _, err := ledger.OpenLedger(dir); err == nil {
		t.Fatal("a ledger that cannot be read counts as empty")
	}
}
