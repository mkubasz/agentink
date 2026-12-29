package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/migrate"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
	worlds "github.com/mkubasz/agentink/internal/worlds/domain"
)

const toggleOn = "on"

// migrateLayout is the hub's layout check at start (INK-69, slice M4). It runs under the data
// lock, before any store is opened. With MigrateOnStart off (a zero-value config, or
// AGENTINK_MIGRATE_ON_START=off) it does nothing. With it on, which is the default since H4, the old layout
// is migrated (backup first), or, when AutoMigrate is off, the hub refuses to start and names the
// command. A newer layout, a conflict or a failed migration also stop the hub with a message; the
// hub never rolls back on its own.
func migrateLayout(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	if cfg.MigrateOnStart != toggleOn {
		return nil
	}

	scope := tenancy.DefaultScope()

	plan, err := migrate.PlanFor(cfg.DataDir, scope)
	if err != nil {
		return fmt.Errorf("agentinkd: the data directory %s cannot be used: %w (agentink-cli instance migrate --dry-run shows the plan)", cfg.DataDir, err)
	}

	j, interrupted, err := migrate.ReadJournal(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("agentinkd: %w", err)
	}

	if plan.Layout != migrate.LayoutOld && (!interrupted || j.State == migrate.StateFinished) {
		return nil // fresh or already migrated
	}

	if cfg.AutoMigrate == "off" {
		return fmt.Errorf("agentinkd: %s still has the old data layout and automatic migration is off (%s=off): "+
			"run `agentink-cli instance migrate` (add --dry-run to see the plan), then start the hub again", cfg.DataDir, config.EnvAutoMigrate)
	}

	logger.Info("migrating the data directory to the instance and profile layout", "data", cfg.DataDir)

	res, err := migrate.Run(ctx, migrate.Options{DataDir: cfg.DataDir, BackupDir: cfg.MigrateBackupDir, Scope: scope, World: worlds.MigrationRules(), FallbackWorld: worlds.DefaultWorld})
	if err != nil {
		return fmt.Errorf("agentinkd: migrating %s failed: %w (nothing was rolled back: fix the cause and start again, or run `agentink-cli instance migrate --rollback`)", cfg.DataDir, err)
	}

	attrs := []any{"data", cfg.DataDir, "migrated", res.Migrated}
	if res.Journal.Backup != nil {
		attrs = append(attrs, "backup", res.Journal.Backup.Location)
	}

	logger.Info("data directory migrated", attrs...)

	return nil
}
