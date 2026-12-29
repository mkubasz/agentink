package runbackup

import "github.com/mkubasz/agentink/internal/backups/domain"

// Command asks for one backup run.
type Command struct {
	// Targets names the targets to write; empty means every enabled one.
	Targets []domain.TargetKind
}

// Result is what a run did. A run that built a set always returns a Result, even when some targets
// failed: look at Results, or OK.
type Result struct {
	RunID   string
	SetID   domain.SetID
	Results []domain.TargetResult
}

// OK reports whether every target took the set.
func (r Result) OK() bool {
	for _, t := range r.Results {
		if !t.OK {
			return false
		}
	}

	return len(r.Results) > 0
}
