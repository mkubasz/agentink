package domain

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"
)

// ErrNotFound says a target has no such object.
var ErrNotFound = errors.New("backups: object not found")

// ObjectInfo describes one object on a target.
type ObjectInfo struct {
	Key     string
	Size    int64
	ModTime time.Time
}

// Target is where sets are stored: a local directory, an SFTP server or an S3 bucket. Keys are
// slash-separated and relative ("<set>/instance/steward.json.age"); an adapter keeps them inside
// its root.
type Target interface {
	// Kind is the kind of this target.
	Kind() TargetKind
	// Put stores the object whole or not at all (a temporary name, then a rename or a complete upload).
	Put(ctx context.Context, key string, r io.Reader) error
	// Get opens an object, or reports ErrNotFound.
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	// List returns every object whose key starts with prefix (a directory-like prefix ending in "/", or empty for all).
	List(ctx context.Context, prefix string) ([]ObjectInfo, error)
	// Delete removes an object; a missing object is not an error.
	Delete(ctx context.Context, key string) error
	// Stat describes one object, or reports ErrNotFound.
	Stat(ctx context.Context, key string) (ObjectInfo, error)
	// Check proves the target is reachable and writable without leaving anything behind.
	Check(ctx context.Context) error
}

// Sealer encrypts and decrypts the parts of a set (always on, Q3 = C).
type Sealer interface {
	// WrappedKey is what the manifest records as cipher.wrapped_key: empty when the key is an age identity.
	WrappedKey() string
	// Seal wraps dst: bytes written to the result are stored encrypted in dst after Close.
	Seal(dst io.Writer) (io.WriteCloser, error)
	// Open reads plain bytes from an encrypted src.
	Open(src io.Reader) (io.Reader, error)
}

// StagedPart is one object a snapshot offers: its logical path and kind and a way to read its
// plain bytes. Open may be called once.
type StagedPart struct {
	Path string
	Kind PartKind
	Mode fs.FileMode
	Open func() (io.ReadCloser, error)
}

// Snapshot is what a Snapshotter produced: the parts, one entry per profile with the state of its
// index export, and the DuckDB version. Close removes any temporary files.
type Snapshot struct {
	Parts         []StagedPart
	Profiles      []ProfileEntry
	DuckDBVersion string
	Cleanup       func() error
}

// Close releases the snapshot's temporary files.
func (s *Snapshot) Close() error {
	if s == nil || s.Cleanup == nil {
		return nil
	}

	return s.Cleanup()
}

// SnapshotRequest asks a Snapshotter for the parts of one set.
type SnapshotRequest struct {
	SetID SetID
	// StageDir is a directory the snapshotter may write temporary files into (the index export).
	StageDir string
}

// Snapshotter reads the durable files and exports every profile's index under the index's own
// mutex. A failed export is recorded as the profile's IndexFailed and never fails the snapshot.
type Snapshotter interface {
	Snapshot(ctx context.Context, req SnapshotRequest) (*Snapshot, error)
}

// Clock tells the time; tests set it.
type Clock interface{ Now() time.Time }

// IDSource makes the random parts of identifiers; tests make them fixed.
type IDSource interface {
	// RunID is a new ULID text for a run.
	RunID(now time.Time) string
	// Suffix is the three random bytes of a set id.
	Suffix() [3]byte
}

// ErrBadKey says an object key is not a clean relative slash path.
var ErrBadKey = errors.New("backups: invalid object key")

// ValidKey checks a key every adapter must accept: relative, slash-separated, no empty, "." or
// ".." element, no backslash or NUL. An adapter calls it on every key, so a crafted manifest path
// can never leave the target's root.
func ValidKey(key string) error {
	if key == "" || strings.ContainsAny(key, "\\\x00") {
		return fmt.Errorf("%w: %q", ErrBadKey, key)
	}

	for _, el := range strings.Split(key, "/") {
		if el == "" || el == "." || el == ".." {
			return fmt.Errorf("%w: %q", ErrBadKey, key)
		}
	}

	return nil
}
