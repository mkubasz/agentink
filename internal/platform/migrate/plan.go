package migrate

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"

	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// Layout file and journal names under the instance directory.
const (
	LayoutFileName  = "layout.json"
	JournalFileName = "migration.json"
	// CurrentLayoutVersion is the layout this binary writes and understands. Version 1 is the
	// old single-profile layout, which has no layout.json at all or says 1.
	CurrentLayoutVersion = 2
)

var (
	// ErrNewerLayout says the data directory was written by a newer binary.
	ErrNewerLayout = errors.New("migrate: data directory has a newer layout than this binary understands")
	// ErrMixedLayout says the directory is neither the old layout nor the new one.
	ErrMixedLayout = errors.New("migrate: data directory mixes the old and the new layout")
	// ErrBadLayoutFile says instance/layout.json cannot be read.
	ErrBadLayoutFile = errors.New("migrate: unreadable instance/layout.json")
	// ErrConflict says a source and its destination both exist, so nothing may be moved.
	ErrConflict = errors.New("migrate: a source and its destination both exist")
	// ErrCrossDevice says a move would cross a filesystem; moves are renames, with no copy fallback.
	ErrCrossDevice = errors.New("migrate: a move would cross filesystems")
	// ErrSymlinkProjects says projects/ is a symbolic link; links are never followed.
	ErrSymlinkProjects = errors.New("migrate: projects is a symbolic link")
)

// Layout is the detected shape of a data directory.
type Layout string

// The layouts.
const (
	// LayoutFresh has nothing to migrate: no projects directory and no layout file.
	LayoutFresh Layout = "fresh"
	// LayoutOld is the single-profile layout: projects/ exists and layout.json is absent or says 1.
	LayoutOld Layout = "old"
	// LayoutNew is the instance and profile layout: layout.json says 2 and projects/ is gone.
	LayoutNew Layout = "new"
)

// Op is what the migration does with a path.
type Op string

// The operations.
const (
	OpMove    Op = "move"    // rename source to destination
	OpLeave   Op = "leave"   // stays where it is
	OpCleanup Op = "cleanup" // remove the directory once it is empty
)

// State is where an item stands against the disk.
type State string

// The states of a move, from the rule in INK-69 section D, point 4.
const (
	StatePending  State = "pending"  // source present, destination absent: rename
	StateDone     State = "done"     // source absent, destination present: skip
	StateConflict State = "conflict" // both present: stop
	StateLeft     State = "left"     // not a move
)

// KindUnknown marks a path the inventory does not list; it is left in place and reported.
const KindUnknown Kind = "unknown"

// Item is one step of the plan.
type Item struct {
	Name   string // path relative to the data directory
	Source string
	Dest   string // empty for OpLeave and OpCleanup
	Kind   Kind
	Op     Op
	State  State
	Bytes  int64
	Files  int64
	// Symlink is true when the source is a symbolic link; it is moved as a link and never followed.
	Symlink     bool
	CrossDevice bool
	Note        string
}

// Plan is everything M3 needs and --dry-run prints. Building one touches no disk.
type Plan struct {
	DataDir  string
	Scope    tenancy.Scope
	Layout   Layout
	Resuming bool // a migration journal exists, so an earlier run was interrupted
	Items    []Item
	Warnings []string
	// Writes are the files M3 creates after the moves, layout.json last.
	Writes []string
	// DataBytes is the size of the whole data directory, which is what the backup holds (Q7 = B).
	DataBytes int64
	// FreeBytes is the free space where the backup goes; negative when it is unknown.
	FreeBytes int64
}

// Pending lists the moves still to do.
func (p Plan) Pending() []Item {
	return p.filter(func(i Item) bool { return i.Op == OpMove && i.State == StatePending })
}

// Conflicts lists the moves whose source and destination both exist.
func (p Plan) Conflicts() []Item {
	return p.filter(func(i Item) bool { return i.State == StateConflict })
}

// Unknown lists the paths the inventory does not know.
func (p Plan) Unknown() []Item { return p.filter(func(i Item) bool { return i.Kind == KindUnknown }) }

// SpaceKnown reports whether the free space could be measured.
func (p Plan) SpaceKnown() bool { return p.FreeBytes >= 0 }

// EnoughSpace reports whether the whole-directory backup fits. An unknown free space is not a yes.
func (p Plan) EnoughSpace() bool { return p.SpaceKnown() && p.FreeBytes >= p.DataBytes }

// NeedsMigration reports whether the old layout has work left.
func (p Plan) NeedsMigration() bool { return p.Layout == LayoutOld }

