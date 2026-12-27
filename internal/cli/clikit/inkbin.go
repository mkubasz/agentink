package clikit

import (
	"os"
	"path/filepath"
	"strings"
)

// InkBinary is the agentink-cli binary the installed hooks call: AGENTINK_BIN or this executable.
func (c *Env) InkBinary() string {
	if p := strings.TrimSpace(c.Getenv("AGENTINK_BIN")); p != "" {
		return p
	}

	if exe, err := os.Executable(); err == nil && exe != "" {
		if abs, err := filepath.Abs(exe); err == nil {
			return abs
		}

		return exe
	}

	return ""
}
