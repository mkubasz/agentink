package domain_test

import (
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

const (
	testSandboxID = "sb-01jfz3k8m2q4r6t8v0w2x4y6z8"
	testOwner     = "scout.expedition/01JFZ3K8M2"
	testTarget    = "fake-local"
	engineFake    = "fake"
	opCreate      = "op-01jfz3k8m2q4r6t8v0w2x4y6a1"
	opNext        = "op-01jfz3k8m2q4r6t8v0w2x4y6a2"
	opThird       = "op-01jfz3k8m2q4r6t8v0w2x4y6a3"
	extID         = "fake-1"
)

var t0 = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

func testPlan(caps ...domain.Capability) domain.ResolvedPlan {
	p := domain.ResolvedPlan{
		ClassRef:     "research-lab@1",
		TemplateRef:  "analytics/scout-lab@1",
		TargetID:     testTarget,
		Engine:       engineFake,
		VariantID:    "fake-inline",
		Mode:         domain.ModeInlineWorkload,
		Capabilities: caps,
		PolicyDigest: domain.Digest("policy"),
		TTL:          2 * time.Hour,
		MaxTTL:       24 * time.Hour,
	}
	p.Fingerprint = p.ComputeFingerprint()

	return p
}

// created returns a sandbox right after an accepted create, and its operation.
func created(t *testing.T, caps ...domain.Capability) (domain.Sandbox, domain.Operation) {
	t.Helper()

	d, err := domain.DecideCreate(domain.CreateCommand{
		SandboxID: testSandboxID, OperationID: opCreate, Owner: testOwner, Plan: testPlan(caps...), Now: t0,
	})
	if err != nil {
		t.Fatal(err)
	}

	s, _ := domain.Evolve(domain.Sandbox{}, d.Events)

	return s, d.Operations[0]
}

// ready drives a created sandbox to Ready the way the controller will.
func ready(t *testing.T, caps ...domain.Capability) (domain.Sandbox, domain.Operation) {
	t.Helper()

	s, op := created(t, caps...)
	s, op = step(t, s, op, domain.StepCreate)

	return observe(t, s, op, domain.Observation{Outcome: domain.OutcomePresent, Phase: domain.PhaseReady, ExternalID: extID})
}

func step(t *testing.T, s domain.Sandbox, op domain.Operation, st domain.Step) (domain.Sandbox, domain.Operation) {
	t.Helper()

	d, err := domain.DecideStep(s, st, &op, t0)
	if err != nil {
		t.Fatalf("DecideStep(%s): %v", st, err)
	}

	s, _ = domain.Evolve(s, d.Events)

	return s, lastOp(d, op)
}

func observe(t *testing.T, s domain.Sandbox, op domain.Operation, obs domain.Observation) (domain.Sandbox, domain.Operation) {
	t.Helper()

	obs.Generation, obs.RuntimeEpoch, obs.ObservedAt = s.Generation, s.Status.RuntimeEpoch, t0

	d, err := domain.DecideObservation(s, obs, &op)
	if err != nil {
		t.Fatalf("DecideObservation: %v", err)
	}

	s, _ = domain.Evolve(s, d.Events)

	return s, lastOp(d, op)
}

func lastOp(d domain.Decision, op domain.Operation) domain.Operation {
	for _, o := range d.Operations {
		if o.ID == op.ID {
			op = o
		}
	}

	return op
}

func hasEvent(events []domain.Event, typ domain.EventType) bool {
	for _, e := range events {
		if e.Type == typ {
			return true
		}
	}

	return false
}
