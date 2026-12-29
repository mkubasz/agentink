// Package restore is the slice behind `agentink-cli backup restore` (INK-52, ADR 0050 decision 3).
// Stage verifies a set, decrypts the parts of the chosen scope into <data>/restore-pending, takes a
// safety backup of the current state and writes pending.json last. Apply, called at the next start
// before any index opens, replaces the instance part and the profile parts with a journaled swap:
// it finishes once or leaves the old data untouched, never half of each. A restore of one profile
// reads and writes only that profile's directory.
//
// The index is derived (ADR 0012): Apply drops a restored profile's index file and the hub rebuilds
// it from the restored files when the profile opens, so the Parquet export of a set stays a portable,
// verified copy and is not imported (see ADR 0050, "Restore rebuilds the index").
package restore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/layout"
)

// Errors of the slice.
var (
	// ErrBadPending says pending.json or the journal does not decode or names a path outside the data.
	ErrBadPending = errors.New("restore: the staged restore is damaged")
	// ErrNoSuchProfile says the set holds no part of the profile asked for.
	ErrNoSuchProfile = errors.New("restore: the set holds no such profile")
)

const (
	pendingFile = "pending.json"
	journalFile = "apply.json"
	failedFile  = "failed.json"
	treeDir     = "tree"
)

// StagedFile is one decrypted file waiting in the staging tree.
type StagedFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Mode   uint32 `json:"mode"`
}

// Pending is pending.json: the commit marker of a staged restore, written last.
type Pending struct {
	Format      int          `json:"format"`
	SetID       domain.SetID `json:"set_id"`
	Scope       string       `json:"scope"`
	SafetySetID domain.SetID `json:"safety_set_id"`
	Target      string       `json:"target"`
	StagedAt    time.Time    `json:"staged_at"`
	Files       []StagedFile `json:"files"`
	// Dirs are the directories the apply replaces, relative to the data directory, slash-separated.
	Dirs []string `json:"dirs"`
}

// Paths of one staging area.
type paths struct{ data, root string }

func pathsOf(dataDir string) paths {
	return paths{data: dataDir, root: layout.RestorePendingDir(dataDir)}
}

func (p paths) pending() string { return filepath.Join(p.root, pendingFile) }
func (p paths) journal() string { return filepath.Join(p.root, journalFile) }
func (p paths) failed() string  { return filepath.Join(p.root, failedFile) }
func (p paths) tree() string    { return filepath.Join(p.root, treeDir) }

// Exists reports whether a restore is staged and waits for the next start.
func Exists(dataDir string) bool {
	_, err := os.Stat(pathsOf(dataDir).pending())

	return err == nil
}

// Discard removes a staged restore that was never applied.
func Discard(dataDir string) error {
	if err := os.RemoveAll(pathsOf(dataDir).root); err != nil {
		return fmt.Errorf("restore: discard: %w", err)
	}

	return nil
}

func writeJSON(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("restore: encode: %w", err)
	}

	return atomicfile.Write(path, append(raw, '\n')) //nolint:wrapcheck // atomicfile's own error
}

func readPending(p paths) (Pending, error) {
	raw, err := os.ReadFile(p.pending())
	if err != nil {
		return Pending{}, fmt.Errorf("restore: %w", err)
	}

	var pend Pending
	if err := json.Unmarshal(raw, &pend); err != nil || pend.Format != 1 {
		return Pending{}, fmt.Errorf("%w: pending.json", ErrBadPending)
	}

	if _, err := domain.ParseScope(pend.Scope); err != nil {
		return Pending{}, fmt.Errorf("%w: scope", ErrBadPending)
	}

	for _, f := range pend.Files {
		if !domain.SafePartPath(f.Path) {
			return Pending{}, fmt.Errorf("%w: unsafe path %q", ErrBadPending, f.Path)
		}
	}

	for _, d := range pend.Dirs {
		if _, err := dirOf(p.data, d); err != nil {
			return Pending{}, err
		}
	}

	return pend, nil
}

// dirOf maps a directory name of pending.json ("instance" or "users/<u>/profiles/<p>") to its
// place on disk, through the layout package, refusing anything else.
func dirOf(dataDir, rel string) (string, error) {
	if rel == instanceDir {
		return layout.NewInstance(dataDir).Dir(), nil
	}

	scope, err := domain.ParseScope(profileSpec(rel))
	if err != nil || scope.IsInstance() {
		return "", fmt.Errorf("%w: directory %q", ErrBadPending, rel)
	}

	prof, err := layout.NewProfile(dataDir, tenancyScope(scope))
	if err != nil {
		return "", fmt.Errorf("%w: directory %q", ErrBadPending, rel)
	}

	return prof.Dir(), nil
}
