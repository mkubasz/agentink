package domain

import "github.com/mkubasz/agentink/internal/platform/migrate"

// MigrationRules tells the layout migration (INK-69, Q13) which event selects a world and how
// its value is read, so the platform package does not import this one.
func MigrationRules() migrate.WorldRules {
	return migrate.WorldRules{EventType: EventWorldSelected, Normalize: Normalize}
}
