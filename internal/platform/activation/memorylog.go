package activation

import (
	"context"
	"slices"
	"sync"
)

// MemoryLog is a [Log] kept in memory, for tests and for an identity that has
// no file yet.
type MemoryLog struct {
	mu     sync.Mutex
	events []Event
}

// NewMemoryLog returns an empty MemoryLog.
func NewMemoryLog() *MemoryLog { return &MemoryLog{} }

// Append adds events at the end.
func (m *MemoryLog) Append(_ context.Context, events []Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.events = append(m.events, events...)

	return nil
}

// ReadAfter returns the events after afterID, or all of them when it is empty.
func (m *MemoryLog) ReadAfter(_ context.Context, afterID string) ([]Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if afterID == "" {
		return slices.Clone(m.events), nil
	}

	for i, ev := range m.events {
		if ev.ID == afterID {
			return slices.Clone(m.events[i+1:]), nil
		}
	}

	return nil, ErrCursorUnknown
}

// Len is the number of events.
func (m *MemoryLog) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()

	return len(m.events)
}

// All returns a copy of every event.
func (m *MemoryLog) All() []Event {
	m.mu.Lock()
	defer m.mu.Unlock()

	return slices.Clone(m.events)
}
