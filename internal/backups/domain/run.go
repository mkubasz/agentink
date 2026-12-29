package domain

import (
	"errors"
	"slices"
	"time"
)

// Errors of the run and restore deciders.
var (
	ErrRunInProgress   = errors.New("backups: a backup run is already in progress")
	ErrNoTargets       = errors.New("backups: no target is enabled or named")
	ErrRunNotStarted   = errors.New("backups: no run is in progress")
	ErrUnknownTarget   = errors.New("backups: unknown target")
	ErrConfirmMismatch = errors.New("backups: the confirmation does not name the set")
	ErrRestorePending  = errors.New("backups: a restore is already staged")
	ErrNothingStaged   = errors.New("backups: no restore is staged")
	ErrNoSafetyBackup  = errors.New("backups: a restore needs a safety backup of the current state first")
)

// RunPhase is where a backup run stands.
type RunPhase string

// The phases of a run.
const (
	RunIdle     RunPhase = ""
	RunRunning  RunPhase = "running"
	RunFinished RunPhase = "finished"
	RunFailed   RunPhase = "failed"
)

// TargetResult is how one target fared in a run; one failing target never fails the others.
type TargetResult struct {
	Target TargetKind `json:"target"`
	OK     bool       `json:"ok"`
	Error  string     `json:"error,omitempty"`
	Bytes  int64      `json:"bytes,omitempty"`
	Pruned int        `json:"pruned,omitempty"`
}

// RunState is the state of the single backup run the hub allows at a time.
type RunState struct {
	Phase   RunPhase
	RunID   string
	Targets []TargetKind
	SetID   SetID
	Results []TargetResult
	Error   string
}

// RunEvent is a fact about a run. The concrete types are RunStarted, TargetFinished, RunCompleted and RunAborted.
type RunEvent interface{ runEvent() }

// RunStarted says a run began for targets.
type RunStarted struct {
	RunID   string
	Targets []TargetKind
	At      time.Time
}

// TargetFinished carries the result of one target.
type TargetFinished struct{ Result TargetResult }

// RunCompleted says the set was built and every target was tried.
type RunCompleted struct {
	SetID SetID
	At    time.Time
}

// RunAborted says the run could not build a set at all (no key, snapshot failed).
type RunAborted struct {
	Error string
	At    time.Time
}

func (RunStarted) runEvent()     {}
func (TargetFinished) runEvent() {}
func (RunCompleted) runEvent()   {}
func (RunAborted) runEvent()     {}

// StartRun is the command to begin a run on the named targets (empty: every enabled one).
type StartRun struct {
	RunID   string
	Targets []TargetKind
	Enabled []TargetKind
	At      time.Time
}

// DecideStartRun chooses the targets and refuses a second concurrent run.
func DecideStartRun(s RunState, c StartRun) ([]RunEvent, error) {
	if s.Phase == RunRunning {
		return nil, ErrRunInProgress
	}

	targets := c.Targets
	if len(targets) == 0 {
		targets = c.Enabled
	}

	if len(targets) == 0 {
		return nil, ErrNoTargets
	}

	for _, k := range targets {
		if !slices.Contains(c.Enabled, k) {
			return nil, ErrUnknownTarget
		}
	}

	return []RunEvent{RunStarted{RunID: c.RunID, Targets: slices.Clone(targets), At: c.At}}, nil
}

// DecideFinishTarget records one target's result while a run is going.
func DecideFinishTarget(s RunState, r TargetResult) ([]RunEvent, error) {
	if s.Phase != RunRunning {
		return nil, ErrRunNotStarted
	}

	if !slices.Contains(s.Targets, r.Target) {
		return nil, ErrUnknownTarget
	}

	return []RunEvent{TargetFinished{Result: r}}, nil
}

// DecideComplete ends a run whose set was built.
func DecideComplete(s RunState, id SetID, at time.Time) ([]RunEvent, error) {
	if s.Phase != RunRunning {
		return nil, ErrRunNotStarted
	}

	return []RunEvent{RunCompleted{SetID: id, At: at}}, nil
}

// DecideAbort ends a run that produced no set.
func DecideAbort(s RunState, reason string, at time.Time) ([]RunEvent, error) {
	if s.Phase != RunRunning {
		return nil, ErrRunNotStarted
	}

	return []RunEvent{RunAborted{Error: reason, At: at}}, nil
}

