package domain

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// maxFinishedRuns is how many finished runs are kept.
const maxFinishedRuns = 50

type improveFile struct {
	Runs     []api.ImproveRun `json:"runs"`
	Strategy string           `json:"strategy,omitempty"`
}

// ImproveStore keeps the improvement runs in one private file, the only record of
// them (ADR 0036).
type ImproveStore struct {
	path string
	now  func() time.Time

	mu       sync.RWMutex
	runs     []api.ImproveRun // the oldest first
	strategy string           // empty until the owner chooses one
}

// OpenImproveStore reads the runs. One that was running when the hub ended is
// marked interrupted.
func OpenImproveStore(path string, now func() time.Time) (*ImproveStore, error) {
	if now == nil {
		now = time.Now
	}

	s := &ImproveStore{path: path, now: now}

	data, err := os.ReadFile(path) //nolint:gosec // the path comes from the hub's configuration
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}

	if err != nil {
		return nil, fmt.Errorf("orders: read improvement runs: %w", err)
	}

	var file improveFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("orders: decode improvement runs: %w", err)
	}

	if file.Strategy != "" {
		if _, err := StrategyPair(file.Strategy); err != nil {
			return nil, fmt.Errorf("orders: improvement runs: %w", err)
		}
	}

	s.runs, s.strategy = file.Runs, file.Strategy
	cut := false

	for i := range s.runs {
		if s.runs[i].State == api.ImproveRunning {
			s.runs[i].State, s.runs[i].UpdatedAt = api.ImproveInterrupted, s.stamp()
			cut = true
		}
	}

	if cut {
		return s, s.saveLocked()
	}

	return s, nil
}

func (s *ImproveStore) stamp() string { return s.now().UTC().Format(time.RFC3339) }

// Strategy is the one the owner chose, or the usual one.
func (s *ImproveStore) Strategy() string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return cmp.Or(s.strategy, StrategyClaudePair)
}

// SetStrategy keeps the strategy for the runs to come.
func (s *ImproveStore) SetStrategy(strategy string) error {
	if _, err := StrategyPair(strategy); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	was := s.strategy
	s.strategy = strategy

	if err := s.saveLocked(); err != nil {
		s.strategy = was

		return err
	}

	return nil
}

// Runs are all runs, the newest first, without their texts,
// cases and golden tests.
func (s *ImproveStore) Runs() []api.ImproveRun {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]api.ImproveRun, 0, len(s.runs))

	for _, r := range slices.Backward(s.runs) {
		r.Text, r.Cases, r.Golden = "", nil, nil
		out = append(out, cloneRun(r))
	}

	return out
}

// Run is one run with all it holds.
func (s *ImproveStore) Run(id string) (api.ImproveRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	i := s.indexLocked(id)
	if i < 0 {
		return api.ImproveRun{}, fmt.Errorf("%w: improvement run %q", ErrNotFound, id)
	}

	return cloneRun(s.runs[i]), nil
}

func (s *ImproveStore) indexLocked(id string) int {
	return slices.IndexFunc(s.runs, func(r api.ImproveRun) bool { return r.ID == id })
}

// Begin stores a new running run and gives it an id. Only one runs at a time.
func (s *ImproveStore) Begin(run api.ImproveRun) (api.ImproveRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if i := slices.IndexFunc(s.runs, func(r api.ImproveRun) bool { return r.State == api.ImproveRunning }); i >= 0 {
		return api.ImproveRun{}, fmt.Errorf("%w: an improvement run is going, of %s", ErrConflict, s.runs[i].Title)
	}

	run.ID = "imp-" + strings.ToLower(ulid.Make().String())
	run.State, run.Step = api.ImproveRunning, api.ImproveStepBefore
	run.CreatedAt = s.stamp()
	run.UpdatedAt = run.CreatedAt

	was := s.runs
	s.runs = append(slices.Clone(was), cloneRun(run))

	if err := s.saveLocked(); err != nil {
		s.runs = was

		return api.ImproveRun{}, err
	}

	return run, nil
}

// Update changes one run. What fn did stands also when it could not be saved: the
// error says so, and the next change writes the whole file again.
func (s *ImproveStore) Update(id string, fn func(*api.ImproveRun) error) (api.ImproveRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	i := s.indexLocked(id)
	if i < 0 {
		return api.ImproveRun{}, fmt.Errorf("%w: improvement run %q", ErrNotFound, id)
	}

	run := cloneRun(s.runs[i])
	if err := fn(&run); err != nil {
		return api.ImproveRun{}, err
	}

	run.UpdatedAt = s.stamp()
	s.runs[i] = cloneRun(run)
	s.pruneLocked()

	return run, s.saveLocked()
}

// pruneLocked drops the oldest finished runs that are too many.
func (s *ImproveStore) pruneLocked() {
	finished := 0

	for i := len(s.runs) - 1; i >= 0; i-- {
		if st := s.runs[i].State; st == api.ImproveRunning || st == api.ImproveWaiting {
			continue
		}

		if finished++; finished > maxFinishedRuns {
			s.runs = slices.Delete(s.runs, i, i+1)
		}
	}
}

func (s *ImproveStore) saveLocked() error {
	data, err := json.Marshal(improveFile{Runs: s.runs, Strategy: s.strategy})
	if err != nil {
		return fmt.Errorf("orders: encode improvement runs: %w", err)
	}

	return atomicWritePrivate(s.path, data)
}

func cloneRun(r api.ImproveRun) api.ImproveRun {
	r.Rounds.Extra = slices.Clone(r.Rounds.Extra)
	r.Cases = slices.Clone(r.Cases)
	r.Golden = slices.Clone(r.Golden)
	r.Proposals = cloneProposals(r.Proposals)
	r.Dropped = cloneProposals(r.Dropped)

	if r.HeldBackCheck != nil {
		check := *r.HeldBackCheck
		r.HeldBackCheck = &check
	}

	return r
}

func cloneProposals(in []api.ImproveProposal) []api.ImproveProposal {
	out := make([]api.ImproveProposal, len(in)) // never null in an answer

	for i, p := range in {
		p.Cases, p.Checks = slices.Clone(p.Cases), slices.Clone(p.Checks)
		out[i] = p
	}

	return out
}
