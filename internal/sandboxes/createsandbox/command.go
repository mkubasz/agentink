// Package createsandbox is the slice behind POST /v1/sandboxes: plan again,
// then commit the intent, the reservation, the operation, the idempotency key
// and the pending event in one write. Nothing touches an engine here; the
// controller does that after the commit (INK-50, ADR 0035, 0037).
package createsandbox

import "github.com/mkubasz/agentink/internal/sandboxes/domain"

// Command asks for a new sandbox.
type Command struct {
	Request         domain.PlanRequest
	IdempotencyKey  string // the Idempotency-Key header; empty means not idempotent
	PlanFingerprint string // from a preview; a different plan now is PlanChanged
	CorrelationID   string
}

// Scope is the idempotency scope of the slice.
const Scope = "POST /v1/sandboxes"
