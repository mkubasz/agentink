// Package mission folds the mission event log into the Missions projection and holds the pure launch, stop and requeue deciders, folder queue, claims and worktree state (ADR 0001, ADR 0013).
//
// It is a sub-package of the agents domain (INK-53 phase 3, ADR 0052); see
// docs/architecture/modular-hub.md for the package map.
package mission
