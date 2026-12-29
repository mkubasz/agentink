package migrate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// PlanFor scans dataDir and plans the migration of its old layout to scope. It never writes.
func PlanFor(dataDir string, scope tenancy.Scope) (Plan, error) {
	snap, err := Scan(dataDir)
	if err != nil {
		return Plan{DataDir: dataDir, Scope: scope, FreeBytes: -1}, err
	}

	return Build(snap, scope)
}

// Scan reads dataDir without writing and without following a symbolic link. A directory that
// does not exist scans as empty.
func Scan(dataDir string) (Snapshot, error) {
	snap := Snapshot{DataDir: dataDir, FreeBytes: -1, Exists: lexists, EmptyDir: isEmptyDirTree, SameDevice: sameDevice}

	entries, err := os.ReadDir(dataDir)
	if errors.Is(err, fs.ErrNotExist) {
		return snap, nil
	}

	if err != nil {
		return snap, fmt.Errorf("migrate: scan %s: %w", dataDir, err)
	}

	if snap.Top, snap.TotalBytes, err = nodes(dataDir, entries); err != nil {
		return snap, err
	}

	for _, n := range snap.Top {
		if n.Name == ProjectsDir && n.Dir && !n.Symlink {
			if snap.Projects, err = children(filepath.Join(dataDir, ProjectsDir)); err != nil {
				return snap, err
			}
		}
	}

	instDir := tenancy.InstanceDir(dataDir)

	raw, err := os.ReadFile(filepath.Join(instDir, LayoutFileName)) //nolint:gosec // a fixed name under the configured data directory
	if err == nil {
		snap.LayoutFile, snap.HasLayoutFile = raw, true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return snap, fmt.Errorf("migrate: read %s: %w", LayoutFileName, err)
	}

	snap.HasJournal = lexists(filepath.Join(instDir, JournalFileName))
	snap.FreeBytes = freeBytes(dataDir)

	return snap, nil
}

func children(dir string) ([]Node, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("migrate: scan %s: %w", dir, err)
	}

	out, _, err := nodes(dir, entries)

	return out, err
}

func nodes(dir string, entries []fs.DirEntry) ([]Node, int64, error) {
	var (
		out   []Node
		total int64
	)

	for _, e := range entries {
		n, err := measure(filepath.Join(dir, e.Name()), e)
		if err != nil {
			return nil, 0, err
		}

		out = append(out, n)
		total += n.Bytes
	}

	return out, total, nil
}

// measure sizes a path with lstat semantics: a link counts as itself and is never entered.
func measure(path string, e fs.DirEntry) (Node, error) {
	info, err := e.Info()
	if err != nil {
		return Node{}, fmt.Errorf("migrate: stat %s: %w", path, err)
	}

	n := Node{Name: e.Name(), Symlink: info.Mode()&fs.ModeSymlink != 0, Dir: info.IsDir()}
	if !n.Dir {
		n.Bytes, n.Files = info.Size(), 1

		return n, nil
	}

	err = filepath.WalkDir(path, func(_ string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}

		if d.IsDir() {
			return nil
		}

		fi, ierr := d.Info()
		if ierr != nil {
			return ierr
		}

		n.Bytes += fi.Size()
		n.Files++

		return nil
	})
	if err != nil {
		return Node{}, fmt.Errorf("migrate: size %s: %w", path, err)
	}

	return n, nil
}

func lexists(path string) bool {
	_, err := os.Lstat(path)

	return err == nil
}

// freeBytes is the space available to an unprivileged process on dataDir's filesystem, or -1.
func freeBytes(dataDir string) int64 {
	var st syscall.Statfs_t

	dir := nearest(dataDir)
	if err := syscall.Statfs(dir, &st); err != nil {
		return -1
	}

	return statToInt64(st.Bavail) * statToInt64(st.Bsize)
}

func statToInt64[T ~int32 | ~int64 | ~uint32 | ~uint64](v T) int64 {
	return int64(v)
}

// isEmptyDirTree reports whether path is an existing real (non-symlink) directory
// containing zero regular files, zero symlinks, and zero special files (only empty
// subdirectories, if any). It never follows symbolic links.
func isEmptyDirTree(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
		return false
	}

	entries, err := os.ReadDir(path)
	if err != nil {
		return false
	}

	for _, e := range entries {
		if e.Type()&fs.ModeSymlink != 0 || !e.IsDir() {
			return false
		}

		if !isEmptyDirTree(filepath.Join(path, e.Name())) {
			return false
		}
	}

	return true
}

// nearest is path, or its closest existing ancestor.
func nearest(path string) string {
	for p := filepath.Clean(path); ; p = filepath.Dir(p) {
		if lexists(p) || p == filepath.Dir(p) {
			return p
		}
	}
}

// sameDevice reports whether src and the closest existing ancestor of dst are on one device.
func sameDevice(src, dst string) bool {
	a, err1 := os.Lstat(src)
	b, err2 := os.Lstat(nearest(dst))

	if err1 != nil || err2 != nil {
		return true // cannot tell; the rename itself will fail loudly
	}

	sa, ok1 := a.Sys().(*syscall.Stat_t)
	sb, ok2 := b.Sys().(*syscall.Stat_t)

	return !ok1 || !ok2 || sa.Dev == sb.Dev
}

// LayoutVersion is the version in dataDir's instance/layout.json: 0 when there is no such file
// (the old layout or an empty directory), CurrentLayoutVersion once a migration finished. It is
// the seam for readers outside the hub, such as `agentink-cli spec sync`, that must follow the
// move of the profile files until the path resolver of INK-69 H1 is wired in.
func LayoutVersion(dataDir string) (int, error) {
	raw, err := os.ReadFile(filepath.Join(tenancy.InstanceDir(dataDir), LayoutFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}

	if err != nil {
		return 0, fmt.Errorf("migrate: read %s: %w", LayoutFileName, err)
	}

	return layoutVersion(Snapshot{LayoutFile: raw, HasLayoutFile: true})
}
