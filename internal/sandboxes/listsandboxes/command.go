// Package listsandboxes is the slice behind GET /v1/sandboxes: the stored
// records, filtered by owner and phase, ordered by id, with a cursor (INK-50).
package listsandboxes

import "github.com/mkubasz/agentink/internal/sandboxes/domain"

// Query lists sandboxes.
type Query struct {
	Owner  string
	Phase  domain.Phase
	Limit  int
	Cursor string
}
