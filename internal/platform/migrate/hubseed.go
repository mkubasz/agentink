package migrate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// seedProfileHub gives the profile its own copy of the old hub log (INK-69 H2c). The migration moves
// the hub project to the instance, where the devices and the machines are read from; the world
// selection is a profile event since H2c and is read from <profile>/projects/hub. The log is copied,
// not split: each side's projections read only their own event types, as they did when one bus
// carried them all. A profile log that exists is kept, so a rerun after a crash is harmless.
func (r *runner) seedProfileHub() error {
	dir, err := r.j.Scope.Dir(r.o.DataDir)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	dst := filepath.Join(dir, ProjectsDir, HubProject, "events.jsonl")
	if _, err := os.Lstat(dst); err == nil {
		return r.o.mark("profile_hub_seeded")
	}

	raw, err := os.ReadFile(filepath.Join(tenancy.InstanceDir(r.o.DataDir), ProjectsDir, HubProject, "events.jsonl"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("migrate: read the hub log: %w", err)
	}

	if len(raw) > 0 {
		if err := r.makeParents(filepath.Dir(dst)); err != nil {
			return err
		}

		if err := atomicfile.Write(dst, raw); err != nil {
			return fmt.Errorf("migrate: seed the profile hub log: %w", err)
		}
	}

	return r.o.mark("profile_hub_seeded")
}
