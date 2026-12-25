// Package renewsandbox is the slice behind POST /v1/sandboxes/{id}/actions/renew: it
// moves expiresAt to now plus the requested lifetime, within the plan's limit; stop and suspend never pause the clock. It only commits the intent; the controller changes the engine
// (INK-50, ADR 0035).
package renewsandbox

import "time"

// Command asks to renew one sandbox.
type Command struct {
	SandboxID      string
	IfMatch        uint64 // the resourceVersion from the ETag; required
	IdempotencyKey string
	CorrelationID  string
	TTL            time.Duration // the new lifetime from now
}

// Scope is the idempotency scope of the request.
func Scope(sandboxID string) string { return "POST /v1/sandboxes/" + sandboxID + "/actions/renew" }
