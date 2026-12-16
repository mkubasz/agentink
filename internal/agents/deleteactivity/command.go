// Package deleteactivity is the slice behind DELETE
// /v1/missions/{id}/activity: the owner's "Delete history" removes a run's
// activity file (ADR 0016, Q6 A).
package deleteactivity

// Delete is the command: remove the timeline of the run with this ID.
type Delete struct {
	ID string
}
