// Package filelock takes locks that the system lets go when the process ends, however
// it ends. The locked file itself stays.
package filelock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// ErrHeld says that somebody else has the lock.
var ErrHeld = errors.New("filelock: somebody else has it")

// Lock holds an exclusive advisory lock on a file. Close explicitly unlocks the
// open file description (LOCK_UN) before closing the descriptor so a concurrent
// child process forked while the lock was held cannot keep the flock alive
// until execve closes its O_CLOEXEC copy.
type Lock struct {
	mu     sync.Mutex
	f      *os.File
	closed bool
}

// Fd returns the underlying file descriptor while the lock is held.
func (l *Lock) Fd() uintptr {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.f == nil {
		return 0
	}

	return l.f.Fd()
}

// Close releases the advisory lock and closes the file. It is idempotent.
func (l *Lock) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.closed || l.f == nil {
		return nil
	}

	l.closed = true
	unlockErr := syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	closeErr := l.f.Close()

	return errors.Join(unlockErr, closeErr)
}

// Take waits for the lock on path. Closing the lock lets it go.
func Take(path string) (*Lock, error) { return lock(path, syscall.LOCK_EX) }

// Try takes the lock on path, or gives ErrHeld at once.
func Try(path string) (*Lock, error) {
	l, err := lock(path, syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, ErrHeld
	}

	return l, err
}

func lock(path string, how int) (*Lock, error) {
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

	return &Lock{f: f}, nil
}
