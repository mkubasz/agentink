package gitrepo

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // git's own object id, not a security measure
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// git's modes of what a tree holds.
const (
	modeFile       = "100644"
	modeExecutable = "100755"
	modeSymlink    = "120000"
	modeSubmodule  = "160000"
)

var (
	// ErrOtherRepository means that a folder is no checkout of the project's repository.
	ErrOtherRepository = errors.New("not a checkout of the project's repository")

	objectID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
)

// Checkout is a working tree of a project's repository; Prefix is where the
// project's folder lies in it ("backend/", empty for the root).
type Checkout struct{ Root, Prefix string }

// CheckoutOf finds the checkout around dir for the project in folder: the
// project's own or a worktree of it. Links are resolved. It is
// ErrOtherRepository for every other folder.
func CheckoutOf(ctx context.Context, dir, folder string) (Checkout, error) {
	top, err := Output(ctx, dir, "rev-parse", "--path-format=absolute", "--show-toplevel")
	if err != nil {
		if ctx.Err() != nil {
			return Checkout{}, err
		}

		return Checkout{}, fmt.Errorf("%w: %s: %w", ErrOtherRepository, dir, err)
	}

	root, err := filepath.EvalSymlinks(strings.TrimSuffix(string(top), "\n"))
	if err != nil {
		return Checkout{}, fmt.Errorf("gitrepo: %w", err)
	}

	if folder, err = filepath.EvalSymlinks(folder); err != nil {
		return Checkout{}, fmt.Errorf("gitrepo: %w", err)
	}

	prefix, same := prefixInSameRepo(ctx, root, folder)
	if !same {
		if err := ctx.Err(); err != nil {
			return Checkout{}, fmt.Errorf("gitrepo: %w", err)
		}

		return Checkout{}, fmt.Errorf("%w: %s", ErrOtherRepository, dir)
	}

	return Checkout{Root: root, Prefix: prefix}, nil
}

// Tree is the content of a checkout at one moment.
type Tree struct {
	ID string
	// Nested are the other repositories inside the checkout, which ID leaves out.
	Nested []string
}

// ReadTree takes the id of what the checkout at root holds on disk: its tracked
// files and the untracked ones that git does not ignore, by name, mode and
// content. An entry of ignore is a path from the root, a folder when it ends in
// "/". Git's cached state is not trusted, so a file that was only touched
// changes nothing and a hidden edit counts.
//
// It writes to store only: the trees by which ChangedBetween names files later.
func ReadTree(ctx context.Context, root, store string, ignore []string) (Tree, error) {
	git, err := openStore(ctx, root, store)
	if err != nil {
		return Tree{}, err
	}

	if rel, err := filepath.Rel(root, store); err == nil && filepath.IsLocal(rel) {
		ignore = append(slices.Clone(ignore), filepath.ToSlash(rel)+"/")
	}

	files, nested, err := git.files(ctx, root, ignore)
	if err != nil {
		return Tree{}, err
	}

	id, err := git.writeTree(ctx, files)

	return Tree{ID: id, Nested: nested}, err
}

// ChangedBetween names the files that differ between two trees ReadTree took
// with this store, sorted. It is false when one of them is gone.
func ChangedBetween(ctx context.Context, root, store, from, to string) ([]string, bool) {
	if !objectID.MatchString(from) || !objectID.MatchString(to) {
		return nil, false
	}

	git, err := openStore(ctx, root, store)
	if err != nil {
		return nil, false
	}

	out, err := git.run(ctx, nil, nil, "diff-tree", "-r", "-z", "--name-only", "--no-renames", from, to)
	if err != nil {
		return nil, false
	}

	files := names(out)
	slices.Sort(files)

	return files, true
}

// InTree reports whether a tree ReadTree took with this store holds the file at name.
func InTree(ctx context.Context, root, store, tree, name string) (bool, error) {
	git, err := openStore(ctx, root, store)
	if err != nil {
		return false, err
	}

	out, err := git.run(ctx, nil, nil, "ls-tree", "-r", "-z", "--name-only", "--full-tree", tree)

	return slices.Contains(names(out), name), err
}

// treeStore runs git for a checkout with its new objects kept in a folder of ours.
type treeStore struct {
	root, dir string
	env       []string
	newHash   func() hash.Hash
}

func openStore(ctx context.Context, root, dir string) (*treeStore, error) {
	r, err := Open(ctx, root)
	if err != nil {
		return nil, err
	}

	format, err := r.Output(ctx, "rev-parse", "--show-object-format")
	if err != nil {
		return nil, err
	}

	objects := filepath.Join(dir, "objects")
	if err := os.MkdirAll(objects, 0o700); err != nil {
		return nil, fmt.Errorf("gitrepo: %w", err)
	}

	s := &treeStore{root: root, dir: dir, env: append(r.Settings(), "GIT_OBJECT_DIRECTORY="+objects), newHash: sha1.New}
	if strings.TrimSpace(string(format)) == "sha256" {
		s.newHash = sha256.New
	}

	return s, nil
}

func (s *treeStore) run(ctx context.Context, env []string, stdin io.Reader, args ...string) ([]byte, error) {
	// A split index would put its shared half into .git.
	cmd := Command(ctx, s.root, slices.Concat([]string{"-c", "core.splitIndex=false", "-c", "index.sparse=false"}, args)...)
	cmd.Env = slices.Concat(cmd.Env, s.env, env)
	cmd.Stdin = stdin

	return output(cmd, args[0])
}

