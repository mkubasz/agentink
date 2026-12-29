package eventlog

import (
	"errors"
	"fmt"
	"sync"
)

// ErrUnknownVersion is returned for an envelope whose schema_version is newer
// than this binary understands. The log is left as it is (ADR 0053).
var ErrUnknownVersion = errors.New("eventlog: unknown newer schema_version")

// VersionError names the first envelope a binary cannot read.
type VersionError struct {
	ID      string
	Type    string
	Version int
	Known   int
	Path    string
}

func (v *VersionError) Error() string {
	where := ""
	if v.Path != "" {
		where = " in " + v.Path
	}

	return fmt.Sprintf("eventlog: event %s (%s)%s has schema_version %d but this binary reads up to %d; upgrade agentinkd, the log was not modified",
		v.ID, v.Type, where, v.Version, v.Known)
}

// Is makes errors.Is(err, ErrUnknownVersion) true.
func (v *VersionError) Is(target error) bool { return target == ErrUnknownVersion }

// Upcaster is a pure function from version n of an event to version n+1. It
// returns the envelope with its Data rewritten; the registry sets the version.
type Upcaster func(Envelope) (Envelope, error)

type upcastKey struct {
	eventType string
	from      int
}

// Upcasters maps (event type, version n) to the step that produces n+1. The
// zero value is ready to use; a type without steps stays at version 1.
type Upcasters struct {
	mu    sync.RWMutex
	steps map[upcastKey]Upcaster
}

// Register adds the step from version from to from+1 for eventType. Versions
// start at 1, must be registered contiguously (from-1 must exist for from > 1),
// and each step may be registered once.
func (u *Upcasters) Register(eventType string, from int, fn Upcaster) error {
	if eventType == "" || from < 1 || fn == nil {
		return fmt.Errorf("eventlog: bad upcaster for %q from %d", eventType, from)
	}

	u.mu.Lock()
	defer u.mu.Unlock()

	if u.steps == nil {
		u.steps = map[upcastKey]Upcaster{}
	}

	if from > 1 {
		if _, ok := u.steps[upcastKey{eventType, from - 1}]; !ok {
			return fmt.Errorf("eventlog: upcaster for %s v%d missing prior step v%d", eventType, from, from-1)
		}
	}

	k := upcastKey{eventType, from}
	if _, dup := u.steps[k]; dup {
		return fmt.Errorf("eventlog: upcaster for %s v%d registered twice", eventType, from)
	}

	u.steps[k] = fn

	return nil
}

// Current is the newest version this registry can produce for eventType.
func (u *Upcasters) Current(eventType string) int {
	if u == nil {
		return 1
	}

	u.mu.RLock()
	defer u.mu.RUnlock()

	return u.currentLocked(eventType)
}

func (u *Upcasters) currentLocked(eventType string) int {
	v := 1

	for {
		if _, ok := u.steps[upcastKey{eventType, v}]; !ok {
			return v
		}

		v++
	}
}

// Check reports a *VersionError when e is newer than the registry knows.
func (u *Upcasters) Check(e Envelope) error {
	if known := u.Current(e.Type); e.Version() > known {
		return &VersionError{ID: e.ID, Type: e.Type, Version: e.Version(), Known: known}
	}

	return nil
}

// Upcast brings e to the current version, one step at a time. An envelope that
// is already current is returned unchanged (an absent version stays absent).
func (u *Upcasters) Upcast(e Envelope) (Envelope, error) {
	if u == nil {
		if e.Version() > 1 {
			return e, &VersionError{ID: e.ID, Type: e.Type, Version: e.Version(), Known: 1}
		}

		return e, nil
	}

	u.mu.RLock()

	known := u.currentLocked(e.Type)
	if e.Version() > known {
		u.mu.RUnlock()

		return e, &VersionError{ID: e.ID, Type: e.Type, Version: e.Version(), Known: known}
	}

	var chain []Upcaster
	for v := e.Version(); v < known; v++ {
		chain = append(chain, u.steps[upcastKey{e.Type, v}])
	}

	u.mu.RUnlock()

	for i, fn := range chain {
		from := e.Version()

		next, err := fn(e)
		if err != nil {
			return e, fmt.Errorf("eventlog: upcast %s (%s) v%d: %w", e.ID, e.Type, from, err)
		}

		next.SchemaVersion = e.Version() + 1
		if i == 0 && e.SchemaVersion == 0 {
			next.SchemaVersion = 2
		}

		e = next
	}

	return e, nil
}
