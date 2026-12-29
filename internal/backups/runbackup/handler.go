// Package runbackup is the slice behind `agentink-cli backup run` and the scheduled run (INK-52):
// snapshot the data, seal every part with age, write the set to every enabled target (a failing
// target never fails the others), apply each target's retention, record the run. It is the only
// place that resolves the encryption key, and it never logs, stores or publishes it.
package runbackup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/platform/secrets"
)

// ErrNoKeyResolver says the handler was built without a secret resolver.
var ErrNoKeyResolver = errors.New("runbackup: no secret resolver")

// Publisher receives the slice's events. A publish error is logged, never fatal to a run.
type Publisher interface {
	Publish(ctx context.Context, e Event) error
}

// HistoryWriter appends the record of a run to instance/backup-history.jsonl.
type HistoryWriter interface {
	Append(rec domain.RunRecord) error
}

// TargetFactory builds the target of kind k from the settings. Credentials of a remote target are
// resolved here, at the moment of use, through the same secrets.Resolver.
type TargetFactory func(ctx context.Context, k domain.TargetKind, s domain.Settings) (domain.Target, error)

// SealerFactory builds the sealer of a new set from the resolved key bytes (ageseal in production).
type SealerFactory func(key []byte) (domain.Sealer, error)

// Deps are the ports of the slice.
type Deps struct {
	Settings    func() (domain.Settings, error)
	Secrets     secrets.Resolver
	NewSealer   SealerFactory
	Targets     TargetFactory
	Snapshotter domain.Snapshotter
	History     HistoryWriter
	Publisher   Publisher
	Clock       domain.Clock
	IDs         domain.IDSource
	// StageDir is where a run keeps its temporary files (layout.BackupStageDir).
	StageDir   string
	HubVersion string
	Logger     *slog.Logger
}

// Handler runs backups, one at a time.
type Handler struct {
	d     Deps
	mu    sync.Mutex
	state domain.RunState
}

// New wires the slice. Publisher, History and Logger may be nil.
func New(d Deps) *Handler {
	if d.Logger == nil {
		d.Logger = slog.New(slog.DiscardHandler)
	}

	return &Handler{d: d}
}

// State is the state of the current or last run.
func (h *Handler) State() domain.RunState {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.state
}

// Handle runs one backup.
func (h *Handler) Handle(ctx context.Context, cmd Command) (Result, error) {
	settings, err := h.d.Settings()
	if err != nil {
		return Result{}, fmt.Errorf("runbackup: settings: %w", err)
	}

	now := h.d.Clock.Now()
	runID := h.d.IDs.RunID(now)

	if err := h.apply(func(s domain.RunState) ([]domain.RunEvent, error) {
		return domain.DecideStartRun(s, domain.StartRun{RunID: runID, Targets: cmd.Targets, Enabled: settings.Enabled(), At: now})
	}); err != nil {
		return Result{}, err //nolint:wrapcheck // the domain's own sentinel
	}

	targets := h.State().Targets
	h.publish(ctx, BackupStarted{RunID: runID, Targets: targets})
	h.d.Logger.Info("backup run started", "run", runID, "targets", targets)

	res, err := h.execute(ctx, settings, runID, now)
	if err != nil {
		return Result{RunID: runID}, h.abort(ctx, runID, now, err)
	}

	h.finish(ctx, res, now)

	return res, nil
}

func (h *Handler) apply(decide func(domain.RunState) ([]domain.RunEvent, error)) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	evs, err := decide(h.state)
	if err != nil {
		return err
	}

	for _, e := range evs {
		h.state = h.state.Apply(e)
	}

	return nil
}

// abort ends a run that built no set: state, history and event, with the error text (never a key).
func (h *Handler) abort(ctx context.Context, runID string, started time.Time, cause error) error {
	end := h.d.Clock.Now()

	_ = h.apply(func(s domain.RunState) ([]domain.RunEvent, error) { return domain.DecideAbort(s, cause.Error(), end) })

	h.record(domain.RunRecord{RunID: runID, StartedAt: started, FinishedAt: end, Error: cause.Error()})
	h.publish(ctx, BackupFailed{RunID: runID, Error: cause.Error()})
	h.d.Logger.Error("backup run failed", "run", runID, "err", cause)

	return cause
}

func (h *Handler) finish(ctx context.Context, res Result, started time.Time) {
	end := h.d.Clock.Now()

	_ = h.apply(func(s domain.RunState) ([]domain.RunEvent, error) { return domain.DecideComplete(s, res.SetID, end) })

	h.record(domain.RunRecord{RunID: res.RunID, SetID: res.SetID, StartedAt: started, FinishedAt: end, Results: res.Results})
	h.publish(ctx, BackupFinished(res))
	h.d.Logger.Info("backup run finished", "run", res.RunID, "set", res.SetID, "ok", res.OK())
}

func (h *Handler) record(rec domain.RunRecord) {
	if h.d.History == nil {
		return
	}

	if err := h.d.History.Append(rec); err != nil {
		h.d.Logger.Warn("backup history not written", "run", rec.RunID, "err", err)
	}
}

func (h *Handler) publish(ctx context.Context, e Event) {
	if h.d.Publisher == nil {
		return
	}

	if err := h.d.Publisher.Publish(ctx, e); err != nil {
		h.d.Logger.Warn("backup event not published", "event", e.EventType(), "err", err)
	}
}

