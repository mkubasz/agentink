package layout

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/mkubasz/agentink/internal/platform/atomicfile"
)

// ProfileSchemaVersion is the version of profile.json this binary writes.
const ProfileSchemaVersion = 1

// HomeInstance is the home of a profile that lives on this instance (ADR 0065).
const HomeInstance = "instance"

// ErrProfileNotFound says a profile has no profile.json, so no request may open it (Q9 = A).
var ErrProfileNotFound = errors.New("layout: profile not found")

// ProfileRecord is the content of a profile's profile.json. The migration and the hub write
// the same shape.
type ProfileRecord struct {
	ID            string `json:"id"`
	Slug          string `json:"slug"`
	User          string `json:"user"`
	World         string `json:"world"`
	Home          string `json:"home"`
	SchemaVersion int    `json:"schema_version"`
	CreatedAt     string `json:"created_at"`
	ArchivedAt    string `json:"archived_at,omitempty"` // set by internal/accounts: an archived profile opens as not found
}

// ReadRecord reads profile.json, or ErrProfileNotFound when the profile has none. It never
// creates anything.
func (p Profile) ReadRecord() (ProfileRecord, error) {
	raw, err := os.ReadFile(p.ProfileFile())
	if errors.Is(err, os.ErrNotExist) {
		return ProfileRecord{}, fmt.Errorf("%w: %s/%s", ErrProfileNotFound, p.scope.User, p.scope.Profile)
	}

	if err != nil {
		return ProfileRecord{}, fmt.Errorf("layout: read profile: %w", err)
	}

	var rec ProfileRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return ProfileRecord{}, fmt.Errorf("layout: bad profile.json of %s/%s: %w", p.scope.User, p.scope.Profile, err)
	}

	return rec, nil
}

// WriteRecord stores profile.json atomically, creating the profile directory.
func (p Profile) WriteRecord(rec ProfileRecord) error {
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return fmt.Errorf("layout: encode profile: %w", err)
	}

	if err := os.MkdirAll(p.dir, 0o700); err != nil {
		return fmt.Errorf("layout: %w", err)
	}

	if err := atomicfile.Write(p.ProfileFile(), append(raw, '\n')); err != nil {
		return fmt.Errorf("layout: write profile: %w", err)
	}

	return nil
}

// NewRecord is the profile.json of a profile created now on this instance.
func (p Profile) NewRecord(id, world string, at time.Time) ProfileRecord {
	return ProfileRecord{
		ID: id, Slug: p.scope.Profile, User: p.scope.User, World: world, Home: HomeInstance,
		SchemaVersion: ProfileSchemaVersion, CreatedAt: at.UTC().Format(time.RFC3339),
	}
}
