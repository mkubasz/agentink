package domain

import (
	"strconv"
	"time"
)

// EventType names a sandbox event. The public ones are the events/v1 types.
type EventType string

// Event types.
const (
	EventRequested           EventType = "sandbox.requested"
	EventDesiredChanged      EventType = "sandbox.desired.changed"
	EventPhaseChanged        EventType = "sandbox.phase.changed"
	EventReady               EventType = "sandbox.ready"
	EventExpired             EventType = "sandbox.expired"
	EventDeleted             EventType = "sandbox.deleted"
	EventReviewNeeded        EventType = "sandbox.review.needed"
	EventOperationSucceeded  EventType = "operation.succeeded"
	EventOperationFailed     EventType = "operation.failed"
	EventOperationSuperseded EventType = "operation.superseded"
	// EventObserved records an observation that changed no phase (binding,
	// times, conditions). It is internal and never published.
	EventObserved EventType = "sandbox.observed"
)

// Event is one change of a sandbox. Decide* functions return events without a
// sequence; Evolve stamps the sequence and applies them. Only the fields the
// type uses are set. No field ever holds a secret value.
type Event struct {
	Type          EventType
	SandboxID     string
	Sequence      uint64
	At            time.Time
	CorrelationID string

	OperationID string
	Action      Action
	Owner       string
	Labels      map[string]string
	Plan        *ResolvedPlan
	Desired     DesiredState
	Generation  uint64
	// ObservedGeneration is set when an observation shows the desired state
	// of that generation reached.
	ObservedGeneration uint64
	ExpiresAt          time.Time
	Phase              Phase
	PreviousPhase      Phase
	RuntimeEpoch       uint64
	Conditions         []Condition
	Binding            *Binding
	ObservedAt         time.Time
	// Confirmed is set when the engine answered (present or absent); an
	// unknown observation moves ObservedAt but not LastConfirmedAt.
	Confirmed bool
	Reason    string
	Code      string
	ExitCode  *int
}

// ID is the event id consumers deduplicate by: "<sandbox id>.<sequence>".
func (e Event) ID() string { return e.SandboxID + "." + strconv.FormatUint(e.Sequence, 10) }

// EventEnvelope is the public events/v1 envelope.
type EventEnvelope struct {
	EventID       string       `json:"eventId"`
	Type          EventType    `json:"type"`
	SchemaVersion int          `json:"schemaVersion"`
	SandboxID     string       `json:"sandboxId"`
	Sequence      uint64       `json:"sequence"`
	OccurredAt    time.Time    `json:"occurredAt"`
	CorrelationID string       `json:"correlationId,omitempty"`
	Payload       EventPayload `json:"payload"`
}

// EventPayload is the public part of an event: names and states, no secret.
type EventPayload struct {
	Owner         string       `json:"owner,omitempty"`
	TemplateRef   string       `json:"templateRef,omitempty"`
	TargetID      string       `json:"targetId,omitempty"`
	OperationID   string       `json:"operationId,omitempty"`
	Action        Action       `json:"action,omitempty"`
	DesiredState  DesiredState `json:"desiredState,omitempty"`
	Generation    uint64       `json:"generation,omitempty"`
	Phase         Phase        `json:"phase,omitempty"`
	PreviousPhase Phase        `json:"previousPhase,omitempty"`
	RuntimeEpoch  uint64       `json:"runtimeEpoch,omitempty"`
	Reason        string       `json:"reason,omitempty"`
	Code          string       `json:"code,omitempty"`
	ExpiresAt     *time.Time   `json:"expiresAt,omitempty"`
}

// Envelope returns the public form of e, and false for an internal event.
func Envelope(e Event) (EventEnvelope, bool) {
	if e.Type == EventObserved {
		return EventEnvelope{}, false
	}

	p := EventPayload{
		OperationID: e.OperationID, Action: e.Action, DesiredState: e.Desired, Generation: e.Generation,
		Phase: e.Phase, PreviousPhase: e.PreviousPhase, RuntimeEpoch: e.RuntimeEpoch, Reason: e.Reason, Code: e.Code,
	}

	if e.Type == EventRequested {
		p.Owner = e.Owner
		if e.Plan != nil {
			p.TemplateRef, p.TargetID = e.Plan.TemplateRef, e.Plan.TargetID
		}
	}

	if !e.ExpiresAt.IsZero() {
		t := UTC(e.ExpiresAt)
		p.ExpiresAt = &t
	}

	return EventEnvelope{
		EventID: e.ID(), Type: e.Type, SchemaVersion: 1, SandboxID: e.SandboxID, Sequence: e.Sequence,
		OccurredAt: UTC(e.At), CorrelationID: e.CorrelationID, Payload: p,
	}, true
}

// Decision is what a Decide* function returns: events for the sandbox and the
// operations it created or changed. An empty decision is a safe retry.
type Decision struct {
	Events     []Event
	Operations []Operation
}

// NoOp is true when nothing changes.
func (d Decision) NoOp() bool { return len(d.Events) == 0 && len(d.Operations) == 0 }

// Operation returns the operation with id, if the decision holds it.
func (d Decision) Operation(id string) (Operation, bool) {
	for _, op := range d.Operations {
		if op.ID == id {
			return op, true
		}
	}

	return Operation{}, false
}
