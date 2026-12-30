// Package recordactivity is the slice behind POST and GET
// /v1/missions/{id}/activity: it appends what an agent's hook reported to the
// mission's own activity file and serves the timeline back (ADR 0016). The
// records never enter the event log; only state changes do.
package recordactivity

import (
	"github.com/mkubasz/agentink/internal/platform/api"
)

// Record is the command: one record an agent hook sent for mission ID.
type Record struct {
	ID       string
	Activity api.MissionActivity
	// Origin is the number that a registered machine gave the record; nil for one
	// of this computer. The numbers of an epoch only grow.
	Origin *api.OriginSeq
}

// Read asks for a page of the timeline after seq After, from the newest Tail
// records, or before seq Before, with optional case-insensitive text search
// (Query) and kind filter (Kind).
type Read struct {
	ID     string
	After  int64
	Tail   int
	Before int64
	Limit  int
	Query  string
	Kind   string
}

// Page limits for GET.
const (
	DefaultLimit = 200
	MaxLimit     = 500
)
