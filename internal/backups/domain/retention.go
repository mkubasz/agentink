package domain

import (
	"slices"
	"strings"
	"time"
)

// PlanRetention decides which sets a target keeps. The newest r.Keep sets are always kept
// (r.Keep below one counts as one: the newest set is never pruned); when r.Days is positive, an
// older set is also kept while it is younger than that many days. It is pure: the caller deletes.
func PlanRetention(sets []SetID, r Retention, now time.Time) (keep, prune []SetID) {
	floor := max(r.Keep, 1)

	sorted := slices.Clone(sets)
	slices.SortFunc(sorted, func(a, b SetID) int { return strings.Compare(string(b), string(a)) })

	for i, id := range sorted {
		if i < floor || (r.Days > 0 && now.Sub(id.Time()) < time.Duration(r.Days)*24*time.Hour) {
			keep = append(keep, id)

			continue
		}

		prune = append(prune, id)
	}

	return keep, prune
}
