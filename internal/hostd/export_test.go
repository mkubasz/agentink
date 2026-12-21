package hostd

import (
	"context"
	"time"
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

// QueueBranchWork puts n jobs into the branches' queue, behind what waits, that
// each take each or until they are cut: hooks behind a slow git.
func (d *Daemon) QueueBranchWork(n int, each time.Duration) {
	b := d.branches

	for {
		b.queueMu.Lock()
		follows := b.follows
		b.queueMu.Unlock()

		if follows {
			break
		}

		time.Sleep(time.Millisecond)
	}

	for range n {
		b.later(context.Background(), func(ctx context.Context) {
			select {
			case <-ctx.Done():
			case <-time.After(each):
			}
		}, false)
	}
}
