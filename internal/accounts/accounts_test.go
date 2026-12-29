package accounts_test

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/accounts"
	"github.com/mkubasz/agentink/internal/platform/layout"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

func newService(t *testing.T) (*accounts.Service, string) {
	t.Helper()

	dir := t.TempDir()
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

	return accounts.New(accounts.Options{
		DataDir: dir, DefaultWorld: "rome", Worlds: []string{"rome", "edo"}, Now: func() time.Time { return now },
	}), dir
}

func TestCreateWritesProfileJSONOnly(t *testing.T) {
	t.Parallel()

	svc, dir := newService(t)

	p, err := svc.Create("owner", "work", "edo")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if p.Slug != "work" || p.User != "owner" || p.World != "edo" || len(p.ID) != 26 {
		t.Fatalf("profile = %+v", p)
	}

	paths, _ := layout.NewProfile(dir, tenancy.Scope{User: "owner", Profile: "work"})

	rec, err := paths.ReadRecord()
	if err != nil || rec.ID != p.ID || rec.Home != layout.HomeInstance || rec.SchemaVersion != layout.ProfileSchemaVersion {
		t.Fatalf("record = %+v, %v", rec, err)
	}

	entries, _ := os.ReadDir(paths.Dir())
	if len(entries) != 1 {
		t.Fatalf("profile dir holds %d entries, want only profile.json", len(entries))
	}
}

func TestCreateDefaultsTheWorld(t *testing.T) {
	t.Parallel()

	svc, _ := newService(t)

	p, err := svc.Create("owner", "home", "")
	if err != nil || p.World != "rome" {
		t.Fatalf("Create = %+v, %v", p, err)
	}
}

func TestCreateRefusesBadSlugsAndTraversal(t *testing.T) {
	t.Parallel()

	svc, dir := newService(t)

	for _, slug := range []string{"", "../x", "a/b", "a.b", "UPPER", ".hidden", "-x", "x y"} {
		if _, err := svc.Create("owner", slug, ""); !errors.Is(err, tenancy.ErrInvalidScope) {
			t.Errorf("Create(%q) = %v, want ErrInvalidScope", slug, err)
		}
	}

	if _, err := svc.Create("../evil", "work", ""); !errors.Is(err, tenancy.ErrInvalidScope) {
		t.Errorf("a traversing user: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "users")); err == nil {
		t.Error("a refused create made a directory")
	}
}

func TestCreateRefusesDuplicatesAndUnknownWorlds(t *testing.T) {
	t.Parallel()

	svc, _ := newService(t)

	if _, err := svc.Create("owner", "work", ""); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Create("owner", "work", ""); !errors.Is(err, accounts.ErrExists) {
		t.Fatalf("duplicate = %v", err)
	}

	if _, err := svc.Create("owner", "other", "mars"); !errors.Is(err, accounts.ErrUnknownWorld) {
		t.Fatalf("unknown world = %v", err)
	}
}

func TestConcurrentCreatesOfOneSlugMakeOne(t *testing.T) {
	t.Parallel()

	svc, _ := newService(t)

	var wg sync.WaitGroup

	results := make(chan error, 8)

	for range 8 {
		wg.Add(1)

		go func() {
			defer wg.Done()

			_, err := svc.Create("owner", "race", "")
			results <- err
		}()
	}

	wg.Wait()
	close(results)

	made := 0

	for err := range results {
		if err == nil {
			made++
		} else if !errors.Is(err, accounts.ErrExists) {
			t.Errorf("unexpected error %v", err)
		}
	}

	if made != 1 {
		t.Fatalf("%d creates succeeded, want 1", made)
	}
}

func TestListIsPerUserSortedAndSkipsNonProfiles(t *testing.T) {
	t.Parallel()

	svc, dir := newService(t)

	for _, s := range []string{"zeta", "alpha"} {
		if _, err := svc.Create("owner", s, ""); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := svc.Create("anna", "mine", ""); err != nil {
		t.Fatal(err)
	}

	// A directory with no profile.json and a stray file are not profiles.
	if err := os.MkdirAll(filepath.Join(dir, "users", "owner", "profiles", "half"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "users", "owner", "profiles", "note.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := svc.List("owner")
	if err != nil || len(got) != 2 || got[0].Slug != "alpha" || got[1].Slug != "zeta" {
		t.Fatalf("List(owner) = %+v, %v", got, err)
	}

	if none, err := svc.List("nobody"); err != nil || len(none) != 0 {
		t.Fatalf("List(nobody) = %+v, %v", none, err)
	}

	if _, err := svc.List("../x"); !errors.Is(err, tenancy.ErrInvalidScope) {
		t.Fatalf("List(../x) = %v", err)
	}
}

func TestArchive(t *testing.T) {
	t.Parallel()

	svc, dir := newService(t)

	if _, err := svc.Create("owner", "old", ""); err != nil {
		t.Fatal(err)
	}

	if err := svc.Archive("owner", "old"); err != nil {
		t.Fatal(err)
	}

	if err := svc.Archive("owner", "old"); err != nil {
		t.Fatalf("second archive: %v", err)
	}

	got, _ := svc.List("owner")
	if len(got) != 1 || got[0].ArchivedAt == "" {
		t.Fatalf("List = %+v", got)
	}

	if _, err := svc.Create("owner", "old", ""); !errors.Is(err, accounts.ErrExists) {
		t.Fatalf("an archived slug is still taken: %v", err)
	}

	if err := svc.Archive("owner", "missing"); !errors.Is(err, layout.ErrProfileNotFound) {
		t.Fatalf("archive missing = %v", err)
	}

	if err := svc.Archive(tenancy.DefaultUser, tenancy.DefaultProfile); !errors.Is(err, accounts.ErrDefaultProfile) {
		t.Fatalf("archive default = %v", err)
	}

	_ = dir
}
