package layout

import (
	"errors"
	"fmt"
	"os"
)

// ErrOldLayout says the data directory still has the single-profile layout. The hub never reads it:
// migrating is `agentink-cli instance migrate`, or the hub's own check at start (--migrate-on-start).
var ErrOldLayout = errors.New("app: the data directory has the old layout (projects/ and no instance/layout.json): run `agentink-cli instance migrate` and start again")

// Ensure makes sure dataDir is in the instance and profile layout: it refuses the old layout
// (ErrOldLayout), a newer one than this binary writes (ErrNewer), and marks a directory with no
// data as layout 2.
func Ensure(dataDir string) error {
	f, err := ReadFile(dataDir)
	if err != nil {
		return fmt.Errorf("app: %w", err)
	}

	if f.Version >= VersionNew {
		return nil
	}

	if _, err := os.Stat(LegacyProjectsDir(dataDir)); err == nil {
		return fmt.Errorf("%w: %s", ErrOldLayout, dataDir)
	}

	if err := os.MkdirAll(NewInstance(dataDir).Dir(), 0o700); err != nil {
		return fmt.Errorf("app: %w", err)
	}

	if err := WriteFile(dataDir, File{Version: VersionNew}); err != nil {
		return fmt.Errorf("app: %w", err)
	}

	return nil
}
