package daemon

import (
	"context"
)

// HoldBranches keeps the branches' lock, as a long git of a sweep does, until
// the returned func.
func (d *Daemon) HoldBranches() func() {
	d.branches.mu.Lock()

	return d.branches.mu.Unlock
}

// Closed tells the daemon what the hub says of specs closed on the Mac.
func (d *Daemon) Closed(ctx context.Context, project string, ids ...string) {
	d.branches.closed(ctx, project, ids)
}
