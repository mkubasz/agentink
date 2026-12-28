package migrate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// JournalState is how far a migration got. The states only move forward.
type JournalState string

// The states, in order (INK-69, section D, point 4).
const (
	StatePlanned        JournalState = "planned"
	StateBackupDone     JournalState = "backup_done"
	StateProfileWritten JournalState = "profile_written"
	StateFinished       JournalState = "done"
)

// journalVersion is the format of migration.json.
const journalVersion = 1

// ErrBadJournal says instance/migration.json cannot be read; nothing is guessed from it.
var ErrBadJournal = errors.New("migrate: unreadable instance/migration.json")

// BackupInfo says where the pre-migration backup is and what it must hash to.
type BackupInfo struct {
	Name     string `json:"name"`
	Location string `json:"location"`
	SHA256   string `json:"sha256"`
	Bytes    int64  `json:"bytes"`
	Files    int64  `json:"files"`
}

// Journal is instance/migration.json. The disk stays the truth about the moves (a source and a
// destination are checked before every rename); the journal says which step the run reached and
// holds what a rerun cannot recompute: the world, the profile id and the backup.
type Journal struct {
	Version   int           `json:"version"`
	State     JournalState  `json:"state"`
	Scope     tenancy.Scope `json:"scope"`
	ProfileID string        `json:"profile_id"`
	World     string        `json:"world"`
	// WorldFromLog is true when a WorldSelected event decided the world.
	WorldFromLog bool        `json:"world_from_log"`
	Backup       *BackupInfo `json:"backup,omitempty"`
	// Moved lists the items renamed so far, in order.
	Moved     []string  `json:"moved,omitempty"`
	StartedAt time.Time `json:"started_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func journalPath(dataDir string) string {
	return filepath.Join(tenancy.InstanceDir(dataDir), JournalFileName)
}

// ReadJournal loads the journal of dataDir. The bool is false when there is none.
func ReadJournal(dataDir string) (Journal, bool, error) {
	raw, err := os.ReadFile(journalPath(dataDir))
	if errors.Is(err, fs.ErrNotExist) {
		return Journal{}, false, nil
	}

	if err != nil {
		return Journal{}, false, fmt.Errorf("migrate: read journal: %w", err)
	}

	var j Journal

	if err := json.Unmarshal(raw, &j); err != nil || j.Version != journalVersion || j.State == "" {
		return Journal{}, false, fmt.Errorf("%w: restore it from the backup or remove it by hand", ErrBadJournal)
	}

	return j, true, nil
}

// write stores the journal atomically.
func (j *Journal) write(dataDir string, now time.Time) error {
	j.Version, j.UpdatedAt = journalVersion, now.UTC()

	raw, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return fmt.Errorf("migrate: encode journal: %w", err)
	}

	if err := atomicfile.Write(journalPath(dataDir), append(raw, '\n')); err != nil {
		return fmt.Errorf("migrate: write journal: %w", err)
	}

	return nil
}

func (j *Journal) markMoved(name string) {
	if !slices.Contains(j.Moved, name) {
		j.Moved = append(j.Moved, name)
	}
}
