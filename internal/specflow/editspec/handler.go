// Package editspec is the slice that writes one accepted change into a spec: only
// into the text it was made for, never into the parts that are the record, and with
// one line in the log (ADR 0075). It commits nothing.
package editspec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/specguard"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

// ActionEdit marks the SpecChanged of an accepted change.
const ActionEdit = "edit"

const maxNoteRunes = 300

// ErrOver means that the spec is closed or in the archive.
var ErrOver = errors.New("specflow: the spec is closed")

// Publisher is the event bus the slice emits to.
type Publisher interface {
	Publish(ctx context.Context, e eventlog.Envelope) error
}

// Projects resolves a project by slug.
type Projects interface {
	Get(slug string) (api.Project, error)
}

// Texts reads a spec's file in a checkout.
type Texts interface {
	ReadText(ctx context.Context, proj api.Project, folder, specID string) (domain.SpecText, error)
}

// Specs are the specs on the board, with the one lock of all writes to their files.
type Specs interface {
	LockWrite()
	UnlockWrite()
	Workflow(project string) api.ProjectWorkflow
	UpsertSpec(project string, sp domain.ParsedSpec) domain.ParsedSpec
}

// IndexUpdater updates DuckDB after a successful write.
type IndexUpdater interface {
	UpsertSpec(ctx context.Context, s duckindex.SpecRecord) error
}

// Handler changes specs.
type Handler struct {
	bus      Publisher
	projects Projects
	texts    Texts
	store    Specs
	index    IndexUpdater
	now      func() time.Time
}

// New wires the slice. now may be nil for the wall clock.
func New(bus Publisher, projects Projects, texts Texts, store Specs, index IndexUpdater, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{bus: bus, projects: projects, texts: texts, store: store, index: index, now: now}
}

// Handle writes the change and returns the spec's new text. It is
// domain.ErrConflict when the text is not the one the change was made for.
func (h *Handler) Handle(ctx context.Context, project string, cmd Command) (string, error) {
	proj, err := h.projects.Get(project)
	if err != nil {
		return "", fmt.Errorf("%w: project %q", domain.ErrNotFound, project)
	}

	h.store.LockWrite()
	defer h.store.UnlockWrite()

	spec, err := h.texts.ReadText(ctx, proj, cmd.Folder, cmd.SpecID)

	switch {
	case err != nil:
		return "", err
	case spec.Over:
		return "", fmt.Errorf("%w: %s", ErrOver, cmd.SpecID)
	case specguard.TextHash(spec.Text) != cmd.Hash:
		return "", domain.ErrConflict
	}

	text, err := specguard.EditSpec(spec.Text, cmd.Old, cmd.New)
	if err != nil {
		return "", err
	}

	now := h.now() // the line keeps the hub's clock; the envelope is UTC
	entry := now.Format("2006-01-02 15:04") + " — " + oneLine(cmd.Note)
	data := domain.AppendLogLine([]byte(text), entry)

	file, err := domain.SafeFilePath(spec.Dir, spec.File)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(file)
	if err != nil {
		return "", fmt.Errorf("editspec: stat: %w", err)
	}

	if err := domain.AtomicWriteFile(file, data, info.Mode().Perm()); err != nil {
		return "", err
	}

	if own, err := os.Stat(filepath.Join(proj.Path, filepath.FromSlash(spec.File))); err == nil && isSame(file, own) {
		return string(data), h.refresh(ctx, proj, spec.File, data, entry, now)
	}

	return string(data), nil
}

func isSame(file string, own os.FileInfo) bool {
	info, err := os.Stat(file)

	return err == nil && os.SameFile(info, own)
}

// oneLine is a note as one line of the log, cut when it is long.
func oneLine(note string) string {
	r := []rune(strings.Join(strings.Fields(note), " "))
	if len(r) > maxNoteRunes {
		return string(r[:maxNoteRunes]) + "…"
	}

	return string(r)
}

// refresh shows the change on the board. The board has the project's own copies,
// so a change in a worktree is not on it.
func (h *Handler) refresh(ctx context.Context, proj api.Project, file string, data []byte, entry string, now time.Time) error {
	wf := h.store.Workflow(proj.Slug).Definition

	fresh, ok := domain.ParseSpecFileWithWorkflow(proj.Slug, file, data, false, wf)
	if !ok {
		return fmt.Errorf("editspec: reparse failed for %s", file)
	}

	fresh = h.store.UpsertSpec(proj.Slug, fresh)
	if h.index != nil {
		_ = h.index.UpsertSpec(ctx, domain.ToDuckSpec(fresh))
	}

	payload, err := json.Marshal(domain.SpecChangedData{
		SpecID: fresh.Summary.ID, Title: fresh.Summary.Title, Path: fresh.Summary.Path, Vault: fresh.AgentContext.Vault,
		Step: fresh.Summary.Step, Status: fresh.Summary.Status, Column: fresh.Summary.Column, WorkflowID: wf.ID,
		Terminal: domain.IsTerminal(wf, fresh.Summary.Column, fresh.Summary.Status),
		Branch:   fresh.Summary.Branch, Updated: fresh.Summary.Updated, SpecHash: fresh.Summary.SpecHash,
		Note: entry, Action: ActionEdit,
	})
	if err != nil {
		return fmt.Errorf("editspec: marshal event: %w", err)
	}

	id := eventlog.NewID(now)

	return h.bus.Publish(ctx, eventlog.Envelope{
		ID: id, SchemaVersion: domain.SpecChangedSchemaVersion, Type: domain.EventSpecChanged, At: now.UTC(), Project: proj.Slug,
		Subject: "spec/" + fresh.Summary.ID, Rev: 1, CorrelationID: id, Data: payload,
	})
}