func (p Plan) filter(keep func(Item) bool) []Item {
	var out []Item

	for _, i := range p.Items {
		if keep(i) {
			out = append(out, i)
		}
	}

	return out
}

// Node is what a scan found about one path, without following links.
type Node struct {
	Name    string
	Dir     bool
	Symlink bool
	Bytes   int64
	Files   int64
}

// Snapshot is the read-only picture of a data directory that Build plans from.
type Snapshot struct {
	DataDir string
	// Top are the children of the data directory.
	Top []Node
	// Projects are the children of projects/ when it is a real directory.
	Projects []Node
	// LayoutFile holds instance/layout.json when HasLayoutFile.
	LayoutFile    []byte
	HasLayoutFile bool
	// HasJournal is true when instance/migration.json exists.
	HasJournal bool
	// TotalBytes is the size of the whole directory; FreeBytes the space left for the backup, or -1.
	TotalBytes int64
	FreeBytes  int64
	// Exists reports whether a path exists (no link is followed). Nil means nothing exists.
	Exists func(path string) bool
	// EmptyDir reports whether path is an existing non-symlink directory containing zero
	// files and zero symlinks (only empty subdirectories). Nil means false.
	EmptyDir func(path string) bool
	// SameDevice reports whether a rename from src to dst stays on one filesystem. Nil means yes.
	SameDevice func(src, dst string) bool
}

var slug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`) // the same rule as tenancy and eventlog

// Build detects the layout of a snapshot and plans the migration to scope. It returns the plan
// together with an error when the plan must not run (conflict, newer layout, mixed layout): the
// plan is still filled in as far as it goes, so --dry-run can show why.
func Build(s Snapshot, scope tenancy.Scope) (Plan, error) {
	plan := Plan{DataDir: s.DataDir, Scope: scope, Layout: LayoutFresh, Resuming: s.HasJournal, DataBytes: s.TotalBytes, FreeBytes: s.FreeBytes}

	profileDir, err := scope.Dir(s.DataDir)
	if err != nil {
		return plan, fmt.Errorf("migrate: %w", err)
	}

	top := indexNodes(s.Top)
	_, hasProjects := top[ProjectsDir]

	version, err := layoutVersion(s)
	if err != nil {
		return plan, err
	}

	switch {
	case version > CurrentLayoutVersion:
		return plan, fmt.Errorf("%w: layout %d, this binary writes %d", ErrNewerLayout, version, CurrentLayoutVersion)
	case version == CurrentLayoutVersion && hasProjects:
		return plan, fmt.Errorf("%w: instance/layout.json says %d but %s/ still exists", ErrMixedLayout, version, ProjectsDir)
	case version == CurrentLayoutVersion:
		plan.Layout = LayoutNew

		return plan, nil
	case !hasProjects:
		return plan, nil
	}

	plan.Layout = LayoutOld

	err = plan.fill(s, top, profileDir)

	return plan, err
}

func layoutVersion(s Snapshot) (int, error) {
	if !s.HasLayoutFile {
		return 0, nil
	}

	var f struct {
		Version int `json:"version"`
	}

	if err := json.Unmarshal(s.LayoutFile, &f); err != nil || f.Version < 1 {
		return 0, fmt.Errorf("%w: need {\"version\": n}", ErrBadLayoutFile)
	}

	return f.Version, nil
}

func indexNodes(nodes []Node) map[string]Node {
	out := make(map[string]Node, len(nodes))
	for _, n := range nodes {
		out[n.Name] = n
	}

	return out
}

func (p *Plan) fill(s Snapshot, top map[string]Node, profileDir string) error {
	instDir := tenancy.InstanceDir(s.DataDir)
	exists := s.Exists

	if exists == nil {
		exists = func(string) bool { return false }
	}

	known := map[string]bool{}

	for _, e := range Inventory() {
		known[e.Name] = true

		if e.Name == ProjectsDir {
			continue
		}

		p.addEntry(s, e, top, exists, profileDir, instDir)
	}

	if err := p.addProjects(s, top, exists, profileDir, instDir); err != nil {
		return err
	}

	p.addUnknown(s.Top, known)
	p.Writes = []string{filepath.Join(profileDir, "profile.json"), filepath.Join(instDir, LayoutFileName)}
	p.Items = append(p.Items, Item{
		Name: ProjectsDir, Source: filepath.Join(s.DataDir, ProjectsDir), Kind: KindProfile, Op: OpCleanup, State: StatePending,
		Note: "remove the emptied directory before layout.json is written",
	})

	return p.verdict()
}
