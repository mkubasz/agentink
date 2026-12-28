package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/filelock"
)

const instanceOrders = "orders.json"

// oldDataDir builds a small data directory in the old single-profile layout.
func oldDataDir(t *testing.T) string {
	t.Helper()

	data := filepath.Join(t.TempDir(), "data")
	for rel, body := range map[string]string{
		"projects/hub/events.jsonl":   `{"id":"01A","type":"WorldSelected","at":"2026-01-01T00:00:00Z","project":"hub","subject":"world","rev":1,"data":{"world":"edo"}}` + "\n",
		"projects/alpha/events.jsonl": "x\n",
		instanceOrders:                "{}",
		"hub.duckdb":                  "index",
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

func inkInstance(data string, args ...string) result {
	return ink("/tmp/ink-no-hub.sock", map[string]string{config.EnvData: data}, "/", "", append([]string{"instance", "migrate"}, args...)...)
}

func exists(path string) bool {
	_, err := os.Lstat(path)

	return err == nil
}

func TestInstanceMigrate_DryRunPrintsThePlanAndWritesNothing(t *testing.T) {
	t.Parallel()

	data := oldDataDir(t)

	r := inkInstance(data, "--dry-run")
	if r.code != clikit.ExitOK {
		t.Fatalf("code=%d\n%s%s", r.code, r.stdout, r.stderr)
	}

	for _, want := range []string{"layout: old", "projects/alpha", "projects/hub", "instance/projects/hub", "orders.json", "backup: ", "free space for the backup", "dry run: nothing was written"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("dry run lacks %q:\n%s", want, r.stdout)
		}
	}

	for _, gone := range []string{"instance", "users"} {
		if exists(filepath.Join(data, gone)) {
			t.Errorf("a dry run created %s", gone)
		}
	}

	if exists(data + ".backup") {
		t.Error("a dry run created the backup directory")
	}
}

func TestInstanceMigrate_DryRunJSON(t *testing.T) {
	t.Parallel()

	r := ink("/tmp/ink-no-hub.sock", map[string]string{config.EnvData: oldDataDir(t)}, "/", "", "--json", "instance", "migrate", "--dry-run")
	if r.code != clikit.ExitOK {
		t.Fatalf("code=%d\n%s%s", r.code, r.stdout, r.stderr)
	}

	var v struct {
		Layout, Action string
		DryRun         bool   `json:"dry_run"`
		EnoughSpace    bool   `json:"enough_space"`
		BackupPath     string `json:"backup_path"`
		Items          []struct{ Name, Op, State string }
	}

	if err := json.Unmarshal([]byte(r.stdout), &v); err != nil {
		t.Fatalf("%v\n%s", err, r.stdout)
	}

	if v.Layout != "old" || !v.DryRun || v.Action != "plan" || !v.EnoughSpace || v.BackupPath == "" || len(v.Items) == 0 {
		t.Errorf("view: %+v", v)
	}
}

func TestInstanceMigrate_RunThenNoOpThenRollback(t *testing.T) {
	t.Parallel()

	data := oldDataDir(t)
	backups := filepath.Join(t.TempDir(), "bk")

	if r := inkInstance(data, "--backup-dir", backups); r.code != clikit.ExitOK || !strings.Contains(r.stdout, "migrated") {
		t.Fatalf("migrate: %+v", r)
	}

	if !exists(filepath.Join(data, "instance", "layout.json")) || exists(filepath.Join(data, instanceOrders)) {
		t.Fatal("the layout did not change")
	}

	if r := inkInstance(data, "--backup-dir", backups); r.code != clikit.ExitOK || !strings.Contains(r.stdout, "nothing to migrate") {
		t.Fatalf("second run: %+v", r)
	}

	rollbackAfterRun(t, data, backups)
}

func rollbackAfterRun(t *testing.T, data, backups string) {
	t.Helper()

	if r := inkInstance(data, "--rollback", "--backup-dir", backups); r.code != clikit.ExitError || !strings.Contains(r.stderr, "--force") {
		t.Fatalf("rollback of a finished migration without --force: %+v", r)
	}

	if r := inkInstance(data, "--rollback", "--force"); r.code != clikit.ExitOK || !strings.Contains(r.stdout, "rolled back") {
		t.Fatalf("rollback: %+v", r)
	}

	if !exists(filepath.Join(data, instanceOrders)) || exists(filepath.Join(data, "instance")) || exists(filepath.Join(data, "users")) {
		t.Error("the rollback did not restore the old layout")
	}
}

func TestInstanceMigrate_RefusesUnderARunningHub(t *testing.T) {
	t.Parallel()

	data := oldDataDir(t)

	hub, err := filelock.Try(filepath.Join(data, "inkd.lock"))
	if err != nil {
		t.Fatal(err)
	}

	defer hub.Close() //nolint:errcheck // test

	r := inkInstance(data, "--backup-dir", filepath.Join(t.TempDir(), "bk"))
	if r.code != clikit.ExitError || !strings.Contains(r.stderr, "agentinkd works on") {
		t.Fatalf("%+v", r)
	}

	if exists(filepath.Join(data, "instance")) {
		t.Error("a migration started under a running hub")
	}
}

func TestInstanceMigrate_ConflictIsReportedAndExits1(t *testing.T) {
	t.Parallel()

	data := oldDataDir(t)
	if err := os.MkdirAll(filepath.Join(data, "users", "owner", "profiles", "default"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(data, "users", "owner", "profiles", "default", instanceOrders), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := inkInstance(data, "--dry-run")
	if r.code != clikit.ExitError || !strings.Contains(r.stdout, "blocked:") || !strings.Contains(r.stdout, "conflict") {
		t.Fatalf("%+v", r)
	}
}

func TestInstanceMigrate_UsageErrorsExit2(t *testing.T) {
	t.Parallel()

	data := oldDataDir(t)

	for _, args := range [][]string{{"--force"}, {"--dry-run", "--rollback"}, {"extra"}} {
		if r := inkInstance(data, args...); r.code != clikit.ExitUsage {
			t.Errorf("instance migrate %v: %+v", args, r)
		}
	}

	if r := ink("/tmp/x.sock", map[string]string{config.EnvData: data}, "/", "", "instance"); r.code != clikit.ExitUsage {
		t.Errorf("instance alone: %+v", r)
	}

	if r := ink("/tmp/x.sock", map[string]string{config.EnvData: data}, "/", "", "instance", "frob"); r.code != clikit.ExitUsage {
		t.Errorf("instance frob: %+v", r)
	}
}
