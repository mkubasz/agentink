package gitrepo_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

// trap makes a program that leaves a file when it runs and passes its input on.
func trap(t *testing.T, dir, name string) (program string, ran func() bool) {
	t.Helper()

	program, marker := filepath.Join(dir, name+".sh"), filepath.Join(dir, name+".ran")
	script := "#!/bin/sh\ntouch '" + marker + "'\nif [ -n \"$1\" ] && [ -f \"$1\" ]; then cat \"$1\"; else cat; fi\n"

	if err := os.WriteFile(program, []byte(script), 0o700); err != nil { //nolint:gosec // the test's own program
		t.Fatal(err)
	}

	return program, func() bool {
		_, err := os.Stat(marker)
		_ = os.Remove(marker)

		return err == nil
	}
}

func put(t *testing.T, repo, name, body string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func bytesOf(t *testing.T, path string) []byte {
	t.Helper()

	b, err := os.ReadFile(path) //nolint:gosec // a file of the test
	if err != nil {
		t.Fatal(err)
	}

	return b
}

func open(t *testing.T, dir string) *gitrepo.Reader {
	t.Helper()

	r, err := gitrepo.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}

	return r
}

const (
	diff   = "diff"
	head   = "HEAD"
	status = "status"
)

// readings is every kind of read the hub makes of a repository's contents.
var readings = map[string][]string{
	status:          {status, "--porcelain=v1", "-z", "--untracked-files=all"},
	diff:            {diff, head},
	"diff numstat":  {diff, "--numstat", head},
	"diff of trees": {diff, "HEAD~1", head},
	"log":           {"log", "-p", "--all"},
	"show":          {"show", head},
}

// A repository names programs in its own settings, and an agent may write them.
// Reading it must run none of them.
func TestSafeRead_RunsNoProgramOfTheRepository(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		attribute string
		config    func(program string) [][2]string
		plain     []string // the plain git command that springs the trap
	}{
		"clean": {
			attribute: "filter=trap",
			config:    func(p string) [][2]string { return [][2]string{{"filter.trap.clean", p}} },
			plain:     []string{diff, head},
		},
		"a clean filter with an odd name": {
			attribute: "filter=o=d.d",
			config: func(p string) [][2]string {
				return [][2]string{{"filter.o=d.d.clean", p}, {"filter.o=d.d.required", "true"}}
			},
			plain: []string{diff, head},
		},
		"process": {
			attribute: "filter=trap",
			config:    func(p string) [][2]string { return [][2]string{{"filter.trap.process", p}} },
			plain:     []string{diff, head},
		},
		"textconv": {
			attribute: "diff=trap",
			config:    func(p string) [][2]string { return [][2]string{{"diff.trap.textconv", p}} },
			plain:     []string{diff, head},
		},
		"diff driver": {
			attribute: "diff=trap",
			config:    func(p string) [][2]string { return [][2]string{{"diff.trap.command", p}} },
			plain:     []string{diff, head},
		},
		"external diff": {
			config: func(p string) [][2]string { return [][2]string{{"diff.external", p}} },
			plain:  []string{diff, head},
		},
		"file monitor": {
			config: func(p string) [][2]string { return [][2]string{{"core.fsmonitor", p}} },
			plain:  []string{status},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			repo := newRepo(t)
			put(t, repo, "a.txt", "one\n")

			if tc.attribute != "" {
				put(t, repo, ".gitattributes", "*.txt "+tc.attribute+"\n")
			}

			gitIn(t, repo, "add", "-A")
			gitIn(t, repo, "-c", "commit.gpgsign=false", "commit", "-qm", "two")

			program, ran := trap(t, t.TempDir(), "trap")
			for _, kv := range tc.config(program) {
				gitIn(t, repo, "config", kv[0], kv[1])
			}

			put(t, repo, "a.txt", "one\ntwo\n")

			// Without this the test would pass on a trap that nothing springs.
			_ = gitrepo.Command(t.Context(), repo, append([]string{"-c", "core.fsmonitor=" + monitorOf(name, program)}, tc.plain...)...).Run()

			if !ran() {
				t.Fatalf("plain git %v did not run the program", tc.plain)
			}

			r := open(t, repo)

			for what, args := range readings {
				if _, err := r.Output(t.Context(), args...); err != nil {
					t.Errorf("%s: %v", what, err)
				}

				if ran() {
					t.Errorf("%s ran the repository's program", what)
				}
			}

			if got, err := r.File(t.Context(), head, "a.txt", 1<<10); err != nil || string(got) != "one\n" {
				t.Errorf("a.txt at HEAD = %q, %v", got, err)
			}

			if state := gitrepo.ReadState(t.Context(), repo); state.Dirty != 1 {
				t.Errorf("state = %+v, want one uncommitted path", state)
			}

			if ran() {
				t.Error("reading a file or the state ran the repository's program")
			}
		})
	}
}

// monitorOf is the file monitor plain git gets: the trap in its own case only.
func monitorOf(name, program string) string {
	if name == "file monitor" {
		return program
	}

	return "false"
}

