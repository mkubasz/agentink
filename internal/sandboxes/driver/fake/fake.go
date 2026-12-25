// Package fake is the in-process sandbox driver for tests (INK-50 phase 3).
// An Engine is the "remote" side and outlives Driver values, so a test can
// restart the hub (a new Driver, a new controller) while the engine keeps its
// allocations. Knobs reproduce the failures the Gate rows name: a lost create
// answer, a delete that lingers, a foreign instance under our key, an
// unreachable target, a runtime that vanished.
package fake

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

// EngineName is the engine family of the fake.
const EngineName = "fake"

// DriverVersion is reported by Describe.
const DriverVersion = "fake/1"

// reportTTL is how long a capability report stays valid.
const reportTTL = time.Minute

// ErrConnectionLost is what a dropped answer looks like to the caller.
var ErrConnectionLost = fmt.Errorf("%w: fake: connection lost", domain.ErrTargetUnavailable)

type instance struct {
	proof      string
	externalID string
	phase      domain.Phase
	labels     map[string]string
	secrets    map[string]string
	linger     int // observations left before a deleted instance disappears
}

// Engine is the fake's remote state. It is safe for concurrent use.
type Engine struct {
	mu          sync.Mutex
	instances   map[string]*instance // by allocation key
	next        int
	creates     int
	unreachable bool
	dropCreate  bool
	linger      int
}

// NewEngine returns an empty engine.
func NewEngine() *Engine { return &Engine{instances: map[string]*instance{}} }

// DropNextCreateAnswer makes the next EnsureCreated create the allocation and
// then lose the answer, as when the gateway times out after acting.
func (e *Engine) DropNextCreateAnswer() { e.with(func() { e.dropCreate = true }) }

// LingerAfterDelete keeps a deleted instance visible, as Deleting, for n
// observations.
func (e *Engine) LingerAfterDelete(n int) { e.with(func() { e.linger = n }) }

// SetUnreachable makes every call fail as if the target did not answer.
func (e *Engine) SetUnreachable(v bool) { e.with(func() { e.unreachable = v }) }

// PlantForeign puts an instance we do not own under key.
func (e *Engine) PlantForeign(key string) {
	e.with(func() {
		e.next++
		e.instances[key] = &instance{
			proof: domain.Digest("someone else"), externalID: fmt.Sprintf("foreign-%d", e.next), phase: domain.PhaseReady,
		}
	})
}

// Vanish removes an instance behind the hub's back (the runtime was lost).
func (e *Engine) Vanish(key string) { e.with(func() { delete(e.instances, key) }) }

// Instances is the number of allocations the engine holds.
func (e *Engine) Instances() int {
	e.mu.Lock()
	defer e.mu.Unlock()

	return len(e.instances)
}

// Creates is the number of allocations the engine ever made.
func (e *Engine) Creates() int {
	e.mu.Lock()
	defer e.mu.Unlock()

	return e.creates
}

// Has reports whether key holds an allocation with that external id.
func (e *Engine) Has(key, externalID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()

	in, ok := e.instances[key]

	return ok && in.externalID == externalID
}

// Labels returns the labels the allocation under key carries.
func (e *Engine) Labels(key string) map[string]string {
	e.mu.Lock()
	defer e.mu.Unlock()

	if in, ok := e.instances[key]; ok {
		return maps.Clone(in.labels)
	}

	return nil
}

// Secret returns a credential value the allocation under key received, for
// the redaction test (the engine is the one place a value may arrive).
func (e *Engine) Secret(key, name string) string {
	e.mu.Lock()
	defer e.mu.Unlock()

	if in, ok := e.instances[key]; ok {
		return in.secrets[name]
	}

	return ""
}

func (e *Engine) with(f func()) {
	e.mu.Lock()
	defer e.mu.Unlock()

	f()
}

// Driver speaks driver contract v1 to an Engine.
type Driver struct {
	engine    *Engine
	declared  []domain.Capability
	confirmed []domain.Capability
	now       func() time.Time
}