// writeTree makes a tree of the files through an index of its own. The files'
// contents are not stored, so the tree holds their ids only.
func (s *treeStore) writeTree(ctx context.Context, files []treeFile) (string, error) {
	tmp, err := os.MkdirTemp(s.dir, "index-")
	if err != nil {
		return "", fmt.Errorf("gitrepo: %w", err)
	}

	defer os.RemoveAll(tmp) //nolint:errcheck // a leftover is an empty index in our own folder

	var list bytes.Buffer

	for _, f := range files {
		fmt.Fprintf(&list, "%s %s\t%s\x00", f.mode, f.id, f.path)
	}

	index := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}
	if _, err := s.run(ctx, index, &list, "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}

	id, err := s.run(ctx, index, nil, "write-tree", "--missing-ok")

	return strings.TrimSpace(string(id)), err
}

type treeFile struct{ mode, id, path string }

// files are the checkout's files with their ids, and the repositories inside it.
func (s *treeStore) files(ctx context.Context, root string, ignore []string) ([]treeFile, []string, error) {
	tracked, err := s.run(ctx, nil, nil, "ls-files", "-z", "--stage")
	if err != nil {
		return nil, nil, err
	}

	untracked, err := s.run(ctx, nil, nil, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return nil, nil, err
	}

	var (
		submodules = map[string]string{}
		paths      []string
		nested     []string
	)

	for _, entry := range names(tracked) {
		meta, name, _ := strings.Cut(entry, "\t")
		if fields := strings.Fields(meta); len(fields) > 1 && fields[0] == modeSubmodule {
			submodules[name] = fields[1]
		}

		paths = append(paths, name)
	}

	for _, name := range names(untracked) {
		if strings.HasSuffix(name, "/") {
			nested = append(nested, name)
		} else {
			paths = append(paths, name)
		}
	}

	slices.Sort(paths)

	folders := realFolders{root: root, known: map[string]bool{".": true}}
	files := make([]treeFile, 0, len(paths))

	for _, name := range slices.Compact(paths) {
		// A tracked file behind a link is a file of somewhere else.
		if ignored(name, ignore) || !folders.has(path.Dir(name)) {
			continue
		}

		f, ok, err := s.file(ctx, root, name, submodules[name])
		if err != nil {
			return nil, nil, err
		}

		if ok {
			files = append(files, f)
		}
	}

	return files, nested, nil
}

// file reads one path; it is false for one that is not there as a file.
func (s *treeStore) file(ctx context.Context, root, name, commit string) (treeFile, bool, error) {
	at := filepath.Join(root, filepath.FromSlash(name))

	info, err := os.Lstat(at)
	if errors.Is(err, fs.ErrNotExist) {
		return treeFile{}, false, nil
	}

	if err != nil {
		return treeFile{}, false, fmt.Errorf("gitrepo: %w", err)
	}

	f := treeFile{path: name, mode: modeFile}

	switch {
	case info.IsDir() && commit != "":
		f.mode, f.id = modeSubmodule, submoduleCommit(ctx, at, commit)

		return f, true, nil
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(at)
		if err != nil {
			return treeFile{}, false, fmt.Errorf("gitrepo: %w", err)
		}

		f.mode = modeSymlink
		f.id, err = s.blob(strings.NewReader(target), int64(len(target)))

		return f, true, err
	case !info.Mode().IsRegular():
		return treeFile{}, false, nil
	case info.Mode()&0o100 != 0:
		f.mode = modeExecutable
	}

	f.id, err = s.fileBlob(at)
	if err != nil {
		return treeFile{}, false, fmt.Errorf("gitrepo: %s: %w", name, err)
	}

	return f, true, nil
}

func (s *treeStore) fileBlob(at string) (string, error) {
	file, err := os.Open(at) //nolint:gosec // a file git lists in the checkout
	if err != nil {
		return "", err //nolint:wrapcheck // the caller names the file
	}

	defer file.Close() //nolint:errcheck // only read

	info, err := file.Stat()
	if err != nil {
		return "", err //nolint:wrapcheck // the caller names the file
	}

	return s.blob(file, info.Size())
}

// blob is the id git gives to a file with this content.
func (s *treeStore) blob(content io.Reader, size int64) (string, error) {
	h := s.newHash()
	fmt.Fprintf(h, "blob %d\x00", size)

	n, err := io.Copy(h, content)
	if err != nil {
		return "", err //nolint:wrapcheck // the caller names the file
	}

	if n != size {
		return "", errors.New("the file changed while it was read")
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

// submoduleCommit is the commit checked out in a submodule, or the one the
// project asks for when nothing is checked out there.
func submoduleCommit(ctx context.Context, dir, asked string) string {
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		return asked
	}

	head, err := Output(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		return asked
	}

	return strings.TrimSpace(string(head))
}

// realFolders remembers which folders of a checkout are reached without a link.
type realFolders struct {
	root  string
	known map[string]bool
}

func (r realFolders) has(dir string) bool {
	if is, seen := r.known[dir]; seen {
		return is
	}

	is := r.has(path.Dir(dir))
	if is {
		info, err := os.Lstat(filepath.Join(r.root, filepath.FromSlash(dir)))
		is = err == nil && info.IsDir()
	}

	r.known[dir] = is

	return is
}

func ignored(name string, ignore []string) bool {
	return slices.ContainsFunc(ignore, func(entry string) bool {
		return name == entry || strings.HasSuffix(entry, "/") && strings.HasPrefix(name, entry)
	})
}

// names splits what git prints with -z.
func names(out []byte) []string {
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 })
}
