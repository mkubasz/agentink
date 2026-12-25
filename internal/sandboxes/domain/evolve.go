package domain

import (
	"maps"
	"slices"
)

// Evolve applies events in order, stamping each with the next sequence of
// the sandbox, and returns the new record and the stamped events. A replay of
// stored (already stamped) events rebuilds the record.
func Evolve(s Sandbox, events []Event) (Sandbox, []Event) {
	out := make([]Event, 0, len(events))

	for _, e := range events {
		if e.Sequence == 0 || e.Sequence <= s.Sequence {
			e.Sequence = s.Sequence + 1
		}

		s = Apply(s, e)
		out = append(out, e)
	}

	return s, out
}

// Apply folds one event into the record. It never fails: Decide* already
// checked the event.
func Apply(s Sandbox, e Event) Sandbox {
	s.Sequence = e.Sequence

	switch e.Type {
	case EventRequested:
		s = applyRequested(e)
	case EventDesiredChanged:
		s.Desired, s.Generation = e.Desired, e.Generation
		s.Status.LastOperationID = e.OperationID

		if !e.ExpiresAt.IsZero() {
			s.ExpiresAt = e.ExpiresAt
		}
	case EventPhaseChanged, EventReady, EventObserved, EventReviewNeeded:
		s = applyObserved(s, e)
	case EventDeleted:
		s.Status.Phase = PhaseDeleted
		s.Reservation.Held = false
		s.Status.Conditions = setCondition(s.Status.Conditions, Condition{Type: CondCleanupPending, Status: CondFalse})
	case EventExpired, EventOperationSucceeded, EventOperationFailed, EventOperationSuperseded:
		// recorded for consumers; the record itself is changed by the events beside them
	}

	return s
}

func applyRequested(e Event) Sandbox {
	s := Sandbox{
		ID: e.SandboxID, Owner: e.Owner, Labels: maps.Clone(e.Labels), Desired: e.Desired,
		Generation: e.Generation, CreatedAt: e.At, ExpiresAt: e.ExpiresAt, Sequence: e.Sequence,
		Status: Status{Phase: PhasePending, LastOperationID: e.OperationID},
	}

	if e.Plan != nil {
		s.Plan = *e.Plan
		s.Reservation = Reservation{TargetID: e.Plan.TargetID, Held: true}
	}

	if e.Binding != nil {
		s.Binding = *e.Binding
	}

	return s
}

func applyObserved(s Sandbox, e Event) Sandbox {
	if e.Phase != "" {
		s.Status.Phase = e.Phase
	}

	if e.RuntimeEpoch > s.Status.RuntimeEpoch {
		s.Status.RuntimeEpoch = e.RuntimeEpoch
	}

	if e.ObservedGeneration > s.Status.ObservedGeneration {
		s.Status.ObservedGeneration = e.ObservedGeneration
	}

	if !e.ObservedAt.IsZero() {
		s.Status.ObservedAt = e.ObservedAt
		if e.Confirmed {
			s.Status.LastConfirmedAt = e.ObservedAt
		}
	}

	if e.Binding != nil && e.Binding.ExternalID != "" {
		s.Binding.ExternalID = e.Binding.ExternalID
	}

	for _, c := range e.Conditions {
		s.Status.Conditions = setCondition(s.Status.Conditions, c)
	}

	if e.Reason != "" || e.Type == EventReady {
		s.Status.Reason = e.Reason
	}

	if e.ExitCode != nil {
		code := *e.ExitCode
		s.Status.ExitCode = &code
	}

	return s
}

// setCondition replaces or adds c; an unchanged condition keeps its
// transition time.
func setCondition(cs []Condition, c Condition) []Condition {
	cs = slices.Clone(cs)

	i := slices.IndexFunc(cs, func(x Condition) bool { return x.Type == c.Type })
	if i >= 0 && cs[i].Status == c.Status && cs[i].Reason == c.Reason {
		return cs
	}

	if i >= 0 {
		cs[i] = c
	} else {
		cs = append(cs, c)
	}

	return cs
}
