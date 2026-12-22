package app_test

import (
	"fmt"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const shippedRef = "refs/remotes/origin/main"

func shippedModules(t *testing.T, a *app.App) api.ShippedModulesResponse {
	t.Helper()

	var resp api.ShippedModulesResponse
	doJSONRequest(t, a.Handler(), http.MethodGet, modulesPath+"/shipped", "", http.StatusOK, &resp)

	return resp
}

// shippedRows is what the list says, one "date title [modules]" a commit.
func shippedRows(resp api.ShippedModulesResponse) []string {
	rows := make([]string, 0, len(resp.Commits))
	for _, c := range resp.Commits {
		rows = append(rows, fmt.Sprintf("%s %s %v", c.At.UTC().Format(time.DateOnly), c.Title, c.Modules))
	}

	return rows
}

func coreAndContracts() api.SetProjectModulesRequest {
	return api.SetProjectModulesRequest{Modules: []api.ProjectModule{
		{Path: "core", Name: eventLogModule, Importance: levelHigh},
		{Path: "core/gen", Name: "Generated"},
		{Path: "contracts", Importance: levelHigh},
		{Path: "docs", Priority: levelHigh},
	}}
}

// The list holds the commits of the production branch that touched a critical
// module, and not what waits on the local branch.
func TestShippedModules_ListsCriticalCommitsOfTheProductionBranch(t *testing.T) {
	t.Parallel()

	repo := newSinceRepo(t)
	day := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	commit := func(n int, title string, paths ...string) string {
		for _, p := range paths {
			repo.write("backend/"+p, title)
		}

		return repo.commit(day.AddDate(0, 0, n), title)
	}

	commit(0, "core starts", "core/zażółć [1].go")
	commit(1, "docs only", "docs/a.md")
	commit(2, "generated only", "core/gen/out.go")
	commit(3, "both | at once", "core/log.go", "core/more.go", "contracts/a.json", "core/gen/out.go")
	repo.git(day, "mv", "backend/core/zażółć [1].go", "backend/contracts/z.go")
	commit(4, "from one to the other", "corelib/x.go")
	repo.write("core/outside.go", "the same path outside the project")
	repo.commit(day.AddDate(0, 0, 5), "another project's core")

	repo.git(day, "mv", "backend/core/log.go", "backend/moved.go")
	top := repo.commit(day.AddDate(0, 0, 6), "moved out")
	repo.git(day.AddDate(0, 0, 7), "update-ref", shippedRef, top)
	commit(8, "not pushed yet", "core/log.go")

	a := newModulesApp(t, t.TempDir())
	registerTestProject(t, a.Handler(), modulesProject, repo.dir+"/backend")
	putModules(t, a, http.StatusOK, coreAndContracts())

	got := shippedModules(t, a)
	want := []string{
		"2026-12-07 moved out [Event log]", "2026-12-05 from one to the other [contracts Event log]",
		"2026-12-04 both | at once [contracts Event log]", "2026-12-01 core starts [Event log]",
	}

	if rows := shippedRows(got); !slices.Equal(rows, want) {
		t.Fatalf("shipped = %q, want %q", rows, want)
	}

	if got.ProductionRef != "origin/main" || got.RefCommit != top || got.Commits[0].Hash != top || got.Problem != "" || got.Truncated {
		t.Errorf("response = %+v, want the ref at %s", got, top)
	}

	if got.RefCommitAt == nil || !got.RefCommitAt.Equal(day.AddDate(0, 0, 6)) || got.RefMovedAt == nil || !got.RefMovedAt.Equal(day.AddDate(0, 0, 7)) {
		t.Errorf("ref dates = %v and %v, want the commit's and the push's", got.RefCommitAt, got.RefMovedAt)
	}
}

// A merge that had to settle a conflict in a critical module is a change to it.
func TestShippedModules_MergeWithAConflict(t *testing.T) {
	t.Parallel()

	repo := newSinceRepo(t)
	day := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	repo.write("core/a.go", "base")
	repo.commit(day, "base")
	repo.git(day, "checkout", "-q", "-b", "side")
	repo.write("core/a.go", "side")
	repo.commit(day.AddDate(0, 0, 1), "side")
	repo.git(day, "checkout", "-q", "-")
	repo.write("core/a.go", "main")
	repo.commit(day.AddDate(0, 0, 2), "main")
	repo.git(day, "merge", "-q", "-s", "ours", "--no-commit", "side")
	repo.write("core/a.go", "settled")
	repo.git(day, "update-ref", shippedRef, repo.commit(day.AddDate(0, 0, 3), "merge side"))

	a := newModulesApp(t, t.TempDir())
	registerTestProject(t, a.Handler(), modulesProject, repo.dir)
	putModules(t, a, http.StatusOK, coreAndContracts())

	want := []string{"2026-12-04 merge side [Event log]", "2026-12-03 main [Event log]", "2026-12-02 side [Event log]", "2026-12-01 base [Event log]"}
	if rows := shippedRows(shippedModules(t, a)); !slices.Equal(rows, want) {
		t.Fatalf("shipped = %q, want %q", rows, want)
	}
}

// Commits that touched only the less important part of a module do not use up
// the 200 places.
func TestShippedModules_StopsAt200(t *testing.T) {
	t.Parallel()

	repo := newSinceRepo(t)

	var stream strings.Builder

	for i := range 301 {
		path := "core/a.go"
		if i > 200 {
			path = "core/gen/a.go"
		}

		fmt.Fprintf(&stream, "commit %s\ncommitter t <t@example.invalid> %d +0000\ndata 1\nc\nM 100644 inline %s\ndata 3\n%03d\n", shippedRef, 1_760_000_000+i, path, i)
	}

	cmd := exec.CommandContext(t.Context(), "git", "-C", repo.dir, "fast-import", "--quiet") //nolint:gosec // test-only git on a temp repo
	cmd.Stdin = strings.NewReader(stream.String())

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fast-import: %v: %s", err, out)
	}

	a := newModulesApp(t, t.TempDir())
	registerTestProject(t, a.Handler(), modulesProject, repo.dir)
	putModules(t, a, http.StatusOK, coreAndContracts())

	got := shippedModules(t, a)
	if len(got.Commits) != 200 || !got.Truncated {
		t.Fatalf("%d commits, truncated %v; want the last 200 of 201", len(got.Commits), got.Truncated)
	}

	if got.Commits[0].At.Unix() != 1_760_000_200 {
		t.Errorf("newest = %v", got.Commits[0].At)
	}
}

