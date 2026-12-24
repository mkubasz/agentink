package specguard

import (
	"context"
	"path/filepath"

	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/gitworktree"
)

// Folder is where a checkout keeps the output of its checks and what
// fingerprints need, out of git.
const Folder = ".agentink/checks"

// Evidence is where screenshots and notes of what was seen are kept, out of git
// and so out of the code that a result belongs to.
const Evidence = ".data/qa"

// Fingerprint takes the id of the code in the checkout at root, without the paths of ignore.
func Fingerprint(ctx context.Context, root string, ignore []string) (gitrepo.Tree, error) {
	for _, folder := range []string{Folder, Evidence} {
		if err := gitworktree.Exclude(root, folder); err != nil {
			return gitrepo.Tree{}, err //nolint:wrapcheck // it says what it did
		}
	}

	return gitrepo.ReadTree(ctx, root, store(root), ignore) //nolint:wrapcheck // it says what it did
}

// Changed names the files that differ between two fingerprints taken in the
// checkout at root; it is false when that is not known.
func Changed(ctx context.Context, root, from, to string) ([]string, bool) {
	return gitrepo.ChangedBetween(ctx, root, store(root), from, to)
}

// Counts reports whether a fingerprint taken in the checkout at root covers the
// file at path, given from the root.
func Counts(ctx context.Context, root, fingerprint, path string) (bool, error) {
	return gitrepo.InTree(ctx, root, store(root), fingerprint, path) //nolint:wrapcheck // it says what it did
}

func store(root string) string { return filepath.Join(root, filepath.FromSlash(Folder)) }
