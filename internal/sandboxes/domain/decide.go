package domain

import (
	"fmt"
	"maps"
	"time"
)

// CreateCommand asks for a new sandbox from a resolved plan.
type CreateCommand struct {
	SandboxID     string
	OperationID   string
	CorrelationID string
	Owner         string
	Labels        map[string]string
	Plan          ResolvedPlan
	Now           time.Time
}

// DecideCreate returns the first events of a sandbox: generation 1, desired
// Running, the reservation held, the stable allocation key and ownership
// proof, and a queued create operation.
func DecideCreate(cmd CreateCommand) (Decision, error) {
	switch {
	case cmd.SandboxID == "" || cmd.OperationID == "":
		return Decision{}, fmt.Errorf("%w: sandbox and operation ids are required", ErrInvalid)
	case cmd.Owner == "":
		return Decision{}, fmt.Errorf("%w: owner is required", ErrInvalid)
	case cmd.Plan.IsZero() || cmd.Plan.TTL <= 0:
		return Decision{}, fmt.Errorf("%w: a resolved plan is required", ErrInvalid)
	}

	now := UTC(cmd.Now)
	plan := cmd.Plan
	binding := Binding{
		AllocationKey:  AllocationKeyFor(cmd.SandboxID),
		OwnershipProof: OwnershipProofFor(cmd.SandboxID, plan.Fingerprint),
	}

	e := Event{
		Type: EventRequested, SandboxID: cmd.SandboxID, At: now, CorrelationID: cmd.CorrelationID,
		OperationID: cmd.OperationID, Action: ActionCreate, Owner: cmd.Owner, Labels: maps.Clone(cmd.Labels),
		Plan: &plan, Desired: DesiredRunning, Generation: 1, ExpiresAt: now.Add(plan.TTL), Binding: &binding,
	}
	op := newOperation(cmd.OperationID, cmd.SandboxID, ActionCreate, 1, cmd.CorrelationID, now)

	return Decision{Events: []Event{e}, Operations: []Operation{op}}, nil
}

// ActionCommand asks for start, stop, suspend, resume or renew.
type ActionCommand struct {
	Action        Action
	OperationID   string
	CorrelationID string
	Previous      *Operation    // the sandbox's last operation, if any
	TTL           time.Duration // renew only
	Now           time.Time
}

// DecideAction applies the lifecycle rules: a repeated action whose target is
// already reached is a safe retry (empty decision); a conflicting action in a
// transitional phase is ErrInvalidTransition; an action the plan's target
// cannot do is ErrUnsupportedCapability.
func DecideAction(s Sandbox, cmd ActionCommand) (Decision, error) {
	if s.ID == "" {
		return Decision{}, ErrNotFound
	}

	if s.Desired == DesiredDeleted {
		return Decision{}, fmt.Errorf("%w: the sandbox is being deleted", ErrInvalidTransition)
	}

	if cmd.Action == ActionRenew {
		return decideRenew(s, cmd)
	}

	if err := requireCapability(s, cmd.Action); err != nil {
		return Decision{}, err
	}

	target, from, err := actionRule(cmd.Action)
	if err != nil {
		return Decision{}, err
	}

	if s.Desired == target && !s.Status.Phase.Finished() {
		return Decision{}, nil // safe retry: already asked for, or already there
	}

	if s.Status.Phase != from || s.Desired != desiredOf(from) {
		return Decision{}, fmt.Errorf("%w: %s from %s (desired %s)", ErrInvalidTransition, cmd.Action, s.Status.Phase, s.Desired)
	}

	return intentChange(s, cmd.Action, target, cmd.OperationID, cmd.CorrelationID, cmd.Previous, cmd.Now, time.Time{}), nil
}

// actionRule gives the desired state an action asks for and the phase it starts from.
func actionRule(a Action) (target DesiredState, from Phase, err error) {
	switch a {
	case ActionStop:
		return DesiredStopped, PhaseReady, nil
	case ActionStart:
		return DesiredRunning, PhaseStopped, nil
	case ActionSuspend:
		return DesiredSuspended, PhaseReady, nil
	case ActionResume:
		return DesiredRunning, PhaseSuspended, nil
	case ActionCreate, ActionRenew, ActionDelete:
	}

	return "", "", fmt.Errorf("%w: %q is not an action", ErrInvalid, a)
}

func desiredOf(p Phase) DesiredState {
	if p == PhaseStopped {
		return DesiredStopped
	}

	if p == PhaseSuspended {
		return DesiredSuspended
	}

	return DesiredRunning
}

func requireCapability(s Sandbox, a Action) error {
	var need Capability

	switch a {
	case ActionStop, ActionStart:
		need = CapPowerStopStart
	case ActionSuspend, ActionResume:
		need = CapMemorySuspendResume
	case ActionCreate, ActionRenew, ActionDelete:
		return nil
	}

	if !s.Plan.HasCapability(need) {
		return fmt.Errorf("%w: %s needs %s on target %s", ErrUnsupportedCapability, a, need, s.Plan.TargetID)
	}

	return nil
}

