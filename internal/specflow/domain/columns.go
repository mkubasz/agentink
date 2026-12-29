// Package domain is the specflow context: parsing and safely mutating
// repository spec cards (<!-- spec-card -->) and base plan queues
// (<!-- spec-queue -->) while preserving flow.sh conventions (ADR 0001, ADR 0012).
package domain

import (
	"errors"
	"fmt"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
)

// EventSpecChanged is emitted when a spec card is moved or appended with a log line.
const EventSpecChanged = "SpecChanged"

// SpecChangedSchemaVersion is the current schema_version for SpecChanged envelopes (ADR 0053, ADR 0076).
const SpecChangedSchemaVersion = 2

// RegisterUpcasters registers the specflow event upcasters on u (ADR 0053, ADR 0076).
// SpecChanged v1 payloads are already valid v2 payloads (checked and was_done default to false).
func RegisterUpcasters(u *eventlog.Upcasters) error {
	return u.Register(EventSpecChanged, 1, func(e eventlog.Envelope) (eventlog.Envelope, error) {
		return e, nil
	})
}

// Canonical column and status names.
const (
	ColBacklog    = "Backlog"
	ColAnalyst    = "Analyst"
	ColResearcher = "Researcher"
	ColArchitect  = "Architect"
	ColDeveloper  = "Developer"
	ColQA         = "QA"
	ColDone       = "Done"

	StatusTodo    = "todo"
	StatusDoing   = "doing"
	StatusBlocked = "blocked"
	StatusDone    = "done"

	stageBacklog = "backlog"
	stageAnalyst = "analyst"
)

// Columns are the seven Kanban columns of the spec flow, in pipeline order.
var Columns = []string{ColBacklog, ColAnalyst, ColResearcher, ColArchitect, ColDeveloper, ColQA, ColDone}

// Validation errors for spec transitions and file operations.
var (
	ErrBadColumn                  = errors.New("specflow: unknown column or step")
	ErrBadStatus                  = errors.New("specflow: status not allowed for stage")
	ErrDisallowedTransition       = errors.New("specflow: transition not allowed by project workflow")
	ErrGuardOpenCriticalQuestions = errors.New("specflow: blocked by open critical question(s)")
	ErrGuardNoteRequired          = errors.New("specflow: transition requires a note")
	ErrInvalidWorkflow            = workflowkit.ErrInvalidWorkflow
	ErrNotFound                   = errors.New("specflow: spec not found")
	ErrConflict                   = errors.New("specflow: spec changed on disk (stale spec_hash)")
	ErrPathEscape                 = errors.New("specflow: spec path escapes project root")
	ErrMultilineLog               = errors.New("specflow: log message must be a single line")
	ErrEmptyLogMessage            = errors.New("specflow: log message must not be empty")
	ErrBadOrigin                  = errors.New("specflow: origin must be empty or flow")
	ErrNotACheckout               = errors.New("specflow: the folder is not a checkout of the project")
	ErrNoRow                      = errors.New("specflow: the spec has no such row")
	ErrBadLevel                   = errors.New("specflow: level must be light, medium or high")
)

// SpecChangedData is the structured JSON payload of SpecChanged events emitted
// by movespec and logspec.
type SpecChangedData struct {
	SpecID     string `json:"spec_id"`
	Title      string `json:"title"`
	Path       string `json:"path"`
	Vault      string `json:"vault,omitempty"`
	Step       string `json:"step"`
	Status     string `json:"status"`
	Column     string `json:"column"`
	WorkflowID string `json:"workflow_id,omitempty"`
	Terminal   bool   `json:"terminal,omitempty"`
	Checked    bool   `json:"checked,omitempty"`  // the rows were judged for the last stage
	WasDone    bool   `json:"was_done,omitempty"` // the spec was over before the move
	Branch     string `json:"branch,omitempty"`
	Updated    string `json:"updated"`
	SpecHash   string `json:"spec_hash"`
	Note       string `json:"note,omitempty"`
	Action     string `json:"action"` // "move", "log", "created", "level" or "edit"
	// Origin is "flow" when flow.sh made the change through agentink-cli: flow.sh
	// writes the vault itself, so the copier skips it (INK-8 AQ2 A).
	Origin string `json:"origin,omitempty"`
}

// OriginFlow marks a change flow.sh made through agentink-cli.
const OriginFlow = "flow"

// ValidateOrigin accepts no origin or flow.
func ValidateOrigin(o string) error {
	if o != "" && o != OriginFlow {
		return ErrBadOrigin
	}

	return nil
}

// ColumnOf maps (step, status) to one of the seven Kanban columns, matching
// .agents/skills/spec-flow/scripts/flow.sh.
func ColumnOf(step, status string) string {
	return ResolveColumn(DefaultSpecFlowWorkflow(), step, status)
}

// TransitionFor resolves a requested column/step/status move into canonical
// (step, status, column) values matching flow.sh conventions.
func TransitionFor(column, step, status, currentStep string) (string, string, string, error) {
	col, err := normalizeColumn(column, step)
	if err != nil {
		return "", "", "", err
	}

	st, err := validateTransitionStatus(col, status)
	if err != nil {
		return "", "", "", err
	}

	switch col {
	case ColBacklog:
		nextStep := strings.ToLower(strings.TrimSpace(currentStep))
		if nextStep == "" || nextStep == StatusDone {
			nextStep = stageAnalyst
		}

		return nextStep, StatusTodo, ColBacklog, nil
	case ColDone:
		return StatusDone, StatusDone, ColDone, nil
	default:
		return strings.ToLower(col), st, col, nil
	}
}

func validateTransitionStatus(col, status string) (string, error) {
	st := strings.ToLower(strings.TrimSpace(status))

	switch col {
	case ColBacklog:
		if st != "" && st != StatusTodo {
			return "", fmt.Errorf("%w: Backlog only allows status todo (got %q)", ErrBadStatus, status)
		}

		return StatusTodo, nil
	case ColDone:
		if st != "" && st != StatusDone {
			return "", fmt.Errorf("%w: Done only allows status done (got %q)", ErrBadStatus, status)
		}

		return StatusDone, nil
	default:
		if st == "" {
			return StatusDoing, nil
		}

		if st != StatusDoing && st != StatusBlocked {
			return "", fmt.Errorf("%w: %s only allows status doing or blocked (got %q)", ErrBadStatus, col, status)
		}

		return st, nil
	}
}

func normalizeColumn(column, step string) (string, error) {
	target := strings.TrimSpace(column)
	if target == "" {
		target = strings.TrimSpace(step)
	}

	switch strings.ToLower(target) {
	case stageBacklog:
		return ColBacklog, nil
	case stageAnalyst:
		return ColAnalyst, nil
	case "researcher":
		return ColResearcher, nil
	case "architect":
		return ColArchitect, nil
	case "developer":
		return ColDeveloper, nil
	case "qa":
		return ColQA, nil
	case StatusDone:
		return ColDone, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrBadColumn, target)
	}
}
