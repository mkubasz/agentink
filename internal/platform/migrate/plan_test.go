package migrate_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/migrate"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

func put(t *testing.T, root, rel, body string) {
	t.Helper()

	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// oldLayout builds the data directory an unmigrated hub leaves behind.
func oldLayout(t *testing.T) string {
	t.Helper()

	d := t.TempDir()
	for rel, body := range map[string]string{
		"projects/hub/events.jsonl":         "{}\n",
		"projects/alpha/events.jsonl":       "aaaa\n",
		"projects/alpha/pages/p1/page.json": "{}",
		"projects/beta/events.jsonl":        "bb\n",
		"hub.duckdb":                        "index",
		"decision-graph.jsonl":              "g",
		"orders.json":                       "o",
		"scouts/s1/report.md":               "r",
		"activity/m1/activity.jsonl":        "a",
		"workflows/custom/workflow.json":    "{}",
		"scout-equipment.json":              "{}",
		"steward.json":                      "{}",
		"hooks/claude-settings.json":        "{}",
		"render/cache.bin":                  "x",
		"inkd.lock":                         "",
	} {
		put(t, d, rel, body)
	}

	return d
}

func byName(p migrate.Plan, name string) (migrate.Item, bool) {
	for _, i := range p.Items {
		if i.Name == name {
			return i, true
		}
	}

	return migrate.Item{}, false
}

func TestOldLayoutPlan(t *testing.T) {
	t.Parallel()

	d := oldLayout(t)
	before := snapshotTree(t, d)

	plan, err := migrate.PlanFor(d, tenancy.DefaultScope())
	if err != nil {
		t.Fatalf("PlanFor: %v", err)
	}

	if plan.Layout != migrate.LayoutOld || !plan.NeedsMigration() {
		t.Fatalf("layout = %q", plan.Layout)
	}

	prof := filepath.Join(d, "users", "owner", "profiles", "default")
	inst := filepath.Join(d, "instance")

	want := map[string]string{
		"projects/hub":         filepath.Join(inst, "projects", "hub"),
		"projects/alpha":       filepath.Join(prof, "projects", "alpha"),
		"projects/beta":        filepath.Join(prof, "projects", "beta"),
		"decision-graph.jsonl": filepath.Join(prof, "decision-graph.jsonl"),
		"orders.json":          filepath.Join(prof, "orders.json"),
		"scouts":               filepath.Join(prof, "scouts"),
		"activity":             filepath.Join(prof, "activity"),
		"workflows":            filepath.Join(prof, "workflows"),
		"scout-equipment.json": filepath.Join(inst, "scout-equipment.json"),
		"steward.json":         filepath.Join(inst, "steward.json"),
		"hooks":                filepath.Join(inst, "hooks"),
	}

	assertMoves(t, plan, want)
	assertLeft(t, plan, "hub.duckdb", "render", "inkd.lock")
	assertSizes(t, plan)

	if last := plan.Items[len(plan.Items)-1]; last.Op != migrate.OpCleanup || last.Name != "projects" {
		t.Errorf("last item = %+v, want the projects cleanup", last)
	}

	if len(plan.Unknown()) != 0 || len(plan.Conflicts()) != 0 {
		t.Errorf("unexpected unknown %v or conflicts %v", plan.Unknown(), plan.Conflicts())
	}

	if after := snapshotTree(t, d); after != before {
		t.Fatalf("planning wrote to the disk:\nbefore %s\nafter  %s", before, after)
	}
}

func TestFreeSpaceIsMeasuredAgainstTheWholeDirectory(t *testing.T) {
	t.Parallel()

	snap, err := migrate.Scan(oldLayout(t))
	if err != nil {
		t.Fatal(err)
	}

	snap.FreeBytes = snap.TotalBytes - 1

	plan, err := migrate.Build(snap, tenancy.DefaultScope())
	if err != nil || plan.EnoughSpace() {
		t.Fatalf("err %v, EnoughSpace %v with one byte missing", err, plan.EnoughSpace())
	}

	snap.FreeBytes = snap.TotalBytes
	if plan, _ = migrate.Build(snap, tenancy.DefaultScope()); !plan.EnoughSpace() {
		t.Error("exactly enough space should fit")
	}

	snap.FreeBytes = -1
	if plan, _ = migrate.Build(snap, tenancy.DefaultScope()); plan.SpaceKnown() || plan.EnoughSpace() {
		t.Error("unknown free space is not a yes")
	}
}

func TestNewLayoutNeedsNothing(t *testing.T) {
	t.Parallel()

	d := t.TempDir()
	put(t, d, "instance/layout.json", `{"version":2}`)
	put(t, d, "users/owner/profiles/default/projects/a/events.jsonl", "x")

	plan, err := migrate.PlanFor(d, tenancy.DefaultScope())
	if err != nil || plan.Layout != migrate.LayoutNew || plan.NeedsMigration() || len(plan.Items) != 0 {
		t.Fatalf("plan %+v err %v", plan, err)
	}
}

func TestEmptyOrMissingDirectoryIsFresh(t *testing.T) {
	t.Parallel()

	for _, d := range []string{t.TempDir(), filepath.Join(t.TempDir(), "absent")} {
		plan, err := migrate.PlanFor(d, tenancy.DefaultScope())
		if err != nil || plan.Layout != migrate.LayoutFresh || len(plan.Items) != 0 {
			t.Errorf("%s: plan %+v err %v", d, plan, err)
		}
	}
}

func TestNewerLayoutIsRefused(t *testing.T) {
	t.Parallel()

	d := oldLayout(t)
	put(t, d, "instance/layout.json", `{"version":3}`)

	if _, err := migrate.PlanFor(d, tenancy.DefaultScope()); !errors.Is(err, migrate.ErrNewerLayout) {
		t.Fatalf("err = %v, want ErrNewerLayout", err)
	}
}

func TestVersionOneWithProjectsIsOld(t *testing.T) {
	t.Parallel()

	d := oldLayout(t)
	put(t, d, "instance/layout.json", `{"version":1}`)

	if plan, err := migrate.PlanFor(d, tenancy.DefaultScope()); err != nil || plan.Layout != migrate.LayoutOld {
		t.Fatalf("plan %q err %v", plan.Layout, err)
	}
}

func TestMixedLayoutStops(t *testing.T) {
	t.Parallel()

	d := oldLayout(t)
	put(t, d, "instance/layout.json", `{"version":2}`)

	if _, err := migrate.PlanFor(d, tenancy.DefaultScope()); !errors.Is(err, migrate.ErrMixedLayout) {
		t.Fatalf("err = %v, want ErrMixedLayout", err)
	}
}

func TestBadLayoutFileStops(t *testing.T) {
	t.Parallel()

	for _, body := range []string{"", "nope", `{"version":0}`, `{}`} {
		d := oldLayout(t)
		put(t, d, "instance/layout.json", body)

		if _, err := migrate.PlanFor(d, tenancy.DefaultScope()); !errors.Is(err, migrate.ErrBadLayoutFile) {
			t.Errorf("%q: err = %v, want ErrBadLayoutFile", body, err)
		}
	}
}

func TestConflictStopsButStillShowsThePlan(t *testing.T) {
	t.Parallel()

	d := oldLayout(t)
	put(t, d, "users/owner/profiles/default/projects/alpha/events.jsonl", "other")

	plan, err := migrate.PlanFor(d, tenancy.DefaultScope())
	if !errors.Is(err, migrate.ErrConflict) || !strings.Contains(err.Error(), "projects/alpha") {
		t.Fatalf("err = %v, want ErrConflict naming projects/alpha", err)
	}

	if len(plan.Conflicts()) != 1 || len(plan.Pending()) == 0 {
		t.Errorf("conflicts %d, pending %d", len(plan.Conflicts()), len(plan.Pending()))
	}
}

func TestResumeSkipsWhatIsAlreadyMoved(t *testing.T) {
	t.Parallel()

	d := oldLayout(t)
	// orders.json already moved by an interrupted run.
	if err := os.MkdirAll(filepath.Join(d, "users", "owner", "profiles", "default"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(filepath.Join(d, "orders.json"), filepath.Join(d, "users", "owner", "profiles", "default", "orders.json")); err != nil {
		t.Fatal(err)
	}

	put(t, d, "instance/migration.json", `{}`)

	plan, err := migrate.PlanFor(d, tenancy.DefaultScope())
	if err != nil || !plan.Resuming {
		t.Fatalf("err %v resuming %v", err, plan.Resuming)
	}

	if it, _ := byName(plan, "orders.json"); it.State != migrate.StateDone {
		t.Errorf("orders.json state = %q, want done", it.State)
	}
}

func TestUnknownPathsAreReportedAndLeft(t *testing.T) {
	t.Parallel()

	d := oldLayout(t)
	put(t, d, "mystery/file.bin", "12345")
	put(t, d, "projects/Not_A_Slug/events.jsonl", "x")
	put(t, d, "projects/stray.txt", "x")

	plan, err := migrate.PlanFor(d, tenancy.DefaultScope())
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, u := range plan.Unknown() {
		got = append(got, u.Name)

		if u.Op != migrate.OpLeave || u.Dest != "" {
			t.Errorf("%s must be left in place: %+v", u.Name, u)
		}
	}

	if strings.Join(got, ",") != "projects/Not_A_Slug,projects/stray.txt,mystery" {
		t.Errorf("unknown = %v", got)
	}

	if len(plan.Warnings) < 3 {
		t.Errorf("warnings = %v", plan.Warnings)
	}
}

func TestSymlinksAreNotFollowed(t *testing.T) {
	t.Parallel()

	d := oldLayout(t)
	outside := t.TempDir()
	put(t, outside, "big.bin", strings.Repeat("x", 4096))

	if err := os.Symlink(outside, filepath.Join(d, "projects", "linked")); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outside, filepath.Join(d, "workflows2")); err != nil {
		t.Fatal(err)
	}

	plan, err := migrate.PlanFor(d, tenancy.DefaultScope())
	if err != nil {
		t.Fatal(err)
	}

	it, ok := byName(plan, "projects/linked")
	if !ok || !it.Symlink || it.Bytes >= 4096 || it.Files != 1 {
		t.Fatalf("linked project %+v (found %v): size must be the link's own", it, ok)
	}

	if it, ok := byName(plan, "workflows2"); !ok || it.Kind != migrate.KindUnknown {
		t.Errorf("workflows2 %+v", it)
	}

	if !strings.Contains(strings.Join(plan.Warnings, "|"), "symbolic link") {
		t.Errorf("no symlink warning: %v", plan.Warnings)
	}
}

func TestSymlinkedProjectsDirectoryIsRefused(t *testing.T) {
	t.Parallel()

	d := t.TempDir()
	target := t.TempDir()
	put(t, target, "alpha/events.jsonl", "x")

	if err := os.Symlink(target, filepath.Join(d, "projects")); err != nil {
		t.Fatal(err)
	}

	if _, err := migrate.PlanFor(d, tenancy.DefaultScope()); !errors.Is(err, migrate.ErrSymlinkProjects) {
		t.Fatalf("err = %v, want ErrSymlinkProjects", err)
	}
}

func TestProjectsThatIsAFileIsMixed(t *testing.T) {
	t.Parallel()

	d := t.TempDir()
	put(t, d, "projects", "not a directory")

	if _, err := migrate.PlanFor(d, tenancy.DefaultScope()); !errors.Is(err, migrate.ErrMixedLayout) {
		t.Fatalf("err = %v, want ErrMixedLayout", err)
	}
}

func TestScopeNamesAreValidated(t *testing.T) {
	t.Parallel()

	for _, s := range []tenancy.Scope{{User: "../x", Profile: "default"}, {User: "owner", Profile: "a/b"}, {}} {
		if _, err := migrate.PlanFor(oldLayout(t), s); !errors.Is(err, tenancy.ErrInvalidScope) {
			t.Errorf("%+v: err = %v, want ErrInvalidScope", s, err)
		}
	}
}

func TestCrossDeviceMoveStops(t *testing.T) {
	t.Parallel()

	snap, err := migrate.Scan(oldLayout(t))
	if err != nil {
		t.Fatal(err)
	}

	snap.SameDevice = func(src, _ string) bool { return !strings.HasSuffix(src, "scouts") }

	plan, err := migrate.Build(snap, tenancy.DefaultScope())
	if !errors.Is(err, migrate.ErrCrossDevice) || !strings.Contains(err.Error(), "scouts") || len(plan.Items) == 0 {
		t.Fatalf("err = %v", err)
	}
}

func TestInventoryHasNoDuplicatesAndFlagsUnsureEntries(t *testing.T) {
	t.Parallel()

	seen := map[string]bool{}
	unsure := 0

	for _, e := range migrate.Inventory() {
		if seen[e.Name] || e.Kind == "" || e.Writer == "" {
			t.Errorf("bad inventory entry %+v", e)
		}

		seen[e.Name] = true

		if e.Unsure {
			unsure++
		}
	}

	if unsure == 0 {
		t.Error("the open points (hosts, host) must stay flagged")
	}
}

// snapshotTree lists every path with its size, so a test can prove nothing changed.
func snapshotTree(t *testing.T, root string) string {
	t.Helper()

	var b strings.Builder

	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		info, _ := d.Info()
		fmt.Fprintf(&b, "%s %s %d %d\n", p, info.Mode(), info.Size(), info.ModTime().UnixNano())

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return b.String()
}

func assertMoves(t *testing.T, plan migrate.Plan, want map[string]string) {
	t.Helper()

	for name, dest := range want {
		it, ok := byName(plan, name)
		if !ok || it.Op != migrate.OpMove || it.State != migrate.StatePending || it.Dest != dest {
			t.Errorf("%s: %+v (found %v), want move to %s", name, it, ok, dest)
		}
	}
}

func assertLeft(t *testing.T, plan migrate.Plan, names ...string) {
	t.Helper()

	for _, name := range names {
		if it, ok := byName(plan, name); !ok || it.Op != migrate.OpLeave {
			t.Errorf("%s should be left in place: %+v", name, it)
		}
	}
}

func assertSizes(t *testing.T, plan migrate.Plan) {
	t.Helper()

	if it, _ := byName(plan, "projects/alpha"); it.Files != 2 || it.Bytes != int64(len("aaaa\n")+len("{}")) {
		t.Errorf("alpha size = %d bytes in %d files", it.Bytes, it.Files)
	}

	if plan.DataBytes <= 0 || len(plan.Writes) != 2 || !strings.HasSuffix(plan.Writes[1], filepath.Join("instance", "layout.json")) {
		t.Errorf("bytes %d, writes %v (layout.json must come last)", plan.DataBytes, plan.Writes)
	}
}
