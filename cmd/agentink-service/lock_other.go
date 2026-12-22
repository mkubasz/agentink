//go:build !linux && !darwin

package main

import "os"

// Keep the existing behavior on targets without an implemented writer lock.
func lockProfile(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}

	return os.Open(dir)
}
