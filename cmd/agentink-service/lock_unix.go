//go:build linux || darwin

package main

import (
	"fmt"
	"os"
	"syscall"
)

// Lock the directory itself before opening DuckDB or replacing the socket.
func lockProfile(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create profile: %w", err)
	}

	f, err := os.Open(dir) //nolint:gosec // dir is the profile directory the owner chose with --data or the profile name
	if err != nil {
		return nil, fmt.Errorf("open profile: %w", err)
	}

	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()

		return nil, fmt.Errorf("agentink-service: cannot lock profile %s (another writer may be running): %w", dir, err)
	}

	return f, nil
}
