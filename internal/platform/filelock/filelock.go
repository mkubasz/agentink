// Package filelock takes locks that the system lets go when the process ends, however
// it ends. The locked file itself stays.
package filelock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// ErrHeld says that somebody else has the lock.
var ErrHeld = errors.New("filelock: somebody else has it")

// Take waits for the lock on path. Closing the file lets it go.
func Take(path string) (*os.File, error) { return lock(path, syscall.LOCK_EX) }

// Try takes the lock on path, or gives ErrHeld at once.
func Try(path string) (*os.File, error) {
	f, err := lock(path, syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, ErrHeld
	}

	return f, err
}

func lock(path string, how int) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("filelock: %w", err)
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // a name that the caller chose in its own data directory
	if err != nil {
		return nil, fmt.Errorf("filelock: %w", err)
	}

	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		_ = f.Close()

		return nil, fmt.Errorf("filelock: %w", err)
	}

	return f, nil
}
