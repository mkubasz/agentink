// Package plansandbox is the slice behind POST /v1/sandbox-plans: resolve a
// request into a ResolvedPlan, with the rejected variants and their reasons,
// without allocating anything (INK-50, ADR 0035).
package plansandbox

import "github.com/mkubasz/agentink/internal/sandboxes/domain"

// Command asks for a plan preview.
type Command struct {
	Request domain.PlanRequest
}
