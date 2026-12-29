package domain_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

func planInput() domain.PlanInput {
	allCaps := []domain.Capability{
		domain.CapFilesTransfer, domain.CapNetworkEgressAllowlist, domain.CapCredentialsBind,
		domain.CapExecExitCode, domain.CapPowerStopStart,
	}

	return domain.PlanInput{
		Request: domain.PlanRequest{TemplateRef: "analytics/scout-lab", Owner: testOwner},
		Class: domain.Class{
			ID: "research-lab", Revision: 1, AllowedEngines: []string{engineFake, "openshell"},
			RequiredFeatures: []domain.Capability{domain.CapFilesTransfer}, MaxTTL: 24 * time.Hour,
		},
		Template: domain.Template{
			ID: "scout-lab", Group: "analytics", Revision: 1, ClassRef: "research-lab@1",
			Parameters: []domain.ParameterSpec{{Name: "topic"}, {Name: "size", Default: "small", Allowed: []string{"small", "large"}}},
			Variants: []domain.Variant{
				{ID: "fake-native", Engine: engineFake, Mode: domain.ModeNativeTemplate, NativeTemplate: "lab"},
				{
					ID: "fake-inline", Engine: engineFake, Mode: domain.ModeInlineWorkload, Image: "agentink/scout-lab:latest",
					Resources: domain.Resources{CPUMillicores: 1000},
				},
			},
			NetworkIntents: []string{"pypi-read"},
			Credentials:    []string{"github-read"},
		},
		Policy: domain.Policy{ID: "default-deny", Revision: 1, AllowedCapabilities: allCaps, AllowedNetworkIntents: []string{"pypi-read"}},
		Targets: []domain.TargetView{{
			Target:   domain.Target{ID: testTarget, Engine: engineFake, Enabled: true, Limits: domain.TargetLimits{MaxActive: 2}},
			Declared: allCaps,
			Report:   domain.CapabilityReport{TargetID: testTarget, Engine: engineFake, Features: allCaps, ValidUntil: t0.Add(time.Minute)},
		}},
		Now: t0,
	}
}

func TestDecidePlan_PicksTheFirstVariantThatFits(t *testing.T) {
	t.Parallel()

	p, err := domain.DecidePlan(planInput())
	if err != nil {
		t.Fatal(err)
	}

	if p.VariantID != "fake-native" || p.TemplateRef != "analytics/scout-lab@1" || p.ClassRef != "research-lab@1" {
		t.Fatalf("plan = %+v", p)
	}

	if p.Parameters["size"] != "small" {
		t.Fatalf("default not applied: %v", p.Parameters)
	}

	if p.Fingerprint == "" || p.Fingerprint != p.ComputeFingerprint() {
		t.Fatalf("fingerprint %q", p.Fingerprint)
	}

	for _, c := range []domain.Capability{domain.CapNetworkEgressAllowlist, domain.CapCredentialsBind, domain.CapPowerStopStart} {
		if !slices.Contains(p.Capabilities, c) {
			t.Errorf("effective capabilities %v miss %s", p.Capabilities, c)
		}
	}
}

func TestDecidePlan_NativeTemplateWithOverrideFallsBackToAnAllowedVariant(t *testing.T) {
	t.Parallel()

	in := planInput()
	in.Request.Resources = &domain.Resources{GPUCount: 1}

	p, err := domain.DecidePlan(in)
	if err != nil {
		t.Fatal(err)
	}

	if p.VariantID != "fake-inline" || p.Resources.GPUCount != 1 || p.Resources.CPUMillicores != 1000 {
		t.Fatalf("plan = %+v", p)
	}

	if !rejectedWith(p.Rejected, "fake-native", domain.RejectNativeTemplateOverride) {
		t.Fatalf("rejected = %+v", p.Rejected)
	}

	in.Template.Variants = in.Template.Variants[:1] // only the native one

	_, err = domain.DecidePlan(in)
	if !errors.Is(err, domain.ErrNoMatchingVariant) {
		t.Fatalf("only native + override: err = %v", err)
	}
}

func TestDecidePlan_MissingStreamsIsRejectedBeforeAllocation(t *testing.T) {
	t.Parallel()

	in := planInput()
	in.Request.RequiredCapabilities = []domain.Capability{domain.CapExecStreams}

	p, err := domain.DecidePlan(in)
	if !errors.Is(err, domain.ErrNoMatchingVariant) {
		t.Fatalf("err = %v", err)
	}

	if !rejectedWith(p.Rejected, "fake-native", domain.RejectCapabilityNotDeclared) {
		t.Fatalf("rejected = %+v", p.Rejected)
	}

	if domain.StatusOf(err) != 422 {
		t.Fatalf("status = %d", domain.StatusOf(err))
	}
}

