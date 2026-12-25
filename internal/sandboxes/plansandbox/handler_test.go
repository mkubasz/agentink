package plansandbox_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/conformance"
	"github.com/mkubasz/agentink/internal/sandboxes/domain"
	"github.com/mkubasz/agentink/internal/sandboxes/plansandbox"
)

type views []domain.TargetView

func (v views) TargetViews(context.Context, time.Time) ([]domain.TargetView, error) { return v, nil }

func fakeTarget(declared ...domain.Capability) views {
	return views{{
		Target:   domain.Target{ID: conformance.FakeTarget, Engine: conformance.FakeEngine, Enabled: true},
		Declared: declared,
		Report: domain.CapabilityReport{
			TargetID: conformance.FakeTarget, Engine: conformance.FakeEngine, Features: declared,
			ValidUntil: conformance.T0.Add(time.Minute),
		},
	}}
}

func TestPlanSandbox_ResolvesAnAliasWithoutAllocating(t *testing.T) {
	t.Parallel()

	h := plansandbox.New(conformance.ScoutCatalog(), fakeTarget(
		domain.CapFilesTransfer, domain.CapNetworkEgressAllowlist, domain.CapCredentialsBind,
	), func() time.Time { return conformance.T0 })

	p, err := h.Handle(context.Background(), plansandbox.Command{Request: domain.PlanRequest{
		TemplateRef: "python314-uv-marimo", Owner: "scout.expedition/01J",
	}})
	if err != nil {
		t.Fatal(err)
	}

	if p.TemplateRef != "analytics/scout-lab@1" || p.TargetID != conformance.FakeTarget || p.Fingerprint == "" {
		t.Fatalf("plan = %+v", p)
	}
}

func TestPlanSandbox_UnknownTemplateAndMissingStreams(t *testing.T) {
	t.Parallel()

	h := plansandbox.New(conformance.ScoutCatalog(), fakeTarget(
		domain.CapFilesTransfer, domain.CapNetworkEgressAllowlist, domain.CapCredentialsBind,
	), func() time.Time { return conformance.T0 })

	if _, err := h.Handle(context.Background(), plansandbox.Command{Request: domain.PlanRequest{TemplateRef: "nope", Owner: "a/b"}}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown template: err = %v", err)
	}

	p, err := h.Handle(context.Background(), plansandbox.Command{Request: domain.PlanRequest{
		TemplateRef: "scout-lab", Owner: "a/b", RequiredCapabilities: []domain.Capability{domain.CapExecStreams},
	}})
	if !errors.Is(err, domain.ErrNoMatchingVariant) || len(p.Rejected) == 0 {
		t.Fatalf("missing streams: err = %v, rejected %v", err, p.Rejected)
	}
}
