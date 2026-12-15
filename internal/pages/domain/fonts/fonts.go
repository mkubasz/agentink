// Package fonts embeds the typefaces every page is set in (ADR 0006, DESIGN.md):
// Vollkorn for headings/keys, Nunito for body/labels, and Caveat as the
// optional handwriting-style accent, all with the full Polish alphabet under
// the SIL OFL 1.1.
package fonts

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
)

// FS holds the font files and their licence.
//
//go:embed *.ttf OFL-*.txt
var FS embed.FS

// Theme font family names matching DESIGN.md ("Leśny zielnik").
const (
	Heading     = "Vollkorn"
	Body        = "Nunito"
	Handwriting = "Caveat"
)

// Dir writes the fonts into dir (once per content) and returns it, for Typst's
// --font-path. Fonts are embedded so a render is identical on every machine.
func Dir(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("fonts: %w", err)
	}

	entries, err := FS.ReadDir(".")
	if err != nil {
		return "", fmt.Errorf("fonts: %w", err)
	}

	for _, e := range entries {
		data, err := FS.ReadFile(e.Name())
		if err != nil {
			return "", fmt.Errorf("fonts: %w", err)
		}

		path := filepath.Join(dir, e.Name())
		if existing, err := os.ReadFile(path); err == nil && len(existing) == len(data) { //nolint:gosec // our own data directory
			continue
		}

		if err := os.WriteFile(path, data, 0o600); err != nil {
			return "", fmt.Errorf("fonts: %w", err)
		}
	}

	return dir, nil
}
