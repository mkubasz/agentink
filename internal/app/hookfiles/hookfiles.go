// Package hookfiles holds the helpers that put the observed-runtime hook files on disk and find
// the agentink-cli binary the hooks call.
package hookfiles

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
)

// InkBin is configured (AGENTINK_BIN), else, else the `agentink-cli` beside agentinkd, else `agentink-cli` on PATH.
func InkBin(configured string) string {
	if configured != "" {
		return configured
	}

	if exe, err := os.Executable(); err == nil {
		sibling := filepath.Join(filepath.Dir(exe), "agentink-cli")
		if info, err := os.Stat(sibling); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return sibling
		}
	}

	if p, err := exec.LookPath("agentink-cli"); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
	}

	return ""
}

// Write writes content at p (0600) unless it is already there byte
// for byte, and returns p.
func Write(p string, content []byte) (string, error) {
	if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, content) { //nolint:gosec // p is under the hub's data dir
		return p, nil
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("app: read %s: %w", p, err)
	}

	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", fmt.Errorf("app: hooks dir: %w", err)
	}

	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, content, 0o600); err != nil {
		return "", fmt.Errorf("app: write %s: %w", tmp, err)
	}

	if err := os.Rename(tmp, p); err != nil {
		return "", fmt.Errorf("app: rename %s: %w", p, err)
	}

	return p, nil
}
