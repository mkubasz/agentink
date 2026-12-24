package domain

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
)

// Workflow configuration defaults and guard identifiers (ADR 0013).
const (
	DefaultWorkflowID            = "spec-flow"
	WorkflowConfigRelPath        = ".agentink/workflow.json"
	MaxWorkflowFileBytes         = 262144
	ColOther                     = "Other"
	GuardNoOpenCriticalQuestions = workflowkit.GuardNoOpenCriticalQuestions
	GuardRequireNote             = workflowkit.GuardRequireNote
)

// DefaultSpecFlowWorkflow returns the zero-config 7-stage spec-flow workflow.
func DefaultSpecFlowWorkflow() api.WorkflowDefinition {
	return api.WorkflowDefinition{
		ID:    DefaultWorkflowID,
		Label: "Spec Flow",
		Stages: []api.StageDefinition{
			{ID: stageBacklog, Label: ColBacklog, AllowedStatuses: []string{StatusTodo}, DefaultStatus: StatusTodo, Role: stageBacklog},
			{ID: stageAnalyst, Label: ColAnalyst, AllowedStatuses: []string{StatusDoing, StatusBlocked}, DefaultStatus: StatusDoing, Role: "analysis"},
			{ID: "researcher", Label: ColResearcher, AllowedStatuses: []string{StatusDoing, StatusBlocked}, DefaultStatus: StatusDoing, Role: "research"},
			{ID: "architect", Label: ColArchitect, AllowedStatuses: []string{StatusDoing, StatusBlocked}, DefaultStatus: StatusDoing, Role: "architecture"},
			{ID: "developer", Label: ColDeveloper, AllowedStatuses: []string{StatusDoing, StatusBlocked}, DefaultStatus: StatusDoing, Role: "development"},
			{ID: "qa", Label: ColQA, AllowedStatuses: []string{StatusDoing, StatusBlocked}, DefaultStatus: StatusDoing, Role: "qa"},
			{ID: "done", Label: ColDone, AllowedStatuses: []string{StatusDone}, DefaultStatus: StatusDone, Terminal: true, Role: "done"},
		},
	}
}

// LoadProjectWorkflow loads optional .agentink/workflow.json inside projectRoot
// via SafeFilePath (<= 256 KB, validated by contracts/workflow.schema.json).
// When the file is absent, it returns DefaultSpecFlowWorkflow(), false, nil.
// Any malformed, oversized, or symlink-escaping file returns ErrInvalidWorkflow.
func LoadProjectWorkflow(projectRoot string) (api.WorkflowDefinition, bool, error) {
	if strings.TrimSpace(projectRoot) == "" {
		return DefaultSpecFlowWorkflow(), false, nil
	}

	if !workflowFilePresent(projectRoot) {
		return DefaultSpecFlowWorkflow(), false, nil
	}

	absPath, err := SafeFilePath(projectRoot, WorkflowConfigRelPath)
	if err != nil {
		return api.WorkflowDefinition{}, true, fmt.Errorf("%w: %w", ErrInvalidWorkflow, err)
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return api.WorkflowDefinition{}, true, fmt.Errorf("%w: stat: %w", ErrInvalidWorkflow, err)
	}

	if info.Size() > MaxWorkflowFileBytes {
		return api.WorkflowDefinition{}, true, fmt.Errorf("%w: file exceeds %d bytes", ErrInvalidWorkflow, MaxWorkflowFileBytes)
	}

	raw, err := os.ReadFile(absPath) //nolint:gosec // verified by SafeFilePath
	if err != nil {
		return api.WorkflowDefinition{}, true, fmt.Errorf("%w: read: %w", ErrInvalidWorkflow, err)
	}

	wf, err := ParseWorkflowJSON(raw)
	if err != nil {
		return api.WorkflowDefinition{}, true, err
	}

	return wf, true, nil
}

func workflowFilePresent(projectRoot string) bool {
	dirPath := filepath.Join(projectRoot, ".agentink")
	if _, err := os.Lstat(dirPath); errors.Is(err, os.ErrNotExist) {
		return false
	}

	filePath := filepath.Join(dirPath, "workflow.json")
	if _, err := os.Lstat(filePath); errors.Is(err, os.ErrNotExist) {
		return false
	}

	return true
}

// ParseWorkflowJSON validates raw JSON bytes against contracts/workflow.schema.json
// and checks workflow graph integrity (unique stage IDs, valid default statuses,
// valid transition endpoints and guards).
func ParseWorkflowJSON(raw []byte) (api.WorkflowDefinition, error) {
	return workflowkit.ValidateAndNormalizeWorkflowJSON(raw) //nolint:wrapcheck // it is ErrInvalidWorkflow with the reason
}