var (
	_ domain.Driver       = (*Driver)(nil)
	_ domain.PowerDriver  = (*Driver)(nil)
	_ domain.MemoryDriver = (*Driver)(nil)
)

// Options configure a Driver.
type Options struct {
	// Declared lists the extensions the driver implements.
	Declared []domain.Capability
	// Confirmed lists what the target confirms; nil means all declared.
	Confirmed []domain.Capability
	// Now is the clock; nil means the wall clock.
	Now func() time.Time
}

// New returns a driver for engine.
func New(engine *Engine, o Options) *Driver {
	if o.Confirmed == nil {
		o.Confirmed = o.Declared
	}

	if o.Now == nil {
		o.Now = time.Now
	}

	return &Driver{engine: engine, declared: slices.Clone(o.Declared), confirmed: slices.Clone(o.Confirmed), now: o.Now}
}

// Engine implements domain.Driver.
func (*Driver) Engine() string { return EngineName }

// Declared implements domain.Driver.
func (d *Driver) Declared() []domain.Capability { return slices.Clone(d.declared) }

// Describe implements domain.Driver.
func (d *Driver) Describe(_ context.Context, t domain.Target) (domain.CapabilityReport, error) {
	e := d.engine

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.unreachable {
		return domain.CapabilityReport{}, ErrConnectionLost
	}

	now := domain.UTC(d.now())

	return domain.CapabilityReport{
		TargetID: t.ID, Engine: EngineName, DriverVersion: DriverVersion, ContractVersion: domain.ContractVersion,
		ObservedAt: now, ValidUntil: now.Add(reportTTL), Features: slices.Clone(d.confirmed),
		Constraints: domain.ReportConstraints{WorkloadModes: []domain.WorkloadMode{domain.ModeNativeTemplate, domain.ModeInlineWorkload}},
		Capacity:    &domain.ReportCapacity{Active: len(e.instances)},
	}, nil
}

// Validate implements domain.Driver.
func (d *Driver) Validate(_ context.Context, p domain.ResolvedPlan) ([]domain.Violation, error) {
	var out []domain.Violation

	if p.Engine != EngineName {
		out = append(out, domain.Violation{Field: "engine", Code: string(domain.RejectTargetMismatch), Detail: p.Engine})
	}

	for _, c := range p.Capabilities {
		if !slices.Contains(d.confirmed, c) {
			out = append(out, domain.Violation{Field: "capabilities", Code: string(domain.RejectCapabilityNotConfirmed), Detail: string(c)})
		}
	}

	return out, nil
}

// EnsureCreated implements domain.Driver: one allocation per key.
func (d *Driver) EnsureCreated(_ context.Context, r domain.CreateRequest) (domain.CreateResult, error) {
	e := d.engine

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.unreachable {
		return domain.CreateResult{}, ErrConnectionLost
	}

	if in, ok := e.instances[r.Handle.AllocationKey]; ok {
		if in.proof != r.Handle.OwnershipProof {
			return domain.CreateResult{Outcome: domain.CreateUncertain, Detail: "the name is taken by another instance"}, nil
		}

		return domain.CreateResult{Outcome: domain.CreateAccepted, ExternalID: in.externalID}, nil
	}

	e.next++
	e.creates++

	in := &instance{
		proof: r.Handle.OwnershipProof, externalID: fmt.Sprintf("fake-%d", e.next), phase: domain.PhaseReady,
		labels: maps.Clone(r.Labels), secrets: map[string]string{},
	}
	for _, c := range r.Credentials {
		in.secrets[c.Name] = c.Value.Reveal()
	}

	e.instances[r.Handle.AllocationKey] = in

	if e.dropCreate {
		e.dropCreate = false

		return domain.CreateResult{}, ErrConnectionLost
	}

	return domain.CreateResult{Outcome: domain.CreateAccepted, ExternalID: in.externalID}, nil
}