func (h *Handler) execute(ctx context.Context, settings domain.Settings, runID string, now time.Time) (Result, error) {
	sealer, err := h.sealer(ctx, settings)
	if err != nil {
		return Result{}, err
	}

	if err := os.MkdirAll(h.d.StageDir, 0o700); err != nil {
		return Result{}, fmt.Errorf("runbackup: stage directory: %w", err)
	}

	stage, err := os.MkdirTemp(h.d.StageDir, "run-*")
	if err != nil {
		return Result{}, fmt.Errorf("runbackup: stage directory: %w", err)
	}

	defer func() { _ = os.RemoveAll(stage) }()

	id := domain.NewSetID(now, h.d.IDs.Suffix())

	snap, err := h.d.Snapshotter.Snapshot(ctx, domain.SnapshotRequest{SetID: id, StageDir: stage})
	if err != nil {
		return Result{}, fmt.Errorf("runbackup: snapshot: %w", err)
	}

	defer func() { _ = snap.Close() }()

	parts, err := sealAll(snap.Parts, sealer, stage+"/sealed")
	if err != nil {
		return Result{}, err
	}

	m := domain.Manifest{
		Format: domain.ManifestFormat, ID: id, CreatedAt: now.UTC(), HubVersion: h.d.HubVersion, DuckDBVersion: snap.DuckDBVersion,
		Cipher: domain.Cipher{Name: domain.CipherAge, KeyID: settings.Encryption.KeyID, WrappedKey: sealer.WrappedKey()},
		Parts:  parts, Profiles: snap.Profiles,
	}

	raw, err := m.Encode()
	if err != nil {
		return Result{}, fmt.Errorf("runbackup: manifest: %w", err)
	}

	res := Result{RunID: runID, SetID: id}

	for _, k := range h.State().Targets {
		tr := h.writeTarget(ctx, settings, k, m, raw, stage+"/sealed", now)
		res.Results = append(res.Results, tr)

		_ = h.apply(func(s domain.RunState) ([]domain.RunEvent, error) { return domain.DecideFinishTarget(s, tr) })
	}

	return res, nil
}

// sealer resolves the key, builds the sealer and zeroes the resolved bytes at once.
func (h *Handler) sealer(ctx context.Context, settings domain.Settings) (domain.Sealer, error) {
	if h.d.Secrets == nil {
		return nil, ErrNoKeyResolver
	}

	key, err := h.d.Secrets.Resolve(ctx, string(settings.Encryption.Key))
	if err != nil {
		return nil, fmt.Errorf("runbackup: the encryption key (%s) cannot be resolved, so no set is written: %w", settings.Encryption.Key, err)
	}

	defer key.Zero()

	s, err := h.d.NewSealer(slices.Clone(key.Bytes()))
	if err != nil {
		return nil, fmt.Errorf("runbackup: the encryption key (%s) is not usable: %w", settings.Encryption.Key, err)
	}

	return s, nil
}

// writeTarget puts the set on one target and applies its retention; every error stays in the result.
func (h *Handler) writeTarget(ctx context.Context, settings domain.Settings, k domain.TargetKind, m domain.Manifest, manifest []byte, sealedDir string, now time.Time) domain.TargetResult {
	tr := domain.TargetResult{Target: k}

	tg, err := h.d.Targets(ctx, k, settings)
	if err != nil {
		tr.Error = fmt.Sprintf("target %s: %v", k, err)

		return tr
	}

	if err := tg.Check(ctx); err != nil {
		tr.Error = fmt.Sprintf("target %s is not usable: %v", k, err)

		return tr
	}

	n, err := putSet(ctx, tg, m, manifest, sealedDir)
	if err != nil {
		tr.Error = fmt.Sprintf("target %s: %v", k, err)

		return tr
	}

	tr.OK, tr.Bytes = true, n

	pruned, err := h.retain(ctx, tg, m.ID, settings.RetentionOf(k), now)
	tr.Pruned = pruned

	if err != nil {
		tr.Error = fmt.Sprintf("retention on %s: %v", k, err) // the set is written; only the clean-up failed
	}

	h.d.Logger.Info("backup written", "run", h.State().RunID, "set", m.ID, "target", k, "bytes", n, "pruned", pruned)

	return tr
}

// retain prunes the sets beyond the target's retention and any incomplete set left by a crashed run.
// The set just written is never pruned.
func (h *Handler) retain(ctx context.Context, tg domain.Target, current domain.SetID, r domain.Retention, now time.Time) (int, error) {
	sets, err := domain.ListSets(ctx, tg)
	if err != nil && len(sets) == 0 {
		return 0, err //nolint:wrapcheck // the domain's own error
	}

	ids := make([]domain.SetID, 0, len(sets))
	for _, s := range sets {
		ids = append(ids, s.ID)
	}

	_, prune := domain.PlanRetention(ids, r, now)
	prune = slices.DeleteFunc(prune, func(id domain.SetID) bool { return id == current })

	incomplete, ierr := domain.IncompleteSets(ctx, tg)
	if ierr != nil {
		return 0, ierr //nolint:wrapcheck // the domain's own error
	}

	var errs []error

	pruned := 0

	for _, id := range prune {
		if derr := domain.DeleteSet(ctx, tg, id); derr != nil {
			errs = append(errs, derr)

			continue
		}

		pruned++
	}

	for _, id := range incomplete {
		if id != current {
			errs = append(errs, domain.DeleteSet(ctx, tg, id))
		}
	}

	return pruned, errors.Join(errs...)
}
