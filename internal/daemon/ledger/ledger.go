// Package ledger remembers the hub's commands on a registered machine, so that
// each runs at most once however often the hub sends it (ADR 0022).
package ledger

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// How a command ended.
const (
	StateDone      = "done"
	StateRefused   = "refused"
	StateUncertain = "uncertain" // it was started and nobody saw the end

	stateReceived = "received"
	stateStarted  = "started"
)

const (
	keepCommands = 1000
	keepEpochs   = 1000
)

// Outcome is how a command ended, with a reason for the owner.
type Outcome struct {
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

// Refused is the outcome of a command that cannot be done, with the error as its reason.
func Refused(err error) Outcome { return Outcome{State: StateRefused, Reason: err.Error()} }

// OutcomeOf is done for a nil error, and refused for any other.
func OutcomeOf(err error) Outcome {
	if err != nil {
		return Refused(err)
	}

	return Outcome{State: StateDone}
}

// Ledger remembers the hub's commands, so that each runs at most once however
// often the hub sends it. Every step is on the disk before the next is taken.
type Ledger struct {
	path string

	mu     sync.Mutex
	stored ledgerFile
	active map[string]bool // handed out in this process and not finished
}

type ledgerFile struct {
	Done     map[string]uint64 `json:"done"` // the highest number of each epoch
	Commands []ledgerEntry     `json:"commands"`
}

type ledgerEntry struct {
	ID string `json:"id"`
	Outcome
}

func (e ledgerEntry) ended() bool { return e.State != stateReceived && e.State != stateStarted }

// OpenLedger reads the ledger under dataDir. A command that the process before
// this one had started is uncertain from now on: running it again could do twice
// what the owner asked for once.
func OpenLedger(dataDir string) (*Ledger, error) {
	l := &Ledger{path: filepath.Join(dataDir, "host", "ledger.json"), active: map[string]bool{}}

	raw, err := os.ReadFile(l.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("daemon: ledger: %w", err)
	}

	if err == nil {
		if err := json.Unmarshal(raw, &l.stored); err != nil {
			return nil, fmt.Errorf("daemon: ledger %s: %w", l.path, err)
		}
	}

	if l.stored.Done == nil {
		l.stored.Done = map[string]uint64{}
	}

	for i, e := range l.stored.Commands {
		if e.State == stateStarted {
			l.stored.Commands[i].Outcome = Outcome{State: StateUncertain, Reason: "the daemon stopped while it ran"}
		}
	}

	return l, nil
}

// Receive writes down a command before anything is done with it. run says that it
// is the caller's to run; otherwise out is how it ended, or empty while it runs.
func (l *Ledger) Receive(c *hostpb.Command) (run bool, out Outcome, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.active[c.GetId()] {
		return false, Outcome{}, nil
	}

	seq := c.GetSeq()

	if i := l.index(c.GetId()); i >= 0 {
		if e := l.stored.Commands[i]; e.ended() {
			return false, e.Outcome, nil
		}

		l.active[c.GetId()] = true // received by an earlier process, which did not start it

		return true, Outcome{}, nil
	}

	if seq.GetN() <= l.stored.Done[seq.GetEpoch()] {
		return false, Outcome{State: StateUncertain, Reason: "the machine no longer remembers this command"}, nil
	}

	before := l.stored
	l.stored.Done = maps.Clone(before.Done)
	l.stored.Done[seq.GetEpoch()] = seq.GetN()

	l.stored.Commands = append(slices.Clone(before.Commands), ledgerEntry{ID: c.GetId(), Outcome: Outcome{State: stateReceived}})
	l.trim()

	if err := l.save(); err != nil {
		l.stored = before

		return false, Outcome{}, err
	}

	l.active[c.GetId()] = true

	return true, Outcome{}, nil
}

// Start is the last step before a command runs. After an error it must not run,
// and Start may be called again.
func (l *Ledger) Start(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if err := l.set(id, Outcome{State: stateStarted}); err != nil {
		l.put(id, Outcome{State: stateReceived})

		return err
	}

	return nil
}

// Finish stores how a command ended. After an error this process still knows it.
func (l *Ledger) Finish(id string, out Outcome) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	delete(l.active, id)

	return l.set(id, out)
}

// Release gives back a command that was never started.
func (l *Ledger) Release(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	delete(l.active, id)
}

// Done names the highest number received in each epoch.
func (l *Ledger) Done() []*hostpb.Seq {
	l.mu.Lock()
	defer l.mu.Unlock()

	out := make([]*hostpb.Seq, 0, len(l.stored.Done))
	for _, epoch := range slices.Sorted(maps.Keys(l.stored.Done)) {
		out = append(out, &hostpb.Seq{Epoch: epoch, N: l.stored.Done[epoch]})
	}

	return out
}

func (l *Ledger) index(id string) int {
	return slices.IndexFunc(l.stored.Commands, func(e ledgerEntry) bool { return e.ID == id })
}

func (l *Ledger) put(id string, out Outcome) {
	if i := l.index(id); i >= 0 {
		l.stored.Commands[i].Outcome = out
	}
}

func (l *Ledger) set(id string, out Outcome) error {
	l.put(id, out)

	return l.save()
}

// trim forgets the oldest ended commands, and the oldest epochs.
func (l *Ledger) trim() {
	for extra := len(l.stored.Commands) - keepCommands; extra > 0; extra-- {
		i := slices.IndexFunc(l.stored.Commands, ledgerEntry.ended)
		if i < 0 {
			break
		}

		l.stored.Commands = slices.Delete(l.stored.Commands, i, i+1)
	}

	if extra := len(l.stored.Done) - keepEpochs; extra > 0 {
		for _, epoch := range slices.SortedFunc(maps.Keys(l.stored.Done), strings.Compare)[:extra] {
			delete(l.stored.Done, epoch)
		}
	}
}

func (l *Ledger) save() error {
	raw, err := json.Marshal(l.stored)
	if err != nil {
		return fmt.Errorf("daemon: ledger: %w", err)
	}

	if err := atomicfile.Write(l.path, raw); err != nil {
		return fmt.Errorf("daemon: ledger: %w", err)
	}

	return nil
}
