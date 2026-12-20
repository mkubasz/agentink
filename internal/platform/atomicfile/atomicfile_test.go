package atomicfile_test

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/atomicfile"
)

// TestWrite_NeverTouchesTheOldContent: whoever opened the file before reads what
// was there, which a write in place would have destroyed.
func TestWrite_NeverTouchesTheOldContent(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "x.json")
	if err := atomicfile.Write(path, []byte("old")); err != nil {
		t.Fatal(err)
	}

	before, err := os.Open(path) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	defer before.Close() //nolint:errcheck // only read

	if err := atomicfile.Write(path, []byte("new")); err != nil {
		t.Fatal(err)
	}

	if got, err := io.ReadAll(before); err != nil || string(got) != "old" {
		t.Fatalf("the old file now reads %q, %v", got, err)
	}
}

func TestWrite_ReplacesAndLeavesNothingBehind(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "a", "b")
	path := filepath.Join(dir, "x.json")

	for _, want := range []string{"first, and longer", "second"} {
		if err := atomicfile.Write(path, []byte(want)); err != nil {
			t.Fatal(err)
		}

		if got, err := os.ReadFile(path); err != nil || string(got) != want { //nolint:gosec // the test's own file
			t.Fatalf("content = %q, %v", got, err)
		}
	}

	// A target that cannot be replaced: the new text does not stay beside it.
	if err := os.Mkdir(filepath.Join(dir, "taken"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "taken", "in"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := atomicfile.Write(filepath.Join(dir, "taken"), []byte("x")); err == nil {
		t.Fatal("a directory was replaced")
	}

	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("left in the directory: %v, %v", entries, err)
	}

	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v", info, err)
	}
}
