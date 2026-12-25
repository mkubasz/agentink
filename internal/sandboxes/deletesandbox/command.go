// Package deletesandbox is the slice behind DELETE /v1/sandboxes/{id}: Delete
// wins over every earlier intent, the reservation stays held until the
// controller confirms the engine has no trace of the sandbox (INK-50, ADR 0035).
package deletesandbox

// Command asks to delete one sandbox.
type Command struct {
	SandboxID      string
	IfMatch        uint64 // required
	IdempotencyKey string
	CorrelationID  string
}

// Scope is the idempotency scope of the request.
func Scope(sandboxID string) string { return "DELETE /v1/sandboxes/" + sandboxID }
