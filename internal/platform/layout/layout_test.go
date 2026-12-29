package layout_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/layout"
	"github.com/mkubasz/agentink/internal/platform/migrate"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

const data = "/srv/ink"

func TestInstancePaths(t *testing.T) {
	t.Parallel()

	in := layout.NewInstance(data)
	inst := filepath.Join(data, "instance")

	want := map[string]string{
		"dir":             in.Dir(),
		"layout.json":     in.LayoutFile(),
		"migration.json":  in.Journal(),
		"migrate.lock":    in.MigrateLock(),
		"hosts":           in.Hosts(),
		"hooks":           in.Hooks(),
		"dav":             in.DAV(),
		"scout-equipment": in.ScoutEquipment(),
		"steward.json":    in.Steward(),
		"profiles.json":   in.Profiles(),
		"skills.json":     in.Skills(),
		"projects":        in.ProjectsDir(),
		"projects/hub":    in.HubProject(),
	}
	expect := map[string]string{
		"dir":             inst,
		"layout.json":     inst + "/layout.json",
		"migration.json":  inst + "/migration.json",
		"migrate.lock":    inst + "/migrate.lock",
		"hosts":           inst + "/hosts",
		"hooks":           inst + "/hooks",
		"dav":             inst + "/dav",
		"scout-equipment": inst + "/scout-equipment.json",
		"steward.json":    inst + "/steward.json",
		"profiles.json":   inst + "/profiles.json",
		"skills.json":     inst + "/skills.json",
		"projects":        inst + "/projects",
		"projects/hub":    inst + "/projects/hub",
	}

	for k, g := range want {
		if g != expect[k] {
			t.Errorf("%s = %q, want %q", k, g, expect[k])
		}
	}
}

func TestProfilePaths(t *testing.T) {
	t.Parallel()

	p, err := layout.NewProfile(data, tenancy.Scope{User: "ann", Profile: "work"})
	if err != nil {
		t.Fatal(err)
	}

	dir := data + "/users/ann/profiles/work"
	pairs := [][2]string{
		{p.Dir(), dir},
		{p.ProfileFile(), dir + "/profile.json"},
		{p.ProjectsDir(), dir + "/projects"},
		{p.DecisionGraph(), dir + "/decision-graph.jsonl"},
		{p.BusinessReports(), dir + "/business-reports.jsonl"},
		{p.Orders(), dir + "/orders.json"},
		{p.Scouts(), dir + "/scouts"},
		{p.Missions(), dir + "/missions"},
		{p.Attachments(), dir + "/attachments"},
		{p.Activity(), dir + "/activity"},
		{p.Workflows(), dir + "/workflows"},
		{p.SessionDir(), dir + "/session"},
		{p.SessionLog(), dir + "/session/events.jsonl"},
		{p.IndexDB(), dir + "/index.duckdb"},
	}

	for _, c := range pairs {
		if c[0] != c[1] {
			t.Errorf("got %q, want %q", c[0], c[1])
		}
	}

	proj, err := p.ProjectDir("alpha-1")
	if err != nil || proj != dir+"/projects/alpha-1" {
		t.Fatalf("ProjectDir = %q, %v", proj, err)
	}
}

func TestProfileDirAgreesWithTenancy(t *testing.T) {
	t.Parallel()

	s := tenancy.DefaultScope()
	want, _ := s.Dir(data)

	p, err := layout.NewProfile(data, s)
	if err != nil || p.Dir() != want {
		t.Fatalf("Dir = %q, %v; tenancy says %q", p.Dir(), err, want)
	}

	if layout.NewInstance(data).Dir() != tenancy.InstanceDir(data) {
		t.Fatal("instance dir differs from tenancy.InstanceDir")
	}
}

func TestInvalidInputsAreRefused(t *testing.T) {
	t.Parallel()

	for _, s := range []tenancy.Scope{{User: "..", Profile: "default"}, {User: "owner", Profile: "a/b"}, {User: "", Profile: "x"}, {}} {
		if _, err := layout.NewProfile(data, s); !errors.Is(err, tenancy.ErrInvalidScope) {
			t.Errorf("scope %+v: err = %v", s, err)
		}
	}

	p, _ := layout.NewProfile(data, tenancy.DefaultScope())

	for _, bad := range []string{"", "..", "a/b", "../x", "A", "a b", ".hidden", strings.Repeat("a", 65)} {
		if _, err := p.ProjectDir(bad); !errors.Is(err, layout.ErrInvalidProject) {
			t.Errorf("project %q: err = %v", bad, err)
		}
	}
}

// movedEntries lists the inventory entries that move, by kind, minus the new layout's own directories.
func movedEntries(kind migrate.Kind) []string {
	var names []string

	for _, e := range migrate.Inventory() {
		if e.Kind == kind && e.Name != "instance" && e.Name != "users" {
			names = append(names, e.Name)
		}
	}

	return names
}

func checkEntries(t *testing.T, label, base string, entries map[string]string, inventory []string) {
	t.Helper()

	for _, name := range inventory {
		if got, ok := entries[name]; !ok || got != filepath.Join(base, name) {
			t.Errorf("%s %s: resolver gives %q (found %v), want %q", label, name, got, ok, filepath.Join(base, name))
		}
	}

	if len(entries) != len(inventory) {
		t.Errorf("%s: resolver has %d entries, the inventory %d", label, len(entries), len(inventory))
	}
}

