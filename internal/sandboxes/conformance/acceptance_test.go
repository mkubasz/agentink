package conformance_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/sandboxes/conformance"
	"github.com/mkubasz/agentink/internal/sandboxes/createsandbox"
	"github.com/mkubasz/agentink/internal/sandboxes/deletesandbox"
	"github.com/mkubasz/agentink/internal/sandboxes/domain"
	"github.com/mkubasz/agentink/internal/sandboxes/plansandbox"
	"github.com/mkubasz/agentink/internal/sandboxes/statestore/memory"
	"github.com/mkubasz/agentink/internal/sandboxes/stopsandbox"
)

// The tests below walk the Gate rows of INK-50 against the fake driver and
// the memory store, one test per row, named after the row.

func TestGate_TwoIdenticalCreates(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	first := h.create(scoutRequest(), "expedition-1")
	second := h.create(scoutRequest(), "expedition-1")

	h.settle(first.Sandbox.ID)

	items, _, _ := h.store.List(context.Background(), domain.ListQuery{})
	active, _ := h.store.ActiveOn(context.Background(), conformance.FakeTarget)

	if !second.Replayed || len(items) != 1 || active != 1 || h.engine.Instances() != 1 || second.Operation.ID != first.Operation.ID {
		t.Fatalf("replayed %v, sandboxes %d, reservations %d, instances %d", second.Replayed, len(items), active, h.engine.Instances())
	}
}

func TestGate_StopWithoutPowerExtensionIs422(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	s := h.settle(h.create(scoutRequest(), "").Sandbox.ID)

	_, err := stopsandbox.New(h.store, h.ids, h.clock).Handle(context.Background(), stopsandbox.Command{SandboxID: s.ID, IfMatch: s.ResourceVersion})
	if domain.StatusOf(err) != 422 || !errors.Is(err, domain.ErrUnsupportedCapability) {
		t.Fatalf("err = %v", err)
	}

	if after := h.settle(s.ID); after.Status.Phase != domain.PhaseReady || after.Desired != domain.DesiredRunning {
		t.Fatalf("after = %s / %s", after.Status.Phase, after.Desired)
	}
}

func TestGate_MissingStreamsIsRejectedAtPlanning(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	req := scoutRequest()
	req.RequiredCapabilities = []domain.Capability{domain.CapExecStreams}

	_, err := h.creator().Handle(context.Background(), createsandbox.Command{Request: req})
	if !errors.Is(err, domain.ErrNoMatchingVariant) {
		t.Fatalf("err = %v", err)
	}

	items, _, _ := h.store.List(context.Background(), domain.ListQuery{})
	if len(items) != 0 || h.engine.Creates() != 0 {
		t.Fatalf("allocated: %d records, %d creates", len(items), h.engine.Creates())
	}
}

func TestGate_NativeTemplateWithResourceOverride(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	dir := conformance.DriverDirectory{
		Targets: []domain.Target{h.target()}, Drivers: map[string]domain.Driver{"fake": h.driver}, Store: h.store,
	}
	req := scoutRequest()
	req.Resources = &domain.Resources{CPUMillicores: 1000}

	p, err := plansandbox.New(conformance.ScoutCatalog(), dir, h.clock).Handle(context.Background(), plansandbox.Command{Request: req})
	if err != nil {
		t.Fatal(err)
	}

	if p.VariantID != "fake-inline" || len(p.Rejected) == 0 || p.Rejected[0].Code != domain.RejectNativeTemplateOverride {
		t.Fatalf("variant %s, rejected %+v", p.VariantID, p.Rejected)
	}
}

func TestGate_CreateWhenTheGatewayDoesNotAnswer(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	h.engine.DropNextCreateAnswer()

	s := h.settle(h.create(scoutRequest(), "").Sandbox.ID)

	if s.Status.Phase != domain.PhaseReady || h.engine.Creates() != 1 || !h.engine.Has(s.Binding.AllocationKey, s.Binding.ExternalID) {
		t.Fatalf("phase %s, creates %d, external %q", s.Status.Phase, h.engine.Creates(), s.Binding.ExternalID)
	}
}

func TestGate_DeleteAcceptedButStillVisible(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	h.engine.LingerAfterDelete(2)
	s := h.settle(h.create(scoutRequest(), "").Sandbox.ID)

	if _, err := deletesandbox.New(h.store, h.ids, h.clock).Handle(context.Background(), deletesandbox.Command{SandboxID: s.ID, IfMatch: s.ResourceVersion}); err != nil {
		t.Fatal(err)
	}

	h.pass(s.ID) // EnsureDeleted: InProgress
	h.pass(s.ID) // still visible

	mid := h.get(s.ID)
	active, _ := h.store.ActiveOn(context.Background(), conformance.FakeTarget)

	if mid.Status.Phase != domain.PhaseDeleting || !mid.Reservation.Held || active != 1 {
		t.Fatalf("while visible: phase %s held %v active %d", mid.Status.Phase, mid.Reservation.Held, active)
	}

	end := h.settle(s.ID)
	active, _ = h.store.ActiveOn(context.Background(), conformance.FakeTarget)

	if end.Status.Phase != domain.PhaseDeleted || end.Reservation.Held || active != 0 || h.engine.Instances() != 0 {
		t.Fatalf("after: phase %s held %v active %d instances %d", end.Status.Phase, end.Reservation.Held, active, h.engine.Instances())
	}
}

