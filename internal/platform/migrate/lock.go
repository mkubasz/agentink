package migrate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mkubasz/agentink/internal/platform/filelock"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// LockFileName is the lock of the migrator, under the instance directory.
const LockFileName = "migrate.lock"

// ErrBusy says another migrator (a hub or the CLI) holds the migration lock.
var ErrBusy = errors.New("migrate: another migration is running on this data directory")

// Lock takes the exclusive migration lock of dataDir, or gives ErrBusy at once; it never waits
// (INK-69, section D, point 5). The system lets it go when the process ends, however it ends.
func Lock(dataDir string) (*os.File, error) {
	path := filepath.Join(tenancy.InstanceDir(dataDir), LockFileName)

	f, err := filelock.Try(path)
	if errors.Is(err, filelock.ErrHeld) {
		return nil, fmt.Errorf("%w (%s): wait for it to finish", ErrBusy, path)
	}

	if err != nil {
		return nil, fmt.Errorf("migrate: lock: %w", err)
	}

	return f, nil
}
