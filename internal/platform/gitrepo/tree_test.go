package gitrepo_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

// edited is the file the tests change.
const edited = "a.txt"

func treeOf(t *testing.T, root string) gitrepo.Tree {
	t.Helper()

	tree, err := gitrepo.ReadTree(t.Context(), root, filepath.Join(root, ".agentink", "checks"), []string{"docs/", "NOTES"})
	if err != nil {
		t.Fatal(err)
	}

	return tree
}

func write(t *testing.T, root, rel, text string) {
	t.Helper()

	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func treeRepo(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	gitIn(t, root, "init", "-q")
	write(t, root, ".gitignore", "*.log\n.agentink/checks\n")
	write(t, root, ".gitattributes", "* text=auto\n")
	write(t, root, edited, "a\n")
	write(t, root, "dir/b.txt", "b\n")
	write(t, root, "kept.log", "tracked though ignored\n")
	write(t, root, "docs/x.md", "x\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "add", "-f", "kept.log")
	gitIn(t, root, "commit", "-qm", "one")

	return root
}

func TestReadTree_SameContentSameID(t *testing.T) {
	t.Parallel()

	root := treeRepo(t)
	first := treeOf(t, root).ID

	// In this order: the commit takes in what the writes left.
	for _, c := range []struct {
		name   string
		change func()
	}{
		{"an ignored folder", func() { write(t, root, "docs/x.md", "y\n") }},
		{"an ignored file", func() { write(t, root, "NOTES", "y\n") }},
		{"a file git ignores", func() { write(t, root, "run.log", "y\n") }},
		{"its own folder", func() { write(t, root, ".agentink/checks/G1.log", "y\n") }},
		{"a stage", func() { gitIn(t, root, "add", ".") }},
		{"a commit", func() { gitIn(t, root, "commit", "-qm", "two") }},
	} {
		c.change()

		if got := treeOf(t, root).ID; got != first {
			t.Fatalf("%s changed the id", c.name)
		}
	}

	clone := filepath.Join(t.TempDir(), "clone")
	gitIn(t, root, "worktree", "add", "-q", clone)

	if got := treeOf(t, clone).ID; got != first {
		t.Fatal("a worktree with the same files has another id")
	}
}

func TestReadTree_EveryChangeIsSeen(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		change func(t *testing.T, root string)
		files  []string
	}{
		"edit":             {func(t *testing.T, root string) { t.Helper(); write(t, root, edited, "b\n") }, []string{edited}},
		"line endings":     {func(t *testing.T, root string) { t.Helper(); write(t, root, edited, "a\r\n") }, []string{edited}},
		"new":              {func(t *testing.T, root string) { t.Helper(); write(t, root, "n w\nx.txt", "n") }, []string{"n w\nx.txt"}},
		"tracked, ignored": {func(t *testing.T, root string) { t.Helper(); write(t, root, "kept.log", "z") }, []string{"kept.log"}},
		"deleted":          {func(t *testing.T, root string) { t.Helper(); remove(t, root, edited) }, []string{edited}},
		"executable":       {func(t *testing.T, root string) { t.Helper(); executable(t, root, edited) }, []string{edited}},
		"file to folder":   {func(t *testing.T, root string) { t.Helper(); remove(t, root, edited); write(t, root, "a.txt/c", "c") }, []string{edited, "a.txt/c"}},
		"folder to symlink": {func(t *testing.T, root string) {
			t.Helper()
			remove(t, root, "dir")
			write(t, root, "docs/b.txt", "b\n")
			link(t, root, "docs", "dir")
		}, []string{"dir", "dir/b.txt"}},
		"hidden from git": {func(t *testing.T, root string) {
			t.Helper()
			gitIn(t, root, "update-index", "--assume-unchanged", edited)
			write(t, root, edited, "b\n")
		}, []string{edited}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := treeRepo(t)
			before := treeOf(t, root)

			c.change(t, root)

			after := treeOf(t, root)
			if before.ID == after.ID {
				t.Fatal("the id is the same")
			}

			files, known := gitrepo.ChangedBetween(t.Context(), root, filepath.Join(root, ".agentink", "checks"), before.ID, after.ID)
			if !known || !slices.Equal(files, c.files) {
				t.Fatalf("changed %q (known %v), want %q", files, known, c.files)
			}
		})
	}
}