// Observe implements domain.Driver. No answer is Unknown, never Absent.
func (d *Driver) Observe(_ context.Context, h domain.Handle) (domain.Observation, error) {
	e := d.engine

	e.mu.Lock()
	defer e.mu.Unlock()

	now := domain.UTC(d.now())

	if e.unreachable {
		return domain.Observation{Outcome: domain.OutcomeUnknown, ObservedAt: now, Reason: "TargetUnavailable"}, nil
	}

	in, ok := e.instances[h.AllocationKey]

	switch {
	case !ok:
		return domain.Observation{Outcome: domain.OutcomeAbsent, ObservedAt: now}, nil
	case in.proof != h.OwnershipProof:
		return domain.Observation{Outcome: domain.OutcomeForeign, ExternalID: in.externalID, ObservedAt: now}, nil
	}

	obs := domain.Observation{Outcome: domain.OutcomePresent, Phase: in.phase, ExternalID: in.externalID, ObservedAt: now}

	if in.phase == domain.PhaseDeleting {
		in.linger--
		if in.linger < 0 {
			delete(e.instances, h.AllocationKey)

			return domain.Observation{Outcome: domain.OutcomeAbsent, ObservedAt: now}, nil
		}
	}

	return obs, nil
}

// EnsureDeleted implements domain.Driver: never deletes an instance whose
// proof differs.
func (d *Driver) EnsureDeleted(_ context.Context, r domain.DeleteRequest) (domain.DeleteResult, error) {
	e := d.engine

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.unreachable {
		return domain.DeleteResult{}, ErrConnectionLost
	}

	in, ok := e.instances[r.Handle.AllocationKey]

	switch {
	case !ok:
		return domain.DeleteResult{Outcome: domain.DeleteAbsent}, nil
	case in.proof != r.Handle.OwnershipProof:
		return domain.DeleteResult{Outcome: domain.DeleteRefused, Detail: "the ownership proof does not match"}, nil
	case e.linger > 0:
		if in.phase != domain.PhaseDeleting {
			in.phase, in.linger = domain.PhaseDeleting, e.linger
		}

		return domain.DeleteResult{Outcome: domain.DeleteInProgress}, nil
	}

	delete(e.instances, r.Handle.AllocationKey)

	return domain.DeleteResult{Outcome: domain.DeleteAbsent}, nil
}

// EnsureStopped implements domain.PowerDriver.
func (d *Driver) EnsureStopped(_ context.Context, h domain.Handle) error {
	return d.power(h, domain.CapPowerStopStart, domain.PhaseStopped)
}

// EnsureStarted implements domain.PowerDriver.
func (d *Driver) EnsureStarted(_ context.Context, h domain.Handle) error {
	return d.power(h, domain.CapPowerStopStart, domain.PhaseReady)
}

// EnsureSuspended implements domain.MemoryDriver.
func (d *Driver) EnsureSuspended(_ context.Context, h domain.Handle) error {
	return d.power(h, domain.CapMemorySuspendResume, domain.PhaseSuspended)
}

// EnsureResumed implements domain.MemoryDriver.
func (d *Driver) EnsureResumed(_ context.Context, h domain.Handle) error {
	return d.power(h, domain.CapMemorySuspendResume, domain.PhaseReady)
}

func (d *Driver) power(h domain.Handle, c domain.Capability, to domain.Phase) error {
	if !slices.Contains(d.declared, c) {
		return fmt.Errorf("%w: %s", domain.ErrUnsupportedCapability, c)
	}

	e := d.engine

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.unreachable {
		return ErrConnectionLost
	}

	in, ok := e.instances[h.AllocationKey]

	switch {
	case !ok:
		return fmt.Errorf("%w: allocation %s", domain.ErrNotFound, h.AllocationKey)
	case in.proof != h.OwnershipProof:
		return domain.ErrForeignInstance
	}

	in.phase = to

	return nil
}
