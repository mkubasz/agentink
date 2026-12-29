package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// ProfileFileName is the profile's own file, written before layout.json.
const ProfileFileName = "profile.json"

// ProfileSchemaVersion is the version of profile.json this binary writes.
const ProfileSchemaVersion = 1

// HomeInstance is the home of a profile that lives on this instance (ADR 0065).
const HomeInstance = "instance"

var (
	// ErrProjectsNotEmpty says projects/ still holds paths the migration does not move.
	ErrProjectsNotEmpty = errors.New("migrate: projects/ is not empty after the moves")
	// ErrSymlinkInPath says a destination directory is a link; links are never followed.
	ErrSymlinkInPath = errors.New("migrate: a destination path goes through a symbolic link")
	// ErrNoJournal says there is nothing to roll back.
	ErrNoJournal = errors.New("migrate: no migration journal, nothing to roll back")
	// ErrRollbackAfterDone says the migration finished, so a rollback would drop what was written since.
	ErrRollbackAfterDone = errors.New("migrate: the migration is done; a rollback drops everything written since (run with --force to do it)")
)

// Options say what to migrate and how. The zero value of every field but DataDir is usable.
type Options struct {
	DataDir string
	// Scope is the default profile that receives the old data; zero means tenancy.DefaultScope.
	Scope tenancy.Scope
	// World tells DeriveWorld how to read the old hub log; FallbackWorld is used without an event.
	World         WorldRules
	FallbackWorld string
	// BackupDir is the directory that holds the backups, one subdirectory per stamp; empty means
	// "<data>.backup" beside the data directory (Q20 = C). It may never be, or lie inside, the data directory.
	BackupDir string
	// Target stores the backup; nil means a DirTarget in BackupDir/<stamp> (a test seam and the port of ADR 0050).
	Target Target
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Force allows a rollback of a finished migration.
	Force bool

	// AfterStep is called after each durable action (a test seam: a returned error stands for a crash).
	AfterStep func(name string) error
}

func (o Options) scope() tenancy.Scope {
	if o.Scope == (tenancy.Scope{}) {
		return tenancy.DefaultScope()
	}

	return o.Scope
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}

	return time.Now()
}

func (o Options) target() Target {
	if o.Target != nil {
		return o.Target
	}

	parent := o.BackupDir
	if parent == "" {
		parent = BackupParent(o.DataDir)
	}

	return DirTarget{Dir: filepath.Join(parent, backupStamp(o.now()))}
}

// checkBackup refuses a backup location that is the data directory or lies inside it.
func (o Options) checkBackup() error {
	if loc := o.target().Where(backupFile); loc != "" && inside(o.DataDir, loc) {
		return fmt.Errorf("%w: %s", ErrBackupInsideData, loc)
	}

	return nil
}

func (o Options) mark(name string) error {
	if o.AfterStep == nil {
		return nil
	}

	return o.AfterStep(name)
}

// BackupParent is the default directory of the backups of dataDir: "<data>.backup" beside it,
// never inside it.
func BackupParent(dataDir string) string { return filepath.Clean(dataDir) + ".backup" }

// BackupDir is where the backup taken at stamp goes by default: "<data>.backup/<stamp>". The stamp
// must be one safe path element (letters, digits and dashes).
func BackupDir(dataDir, stamp string) string { return filepath.Join(BackupParent(dataDir), stamp) }

// backupFile is the archive's name inside its stamp directory.
const backupFile = "premigration.tar.gz"

func backupStamp(now time.Time) string { return now.UTC().Format("20060102T150405Z") }

// Result is what a run did.
type Result struct {
	Plan Plan
	// Migrated is true when this run changed the layout (a finished or resumed migration).
	Migrated bool
	Journal  Journal
	Backup   *BackupInfo
}

// Run migrates the old layout of o.DataDir to the instance and profile layout: lock, plan,
// journal, backup of the whole directory, renames, profile.json, layout.json last. It is safe to
// run again after a crash: it resumes forward from the disk and the journal. A conflict, a
// cross-filesystem move or a newer layout stops it with an error before anything moves.
func Run(ctx context.Context, o Options) (Result, error) {
	scope := o.scope()
	if err := scope.Validate(); err != nil {
		return Result{}, fmt.Errorf("migrate: %w", err)
	}

	if err := o.checkBackup(); err != nil {
		return Result{}, err
	}

	pre, err := PlanFor(o.DataDir, scope)
	if err != nil {
		return Result{Plan: pre}, err
	}

	if pre.Layout != LayoutOld && !pre.Resuming {
		return Result{Plan: pre}, nil // fresh or already new: no lock, nothing written
	}

	lock, err := Lock(o.DataDir)
	if err != nil {
		return Result{Plan: pre}, err
	}

	defer lock.Close() //nolint:errcheck // only a lock

	// The world is read from the log before anything moves, then the plan is rebuilt under the lock.
	plan, err := PlanFor(o.DataDir, scope)
	if err != nil {
		return Result{Plan: plan}, err
	}

	j, have, err := ReadJournal(o.DataDir)
	if err != nil {
		return Result{Plan: plan}, err
	}

	res := Result{Plan: plan, Journal: j}

	switch {
	case have && j.State == StateFinished:
		return res, nil
	case !have && plan.Layout != LayoutOld:
		return res, nil
	}

	r := &runner{o: o, plan: plan, res: &res, have: have}

	return res, r.run(ctx)
}

