package gateway

import (
	"os"
	"testing"
	"time"
)

// Patience is how long a test waits for a state it expects; the time limits of the package get the
// same, so that a slow machine never decides a test.
const Patience = time.Minute

func TestMain(m *testing.M) {
	hubCheckTimeout, arrivalTimeout = Patience, Patience

	os.Exit(m.Run())
}

// MaxTokenChecks is how many token checks run at once.
const MaxTokenChecks = maxTokenChecks

// MaxSessions is how many sessions the gateway keeps.
const MaxSessions = maxSessions

// StartTimers gives the test the expiry callback of each session instead of a timer.
func StartTimers(o *Options, started func(expire func())) {
	o.after = func(_ time.Duration, f func()) func() bool {
		started(f)

		return func() bool { return true }
	}
}

// SessionEnd is when a session that starts now ends.
func SessionEnd(now func() time.Time) time.Time {
	s := newSessions(now)
	id := s.add("token")

	defer s.drop(id)

	return s.byID[id].expires
}
