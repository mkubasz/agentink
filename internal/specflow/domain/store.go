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

// Store is the thread-safe in-memory projection of scanned specs, plans and workflows.
type Store struct {
	mu        sync.RWMutex
	writeMu   sync.Mutex
	specs     map[string]map[string]ParsedSpec   // project -> specID -> ParsedSpec
	plans     map[string]map[string]api.PlanView // project -> planID -> PlanView
	workflows map[string]api.ProjectWorkflow     // project -> active workflow or load error
}

// LockWrite serializes on-disk spec and plan mutations across movespec,
// logspec, setlevel, editspec, and manageplan so concurrent CAS writes never clobber
// each other.
func (s *Store) LockWrite() { s.writeMu.Lock() }

// UnlockWrite releases the spec write lock.
func (s *Store) UnlockWrite() { s.writeMu.Unlock() }

// NewStore returns an empty specflow projection store.
func NewStore() *Store {
	return &Store{
		specs:     map[string]map[string]ParsedSpec{},
		plans:     map[string]map[string]api.PlanView{},
		workflows: map[string]api.ProjectWorkflow{},
	}
}

// SetWorkflow stores the resolved workflow (or diagnostic error) for project.
func (s *Store) SetWorkflow(project string, pw api.ProjectWorkflow) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pw.Project = project
	s.workflows[project] = pw
}

// Workflow returns project's active workflow, defaulting to spec-flow when unset.
func (s *Store) Workflow(project string) api.ProjectWorkflow {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if pw, ok := s.workflows[project]; ok {
		return cloneProjectWorkflow(pw)
	}

	return api.ProjectWorkflow{
		Project:    project,
		Definition: DefaultSpecFlowWorkflow(),
	}
}

// ListWorkflows returns sorted workflows for project (or all scanned projects when empty).
func (s *Store) ListWorkflows(project string) []api.ProjectWorkflow {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]api.ProjectWorkflow, 0, len(s.workflows))

	for slug, pw := range s.workflows {
		if project != "" && slug != project {
			continue
		}

		out = append(out, cloneProjectWorkflow(pw))
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Project < out[j].Project
	})

	return out
}

func cloneProjectWorkflow(pw api.ProjectWorkflow) api.ProjectWorkflow {
	stages := make([]api.StageDefinition, len(pw.Definition.Stages))
	for i, st := range pw.Definition.Stages {
		st.AllowedStatuses = append([]string(nil), st.AllowedStatuses...)
		stages[i] = st
	}

	transitions := make([]api.TransitionRule, len(pw.Definition.Transitions))
	for i, tr := range pw.Definition.Transitions {
		tr.Guards = append([]string(nil), tr.Guards...)
		transitions[i] = tr
	}

	pw.Definition.Stages = stages
	pw.Definition.Transitions = transitions

	return pw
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

// GetPlan returns one base plan view for (project, planID).
func (s *Store) GetPlan(project, planID string) (api.PlanView, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	pl, ok := s.plans[project][planID]
	if !ok {
		return api.PlanView{}, false
	}

	return clonePlan(pl), true
}

// UpsertPlan inserts or updates one base plan and relinks it against project specs.
func (s *Store) UpsertPlan(project string, pl api.PlanView) api.PlanView {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.plans[project] == nil {
		s.plans[project] = map[string]api.PlanView{}
	}

	pl.Project = project
	s.plans[project][pl.ID] = clonePlan(pl)
	s.relinkLocked(project)

	return clonePlan(s.plans[project][pl.ID])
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

	wf := DefaultSpecFlowWorkflow()
	if pw, ok := s.workflows[project]; ok && pw.Error == "" && len(pw.Definition.Stages) > 0 {
		wf = pw.Definition
	}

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
			it.Terminal = IsTerminal(wf, sp.Summary.Column, sp.Summary.Status)
			it.TasksTotal = sp.Summary.TasksTotal
			it.TasksDone = sp.Summary.TasksDone

			if sp.Summary.Title != "" {
				it.Title = sp.Summary.Title
			}

			if it.Terminal {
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
