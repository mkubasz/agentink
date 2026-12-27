package observed

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mkubasz/agentink/internal/platform/gitworktree"
)

// AgyHooksPath is agy's workspace hooks file, relative to the launch's cwd.
var AgyHooksPath = filepath.Join(".agents", "hooks.json")

// errForeignAgyHooks: the workspace already has a hooks.json the hub did not
// write; it is left alone and the mission runs without a timeline.
var errForeignAgyHooks = errors.New("agy hooks: .agents/hooks.json exists and is not the hub's; left as it is")

// EnsureAgyHooks writes `<cwd>/.agents/hooks.json` for agy (DP3 A) unless it
// is there already, never over a file the hub did not write, and lists it in
// the repository's info/exclude so it stays out of git status. A folder in
// no repository gets the file alone.
func EnsureAgyHooks(cwd string) error {
	if cwd == "" || !filepath.IsAbs(cwd) {
		return fmt.Errorf("agy hooks: cwd %q is not absolute", cwd)
	}

	want := AgyHookFile()
	path := filepath.Join(cwd, AgyHooksPath)

	switch have, err := os.ReadFile(path); { //nolint:gosec // the launch's own cwd
	case err == nil && !bytes.Equal(have, want):
		if !IsHubManagedAgyHooksFile(have) {
			return errForeignAgyHooks
		}
	case errors.Is(err, fs.ErrNotExist):
		if err := writeNewFile(path, want); err != nil {
			return err
		}
	case err != nil:
		return fmt.Errorf("agy hooks: %w", err)
	}

	return gitworktree.Exclude(cwd, AgyHooksPath)
}

// writeNewFile creates path with b; an existing file is never replaced.
func writeNewFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // a project folder, read by agy
		return fmt.Errorf("agy hooks: %w", err)
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // project config agy reads, no secret in it
	if err != nil {
		return fmt.Errorf("agy hooks: %w", err)
	}

	_, werr := f.Write(b)

	if err := errors.Join(werr, f.Close()); err != nil {
		return fmt.Errorf("agy hooks: %w", err)
	}

	return nil
}
