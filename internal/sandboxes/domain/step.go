package domain

import (
	"fmt"
	"time"
)

// Outcome is what Observe found under the allocation key.
type Outcome string

// Observation outcomes (driver/v1/observation).
const (
	OutcomePresent   Outcome = "Present"
	OutcomeAbsent    Outcome = "Absent"
	OutcomeUnknown   Outcome = "Unknown"   // no answer: never proof of absence
	OutcomeForeign   Outcome = "Foreign"   // same key, another ownership proof
	OutcomeAmbiguous Outcome = "Ambiguous" // the engine cannot tell
)

// Observation is the answer of Observe. The controller stamps Generation and
// RuntimeEpoch with the values of the claim it acted under.
type Observation struct {
	Outcome    Outcome     `json:"outcome"`
	Phase      Phase       `json:"phase,omitempty"`
	Conditions []Condition `json:"conditions,omitempty"`
	ExternalID string      `json:"externalId,omitempty"`
	ObservedAt time.Time   `json:"observedAt"`
	Reason     string      `json:"reason,omitempty"`
	ExitCode   *int        `json:"exitCode,omitempty"`

	Generation   uint64 `json:"-"`
	RuntimeEpoch uint64 `json:"-"`
}

// Step is the one thing the controller does next for a sandbox.
type Step string

// Steps.
const (
	StepNone           Step = "none"
	StepCreate         Step = "create"
	StepStart          Step = "start"
	StepStop           Step = "stop"
	StepSuspend        Step = "suspend"
	StepResume         Step = "resume"
	StepDelete         Step = "delete"
	StepConfirmRemoval Step = "confirm-removal"
	StepReview         Step = "review" // nothing automatic: an operator decides
)

// NextStep compares the desired state with the latest observation. It never
// recreates a sandbox that existed and vanished, and never acts on an
// unknown, foreign or ambiguous answer.
func NextStep(s Sandbox, obs Observation) Step {
	switch obs.Outcome {
	case OutcomeUnknown:
		return StepNone
	case OutcomeForeign, OutcomeAmbiguous:
		return StepReview
	case OutcomeAbsent:
		switch {
		case s.Desired == DesiredDeleted && s.Status.Phase != PhaseDeleted:
			return StepConfirmRemoval
		case s.Desired != DesiredDeleted && s.Binding.ExternalID == "" && !s.Status.Phase.Finished():
			return StepCreate
		default:
			return StepNone
		}
	case OutcomePresent:
		return presentStep(s.Desired, obs.Phase)
	}

	return StepNone
}

func presentStep(desired DesiredState, phase Phase) Step {
	switch {
	case desired == DesiredDeleted:
		return StepDelete
	case phase.Transitional() || phase.Finished():
		return StepNone
	case desired == DesiredRunning && phase == PhaseStopped:
		return StepStart
	case desired == DesiredRunning && phase == PhaseSuspended:
		return StepResume
	case desired == DesiredStopped && phase == PhaseReady:
		return StepStop
	case desired == DesiredSuspended && phase == PhaseReady:
		return StepSuspend
	}

	return StepNone
}

// DecideStep records that the controller starts a step: the transitional
// phase, the operation running, and a new runtime epoch for a step that
// starts a lifetime of the process (create, start, resume).
func DecideStep(s Sandbox, st Step, op *Operation, at time.Time) (Decision, error) {
	now := UTC(at)

	phase, newLifetime := stepPhase(st)
	if phase == "" {
		return Decision{}, fmt.Errorf("%w: step %q changes no phase", ErrInvalid, st)
	}

	e := Event{Type: EventPhaseChanged, SandboxID: s.ID, At: now, Phase: phase, PreviousPhase: s.Status.Phase}
	if newLifetime {
		e.RuntimeEpoch = s.Status.RuntimeEpoch + 1
	}

	if st == StepDelete {
		e.Conditions = []Condition{{Type: CondCleanupPending, Status: CondTrue, LastTransitionTime: &now}}
	}

	d := Decision{Events: []Event{e}}

	if op != nil && op.State == OpQueued {
		running := *op
		running.State, running.Attempt, running.UpdatedAt = OpRunning, running.Attempt+1, now
		d.Operations = append(d.Operations, running)
	}

	if s.Status.Phase == phase && !newLifetime && len(d.Operations) == 0 {
		return Decision{}, nil
	}

	return d, nil
}

