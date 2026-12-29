package restore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/platform/secrets"
)

// Command asks to stage a restore. Confirm is the text the owner typed; it must equal SetID.
type Command struct {
	SetID   domain.SetID
	Target  domain.TargetKind
	Scope   domain.Scope
	Confirm string
}

// StageResult is what a staged restore will do at the next start.
type StageResult struct {
	SetID       domain.SetID
	SafetySetID domain.SetID
	Scope       domain.Scope
	Files       int
	Dirs        []string
}

// Event is a fact the slice reports; RestoreStaged matches contract backups/events/v1/restore-staged.
type Event interface{ EventType() string }

// Staged says (event type RestoreStaged) a verified restore waits for the next start.
type Staged struct {
	SetID       domain.SetID `json:"set_id"`
	SafetySetID domain.SetID `json:"safety_set_id"`
	Scope       string       `json:"scope"`
}

// EventType implements Event.
func (Staged) EventType() string { return "RestoreStaged" }

// Publisher receives events; an error is logged, never fatal.
type Publisher interface {
	Publish(ctx context.Context, e Event) error
}

// Deps are the ports of Stage.
type Deps struct {
	DataDir string
	Secrets secrets.Resolver
	// Key is the reference of the encryption key (settings.Encryption.Key).
	Key func() (domain.SecretRef, error)
	// OpenSealer builds the opener of a set from the key and the manifest's wrapped key (ageseal.OpenSet).
	OpenSealer func(key []byte, wrapped string) (domain.Sealer, error)
	// Target returns the target of kind k.
	Target func(ctx context.Context, k domain.TargetKind) (domain.Target, error)
	// SafetyBackup writes a set of the current state to the local target and returns its id.
	SafetyBackup func(ctx context.Context) (domain.SetID, error)
	Publisher    Publisher
	Clock        domain.Clock
	Logger       *slog.Logger
}

// Handler stages restores, one at a time.
type Handler struct {
	d  Deps
	mu sync.Mutex
}

// New wires the slice.
func New(d Deps) *Handler {
	if d.Logger == nil {
		d.Logger = slog.New(slog.DiscardHandler)
	}

	return &Handler{d: d}
}

// Stage verifies the set, decrypts the files of the scope into the staging area, takes the safety
// backup and writes pending.json last. On any error nothing is staged and the data is untouched.
//
//nolint:gocyclo // the staging steps in order
func (h *Handler) Stage(ctx context.Context, cmd Command) (StageResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if cmd.Confirm != string(cmd.SetID) || cmd.SetID == "" {
		return StageResult{}, domain.ErrConfirmMismatch
	}

	p := pathsOf(h.d.DataDir)

	if Exists(h.d.DataDir) {
		return StageResult{}, domain.ErrRestorePending
	}

	tg, err := h.d.Target(ctx, cmd.Target)
	if err != nil {
		return StageResult{}, fmt.Errorf("restore: target %s: %w", cmd.Target, err)
	}

	m, err := domain.ReadManifest(ctx, tg, cmd.SetID)
	if err != nil {
		return StageResult{}, fmt.Errorf("restore: %w", err)
	}

	if !m.HasProfile(cmd.Scope) {
		return StageResult{}, fmt.Errorf("%w: %s", ErrNoSuchProfile, cmd.Scope)
	}

	parts := m.PartsFor(cmd.Scope)
	if err := domain.VerifyStored(ctx, tg, m.ID, parts); err != nil {
		return StageResult{}, fmt.Errorf("restore: refused, nothing was staged: %w", err)
	}

	if err := os.RemoveAll(p.root); err != nil { // leftovers of an earlier failed stage
		return StageResult{}, fmt.Errorf("restore: %w", err)
	}

	files, err := h.decrypt(ctx, tg, m, parts, p)
	if err != nil {
		_ = os.RemoveAll(p.root)

		return StageResult{}, err
	}

	safety, err := h.d.SafetyBackup(ctx)
	if err != nil || safety == "" {
		_ = os.RemoveAll(p.root)

		return StageResult{}, errors.Join(domain.ErrNoSafetyBackup, err)
	}

	now := h.d.Clock.Now()

	evs, err := domain.DecideStageRestore(domain.RestoreState{}, domain.StageRestore{SetID: cmd.SetID, Scope: cmd.Scope, Confirm: cmd.Confirm, SafetySetID: safety, At: now})
	if err != nil {
		_ = os.RemoveAll(p.root)

		return StageResult{}, err //nolint:wrapcheck // the domain's own error
	}

	_ = evs // the decider has approved; the facts are the pending file and the event below

	dirs := dirsFor(m, cmd.Scope)
	pend := Pending{Format: 1, SetID: cmd.SetID, Scope: cmd.Scope.String(), SafetySetID: safety, Target: string(cmd.Target), StagedAt: now.UTC(), Files: files, Dirs: dirs}

	if err := writeJSON(p.pending(), pend); err != nil { // last: the commit marker
		_ = os.RemoveAll(p.root)

		return StageResult{}, err
	}

	h.publish(ctx, Staged{SetID: cmd.SetID, SafetySetID: safety, Scope: cmd.Scope.String()})
	h.d.Logger.Info("restore staged", "set", cmd.SetID, "scope", cmd.Scope.String(), "safety", safety, "files", len(files))

	return StageResult{SetID: cmd.SetID, SafetySetID: safety, Scope: cmd.Scope, Files: len(files), Dirs: dirs}, nil
}

