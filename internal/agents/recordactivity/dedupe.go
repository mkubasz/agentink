package recordactivity

import (
	"hash/fnv"
	"strconv"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// A hook installed globally and also injected at launch (`--settings`,
// `--extension`) delivers each event twice, milliseconds apart (INK-15).
// The hub keeps the first: a record equal to one of the mission's last
// dedupeKeep records, within dedupeWindow of it, is not stored again.
const (
	dedupeWindow = 2 * time.Second
	dedupeKeep   = 32
)

type recentRecord struct {
	sum uint64
	at  time.Time
	seq int64
}

// fingerprint hashes what a record says, without its time and seq.
func fingerprint(rec api.MissionActivity) uint64 {
	h := fnv.New64a()

	for _, s := range []string{
		rec.Agent, rec.AgentSessionID, rec.Kind, rec.Tool, rec.ToolCallID,
		rec.SubagentID, rec.SubagentType, strconv.FormatBool(rec.Idle),
		clippedText(rec.Input), clippedText(rec.Output), clippedText(rec.Text),
	} {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}

	return h.Sum64()
}

func clippedText(c *api.ClippedText) string {
	if c == nil {
		return "\x01"
	}

	return c.Text
}

// duplicateOf returns the seq of the stored twin of rec, if any. The caller
// holds the mission's stripe lock, which also guards the stripe's map.
func (h *Handler) duplicateOf(stripe int, rec api.MissionActivity, sum uint64) (int64, bool) {
	for _, r := range h.recent[stripe][rec.MissionID] {
		if r.sum == sum && absDuration(rec.At.Sub(r.at)) <= dedupeWindow {
			return r.seq, true
		}
	}

	return 0, false
}

// remember keeps the fingerprint of a stored record, and forgets missions of
// the stripe that have been quiet for longer than the window.
func (h *Handler) remember(stripe int, stored api.MissionActivity, sum uint64) {
	if h.recent[stripe] == nil {
		h.recent[stripe] = map[string][]recentRecord{}
	}

	m := h.recent[stripe]
	for id, rs := range m {
		if id != stored.MissionID && len(rs) > 0 && absDuration(stored.At.Sub(rs[len(rs)-1].at)) > dedupeWindow {
			delete(m, id)
		}
	}

	m[stored.MissionID] = append(m[stored.MissionID], recentRecord{sum: sum, at: stored.At, seq: stored.Seq})
	if rs := m[stored.MissionID]; len(rs) > dedupeKeep {
		m[stored.MissionID] = rs[len(rs)-dedupeKeep:]
	}
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}

	return d
}
