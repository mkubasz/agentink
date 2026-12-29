package workflowkit

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Guards that ask what is known about a spec's plan and its gate rows (ADR 0074).
const (
	GuardAcceptedPlan  = "require_accepted_plan"
	GuardCurrentChecks = "require_current_checks"

	builtinID = "spec-flow"
)

var guards = []string{GuardNoOpenCriticalQuestions, GuardRequireNote, GuardAcceptedPlan, GuardCurrentChecks}

// ErrMove means that a workflow has no such stage or does not list the move.
var ErrMove = errors.New("specflow: the workflow has no such move")

func validateChecks(wf api.WorkflowDefinition) error {
	current := false

	for _, tr := range wf.Transitions {
		if slices.Contains(tr.Guards, GuardCurrentChecks) {
			current = true

			if slices.Contains(tr.Guards, GuardAcceptedPlan) {
				return fmt.Errorf("%w: %s -> %s has both %s and %s", ErrInvalidWorkflow, tr.From, tr.To, GuardAcceptedPlan, GuardCurrentChecks)
			}
		}
	}

	if current && (wf.Checks == nil || wf.Checks.GateCommand == "") {
		return fmt.Errorf("%w: %s needs checks.gate_command", ErrInvalidWorkflow, GuardCurrentChecks)
	}

	if wf.Checks == nil {
		return nil
	}

	for _, p := range wf.Checks.Ignore {
		if !plainPath(p) {
			return fmt.Errorf("%w: checks.ignore %q is not a plain path in the repository", ErrInvalidWorkflow, p)
		}
	}

	return nil
}

func plainPath(p string) bool {
	clean := strings.TrimSuffix(p, "/")

	return clean != "." && clean != ".." && !path.IsAbs(p) && path.Clean(clean) == clean &&
		!strings.HasPrefix(clean, "../") && !strings.ContainsAny(p, `*?[]\`)
}

func checksGuard(tr api.TransitionRule) string {
	for _, g := range tr.Guards {
		if g == GuardAcceptedPlan || g == GuardCurrentChecks {
			return g
		}
	}

	return ""
}

// Crossing is a move of a spec from one stage to another as these guards see it.
type Crossing struct {
	Guard    string // empty for a free move
	From, To string // stage ids
	ToLabel  string
	// FromDone and ToDone say that the stage is a terminal one.
	FromDone, ToDone bool
	// Forward says that the spec comes from an earlier stage.
	Forward bool
	// Closes says that the move also ends the spec: its status becomes done.
	Closes bool
	// WasDone says that the spec is over already: its status is done.
	WasDone bool
}

// CrossingOf is the move of a spec from the step and status it has to others.
func CrossingOf(wf api.WorkflowDefinition, step, status, toStep, toStatus string) (Crossing, error) {
	named, ok := FindStage(wf, toStep)
	if !ok {
		return Crossing{}, fmt.Errorf("%w: it has no stage %q", ErrMove, toStep)
	}

	to, ok := StageOf(wf, named.ID, toStatus)
	if !ok {
		return Crossing{}, fmt.Errorf("%w: it has no stage %q", ErrMove, toStep)
	}

	x := Crossing{From: fold(step), To: to.ID, ToLabel: to.Label, ToDone: to.Terminal, Closes: to.Terminal && fold(toStatus) == statusDone}

	if from, ok := StageOf(wf, step, status); ok {
		x.From, x.FromDone = from.ID, from.Terminal
		x.WasDone = from.Terminal && fold(status) == statusDone
	}

	x.Forward = stageIndex(wf, x.From) < stageIndex(wf, x.To)

	if len(wf.Transitions) == 0 {
		return x, nil
	}

	rule, listed := MatchTransition(wf.Transitions, x.From, x.To)
	if !listed && x.From != x.To {
		return Crossing{}, fmt.Errorf("%w: %s -> %s", ErrMove, x.From, x.To)
	}

	// A spec that is over has nothing left to judge while it stays where it is.
	if !x.WasDone || x.From != x.To {
		x.Guard = checksGuard(rule)
	}

	return x, nil
}

// BeforePlan reports whether a spec there has not yet come to the first stage
// that needs an accepted plan.
func BeforePlan(wf api.WorkflowDefinition, step, status string) bool {
	from, ok := StageOf(wf, step, status)
	before := false

	for _, tr := range wf.Transitions {
		if slices.Contains(tr.Guards, GuardAcceptedPlan) {
			if !ok || stageIndex(wf, from.ID) >= stageIndex(wf, tr.To) {
				return false
			}

			before = true
		}
	}

	return before
}

// PlanNeeded reports whether a spec there is at or past the first stage that needs
// an accepted plan. In a workflow that asks for no plan it never is.
func PlanNeeded(wf api.WorkflowDefinition, step, status string) bool {
	return !BeforePlan(wf, step, status) && slices.ContainsFunc(wf.Transitions, func(tr api.TransitionRule) bool {
		return slices.Contains(tr.Guards, GuardAcceptedPlan)
	})
}

func stageIndex(wf api.WorkflowDefinition, id string) int {
	return slices.IndexFunc(wf.Stages, func(st api.StageDefinition) bool { return st.ID == id })
}

// StageOf is the stage in which the board shows a spec with this step and status.
func StageOf(wf api.WorkflowDefinition, step, status string) (api.StageDefinition, bool) {
	id := fold(step)

	if IsBuiltin(wf) {
		id = builtinStage(id, fold(status))
	}

	i := stageIndex(wf, id)
	if i < 0 {
		return api.StageDefinition{}, false
	}

	return wf.Stages[i], true
}

// builtinStage is flow.sh's own reading, with the names that old specs have.
func builtinStage(step, status string) string {
	switch status {
	case statusDone:
		return stageDone
	case statusTodo:
		return stageBacklog
	}

	switch step {
	case stageAnalyst, stageDone:
		return step
	case stageResearcher, roleResearch, "investigation":
		return stageResearcher
	case stageArchitect, "spec", "design", "critique", stagePlan:
		return stageArchitect
	case stageDeveloper, "job", stageBuild, "review":
		return stageDeveloper
	case stageQA, "tests", "deploy", "gate":
		return stageQA
	default:
		return stageBacklog
	}
}

func fold(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// MatchTransition is the rule of a move; a named stage goes before *.
func MatchTransition(rules []api.TransitionRule, fromID, toID string) (api.TransitionRule, bool) {
	var (
		wildcard api.TransitionRule
		hasWild  bool
	)

	for _, r := range rules {
		if r.To != toID {
			continue
		}

		if r.From == fromID {
			return r, true
		}

		if r.From == "*" && !hasWild {
			wildcard = r
			hasWild = true
		}
	}

	return wildcard, hasWild
}

// FindStage finds a stage by its id or its label.
func FindStage(wf api.WorkflowDefinition, name string) (api.StageDefinition, bool) {
	target := strings.ToLower(strings.TrimSpace(name))
	if target == "" {
		return api.StageDefinition{}, false
	}

	for _, st := range wf.Stages {
		if strings.EqualFold(st.ID, target) || strings.EqualFold(st.Label, target) {
			return st, true
		}
	}

	return api.StageDefinition{}, false
}

// IsBuiltin reports whether the stages are those of the spec flow.
func IsBuiltin(wf api.WorkflowDefinition) bool {
	if wf.ID == "" {
		return true
	}

	if wf.ID != builtinID {
		return false
	}

	def := defaultSpecFlowWorkflow()
	if len(wf.Stages) != len(def.Stages) {
		return false
	}

	for i := range def.Stages {
		if wf.Stages[i].ID != def.Stages[i].ID {
			return false
		}
	}

	return true
}
