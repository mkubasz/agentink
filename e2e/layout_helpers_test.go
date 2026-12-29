//go:build e2e

package e2e_test

import (
	"path/filepath"

	"github.com/mkubasz/agentink/internal/platform/layout"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// profilePath is a path inside the default profile's directory of a data directory (INK-69 H3).
func profilePath(dataDir string, elem ...string) string {
	p, err := layout.NewProfile(dataDir, tenancy.DefaultScope())
	if err != nil {
		panic(err) // the default scope is always valid
	}

	return filepath.Join(append([]string{p.Dir()}, elem...)...)
}

// instancePath is a path inside the instance directory of a data directory.
func instancePath(dataDir string, elem ...string) string {
	return filepath.Join(append([]string{layout.NewInstance(dataDir).Dir()}, elem...)...)
}
