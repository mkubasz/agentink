package runbackup

import (
	"crypto/rand"
	"time"

	"github.com/oklog/ulid/v2"
)

// SystemIDs is the production domain.IDSource: ULIDs and random set suffixes from crypto/rand.
type SystemIDs struct{}

// RunID implements domain.IDSource.
func (SystemIDs) RunID(now time.Time) string {
	return ulid.MustNew(ulid.Timestamp(now), rand.Reader).String()
}

// Suffix implements domain.IDSource.
func (SystemIDs) Suffix() [3]byte {
	var b [3]byte

	_, _ = rand.Read(b[:]) // crypto/rand.Read never fails on a supported platform

	return b
}

// SystemClock is the wall clock.
type SystemClock struct{}

// Now implements domain.Clock.
func (SystemClock) Now() time.Time { return time.Now().UTC() }
