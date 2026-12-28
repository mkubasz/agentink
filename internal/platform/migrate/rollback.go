package migrate

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// Rollback puts the data directory back from the backup the journal names: it checks the
// backup's checksum, removes every top-level path the backup holds plus users/ and instance/
// (the directories the migration creates), and unpacks the archive. It runs only when asked
// (INK-69, section D, point 6) and, once the migration is done, only with o.Force, because it
// drops whatever the hub wrote since. A migration that stopped before its backup finished has
// moved nothing, so its journal is simply removed.
func Rollback(ctx context.Context, o Options) (Result, error) {
	lock, err := Lock(o.DataDir)
	if err != nil {
		return Result{}, err
	}

	defer lock.Close() //nolint:errcheck // only a lock

	j, have, err := ReadJournal(o.DataDir)
	if err != nil {
		return Result{}, err
	}

	if !have {
		return Result{}, fmt.Errorf("%w in %s", ErrNoJournal, tenancy.InstanceDir(o.DataDir))
	}

	res := Result{Journal: j, Backup: j.Backup}

	if j.State == StateFinished && !o.Force {
		return res, ErrRollbackAfterDone
	}

	if j.Backup == nil || j.State == StatePlanned {
		return res, dropJournal(o.DataDir) // nothing moved before the backup was recorded
	}

	t := o.target()
	if o.Target == nil && j.Backup.Location != "" {
		t = DirTarget{Dir: filepath.Dir(j.Backup.Location)}
	}

	if err := VerifyBackup(t, *j.Backup); err != nil {
		return res, err
	}

	had, err := restore(ctx, o.DataDir, t, j.Backup.Name)
	if err != nil {
		return res, err
	}

	res.Migrated = true

	if !had[instanceName] { // the directory is the migration's own: drop it with the lock
		_ = lock.Close()
		_ = os.Remove(filepath.Join(tenancy.InstanceDir(o.DataDir), LockFileName))
		_ = os.Remove(tenancy.InstanceDir(o.DataDir))
	}

	return res, nil
}

// restore removes what the archive replaces and unpacks it. The lock file stays in place while it runs.
func restore(ctx context.Context, dataDir string, t Target, name string) (map[string]bool, error) {
	tops, err := archiveTops(t, name)
	if err != nil {
		return nil, err
	}

	had := map[string]bool{instanceName: tops[instanceName], "users": tops["users"]}

	tops["users"], tops[instanceName] = true, true

	for top := range tops {
		if err := removeTop(dataDir, top); err != nil {
			return nil, err
		}
	}

	return had, unpack(ctx, dataDir, t, name)
}

func removeTop(dataDir, top string) error {
	path := filepath.Join(dataDir, top)

	if top == instanceName { // the lock is held right now: keep it, drop the rest
		entries, err := os.ReadDir(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}

		if err != nil {
			return fmt.Errorf("migrate: %w", err)
		}

		for _, e := range entries {
			if e.Name() == LockFileName {
				continue
			}

			if err := os.RemoveAll(filepath.Join(path, e.Name())); err != nil {
				return fmt.Errorf("migrate: remove %s: %w", e.Name(), err)
			}
		}

		return nil
	}

	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("migrate: remove %s: %w", top, err)
	}

	return nil
}

func openArchive(t Target, name string) (*tar.Reader, func(), error) {
	r, err := t.Open(name)
	if err != nil {
		return nil, nil, err
	}

	gz, err := gzip.NewReader(r)
	if err != nil {
		_ = r.Close()

		return nil, nil, fmt.Errorf("migrate: read backup: %w", err)
	}

	return tar.NewReader(gz), func() { _ = gz.Close(); _ = r.Close() }, nil
}

func archiveTops(t Target, name string) (map[string]bool, error) {
	tr, closeAll, err := openArchive(t, name)
	if err != nil {
		return nil, err
	}

	defer closeAll()

	tops := map[string]bool{}

	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return tops, nil
		}

		if err != nil {
			return nil, fmt.Errorf("migrate: read backup: %w", err)
		}

		clean := filepath.FromSlash(strings.TrimSuffix(h.Name, "/"))
		if !filepath.IsLocal(clean) {
			return nil, fmt.Errorf("migrate: backup holds an unsafe path %q", h.Name)
		}

		tops[strings.Split(clean, string(filepath.Separator))[0]] = true
	}
}

func unpack(ctx context.Context, dataDir string, t Target, name string) error {
	tr, closeAll, err := openArchive(t, name)
	if err != nil {
		return err
	}

	defer closeAll()

	var dirs []*tar.Header

	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return fmt.Errorf("migrate: read backup: %w", err)
		}

		if err := ctx.Err(); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}

		if err := extract(dataDir, h, tr); err != nil {
			return err
		}

		if h.Typeflag == tar.TypeDir {
			dirs = append(dirs, h)
		}
	}

	return restoreDirs(dataDir, dirs)
}

func entryPath(dataDir string, h *tar.Header) string {
	return filepath.Join(dataDir, filepath.FromSlash(strings.TrimSuffix(h.Name, "/")))
}

func extract(dataDir string, h *tar.Header, r io.Reader) error {
	dst := entryPath(dataDir, h)

	switch h.Typeflag {
	case tar.TypeDir:
		if err := os.MkdirAll(dst, 0o700); err != nil {
			return fmt.Errorf("migrate: restore %s: %w", h.Name, err)
		}
	case tar.TypeSymlink:
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return fmt.Errorf("migrate: restore %s: %w", h.Name, err)
		}

		if err := os.Symlink(h.Linkname, dst); err != nil {
			return fmt.Errorf("migrate: restore %s: %w", h.Name, err)
		}
	case tar.TypeReg:
		return restoreFile(dst, h, r)
	}

	return nil
}

// restoreDirs sets the mode and time of the directories, deepest first, once their content is in.
func restoreDirs(dataDir string, dirs []*tar.Header) error {
	for i := len(dirs) - 1; i >= 0; i-- {
		d := dirs[i]
		p := entryPath(dataDir, d)

		if err := os.Chmod(p, fs.FileMode(d.Mode).Perm()); err != nil { //nolint:gosec // a mode from our own archive
			return fmt.Errorf("migrate: restore %s: %w", d.Name, err)
		}

		_ = os.Chtimes(p, d.ModTime, d.ModTime)
	}

	return nil
}

func restoreFile(dst string, h *tar.Header, r io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return fmt.Errorf("migrate: restore %s: %w", h.Name, err)
	}

	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fs.FileMode(h.Mode).Perm()) //nolint:gosec // a mode from our own archive
	if err != nil {
		return fmt.Errorf("migrate: restore %s: %w", h.Name, err)
	}

	_, copyErr := io.Copy(f, r)

	if err := errors.Join(copyErr, f.Sync(), f.Close()); err != nil {
		return fmt.Errorf("migrate: restore %s: %w", h.Name, err)
	}

	_ = os.Chtimes(dst, h.ModTime, h.ModTime)

	return nil
}

func dropJournal(dataDir string) error {
	if err := os.Remove(journalPath(dataDir)); err != nil {
		return fmt.Errorf("migrate: remove journal: %w", err)
	}

	return nil
}
