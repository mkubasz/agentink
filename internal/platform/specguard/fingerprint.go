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

// Fingerprint takes the id of the code in the checkout at root, without the paths of ignore.
func Fingerprint(ctx context.Context, root string, ignore []string) (gitrepo.Tree, error) {
	if err := gitworktree.Exclude(root, Folder); err != nil {
		return gitrepo.Tree{}, err //nolint:wrapcheck // it says what it did
	}

	return gitrepo.ReadTree(ctx, root, store(root), ignore) //nolint:wrapcheck // it says what it did
}

// Changed names the files that differ between two fingerprints taken in the
// checkout at root; it is false when that is not known.
func Changed(ctx context.Context, root, from, to string) ([]string, bool) {
	return gitrepo.ChangedBetween(ctx, root, store(root), from, to)
}

func store(root string) string { return filepath.Join(root, filepath.FromSlash(Folder)) }