type runner struct {
	o    Options
	plan Plan
	res  *Result
	have bool
	j    Journal
}

func (r *runner) run(ctx context.Context) error {
	if err := r.begin(); err != nil {
		return err
	}

	if r.plan.Layout == LayoutNew { // layout.json is there, the journal was not closed
		return r.finish()
	}

	if r.j.State == StatePlanned {
		if err := r.backup(ctx); err != nil {
			return err
		}
	}

	if err := r.moves(ctx); err != nil {
		return err
	}

	if err := r.cleanup(); err != nil {
		return err
	}

	if err := r.seedProfileHub(); err != nil {
		return err
	}

	if err := r.profile(); err != nil {
		return err
	}

	return r.layout()
}

func (r *runner) begin() error {
	if r.have {
		r.j = r.res.Journal

		return nil
	}

	logPath := filepath.Join(r.o.DataDir, ProjectsDir, HubProject, "events.jsonl")

	world, err := WorldFromLog(logPath, r.o.World, r.o.FallbackWorld)
	if err != nil {
		return err
	}

	now := r.o.now()
	r.j = Journal{
		State: StatePlanned, Scope: r.o.scope(), ProfileID: eventlog.NewID(now),
		World: world.ID, WorldFromLog: world.FromLog, StartedAt: now.UTC(),
	}

	if err := r.save(); err != nil {
		return err
	}

	return r.o.mark("planned")
}

func (r *runner) save() error {
	err := r.j.write(r.o.DataDir, r.o.now())
	r.res.Journal = r.j

	return err
}

func (r *runner) backup(ctx context.Context) error {
	t := r.o.target()

	if free := t.FreeBytes(); free < 0 || free < r.plan.DataBytes {
		return fmt.Errorf("%w: need %d bytes, %s free (the backup holds the whole data directory)", ErrNoSpace, r.plan.DataBytes, freeText(free))
	}

	info, err := WriteBackup(ctx, r.o.DataDir, t, backupFile)
	if err != nil {
		return err
	}

	if err := r.o.mark("backup_written"); err != nil {
		return err
	}

	r.j.Backup, r.j.State = &info, StateBackupDone
	r.res.Backup = &info

	if err := r.save(); err != nil {
		return err
	}

	return r.o.mark("backup_done")
}

func freeText(free int64) string {
	if free < 0 {
		return "unknown"
	}

	return strconv.FormatInt(free, 10)
}

func (r *runner) moves(ctx context.Context) error {
	for _, it := range r.plan.Items {
		if it.Op != OpMove || it.State != StatePending {
			continue
		}

		if err := ctx.Err(); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}

		if err := r.move(it); err != nil {
			return err
		}
	}

	return nil
}

// move renames one item. The disk is checked again right before: a source that is gone or a
// destination that appeared since the plan stops the run instead of overwriting, except when
// moving a directory onto an empty directory tree (zero files or symlinks).
func (r *runner) move(it Item) error {
	srcInfo, err := os.Lstat(it.Source)
	if err != nil {
		return fmt.Errorf("migrate: %s: source vanished: %w", it.Name, err)
	}

	if _, err := os.Lstat(it.Dest); err == nil {
		if !srcInfo.IsDir() || srcInfo.Mode()&fs.ModeSymlink != 0 || !isEmptyDirTree(it.Dest) {
			return fmt.Errorf("%w: %s -> %s", ErrConflict, it.Name, it.Dest)
		}

		if err := os.RemoveAll(it.Dest); err != nil {
			return fmt.Errorf("migrate: clear empty destination %s: %w", it.Dest, err)
		}
	}

	if err := r.makeParents(filepath.Dir(it.Dest)); err != nil {
		return err
	}

	if err := os.Rename(it.Source, it.Dest); err != nil {
		return fmt.Errorf("migrate: move %s: %w", it.Name, err)
	}

	if err := r.o.mark("renamed:" + it.Name); err != nil {
		return err
	}

	r.j.markMoved(it.Name)

	if err := r.save(); err != nil {
		return err
	}

	return r.o.mark("moved:" + it.Name)
}

