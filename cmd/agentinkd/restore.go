package main

import (
	"fmt"
	"log/slog"

	"github.com/mkubasz/agentink/internal/backups/restore"
	"github.com/mkubasz/agentink/internal/platform/config"
)

// applyStagedRestore applies a restore that was staged before the last stop (INK-52, ADR 0050). It
// runs under the data lock, before the layout check and before any store or index opens, so no
// open file sits on the directories it swaps. With nothing staged it does nothing. A failed apply
// has put the old data back and recorded the cause in restore-pending/failed.json; the hub stops
// with that message instead of starting on data the owner did not expect.
func applyStagedRestore(cfg config.Config, logger *slog.Logger) error {
	rep, err := restore.Apply(cfg.DataDir, restore.Options{Logger: logger})
	if err != nil {
		return fmt.Errorf("agentinkd: the staged restore could not be applied: %w (the old data is in place; see %s/restore-pending/failed.json)", err, cfg.DataDir)
	}

	if rep.Applied {
		logger.Info("staged restore applied before the stores opened", "set", rep.SetID, "scope", rep.Scope)
	}

	return nil
}
