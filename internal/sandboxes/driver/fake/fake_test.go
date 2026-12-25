package fake_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/conformance"
	"github.com/mkubasz/agentink/internal/sandboxes/domain"
	"github.com/mkubasz/agentink/internal/sandboxes/driver/fake"
)

func target() domain.Target {
	return domain.Target{ID: conformance.FakeTarget, Engine: fake.EngineName, Enabled: true}
}

func TestFakeDriver_Conformance(t *testing.T) {
	t.Parallel()

	conformance.RunDriver(t, func(*testing.T) conformance.DriverHarness {
		e := fake.NewEngine()
		e.LingerAfterDelete(1)

		return conformance.DriverHarness{
			Driver: fake.New(e, fake.Options{
				Declared: []domain.Capability{domain.CapPowerStopStart, domain.CapFilesTransfer},
				Now:      func() time.Time { return conformance.T0 },
			}),
			Target:       target(),
			PlantForeign: e.PlantForeign,
		}
	})
}

func TestFakeDriver_UnreachableIsUnknownNeverAbsent(t *testing.T) {
	t.Parallel()

	e := fake.NewEngine()
	d := fake.New(e, fake.Options{})
	e.SetUnreachable(true)

	obs, err := d.Observe(context.Background(), domain.Handle{AllocationKey: "ai-x"})
	if err != nil || obs.Outcome != domain.OutcomeUnknown {
		t.Fatalf("observe = %+v, err %v", obs, err)
	}

	if _, err := d.Describe(context.Background(), target()); !errors.Is(err, domain.ErrTargetUnavailable) {
		t.Fatalf("describe: err = %v", err)
	}
}

func TestFakeDriver_PowerNeedsTheDeclaration(t *testing.T) {
	t.Parallel()

	d := fake.New(fake.NewEngine(), fake.Options{})

	if err := d.EnsureStopped(context.Background(), domain.Handle{AllocationKey: "ai-x"}); !errors.Is(err, domain.ErrUnsupportedCapability) {
		t.Fatalf("err = %v", err)
	}
}
