// Package conformance holds the scenarios every sandbox driver and every
// state-store adapter must pass (INK-50, ADR 0035 and 0037). The suites are
// written against the domain ports only, so the same code runs against the
// fake driver and the memory store now, and against the openshell driver and
// the SQLite and etcd adapters later. Gate-row acceptance tests that need the
// slices live in this folder's _test files.
package conformance

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

// T0 is the fixed clock of the fixtures.
var T0 = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

// Fixed ids for fixtures; IDs builds more.
const (
	FakeEngine = "fake"
	FakeTarget = "fake-local"
)

// IDs returns a deterministic id generator: prefix-<26 lower-case chars>.
func IDs() func(prefix string) string {
	n := 0

	return func(prefix string) string {
		n++

		return fmt.Sprintf("%s-%s%06d", prefix, strings.Repeat("0", 20), n)
	}
}

// Plan returns a resolved plan on the fake target with the given capabilities.
func Plan(caps ...domain.Capability) domain.ResolvedPlan {
	p := domain.ResolvedPlan{
		ClassRef: "research-lab@1", TemplateRef: "analytics/scout-lab@1", TargetID: FakeTarget, Engine: FakeEngine,
		VariantID: "fake-inline", Mode: domain.ModeInlineWorkload, Capabilities: append([]domain.Capability{}, caps...),
		PolicyDigest: domain.Digest("default-deny@1"), TTL: 2 * time.Hour, MaxTTL: 24 * time.Hour,
	}
	p.Fingerprint = p.ComputeFingerprint()

	return p
}

// CreateIntent builds the intent of an accepted create, as createsandbox does.
func CreateIntent(sandboxID, operationID, key string, plan domain.ResolvedPlan, now time.Time) (domain.Intent, error) {
	d, err := domain.DecideCreate(domain.CreateCommand{
		SandboxID: sandboxID, OperationID: operationID, Owner: "test.owner/" + sandboxID, Plan: plan, Now: now,
	})
	if err != nil {
		return domain.Intent{}, err
	}

	s, events := domain.Evolve(domain.Sandbox{}, d.Events)

	return domain.Intent{
		Sandbox: s, OperationID: operationID, Operations: d.Operations, Events: events,
		Idempotency: domain.IdempotencyRecord{Scope: "POST /v1/sandboxes", Key: key, Fingerprint: domain.Digest(key + plan.Fingerprint)},
	}, nil
}

// DeleteIntent builds the intent of an accepted delete of s.
func DeleteIntent(s domain.Sandbox, operationID string, now time.Time) (domain.Intent, error) {
	d, err := domain.DecideDelete(s, domain.DeleteCommand{OperationID: operationID, Now: now})
	if err != nil {
		return domain.Intent{}, err
	}

	next, events := domain.Evolve(s, d.Events)

	return domain.Intent{
		Sandbox: next, ExpectedVersion: s.ResourceVersion, OperationID: operationID, Operations: d.Operations, Events: events,
	}, nil
}

// StaticCatalog resolves templates from memory; the file loader is phase 5.
type StaticCatalog struct {
	Templates map[string]domain.Template // by "group/id", "id" and every alias
	Classes   map[string]domain.Class    // by "id@revision"
	Policy    domain.Policy
}

// Resolve implements domain.Catalog.
func (c StaticCatalog) Resolve(_ context.Context, ref string) (domain.Template, domain.Class, domain.Policy, error) {
	name, _, _ := strings.Cut(ref, "@")

	t, ok := c.Templates[name]
	if !ok {
		return domain.Template{}, domain.Class{}, domain.Policy{}, fmt.Errorf("%w: template %q", domain.ErrNotFound, ref)
	}

	cl, ok := c.Classes[t.ClassRef]
	if !ok {
		return domain.Template{}, domain.Class{}, domain.Policy{}, fmt.Errorf("%w: class %q", domain.ErrNotFound, t.ClassRef)
	}

	return t, cl, c.Policy, nil
}

