package sessionclient

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CursorStore keeps the id of the last event the device has taken in, so a restart resumes from
// it. An empty cursor means "no history": the hub answers `replay: none` and the UI refetches.
type CursorStore interface {
	Load() (string, error)
	Save(cursor string) error
}

// FileStore is a [CursorStore] in one small file. Save writes a temporary file beside it and
// renames it over the cursor, so a crash leaves the old or the new cursor, never half of one.
type FileStore struct{ Path string }

// Load returns the stored cursor; a missing file is an empty cursor.
func (s FileStore) Load() (string, error) {
	b, err := os.ReadFile(s.Path)

	switch {
	case errors.Is(err, os.ErrNotExist):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("sessionclient: read cursor: %w", err)
	}

	return strings.TrimSpace(string(b)), nil
}

// Save replaces the stored cursor atomically (mode 0600, directory 0700).
func (s FileStore) Save(cursor string) (err error) {
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("sessionclient: cursor dir: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".cursor-*")
	if err != nil {
		return fmt.Errorf("sessionclient: cursor temp file: %w", err)
	}

	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()

	if _, err = tmp.WriteString(cursor + "\n"); err == nil {
		err = tmp.Sync()
	}

	if cerr := tmp.Close(); err == nil {
		err = cerr
	}

	if err != nil {
		return fmt.Errorf("sessionclient: write cursor: %w", err)
	}

	if err = os.Rename(tmp.Name(), s.Path); err != nil {
		return fmt.Errorf("sessionclient: replace cursor: %w", err)
	}

	return nil
}

// memStore is the store used when none is configured: the cursor lives for the process only.
type memStore struct{ cursor string }

func (m *memStore) Load() (string, error) { return m.cursor, nil }

func (m *memStore) Save(c string) error { m.cursor = c; return nil }
