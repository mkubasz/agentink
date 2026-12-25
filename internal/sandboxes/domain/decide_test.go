package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

func TestDecideCreate_FirstGenerationHoldsTheReservation(t *testing.T) {
	t.Parallel()

	s, op := created(t)

	if s.Generation != 1 || s.Desired != domain.DesiredRunning || s.Status.Phase != domain.PhasePending {
		t.Fatalf("sandbox = gen %d desired %s phase %s", s.Generation, s.Desired, s.Status.Phase)
	}

	if !s.Reservation.Held || s.Reservation.TargetID != testTarget {
		t.Fatalf("reservation = %+v", s.Reservation)
	}

	if s.Binding.AllocationKey != domain.AllocationKeyFor(testSandboxID) || s.Binding.OwnershipProof == "" {
		t.Fatalf("binding = %+v", s.Binding)
	}

	if !s.ExpiresAt.Equal(t0.Add(2 * time.Hour)) {
		t.Fatalf("expiresAt = %v", s.ExpiresAt)
	}

	assertFirstOperation(t, s, op)
}

func assertFirstOperation(t *testing.T, s domain.Sandbox, op domain.Operation) {
	t.Helper()

	if op.Action != domain.ActionCreate || op.State != domain.OpQueued || op.Generation != 1 {
		t.Fatalf("operation = %+v", op)
	}

	if s.Status.LastOperationID != op.ID || s.Sequence != 1 {
		t.Fatalf("status = %+v, sequence %d", s.Status, s.Sequence)
	}
}

func TestDecideCreate_RejectsAnIncompleteCommand(t *testing.T) {
	t.Parallel()

	for name, cmd := range map[string]domain.CreateCommand{
		"no id":    {OperationID: opCreate, Owner: testOwner, Plan: testPlan(), Now: t0},
		"no plan":  {SandboxID: testSandboxID, OperationID: opCreate, Owner: testOwner, Now: t0},
		"no owner": {SandboxID: testSandboxID, OperationID: opCreate, Plan: testPlan(), Now: t0},
	} {
		if _, err := domain.DecideCreate(cmd); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

func TestLifecycle_CreateToReadyBumpsTheEpochOnce(t *testing.T) {
	t.Parallel()

	s, op := ready(t)

	if s.Status.Phase != domain.PhaseReady || s.Status.RuntimeEpoch != 1 || s.Status.ObservedGeneration != 1 {
		t.Fatalf("status = %+v", s.Status)
	}

	if op.State != domain.OpSucceeded {
		t.Fatalf("operation state = %s", op.State)
	}

	if s.Binding.ExternalID != extID {
		t.Fatalf("binding = %+v", s.Binding)
	}

	if !s.Status.Condition(domain.CondRuntimeReady) {
		t.Fatal("RuntimeReady not set")
	}
}

func TestDecideAction_StopWithoutPowerExtensionIsUnsupported(t *testing.T) {
	t.Parallel()

	s, op := ready(t) // the plan has no power.stopStart

	_, err := domain.DecideAction(s, domain.ActionCommand{Action: domain.ActionStop, OperationID: opNext, Previous: &op, Now: t0})
	if !errors.Is(err, domain.ErrUnsupportedCapability) {
		t.Fatalf("err = %v, want ErrUnsupportedCapability", err)
	}

	if domain.CodeOf(err) != "UnsupportedCapability" || domain.StatusOf(err) != 422 {
		t.Fatalf("code %q status %d", domain.CodeOf(err), domain.StatusOf(err))
	}
}

func TestDecideAction_TableOfTransitions(t *testing.T) {
	t.Parallel()

	caps := []domain.Capability{domain.CapPowerStopStart, domain.CapMemorySuspendResume}

	cases := []struct {
		name    string
		prepare func(t *testing.T) (domain.Sandbox, domain.Operation)
		action  domain.Action
		want    error
		noop    bool
		desired domain.DesiredState
	}{
		{"stop a ready sandbox", readyWith(caps), domain.ActionStop, nil, false, domain.DesiredStopped},
		{"suspend a ready sandbox", readyWith(caps), domain.ActionSuspend, nil, false, domain.DesiredSuspended},
		{"start a ready sandbox is a safe retry", readyWith(caps), domain.ActionStart, nil, true, domain.DesiredRunning},
		{"resume a ready sandbox is a safe retry", readyWith(caps), domain.ActionResume, nil, true, domain.DesiredRunning},
		{"stop while provisioning conflicts", provisioningWith(caps), domain.ActionStop, domain.ErrInvalidTransition, false, ""},
		{"start a stopped sandbox", stoppedWith(caps), domain.ActionStart, nil, false, domain.DesiredRunning},
		{"stop a stopped sandbox is a safe retry", stoppedWith(caps), domain.ActionStop, nil, true, domain.DesiredStopped},
		{"resume a stopped sandbox conflicts", stoppedWith(caps), domain.ActionResume, domain.ErrInvalidTransition, false, ""},
		{"stop a deleted sandbox conflicts", deletedWith(caps), domain.ActionStop, domain.ErrInvalidTransition, false, ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			s, op := tc.prepare(t)

			d, err := domain.DecideAction(s, domain.ActionCommand{Action: tc.action, OperationID: opNext, Previous: &op, Now: t0})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}

			if err != nil {
				return
			}

			if tc.noop != (len(d.Events) == 0) {
				t.Fatalf("noop = %v, events %v", len(d.Events) == 0, d.Events)
			}

			next, _ := domain.Evolve(s, d.Events)
			if next.Desired != tc.desired {
				t.Fatalf("desired = %s, want %s", next.Desired, tc.desired)
			}

			if !tc.noop && next.Generation != s.Generation+1 {
				t.Fatalf("generation %d -> %d", s.Generation, next.Generation)
			}
		})
	}
}