// Nothing to show is an answer with its reason, never an error.
func TestShippedModules_SaysWhyThereIsNothing(t *testing.T) {
	t.Parallel()

	a := newModulesApp(t, t.TempDir())
	repo := newSinceRepo(t)
	repo.write("core/a.go", "x")
	repo.commit(time.Now(), "never pushed")
	registerTestProject(t, a.Handler(), modulesProject, repo.dir)

	if got := shippedModules(t, a); got.Problem != api.ShippedNoCritical || got.Commits == nil {
		t.Errorf("no map: %+v", got)
	}

	putModules(t, a, http.StatusOK, api.SetProjectModulesRequest{Modules: []api.ProjectModule{{Path: "core", Priority: levelHigh}}})

	if got := shippedModules(t, a); got.Problem != api.ShippedNoCritical {
		t.Errorf("nothing critical in the map: %+v", got)
	}

	req := coreAndContracts()
	req.Revision = 1
	putModules(t, a, http.StatusOK, req)

	if got := shippedModules(t, a); got.Problem != api.ShippedNoRef || got.ProductionRef != "origin/main" {
		t.Errorf("no such branch: %+v", got)
	}

	// The branch is there, and nothing critical is on it.
	repo.git(time.Now(), "checkout", "-q", "--orphan", "release")
	repo.git(time.Now(), "rm", "-rqf", ".")
	repo.write("readme.md", "x")
	repo.commit(time.Now(), "readme")

	req.Revision, req.ProductionRef = 2, "release"
	putModules(t, a, http.StatusOK, req)

	if got := shippedModules(t, a); got.Problem != "" || got.RefCommit == "" || len(got.Commits) != 0 {
		t.Errorf("nothing critical shipped: %+v", got)
	}

	registerTestProject(t, a.Handler(), "plain", t.TempDir())
	putModulesOf(t, a, "plain", http.StatusOK, coreAndContracts())

	var plain api.ShippedModulesResponse
	doJSONRequest(t, a.Handler(), http.MethodGet, "/v1/projects/plain/modules/shipped", "", http.StatusOK, &plain)

	if plain.Problem != api.ShippedNotGit {
		t.Errorf("not a repository: %+v", plain)
	}

	doJSONRequest(t, a.Handler(), http.MethodGet, "/v1/projects/nobody/modules/shipped", "", http.StatusNotFound, nil)
}
