package domain

import (
	"slices"
	"sort"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// SpecFilter narrows listed specs.
type SpecFilter struct {
	Project         string
	PlanID          string
	Column          string
	Step            string
	Status          string
	Area            string
	Tag             string
	IncludeArchived bool
}

// Store is the thread-safe in-memory projection of scanned specs and plans.
type Store struct {
	mu      sync.RWMutex
	writeMu sync.Mutex
	specs   map[string]map[string]ParsedSpec   // project -> specID -> ParsedSpec
	plans   map[string]map[string]api.PlanView // project -> planID -> PlanView
}

// LockWrite serializes on-disk spec mutations across movespec and logspec so
// concurrent CAS writes on the same repository never clobber each other.
func (s *Store) LockWrite() { s.writeMu.Lock() }

// UnlockWrite releases the spec write lock.
func (s *Store) UnlockWrite() { s.writeMu.Unlock() }

// NewStore returns an empty specflow projection store.
func NewStore() *Store {
	return &Store{
		specs: map[string]map[string]ParsedSpec{},
		plans: map[string]map[string]api.PlanView{},
	}
}

// ReplaceProject replaces all scanned specs and plans for project and links
// plan queue items to their matching spec cards.
func (s *Store) ReplaceProject(project string, specs []ParsedSpec, plans []api.PlanView) ([]ParsedSpec, []api.PlanView) {
	s.mu.Lock()
	defer s.mu.Unlock()

	specMap := make(map[string]ParsedSpec, len(specs))
	for _, sp := range specs {
		specMap[sp.Summary.ID] = sp
	}

	planMap := make(map[string]api.PlanView, len(plans))
	for _, pl := range plans {
		planMap[pl.ID] = pl
	}

	s.specs[project] = specMap
	s.plans[project] = planMap
	s.relinkLocked(project)

	return s.projectSpecsLocked(project), s.projectPlansLocked(project)
}

// UpsertSpec inserts or updates one spec card and refreshes any referencing plans.
func (s *Store) UpsertSpec(project string, sp ParsedSpec) ParsedSpec {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.specs[project] == nil {
		s.specs[project] = map[string]ParsedSpec{}
	}

	s.specs[project][sp.Summary.ID] = sp
	s.relinkLocked(project)

	return s.specs[project][sp.Summary.ID]
}

// PlanIDForSpec returns the first base plan id referencing (project, specID),
// or "" if none links it.
func (s *Store) PlanIDForSpec(project, specID string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if sp, ok := s.specs[project][specID]; ok && sp.Summary.PlanID != "" {
		return sp.Summary.PlanID
	}

	for _, pl := range s.plans[project] {
		for _, it := range pl.Items {
			if it.SpecID == specID {
				return pl.ID
			}
		}
	}

	return ""
}

// GetSpec returns one parsed spec card.
func (s *Store) GetSpec(project, specID string) (ParsedSpec, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sp, ok := s.specs[project][specID]

	return sp, ok
}

// ListSpecs returns spec summaries matching f, sorted by project then spec id.
func (s *Store) ListSpecs(f SpecFilter) []api.SpecSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]api.SpecSummary, 0)

	for project, byID := range s.specs {
		if f.Project != "" && project != f.Project {
			continue
		}

		for _, sp := range byID {
			if !matchSpecSummary(sp.Summary, f) {
				continue
			}

			out = append(out, sp.Summary)
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Project != out[j].Project {
			return out[i].Project < out[j].Project
		}

		return out[i].ID < out[j].ID
	})

	return out
}

// ListPlans returns base plans for project (or all projects when empty).
func (s *Store) ListPlans(project string) []api.PlanView {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]api.PlanView, 0)

	for proj, byID := range s.plans {
		if project != "" && proj != project {
			continue
		}

		for _, pl := range byID {
			out = append(out, clonePlan(pl))
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Project != out[j].Project {
			return out[i].Project < out[j].Project
		}

		return out[i].ID < out[j].ID
	})

	return out
}

func (s *Store) relinkLocked(project string) {
	specMap := s.specs[project]
	planMap := s.plans[project]

	// Clear prior plan links before recomputing deterministically by sorted plan ID.
	for id, sp := range specMap {
		sp.Summary.PlanID = ""
		specMap[id] = sp
	}

	planIDs := make([]string, 0, len(planMap))
	for id := range planMap {
		planIDs = append(planIDs, id)
	}

	sort.Strings(planIDs)

	for _, pid := range planIDs {
		pl := clonePlan(planMap[pid])
		done := 0

		for i := range pl.Items {
			it := &pl.Items[i]
			if it.SpecID == "" {
				it.Status = "unopened"

				continue
			}

			sp, ok := specMap[it.SpecID]
			if !ok {
				it.Status = "unopened"

				continue
			}

			if sp.Summary.PlanID == "" {
				sp.Summary.PlanID = pid
				specMap[it.SpecID] = sp
			}

			it.Status = sp.Summary.Status
			it.Step = sp.Summary.Step
			it.Column = sp.Summary.Column
			it.TasksTotal = sp.Summary.TasksTotal
			it.TasksDone = sp.Summary.TasksDone

			if sp.Summary.Title != "" {
				it.Title = sp.Summary.Title
			}

			if sp.Summary.Status == StatusDone {
				done++
			}
		}

		pl.TotalCount = len(pl.Items)
		pl.DoneCount = done
		planMap[pid] = pl
	}
}

func (s *Store) projectSpecsLocked(project string) []ParsedSpec {
	byID := s.specs[project]
	out := make([]ParsedSpec, 0, len(byID))

	for _, sp := range byID {
		out = append(out, sp)
	}

	return out
}

func (s *Store) projectPlansLocked(project string) []api.PlanView {
	byID := s.plans[project]
	out := make([]api.PlanView, 0, len(byID))

	for _, pl := range byID {
		out = append(out, clonePlan(pl))
	}

	return out
}

func clonePlan(pl api.PlanView) api.PlanView {
	pl.Items = append([]api.PlanItem(nil), pl.Items...)

	return pl
}

func matchSpecSummary(s api.SpecSummary, f SpecFilter) bool {
	if !f.IncludeArchived && s.Archived {
		return false
	}

	checks := [][2]string{
		{f.PlanID, s.PlanID},
		{f.Column, s.Column},
		{f.Step, s.Step},
		{f.Status, s.Status},
		{f.Area, s.Area},
	}
	for _, c := range checks {
		if c[0] != "" && c[1] != c[0] {
			return false
		}
	}

	if f.Tag != "" && !slices.Contains(s.Tags, f.Tag) {
		return false
	}

	return true
}
