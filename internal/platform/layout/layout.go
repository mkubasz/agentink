// Package layout is the one place that knows where the hub keeps its files under
// the data directory (INK-69, slice H1). A profile's stores are built from a
// Profile and the instance's from an Instance, never from a hand-joined
// filepath.Join(dataDir, ...). The package is pure: it computes paths and never
// touches the disk, except for the small instance/layout.json helpers.
//
// Layout version 1 is the old single-profile layout (no layout.json, or it says 1);
// version 2 is <data>/instance plus <data>/users/<user>/profiles/<profile>.
package layout

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// ErrInvalidProject says a project name is not a slug, so it could point outside projects/.
var ErrInvalidProject = errors.New("layout: invalid project name")

// ErrInvalidStamp says a backup stamp is not a single safe path element.
var ErrInvalidStamp = errors.New("layout: invalid backup stamp")

var (
	projectSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`) // the rule of tenancy and eventlog
	stamp       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

// Names of the files and directories, relative to the instance or the profile directory.
const (
	layoutFileName  = "layout.json"
	journalFileName = "migration.json"
	migrateLockName = "migrate.lock"
	projectsName    = "projects"
	hubProjectName  = "hub"
)

// Instance holds the paths shared by the whole hub: <data>/instance/....
type Instance struct{ dir string }

// NewInstance resolves the instance paths under dataDir.
func NewInstance(dataDir string) Instance { return Instance{dir: tenancy.InstanceDir(dataDir)} }

// Dir is <data>/instance.
func (i Instance) Dir() string { return i.dir }

// LayoutFile is instance/layout.json, written last by a migration.
func (i Instance) LayoutFile() string { return filepath.Join(i.dir, layoutFileName) }

// Journal is instance/migration.json.
func (i Instance) Journal() string { return filepath.Join(i.dir, journalFileName) }

// MigrateLock is instance/migrate.lock, the exclusive lock one migrator holds.
func (i Instance) MigrateLock() string { return filepath.Join(i.dir, migrateLockName) }

// Hosts is instance/hosts (registry of machines and relay state; Q18).
func (i Instance) Hosts() string { return filepath.Join(i.dir, "hosts") }

// Hooks is instance/hooks.
func (i Instance) Hooks() string { return filepath.Join(i.dir, "hooks") }

// DAV is instance/dav.
func (i Instance) DAV() string { return filepath.Join(i.dir, "dav") }

// ScoutEquipment is instance/scout-equipment.json (Q11).
func (i Instance) ScoutEquipment() string { return filepath.Join(i.dir, "scout-equipment.json") }

// Steward is instance/steward.json (Q11).
func (i Instance) Steward() string { return filepath.Join(i.dir, "steward.json") }

// Profiles is instance/profiles.json, the agent-profile catalog (not tenancy profiles).
func (i Instance) Profiles() string { return filepath.Join(i.dir, "profiles.json") }

// Skills is instance/skills.json.
func (i Instance) Skills() string { return filepath.Join(i.dir, "skills.json") }

// ProjectsDir is instance/projects, which holds only the hub project (Q8).
func (i Instance) ProjectsDir() string { return filepath.Join(i.dir, projectsName) }

// HubProject is instance/projects/hub: devices, hosts and world selections.
func (i Instance) HubProject() string { return filepath.Join(i.ProjectsDir(), hubProjectName) }

// BackupSettings is instance/backup.yaml, the source of truth of the backup settings (INK-52, ADR 0051).
func (i Instance) BackupSettings() string { return filepath.Join(i.dir, "backup.yaml") }

// BackupHistory is instance/backup-history.jsonl, one line per backup run (ADR 0051).
func (i Instance) BackupHistory() string { return filepath.Join(i.dir, "backup-history.jsonl") }

// Tunnels is instance/tunnels, one <id>.json per tunnel the owner defined (INK-75, ADR 0079).
func (i Instance) Tunnels() string { return filepath.Join(i.dir, "tunnels") }

// Entries maps each old top-level name of the data directory that moves to the
// instance to its new path. It is the resolver's side of the migration inventory.
func (i Instance) Entries() map[string]string {
	return map[string]string{
		"hosts":                i.Hosts(),
		"hooks":                i.Hooks(),
		"dav":                  i.DAV(),
		"scout-equipment.json": i.ScoutEquipment(),
		"steward.json":         i.Steward(),
		"profiles.json":        i.Profiles(),
		"skills.json":          i.Skills(),
	}
}

// Profile holds the paths of one profile: <data>/users/<user>/profiles/<profile>/....
type Profile struct {
	scope tenancy.Scope
	dir   string
}

// NewProfile resolves the profile paths of scope under dataDir, or reports
// tenancy.ErrInvalidScope when the scope is not made of slugs.
func NewProfile(dataDir string, scope tenancy.Scope) (Profile, error) {
	dir, err := scope.Dir(dataDir)
	if err != nil {
		return Profile{}, fmt.Errorf("layout: %w", err)
	}

	return Profile{scope: scope, dir: dir}, nil
}

// UserProfilesDir is <data>/users/<user>/profiles, where one user's profiles live. user must be a slug.
func UserProfilesDir(dataDir, user string) (string, error) {
	scope := tenancy.Scope{User: user, Profile: tenancy.DefaultProfile}

	dir, err := scope.Dir(dataDir)
	if err != nil {
		return "", fmt.Errorf("layout: %w", err)
	}

	return filepath.Dir(dir), nil
}

// Scope is the scope the paths were resolved for.
func (p Profile) Scope() tenancy.Scope { return p.scope }

// Dir is the profile directory.
func (p Profile) Dir() string { return p.dir }

// ProfileFile is profile.json (id, slug, world, home, schema_version).
func (p Profile) ProfileFile() string { return filepath.Join(p.dir, "profile.json") }

// ProjectsDir holds the project event logs.
func (p Profile) ProjectsDir() string { return filepath.Join(p.dir, projectsName) }

// ProjectDir is the directory of one project, or ErrInvalidProject when name is not a slug.
func (p Profile) ProjectDir(name string) (string, error) {
	if !projectSlug.MatchString(name) {
		return "", fmt.Errorf("%w: %q", ErrInvalidProject, name)
	}

	return filepath.Join(p.ProjectsDir(), name), nil
}

// DecisionGraph is decision-graph.jsonl.
func (p Profile) DecisionGraph() string { return filepath.Join(p.dir, "decision-graph.jsonl") }

// BusinessReports is business-reports.jsonl.
func (p Profile) BusinessReports() string { return filepath.Join(p.dir, "business-reports.jsonl") }

// Orders is orders.json.
func (p Profile) Orders() string { return filepath.Join(p.dir, "orders.json") }

// Improve is improve.json, the profile's improvement runs and strategy store (INK-2, ADR 0075).
func (p Profile) Improve() string { return filepath.Join(p.dir, "improve.json") }

// Scouts holds scout reports and sandbox labs.
func (p Profile) Scouts() string { return filepath.Join(p.dir, "scouts") }

// Missions holds the default mission workspaces.
func (p Profile) Missions() string { return filepath.Join(p.dir, "missions") }

// Attachments holds uploaded attachments.
func (p Profile) Attachments() string { return filepath.Join(p.dir, "attachments") }

// Activity holds activity/<mission>/activity.jsonl and changes.json.
func (p Profile) Activity() string { return filepath.Join(p.dir, "activity") }

// Workflows is the workflow library of the profile (Q12 = B).
func (p Profile) Workflows() string { return filepath.Join(p.dir, "workflows") }

// SessionDir holds the session log.
func (p Profile) SessionDir() string { return filepath.Join(p.dir, "session") }

// SessionLog is session/events.jsonl.
func (p Profile) SessionLog() string { return filepath.Join(p.SessionDir(), "events.jsonl") }

// IndexDB is index.duckdb, the rebuildable index of the profile (ADR 0012).
func (p Profile) IndexDB() string { return filepath.Join(p.dir, "index.duckdb") }

// Entries maps each old top-level name of the data directory that moves to a
// profile to its new path (projects/ included, hub excluded: see Instance.HubProject).
func (p Profile) Entries() map[string]string {
	return map[string]string{
		"projects":               p.ProjectsDir(),
		"decision-graph.jsonl":   p.DecisionGraph(),
		"business-reports.jsonl": p.BusinessReports(),
		"orders.json":            p.Orders(),
		"improve.json":           p.Improve(),
		"scouts":                 p.Scouts(),
		"missions":               p.Missions(),
		"attachments":            p.Attachments(),
		"activity":               p.Activity(),
		"workflows":              p.Workflows(),
	}
}

// LegacyProjectsDir is <data>/projects, where the old single-profile layout kept every project log. It
// exists only before the migration; the hub refuses to start while it does and layout.json does not.
func LegacyProjectsDir(dataDir string) string { return filepath.Join(dataDir, projectsName) }

// BackupDir is where the whole-directory backup of a migration goes (Q7 = B): a
// sibling of the data directory, <data>.backup/<stamp>, so the backup is never
// inside what it copies. The stamp must be a single safe path element.
func BackupDir(dataDir, backupStamp string) (string, error) {
	if !stamp.MatchString(backupStamp) || strings.Contains(backupStamp, "..") {
		return "", fmt.Errorf("%w: %q", ErrInvalidStamp, backupStamp)
	}

	clean := filepath.Clean(dataDir)

	return filepath.Join(clean+".backup", backupStamp), nil
}

// The three top-level directories of the backup feature (INK-52). They sit beside instance/ and
// users/, never inside them, because a backup sweeps those two and a restore replaces parts of them.
const (
	backupsName        = "backups"
	backupStageName    = "backup-stage"
	restorePendingName = "restore-pending"
)

// BackupsDir is <data>/backups, the default directory of the local backup target.
func BackupsDir(dataDir string) string { return filepath.Join(dataDir, backupsName) }

// BackupStageDir is <data>/backup-stage, where a run puts its temporary files (index export, sealed parts).
func BackupStageDir(dataDir string) string { return filepath.Join(dataDir, backupStageName) }

// RestorePendingDir is <data>/restore-pending, where a verified restore waits for the next start.
func RestorePendingDir(dataDir string) string { return filepath.Join(dataDir, restorePendingName) }

// UsersDir is <data>/users, the parent of every user's profiles.
func UsersDir(dataDir string) string { return filepath.Join(dataDir, "users") }
