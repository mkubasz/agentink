// Package snapshot is the domain.Snapshotter of the backups context (INK-52): it reads the durable
// files of the instance and of every profile, and exports each open profile's index to Parquet. It
// is the only package of the context that touches the index, through internal/platform/duckindex/indexbackup.
package snapshot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/duckindex/indexbackup"
	"github.com/mkubasz/agentink/internal/platform/layout"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// Reserved is the directory name, inside a profile's part of a set, that holds generated parts
// (the index export and the schema snapshot). A real file of that name is never swept.
const Reserved = ".backup"

// IndexExporter exports one profile's open index. It is nil for a profile whose index is not open:
// the index is derived (ADR 0012), so its absence costs a rebuild, not data.
type IndexExporter interface {
	ExportIndex(ctx context.Context, dir string) (indexbackup.Export, error)
}

// ProfileSource names one profile and, when its runtime is open, its index.
type ProfileSource struct {
	Scope tenancy.Scope
	Index IndexExporter
}

// Snapshotter reads the data directory.
type Snapshotter struct {
	// DataDir is the data directory; every path is built through internal/platform/layout.
	DataDir string
	// Profiles lists the profiles of the instance with their open indexes; ScanProfiles when nil.
	Profiles func(ctx context.Context) ([]ProfileSource, error)
}

// ErrNoDataDir says the snapshotter was built without a data directory.
var ErrNoDataDir = errors.New("snapshot: no data directory")

// instanceSkip are the names under instance/ that are not data: locks, the migration journal, the
// history of this machine's runs, and temporary files.
var instanceSkip = map[string]bool{
	"migrate.lock": true, "migration.json": true, "migration.json.partial": true, "backup-history.jsonl": true,
}

// profileSkip are the names under a profile that are derived: the index and its files.
var profileSkip = map[string]bool{"index.duckdb": true, "index.duckdb.wal": true, "index.duckdb.tmp": true, Reserved: true}

// skipRoot reports whether a direct child of the swept root is not data. Deeper down only the
// temporary files of atomicfile (".tmp-*") are skipped: a nested "Cargo.lock" is the owner's file.
func skipRoot(name string, skip map[string]bool) bool {
	return skip[name] || isTemp(name) || strings.HasSuffix(name, ".partial") || strings.HasSuffix(name, ".lock")
}

func isTemp(name string) bool { return strings.HasPrefix(name, ".tmp-") }

// Snapshot implements domain.Snapshotter.
func (s *Snapshotter) Snapshot(ctx context.Context, req domain.SnapshotRequest) (*domain.Snapshot, error) {
	if s.DataDir == "" {
		return nil, ErrNoDataDir
	}

	stage, err := os.MkdirTemp(req.StageDir, "snapshot-*")
	if err != nil {
		return nil, fmt.Errorf("snapshot: stage: %w", err)
	}

	snap := &domain.Snapshot{Cleanup: func() error { return os.RemoveAll(stage) }}

	fail := func(err error) (*domain.Snapshot, error) {
		return nil, errors.Join(err, snap.Close())
	}

	inst := layout.NewInstance(s.DataDir)

	parts, err := sweep(inst.Dir(), "instance", instanceSkip)
	if err != nil {
		return fail(err)
	}

	snap.Parts = parts

	profiles := s.Profiles
	if profiles == nil {
		profiles = func(context.Context) ([]ProfileSource, error) { return ScanProfiles(s.DataDir) }
	}

	sources, err := profiles(ctx)
	if err != nil {
		return fail(err)
	}

	for _, src := range sources {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}

		if err := s.addProfile(ctx, snap, stage, src); err != nil {
			return fail(err)
		}
	}

	slices.SortFunc(snap.Parts, func(a, b domain.StagedPart) int { return strings.Compare(a.Path, b.Path) })

	return snap, nil
}

func (s *Snapshotter) addProfile(ctx context.Context, snap *domain.Snapshot, stage string, src ProfileSource) error {
	prof, err := layout.NewProfile(s.DataDir, src.Scope)
	if err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}

	prefix := path.Join("users", src.Scope.User, "profiles", src.Scope.Profile)

	files, err := sweep(prof.Dir(), prefix, profileSkip)
	if err != nil {
		return err
	}

	snap.Parts = append(snap.Parts, files...)

	entry := domain.ProfileEntry{User: src.Scope.User, Profile: src.Scope.Profile}

	if src.Index == nil {
		entry.Index = domain.IndexInfo{Status: domain.IndexMissing, Note: "the profile was not open; its index is derived and is rebuilt when it opens"}
		snap.Profiles = append(snap.Profiles, entry)

		return nil
	}

	dir, err := os.MkdirTemp(stage, "index-*")
	if err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}

	exp, err := src.Index.ExportIndex(ctx, dir)
	if err != nil {
		// A failed export leaves the set without that part and the hub running (ADR 0050).
		entry.Index = domain.IndexInfo{Status: domain.IndexFailed, Note: "index export failed: " + err.Error()}
		snap.Profiles = append(snap.Profiles, entry)

		return nil //nolint:nilerr // a failed export is recorded in the manifest and never fails the snapshot
	}

	entry.Index = indexInfo(exp)
	snap.Profiles = append(snap.Profiles, entry)

	for _, t := range exp.Schema.Tables {
		snap.Parts = append(snap.Parts, domain.StagedPart{
			Path: prefix + "/" + Reserved + "/index/" + indexbackup.FileName(t.Name), Kind: domain.PartIndex, Mode: 0o600,
			Open: openFile(filepath.Join(dir, indexbackup.FileName(t.Name))),
		})
	}

	ddl := duckindex.SchemaSQL()

	snap.Parts = append(snap.Parts, domain.StagedPart{
		Path: prefix + "/" + Reserved + "/schema.sql", Kind: domain.PartSchema, Mode: 0o600,
		Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(ddl)), nil },
	})

	if snap.DuckDBVersion == "" {
		snap.DuckDBVersion = exp.DuckDBVersion
	}

	return nil
}

