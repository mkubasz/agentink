package domain

import (
	"slices"
	"time"

	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// How long a command waits for a machine that has not received it. What somebody
// typed, or a file they are looking at, is worth nothing a minute later; the rest
// waits for as long as it takes.
const (
	liveCommandLife = time.Minute
	launchLife      = 10 * time.Minute
)

// Queued is a command that the machine has not settled.
type Queued struct {
	At      time.Time
	Command *hostpb.Command

	place uint64 // in this process's queue
}

// Queue holds one machine's commands in the order they were made. The machine
// runs each once, so all of them can be sent again after every break.
type Queue struct {
	waiting []Queued
	last    uint64
}

// Add puts a command at the end.
func (q *Queue) Add(c Queued) {
	q.last++
	c.place = q.last
	q.waiting = append(q.waiting, c)
}

// LastID is the id of the newest command that waits, or empty. The next command's
// id has to sort behind it: after a restart the queue is read in the order of ids.
func (q *Queue) LastID() string {
	if len(q.waiting) == 0 {
		return ""
	}

	return q.waiting[len(q.waiting)-1].Command.GetId()
}

// Find returns the command with this id.
func (q *Queue) Find(id string) (Queued, bool) {
	i := q.index(id)
	if i < 0 {
		return Queued{}, false
	}

	return q.waiting[i], true
}

// Remove drops a settled command.
func (q *Queue) Remove(id string) {
	if i := q.index(id); i >= 0 {
		q.waiting = slices.Delete(q.waiting, i, i+1)
	}
}

// After returns the commands behind a place, and the place of the last one. The
// whole queue is behind place 0.
func (q *Queue) After(place uint64) ([]Queued, uint64) {
	return filter(q.waiting, func(c Queued) bool { return c.place > place }), q.last
}

// Overdue returns the commands that came too late for a machine which says, by
// the highest number of each epoch, what it has received. One that it received
// is never overdue: the machine will tell how it ended.
func (q *Queue) Overdue(received Cursors, now time.Time) []Queued {
	return filter(q.waiting, func(c Queued) bool {
		life, mortal := lifeOf(c.Command)
		seq := c.Command.GetSeq()

		return mortal && now.Sub(c.At) > life && !received.Settled(seq.GetEpoch(), seq.GetN())
	})
}

func lifeOf(c *hostpb.Command) (life time.Duration, mortal bool) {
	switch c.GetBody().(type) {
	case *hostpb.Command_Input, *hostpb.Command_GetFile:
		return liveCommandLife, true
	case *hostpb.Command_Launch:
		return launchLife, true
	default:
		return 0, false
	}
}

func (q *Queue) index(id string) int {
	return slices.IndexFunc(q.waiting, func(c Queued) bool { return c.Command.GetId() == id })
}

func filter(in []Queued, keep func(Queued) bool) []Queued {
	var out []Queued

	for _, c := range in {
		if keep(c) {
			out = append(out, c)
		}
	}

	return out
}