// TestAgreesWithMigrationInventory proves the resolver produces the destination of every
// inventory entry that moves, and that it has no entry the inventory lacks.
func TestAgreesWithMigrationInventory(t *testing.T) {
	t.Parallel()

	scope := tenancy.Scope{User: "owner", Profile: "default"}
	p, _ := layout.NewProfile(data, scope)
	in := layout.NewInstance(data)
	profileDir, _ := scope.Dir(data)
	instDir := tenancy.InstanceDir(data)

	checkEntries(t, "profile", profileDir, p.Entries(), movedEntries(migrate.KindProfile))
	checkEntries(t, "instance", instDir, in.Entries(), movedEntries(migrate.KindInstance))

	if in.HubProject() != filepath.Join(instDir, migrate.ProjectsDir, migrate.HubProject) {
		t.Errorf("hub project %q disagrees with the migration plan", in.HubProject())
	}

	if in.LayoutFile() != filepath.Join(instDir, migrate.LayoutFileName) || in.Journal() != filepath.Join(instDir, migrate.JournalFileName) {
		t.Error("layout or journal file name disagrees with migrate")
	}

	if layout.CurrentVersion != migrate.CurrentLayoutVersion {
		t.Errorf("CurrentVersion %d != migrate %d", layout.CurrentVersion, migrate.CurrentLayoutVersion)
	}
}

func TestBackupDirIsOutsideTheDataDir(t *testing.T) {
	t.Parallel()

	b, err := layout.BackupDir("/srv/ink/", "20261229T101500Z")
	if err != nil {
		t.Fatal(err)
	}

	if b != "/srv/ink.backup/20261229T101500Z" || strings.HasPrefix(b, "/srv/ink/") {
		t.Fatalf("BackupDir = %q", b)
	}

	for _, stamp := range []string{"", "..", "a/b"} {
		if _, err := layout.BackupDir(data, stamp); err == nil {
			t.Errorf("stamp %q accepted", stamp)
		}
	}
}

func TestLayoutFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	f, err := layout.ReadFile(dir)
	if err != nil || f.Version != layout.VersionOld {
		t.Fatalf("absent file: %+v, %v", f, err)
	}

	if err := layout.WriteFile(dir, layout.File{Version: layout.CurrentVersion}); err != nil {
		t.Fatal(err)
	}

	f, err = layout.ReadFile(dir)
	if err != nil || f.Version != 2 {
		t.Fatalf("after write: %+v, %v", f, err)
	}

	raw, _ := os.ReadFile(layout.NewInstance(dir).LayoutFile())
	if strings.TrimSpace(string(raw)) != `{"version":2}` {
		t.Fatalf("on disk: %s", raw)
	}

	if err := layout.WriteFile(dir, layout.File{Version: 0}); err == nil {
		t.Fatal("version 0 written")
	}
}

func TestReadFileErrors(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		body string
		want error
	}{
		"v1":      {`{"version":1}`, nil},
		"garbage": {`nope`, layout.ErrBadFile},
		"zero":    {`{"version":0}`, layout.ErrBadFile},
		"newer":   {`{"version":3}`, layout.ErrNewer},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			path := layout.NewInstance(dir).LayoutFile()

			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(path, []byte(c.body), 0o600); err != nil {
				t.Fatal(err)
			}

			_, err := layout.ReadFile(dir)
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
}

func TestProfile_RecordRoundTripAndMissing(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	p, err := layout.NewProfile(dir, tenancy.DefaultScope())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := p.ReadRecord(); !errors.Is(err, layout.ErrProfileNotFound) {
		t.Fatalf("a missing profile.json = %v, want ErrProfileNotFound", err)
	}

	if _, err := os.Stat(p.Dir()); err == nil {
		t.Fatal("reading a missing profile created its directory")
	}

	want := p.NewRecord("01JBQ4P9V7G3ZK8XW2M5N6C7D1", "forest", time.Date(2026, 12, 29, 1, 2, 3, 0, time.UTC))
	if err := p.WriteRecord(want); err != nil {
		t.Fatal(err)
	}

	got, err := p.ReadRecord()
	if err != nil || got != want {
		t.Fatalf("round trip = %+v, %v; want %+v", got, err, want)
	}

	if want.Slug != "default" || want.User != "owner" || want.Home != "instance" || want.SchemaVersion != 1 {
		t.Fatalf("record fields = %+v", want)
	}
}

func TestBackupPathsLiveBesideInstanceAndUsers(t *testing.T) {
	t.Parallel()

	data := "/data"
	in := layout.NewInstance(data)

	if in.BackupSettings() != "/data/instance/backup.yaml" || in.BackupHistory() != "/data/instance/backup-history.jsonl" {
		t.Fatalf("settings %s history %s", in.BackupSettings(), in.BackupHistory())
	}

	for _, dir := range []string{layout.BackupsDir(data), layout.BackupStageDir(data), layout.RestorePendingDir(data)} {
		if strings.HasPrefix(dir, in.Dir()) || strings.HasPrefix(dir, "/data/users") {
			t.Errorf("%s is inside what a backup sweeps", dir)
		}
	}
}