func readyWith(caps []domain.Capability) func(t *testing.T) (domain.Sandbox, domain.Operation) {
	return func(t *testing.T) (domain.Sandbox, domain.Operation) {
		t.Helper()

		return ready(t, caps...)
	}
}

func provisioningWith(caps []domain.Capability) func(t *testing.T) (domain.Sandbox, domain.Operation) {
	return func(t *testing.T) (domain.Sandbox, domain.Operation) {
		t.Helper()

		s, op := created(t, caps...)

		return step(t, s, op, domain.StepCreate)
	}
}

func stoppedWith(caps []domain.Capability) func(t *testing.T) (domain.Sandbox, domain.Operation) {
	return func(t *testing.T) (domain.Sandbox, domain.Operation) {
		t.Helper()

		s, op := ready(t, caps...)

		d, err := domain.DecideAction(s, domain.ActionCommand{Action: domain.ActionStop, OperationID: opThird, Previous: &op, Now: t0})
		if err != nil {
			t.Fatal(err)
		}

		s, _ = domain.Evolve(s, d.Events)
		op = d.Operations[len(d.Operations)-1]
		s, op = step(t, s, op, domain.StepStop)

		return observe(t, s, op, domain.Observation{Outcome: domain.OutcomePresent, Phase: domain.PhaseStopped, ExternalID: extID})
	}
}

func deletedWith(caps []domain.Capability) func(t *testing.T) (domain.Sandbox, domain.Operation) {
	return func(t *testing.T) (domain.Sandbox, domain.Operation) {
		t.Helper()

		s, op := ready(t, caps...)

		d, err := domain.DecideDelete(s, domain.DeleteCommand{OperationID: opThird, Previous: &op, Now: t0})
		if err != nil {
			t.Fatal(err)
		}

		s, _ = domain.Evolve(s, d.Events)

		return s, d.Operations[len(d.Operations)-1]
	}
}

