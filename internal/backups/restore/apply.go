package restore

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
)

// Options of Apply.
type Options struct {
	Logger *slog.Logger
	// Hook, when set, is called with the name of each step before it runs ("built:<dir>",
	// "committed", "swapped:<dir>", "marked:<dir>", "finalizing"). An error it returns ends Apply at
	// once with no clean-up, as a crash would. For the crash tests only.
	Hook func(step string) error
}

// Report says what Apply did.
type Report struct {
	// Applied is true when a staged restore was applied (now, or finished after a crash).
	Applied    bool
	SetID      domain.SetID
	Scope      string
	Dirs       []string
	RolledBack bool
}

const (
	newSuffix = ".restore-new"
	oldSuffix = ".restore-old"
)

type journal struct {
	Committed bool     `json:"committed"`
	Dirs      []string `json:"dirs"`
	Done      []string `json:"done"`
	Created   []string `json:"created,omitempty"`
}

// Apply applies a staged restore. The hub calls it at start, before any index or store under the
// data directory opens. It is idempotent: after a crash the next call finishes the swap once or, if
// the crash came before the commit, builds it again from the staging tree; the live data is never
// half old and half new. With nothing staged it only removes an unfinished staging area.
func Apply(dataDir string, opt Options) (Report, error) {
	if opt.Logger == nil {
		opt.Logger = slog.New(slog.DiscardHandler)
	}

	p := pathsOf(dataDir)

	if _, err := os.Stat(p.pending()); errors.Is(err, fs.ErrNotExist) {
		// An unfinished staging area has no pending.json: nothing was committed. failed.json stays so the
		// owner can read why the last restore did not apply.
		err := errors.Join(os.RemoveAll(p.tree()), os.RemoveAll(p.journal()))
		_ = os.Remove(p.root) // only when empty

		return Report{}, err
	}

	pend, err := readPending(p)
	if err != nil {
		return Report{}, quarantine(p, err)
	}

	a := &applier{p: p, pend: pend, opt: opt}

	if err := a.run(); err != nil {
		return Report{SetID: pend.SetID, Scope: pend.Scope, Dirs: pend.Dirs, RolledBack: a.rolledBack}, err
	}

	opt.Logger.Info("restore applied", "set", pend.SetID, "scope", pend.Scope, "dirs", pend.Dirs)

	return Report{Applied: true, SetID: pend.SetID, Scope: pend.Scope, Dirs: pend.Dirs}, nil
}

type applier struct {
	p          paths
	pend       Pending
	opt        Options
	created    []string
	rolledBack bool
}

// crash is an error from the test hook: it ends the apply with no clean-up.
type crash struct{ error }

func (c crash) Unwrap() error { return c.error }

// ErrInjected is the error a Options.Hook returns to make a step fail like an I/O error instead of a crash, so
// the rollback can be tested.
var ErrInjected = errors.New("restore: injected failure")

func (a *applier) step(name string) error {
	if a.opt.Hook == nil {
		return nil
	}

	if err := a.opt.Hook(name); err != nil {
		if errors.Is(err, ErrInjected) {
			return err
		}

		return crash{err}
	}

	return nil
}

func (a *applier) run() error {
	j, err := a.readJournal()
	if err != nil {
		return a.fail(err)
	}

	if !j.Committed {
		j, err = a.commit()
		if err != nil {
			return err
		}
	}

	a.created = j.Created

	return a.swapAll(j)
}

func (a *applier) commit() (journal, error) {
	if err := a.build(); err != nil {
		return journal{}, a.fail(err)
	}

	created, err := a.absentDirs()
	if err != nil {
		return journal{}, a.fail(err)
	}

	j := journal{Committed: true, Dirs: a.pend.Dirs, Created: created}
	if err := a.step("committed"); err != nil {
		return journal{}, err
	}

	if err := writeJSON(a.p.journal(), j); err != nil {
		return journal{}, a.fail(err)
	}

	if err := a.step("commit-written"); err != nil {
		return journal{}, err
	}

	return j, nil
}

func (a *applier) absentDirs() ([]string, error) {
	var created []string

	for _, rel := range a.pend.Dirs {
		dir, err := dirOf(a.p.data, rel)
		if err != nil {
			return nil, err
		}

		if !exists(dir) {
			created = append(created, rel)
		}
	}

	return created, nil
}

