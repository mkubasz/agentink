package eventlog

import (
	"errors"
	"fmt"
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
	steps map[upcastKey]Upcaster
}

// Register adds the step from version from to from+1 for eventType. Versions
// start at 1 and a step may be registered once.
func (u *Upcasters) Register(eventType string, from int, fn Upcaster) error {
	if eventType == "" || from < 1 || fn == nil {
		return fmt.Errorf("eventlog: bad upcaster for %q from %d", eventType, from)
	}

	if u.steps == nil {
		u.steps = map[upcastKey]Upcaster{}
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
	v := 1
	if u == nil {
		return v
	}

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
	if err := u.Check(e); err != nil {
		return e, err
	}

	for v := e.Version(); u != nil; v++ {
		fn, ok := u.steps[upcastKey{e.Type, v}]
		if !ok {
			return e, nil
		}

		next, err := fn(e)
		if err != nil {
			return e, fmt.Errorf("eventlog: upcast %s (%s) v%d: %w", e.ID, e.Type, v, err)
		}

		next.SchemaVersion = v + 1
		e = next
	}

	return e, nil
}