func TestDecideDelete_WinsAndSupersedesTheRunningOperation(t *testing.T) {
	t.Parallel()

	s, op := created(t)
	s, op = step(t, s, op, domain.StepCreate) // create operation is Running

	d, err := domain.DecideDelete(s, domain.DeleteCommand{OperationID: opNext, Previous: &op, Now: t0})
	if err != nil {
		t.Fatal(err)
	}

	if !hasEvent(d.Events, domain.EventOperationSuperseded) || !hasEvent(d.Events, domain.EventDesiredChanged) {
		t.Fatalf("events = %v", d.Events)
	}

	next, _ := domain.Evolve(s, d.Events)
	if next.Desired != domain.DesiredDeleted || next.Generation != 2 {
		t.Fatalf("desired %s gen %d", next.Desired, next.Generation)
	}

	if superseded := lastOp(d, op); superseded.State != domain.OpSuperseded {
		t.Fatalf("previous operation = %s", superseded.State)
	}

	again, err := domain.DecideDelete(next, domain.DeleteCommand{OperationID: opThird, Now: t0})
	if err != nil || len(again.Events) != 0 {
		t.Fatalf("second delete: events %v err %v, want a safe retry", again.Events, err)
	}
}

func TestDecideRenew_ExtendsWithinTheLimit(t *testing.T) {
	t.Parallel()

	s, op := ready(t)

	d, err := domain.DecideAction(s, domain.ActionCommand{Action: domain.ActionRenew, OperationID: opNext, Previous: &op, TTL: 3 * time.Hour, Now: t0.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}

	next, _ := domain.Evolve(s, d.Events)
	if !next.ExpiresAt.Equal(t0.Add(4 * time.Hour)) {
		t.Fatalf("expiresAt = %v", next.ExpiresAt)
	}

	_, err = domain.DecideAction(s, domain.ActionCommand{Action: domain.ActionRenew, OperationID: opNext, TTL: 48 * time.Hour, Now: t0})
	if !errors.Is(err, domain.ErrPolicyDenied) {
		t.Fatalf("renew past the class limit: err = %v", err)
	}

	_, err = domain.DecideAction(s, domain.ActionCommand{Action: domain.ActionRenew, OperationID: opNext, TTL: time.Hour, Now: t0.Add(3 * time.Hour)})
	if !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("renew after expiry: err = %v", err)
	}
}