func (a *applier) readJournal() (journal, error) {
	var j journal

	raw, err := os.ReadFile(a.p.journal())
	if errors.Is(err, fs.ErrNotExist) {
		return j, nil
	}

	if err != nil {
		return j, fmt.Errorf("restore: %w", err)
	}

	if err := jsonUnmarshal(raw, &j); err != nil || !slices.Equal(j.Dirs, a.pend.Dirs) {
		return journal{}, fmt.Errorf("%w: apply.json", ErrBadPending)
	}

	return j, nil
}

// build makes <dir>.restore-new for every directory from the staging tree, checking each staged
// file's sha256 on the way. The live data is not touched.
func (a *applier) build() error {
	for _, rel := range a.pend.Dirs {
		dir, err := dirOf(a.p.data, rel)
		if err != nil {
			return err
		}

		if err := os.RemoveAll(dir + newSuffix); err != nil {
			return fmt.Errorf("restore: %w", err)
		}

		if err := os.RemoveAll(dir + oldSuffix); err != nil { // no commit yet, so an old copy is a leftover
			return fmt.Errorf("restore: %w", err)
		}

		if err := a.buildOne(rel, dir); err != nil {
			return err
		}

		if err := a.step("built:" + rel); err != nil {
			return err
		}
	}

	return nil
}

func (a *applier) buildOne(rel, dir string) error {
	dst := dir + newSuffix
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return fmt.Errorf("restore: %w", err)
	}

	for _, f := range a.pend.Files {
		if dirOfPart(f.Path) != rel {
			continue
		}

		src := filepath.Join(a.p.tree(), filepath.FromSlash(f.Path))
		if err := copyChecked(src, filepath.Join(dst, filepath.FromSlash(relInDir(f.Path))), f); err != nil {
			return err
		}
	}

	if rel == instanceDir {
		return carryOver(dir, dst)
	}

	return nil
}

// carryOver copies the files of the instance directory that are not part of a set (locks, the
// migration journal, this machine's run history) into the new directory.
func carryOver(oldDir, newDir string) error {
	entries, err := os.ReadDir(oldDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("restore: %w", err)
	}

	for _, e := range entries {
		if !domain.InstanceRootSkipped(e.Name()) || !e.Type().IsRegular() {
			continue
		}

		info, err := e.Info()
		if err != nil {
			continue
		}

		if err := copyChecked(filepath.Join(oldDir, e.Name()), filepath.Join(newDir, e.Name()), StagedFile{Mode: uint32(info.Mode().Perm())}); err != nil {
			return err
		}
	}

	return nil
}

// copyChecked copies src to dst. When f.SHA256 is set the bytes are checked against it.
func copyChecked(src, dst string, f StagedFile) error {
	in, err := os.Open(src) //nolint:gosec // a path inside the staging tree or the data directory
	if err != nil {
		return fmt.Errorf("restore: %w", err)
	}

	defer func() { _ = in.Close() }()

	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return fmt.Errorf("restore: %w", err)
	}

	mode := fs.FileMode(f.Mode).Perm()
	if mode == 0 {
		mode = 0o600
	}

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode) //nolint:gosec // inside <dir>.restore-new
	if err != nil {
		return fmt.Errorf("restore: %w", err)
	}

	h := sha256.New()

	n, cerr := io.Copy(io.MultiWriter(out, h), in)
	if err := errors.Join(cerr, out.Chmod(mode), out.Sync(), out.Close()); err != nil {
		return fmt.Errorf("restore: %w", err)
	}

	if f.SHA256 != "" && (hex.EncodeToString(h.Sum(nil)) != f.SHA256 || n != f.Size) {
		return fmt.Errorf("%w: staged file %s changed after it was verified", domain.ErrTampered, f.Path)
	}

	return nil
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// swapAll replaces every directory, journaling each, then removes the old copies and the staging area.
func (a *applier) swapAll(j journal) error {
	for _, rel := range a.pend.Dirs {
		if slices.Contains(j.Done, rel) {
			continue
		}

		dir, err := dirOf(a.p.data, rel)
		if err != nil {
			return a.rollback(err)
		}

		if err := swapOne(dir); err != nil {
			return a.rollback(err)
		}

		if err := a.step("swapped:" + rel); err != nil {
			if errors.As(err, new(crash)) {
				return err
			}

			return a.rollback(err)
		}

		j.Done = append(j.Done, rel)
		if err := writeJSON(a.p.journal(), j); err != nil {
			return a.rollback(err)
		}

		if err := a.step("marked:" + rel); err != nil {
			return err
		}
	}

	if err := a.step("finalizing"); err != nil {
		return err
	}

	return a.finalize()
}

