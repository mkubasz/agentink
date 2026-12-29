// Package accounts creates, lists and archives the profiles of a user (INK-69 slice H5,
// ADR 0064, ADR 0072). It is the only writer of a profile's profile.json besides the migration
// and the default profile's first open. A user is the directory users/<user>/, a profile is a
// directory under it that holds a profile.json; a directory without one is not a profile, so a
// crash in the middle of Create leaves nothing to clean up.
package accounts

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/layout"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// Errors a caller can tell apart.
var (
	// ErrExists says the profile already has a profile.json (a duplicate slug).
	ErrExists = errors.New("accounts: profile already exists")
	// ErrUnknownWorld says the requested world is not one the hub offers.
	ErrUnknownWorld = errors.New("accounts: unknown world")
	// ErrDefaultProfile says the default profile cannot be archived.
	ErrDefaultProfile = errors.New("accounts: the default profile cannot be archived")
)

// Options configures a Service.
type Options struct {
	DataDir      string
	DefaultWorld string
	Worlds       []string         // the worlds a profile may be created with
	Now          func() time.Time // nil: time.Now
}

// Profile is what the API shows of a profile.
type Profile struct {
	ID         string
	Slug       string
	User       string
	World      string
	CreatedAt  string
	ArchivedAt string
}

// Service owns the profiles of the instance.
type Service struct {
	opts Options
	mu   sync.Mutex // one creator at a time: two requests for one slug make one profile
}

// New returns a Service over dataDir.
func New(opts Options) *Service {
	if opts.Now == nil {
		opts.Now = time.Now
	}

	return &Service{opts: opts}
}

// Create makes the profile slug of user. The slug must be a tenancy slug (so a name cannot
// traverse), world is one of Options.Worlds or empty for the default, and an existing profile
// (archived ones included) is a duplicate.
func (s *Service) Create(user, slug, world string) (Profile, error) {
	paths, err := layout.NewProfile(s.opts.DataDir, tenancy.Scope{User: user, Profile: slug})
	if err != nil {
		return Profile{}, fmt.Errorf("accounts: %w", err)
	}

	if world == "" {
		world = s.opts.DefaultWorld
	}

	if !slices.Contains(s.opts.Worlds, world) {
		return Profile{}, fmt.Errorf("%w: %q", ErrUnknownWorld, world)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := paths.ReadRecord(); err == nil {
		return Profile{}, fmt.Errorf("%w: %s/%s", ErrExists, user, slug)
	} else if !errors.Is(err, layout.ErrProfileNotFound) {
		return Profile{}, err
	}

	now := s.opts.Now()
	rec := paths.NewRecord(eventlog.NewID(now), world, now)

	if err := paths.WriteRecord(rec); err != nil {
		return Profile{}, fmt.Errorf("accounts: %w", err)
	}

	return fromRecord(rec), nil
}

// Exists says whether the profile of user exists and is not archived.
func (s *Service) Exists(user, slug string) bool {
	paths, err := layout.NewProfile(s.opts.DataDir, tenancy.Scope{User: user, Profile: slug})
	if err != nil {
		return false
	}

	rec, err := paths.ReadRecord()

	return err == nil && rec.ArchivedAt == ""
}

// List returns the profiles of user, archived ones included, sorted by slug. A directory that
// holds no readable profile.json, or whose name is not a slug, is not a profile and is skipped.
func (s *Service) List(user string) ([]Profile, error) {
	dir, err := layout.UserProfilesDir(s.opts.DataDir, user)
	if err != nil {
		return nil, fmt.Errorf("accounts: %w", err)
	}

	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Profile{}, nil
	}

	if err != nil {
		return nil, fmt.Errorf("accounts: %w", err)
	}

	out := []Profile{}

	for _, e := range entries {
		paths, err := layout.NewProfile(s.opts.DataDir, tenancy.Scope{User: user, Profile: e.Name()})
		if err != nil || !e.IsDir() {
			continue
		}

		rec, err := paths.ReadRecord()
		if err != nil {
			continue
		}

		out = append(out, fromRecord(rec))
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })

	return out, nil
}

// Archive marks the profile archived: it stays on disk and opens as not found. Archiving an
// archived profile is a no-op; the default profile cannot be archived.
func (s *Service) Archive(user, slug string) error {
	scope := tenancy.Scope{User: user, Profile: slug}
	if scope == tenancy.DefaultScope() {
		return ErrDefaultProfile
	}

	paths, err := layout.NewProfile(s.opts.DataDir, scope)
	if err != nil {
		return fmt.Errorf("accounts: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rec, err := paths.ReadRecord()
	if err != nil {
		return err
	}

	if rec.ArchivedAt != "" {
		return nil
	}

	rec.ArchivedAt = s.opts.Now().UTC().Format(time.RFC3339)

	return paths.WriteRecord(rec)
}

func fromRecord(r layout.ProfileRecord) Profile {
	return Profile{ID: r.ID, Slug: r.Slug, User: r.User, World: r.World, CreatedAt: r.CreatedAt, ArchivedAt: r.ArchivedAt}
}
