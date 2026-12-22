package eventlog

import (
	"crypto/rand"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
)

var (
	idMu      sync.Mutex
	idEntropy = ulid.Monotonic(rand.Reader, 0)
)

// NewID returns a new ULID: 26 uppercase Crockford base32 characters,
// time-ordered, monotonic within a millisecond (ADR 0005).
func NewID(now time.Time) string {
	idMu.Lock()
	defer idMu.Unlock()

	return ulid.MustNew(ulid.Timestamp(now), idEntropy).String()
}

// NewIDAfter returns a new ULID that sorts behind prev, also when the clock was
// set back since prev was made.
func NewIDAfter(prev string, now time.Time) string {
	if id := NewID(now); id > prev {
		return id
	}

	last, err := ulid.ParseStrict(prev)
	if err != nil {
		return NewID(now)
	}

	return NewID(ulid.Time(last.Time()).Add(time.Millisecond))
}

// ValidID says whether id is a ULID as NewID writes it.
func ValidID(id string) bool {
	parsed, err := ulid.ParseStrict(id)

	return err == nil && parsed.String() == id
}
