package backuptest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/backups/domain"
)

// FixedClock is a domain.Clock that tells one settable time.
type FixedClock struct {
	mu sync.Mutex
	T  time.Time
}

// Now implements domain.Clock.
func (c *FixedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.T
}

// Advance moves the clock.
func (c *FixedClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.T = c.T.Add(d)
}

// SeqIDs is a domain.IDSource with a counter, so every id differs and is predictable.
type SeqIDs struct {
	mu sync.Mutex
	n  byte
}

// RunID implements domain.IDSource with a valid ULID text.
func (s *SeqIDs) RunID(time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.n++

	return "01ARZ3NDEKTSV4RRFFQ69G5F" + string(rune('A'+s.n%26)) + "V"
}

// Suffix implements domain.IDSource.
func (s *SeqIDs) Suffix() [3]byte {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.n++

	return [3]byte{s.n, 0xa0, 0x0b}
}

// FakeSnapshotter returns fixed parts.
type FakeSnapshotter struct {
	Files    map[string]string // logical path to plain content
	Profiles []domain.ProfileEntry
	Err      error
	Closed   int
}

// Snapshot implements domain.Snapshotter.
func (f *FakeSnapshotter) Snapshot(context.Context, domain.SnapshotRequest) (*domain.Snapshot, error) {
	if f.Err != nil {
		return nil, f.Err
	}

	parts := make([]domain.StagedPart, 0, len(f.Files))

	for path, content := range f.Files {
		kind := domain.PartFile
		if path == "instance/backup.yaml" {
			kind = domain.PartSettings
		}

		parts = append(parts, domain.StagedPart{
			Path: path, Kind: kind, Mode: fs.FileMode(0o600),
			Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader([]byte(content))), nil },
		})
	}

	return &domain.Snapshot{Parts: parts, Profiles: f.Profiles, DuckDBVersion: "v-test", Cleanup: func() error { f.Closed++; return nil }}, nil
}

// XORSealer is a toy domain.Sealer for domain-level tests that need no real cipher. The
// production sealer is internal/platform/ageseal.
type XORSealer struct{ ID string }

// KeyID implements domain.Sealer.
func (s XORSealer) KeyID() string { return s.ID }

type xorWriter struct{ w io.Writer }

func (x xorWriter) Write(p []byte) (int, error) {
	buf := make([]byte, len(p))
	for i, b := range p {
		buf[i] = b ^ 0x5a
	}

	return x.w.Write(buf)
}

func (xorWriter) Close() error { return nil }

type xorReader struct{ r io.Reader }

func (x xorReader) Read(p []byte) (int, error) {
	n, err := x.r.Read(p)
	for i := range n {
		p[i] ^= 0x5a
	}

	return n, err
}

// Seal implements domain.Sealer.
func (XORSealer) Seal(dst io.Writer) (io.WriteCloser, error) { return xorWriter{dst}, nil }

// Open implements domain.Sealer.
func (XORSealer) Open(src io.Reader) (io.Reader, error) { return xorReader{src}, nil }

// ErrBoom is a generic failure for fakes.
var ErrBoom = errors.New("backuptest: boom")
