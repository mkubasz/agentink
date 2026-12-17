package manage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/scout/domain"
)

// SaveReport stores the Markdown research report on disk and records ScoutReportSaved.
func (h *Handler) SaveReport(ctx context.Context, id string, req api.SaveScoutReportRequest) (api.ScoutExpedition, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutExpedition{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	if strings.TrimSpace(req.Markdown) == "" {
		return api.ScoutExpedition{}, domain.ErrEmptyReport
	}

	if h.reports != nil {
		if _, err := h.reports.Save(id, req.Markdown); err != nil {
			return api.ScoutExpedition{}, err
		}
	}

	if exp.Sandbox != nil && exp.Sandbox.WorkspaceDir != "" {
		_ = os.WriteFile(filepath.Join(exp.Sandbox.WorkspaceDir, "report.md"), []byte(req.Markdown), 0o600)
	}

	err := h.publish(ctx, streamSlug(exp.Project), id, domain.EventReportSaved, domain.ReportSavedData{
		ID:       id,
		Complete: req.Complete,
		Summary:  strings.TrimSpace(req.Summary),
	})
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	return h.GetExpedition(id)
}

// ExportReport writes a saved expedition report safely into a registered
// project's docs/research/<filename>.md after validating symlink containment.
func (h *Handler) ExportReport(ctx context.Context, id string, req api.ExportScoutReportRequest) (api.ExportScoutReportResponse, error) {
	exp, err := h.GetExpedition(id)
	if err != nil {
		return api.ExportScoutReportResponse{}, err
	}

	if strings.TrimSpace(exp.ReportMarkdown) == "" {
		return api.ExportScoutReportResponse{}, domain.ErrNoReportToExport
	}

	slug := firstNonEmpty(req.Project, exp.Project)
	if slug == "" || h.projects == nil {
		return api.ExportScoutReportResponse{}, fmt.Errorf("%w: target project required", ErrProjectNotFound)
	}

	proj, err := h.projects.Get(slug)
	if err != nil {
		return api.ExportScoutReportResponse{}, fmt.Errorf("%w: %s", ErrProjectNotFound, slug)
	}

	name, err := resolveExportFilename(exp.Topic, req.Filename)
	if err != nil {
		return api.ExportScoutReportResponse{}, err
	}

	relPath := filepath.Join("docs", "research", name)

	fullPath, err := safeProjectExportPath(proj.Path, relPath)
	if err != nil {
		return api.ExportScoutReportResponse{}, err
	}

	if err := os.MkdirAll(filepath.Dir(fullPath), 0o750); err != nil {
		return api.ExportScoutReportResponse{}, fmt.Errorf("scout: mkdir research dir: %w", err)
	}

	if err := os.WriteFile(fullPath, []byte(exp.ReportMarkdown), 0o600); err != nil {
		return api.ExportScoutReportResponse{}, fmt.Errorf("scout: write exported report: %w", err)
	}

	slashRel := filepath.ToSlash(relPath)
	_ = h.publish(ctx, streamSlug(exp.Project), id, domain.EventReportExported, domain.ReportExportedData{
		ID:      id,
		Project: proj.Slug,
		Path:    slashRel,
	})

	return api.ExportScoutReportResponse{
		Project: proj.Slug,
		Path:    slashRel,
	}, nil
}

func resolveExportFilename(topic, requested string) (string, error) {
	name := strings.TrimSpace(requested)
	if name == "" {
		name = domain.SlugifyTopic(topic) + ".md"
	}

	if !strings.HasSuffix(name, ".md") {
		name += ".md"
	}

	if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") || strings.HasPrefix(name, ".") {
		return "", fmt.Errorf("%w: %q", domain.ErrBadExportPath, name)
	}

	return name, nil
}

func safeProjectExportPath(projectRoot, relPath string) (string, error) {
	realRoot, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return "", fmt.Errorf("scout: resolve project root: %w", err)
	}

	target := filepath.Join(realRoot, relPath)
	if err := verifyAncestorWithinRoot(realRoot, filepath.Dir(target), domain.ErrBadExportPath); err != nil {
		return "", err
	}

	cleanRel, err := filepath.Rel(realRoot, target)
	if err != nil || strings.HasPrefix(cleanRel, "..") {
		return "", fmt.Errorf("%w: escapes project root", domain.ErrBadExportPath)
	}

	return target, nil
}