// swapOne moves <dir>.restore-new into place, keeping the live directory as <dir>.restore-old. It
// recognises every state a crash can leave, so a second call completes the first.
//
//nolint:gocyclo // one switch over the states a crash can leave
func swapOne(dir string) error {
	newDir, oldDir := dir+newSuffix, dir+oldSuffix
	hasNew, hasOld, hasDir := exists(newDir), exists(oldDir), exists(dir)

	switch {
	case hasOld && !hasDir && hasNew: // crashed between the two renames
		return renameSync(newDir, dir)
	case hasOld && hasDir && !hasNew: // already swapped
		return nil
	case !hasOld && !hasNew && hasDir: // already finished and cleaned up
		return nil
	case !hasOld && hasNew:
		if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
			return fmt.Errorf("restore: %w", err)
		}

		if hasDir {
			if err := renameSync(dir, oldDir); err != nil {
				return err
			}
		}

		return renameSync(newDir, dir)
	}

	return fmt.Errorf("%w: %s is in a state the swap does not know", ErrBadPending, filepath.Base(dir))
}

func renameSync(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return fmt.Errorf("restore: %w", err)
	}

	return atomicfile.SyncDir(filepath.Dir(to)) //nolint:wrapcheck // atomicfile's own error
}

func (a *applier) finalize() error {
	for _, rel := range a.pend.Dirs {
		dir, err := dirOf(a.p.data, rel)
		if err != nil {
			return err
		}

		if err := os.RemoveAll(dir + oldSuffix); err != nil {
			return fmt.Errorf("restore: %w", err)
		}
	}

	if err := os.Remove(a.p.pending()); err != nil { // the restore is done: it must never run again
		return fmt.Errorf("restore: %w", err)
	}

	return os.RemoveAll(a.p.root) //nolint:wrapcheck // the staging area is only a cache now
}

// rollback puts the old directories back after an error that is not a crash, then marks the
// restore failed so it is not retried at every start.
func (a *applier) rollback(cause error) error {
	for _, rel := range slices.Backward(a.pend.Dirs) {
		dir, err := dirOf(a.p.data, rel)
		if err != nil {
			continue
		}

		switch {
		case exists(dir + oldSuffix):
			_ = os.RemoveAll(dir + ".restore-failed")

			if exists(dir) {
				_ = os.Rename(dir, dir+".restore-failed")
			}

			_ = os.Rename(dir+oldSuffix, dir)
			_ = os.RemoveAll(dir + ".restore-failed")
		case slices.Contains(a.created, rel):
			// Newly created directory (no pre-existing live dir to restore): remove it cleanly.
			_ = os.RemoveAll(dir)
		}

		_ = os.RemoveAll(dir + newSuffix)
	}

	a.rolledBack = true

	return a.fail(fmt.Errorf("restore: the apply failed and the old data was put back: %w", cause))
}

// fail marks the staged restore failed (failed.json replaces pending.json) and returns err.
func (a *applier) fail(err error) error {
	if errors.As(err, new(crash)) {
		return err
	}

	_ = writeJSON(a.p.failed(), map[string]any{"error": err.Error(), "set_id": a.pend.SetID, "at": time.Now().UTC().Format(time.RFC3339)})
	_ = os.Remove(a.p.pending())
	_ = os.Remove(a.p.journal())
	_ = os.RemoveAll(a.p.tree())

	return err
}

// quarantine turns an unreadable pending.json into failed.json so the hub starts with its old data.
func quarantine(p paths, err error) error {
	_ = writeJSON(p.failed(), map[string]any{"error": err.Error(), "at": time.Now().UTC().Format(time.RFC3339)})
	_ = os.Remove(p.pending())
	_ = os.Remove(p.journal())
	_ = os.RemoveAll(p.tree())

	return err
}
