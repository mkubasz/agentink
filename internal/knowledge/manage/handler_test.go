package manage

import (
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	testProjAlpha = "alpha"
	testProjBeta  = "beta"
)

func newProjectScopedHandler() *Handler {
	specs := map[string][]api.SpecSummary{
		testProjAlpha: {{Project: testProjAlpha, ID: "SPEC-1", Title: "Alpha Spec"}},
		testProjBeta:  {{Project: testProjBeta, ID: "SPEC-2", Title: "Beta Only Spec"}},
	}
	plans := map[string][]api.PlanView{
		testProjAlpha: {{Project: testProjAlpha, ID: "plan-a", Title: "Alpha Plan"}},
		testProjBeta:  {{Project: testProjBeta, ID: "plan-b", Title: "Beta Only Plan"}},
	}

	return New(Options{
		ListSpecs: func(project string) []api.SpecSummary {
			if project != "" {
				return specs[project]
			}

			return append(append([]api.SpecSummary(nil), specs[testProjAlpha]...), specs[testProjBeta]...)
		},
		ListPlans: func(project string) []api.PlanView {
			if project != "" {
				return plans[project]
			}

			return append(append([]api.PlanView(nil), plans[testProjAlpha]...), plans[testProjBeta]...)
		},
	})
}

func TestFindSpec_IsolatedToProject(t *testing.T) {
	t.Parallel()

	h := newProjectScopedHandler()

	if got, ok := h.findSpec(testProjAlpha, "SPEC-1"); !ok || got.Project != testProjAlpha {
		t.Fatalf("findSpec(alpha, SPEC-1) = (%+v, %v), want alpha/SPEC-1", got, ok)
	}

	if got, ok := h.findSpec(testProjAlpha, "SPEC-2"); ok {
		t.Fatalf("findSpec(alpha, SPEC-2) leaked spec from another project: %+v", got)
	}

	if got, ok := h.findSpec("", "SPEC-2"); !ok || got.Project != testProjBeta {
		t.Fatalf("findSpec('', SPEC-2) = (%+v, %v), want beta/SPEC-2", got, ok)
	}
}

func TestFindPlan_IsolatedToProject(t *testing.T) {
	t.Parallel()

	h := newProjectScopedHandler()

	if got, ok := h.findPlan(testProjAlpha, "plan-a"); !ok || got.Project != testProjAlpha {
		t.Fatalf("findPlan(alpha, plan-a) = (%+v, %v), want alpha/plan-a", got, ok)
	}

	if got, ok := h.findPlan(testProjAlpha, "plan-b"); ok {
		t.Fatalf("findPlan(alpha, plan-b) leaked plan from another project: %+v", got)
	}

	if got, ok := h.findPlan("", "plan-b"); !ok || got.Project != testProjBeta {
		t.Fatalf("findPlan('', plan-b) = (%+v, %v), want beta/plan-b", got, ok)
	}
}
