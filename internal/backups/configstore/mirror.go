package configstore

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// MirrorSink is what the index offers: a place to rewrite the derived rows (duckindex.Index).
type MirrorSink interface {
	ReplaceBackupMirror(ctx context.Context, targets []api.BackupTargetRow, runs []api.BackupRunRow) error
}

// MirrorRows builds the rows of the mirror from the settings and the history. The settings JSON of
// a row holds the target's own settings, which are references and plain fields, never a secret.
func MirrorRows(settings domain.Settings, history []domain.RunRecord) ([]api.BackupTargetRow, []api.BackupRunRow, error) {
	settings = settings.WithDefaults()

	own := map[domain.TargetKind]any{domain.KindLocal: settings.Targets.Local, domain.KindSFTP: settings.Targets.SFTP, domain.KindS3: settings.Targets.S3}

	targets := make([]api.BackupTargetRow, 0, len(domain.Kinds))

	for _, k := range domain.Kinds {
		raw, err := json.Marshal(own[k])
		if err != nil {
			return nil, nil, fmt.Errorf("configstore: mirror %s: %w", k, err)
		}

		r := settings.RetentionOf(k)
		targets = append(targets, api.BackupTargetRow{Kind: string(k), Enabled: settings.IsEnabled(k), KeepSets: r.Keep, KeepDays: r.Days, SettingsJSON: string(raw)})
	}

	runs := make([]api.BackupRunRow, 0, len(history))

	for _, h := range history {
		results, err := json.Marshal(h.Results)
		if err != nil {
			return nil, nil, fmt.Errorf("configstore: mirror run %s: %w", h.RunID, err)
		}

		runs = append(runs, api.BackupRunRow{
			RunID: h.RunID, SetID: string(h.SetID), StartedAt: h.StartedAt.UTC().Format(time.RFC3339), FinishedAt: h.FinishedAt.UTC().Format(time.RFC3339),
			OK: h.OK(), Error: h.Error, ResultsJSON: string(results),
		})
	}

	return targets, runs, nil
}

// Rebuild rewrites the mirror from the file and the history. It is called at start and after every
// settings or history write; it never reads the mirror back.
func Rebuild(ctx context.Context, sink MirrorSink, settings domain.Settings, history []domain.RunRecord) error {
	targets, runs, err := MirrorRows(settings, history)
	if err != nil {
		return err
	}

	if err := sink.ReplaceBackupMirror(ctx, targets, runs); err != nil {
		return fmt.Errorf("configstore: rebuild mirror: %w", err)
	}

	return nil
}
