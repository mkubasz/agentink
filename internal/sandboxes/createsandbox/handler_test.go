package createsandbox_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/conformance"
	"github.com/mkubasz/agentink/internal/sandboxes/createsandbox"
	"github.com/mkubasz/agentink/internal/sandboxes/domain"
	"github.com/mkubasz/agentink/internal/sandboxes/statestore/memory"
)

type views []domain.TargetView

func (v views) TargetViews(context.Context, time.Time) ([]domain.TargetView, error) { return v, nil }

func directory(active int) views {
	caps := []domain.Capability{domain.CapFilesTransfer, domain.CapNetworkEgressAllowlist, domain.CapCredentialsBind}

	return views{{
		Target:   domain.Target{ID: conformance.FakeTarget, Engine: conformance.FakeEngine, Enabled: true, Limits: domain.TargetLimits{MaxActive: 2}},
		Declared: caps, Active: active,
		Report: domain.CapabilityReport{TargetID: conformance.FakeTarget, Engine: conformance.FakeEngine, Features: caps, ValidUntil: conformance.T0.Add(time.Minute)},
	}}
}

func newHandler(st *memory.Store, maxActive int) *createsandbox.Handler {
	return createsandbox.New(createsandbox.Deps{
		Catalog: conformance.ScoutCatalog(), Targets: directory(0), Store: st, NewID: conformance.IDs(),
		Now: func() time.Time { return conformance.T0 }, MaxActive: maxActive,
	})
}

func request() domain.PlanRequest {
	return domain.PlanRequest{TemplateRef: "analytics/scout-lab", Owner: "scout.expedition/01J", TTL: time.Hour}
}

func TestCreateSandbox_TwoIdenticalCreatesGiveOneSandbox(t *testing.T) {
	t.Parallel()

	st := memory.New()
	h := newHandler(st, 2)
	cmd := createsandbox.Command{Request: request(), IdempotencyKey: "k-1"}

	first, err := h.Handle(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}

	second, err := h.Handle(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}

	if !second.Replayed || second.Sandbox.ID != first.Sandbox.ID || second.Operation.ID != first.Operation.ID {
		t.Fatalf("second = %+v", second)
	}

	items, _, _ := st.List(context.Background(), domain.ListQuery{})
	active, _ := st.ActiveOn(context.Background(), conformance.FakeTarget)

	if len(items) != 1 || active != 1 {
		t.Fatalf("sandboxes %d reservations %d", len(items), active)
	}
}

func TestCreateSandbox_KeyReusedForAnotherRequest(t *testing.T) {
	t.Parallel()

	h := newHandler(memory.New(), 2)

	if _, err := h.Handle(context.Background(), createsandbox.Command{Request: request(), IdempotencyKey: "k-1"}); err != nil {
		t.Fatal(err)
	}

	other := request()
	other.TTL = 2 * time.Hour

	if _, err := h.Handle(context.Background(), createsandbox.Command{Request: other, IdempotencyKey: "k-1"}); !errors.Is(err, domain.ErrIdempotencyMismatch) {
		t.Fatalf("err = %v", err)
	}
}

func TestCreateSandbox_PlanChangedAndQuota(t *testing.T) {
	t.Parallel()

	h := newHandler(memory.New(), 1)

	if _, err := h.Handle(context.Background(), createsandbox.Command{Request: request(), PlanFingerprint: domain.Digest("old preview")}); !errors.Is(err, domain.ErrPlanChanged) {
		t.Fatalf("stale preview: err = %v", err)
	}

	if _, err := h.Handle(context.Background(), createsandbox.Command{Request: request()}); err != nil {
		t.Fatal(err)
	}

	if _, err := h.Handle(context.Background(), createsandbox.Command{Request: request()}); !errors.Is(err, domain.ErrQuotaExceeded) {
		t.Fatalf("over the limit: err = %v", err)
	}
}