func (h *Handler) publish(ctx context.Context, e Event) {
	if h.d.Publisher == nil {
		return
	}

	if err := h.d.Publisher.Publish(ctx, e); err != nil {
		h.d.Logger.Warn("restore event not published", "event", e.EventType(), "err", err)
	}
}

// decrypt opens the key, then decrypts every file or settings part of the scope into the staging
// tree, checking its size and sha256 against the manifest. Index and schema parts are verified
// (VerifyStored) but not staged: the index is rebuilt.
func (h *Handler) decrypt(ctx context.Context, tg domain.Target, m domain.Manifest, parts []domain.Part, p paths) ([]StagedFile, error) {
	ref, err := h.d.Key()
	if err != nil {
		return nil, fmt.Errorf("restore: settings: %w", err)
	}

	key, err := h.d.Secrets.Resolve(ctx, string(ref))
	if err != nil {
		return nil, fmt.Errorf("restore: the key (%s) cannot be resolved: %w", ref, err)
	}

	defer key.Zero()

	sealer, err := h.d.OpenSealer(slices.Clone(key.Bytes()), m.Cipher.WrappedKey)
	if err != nil {
		return nil, fmt.Errorf("restore: the key (%s) does not open set %s: %w", ref, m.ID, err)
	}

	var files []StagedFile

	for _, part := range parts {
		if part.Kind != domain.PartFile && part.Kind != domain.PartSettings {
			continue
		}

		f, err := decryptPart(ctx, tg, m.ID, part, sealer, filepath.Join(p.tree(), filepath.FromSlash(part.Path)))
		if err != nil {
			return nil, err
		}

		files = append(files, f)
	}

	return files, nil
}

func decryptPart(ctx context.Context, tg domain.Target, id domain.SetID, part domain.Part, sealer domain.Sealer, dst string) (StagedFile, error) {
	rc, err := tg.Get(ctx, domain.ObjectKey(id, part))
	if err != nil {
		return StagedFile{}, fmt.Errorf("restore: %s: %w", part.Path, err)
	}

	defer func() { _ = rc.Close() }()

	plain, err := sealer.Open(rc)
	if err != nil {
		return StagedFile{}, fmt.Errorf("restore: %s: %w", part.Path, err)
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return StagedFile{}, fmt.Errorf("restore: %w", err)
	}

	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // inside the staging tree, from a path that passed SafePartPath
	if err != nil {
		return StagedFile{}, fmt.Errorf("restore: %w", err)
	}

	h := sha256.New()

	n, cerr := io.Copy(io.MultiWriter(f, h), plain)
	if err := errors.Join(cerr, f.Sync(), f.Close()); err != nil {
		return StagedFile{}, fmt.Errorf("restore: %s: %w", part.Path, err)
	}

	sum := hex.EncodeToString(h.Sum(nil))
	if n != part.PlainSize || sum != part.PlainSHA256 {
		return StagedFile{}, fmt.Errorf("%w: %s decrypts to different bytes than the manifest records", domain.ErrTampered, part.Path)
	}

	return StagedFile{Path: part.Path, Size: n, SHA256: sum, Mode: part.Mode}, nil
}
