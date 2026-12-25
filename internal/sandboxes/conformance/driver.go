package conformance

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

// DriverHarness is one driver on one target, fresh for a scenario.
type DriverHarness struct {
	Driver domain.Driver
	Target domain.Target
	// PlantForeign puts an instance the hub does not own under an allocation
	// key; nil skips the foreign-instance scenario.
	PlantForeign func(key string)
}

// NewDriver returns a fresh harness.
type NewDriver func(t *testing.T) DriverHarness

// RunDriver runs the driver contract v1 scenarios (ADR 0035). The openshell
// driver of phase 7 must pass the same suite against a live gateway.
func RunDriver(t *testing.T, newDriver NewDriver) {
	t.Helper()

	scenarios := map[string]func(*testing.T, DriverHarness){
		"the report is valid, current and within the declared extensions": driverDescribe,
		"a repeated create returns the same allocation":                   driverCreateTwice,
		"an unknown key is absent":                                        driverAbsent,
		"an instance under our key with another proof is foreign":         driverForeign,
		"delete is idempotent and ends absent":                            driverDeleteTwice,
		"a plan the target cannot give is a violation":                    driverValidate,
		"stop and start keep the allocation when declared":                driverPower,
	}

	for name, run := range scenarios {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run(t, newDriver(t))
		})
	}
}

func handleFor(id string) domain.Handle {
	return domain.Handle{
		TargetID: FakeTarget, AllocationKey: domain.AllocationKeyFor(id),
		OwnershipProof: domain.OwnershipProofFor(id, Plan().Fingerprint),
	}
}

func createRequest(id string) domain.CreateRequest {
	return domain.CreateRequest{
		SandboxID: id, OperationID: "op-" + id[3:], Generation: 1, RuntimeEpoch: 1, Handle: handleFor(id), Plan: Plan(),
		Labels: map[string]string{domain.LabelSandbox: id},
	}
}

func driverDescribe(t *testing.T, h DriverHarness) {
	t.Helper()

	r, err := h.Driver.Describe(context.Background(), h.Target)
	if err != nil {
		t.Fatal(err)
	}

	if r.ContractVersion != domain.ContractVersion || r.Engine != h.Driver.Engine() || !r.ValidUntil.After(r.ObservedAt) {
		t.Fatalf("report = %+v", r)
	}

	for _, f := range r.Features {
		if !slices.Contains(h.Driver.Declared(), f) {
			t.Fatalf("confirmed %s that the driver does not declare", f)
		}
	}

	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}

	if err := contracts.Validate("sandboxes/driver/v1/capability-report", raw); err != nil {
		t.Fatalf("report off contract: %v\n%s", err, raw)
	}
}

func mustEnsureCreated(t *testing.T, d domain.Driver, r domain.CreateRequest) domain.CreateResult {
	t.Helper()

	res, err := d.EnsureCreated(context.Background(), r)
	if err != nil || res.Outcome != domain.CreateAccepted || res.ExternalID == "" {
		t.Fatalf("EnsureCreated = %+v, err %v", res, err)
	}

	return res
}

func driverCreateTwice(t *testing.T, h DriverHarness) {
	t.Helper()

	id := "sb-00000000000000000000000c01"
	first := mustEnsureCreated(t, h.Driver, createRequest(id))
	second := mustEnsureCreated(t, h.Driver, createRequest(id))

	if first.ExternalID != second.ExternalID {
		t.Fatalf("two allocations: %s and %s", first.ExternalID, second.ExternalID)
	}

	obs, err := h.Driver.Observe(context.Background(), handleFor(id))
	if err != nil || obs.Outcome != domain.OutcomePresent || obs.ExternalID != first.ExternalID {
		t.Fatalf("observe = %+v, err %v", obs, err)
	}
}

func driverAbsent(t *testing.T, h DriverHarness) {
	t.Helper()

	obs, err := h.Driver.Observe(context.Background(), handleFor("sb-00000000000000000000000c02"))
	if err != nil || obs.Outcome != domain.OutcomeAbsent {
		t.Fatalf("observe = %+v, err %v", obs, err)
	}
}

func driverForeign(t *testing.T, h DriverHarness) {
	t.Helper()

	if h.PlantForeign == nil {
		t.Skip("the harness cannot plant a foreign instance")
	}

	id := "sb-00000000000000000000000c03"
	h.PlantForeign(domain.AllocationKeyFor(id))

	obs, err := h.Driver.Observe(context.Background(), handleFor(id))
	if err != nil || obs.Outcome != domain.OutcomeForeign {
		t.Fatalf("observe = %+v, err %v", obs, err)
	}

	del, err := h.Driver.EnsureDeleted(context.Background(), domain.DeleteRequest{Handle: handleFor(id)})
	if err != nil || del.Outcome != domain.DeleteRefused {
		t.Fatalf("delete of a foreign instance = %+v, err %v", del, err)
	}

	if again, _ := h.Driver.Observe(context.Background(), handleFor(id)); again.Outcome != domain.OutcomeForeign {
		t.Fatalf("the foreign instance was touched: %+v", again)
	}
}

func driverDeleteTwice(t *testing.T, h DriverHarness) {
	t.Helper()

	id := "sb-00000000000000000000000c04"
	mustEnsureCreated(t, h.Driver, createRequest(id))

	ctx := context.Background()

	for range 2 {
		if res, err := h.Driver.EnsureDeleted(ctx, domain.DeleteRequest{Handle: handleFor(id)}); err != nil || res.Outcome == domain.DeleteRefused {
			t.Fatalf("delete = %+v, err %v", res, err)
		}
	}

	for range 10 { // a delete may linger as Deleting; it must end
		obs, err := h.Driver.Observe(ctx, handleFor(id))
		if err != nil {
			t.Fatal(err)
		}

		if obs.Outcome == domain.OutcomeAbsent {
			return
		}
	}

	t.Fatal("the deleted allocation never went away")
}

func driverValidate(t *testing.T, h DriverHarness) {
	t.Helper()

	p := Plan(domain.CapGPUCompute)

	v, err := h.Driver.Validate(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.ContainsFunc(v, func(x domain.Violation) bool { return x.Detail == string(domain.CapGPUCompute) }) {
		t.Fatalf("violations = %+v", v)
	}
}

func driverPower(t *testing.T, h DriverHarness) {
	t.Helper()

	power, ok := h.Driver.(domain.PowerDriver)
	if !ok || !slices.Contains(h.Driver.Declared(), domain.CapPowerStopStart) {
		t.Skip("power.stopStart not declared")
	}

	id := "sb-00000000000000000000000c05"
	created := mustEnsureCreated(t, h.Driver, createRequest(id))
	ctx := context.Background()

	if err := power.EnsureStopped(ctx, handleFor(id)); err != nil {
		t.Fatal(err)
	}

	if obs, _ := h.Driver.Observe(ctx, handleFor(id)); obs.Phase != domain.PhaseStopped || obs.ExternalID != created.ExternalID {
		t.Fatalf("after stop: %+v", obs)
	}

	if err := power.EnsureStarted(ctx, handleFor(id)); err != nil {
		t.Fatal(err)
	}

	if obs, _ := h.Driver.Observe(ctx, handleFor(id)); obs.Phase != domain.PhaseReady || obs.ExternalID != created.ExternalID {
		t.Fatalf("after start: %+v", obs)
	}
}
