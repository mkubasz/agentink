// Package resumesandbox is the slice behind POST /v1/sandboxes/{id}/actions/resume: it
// resumes a suspended sandbox (memory.suspendResume). It only commits the intent; the controller changes the engine
// (INK-50, ADR 0035).
package resumesandbox

// Command asks to resume one sandbox.
type Command struct {
	SandboxID      string
	IfMatch        uint64 // the resourceVersion from the ETag; required
	IdempotencyKey string
	CorrelationID  string
}

// Scope is the idempotency scope of the request.
func Scope(sandboxID string) string { return "POST /v1/sandboxes/" + sandboxID + "/actions/resume" }
