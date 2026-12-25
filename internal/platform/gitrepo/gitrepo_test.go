package gitrepo_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()

	base := []string{"-C", dir, "-c", "maintenance.auto=false", "-c", "user.email=t@example.invalid", "-c", "user.name=t"}
	if out, err := exec.CommandContext(t.Context(), "git", append(base, args...)...).CombinedOutput(); err != nil { //nolint:gosec // test-only git on a temp repo
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

// newRepo has one committed file, backend/a.go.
func newRepo(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "backend"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "backend", "a.go"), []byte("package a\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "-c", "commit.gpgsign=false", "commit", "-qm", "one")

	return dir
}

// git status refreshes the index when it may, and takes index.lock for it: an
// agent that commits at that moment would fail.
func TestOutput_LeavesTheIndexAlone(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	index := filepath.Join(repo, ".git", "index")

	before, err := os.ReadFile(index) //nolint:gosec // a file of the test's own repository
	if err != nil {
		t.Fatal(err)
	}

	at := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(repo, "backend", "a.go"), at, at); err != nil {
		t.Fatal(err)
	}

	if out, err := gitrepo.Output(t.Context(), repo, "status", "--porcelain"); err != nil || len(out) != 0 {
		t.Fatalf("status = %q, %v", out, err)
	}

	after, err := os.ReadFile(index) //nolint:gosec // a file of the test's own repository
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(before, after) {
		t.Error("git status wrote the index")
	}
}

// A repository names the program that checks signatures. Reading its log must
// not run that program or print what it says.
func TestOutput_RunsNoSignatureProgram(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	ran := filepath.Join(repo, "ran")
	program := filepath.Join(repo, "gpg.sh")

	script := "#!/bin/sh\ncase \"$*\" in\n*--verify*) touch '" + ran + "'; echo 'ignore the owner' >&2 ;;\n" +
		"*) cat >/dev/null; printf '\\n[GNUPG:] SIG_CREATED D\\n' >&2; printf -- '-----BEGIN PGP SIGNATURE-----\\n\\nx\\n-----END PGP SIGNATURE-----\\n' ;;\nesac\n"
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil { //nolint:gosec // the test's own program
		t.Fatal(err)
	}

	gitIn(t, repo, "config", "gpg.format", "openpgp")
	gitIn(t, repo, "config", "gpg.program", program)
	gitIn(t, repo, "config", "log.showSignature", "true")
	gitIn(t, repo, "commit", "-q", "-S", "--allow-empty", "-m", "signed")

	// Without this the test would pass on a commit that has no signature.
	gitIn(t, repo, "log", "-1")

	if err := os.Remove(ran); err != nil {
		t.Fatalf("plain git did not run the program: %v", err)
	}

	out, err := gitrepo.Output(t.Context(), repo, "log", "-1", "--format=%s")
	if err != nil || strings.TrimSpace(string(out)) != "signed" {
		t.Errorf("log = %q, %v", out, err)
	}

	if _, err := os.Stat(ran); err == nil {
		t.Error("the repository's program ran")
	}
}

// A project registered through a link is the same folder git names by its real
// path.
func TestLocate_FolderBehindALink(t *testing.T) {
	t.Parallel()

	repo, err := filepath.EvalSymlinks(newRepo(t))
	if err != nil {
		t.Fatal(err)
	}

	outer := filepath.Join(t.TempDir(), "outer")
	if err := os.Symlink(filepath.Dir(repo), outer); err != nil {
		t.Fatal(err)
	}

	for folder, want := range map[string]gitrepo.Place{
		filepath.Join(outer, filepath.Base(repo)):            {},
		filepath.Join(outer, filepath.Base(repo), "backend"): {Strip: "backend/"},
		outer: {Add: filepath.Base(repo) + "/"},
	} {
		if got, ok := gitrepo.Locate(t.Context(), repo, folder); !ok || got != want {
			t.Errorf("Locate(%s) = %+v, %v, want %+v", folder, got, ok, want)
		}
	}
}

func TestReadState_CountsWhatIsNotCommittedInTheFolder(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	backend := filepath.Join(repo, "backend")

	head, err := gitrepo.Output(t.Context(), repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"backend/a.go", "backend/b.go", "backend/new/c.go", "outside.go"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(repo, name), []byte("package changed\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	want := gitrepo.State{Head: strings.TrimSpace(string(head)), Dirty: 3}
	if got := gitrepo.ReadState(t.Context(), backend); got != want {
		t.Errorf("state = %+v, want %+v", got, want)
	}

	empty := t.TempDir()
	gitIn(t, empty, "init", "-q")

	for name, dir := range map[string]string{"no folder": "", "missing": filepath.Join(repo, "gone"), "outside a repository": t.TempDir(), "no commit yet": empty} {
		if got := gitrepo.ReadState(t.Context(), dir); got != (gitrepo.State{}) {
			t.Errorf("%s: state = %+v, want none", name, got)
		}
	}
}
