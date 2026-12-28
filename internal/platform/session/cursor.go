package session

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"

	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// cursorVersion is the schema version of cursor.json. A file with another version is not read:
// the consumer rescans, which is always safe because channel writes are idempotent.
const cursorVersion = 1

// projectSlugRe is the slug an eventlog store accepts as a project name.
var projectSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// cursorState is what the feed consumer remembers between runs: per project, the anchor (the
// id of the last domain event it consumed, plus a byte offset hint), and the id of the last
// event the channel log held when the state was written (ADR 0069). It is an anchor and never a
// threshold: the reader finds the line and reads what follows it, so an out-of-order id cannot
// be skipped.
type cursorState struct {
	Version     int                        `json:"version"`
	ChannelHead string                     `json:"channel_head,omitempty"`
	Projects    map[string]eventlog.Anchor `json:"projects"`
}

type loadHow int

const (
	loadOK      loadHow = iota // the file was read
	loadMissing                // there is no file: a first run
	loadRescan                 // the file is unreadable, of another version or invalid: start from the beginning
)

// cursorStore reads and writes <profile>/session/cursor.json.
type cursorStore struct{ path string }

func newCursorStore(path string) cursorStore { return cursorStore{path: path} }

func emptyCursor() cursorState {
	return cursorState{Version: cursorVersion, Projects: map[string]eventlog.Anchor{}}
}

// load returns the saved state. Anything but a good file of the current version yields an empty
// state and says why, so the caller rescans every project from its start.
func (c cursorStore) load() (cursorState, loadHow) {
	b, err := os.ReadFile(c.path)
	if errors.Is(err, os.ErrNotExist) {
		return emptyCursor(), loadMissing
	}

	if err != nil {
		return emptyCursor(), loadRescan
	}

	var st cursorState
	if err := json.Unmarshal(b, &st); err != nil || st.Version != cursorVersion {
		return emptyCursor(), loadRescan
	}

	if st.Projects == nil {
		st.Projects = map[string]eventlog.Anchor{}
	}

	for p, a := range st.Projects {
		if !projectSlugRe.MatchString(p) || a.ID == "" || a.Offset < 0 {
			return emptyCursor(), loadRescan
		}
	}

	return st, loadOK
}

// save replaces the file in one step (temp file, fsync, rename, directory fsync): after a crash
// the old state or the new one is there, never a part.
func (c cursorStore) save(st cursorState) error {
	st.Version = cursorVersion

	b, err := json.Marshal(st)
	if err != nil {
		return err //nolint:wrapcheck // strings and numbers always marshal
	}

	return atomicfile.Write(c.path, append(b, '\n')) //nolint:wrapcheck // names the file
}
