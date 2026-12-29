package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/layout"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

const ownerUser = "owner"

func TestProfileOpener_OpensTheDefaultProfileInItsLayoutDirectory(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	open := profileOpener(config.Config{DataDir: dir, DuckThreads: 2, DuckMemoryLimit: "256MB"}, slog.New(slog.DiscardHandler), nil)

	p, err := open(context.Background(), tenancy.DefaultScope())
	if err != nil {
		t.Fatalf("default scope: %v", err)
	}

	if p.store == nil || p.duck == nil || p.bus == nil || p.sse == nil {
		t.Fatalf("default profile is missing its stores: %+v", p)
	}

	assertDefaultProfileFiles(t, dir, p)

	if p.record.Slug != "default" || p.record.User != ownerUser || p.record.World == "" {
		t.Fatalf("record = %+v", p.record)
	}

	if err := p.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if err := p.Close(); err != nil {
		t.Fatalf("second close must be a no-op: %v", err)
	}
}

func assertDefaultProfileFiles(t *testing.T, dir string, p *ProfileRuntime) {
	t.Helper()

	want := filepath.Join(dir, "users", ownerUser, "profiles", "default")
	if p.profilePaths.Dir() != want {
		t.Fatalf("profile dir = %s, want %s", p.profilePaths.Dir(), want)
	}

	for _, f := range []string{"profile.json", "index.duckdb"} {
		if _, err := os.Stat(filepath.Join(want, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

// Q9 = A: an open never creates a profile, and says so with ErrProfileNotFound.
func TestProfileOpener_AnUnknownProfileIsNotFoundAndNothingIsCreated(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	open := profileOpener(config.Config{DataDir: dir}, slog.New(slog.DiscardHandler), nil)

	_, err := open(context.Background(), tenancy.Scope{User: ownerUser, Profile: "ghost"})
	if !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("err = %v, want ErrProfileNotFound", err)
	}

	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("an open created %d entries in the data directory", len(entries))
	}

	if _, err := open(context.Background(), tenancy.Scope{User: ownerUser, Profile: "../x"}); !errors.Is(err, tenancy.ErrInvalidScope) {
		t.Fatalf("an invalid scope = %v, want ErrInvalidScope", err)
	}
}

// A profile that exists but whose modules this build cannot compose yet is refused, not half opened.
func TestProfileOpener_AnExistingSecondProfileIsNotComposedYet(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	scope := tenancy.Scope{User: ownerUser, Profile: "work"}

	paths, err := layout.NewProfile(dir, scope)
	if err != nil {
		t.Fatal(err)
	}

	if err := paths.WriteRecord(paths.NewRecord("01JBQ4P9V7G3ZK8XW2M5N6C7D1", "forest", timeNow())); err != nil {
		t.Fatal(err)
	}

	open := profileOpener(config.Config{DataDir: dir}, slog.New(slog.DiscardHandler), nil)
	if _, err := open(context.Background(), scope); !errors.Is(err, errProfileNotComposed) {
		t.Fatalf("err = %v, want errProfileNotComposed", err)
	}

	if _, err := os.Stat(paths.IndexDB()); err == nil {
		t.Fatal("a refused profile had its index created")
	}
}
