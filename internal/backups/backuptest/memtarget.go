// Package backuptest holds the test doubles and the shared conformance suite of the backups
// context: an in-memory Target, a fake Snapshotter, fixed clocks and ids, and the suite every
// Target adapter (local, SFTP, S3) must pass.
package backuptest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/backups/domain"
)

// MemTarget is an in-memory domain.Target. Fail makes selected calls fail, for the
// "one failing target never fails the others" rows.
type MemTarget struct {
	mu      sync.Mutex
	kind    domain.TargetKind
	objects map[string][]byte
	times   map[string]time.Time
	now     func() time.Time
	// FailPut, when set, is returned by Put for keys it accepts.
	FailPut func(key string) error
	// FailCheck, when set, is returned by Check.
	FailCheck error
}

// NewMemTarget makes an empty target of the given kind.
func NewMemTarget(kind domain.TargetKind) *MemTarget {
	return &MemTarget{kind: kind, objects: map[string][]byte{}, times: map[string]time.Time{}, now: time.Now}
}

// Kind implements domain.Target.
func (m *MemTarget) Kind() domain.TargetKind { return m.kind }

// Put implements domain.Target.
func (m *MemTarget) Put(_ context.Context, key string, r io.Reader) error {
	if err := domain.ValidKey(key); err != nil {
		return err //nolint:wrapcheck // the domain's own error
	}

	if m.FailPut != nil {
		if err := m.FailPut(key); err != nil {
			return err
		}
	}

	raw, err := io.ReadAll(r)
	if err != nil {
		return err //nolint:wrapcheck // a test double passes the reader's error through
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.objects[key] = raw
	m.times[key] = m.now()

	return nil
}

// Get implements domain.Target.
func (m *MemTarget) Get(_ context.Context, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	raw, ok := m.objects[key]
	if !ok {
		return nil, domain.ErrNotFound
	}

	return io.NopCloser(bytes.NewReader(slices.Clone(raw))), nil
}

// List implements domain.Target.
func (m *MemTarget) List(_ context.Context, prefix string) ([]domain.ObjectInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var out []domain.ObjectInfo

	for k, v := range m.objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, domain.ObjectInfo{Key: k, Size: int64(len(v)), ModTime: m.times[k]})
		}
	}

	slices.SortFunc(out, func(a, b domain.ObjectInfo) int { return strings.Compare(a.Key, b.Key) })

	return out, nil
}

// Delete implements domain.Target.
func (m *MemTarget) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.objects, key)
	delete(m.times, key)

	return nil
}

// Stat implements domain.Target.
func (m *MemTarget) Stat(_ context.Context, key string) (domain.ObjectInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	raw, ok := m.objects[key]
	if !ok {
		return domain.ObjectInfo{}, domain.ErrNotFound
	}

	return domain.ObjectInfo{Key: key, Size: int64(len(raw)), ModTime: m.times[key]}, nil
}

// Check implements domain.Target.
func (m *MemTarget) Check(context.Context) error { return m.FailCheck }

// Corrupt flips one byte of a stored object, for the tamper rows.
func (m *MemTarget) Corrupt(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	raw, ok := m.objects[key]
	if !ok || len(raw) == 0 {
		return errors.New("backuptest: nothing to corrupt at " + key)
	}

	raw[len(raw)/2] ^= 0xff

	return nil
}

// Keys lists every stored key, sorted.
func (m *MemTarget) Keys() []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]string, 0, len(m.objects))
	for k := range m.objects {
		out = append(out, k)
	}

	slices.Sort(out)

	return out
}

var _ domain.Target = (*MemTarget)(nil)