// ScoutCatalog is the Scout lab as a catalog entry (the reference template,
// ADR 0036), with a native and an inline variant on the fake engine.
func ScoutCatalog() StaticCatalog {
	t := domain.Template{
		ID: "scout-lab", Group: "analytics", Revision: 1, Aliases: []string{"python314-uv-marimo"}, ClassRef: "research-lab@1",
		Parameters: []domain.ParameterSpec{{Name: "topic"}},
		Variants: []domain.Variant{
			{ID: "fake-native", Engine: FakeEngine, Mode: domain.ModeNativeTemplate, NativeTemplate: "scout-lab"},
			{
				ID: "fake-inline", Engine: FakeEngine, Mode: domain.ModeInlineWorkload, Image: "agentink/scout-lab:latest",
				Resources: domain.Resources{CPUMillicores: 2000},
			},
		},
		NetworkIntents: []string{"pypi-read"},
		Credentials:    []string{"github-read"},
	}
	class := domain.Class{
		ID: "research-lab", Revision: 1, AllowedEngines: []string{FakeEngine, "openshell"},
		RequiredFeatures: []domain.Capability{domain.CapFilesTransfer}, MaxTTL: 24 * time.Hour,
	}
	policy := domain.Policy{
		ID: "default-deny", Revision: 1, AllowedNetworkIntents: []string{"pypi-read", "github-read"}, MaxTTL: 24 * time.Hour,
		AllowedCapabilities: []domain.Capability{
			domain.CapFilesTransfer, domain.CapNetworkEgressAllowlist, domain.CapCredentialsBind, domain.CapExecExitCode,
			domain.CapExecStreams, domain.CapPowerStopStart, domain.CapMemorySuspendResume,
		},
	}

	return StaticCatalog{
		Templates: map[string]domain.Template{"analytics/scout-lab": t, "scout-lab": t, "python314-uv-marimo": t},
		Classes:   map[string]domain.Class{class.Ref(): class},
		Policy:    policy,
	}
}

// DriverDirectory builds target views from registered targets, their drivers
// (Describe) and the store's reservation count.
type DriverDirectory struct {
	Targets []domain.Target
	Drivers map[string]domain.Driver // by engine
	Store   domain.SandboxReader
}

// TargetViews implements domain.TargetDirectory.
func (d DriverDirectory) TargetViews(ctx context.Context, _ time.Time) ([]domain.TargetView, error) {
	out := make([]domain.TargetView, 0, len(d.Targets))

	for _, t := range d.Targets {
		drv, ok := d.Drivers[t.Engine]
		if !ok {
			continue
		}

		report, err := drv.Describe(ctx, t)
		if err != nil {
			continue // an unreachable target is not offered
		}

		active, err := d.Store.ActiveOn(ctx, t.ID)
		if err != nil {
			return nil, err
		}

		out = append(out, domain.TargetView{Target: t, Declared: drv.Declared(), Report: report, Active: active})
	}

	return out, nil
}

// ReadyIntent builds the create intent of a sandbox that is already Ready on
// its target (as the controller would leave it), for slice tests that start
// from a running sandbox.
func ReadyIntent(sandboxID, operationID string, plan domain.ResolvedPlan, now time.Time) (domain.Intent, error) {
	in, err := CreateIntent(sandboxID, operationID, "", plan, now)
	if err != nil {
		return domain.Intent{}, err
	}

	op := in.Operations[0]

	step, err := domain.DecideStep(in.Sandbox, domain.StepCreate, &op, now)
	if err != nil {
		return domain.Intent{}, err
	}

	s, events := domain.Evolve(in.Sandbox, step.Events)
	op, _ = step.Operation(op.ID)

	obs := domain.Observation{
		Outcome: domain.OutcomePresent, Phase: domain.PhaseReady, ExternalID: "fake-" + sandboxID,
		ObservedAt: now, Generation: s.Generation, RuntimeEpoch: s.Status.RuntimeEpoch,
	}

	seen, err := domain.DecideObservation(s, obs, &op)
	if err != nil {
		return domain.Intent{}, err
	}

	s, more := domain.Evolve(s, seen.Events)
	if done, ok := seen.Operation(op.ID); ok {
		op = done
	}

	in.Sandbox, in.Operations, in.Events = s, []domain.Operation{op}, append(append(in.Events, events...), more...)

	return in, nil
}