// ResolveColumn resolves (step, status) to a display column name under wf.
// Built-in spec-flow keeps ColumnOf(step, status) unchanged; custom workflows
// match stage.id == strings.ToLower(step) deterministically and fall back to Other.
func ResolveColumn(wf api.WorkflowDefinition, step, status string) string {
	if st, ok := workflowkit.StageOf(wf, step, status); ok {
		return st.Label
	}

	return ColOther
}

// IsTerminal reports whether (column, status) represents a terminal stage in wf.
func IsTerminal(wf api.WorkflowDefinition, column, status string) bool {
	if workflowkit.IsBuiltin(wf) {
		return strings.EqualFold(strings.TrimSpace(status), StatusDone) ||
			strings.EqualFold(strings.TrimSpace(column), ColDone)
	}

	if st, ok := workflowkit.FindStage(wf, column); ok {
		return st.Terminal
	}

	return false
}

// ValidateWorkflowTransition resolves a requested move against wf, checking
// stage validity, allowed statuses, declared transitions, and v1 guards.
func ValidateWorkflowTransition(
	wf api.WorkflowDefinition,
	currentStep, currentColumn, reqColumn, reqStep, reqStatus, note string,
	openCritical int,
) (string, string, string, bool, error) {
	if workflowkit.IsBuiltin(wf) && len(wf.Transitions) == 0 {
		nextStep, nextStatus, nextCol, err := TransitionFor(reqColumn, reqStep, reqStatus, currentStep)
		if err != nil {
			return "", "", "", false, err
		}

		return nextStep, nextStatus, nextCol, IsTerminal(wf, nextCol, nextStatus), nil
	}

	targetName := strings.TrimSpace(reqColumn)
	if targetName == "" {
		targetName = strings.TrimSpace(reqStep)
	}

	target, ok := workflowkit.FindStage(wf, targetName)
	if !ok {
		return "", "", "", false, fmt.Errorf("%w: %q", ErrBadColumn, targetName)
	}

	nextStatus, err := resolveStageStatus(target, reqStatus)
	if err != nil {
		return "", "", "", false, err
	}

	fromStage := resolveCurrentStageID(wf, currentStep, currentColumn)
	if err := checkTransitionAndGuards(wf, fromStage, target.ID, note, openCritical); err != nil {
		return "", "", "", false, err
	}

	nextStep := target.ID
	if workflowkit.IsBuiltin(wf) && target.ID == "backlog" {
		nextStep = strings.ToLower(strings.TrimSpace(currentStep))
		if nextStep == "" || nextStep == StatusDone {
			nextStep = "analyst"
		}
	}

	return nextStep, nextStatus, target.Label, target.Terminal, nil
}

func resolveStageStatus(stage api.StageDefinition, requested string) (string, error) {
	st := strings.ToLower(strings.TrimSpace(requested))
	if st == "" {
		if stage.DefaultStatus != "" {
			return stage.DefaultStatus, nil
		}

		if len(stage.AllowedStatuses) > 0 {
			return stage.AllowedStatuses[0], nil
		}

		return StatusDoing, nil
	}

	if len(stage.AllowedStatuses) > 0 && !slices.Contains(stage.AllowedStatuses, st) {
		return "", fmt.Errorf("%w: %s only allows %v (got %q)", ErrBadStatus, stage.Label, stage.AllowedStatuses, requested)
	}

	return st, nil
}

func resolveCurrentStageID(wf api.WorkflowDefinition, currentStep, currentColumn string) string {
	if st, ok := workflowkit.FindStage(wf, currentColumn); ok {
		return st.ID
	}

	if st, ok := workflowkit.FindStage(wf, currentStep); ok {
		return st.ID
	}

	return strings.ToLower(strings.TrimSpace(currentStep))
}

func checkTransitionAndGuards(wf api.WorkflowDefinition, fromID, toID, note string, openCritical int) error {
	if len(wf.Transitions) == 0 {
		return nil
	}

	rule, matched := workflowkit.MatchTransition(wf.Transitions, fromID, toID)
	if !matched {
		if fromID == toID {
			return nil
		}

		return fmt.Errorf("%w: %s -> %s is not permitted by workflow %q", ErrDisallowedTransition, fromID, toID, wf.ID)
	}

	for _, g := range rule.Guards {
		switch g {
		case GuardRequireNote:
			if strings.TrimSpace(note) == "" {
				return fmt.Errorf("%w: transition %s -> %s requires a note", ErrGuardNoteRequired, fromID, toID)
			}
		case GuardNoOpenCriticalQuestions:
			if openCritical > 0 {
				return fmt.Errorf("%w: transition %s -> %s blocked by %d open critical question(s)", ErrGuardOpenCriticalQuestions, fromID, toID, openCritical)
			}
		}
	}

	return nil
}
