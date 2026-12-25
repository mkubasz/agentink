package domain_test

import (
	"encoding/json"
	"testing"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

// The Go types are written by hand and proven against the schemas (ADR 0008).

func TestWire_ViewPlanOperationAndEventsMatchTheContracts(t *testing.T) {
	t.Parallel()

	s, op := ready(t, domain.CapFilesTransfer)

	mustValidate(t, "sandboxes/http/v1/sandbox", domain.View(s))
	mustValidate(t, "sandboxes/http/v1/resolved-plan", s.Plan)
	mustValidate(t, "sandboxes/http/v1/operation", op)
	mustValidate(t, "sandboxes/http/v1/sandbox-list", domain.ListView{Items: []domain.SandboxView{domain.View(s)}})

	d, err := domain.DecideDelete(s, domain.DeleteCommand{OperationID: opNext, Previous: &op, Now: t0})
	if err != nil {
		t.Fatal(err)
	}

	_, stamped := domain.Evolve(s, d.Events)
	for _, e := range append(eventsOf(s), stamped...) {
		env, public := domain.Envelope(e)
		if !public {
			continue
		}

		mustValidate(t, "sandboxes/events/v1/envelope", env)
	}
}

func TestWire_ProblemMatchesTheContract(t *testing.T) {
	t.Parallel()

	_, err := domain.DecidePlan(domain.PlanInput{})
	mustValidate(t, "sandboxes/http/v1/problem", domain.ProblemFor(err, "corr-1"))
}

func mustValidate(t *testing.T, name string, v any) {
	t.Helper()

	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}

	if err := contracts.Validate(name, raw); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, raw)
	}
}