func TestDecideExpire_MovesTheTargetToDeleted(t *testing.T) {
	t.Parallel()

	s, op := ready(t)

	d, err := domain.DecideExpire(s, domain.ExpireCommand{OperationID: opNext, Previous: &op, Now: t0.Add(time.Hour)})
	if err != nil || len(d.Events) != 0 {
		t.Fatalf("before expiry: %v %v", d.Events, err)
	}

	d, err = domain.DecideExpire(s, domain.ExpireCommand{OperationID: opNext, Previous: &op, Now: t0.Add(2 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}

	if !hasEvent(d.Events, domain.EventExpired) {
		t.Fatalf("events = %v", d.Events)
	}

	next, _ := domain.Evolve(s, d.Events)
	if next.Desired != domain.DesiredDeleted || !next.Reservation.Held {
		t.Fatalf("desired %s reservation %+v", next.Desired, next.Reservation)
	}
}

func TestDecideObservation_RejectsStaleGenerationAndEpoch(t *testing.T) {
	t.Parallel()

	s, op := ready(t)

	obs := domain.Observation{Outcome: domain.OutcomePresent, Phase: domain.PhaseReady, ExternalID: extID, ObservedAt: t0}

	obs.Generation, obs.RuntimeEpoch = s.Generation-1, s.Status.RuntimeEpoch
	if _, err := domain.DecideObservation(s, obs, &op); !errors.Is(err, domain.ErrStaleGeneration) {
		t.Fatalf("old generation: err = %v", err)
	}

	obs.Generation, obs.RuntimeEpoch = s.Generation, s.Status.RuntimeEpoch-1
	if _, err := domain.DecideObservation(s, obs, &op); !errors.Is(err, domain.ErrStaleEpoch) {
		t.Fatalf("old epoch: err = %v", err)
	}
}

func TestDecideObservation_LostAnswerIsUnknownNeverAbsent(t *testing.T) {
	t.Parallel()

	s, op := ready(t)
	confirmed := s.Status.LastConfirmedAt

	s, _ = observe(t, s, op, domain.Observation{Outcome: domain.OutcomeUnknown, Reason: "target did not answer"})

	if s.Status.Phase != domain.PhaseUnknown || !s.Reservation.Held {
		t.Fatalf("phase %s reservation %+v", s.Status.Phase, s.Reservation)
	}

	if !s.Status.LastConfirmedAt.Equal(confirmed) {
		t.Fatalf("last confirmed moved: %v -> %v", confirmed, s.Status.LastConfirmedAt)
	}
}

func TestDecideObservation_ForeignInstanceNeedsReview(t *testing.T) {
	t.Parallel()

	s, op := created(t)
	s, op = step(t, s, op, domain.StepCreate)
	s, op = observe(t, s, op, domain.Observation{Outcome: domain.OutcomeForeign, Reason: "same name, other proof"})

	if !s.Status.Condition(domain.CondNeedsReview) || op.State != domain.OpReconciling {
		t.Fatalf("conditions %+v op %s", s.Status.Conditions, op.State)
	}

	if got := domain.NextStep(s, domain.Observation{Outcome: domain.OutcomeForeign}); got != domain.StepReview {
		t.Fatalf("next step = %s, want review", got)
	}

	again, err := domain.DecideObservation(s, domain.Observation{
		Outcome: domain.OutcomeForeign, Generation: s.Generation, RuntimeEpoch: s.Status.RuntimeEpoch, ObservedAt: t0,
	}, &op)
	if err != nil {
		t.Fatal(err)
	}

	if hasEvent(again.Events, domain.EventReviewNeeded) || len(again.Operations) != 0 {
		t.Fatalf("the operator is signalled once, got again: %+v", again)
	}
}

func TestAllocationLabels_CarryTheSandboxAndTheProof(t *testing.T) {
	t.Parallel()

	s, _ := created(t)
	s.Labels = map[string]string{"team": "scout", domain.LabelSandbox: "spoofed"}

	got := domain.AllocationLabels(s)

	if got[domain.LabelSandbox] != s.ID || got[domain.LabelProof] != s.Binding.OwnershipProof || got["team"] != "scout" {
		t.Fatalf("labels = %v", got)
	}

	if s.Labels[domain.LabelSandbox] != "spoofed" {
		t.Fatal("AllocationLabels changed the sandbox's own labels")
	}
}

func TestDeleteFlow_ReservationHeldUntilAbsenceConfirmed(t *testing.T) {
	t.Parallel()

	s, op := deletedWith(nil)(t)
	s, op = step(t, s, op, domain.StepDelete)

	present := domain.Observation{Outcome: domain.OutcomePresent, Phase: domain.PhaseReady, ExternalID: extID}
	s, op = observe(t, s, op, present)

	if s.Status.Phase != domain.PhaseDeleting || !s.Reservation.Held {
		t.Fatalf("still visible: phase %s reservation %+v", s.Status.Phase, s.Reservation)
	}

	if got := domain.NextStep(s, present); got != domain.StepDelete {
		t.Fatalf("next step while visible = %s", got)
	}

	if _, err := domain.DecideRemoval(s, present, &op); !errors.Is(err, domain.ErrRemovalUnconfirmed) {
		t.Fatalf("removal on a present resource: err = %v", err)
	}

	absent := domain.Observation{Outcome: domain.OutcomeAbsent, Generation: s.Generation, RuntimeEpoch: s.Status.RuntimeEpoch, ObservedAt: t0}
	if got := domain.NextStep(s, absent); got != domain.StepConfirmRemoval {
		t.Fatalf("next step on absence = %s", got)
	}

	d, err := domain.DecideRemoval(s, absent, &op)
	if err != nil {
		t.Fatal(err)
	}

	s, _ = domain.Evolve(s, d.Events)
	if s.Status.Phase != domain.PhaseDeleted || s.Reservation.Held || !hasEvent(d.Events, domain.EventDeleted) {
		t.Fatalf("after removal: phase %s reservation %+v", s.Status.Phase, s.Reservation)
	}
}

func TestNextStep_Table(t *testing.T) {
	t.Parallel()

	s, _ := created(t)
	absent := domain.Observation{Outcome: domain.OutcomeAbsent}
	unknown := domain.Observation{Outcome: domain.OutcomeUnknown}
	readyObs := domain.Observation{Outcome: domain.OutcomePresent, Phase: domain.PhaseReady, ExternalID: extID}

	if got := domain.NextStep(s, absent); got != domain.StepCreate {
		t.Errorf("pending + absent = %s, want create", got)
	}

	if got := domain.NextStep(s, unknown); got != domain.StepNone {
		t.Errorf("unknown = %s, want none", got)
	}

	if got := domain.NextStep(s, readyObs); got != domain.StepNone {
		t.Errorf("ready + desired running = %s, want none (adopt)", got)
	}

	stopped := s
	stopped.Desired = domain.DesiredStopped

	if got := domain.NextStep(stopped, readyObs); got != domain.StepStop {
		t.Errorf("desired stopped + ready = %s, want stop", got)
	}

	lost := s
	lost.Binding.ExternalID = extID

	if got := domain.NextStep(lost, absent); got != domain.StepNone {
		t.Errorf("a created sandbox that vanished = %s, want none (failed, not recreated)", got)
	}
}

func TestEvolve_ReplayRebuildsTheRecord(t *testing.T) {
	t.Parallel()

	var all []domain.Event

	s, op := created(t)
	all = append(all, eventsOf(s)...)

	d, err := domain.DecideStep(s, domain.StepCreate, &op, t0)
	if err != nil {
		t.Fatal(err)
	}

	s, stamped := domain.Evolve(s, d.Events)
	all = append(all, stamped...)

	replayed, _ := domain.Evolve(domain.Sandbox{}, all)
	if replayed.Status.Phase != s.Status.Phase || replayed.Generation != s.Generation ||
		replayed.Status.RuntimeEpoch != s.Status.RuntimeEpoch || replayed.Sequence != s.Sequence {
		t.Fatalf("replay = %+v\nlive = %+v", replayed.Status, s.Status)
	}

	for i, e := range all {
		if e.Sequence != uint64(i+1) {
			t.Fatalf("event %d has sequence %d", i, e.Sequence)
		}
	}
}

// eventsOf re-decides the create of the fixture so the replay test has its events.
func eventsOf(s domain.Sandbox) []domain.Event {
	d, _ := domain.DecideCreate(domain.CreateCommand{SandboxID: s.ID, OperationID: opCreate, Owner: s.Owner, Plan: s.Plan, Now: t0})
	_, stamped := domain.Evolve(domain.Sandbox{}, d.Events)

	return stamped
}

func TestAllowedActions_FollowTheCapabilities(t *testing.T) {
	t.Parallel()

	plain, _ := ready(t)
	if got := domain.AllowedActions(plain); !equalActions(got, domain.ActionRenew, domain.ActionDelete) {
		t.Errorf("without extensions: %v", got)
	}

	full, _ := ready(t, domain.CapPowerStopStart, domain.CapMemorySuspendResume)
	if got := domain.AllowedActions(full); !equalActions(got, domain.ActionStop, domain.ActionSuspend, domain.ActionRenew, domain.ActionDelete) {
		t.Errorf("with extensions: %v", got)
	}
}

func equalActions(got []domain.Action, want ...domain.Action) bool {
	if len(got) != len(want) {
		return false
	}

	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}

	return true
}
