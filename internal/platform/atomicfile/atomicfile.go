// Package atomicfile replaces a file in one step: after a crash the old content
// is there or the new one, never a part. A crash may leave a .tmp- file beside it,
// as readable as the file itself: for the owner only.
package atomicfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Write stores data at path with mode 0600 and makes it last through a power cut.
// Missing directories are made for the owner only; a directory made just now is
// not itself safe from a power cut.
func Write(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("atomicfile: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".tmp-*") // mode 0600
	if err != nil {
		return fmt.Errorf("atomicfile: %w", err)
	}

	defer os.Remove(tmp.Name()) //nolint:errcheck // gone already when the rename worked

	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("atomicfile: %w", err)
	}

	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("atomicfile: %w", err)
	}

	return SyncDir(dir)
}

// SyncDir makes a rename or a removal in dir last through a power cut.
func SyncDir(dir string) error {
	d, err := os.Open(dir) //nolint:gosec // the caller's own directory
	if err != nil {
		return fmt.Errorf("atomicfile: %w", err)
	}

	if err := errors.Join(d.Sync(), d.Close()); err != nil {
		return fmt.Errorf("atomicfile: sync %s: %w", dir, err)
	}

	return nil
}
