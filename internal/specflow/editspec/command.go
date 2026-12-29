package editspec

// Command is one accepted change to a spec.
type Command struct {
	SpecID string
	// Folder is a checkout of the project, the one whose copy is changed.
	Folder string
	// Hash is specguard.TextHash of the text that the change was made for.
	Hash     string
	Old, New string
	// Note is the line for the spec's log.
	Note string
}
