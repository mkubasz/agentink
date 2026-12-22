// Package cleanworktree is the slice that removes a mission's own directory when the
// owner asks for it and no work would be lost (ADR 0033).
package cleanworktree

// Remove takes away the directory of an ended mission. IgnoredSeen is the owner's word
// on the files that git ignores there: those that the last refusal listed may go.
type Remove struct {
	MissionID   string
	IgnoredSeen bool
}