func indexInfo(exp indexbackup.Export) domain.IndexInfo {
	info := domain.IndexInfo{Status: domain.IndexOK, Fingerprint: exp.Schema.Fingerprint}

	for _, t := range exp.Schema.Tables {
		tb := domain.Table{Name: t.Name, Rows: t.Rows}
		for _, c := range t.Columns {
			tb.Columns = append(tb.Columns, domain.Column{Name: c.Name, Type: c.Type})
		}

		info.Tables = append(info.Tables, tb)
	}

	return info
}

func openFile(p string) func() (io.ReadCloser, error) {
	return func() (io.ReadCloser, error) {
		f, err := os.Open(p) //nolint:gosec // a path the snapshot found under the data directory or staged itself
		if err != nil {
			return nil, fmt.Errorf("snapshot: %w", err)
		}

		return f, nil
	}
}

// sweep lists the regular files under root as parts named prefix/<relative path>. Symbolic links,
// sockets and pipes are skipped (a link could name a file outside the data directory); skipped
// names are not part of the data (see instanceSkip and profileSkip).
func sweep(root, prefix string, skip map[string]bool) ([]domain.StagedPart, error) {
	var parts []domain.StagedPart

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && p == root {
				return fs.SkipAll
			}

			return err
		}

		if p == root {
			return nil
		}

		if (filepath.Dir(p) == root && skipRoot(d.Name(), skip)) || (!d.IsDir() && isTemp(d.Name())) {
			return skipEntry(d)
		}

		if part, ok := partOf(root, prefix, p, d); ok {
			parts = append(parts, part)
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("snapshot: read %s: %w", root, err)
	}

	return parts, nil
}

// partOf makes the part of a regular file, or reports ok false for a directory, a link, a pipe, a
// file that vanished, or a name the manifest could not carry.
func partOf(root, prefix, p string, d fs.DirEntry) (domain.StagedPart, bool) {
	if d.IsDir() || !d.Type().IsRegular() {
		return domain.StagedPart{}, false
	}

	info, err := d.Info()
	if err != nil {
		return domain.StagedPart{}, false // removed between the walk and the stat
	}

	rel, err := filepath.Rel(root, p)
	if err != nil {
		return domain.StagedPart{}, false
	}

	logical := prefix + "/" + filepath.ToSlash(rel)
	if !domain.SafePartPath(logical) {
		return domain.StagedPart{}, false // a backslash or a control character
	}

	return domain.StagedPart{Path: logical, Kind: kindOf(logical), Mode: info.Mode().Perm(), Open: openFile(p)}, true
}

func skipEntry(d fs.DirEntry) error {
	if d.IsDir() {
		return fs.SkipDir
	}

	return nil
}

func kindOf(logical string) domain.PartKind {
	if logical == "instance/backup.yaml" {
		return domain.PartSettings
	}

	return domain.PartFile
}

// ScanProfiles lists every profile that has a profile.json under <data>/users/<user>/profiles/<profile>,
// archived ones included (their data is still data), with no open index. The hub's own wiring
// replaces it with the profiles' open runtimes.
func ScanProfiles(dataDir string) ([]ProfileSource, error) {
	users, err := os.ReadDir(layout.UsersDir(dataDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}

	var out []ProfileSource

	for _, u := range users {
		if !u.IsDir() {
			continue
		}

		dir, err := layout.UserProfilesDir(dataDir, u.Name())
		if err != nil {
			continue // not a slug: not one of ours
		}

		profs, err := os.ReadDir(dir)
		if err != nil {
			continue
		}

		for _, p := range profs {
			scope := tenancy.Scope{User: u.Name(), Profile: p.Name()}

			prof, err := layout.NewProfile(dataDir, scope)
			if err != nil {
				continue
			}

			if _, err := prof.ReadRecord(); err != nil {
				continue // no profile.json: not a profile
			}

			out = append(out, ProfileSource{Scope: scope})
		}
	}

	return out, nil
}

var _ domain.Snapshotter = (*Snapshotter)(nil)