// A filter that must succeed stops git when it is only made empty.
func TestSafeRead_RequiredFilterDoesNotStopTheRead(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	put(t, repo, "a.txt", "one\n")
	put(t, repo, ".gitattributes", "*.txt filter=must\n")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "-c", "commit.gpgsign=false", "commit", "-qm", "two")
	gitIn(t, repo, "config", "filter.must.clean", "false")
	gitIn(t, repo, "config", "filter.must.required", "true")
	put(t, repo, "a.txt", "one\ntwo\n")

	out, err := open(t, repo).Output(t.Context(), diff, "--numstat", head)
	if err != nil || strings.TrimSpace(string(out)) != "1\t0\ta.txt" {
		t.Errorf("numstat = %q, %v", out, err)
	}
}

// The agent may be committing in the same repository: a read neither writes the
// index nor needs its lock.
func TestSafeRead_LeavesTheIndexAndItsLockAlone(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	index := filepath.Join(repo, ".git", "index")

	hooks := filepath.Join(repo, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o750); err != nil {
		t.Fatal(err)
	}

	hook, ran := trap(t, t.TempDir(), "hook")
	if err := os.Symlink(hook, filepath.Join(hooks, "post-index-change")); err != nil {
		t.Fatal(err)
	}

	// The same content with another time makes git want to refresh the index.
	at := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(repo, "backend", "a.go"), at, at); err != nil {
		t.Fatal(err)
	}

	before, r := bytesOf(t, index), open(t, repo)

	read := func(when string) {
		for what, args := range map[string][]string{status: readings[status], diff: readings[diff]} {
			if _, err := r.Output(t.Context(), args...); err != nil {
				t.Errorf("%s %s: %v", what, when, err)
			}
		}

		if !bytes.Equal(before, bytesOf(t, index)) {
			t.Errorf("a read %s wrote the index", when)
		}
	}

	read("with no lock")

	put(t, repo, filepath.Join(".git", "index.lock"), "")

	lock := index + ".lock"

	read("beside a lock")

	if _, err := os.Stat(lock); err != nil {
		t.Errorf("the lock of somebody else is gone: %v", err)
	}

	if ran() {
		t.Error("a read ran a hook")
	}
}

func TestSafeRead_File(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	put(t, repo, "[id].js", "x\n")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "-c", "commit.gpgsign=false", "commit", "-qm", "two")

	r := open(t, filepath.Join(repo, "backend")) // paths are the repository's, wherever it was opened

	for path, want := range map[string]string{"backend/a.go": "package a\n", "[id].js": "x\n"} {
		if got, err := r.File(t.Context(), head, path, 1<<10); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v, want %q", path, got, err, want)
		}
	}

	if _, err := r.File(t.Context(), "HEAD~1", "[id].js", 1<<10); err == nil {
		t.Error("a file that was not there yet has a version")
	}

	if _, err := gitrepo.Open(t.Context(), t.TempDir()); err == nil {
		t.Error("a folder outside a repository opened")
	}
}

// A submodule has settings of its own, which the reader does not empty.
func TestSafeRead_LooksIntoNoSubmodule(t *testing.T) {
	t.Parallel()

	repo, inner := newRepo(t), newRepo(t)
	gitIn(t, repo, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", inner, "sub")
	gitIn(t, repo, "-c", "commit.gpgsign=false", "commit", "-qm", "sub")

	sub := filepath.Join(repo, "sub")
	program, ran := trap(t, t.TempDir(), "trap")

	gitIn(t, sub, "config", "filter.trap.clean", program)
	put(t, sub, ".gitattributes", "*.go filter=trap\n")
	put(t, sub, filepath.Join("backend", "a.go"), "package b\n")

	gitIn(t, repo, status)

	if !ran() {
		t.Fatal("plain git does not run the program, so the test shows nothing")
	}

	r := open(t, repo)

	for what, args := range readings {
		if _, err := r.Output(t.Context(), args...); err != nil {
			t.Errorf("%s: %v", what, err)
		}

		if ran() {
			t.Errorf("%s ran a program of the submodule", what)
		}
	}
}

// A partial clone gets what it lacks from its remote, with a program that the
// settings name.
func TestSafeRead_FetchesNothing(t *testing.T) {
	t.Parallel()

	origin, clone := newRepo(t), filepath.Join(t.TempDir(), "clone")
	gitIn(t, origin, "config", "uploadpack.allowFilter", "true")
	gitIn(t, origin, "clone", "-q", "--no-checkout", "--filter=blob:none", "file://"+origin, clone)

	program, ran := trap(t, t.TempDir(), "trap")
	gitIn(t, clone, "config", "remote.origin.uploadpack", program+" </dev/null; false") // it answers nothing

	if _, err := open(t, clone).File(t.Context(), head, "backend/a.go", 1<<10); err == nil {
		t.Error("a file that the clone lacks was read")
	}

	if ran() {
		t.Error("the read ran the program that fetches")
	}

	if _, err := gitrepo.Output(t.Context(), clone, "cat-file", "blob", "HEAD:backend/a.go"); err == nil || !ran() {
		t.Error("plain git does not run the program, so the test shows nothing")
	}
}
