package domain

import (
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
)

// ToDuckSpec converts a ParsedSpec to a DuckDB SpecRecord.
func ToDuckSpec(sp ParsedSpec) duckindex.SpecRecord {
	s := sp.Summary

	return duckindex.SpecRecord{
		Project:    s.Project,
		SpecID:     s.ID,
		Title:      s.Title,
		Path:       s.Path,
		Step:       s.Step,
		Status:     s.Status,
		Column:     s.Column,
		Level:      s.Level,
		Mode:       s.Mode,
		Branch:     s.Branch,
		Area:       s.Area,
		Tags:       append([]string(nil), s.Tags...),
		Summary:    s.Summary,
		Updated:    s.Updated,
		SpecHash:   s.SpecHash,
		TasksTotal: s.TasksTotal,
		TasksDone:  s.TasksDone,
		Archived:   s.Archived,
	}
}

// ToDuckPlan converts an api.PlanView to a DuckDB PlanRecord.
func ToDuckPlan(pl api.PlanView) duckindex.PlanRecord {
	items := make([]duckindex.PlanItemRecord, 0, len(pl.Items))
	for _, it := range pl.Items {
		items = append(items, duckindex.PlanItemRecord{
			Project:    pl.Project,
			PlanID:     pl.ID,
			Ord:        it.Ord,
			SpecID:     it.SpecID,
			Title:      it.Title,
			Note:       it.Note,
			Status:     it.Status,
			Step:       it.Step,
			Column:     it.Column,
			Terminal:   it.Terminal,
			TasksTotal: it.TasksTotal,
			TasksDone:  it.TasksDone,
		})
	}

	return duckindex.PlanRecord{
		Project:    pl.Project,
		PlanID:     pl.ID,
		Title:      pl.Title,
		Path:       pl.Path,
		Health:     pl.Health,
		PlanHash:   pl.PlanHash,
		TotalCount: pl.TotalCount,
		DoneCount:  pl.DoneCount,
		Items:      items,
	}
}

// FromDuckPlan converts a DuckDB PlanRecord back to an api.PlanView.
func FromDuckPlan(r duckindex.PlanRecord) api.PlanView {
	items := make([]api.PlanItem, 0, len(r.Items))
	for _, it := range r.Items {
		items = append(items, api.PlanItem{
			Ord:        it.Ord,
			SpecID:     it.SpecID,
			Title:      it.Title,
			Note:       it.Note,
			Status:     it.Status,
			Step:       it.Step,
			Column:     it.Column,
			Terminal:   it.Terminal,
			TasksTotal: it.TasksTotal,
			TasksDone:  it.TasksDone,
		})
	}

	return api.PlanView{
		Project:    r.Project,
		ID:         r.PlanID,
		Title:      r.Title,
		Path:       r.Path,
		Health:     r.Health,
		PlanHash:   r.PlanHash,
		TotalCount: r.TotalCount,
		DoneCount:  r.DoneCount,
		Items:      items,
	}
}

// FromDuckSpec converts a DuckDB SpecRecord back to an api.SpecSummary.
func FromDuckSpec(r duckindex.SpecRecord) api.SpecSummary {
	var out api.SpecSummary

	out.Project = r.Project
	out.ID = r.SpecID
	out.Title = r.Title
	out.Path = r.Path
	out.Step = r.Step
	out.Status = r.Status
	out.Column = r.Column
	out.Level = r.Level
	out.Mode = r.Mode
	out.Branch = r.Branch
	out.Area = r.Area
	out.Tags = append([]string(nil), r.Tags...)
	out.Summary = r.Summary
	out.Updated = r.Updated
	out.SpecHash = r.SpecHash
	out.TasksTotal = r.TasksTotal
	out.TasksDone = r.TasksDone
	out.Archived = r.Archived

	return out
}
