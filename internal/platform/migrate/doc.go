// Package migrate plans the move of an old single-profile data directory to the
// instance and profile layout of ADR 0064 and ADR 0070 (INK-69, track M).
//
// This slice (M1) only reads: it classifies every path the hub writes under its
// data directory (Inventory), detects the layout, and builds a Plan of moves
// that can be printed for --dry-run. Nothing here writes, locks or moves; the
// lock, the journal and the backup are M2, and the moves are M3.
//
// The core (Build, DeriveWorld) is pure over a Snapshot and a list of events;
// Scan and WorldFromLog are the thin filesystem layer.
package migrate
