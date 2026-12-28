package migrate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// WorldRules tells DeriveWorld which event selects a world and how its value is read, so this
// platform package does not import the worlds context (INK-69 Q13).
type WorldRules struct {
	// EventType is the world-selection event, today "WorldSelected" (worlds/domain).
	EventType string
	// Normalize maps a stored value to a defined world id; false means it names no world.
	Normalize func(raw string) (string, bool)
}

// World is the derived world of the default profile and where it came from.
type World struct {
	ID string
	// FromLog is true when a selection event decided it, false when the fallback did.
	FromLog bool
	EventID string
	At      time.Time
	// Skipped counts selection events whose payload was unreadable or named an unknown world.
	Skipped int
}

// DeriveWorld returns the world of the last selection event of the old hub log (Q13 = A), the
// same rule worlds.Selection applies: the latest event time wins, a tie goes to the later line,
// and an invalid event is skipped. With no usable event the fallback is returned.
func DeriveWorld(events []eventlog.Envelope, rules WorldRules, fallback string) World {
	out := World{ID: fallback}

	for _, e := range events {
		if e.Type != rules.EventType {
			continue
		}

		var d struct {
			World string `json:"world"`
		}

		id, ok := "", false

		if json.Unmarshal(e.Data, &d) == nil && d.World != "" && rules.Normalize != nil {
			id, ok = rules.Normalize(d.World)
		}

		if !ok {
			out.Skipped++

			continue
		}

		if out.FromLog && e.At.Before(out.At) {
			continue
		}

		out.ID, out.FromLog, out.EventID, out.At = id, true, e.ID, e.At
	}

	return out
}

// ErrHubLogNotFile says the hub log is not a regular file (a link or a directory); it is never followed.
var ErrHubLogNotFile = errors.New("migrate: hub log is not a regular file")

// WorldFromLog reads the hub project's log at path and derives the world. A missing log gives the
// fallback; a log that is a link or not a file is refused; a corrupt log is an error, because
// nothing may be guessed from it. The file is only read.
func WorldFromLog(path string, rules WorldRules, fallback string) (World, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return World{ID: fallback}, nil
	}

	if err != nil {
		return World{}, fmt.Errorf("migrate: stat hub log: %w", err)
	}

	if !info.Mode().IsRegular() {
		return World{}, fmt.Errorf("%w: %s", ErrHubLogNotFile, path)
	}

	var events []eventlog.Envelope

	if _, err := eventlog.Read(path, func(e eventlog.Envelope) error {
		events = append(events, e)

		return nil
	}); err != nil {
		return World{}, fmt.Errorf("migrate: read hub log: %w", err)
	}

	return DeriveWorld(events, rules, fallback), nil
}