func decideRenew(s Sandbox, cmd ActionCommand) (Decision, error) {
	now := UTC(cmd.Now)

	switch {
	case !now.Before(s.ExpiresAt):
		return Decision{}, fmt.Errorf("%w: the sandbox already expired", ErrInvalidTransition)
	case cmd.TTL <= 0:
		return Decision{}, fmt.Errorf("%w: renew needs a lifetime", ErrInvalid)
	case s.Plan.MaxTTL > 0 && cmd.TTL > s.Plan.MaxTTL:
		return Decision{}, fmt.Errorf("%w: lifetime %s above the limit %s", ErrPolicyDenied, cmd.TTL, s.Plan.MaxTTL)
	}

	return intentChange(s, ActionRenew, s.Desired, cmd.OperationID, cmd.CorrelationID, cmd.Previous, now, now.Add(cmd.TTL)), nil
}

// DeleteCommand asks for the sandbox to go away.
type DeleteCommand struct {
	OperationID   string
	CorrelationID string
	Previous      *Operation
	Now           time.Time
}

// DecideDelete makes Delete win over any earlier intent and supersede the
// operation in flight; a second delete is a safe retry.
func DecideDelete(s Sandbox, cmd DeleteCommand) (Decision, error) {
	if s.ID == "" {
		return Decision{}, ErrNotFound
	}

	if s.Desired == DesiredDeleted {
		return Decision{}, nil
	}

	return intentChange(s, ActionDelete, DesiredDeleted, cmd.OperationID, cmd.CorrelationID, cmd.Previous, cmd.Now, time.Time{}), nil
}

// ExpireCommand is the TTL timer's check of one sandbox.
type ExpireCommand struct {
	OperationID string
	Previous    *Operation
	Now         time.Time
}

// DecideExpire moves the target to Deleted once expiresAt passed; stop and
// suspend do not pause the clock.
func DecideExpire(s Sandbox, cmd ExpireCommand) (Decision, error) {
	if s.ID == "" {
		return Decision{}, ErrNotFound
	}

	now := UTC(cmd.Now)
	if s.Desired == DesiredDeleted || now.Before(s.ExpiresAt) {
		return Decision{}, nil
	}

	d := intentChange(s, ActionDelete, DesiredDeleted, cmd.OperationID, "", cmd.Previous, now, time.Time{})
	expired := Event{Type: EventExpired, SandboxID: s.ID, At: now, ExpiresAt: s.ExpiresAt, OperationID: cmd.OperationID}
	d.Events = append([]Event{expired}, d.Events...)

	return d, nil
}

// intentChange is the common shape of an accepted intent: a new generation,
// the desired state, a queued operation, and the earlier operation superseded
// when it was still in flight.
func intentChange(s Sandbox, a Action, target DesiredState, opID, correlationID string, prev *Operation, at, expiresAt time.Time) Decision {
	now := UTC(at)
	gen := s.Generation + 1

	var d Decision

	if prev != nil && !prev.State.Done() {
		old := *prev
		old.State, old.UpdatedAt = OpSuperseded, now
		d.Operations = append(d.Operations, old)
		d.Events = append(d.Events, Event{
			Type: EventOperationSuperseded, SandboxID: s.ID, At: now, CorrelationID: correlationID,
			OperationID: old.ID, Action: old.Action, Generation: old.Generation,
		})
	}

	d.Events = append(d.Events, Event{
		Type: EventDesiredChanged, SandboxID: s.ID, At: now, CorrelationID: correlationID,
		OperationID: opID, Action: a, Desired: target, Generation: gen, ExpiresAt: expiresAt,
	})
	d.Operations = append(d.Operations, newOperation(opID, s.ID, a, gen, correlationID, now))

	return d
}

func newOperation(id, sandboxID string, a Action, gen uint64, correlationID string, now time.Time) Operation {
	return Operation{
		ID: id, SandboxID: sandboxID, Action: a, Generation: gen, State: OpQueued,
		CreatedAt: now, UpdatedAt: now, CorrelationID: correlationID,
	}
}

// AllowedActions lists what a client may ask for now, in a fixed order.
func AllowedActions(s Sandbox) []Action {
	if s.Desired == DesiredDeleted || s.Status.Phase == PhaseDeleted {
		return nil
	}

	var out []Action

	for _, a := range []Action{ActionStart, ActionStop, ActionSuspend, ActionResume} {
		if requireCapability(s, a) != nil {
			continue
		}

		if target, from, _ := actionRule(a); s.Status.Phase == from && s.Desired == desiredOf(from) && s.Desired != target {
			out = append(out, a)
		}
	}

	return append(out, ActionRenew, ActionDelete)
}
