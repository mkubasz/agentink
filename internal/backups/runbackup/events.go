package runbackup

import "github.com/mkubasz/agentink/internal/backups/domain"

// Event is a fact the slice reports. The wire shapes are the contracts under
// contracts/backups/events/v1; the tests validate every event against them.
type Event interface{ EventType() string }

// BackupStarted says a run began (contract backup-started).
type BackupStarted struct {
	RunID   string              `json:"run_id"`
	Targets []domain.TargetKind `json:"targets"`
}

// BackupFinished says a run built a set and tried every target (contract backup-finished).
type BackupFinished struct {
	RunID   string                `json:"run_id"`
	SetID   domain.SetID          `json:"set_id"`
	Results []domain.TargetResult `json:"results"`
}

// BackupFailed says a run could not build a set at all (contract backup-failed).
type BackupFailed struct {
	RunID string `json:"run_id"`
	Error string `json:"error"`
}

// EventType implements Event.
func (BackupStarted) EventType() string { return "BackupStarted" }

// EventType implements Event.
func (BackupFinished) EventType() string { return "BackupFinished" }

// EventType implements Event.
func (BackupFailed) EventType() string { return "BackupFailed" }