func stepPhase(st Step) (Phase, bool) {
	switch st {
	case StepCreate:
		return PhaseProvisioning, true
	case StepStart:
		return PhaseStarting, true
	case StepResume:
		return PhaseResuming, true
	case StepStop:
		return PhaseStopping, false
	case StepSuspend:
		return PhaseSuspending, false
	case StepDelete:
		return PhaseDeleting, false
	case StepNone, StepConfirmRemoval, StepReview:
	}

	return "", false
}

// DecideObservation turns an observation into events. It rejects an answer
// for an older generation or runtime epoch, records a lost answer as Unknown
// (never as absence), and a foreign or undecidable answer as NeedsReview.
func DecideObservation(s Sandbox, obs Observation, op *Operation) (Decision, error) {
	if obs.Generation < s.Generation {
		return Decision{}, fmt.Errorf("%w: %d < %d", ErrStaleGeneration, obs.Generation, s.Generation)
	}

	if obs.RuntimeEpoch < s.Status.RuntimeEpoch {
		return Decision{}, fmt.Errorf("%w: %d < %d", ErrStaleEpoch, obs.RuntimeEpoch, s.Status.RuntimeEpoch)
	}

	at := UTC(obs.ObservedAt)
	base := Event{SandboxID: s.ID, At: at, ObservedAt: at, Reason: obs.Reason}

	switch obs.Outcome {
	case OutcomeUnknown:
		return phaseTo(s, base, PhaseUnknown), nil
	case OutcomeForeign, OutcomeAmbiguous:
		return needsReview(s, base, op), nil
	case OutcomeAbsent:
		return observedAbsent(s, base, op), nil
	case OutcomePresent:
		return observedPresent(s, base, obs, op), nil
	}

	return Decision{}, fmt.Errorf("%w: outcome %q", ErrInvalid, obs.Outcome)
}

func phaseTo(s Sandbox, e Event, p Phase) Decision {
	e.Type = EventObserved
	if s.Status.Phase != p {
		e.Type, e.Phase, e.PreviousPhase = EventPhaseChanged, p, s.Status.Phase
	}

	return Decision{Events: []Event{e}}
}

// needsReview signals the operator once; while the condition stands a
// repeated answer is only a heartbeat.
func needsReview(s Sandbox, e Event, op *Operation) Decision {
	now := e.At
	waiting := op == nil || op.State.Done() || op.State == OpReconciling

	if s.Status.Condition(CondNeedsReview) && waiting {
		e.Type = EventObserved

		return Decision{Events: []Event{e}}
	}

	e.Type = EventReviewNeeded
	e.Conditions = []Condition{{Type: CondNeedsReview, Status: CondTrue, Reason: "OwnershipUndecided", LastTransitionTime: &now}}
	d := Decision{Events: []Event{e}}

	if op != nil && !op.State.Done() && op.State != OpReconciling {
		o := *op
		o.State, o.UpdatedAt = OpReconciling, now
		d.Operations = append(d.Operations, o)
	}

	return d
}

func observedAbsent(s Sandbox, e Event, op *Operation) Decision {
	e.Confirmed = true

	if s.Desired == DesiredDeleted || s.Binding.ExternalID == "" || s.Status.Phase.Finished() {
		e.Type = EventObserved

		return Decision{Events: []Event{e}} // removal is DecideRemoval's; a create is still to come
	}

	// It existed and vanished: the sandbox failed; it is never recreated.
	e.Reason = "RuntimeLost"
	d := phaseTo(s, e, PhaseFailed)

	return finishOperation(d, s, op, e.At, &OperationError{Code: "RuntimeLost", Detail: "the allocation disappeared"})
}

