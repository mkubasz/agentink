package migrate

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

var (
	// ErrBackupInsideData says the backup would be written inside the directory it copies.
	ErrBackupInsideData = errors.New("migrate: the backup would be written inside the data directory")
	// ErrNoSpace says the backup does not fit, or the free space cannot be measured.
	ErrNoSpace = errors.New("migrate: not enough free space for the backup")
	// ErrChecksum says a backup does not hash to what the journal recorded.
	ErrChecksum = errors.New("migrate: backup checksum mismatch")
)

// Target is where a backup is stored. It is the port of ADR 0050; the only writer in this
// change is DirTarget, the smallest local one (no INK-52 backup code exists yet).
type Target interface {
	// Create opens a new object. It becomes visible under name only when Close succeeds.
	Create(name string) (io.WriteCloser, error)
	// Open reads an object back.
	Open(name string) (io.ReadCloser, error)
	// Where is a printable location of name; for a local target a path, else empty.
	Where(name string) string
	// FreeBytes is the space left for new objects, or -1 when unknown.
	FreeBytes() int64
}

// DirTarget stores backups as files in a directory on the local disk.
type DirTarget struct{ Dir string }

// Create writes name.partial and renames it on Close, after a sync, so a crash never leaves a
// half archive under the real name.
func (t DirTarget) Create(name string) (io.WriteCloser, error) {
	if err := os.MkdirAll(t.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("migrate: backup dir: %w", err)
	}

	final := filepath.Join(t.Dir, name)

	f, err := os.OpenFile(final+".partial", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) //nolint:gosec // a name the migrator chose
	if err != nil {
		return nil, fmt.Errorf("migrate: backup file: %w", err)
	}

	return &partialFile{File: f, final: final}, nil
}

type partialFile struct {
	*os.File
	final string
}

func (p *partialFile) Close() error {
	if err := errors.Join(p.Sync(), p.File.Close()); err != nil {
		return fmt.Errorf("migrate: backup file: %w", err)
	}

	if err := os.Rename(p.final+".partial", p.final); err != nil {
		return fmt.Errorf("migrate: backup file: %w", err)
	}

	return nil
}

// Open reads the backup name.
func (t DirTarget) Open(name string) (io.ReadCloser, error) {
	f, err := os.Open(filepath.Join(t.Dir, name)) //nolint:gosec // a name the migrator chose
	if err != nil {
		return nil, fmt.Errorf("migrate: open backup: %w", err)
	}

	return f, nil
}

// Where is the path of name.
func (t DirTarget) Where(name string) string { return filepath.Join(t.Dir, name) }

// FreeBytes is the free space of the directory's filesystem.
func (t DirTarget) FreeBytes() int64 { return freeBytes(t.Dir) }

// excludedFromBackup are the files that belong to a running process or to the migration itself.
var excludedFromBackup = map[string]bool{
	"inkd.lock":                                       true,
	"agentink.sock":                                   true,
	instanceName + "/" + LockFileName:                 true,
	instanceName + "/" + JournalFileName:              true,
	instanceName + "/" + JournalFileName + ".partial": true,
}

