package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/config"
)

func oldDataDir(t *testing.T) string {
	t.Helper()

	data := filepath.Join(t.TempDir(), "data")
	for rel, body := range map[string]string{
		"projects/hub/events.jsonl":   "",
		"projects/alpha/events.jsonl": "x\n",
		"orders.json":                 "{}",
	} {
		p := filepath.Join(data, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return data
}

const (
	optOff     = "off"
	flagData   = "--data"
	flagSocket = "--socket"
	flagHTTP   = "--http-listen"
	flagDAV    = "--webdav-listen"
	flagRender = "--render"
	flagObs    = "--obsidian-backup"
	flagRex    = "--rex-bin"
)

func present(path string) bool {
	_, err := os.Lstat(path)

	return err == nil
}

var quiet = slog.New(slog.DiscardHandler)

func TestMigrateLayout_OffByDefaultLeavesTheOldLayoutAlone(t *testing.T) {
	t.Parallel()

	data := oldDataDir(t)

	for _, on := range []string{"", optOff} {
		if err := migrateLayout(t.Context(), config.Config{DataDir: data, MigrateOnStart: on}, quiet); err != nil {
			t.Fatalf("MigrateOnStart=%q: %v", on, err)
		}
	}

	if !present(filepath.Join(data, "orders.json")) || present(filepath.Join(data, "instance")) {
		t.Fatal("the hub changed the layout although the check is off")
	}
}

func TestMigrateLayout_AutoMigrateOffRefusesAndNamesTheCommand(t *testing.T) {
	t.Parallel()

	data := oldDataDir(t)

	err := migrateLayout(t.Context(), config.Config{DataDir: data, MigrateOnStart: "on", AutoMigrate: optOff}, quiet)
	if err == nil || !strings.Contains(err.Error(), "agentink-cli instance migrate") || !strings.Contains(err.Error(), config.EnvAutoMigrate) {
		t.Fatalf("got %v", err)
	}

	if !present(filepath.Join(data, "orders.json")) || present(filepath.Join(data, "instance")) {
		t.Fatal("a refused start changed the layout")
	}
}

func TestMigrateLayout_MigratesWhenOn(t *testing.T) {
	t.Parallel()

	data := oldDataDir(t)

	for range 2 { // the second start finds the new layout and does nothing
		if err := migrateLayout(t.Context(), config.Config{DataDir: data, MigrateOnStart: "on", AutoMigrate: "on"}, quiet); err != nil {
			t.Fatal(err)
		}
	}

	if !present(filepath.Join(data, "instance", "layout.json")) || present(filepath.Join(data, "orders.json")) {
		t.Fatal("not migrated")
	}

	if !present(filepath.Join(data, "users", "owner", "profiles", "default", "orders.json")) {
		t.Fatal("orders.json did not land in the default profile")
	}

	matches, _ := filepath.Glob(data + ".backup/*/premigration.tar.gz")
	if len(matches) != 1 {
		t.Fatalf("backups: %v", matches)
	}
}

func TestMigrateLayout_NewerLayoutAndFreshAndConflict(t *testing.T) {
	t.Parallel()

	fresh := filepath.Join(t.TempDir(), "fresh")
	if err := migrateLayout(t.Context(), config.Config{DataDir: fresh, MigrateOnStart: "on"}, quiet); err != nil || present(fresh) {
		t.Fatalf("fresh: %v present=%v", err, present(fresh))
	}

	newer := oldDataDir(t)
	if err := os.MkdirAll(filepath.Join(newer, "instance"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(newer, "instance", "layout.json"), []byte(`{"version":9}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := migrateLayout(t.Context(), config.Config{DataDir: newer, MigrateOnStart: "on"}, quiet); err == nil || !strings.Contains(err.Error(), "newer layout") {
		t.Fatalf("newer layout: %v", err)
	}

	conflict := oldDataDir(t)
	if err := os.MkdirAll(filepath.Join(conflict, "users", "owner", "profiles", "default"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(conflict, "users", "owner", "profiles", "default", "orders.json"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := migrateLayout(t.Context(), config.Config{DataDir: conflict, MigrateOnStart: "on"}, quiet); err == nil || !strings.Contains(err.Error(), "both exist") {
		t.Fatalf("conflict: %v", err)
	}
}

func TestRun_RefusesToStartOnTheOldLayoutWhenAutoMigrateIsOff(t *testing.T) {
	t.Parallel()

	data := oldDataDir(t)

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	var stdout, stderr bytes.Buffer

	code := run(ctx, []string{
		flagData, data, flagSocket, filepath.Join(t.TempDir(), "s.sock"),
		"--migrate-on-start", "on", "--auto-migrate", optOff,
		flagHTTP, optOff, flagDAV, optOff, flagRender, optOff, flagObs, optOff, flagRex, optOff,
	}, &stdout, &stderr)

	if code != 1 || !strings.Contains(stderr.String(), "agentink-cli instance migrate") {
		t.Fatalf("code=%d stderr=%s", code, stderr.String())
	}
}