func TestGate_AnotherInstanceHoldsTheName(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	res := h.create(scoutRequest(), "")
	key := res.Sandbox.Binding.AllocationKey
	h.engine.PlantForeign(key)

	s := h.settle(res.Sandbox.ID)
	if !s.Status.Condition(domain.CondNeedsReview) {
		t.Fatalf("no NeedsReview: %+v", s.Status.Conditions)
	}

	if _, err := deletesandbox.New(h.store, h.ids, h.clock).Handle(context.Background(), deletesandbox.Command{SandboxID: s.ID, IfMatch: s.ResourceVersion}); err != nil {
		t.Fatal(err)
	}

	h.settle(s.ID)

	if h.engine.Instances() != 1 || h.engine.Creates() != 0 {
		t.Fatalf("the foreign instance was touched: instances %d creates %d", h.engine.Instances(), h.engine.Creates())
	}

	if !hasEvent(h.outbox(), domain.EventReviewNeeded) {
		t.Fatal("the operator was not signalled")
	}
}

func TestGate_HubRestartsWithASandboxRunning(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	before := h.settle(h.create(scoutRequest(), "").Sandbox.ID)

	h.restart()

	pending, _ := h.store.ListPending(context.Background())
	after := h.settle(before.ID)

	if len(pending) != 0 || h.engine.Creates() != 1 || after.Binding.ExternalID != before.Binding.ExternalID || after.Status.RuntimeEpoch != before.Status.RuntimeEpoch {
		t.Fatalf("pending %d creates %d external %s->%s epoch %d->%d", len(pending), h.engine.Creates(),
			before.Binding.ExternalID, after.Binding.ExternalID, before.Status.RuntimeEpoch, after.Status.RuntimeEpoch)
	}

	if h.engine.Labels(after.Binding.AllocationKey)[domain.LabelSandbox] != after.ID {
		t.Fatalf("adoption label missing: %v", h.engine.Labels(after.Binding.AllocationKey))
	}
}

func TestGate_CrashBetweenIntentAndEngineCall(t *testing.T) {
	t.Parallel()

	t.Run("after the intent commit", func(t *testing.T) {
		t.Parallel()

		h := newHub(t)
		res := h.create(scoutRequest(), "") // the process dies here
		h.restart()

		pending, _ := h.store.ListPending(context.Background())
		if len(pending) != 1 || pending[0].ID != res.Sandbox.ID {
			t.Fatalf("pending = %v", pending)
		}

		if s := h.settle(res.Sandbox.ID); s.Status.Phase != domain.PhaseReady || h.engine.Creates() != 1 {
			t.Fatalf("phase %s creates %d", s.Status.Phase, h.engine.Creates())
		}
	})

	t.Run("after Provisioning, before EnsureCreated", func(t *testing.T) {
		t.Parallel()

		h := newHub(t)
		res := h.create(scoutRequest(), "") // an unreachable target is never planned on
		h.engine.SetUnreachable(true)
		h.pass(res.Sandbox.ID) // Provisioning committed, the engine call failed
		h.engine.SetUnreachable(false)
		h.restart()

		s := h.settle(res.Sandbox.ID)
		if s.Status.Phase != domain.PhaseReady || h.engine.Creates() != 1 || h.engine.Instances() != 1 {
			t.Fatalf("phase %s creates %d instances %d", s.Status.Phase, h.engine.Creates(), h.engine.Instances())
		}
	})
}

func TestGate_DatabaseNewerThanTheBinary(t *testing.T) {
	t.Parallel()
	t.Skip("phase 6: schema versions belong to the SQLite and etcd adapters; the memory store has none")
}

func TestGate_StaleEpochOrGenerationWrite(t *testing.T) {
	t.Parallel()

	conformance.RunStateStore(t, func(*testing.T) domain.Store { return memory.New() })
}

func TestGate_NoSecretValueAnywhere(t *testing.T) {
	t.Parallel()

	const value = "ghp_conformance_s3cr3t_value_0042"

	h := newHub(t)
	h.secrets["github-read"] = value
	req := scoutRequest()
	req.CredentialNames = []string{"github-read"}

	res := h.create(req, "secret-1")
	s := h.settle(res.Sandbox.ID)

	if h.engine.Secret(s.Binding.AllocationKey, "github-read") != value {
		t.Fatal("the credential never reached the engine")
	}

	if _, err := deletesandbox.New(h.store, h.ids, h.clock).Handle(context.Background(), deletesandbox.Command{SandboxID: s.ID, IfMatch: s.ResourceVersion}); err != nil {
		t.Fatal(err)
	}

	end := h.settle(s.ID)
	op, _ := h.store.GetOperation(context.Background(), end.Status.LastOperationID)

	var seen strings.Builder

	for _, v := range []any{domain.View(end), end.Plan, op, res, h.outbox()} {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}

		seen.Write(raw)
	}

	seen.WriteString(h.log.String())

	if strings.Contains(seen.String(), value) {
		t.Fatal("a secret value leaked into events, logs, the API or the plan")
	}

	assertEnvelopes(t, h.outbox())
}

func TestGate_ScoutLabServesMarimo(t *testing.T) {
	t.Parallel()
	t.Skip("phase 7: a live check on OpenShell (just smoke-sandboxes-openshell), never in just gate")
}

func hasEvent(recs []domain.OutboxRecord, typ domain.EventType) bool {
	for _, r := range recs {
		if r.Event.Type == typ {
			return true
		}
	}

	return false
}

// assertEnvelopes checks every public event against events/v1.
func assertEnvelopes(t *testing.T, recs []domain.OutboxRecord) {
	t.Helper()

	for _, r := range recs {
		env, public := domain.Envelope(r.Event)
		if !public {
			continue
		}

		raw, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}

		if err := contracts.Validate("sandboxes/events/v1/envelope", raw); err != nil {
			t.Fatalf("%s off contract: %v\n%s", r.Event.Type, err, raw)
		}
	}
}
