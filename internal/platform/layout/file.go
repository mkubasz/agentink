package layout

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/mkubasz/agentink/internal/platform/atomicfile"
)

// Layout versions. Version 1 is implied by the absence of instance/layout.json.
const (
	VersionOld     = 1
	VersionNew     = 2
	CurrentVersion = VersionNew
)

var (
	// ErrBadFile says instance/layout.json cannot be read or holds no valid version.
	ErrBadFile = errors.New("layout: unreadable instance/layout.json")
	// ErrNewer says the data directory was written by a newer binary.
	ErrNewer = errors.New("layout: data directory has a newer layout than this binary understands")
)

// File is the content of instance/layout.json.
type File struct {
	Version int `json:"version"`
}

// ReadFile reads instance/layout.json under dataDir. An absent file is version 1
// (the old layout). A version above CurrentVersion is refused with ErrNewer,
// an unreadable one with ErrBadFile.
func ReadFile(dataDir string) (File, error) {
	raw, err := os.ReadFile(NewInstance(dataDir).LayoutFile())
	if errors.Is(err, os.ErrNotExist) {
		return File{Version: VersionOld}, nil
	}

	if err != nil {
		return File{}, fmt.Errorf("%w: %w", ErrBadFile, err)
	}

	var f File
	if err := json.Unmarshal(raw, &f); err != nil || f.Version < 1 {
		return File{}, fmt.Errorf("%w: %q", ErrBadFile, raw)
	}

	if f.Version > CurrentVersion {
		return File{}, fmt.Errorf("%w: layout %d, this binary writes %d", ErrNewer, f.Version, CurrentVersion)
	}

	return f, nil
}

// WriteFile stores instance/layout.json atomically. A migration writes it last.
func WriteFile(dataDir string, f File) error {
	if f.Version < 1 {
		return fmt.Errorf("%w: version %d", ErrBadFile, f.Version)
	}

	raw, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("layout: %w", err)
	}

	if err := atomicfile.Write(NewInstance(dataDir).LayoutFile(), append(raw, '\n')); err != nil {
		return fmt.Errorf("layout: %w", err)
	}

	return nil
}
