// Package suspendsandbox is the slice behind POST /v1/sandboxes/{id}/actions/suspend: it
// suspends a ready sandbox with its memory (memory.suspendResume). It only commits the intent; the controller changes the engine
// (INK-50, ADR 0035).
package suspendsandbox

// Command asks to suspend one sandbox.
type Command struct {
	SandboxID      string
	IfMatch        uint64 // the resourceVersion from the ETag; required
	IdempotencyKey string
	CorrelationID  string
}

// Scope is the idempotency scope of the request.
func Scope(sandboxID string) string { return "POST /v1/sandboxes/" + sandboxID + "/actions/suspend" }