func TestDecidePlan_ACapabilityMustBeDeclaredConfirmedAndAllowed(t *testing.T) {
	t.Parallel()

	need := []domain.Capability{domain.CapGPUCompute}

	cases := map[string]struct {
		mutate func(*domain.PlanInput)
		reason domain.RejectCode
	}{
		"not declared": {func(*domain.PlanInput) {}, domain.RejectCapabilityNotDeclared},
		"not confirmed": {func(in *domain.PlanInput) {
			in.Targets[0].Declared = append(in.Targets[0].Declared, domain.CapGPUCompute)
		}, domain.RejectCapabilityNotConfirmed},
		"not allowed": {func(in *domain.PlanInput) {
			in.Targets[0].Declared = append(in.Targets[0].Declared, domain.CapGPUCompute)
			in.Targets[0].Report.Features = append(in.Targets[0].Report.Features, domain.CapGPUCompute)
		}, domain.RejectCapabilityNotAllowed},
		"stale report": {func(in *domain.PlanInput) { in.Targets[0].Report.ValidUntil = t0 }, domain.RejectReportStale},
		"full target":  {func(in *domain.PlanInput) { in.Targets[0].Active = 2 }, domain.RejectCapacityExhausted},
		"disabled":     {func(in *domain.PlanInput) { in.Targets[0].Target.Enabled = false }, domain.RejectTargetDisabled},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			in := planInput()
			in.Template.Variants = in.Template.Variants[1:]

			if name != "stale report" && name != "full target" && name != "disabled" {
				in.Request.RequiredCapabilities = need
			}

			tc.mutate(&in)

			p, err := domain.DecidePlan(in)
			if !errors.Is(err, domain.ErrNoMatchingVariant) {
				t.Fatalf("err = %v", err)
			}

			if !rejectedWith(p.Rejected, "fake-inline", tc.reason) {
				t.Fatalf("rejected = %+v, want %s", p.Rejected, tc.reason)
			}
		})
	}
}

func TestDecidePlan_RequestCannotWidenAnything(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*domain.PlanInput){
		"unexposed parameter": func(in *domain.PlanInput) { in.Request.Parameters = map[string]string{"hostId": "x"} },
		"value not allowed":   func(in *domain.PlanInput) { in.Request.Parameters = map[string]string{"size": "huge"} },
		"ttl above class":     func(in *domain.PlanInput) { in.Request.TTL = 48 * time.Hour },
		"unknown credential":  func(in *domain.PlanInput) { in.Request.CredentialNames = []string{"prod-db"} },
		"intent not allowed":  func(in *domain.PlanInput) { in.Template.NetworkIntents = []string{"github-read"} },
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			in := planInput()
			mutate(&in)

			if _, err := domain.DecidePlan(in); !errors.Is(err, domain.ErrPolicyDenied) && !errors.Is(err, domain.ErrParameterNotExposed) {
				t.Fatalf("err = %v, want a policy refusal", err)
			}
		})
	}
}

func TestDecidePlan_PinnedTargetAndStableOrder(t *testing.T) {
	t.Parallel()

	in := planInput()
	second := in.Targets[0]
	second.Target.ID = "a-first"
	second.Report.TargetID = "a-first"
	in.Targets = append(in.Targets, second)

	p, err := domain.DecidePlan(in)
	if err != nil || p.TargetID != "a-first" {
		t.Fatalf("tie: target %q err %v, want the lowest id", p.TargetID, err)
	}

	in.Request.TargetID = testTarget

	p, err = domain.DecidePlan(in)
	if err != nil || p.TargetID != testTarget {
		t.Fatalf("pinned: target %q err %v", p.TargetID, err)
	}

	in.Request.TargetID = "nowhere"
	if _, err := domain.DecidePlan(in); !errors.Is(err, domain.ErrNoMatchingVariant) {
		t.Fatalf("unknown pinned target: err = %v", err)
	}
}

func TestDecidePlan_ReportCannotWidenOperatorMaxResources(t *testing.T) {
	t.Parallel()

	in := planInput()
	in.Template.Variants = in.Template.Variants[1:] // inline variant with 1000m CPU
	in.Targets[0].Target.Limits.MaxResources = domain.Resources{CPUMillicores: 2000}
	in.Targets[0].Report.Constraints.MaxResources = &domain.Resources{CPUMillicores: 8000}
	in.Request.Resources = &domain.Resources{CPUMillicores: 4000}

	p, err := domain.DecidePlan(in)
	if !errors.Is(err, domain.ErrNoMatchingVariant) {
		t.Fatalf("report widened operator limit: err=%v plan=%+v", err, p)
	}

	if !rejectedWith(p.Rejected, "fake-inline", domain.RejectResourcesAboveLimit) {
		t.Fatalf("rejected = %+v, want %s", p.Rejected, domain.RejectResourcesAboveLimit)
	}

	// Report MAY narrow below operator limit.
	in.Targets[0].Report.Constraints.MaxResources = &domain.Resources{CPUMillicores: 1500}
	in.Request.Resources = &domain.Resources{CPUMillicores: 1800}

	p, err = domain.DecidePlan(in)
	if !errors.Is(err, domain.ErrNoMatchingVariant) || !rejectedWith(p.Rejected, "fake-inline", domain.RejectResourcesAboveLimit) {
		t.Fatalf("report narrowing failed: err=%v rejected=%+v", err, p.Rejected)
	}
}

func TestDecidePlan_RejectsNegativeResources(t *testing.T) {
	t.Parallel()

	cases := map[string]domain.Resources{
		"cpu":    {CPUMillicores: -1},
		"memory": {MemoryBytes: -1024},
		"disk":   {DiskBytes: -1024},
		"gpu":    {GPUCount: -1},
	}

	for name, res := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			in := planInput()
			in.Template.Variants = in.Template.Variants[1:]
			r := res
			in.Request.Resources = &r

			if _, err := domain.DecidePlan(in); !errors.Is(err, domain.ErrInvalid) {
				t.Fatalf("negative %s err = %v, want ErrInvalid", name, err)
			}
		})
	}
}

func rejectedWith(rs []domain.RejectedVariant, variant string, code domain.RejectCode) bool {
	for _, r := range rs {
		if r.VariantID == variant && r.Code == code {
			return true
		}
	}

	return false
}
