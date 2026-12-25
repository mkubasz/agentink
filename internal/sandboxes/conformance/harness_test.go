package conformance_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/conformance"
	"github.com/mkubasz/agentink/internal/sandboxes/createsandbox"
	"github.com/mkubasz/agentink/internal/sandboxes/domain"
	"github.com/mkubasz/agentink/internal/sandboxes/driver/fake"
	"github.com/mkubasz/agentink/internal/sandboxes/statestore/memory"
)

// hub is a test stand-in for agentinkd's sandbox manager: the memory store,
// the fake driver and a minimal reconcile pass. The pass is NOT the phase-4
// controller (no worker pool, no backoff, no watch, no lease renewal); it
// only drives the pure Decide* functions and the ports in the order the
// implementation note gives, so the Gate rows can be walked now.
type hub struct {
	t       *testing.T
	store   *memory.Store
	engine  *fake.Engine
	driver  *fake.Driver
	holder  string
	now     time.Time
	ids     func(string) string
	secrets map[string]string
	log     *bytes.Buffer
	logger  *slog.Logger
}

var allCaps = []domain.Capability{
	domain.CapFilesTransfer, domain.CapNetworkEgressAllowlist, domain.CapCredentialsBind, domain.CapExecExitCode,
}

func newHub(t *testing.T, declared ...domain.Capability) *hub {
	t.Helper()

	if declared == nil {
		declared = allCaps
	}

	h := &hub{
		t: t, store: memory.New(), engine: fake.NewEngine(), holder: "agentinkd-1", now: conformance.T0,
		ids: conformance.IDs(), secrets: map[string]string{}, log: &bytes.Buffer{},
	}
	h.logger = slog.New(slog.NewJSONHandler(h.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h.driver = fake.New(h.engine, fake.Options{Declared: declared, Now: h.clock})

	return h
}

func (h *hub) clock() time.Time { return h.now }

// restart is a new agentinkd process: same durable store, same engine, a new
// driver value and holder, and a clock past the old claim's lease.
func (h *hub) restart(declared ...domain.Capability) {
	if declared == nil {
		declared = allCaps
	}

	h.holder += "-restarted"
	h.now = h.now.Add(10 * time.Minute)
	h.driver = fake.New(h.engine, fake.Options{Declared: declared, Now: h.clock})
}

func (h *hub) target() domain.Target {
	return domain.Target{
		ID: conformance.FakeTarget, Engine: fake.EngineName, Enabled: true, Limits: domain.TargetLimits{MaxActive: 2},
	}
}

func (h *hub) creator() *createsandbox.Handler {
	return createsandbox.New(createsandbox.Deps{
		Catalog: conformance.ScoutCatalog(),
		Targets: conformance.DriverDirectory{
			Targets: []domain.Target{h.target()}, Drivers: map[string]domain.Driver{fake.EngineName: h.driver}, Store: h.store,
		},
		Store: h.store, NewID: h.ids, Now: h.clock, MaxActive: 2,
	})
}

func (h *hub) create(req domain.PlanRequest, key string) domain.CommitResult {
	h.t.Helper()

	res, err := h.creator().Handle(context.Background(), createsandbox.Command{Request: req, IdempotencyKey: key})
	if err != nil {
		h.t.Fatalf("create: %v", err)
	}

	return res
}

func (h *hub) get(id string) domain.Sandbox {
	h.t.Helper()

	s, err := h.store.Get(context.Background(), id)
	if err != nil {
		h.t.Fatal(err)
	}

	return s
}

// settle runs passes until one changes nothing.
func (h *hub) settle(id string) domain.Sandbox {
	h.t.Helper()

	for range 12 {
		if !h.pass(id) {
			return h.get(id)
		}
	}

	h.t.Fatalf("%s did not settle: %+v", id, h.get(id).Status)

	return domain.Sandbox{}
}

// pass is one reconcile round for id; it reports whether it acted.
func (h *hub) pass(id string) bool {
	h.t.Helper()

	ctx := context.Background()

	c, err := h.store.ClaimWork(ctx, id, h.holder, h.now.Add(time.Minute), h.now)
	if err != nil {
		h.t.Fatalf("claim: %v", err)
	}

	obs, err := h.driver.Observe(ctx, domain.HandleOf(c.Sandbox))
	if err != nil {
		h.t.Fatalf("observe: %v", err)
	}

	obs.Generation, obs.RuntimeEpoch = c.Sandbox.Generation, c.Sandbox.Status.RuntimeEpoch
	h.logger.Info("sandbox observed", "sandbox", id, "outcome", obs.Outcome, "phase", obs.Phase)

	step := domain.NextStep(c.Sandbox, obs)

	if step == domain.StepConfirmRemoval {
		return h.confirmRemoval(c, obs)
	}

	seen, err := domain.DecideObservation(c.Sandbox, obs, h.lastOp(c.Sandbox))
	if err != nil {
		h.t.Fatalf("decide observation: %v", err)
	}

	acted := changes(seen)
	c = h.commit(c, seen)
	step = domain.NextStep(c.Sandbox, obs)

	switch step {
	case domain.StepNone, domain.StepReview, domain.StepConfirmRemoval:
		return acted
	case domain.StepCreate, domain.StepStart, domain.StepStop, domain.StepSuspend, domain.StepResume, domain.StepDelete:
	}

	d, err := domain.DecideStep(c.Sandbox, step, h.lastOp(c.Sandbox), h.now)
	if err != nil {
		h.t.Fatalf("decide step: %v", err)
	}

	c = h.commit(c, d)
	h.act(c.Sandbox, step)

	return true
}

// changes is false for a decision that only records a heartbeat (the
// internal sandbox.observed event refreshing observedAt).
func changes(d domain.Decision) bool {
	if len(d.Operations) > 0 {
		return true
	}

	for _, e := range d.Events {
		if e.Type != domain.EventObserved {
			return true
		}
	}

	return false
}

func (h *hub) commit(c domain.Claim, d domain.Decision) domain.Claim {
	h.t.Helper()

	if d.NoOp() {
		return c
	}

	s, events := domain.Evolve(c.Sandbox, d.Events)

	next, err := h.store.CommitObservation(context.Background(), c, domain.Update{Sandbox: s, Operations: d.Operations, Events: events})
	if err != nil {
		h.t.Fatalf("commit: %v", err)
	}

	return next
}

func (h *hub) confirmRemoval(c domain.Claim, obs domain.Observation) bool {
	h.t.Helper()

	d, err := domain.DecideRemoval(c.Sandbox, obs, h.lastOp(c.Sandbox))
	if err != nil {
		h.t.Fatalf("decide removal: %v", err)
	}

	if d.NoOp() {
		return false
	}

	s, events := domain.Evolve(c.Sandbox, d.Events)

	if _, err := h.store.ConfirmRemoval(context.Background(), c, domain.Update{Sandbox: s, Operations: d.Operations, Events: events}); err != nil {
		h.t.Fatalf("confirm removal: %v", err)
	}

	return true
}

// act calls the engine. Errors are logged and left to the next pass, as the
// controller will: the next Observe decides, never the error.
func (h *hub) act(s domain.Sandbox, step domain.Step) {
	ctx := context.Background()
	hd := domain.HandleOf(s)

	var err error

	switch step {
	case domain.StepCreate:
		req := domain.CreateRequest{
			SandboxID: s.ID, OperationID: s.Status.LastOperationID, Generation: s.Generation,
			RuntimeEpoch: s.Status.RuntimeEpoch, Handle: hd, Plan: s.Plan, Labels: domain.AllocationLabels(s),
		}
		for _, name := range s.Plan.CredentialNames {
			req.Credentials = append(req.Credentials, domain.CredentialValue{Name: name, Value: domain.NewSecret(h.secrets[name])})
		}

		h.logger.Debug("ensure created", "request", req)
		_, err = h.driver.EnsureCreated(ctx, req)
	case domain.StepStart:
		err = h.driver.EnsureStarted(ctx, hd)
	case domain.StepStop:
		err = h.driver.EnsureStopped(ctx, hd)
	case domain.StepSuspend:
		err = h.driver.EnsureSuspended(ctx, hd)
	case domain.StepResume:
		err = h.driver.EnsureResumed(ctx, hd)
	case domain.StepDelete:
		_, err = h.driver.EnsureDeleted(ctx, domain.DeleteRequest{Handle: hd, OperationID: s.Status.LastOperationID})
	case domain.StepNone, domain.StepConfirmRemoval, domain.StepReview:
	}

	if err != nil {
		h.logger.Warn("engine call failed", "sandbox", s.ID, "step", step, "err", err)
	}
}

func (h *hub) lastOp(s domain.Sandbox) *domain.Operation {
	op, err := h.store.GetOperation(context.Background(), s.Status.LastOperationID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}

	if err != nil {
		h.t.Fatal(err)
	}

	return &op
}

func (h *hub) outbox() []domain.OutboxRecord {
	h.t.Helper()

	recs, err := h.store.ReadOutbox(context.Background(), 0, 0)
	if err != nil {
		h.t.Fatal(err)
	}

	return recs
}

func scoutRequest() domain.PlanRequest {
	return domain.PlanRequest{TemplateRef: "analytics/scout-lab", Owner: "scout.expedition/01JFZ3K8M2", TTL: time.Hour}
}