// inside reports whether path lies within dir (both made absolute, links not resolved).
func inside(dir, path string) bool {
	d, err1 := filepath.Abs(dir)
	p, err2 := filepath.Abs(path)

	if err1 != nil || err2 != nil {
		return true // cannot tell: refuse
	}

	rel, err := filepath.Rel(d, p)

	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// WriteBackup copies the whole of dataDir (Q7 = B) into one gzip tar object on t, then reads it
// back and checks its SHA-256, so a backup that cannot be read never lets the moves start. Links
// are stored as links; sockets and pipes are skipped.
func WriteBackup(ctx context.Context, dataDir string, t Target, name string) (BackupInfo, error) {
	info := BackupInfo{Name: name, Location: t.Where(name)}

	if info.Location != "" && inside(dataDir, info.Location) {
		return info, fmt.Errorf("%w: %s", ErrBackupInsideData, info.Location)
	}

	w, err := t.Create(name)
	if err != nil {
		return info, err
	}

	h := sha256.New()
	counter := &countWriter{}

	gz := gzip.NewWriter(io.MultiWriter(w, h, counter))
	tw := tar.NewWriter(gz)

	walkErr := tarTree(ctx, dataDir, tw, &info)

	err = errors.Join(walkErr, tw.Close(), gz.Close(), w.Close())
	if err != nil {
		return info, fmt.Errorf("migrate: write backup: %w", err)
	}

	info.SHA256, info.Bytes = hex.EncodeToString(h.Sum(nil)), counter.n

	if err := VerifyBackup(t, info); err != nil {
		return info, err
	}

	return info, nil
}

type countWriter struct{ n int64 }

func (c *countWriter) Write(p []byte) (int, error) { c.n += int64(len(p)); return len(p), nil }

func tarTree(ctx context.Context, dataDir string, tw *tar.Writer, info *BackupInfo) error {
	return filepath.WalkDir(dataDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if cerr := ctx.Err(); cerr != nil {
			return cerr //nolint:wrapcheck // the caller names the failure
		}

		rel, rerr := filepath.Rel(dataDir, path)
		if rerr != nil || rel == "." {
			return rerr //nolint:wrapcheck // never fails for a path under dataDir
		}

		rel = filepath.ToSlash(rel)
		if excludedFromBackup[rel] || (rel == instanceName && holdsOnlyMigrationFiles(path)) {
			return nil
		}

		fi, ierr := d.Info()
		if ierr != nil {
			return ierr //nolint:wrapcheck // the caller names the failure
		}

		return addEntry(tw, path, rel, fi, info)
	})
}

func addEntry(tw *tar.Writer, path, rel string, fi fs.FileInfo, info *BackupInfo) error {
	mode := fi.Mode()

	link := ""

	if mode&fs.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return err //nolint:wrapcheck // the caller names the failure
		}

		link = target
	} else if !mode.IsRegular() && !mode.IsDir() {
		return nil // a socket or a pipe: not data
	}

	hdr, err := tar.FileInfoHeader(fi, link)
	if err != nil {
		return err //nolint:wrapcheck // the caller names the failure
	}

	hdr.Name = rel
	if mode.IsDir() {
		hdr.Name += "/"
	}

	hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname = 0, 0, "", ""

	if err := tw.WriteHeader(hdr); err != nil {
		return err //nolint:wrapcheck // the caller names the failure
	}

	if !mode.IsRegular() {
		return nil
	}

	f, err := os.Open(path) //nolint:gosec // a path found by walking the data directory
	if err != nil {
		return err //nolint:wrapcheck // the caller names the failure
	}

	defer f.Close() //nolint:errcheck // read only

	// A file that grew while it was copied is cut to the size in its header; one that shrank is an error.
	if n, err := io.CopyN(tw, f, hdr.Size); err != nil {
		return fmt.Errorf("copy %s (%d of %d bytes): %w", rel, n, hdr.Size, err)
	}

	info.Files++

	return nil
}

// VerifyBackup reads the object back and compares its SHA-256 with the recorded one.
func VerifyBackup(t Target, info BackupInfo) error {
	r, err := t.Open(info.Name)
	if err != nil {
		return err
	}

	defer r.Close() //nolint:errcheck // read only

	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return fmt.Errorf("migrate: read backup back: %w", err)
	}

	if got := hex.EncodeToString(h.Sum(nil)); got != info.SHA256 {
		return fmt.Errorf("%w: %s is %s, expected %s", ErrChecksum, info.Name, got, info.SHA256)
	}

	return nil
}

// holdsOnlyMigrationFiles reports whether dir holds nothing but the lock and the journal, which
// means the migration itself created it: it is not data, and a rollback removes it again.
func holdsOnlyMigrationFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}

	for _, e := range entries {
		if !excludedFromBackup["instance/"+e.Name()] {
			return false
		}
	}

	return true
}
