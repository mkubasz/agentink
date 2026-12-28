package instance

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/platform/filelock"
	"github.com/mkubasz/agentink/internal/platform/migrate"
	worlds "github.com/mkubasz/agentink/internal/worlds/domain"
)

func (c *cli) instance(args []string) error {
	if len(args) == 0 {
		return clikit.Usage("instance needs a subcommand: migrate")
	}

	if args[0] == "migrate" {
		return c.migrate(args[1:])
	}

	return clikit.Usage(fmt.Sprintf("unknown instance subcommand %q", args[0]))
}

// migrateView is the JSON of `instance migrate`.
type migrateView struct {
	DataDir     string        `json:"data_dir"`
	Layout      string        `json:"layout"`
	DryRun      bool          `json:"dry_run"`
	Action      string        `json:"action"`
	Items       []migrateItem `json:"items,omitempty"`
	Warnings    []string      `json:"warnings,omitempty"`
	DataBytes   int64         `json:"data_bytes"`
	BackupPath  string        `json:"backup_path,omitempty"`
	BackupFree  int64         `json:"backup_free_bytes"`
	EnoughSpace bool          `json:"enough_space"`
	Resuming    bool          `json:"resuming"`
	Journal     string        `json:"journal_state,omitempty"`
}

type migrateItem struct {
	Name  string `json:"name"`
	Op    string `json:"op"`
	State string `json:"state"`
	Dest  string `json:"dest,omitempty"`
	Bytes int64  `json:"bytes"`
	Files int64  `json:"files"`
}