func observedPresent(s Sandbox, e Event, obs Observation, op *Operation) Decision {
	e.Confirmed = true
	e.Conditions = obs.Conditions
	e.ExitCode = obs.ExitCode

	if obs.ExternalID != "" && obs.ExternalID != s.Binding.ExternalID {
		e.Binding = &Binding{ExternalID: obs.ExternalID}
	}

	phase := obs.Phase
	if s.Desired == DesiredDeleted {
		phase = PhaseDeleting // still visible: the reservation stays held
	}

	d := phaseTo(s, e, phase)

	reached := reachedDesired(s.Desired, phase)
	if reached {
		d.Events[0].ObservedGeneration = s.Generation
	}

	if phase == PhaseReady && s.Status.Phase != PhaseReady {
		now := e.At
		d.Events = append(d.Events, Event{
			Type: EventReady, SandboxID: s.ID, At: e.At, RuntimeEpoch: s.Status.RuntimeEpoch,
			Conditions: []Condition{{Type: CondRuntimeReady, Status: CondTrue, LastTransitionTime: &now}},
		})
	}

	switch {
	case reached:
		return finishOperation(d, s, op, e.At, nil)
	case phase == PhaseFailed:
		return finishOperation(d, s, op, e.At, &OperationError{Code: "RuntimeFailed", Detail: obs.Reason})
	}

	return d
}

func reachedDesired(desired DesiredState, phase Phase) bool {
	switch desired {
	case DesiredRunning:
		return phase == PhaseReady || phase == PhaseCompleted
	case DesiredStopped:
		return phase == PhaseStopped
	case DesiredSuspended:
		return phase == PhaseSuspended
	case DesiredDeleted:
		return false
	}

	return false
}

// finishOperation marks the current operation succeeded or failed, once.
func finishOperation(d Decision, s Sandbox, op *Operation, at time.Time, failure *OperationError) Decision {
	if op == nil || op.State.Done() || op.Generation != s.Generation {
		return d
	}

	o := *op
	o.UpdatedAt = at
	e := Event{SandboxID: s.ID, At: at, OperationID: o.ID, Action: o.Action, Generation: o.Generation}

	if failure != nil {
		o.State, o.Error = OpFailed, failure
		e.Type, e.Code, e.Reason = EventOperationFailed, failure.Code, failure.Detail
	} else {
		o.State = OpSucceeded
		e.Type = EventOperationSucceeded
	}

	d.Operations = append(d.Operations, o)
	d.Events = append(d.Events, e)

	return d
}

// DecideRemoval releases the reservation, and only on a confirmed absence of
// the sandbox's own allocation while Deleted is desired.
func DecideRemoval(s Sandbox, obs Observation, op *Operation) (Decision, error) {
	if s.Desired != DesiredDeleted || obs.Outcome != OutcomeAbsent {
		return Decision{}, fmt.Errorf("%w: desired %s, outcome %s", ErrRemovalUnconfirmed, s.Desired, obs.Outcome)
	}

	if obs.Generation < s.Generation {
		return Decision{}, fmt.Errorf("%w: %d < %d", ErrStaleGeneration, obs.Generation, s.Generation)
	}

	if s.Status.Phase == PhaseDeleted {
		return Decision{}, nil
	}

	at := UTC(obs.ObservedAt)
	d := Decision{Events: []Event{
		{
			Type: EventPhaseChanged, SandboxID: s.ID, At: at, ObservedAt: at, Confirmed: true, Phase: PhaseDeleted,
			PreviousPhase: s.Status.Phase, ObservedGeneration: s.Generation,
		},
		{Type: EventDeleted, SandboxID: s.ID, At: at},
	}}

	if op != nil && !op.State.Done() && op.Generation == s.Generation {
		o := *op
		o.State, o.UpdatedAt = OpSucceeded, at
		d.Operations = append(d.Operations, o)
		d.Events = append(d.Events, Event{Type: EventOperationSucceeded, SandboxID: s.ID, At: at, OperationID: o.ID, Action: o.Action, Generation: o.Generation})
	}

	return d, nil
}
