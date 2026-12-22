package domain

import (
	"maps"
	"slices"
)

// maxEpochs is how many starts of one machine the hub keeps a cursor for.
const maxEpochs = 1000

// Cursors hold, for each epoch of a machine, the highest number that the hub has
// settled. Every start of the machine's daemon makes a new epoch, so a machine or
// a hub restored from a copy never meets an old number with a new meaning.
type Cursors map[string]uint64

// Settled says whether the hub has answered for this number already.
func (c Cursors) Settled(epoch string, n uint64) bool { return n <= c[epoch] }

// Settle moves the cursor; numbers may have holes and never go back.
func (c Cursors) Settle(epoch string, n uint64) { c[epoch] = max(c[epoch], n) }

// Trim forgets the oldest epochs over the limit, but not the one in use: a clock
// that was set back makes a new epoch look like the oldest.
func (c Cursors) Trim(inUse string) {
	if len(c) <= maxEpochs {
		return
	}

	epochs := slices.DeleteFunc(slices.Sorted(maps.Keys(c)), func(e string) bool { return e == inUse })
	for _, epoch := range epochs[:len(c)-maxEpochs] {
		delete(c, epoch)
	}
}
