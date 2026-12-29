// Package domain holds the world selection of the hub: which one of the defined
// worlds is active. Exactly one is active at any time (ADR 0029, INK-19).
package domain

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// EventWorldSelected is emitted when the owner picks a world.
const EventWorldSelected = "WorldSelected"

// HubProject is the pseudo project that owns hub-wide events (the log requires a project).
const HubProject = "hub"

// The defined worlds.
const (
	WorldForest = "forest"
	WorldEdo    = "edo"
	WorldRome   = "rome"
)

// DefaultWorld is active until the owner picks another.
const DefaultWorld = WorldRome

var known = []string{WorldForest, WorldEdo, WorldRome}

var aliases = map[string]string{
	"": WorldForest, "herbarium": WorldForest, "default": WorldForest,
	"japan": WorldEdo, "feudal-japan": WorldEdo, "sengoku": WorldEdo, "kyoto": WorldEdo,
	"roman": WorldRome, "ancient-rome": WorldRome, "rzym": WorldRome,
}

// Known lists the defined worlds in display order.
func Known() []string {
	return append([]string(nil), known...)
}

// Normalize maps a typed or stored value, including legacy village theme names,
// to a defined world id. The bool is false when the value names no world.
func Normalize(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	for _, id := range known {
		if s == id {
			return id, true
		}
	}

	id, ok := aliases[s]

	return id, ok
}

// Current is the active world and when it was chosen (zero before the first choice).
type Current struct {
	World      string    `json:"world"`
	SelectedAt time.Time `json:"selected_at,omitzero"`
}

type selectedData struct {
	World string `json:"world"`
}

// Selection is the projection of WorldSelected events.
type Selection struct {
	mu  sync.RWMutex
	cur Current
}

// NewSelection starts on the default world.
func NewSelection() *Selection {
	return &Selection{cur: Current{World: DefaultWorld}}
}

// Seed makes world the active one while no WorldSelected event has been seen: the profile's
// profile.json holds the world a migration derived from the old log (INK-69, Q13). Any event
// applied before or after wins over a seed. An unknown world is ignored.
func (s *Selection) Seed(world string) {
	id, ok := Normalize(world)
	if !ok || world == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cur.SelectedAt.IsZero() {
		s.cur.World = id
	}
}

// Current returns the active world.
func (s *Selection) Current() Current {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.cur
}

// Apply folds one event into the selection. It is idempotent and ignores other types.
func (s *Selection) Apply(_ context.Context, e eventlog.Envelope) error {
	if e.Type != EventWorldSelected {
		return nil
	}

	var d selectedData
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("worlds: bad %s payload: %w", EventWorldSelected, err)
	}

	id, ok := Normalize(d.World)
	if !ok || d.World == "" {
		return fmt.Errorf("worlds: unknown world %q in %s", d.World, EventWorldSelected)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if e.At.Before(s.cur.SelectedAt) {
		return nil // an older event replayed out of order never wins
	}

	s.cur = Current{World: id, SelectedAt: e.At}

	return nil
}
