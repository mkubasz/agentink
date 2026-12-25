// Package getsandbox is the slice behind GET /v1/sandboxes/{id} and
// GET /v1/operations/{id}: read the stored record and answer with the API
// view and its ETag (the resourceVersion). It never asks a driver (INK-50).
package getsandbox

// Query reads one sandbox.
type Query struct {
	SandboxID string
}

// OperationQuery reads one operation.
type OperationQuery struct {
	OperationID string
}