// makeParents creates the directories above a destination, refusing to pass through a link.
func (r *runner) makeParents(dir string) error {
	root := filepath.Clean(r.o.DataDir)

	rel, err := filepath.Rel(root, dir)
	if err != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("migrate: %s is outside the data directory", dir)
	}

	cur := root

	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		if part == "." || part == "" {
			continue
		}

		cur = filepath.Join(cur, part)

		fi, err := os.Lstat(cur)

		switch {
		case err == nil && fi.Mode()&fs.ModeSymlink != 0:
			return fmt.Errorf("%w: %s", ErrSymlinkInPath, cur)
		case err == nil && !fi.IsDir():
			return fmt.Errorf("migrate: %s is not a directory", cur)
		case err == nil:
			continue
		case !errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("migrate: %w", err)
		}

		if err := os.Mkdir(cur, 0o700); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}

	return nil
}

// cleanup removes the emptied projects/ directory, which must go before layout.json is written.
func (r *runner) cleanup() error {
	dir := filepath.Join(r.o.DataDir, ProjectsDir)

	fi, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
		return fmt.Errorf("%w: %s is not a directory", ErrMixedLayout, dir)
	}

	if err := os.Remove(dir); err != nil {
		left, _ := os.ReadDir(dir)

		var names []string
		for _, e := range left {
			names = append(names, e.Name())
		}

		return fmt.Errorf("%w: %s holds %s (move or remove them, then run again)", ErrProjectsNotEmpty, dir, strings.Join(names, ", "))
	}

	if err := atomicfile.SyncDir(r.o.DataDir); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	return r.o.mark("cleanup_done")
}

type profileFile struct {
	ID            string `json:"id"`
	Slug          string `json:"slug"`
	User          string `json:"user"`
	World         string `json:"world"`
	Home          string `json:"home"`
	SchemaVersion int    `json:"schema_version"`
	CreatedAt     string `json:"created_at"`
}

func (r *runner) profile() error {
	dir, err := r.j.Scope.Dir(r.o.DataDir)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	raw, err := json.MarshalIndent(profileFile{
		ID: r.j.ProfileID, Slug: r.j.Scope.Profile, User: r.j.Scope.User, World: r.j.World, Home: HomeInstance,
		SchemaVersion: ProfileSchemaVersion, CreatedAt: r.j.StartedAt.Format(time.RFC3339),
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("migrate: encode profile: %w", err)
	}

	if err := r.makeParents(dir); err != nil {
		return err
	}

	if err := atomicfile.Write(filepath.Join(dir, ProfileFileName), append(raw, '\n')); err != nil {
		return fmt.Errorf("migrate: write profile: %w", err)
	}

	if err := r.o.mark("profile_written"); err != nil {
		return err
	}

	r.j.State = StateProfileWritten

	return r.save()
}

// layout writes layout.json, the commit point of the migration, then closes the journal.
func (r *runner) layout() error {
	raw, err := json.MarshalIndent(map[string]any{
		"version": CurrentLayoutVersion, "migrated_from": 1, "migrated_at": r.o.now().UTC().Format(time.RFC3339),
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("migrate: encode layout: %w", err)
	}

	if err := atomicfile.Write(filepath.Join(tenancy.InstanceDir(r.o.DataDir), LayoutFileName), append(raw, '\n')); err != nil {
		return fmt.Errorf("migrate: write layout: %w", err)
	}

	if err := r.o.mark("layout_written"); err != nil {
		return err
	}

	return r.finish()
}

func (r *runner) finish() error {
	r.j.State = StateFinished
	r.res.Migrated = true

	if err := r.save(); err != nil {
		return err
	}

	return r.o.mark("done")
}

// Overview is what --dry-run prints: the plan, where the backup would go and whether it fits.
type Overview struct {
	Plan Plan
	// BackupPath is where the backup is written; empty for a target without a local path.
	BackupPath string
	// BackupFree is the free space at the backup target, or -1.
	BackupFree  int64
	EnoughSpace bool
	// Journal is the journal of an interrupted run, when there is one.
	Journal *Journal
}

// Preview plans the migration and checks the backup target. It writes nothing, not even a lock.
func Preview(o Options) (Overview, error) {
	if err := o.checkBackup(); err != nil {
		return Overview{BackupFree: -1}, err
	}

	plan, err := PlanFor(o.DataDir, o.scope())
	p := Overview{Plan: plan, BackupFree: -1}

	t := o.target()
	p.BackupFree = t.FreeBytes()
	p.EnoughSpace = p.BackupFree >= 0 && p.BackupFree >= plan.DataBytes
	p.BackupPath = t.Where(backupFile)

	if j, ok, jerr := ReadJournal(o.DataDir); jerr != nil {
		err = errors.Join(err, jerr)
	} else if ok {
		p.Journal = &j

		if j.Backup != nil {
			p.BackupPath = j.Backup.Location
		}
	}

	return p, err
}
