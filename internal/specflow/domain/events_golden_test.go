package domain_test

import (
	"testing"

	"github.com/mkubasz/agentink/internal/platform/eventgolden"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

func TestGolden_SpecChanged(t *testing.T) {
	t.Parallel()

	eventgolden.Check(t, "events/specflow/v1/spec-changed", "spec-changed", domain.SpecChangedData{
		SpecID: "INK-53", Title: "Modular hub", Path: "docs/specs/INK-53.md", Vault: "Manager/INK-53",
		Step: "developer", Status: "doing", Column: "Developer", WorkflowID: "spec-flow", Terminal: true,
		Branch: "ink-53", Updated: "2026-12-26", SpecHash: "abc123", Note: "phase 5", Action: "move", Origin: domain.OriginFlow,
	})
}
