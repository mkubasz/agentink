// Package startsandbox is the slice behind POST /v1/sandboxes/{id}/actions/start: it
// starts a stopped sandbox again (power.stopStart); a new runtime lifetime begins. It only commits the intent; the controller changes the engine
// (INK-50, ADR 0035).
package startsandbox

// Command asks to start one sandbox.
type Command struct {
	SandboxID      string
	IfMatch        uint64 // the resourceVersion from the ETag; required
	IdempotencyKey string
	CorrelationID  string
}

// Scope is the idempotency scope of the request.
func Scope(sandboxID string) string { return "POST /v1/sandboxes/" + sandboxID + "/actions/start" }
