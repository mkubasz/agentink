// Package local is the local-directory backup target (INK-52, ADR 0050): the default target. Objects
// are files under one root; a Put writes a temporary file, syncs it and renames it, so an object is
// there whole or not at all.
package local

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
)

// ErrInsideData says the target root lies inside a directory a backup sweeps, so a set would back up itself.
var ErrInsideData = errors.New("local backup target: the directory lies inside the data a backup copies")

// partPrefix names the temporary files of a Put; List and Get never show them.
const partPrefix = ".part-"

// Target is a directory of backup objects.
type Target struct{ root string }

// New returns the target at root. forbidden lists directories the root must not be inside or equal
// to (the instance and users directories of the data directory).
func New(root string, forbidden ...string) (*Target, error) {
	abs, err := filepath.Abs(root)
	if err != nil || root == "" {
		return nil, fmt.Errorf("local backup target: bad directory %q", root)
	}

	for _, dir := range forbidden {
		if within(dir, abs) || within(abs, dir) {
			return nil, fmt.Errorf("%w: %s", ErrInsideData, abs)
		}
	}

	return &Target{root: abs}, nil
}

// within reports whether path is dir or lies below it.
func within(dir, path string) bool {
	d, err := filepath.Abs(dir)
	if err != nil {
		return true
	}

	rel, err := filepath.Rel(d, path)

	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Root is the directory of the target.
func (t *Target) Root() string { return t.root }

// Kind implements domain.Target.
func (t *Target) Kind() domain.TargetKind { return domain.KindLocal }

func (t *Target) path(key string) (string, error) {
	if err := domain.ValidKey(key); err != nil {
		return "", err //nolint:wrapcheck // the domain's own error
	}

	return filepath.Join(t.root, filepath.FromSlash(key)), nil
}

// Put implements domain.Target.
func (t *Target) Put(ctx context.Context, key string, r io.Reader) error {
	dst, err := t.path(key)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return fmt.Errorf("local backup target: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(dst), partPrefix+"*") // mode 0600
	if err != nil {
		return fmt.Errorf("local backup target: %w", err)
	}

	defer func() { _ = os.Remove(tmp.Name()) }() // gone already when the rename worked

	_, cerr := io.Copy(tmp, &ctxReader{ctx: ctx, r: r})
	if err := errors.Join(cerr, tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("local backup target: write %s: %w", key, err)
	}

	if err := os.Rename(tmp.Name(), dst); err != nil {
		return fmt.Errorf("local backup target: %w", err)
	}

	return atomicfile.SyncDir(filepath.Dir(dst)) //nolint:wrapcheck // atomicfile's own error
}

type ctxReader struct {
	ctx context.Context //nolint:containedctx // a reader that stops a long copy when the run is cancelled
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err //nolint:wrapcheck // the context's own error
	}

	return c.r.Read(p)
}

// Get implements domain.Target.
func (t *Target) Get(_ context.Context, key string) (io.ReadCloser, error) {
	p, err := t.path(key)
	if err != nil {
		return nil, err
	}

	f, err := os.Open(p) //nolint:gosec // validated key under the target root
	if errors.Is(err, fs.ErrNotExist) || isDir(p) {
		return nil, domain.ErrNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("local backup target: %w", err)
	}

	return f, nil
}

func isDir(p string) bool { info, err := os.Stat(p); return err == nil && info.IsDir() }

// List implements domain.Target.
func (t *Target) List(ctx context.Context, prefix string) ([]domain.ObjectInfo, error) {
	var out []domain.ObjectInfo

	err := filepath.WalkDir(t.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && p == t.root {
				return fs.SkipAll
			}

			return err
		}

		if cerr := ctx.Err(); cerr != nil {
			return cerr //nolint:wrapcheck // the context's own error
		}

		if d.IsDir() || strings.HasPrefix(d.Name(), partPrefix) || !d.Type().IsRegular() {
			return nil
		}

		rel, rerr := filepath.Rel(t.root, p)
		if rerr != nil {
			return rerr //nolint:wrapcheck // cannot happen under the root
		}

		key := filepath.ToSlash(rel)
		if !strings.HasPrefix(key, prefix) {
			return nil
		}

		info, ierr := d.Info()
		if ierr != nil {
			return nil //nolint:nilerr // removed between the walk and the stat
		}

		out = append(out, domain.ObjectInfo{Key: key, Size: info.Size(), ModTime: info.ModTime()})

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("local backup target: list: %w", err)
	}

	return out, nil
}

// Delete implements domain.Target; a missing object is not an error, and an emptied directory is removed.
func (t *Target) Delete(_ context.Context, key string) error {
	p, err := t.path(key)
	if err != nil {
		return err
	}

	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("local backup target: %w", err)
	}

	for dir := filepath.Dir(p); dir != t.root && within(t.root, dir); dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil { // not empty, or already gone
			break
		}
	}

	return nil //nolint:nilerr // an emptied directory that cannot be removed is left, not an error
}

// Stat implements domain.Target.
func (t *Target) Stat(_ context.Context, key string) (domain.ObjectInfo, error) {
	p, err := t.path(key)
	if err != nil {
		return domain.ObjectInfo{}, err
	}

	info, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && info.IsDir()) {
		return domain.ObjectInfo{}, domain.ErrNotFound
	}

	if err != nil {
		return domain.ObjectInfo{}, fmt.Errorf("local backup target: %w", err)
	}

	return domain.ObjectInfo{Key: key, Size: info.Size(), ModTime: info.ModTime()}, nil
}

// Check makes the directory if needed and proves it is writable, leaving nothing behind.
func (t *Target) Check(_ context.Context) error {
	if err := os.MkdirAll(t.root, 0o700); err != nil {
		return fmt.Errorf("local backup target: %w", err)
	}

	f, err := os.CreateTemp(t.root, partPrefix+"check-*")
	if err != nil {
		return fmt.Errorf("local backup target: the directory is not writable: %w", err)
	}

	return errors.Join(f.Close(), os.Remove(f.Name()))
}

var _ domain.Target = (*Target)(nil)
