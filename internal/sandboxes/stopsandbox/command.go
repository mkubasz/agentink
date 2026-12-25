// Package stopsandbox is the slice behind POST /v1/sandboxes/{id}/actions/stop: it
// stops a ready sandbox and keeps its workspace (power.stopStart); without the extension it is UnsupportedCapability (422) and the sandbox stays active. It only commits the intent; the controller changes the engine
// (INK-50, ADR 0035).
package stopsandbox

// Command asks to stop one sandbox.
type Command struct {
	SandboxID      string
	IfMatch        uint64 // the resourceVersion from the ETag; required
	IdempotencyKey string
	CorrelationID  string
}

// Scope is the idempotency scope of the request.
func Scope(sandboxID string) string { return "POST /v1/sandboxes/" + sandboxID + "/actions/stop" }