// Apply evolves the state; it never fails.
func (s RunState) Apply(e RunEvent) RunState {
	switch e := e.(type) {
	case RunStarted:
		return RunState{Phase: RunRunning, RunID: e.RunID, Targets: e.Targets}
	case TargetFinished:
		s.Results = append(slices.Clone(s.Results), e.Result)
	case RunCompleted:
		s.Phase, s.SetID = RunFinished, e.SetID
	case RunAborted:
		s.Phase, s.Error = RunFailed, e.Error
	}

	return s
}

// RestorePhase is where a restore stands.
type RestorePhase string

// The phases of a restore.
const (
	RestoreNone       RestorePhase = ""
	RestoreStaged     RestorePhase = "staged"
	RestoreApplied    RestorePhase = "applied"
	RestoreRolledBack RestorePhase = "rolled_back"
)

// RestoreState is the state of the one restore the hub keeps staged at a time.
type RestoreState struct {
	Phase       RestorePhase
	SetID       SetID
	Scope       Scope
	SafetySetID SetID
}

// RestoreEvent is a fact about a restore: RestoreStagedEvent, RestoreAppliedEvent or RestoreRolledBackEvent.
type RestoreEvent interface{ restoreEvent() }

// RestoreStagedEvent says a verified restore waits for the next start.
type RestoreStagedEvent struct {
	SetID, SafetySetID SetID
	Scope              Scope
	At                 time.Time
}

// RestoreAppliedEvent says the next start applied the staged restore.
type RestoreAppliedEvent struct{ At time.Time }

// RestoreRolledBackEvent says an apply failed and the safety copy was put back.
type RestoreRolledBackEvent struct {
	Reason string
	At     time.Time
}

func (RestoreStagedEvent) restoreEvent()     {}
func (RestoreAppliedEvent) restoreEvent()    {}
func (RestoreRolledBackEvent) restoreEvent() {}

// StageRestore is the command to stage a restore. Confirm is the text the owner typed; it must
// equal the set id.
type StageRestore struct {
	SetID       SetID
	Scope       Scope
	Confirm     string
	SafetySetID SetID
	At          time.Time
}

// DecideStageRestore refuses an unconfirmed restore, a second staged one, and one without a safety backup.
func DecideStageRestore(s RestoreState, c StageRestore) ([]RestoreEvent, error) {
	switch {
	case c.Confirm != string(c.SetID) || c.SetID == "":
		return nil, ErrConfirmMismatch
	case s.Phase == RestoreStaged:
		return nil, ErrRestorePending
	case c.SafetySetID == "":
		return nil, ErrNoSafetyBackup
	}

	return []RestoreEvent{RestoreStagedEvent{SetID: c.SetID, SafetySetID: c.SafetySetID, Scope: c.Scope, At: c.At}}, nil
}

// DecideApplyRestore marks a staged restore applied.
func DecideApplyRestore(s RestoreState, at time.Time) ([]RestoreEvent, error) {
	if s.Phase != RestoreStaged {
		return nil, ErrNothingStaged
	}

	return []RestoreEvent{RestoreAppliedEvent{At: at}}, nil
}

// DecideRollbackRestore marks a staged restore rolled back.
func DecideRollbackRestore(s RestoreState, reason string, at time.Time) ([]RestoreEvent, error) {
	if s.Phase != RestoreStaged {
		return nil, ErrNothingStaged
	}

	return []RestoreEvent{RestoreRolledBackEvent{Reason: reason, At: at}}, nil
}

// Apply evolves the state; it never fails.
func (s RestoreState) Apply(e RestoreEvent) RestoreState {
	switch e := e.(type) {
	case RestoreStagedEvent:
		return RestoreState{Phase: RestoreStaged, SetID: e.SetID, Scope: e.Scope, SafetySetID: e.SafetySetID}
	case RestoreAppliedEvent:
		s.Phase = RestoreApplied
	case RestoreRolledBackEvent:
		s.Phase = RestoreRolledBack
	}

	return s
}

// RunRecord is one line of instance/backup-history.jsonl: what a finished or aborted run did. It
// carries no secret and no key, only target names, sizes and error text.
type RunRecord struct {
	RunID      string         `json:"run_id"`
	SetID      SetID          `json:"set_id,omitempty"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt time.Time      `json:"finished_at"`
	Results    []TargetResult `json:"results,omitempty"`
	Error      string         `json:"error,omitempty"`
}

// OK reports whether the run built a set and every target took it.
func (r RunRecord) OK() bool {
	if r.Error != "" || r.SetID == "" {
		return false
	}

	for _, t := range r.Results {
		if !t.OK {
			return false
		}
	}

	return len(r.Results) > 0
}