func (c *cli) migrate(args []string) error {
	fs := flag.NewFlagSet("agentink-cli instance migrate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dry := fs.Bool("dry-run", false, "print the plan and write nothing")
	back := fs.Bool("rollback", false, "restore the data directory from the pre-migration backup")
	force := fs.Bool("force", false, "allow --rollback of a migration that finished (drops what was written since)")
	backupDir := fs.String("backup-dir", "", "directory for the backup (default <data>.backup beside the data directory; the backup goes to <dir>/<stamp>)")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 0 {
		return clikit.Usage("instance migrate takes no arguments (flags: --dry-run, --rollback, --force, --backup-dir)")
	}

	if *force && !*back {
		return clikit.Usage("instance migrate: --force only goes with --rollback")
	}

	opts := migrate.Options{DataDir: c.Cfg.DataDir, World: worlds.MigrationRules(), FallbackWorld: worlds.DefaultWorld, Force: *force}
	if *backupDir == "" {
		opts.BackupDir = c.Cfg.MigrateBackupDir
	} else {
		opts.BackupDir = filepath.Clean(*backupDir)
	}

	if *dry {
		return c.preview(opts, *back)
	}

	// Offline only: a running hub holds the data lock, and the layout may not change under it.
	hub, err := filelock.Try(filepath.Join(opts.DataDir, migrate.HubLockName))
	if errors.Is(err, filelock.ErrHeld) {
		return fmt.Errorf("agentinkd works on %s: stop it, then run this again", opts.DataDir)
	}

	if err != nil {
		return fmt.Errorf("instance migrate: %w", err)
	}

	defer hub.Close() //nolint:errcheck // only a lock

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if *back {
		return c.rollback(ctx, opts)
	}

	return c.run(ctx, opts)
}

func (c *cli) preview(opts migrate.Options, rollback bool) error {
	if rollback {
		return clikit.Usage("instance migrate: --dry-run does not combine with --rollback")
	}

	p, err := migrate.Preview(opts)
	if err != nil && !errors.Is(err, migrate.ErrConflict) && !errors.Is(err, migrate.ErrCrossDevice) {
		return err //nolint:wrapcheck // the migrate errors are already named
	}

	v := viewOf(p)
	v.DryRun, v.Action = true, "plan"

	if perr := c.Print(v, func() string { return planText(v, err) }); perr != nil {
		return perr
	}

	return err //nolint:wrapcheck // a conflict or a cross-device move makes the dry run exit 1 after it printed why
}

func viewOf(p migrate.Overview) migrateView {
	v := migrateView{
		DataDir: p.Plan.DataDir, Layout: string(p.Plan.Layout), Warnings: p.Plan.Warnings, DataBytes: p.Plan.DataBytes,
		BackupPath: p.BackupPath, BackupFree: p.BackupFree, EnoughSpace: p.EnoughSpace, Resuming: p.Plan.Resuming,
	}
	if p.Journal != nil {
		v.Journal = string(p.Journal.State)
	}

	for _, it := range p.Plan.Items {
		v.Items = append(v.Items, migrateItem{Name: it.Name, Op: string(it.Op), State: string(it.State), Dest: it.Dest, Bytes: it.Bytes, Files: it.Files})
	}

	return v
}

func planText(v migrateView, planErr error) string {
	var b strings.Builder

	clikit.WriteLinef(&b, "data directory: %s\nlayout: %s", v.DataDir, v.Layout)

	if v.Resuming {
		clikit.WriteLinef(&b, "an earlier run was interrupted (journal state %q): it resumes forward", v.Journal)
	}

	for _, it := range v.Items {
		if it.Op == string(migrate.OpLeave) {
			clikit.WriteLinef(&b, "  leave   %-28s %s", it.Name, sizeText(it.Bytes, it.Files))

			continue
		}

		clikit.WriteLinef(&b, "  %-7s %-28s -> %s [%s] %s", it.Op, it.Name, it.Dest, it.State, sizeText(it.Bytes, it.Files))
	}

	for _, w := range v.Warnings {
		clikit.WriteLinef(&b, "warning: %s", w)
	}

	if v.Layout == string(migrate.LayoutOld) {
		clikit.WriteLinef(&b, "backup: %s (the whole data directory, %d bytes)", v.BackupPath, v.DataBytes)
		clikit.WriteLinef(&b, "free space for the backup: %s (%s)", freeText(v.BackupFree), enough(v.EnoughSpace))
	}

	if planErr != nil {
		clikit.WriteLinef(&b, "blocked: %v", planErr)
	}

	clikit.WriteLinef(&b, "dry run: nothing was written")

	return b.String()
}

func sizeText(bytes, files int64) string { return fmt.Sprintf("%d bytes, %d files", bytes, files) }

func freeText(free int64) string {
	if free < 0 {
		return "unknown"
	}

	return fmt.Sprintf("%d bytes", free)
}

func enough(ok bool) string {
	if ok {
		return "enough"
	}

	return "NOT enough"
}

func (c *cli) run(ctx context.Context, opts migrate.Options) error {
	res, err := migrate.Run(ctx, opts)
	if err != nil {
		return err //nolint:wrapcheck // the migrate errors are already named
	}

	v := viewOf(migrate.Overview{Plan: res.Plan, BackupFree: -1})
	v.Action = "none"

	if res.Migrated {
		v.Action = "migrated"
	}

	if res.Backup != nil {
		v.BackupPath = res.Backup.Location
	}

	return c.Print(v, func() string {
		if !res.Migrated {
			return fmt.Sprintf("nothing to migrate in %s (layout %s)\n", v.DataDir, v.Layout)
		}

		return fmt.Sprintf("migrated %s to the instance and profile layout\nbackup: %s\nroll back with: agentink-cli instance migrate --rollback\n", v.DataDir, res.Journal.Backup.Location)
	})
}

func (c *cli) rollback(ctx context.Context, opts migrate.Options) error {
	res, err := migrate.Rollback(ctx, opts)
	if err != nil {
		return err //nolint:wrapcheck // the migrate errors are already named
	}

	v := migrateView{DataDir: opts.DataDir, Action: "rolled back"}
	if res.Backup != nil {
		v.BackupPath = res.Backup.Location
	}

	return c.Print(v, func() string {
		if res.Backup == nil {
			return "rolled back: the migration had not moved anything\n"
		}

		return fmt.Sprintf("rolled back %s from %s\n", v.DataDir, v.BackupPath)
	})
}