// Reading a tree writes nothing into the repository, runs none of its programs, and
// names a repository inside the folder.
func TestReadTree_LeavesTheRepositoryAlone(t *testing.T) {
	t.Parallel()

	root := treeRepo(t)
	ran := filepath.Join(t.TempDir(), "ran")
	gitIn(t, root, "config", "filter.x.clean", "touch "+ran+"; cat")
	gitIn(t, root, "config", "core.splitIndex", "true")
	write(t, root, ".gitattributes", "* filter=x\n")
	write(t, root, ".git/hooks/post-index-change", "#!/bin/sh\ntouch "+ran+"\n")
	executable(t, root, ".git/hooks/post-index-change")
	write(t, root, "new.txt", "not in git yet\n")
	gitIn(t, root, "init", "-q", filepath.Join(root, "inner"))
	write(t, root, "inner/f", "f")

	before := listing(t, filepath.Join(root, ".git"))
	tree := treeOf(t, root)

	if after := listing(t, filepath.Join(root, ".git")); !slices.Equal(before, after) {
		t.Fatalf(".git changed:\n%v\n%v", before, after)
	}

	if _, err := os.Stat(ran); err == nil {
		t.Fatal("a program of the repository ran")
	}

	if !slices.Equal(tree.Nested, []string{"inner/"}) {
		t.Fatalf("nested: %v", tree.Nested)
	}

	if _, known := gitrepo.ChangedBetween(t.Context(), root, filepath.Join(root, ".agentink", "checks"), strings.Repeat("1", 40), tree.ID); known {
		t.Fatal("a tree that is gone has no list of files")
	}
}

func TestCheckoutOf(t *testing.T) {
	t.Parallel()

	root := treeRepo(t)
	tree := filepath.Join(t.TempDir(), "tree")
	gitIn(t, root, "worktree", "add", "-q", tree)

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(tree, link); err != nil {
		t.Fatal(err)
	}

	resolved, err := filepath.EvalSymlinks(tree)
	if err != nil {
		t.Fatal(err)
	}

	got, err := gitrepo.CheckoutOf(t.Context(), filepath.Join(link, "dir"), filepath.Join(root, "dir"))
	if err != nil || got != (gitrepo.Checkout{Root: resolved, Prefix: "dir/"}) {
		t.Fatalf("%+v %v", got, err)
	}

	for _, dir := range []string{treeRepo(t), t.TempDir()} {
		if _, err := gitrepo.CheckoutOf(t.Context(), dir, root); err == nil {
			t.Fatalf("%s is no checkout of the project", dir)
		}
	}
}

func remove(t *testing.T, root, rel string) {
	t.Helper()

	if err := os.RemoveAll(filepath.Join(root, rel)); err != nil {
		t.Fatal(err)
	}
}

func executable(t *testing.T, root, rel string) {
	t.Helper()

	if err := os.Chmod(filepath.Join(root, rel), 0o700); err != nil { //nolint:gosec // the test needs an executable file
		t.Fatal(err)
	}
}

func link(t *testing.T, root, target, rel string) {
	t.Helper()

	if err := os.Symlink(target, filepath.Join(root, rel)); err != nil {
		t.Fatal(err)
	}
}

func listing(t *testing.T, dir string) []string {
	t.Helper()

	out, err := exec.CommandContext(t.Context(), "find", dir, "-type", "f", "-exec", "cksum", "{}", "+").Output() //nolint:gosec // the test's own folder
	if err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(string(out), "\n")
	slices.Sort(lines)

	return lines
}
