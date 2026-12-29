package cli

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/cli/spec"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/config"
)

const shopMap = `{"production_ref":"origin/main","modules":[
 {"path":"core","name":"Event log","importance":"high","priority":"high","note":"append only","dependencies":[{"project":"ocr","path":"api","note":"shape"}]},
 {"path":"core/gen","importance":"low"},
 {"path":"old","importance":"high"}]}`

// moduleHub serves a hub that knows the project shop at folder with the map
// given ("" for none). Only the panel's side writes a map, so the test uses it.
func moduleHub(t *testing.T, folder, modules string) string {
	t.Helper()

	a, err := app.New(config.Config{DataDir: filepath.Join(t.TempDir(), "data")}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	socket := filepath.Join(shortSocketDir(t), "d.sock")
	serveOn(t, socket, a.Handler())

	for slug, path := range map[string]string{"shop": folder, "ocr": t.TempDir()} {
		if r := ink(socket, nil, "/", "", "project", "add", path, "--slug", slug); r.code != clikit.ExitOK {
			t.Fatalf("project add %s: %+v", slug, r)
		}
	}

	if modules != "" {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "http://127.0.0.1/v1/projects/shop/modules", strings.NewReader(modules))
		req.RemoteAddr = "127.0.0.1:1"
		req.Header.Set("Content-Type", "application/json")

		rec := httptest.NewRecorder()
		a.WebHandler().ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("put map = %d %s", rec.Code, rec.Body)
		}
	}

	return socket
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()

	base := []string{"-C", dir, "-c", "maintenance.auto=false", "-c", "user.email=t@example.invalid", "-c", "user.name=t", "-c", "commit.gpgsign=false"}
	if out, err := exec.CommandContext(t.Context(), "git", append(base, args...)...).CombinedOutput(); err != nil { //nolint:gosec // test-only git on a temp repo
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func put(t *testing.T, root string, files ...string) {
	t.Helper()

	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(t.Name()+f+root), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// moduleRepo is a repository whose backend folder is the project shop.
func moduleRepo(t *testing.T) (root, project string) {
	t.Helper()

	root = t.TempDir()
	gitIn(t, root, "init", "-q")
	put(t, root, "backend/core/log.go", "backend/core/gen/out.go", "backend/other.go", "core/elsewhere.go")
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-qm", "one")

	return root, filepath.Join(root, "backend")
}

func moduleJSON(t *testing.T, r result) spec.ModuleListing {
	t.Helper()

	var out spec.ModuleListing
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil || r.code != clikit.ExitOK {
		t.Fatalf("code=%d err=%v stdout=%s stderr=%s", r.code, err, r.stdout, r.stderr)
	}

	return out
}

func changedPaths(l spec.ModuleListing) []string {
	out := make([]string, 0, len(l.ChangedCritical))
	for _, f := range l.ChangedCritical {
		out = append(out, f.Path+" "+f.Module)
	}

	return out
}

// The command tells, and never stops anyone: a changed critical module is
// still exit 0.
func TestModuleLs_MapAndChangedCriticalFiles(t *testing.T) {
	t.Parallel()

	root, project := moduleRepo(t)
	socket := moduleHub(t, project, shopMap)
	// One more line in each, and a new file.
	put(t, root, "backend/core/nowy plik.go")

	for _, f := range []string{"backend/core/log.go", "backend/core/gen/out.go", "backend/other.go", "core/elsewhere.go"} {
		if err := os.WriteFile(filepath.Join(root, f), []byte("changed"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	r := ink(socket, nil, filepath.Join(project, "core"), "", "module", "ls")
	if r.code != clikit.ExitOK {
		t.Fatalf("code = %d, stderr = %s", r.code, r.stderr)
	}

	want := `shop · 3 modules · production branch origin/main
! core  Event log · critical · in progress — append only
    depends on ocr · api · not in that project now — shape
! old  critical · not in the project now
  core/gen
Uncommitted files of critical modules (2):
  core/log.go  Event log
  core/nowy plik.go  Event log
`
	if r.stdout != want {
		t.Errorf("stdout =\n%s\nwant\n%s", r.stdout, want)
	}

	got := moduleJSON(t, ink(socket, nil, project, "", "module", "ls", "--json"))
	if rows := changedPaths(got); !slices.Equal(rows, []string{"core/log.go Event log", "core/nowy plik.go Event log"}) || got.Revision != 1 || len(got.Modules) != 3 {
		t.Errorf("json = %+v", got)
	}
}

// A worktree lies outside the project folder: named with --project, it shows
// its own changes and not those of the main checkout.
func TestModuleLs_Worktree(t *testing.T) {
	t.Parallel()

	root, project := moduleRepo(t)
	tree := filepath.Join(t.TempDir(), "tree")
	gitIn(t, root, "worktree", "add", "-q", tree)

	socket := moduleHub(t, project, shopMap)
	put(t, root, "backend/core/main.go")
	put(t, tree, "backend/core/tree.go")

	if rows := changedPaths(moduleJSON(t, ink(socket, nil, tree, "", "module", "ls", "--project", "shop", "--json"))); !slices.Equal(rows, []string{"core/tree.go Event log"}) {
		t.Errorf("worktree changes = %q", rows)
	}

	if r := ink(socket, nil, tree, "", "module", "ls"); r.code != clikit.ExitError || !strings.Contains(r.stderr, "--project") {
		t.Errorf("no project named: %+v", r)
	}

	other := t.TempDir()
	gitIn(t, other, "init", "-q")
	put(t, other, "core/log.go")

	for _, dir := range []string{other, t.TempDir()} {
		r := ink(socket, nil, dir, "", "module", "ls", "--project", "shop")
		if r.code != clikit.ExitOK || !strings.Contains(r.stdout, "! core") || !strings.Contains(r.stdout, "not a checkout of shop") {
			t.Errorf("elsewhere: %+v", r)
		}
	}
}

// A checkout git cannot read is not "no checkout": the reader would look for
// the mistake in the wrong place.
func TestModuleLs_UnreadableCheckoutSaysWhy(t *testing.T) {
	t.Parallel()

	root, project := moduleRepo(t)
	socket := moduleHub(t, project, shopMap)

	if err := os.WriteFile(filepath.Join(root, ".git", "index"), []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := ink(socket, nil, project, "", "module", "ls")
	if r.code != clikit.ExitOK || !strings.Contains(r.stdout, "! core") || !strings.Contains(r.stdout, "could not be read: git status: ") || strings.Contains(r.stdout, "not a checkout") {
		t.Errorf("broken index: %+v", r)
	}

	if got := moduleJSON(t, ink(socket, nil, project, "", "module", "ls", "--json")); got.Checked || got.CheckError == "" {
		t.Errorf("json of a broken index: %+v", got)
	}

	if err := os.WriteFile(filepath.Join(root, ".git", "config"), []byte("[broken"), 0o600); err != nil {
		t.Fatal(err)
	}

	r = ink(socket, nil, project, "", "module", "ls", "--project", "shop")
	if r.code != clikit.ExitOK || !strings.Contains(r.stdout, "could not be read: git rev-parse: ") {
		t.Errorf("broken config: %+v", r)
	}
}

func TestModuleLs_NothingToShow(t *testing.T) {
	t.Parallel()

	plain := t.TempDir()
	socket := moduleHub(t, plain, "")

	r := ink(socket, nil, plain, "", "module", "ls")
	if r.code != clikit.ExitOK || !strings.Contains(r.stdout, "no modules are marked in shop") {
		t.Errorf("no map: %+v", r)
	}

	if got := moduleJSON(t, ink(socket, nil, plain, "", "--json", "module", "ls")); got.Modules == nil || got.ChangedCritical == nil {
		t.Errorf("json without lists: %+v", got)
	}

	_, project := moduleRepo(t)

	r = ink(moduleHub(t, project, shopMap), nil, project, "", "module", "ls")
	if r.code != clikit.ExitOK || !strings.Contains(r.stdout, "No uncommitted files of critical modules.") {
		t.Errorf("clean tree: %+v", r)
	}
}

func TestModuleLs_RefusesWhatItCannotDo(t *testing.T) {
	t.Parallel()

	if r := ink("/tmp/ink-nope.sock", nil, "/", "", "module", "ls", "--project", "shop"); r.code != clikit.ExitUnreachable {
		t.Errorf("hub down: %+v", r)
	}

	for _, args := range [][]string{{"module"}, {"module", "set"}, {"module", "ls", "x"}} {
		if r := ink("/tmp/ink-nope.sock", nil, "/", "", args...); r.code != clikit.ExitUsage {
			t.Errorf("%v = %+v, want usage", args, r)
		}
	}
}
