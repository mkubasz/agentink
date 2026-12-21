package domain

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// ExpeditionFilter narrows listed expeditions.
type ExpeditionFilter struct {
	Project string
	Status  string
}

// Expeditions is the pure event-sourced projection of all Scout expeditions.
type Expeditions struct {
	mu   sync.RWMutex
	byID map[string]api.ScoutExpedition
}

// NewExpeditions returns an empty Expeditions projection.
func NewExpeditions() *Expeditions {
	return &Expeditions{byID: map[string]api.ScoutExpedition{}}
}

// Apply folds one Scout lifecycle event into the projection.
func (e *Expeditions) Apply(env eventlog.Envelope) error {
	switch env.Type {
	case EventExpeditionCreated:
		return e.applyCreated(env)
	case EventPlanUpdated:
		return e.applyPlanUpdated(env)
	case EventExpeditionLaunched:
		return e.applyLaunched(env)
	case EventWaypointUpdated:
		return e.applyWaypointUpdated(env)
	case EventJournalAppended:
		return e.applyJournalAppended(env)
	case EventReportSaved:
		return e.applyReportSaved(env)
	case EventExpeditionStopped:
		return e.applyStopped(env)
	case EventReportExported:
		return e.applyExported(env)
	case EventSandboxProvisioned:
		return e.applySandboxProvisioned(env)
	default:
		return nil
	}
}

func (e *Expeditions) applyCreated(env eventlog.Envelope) error {
	var d ExpeditionCreatedData
	if err := json.Unmarshal(env.Data, &d); err != nil {
		return fmt.Errorf("scout: bad %s data: %w", env.Type, err)
	}

	id := d.ID
	if id == "" {
		id = strings.TrimPrefix(env.Subject, "scout/")
	}

	exp := api.ScoutExpedition{
		ID:           id,
		Topic:        d.Topic,
		Objective:    d.Objective,
		CampaignRef:  d.CampaignRef,
		Project:      d.Project,
		Status:       StatusPlanned,
		RuntimeMode:  d.RuntimeMode,
		Profile:      d.Profile,
		Model:        d.Model,
		Effort:       d.Effort,
		AutoStart:    d.AutoStart,
		Budget:       cloneBudget(d.Budget),
		Sandbox:      cloneSandbox(d.Sandbox),
		EquipmentIDs: append([]string(nil), d.EquipmentIDs...),
		ScholarNote:  d.ScholarNote,
		Waypoints:    cloneWaypoints(d.Waypoints),
		Journal: []api.ScoutJournalEntry{
			{
				At:      env.At,
				Actor:   "scholar",
				Message: fmt.Sprintf("Uczony przygotował plan wyprawy (%d etapów) dla tematu „%s”.", len(d.Waypoints), d.Topic),
			},
		},
		CreatedAt: env.At,
		UpdatedAt: env.At,
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	e.byID[id] = exp

	return nil
}

func (e *Expeditions) applyPlanUpdated(env eventlog.Envelope) error {
	var d PlanUpdatedData
	if err := json.Unmarshal(env.Data, &d); err != nil {
		return fmt.Errorf("scout: bad %s data: %w", env.Type, err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	exp, ok := e.byID[d.ID]
	if !ok {
		return nil
	}

	if d.Objective != "" {
		exp.Objective = d.Objective
	}

	if d.ScholarNote != "" {
		exp.ScholarNote = d.ScholarNote
	}

	if d.EquipmentIDs != nil {
		exp.EquipmentIDs = append([]string(nil), d.EquipmentIDs...)
	}

	exp.Waypoints = cloneWaypoints(d.Waypoints)
	exp.Journal = append(exp.Journal, api.ScoutJournalEntry{
		At:      env.At,
		Actor:   "scholar",
		Message: fmt.Sprintf("Zaktualizowano plan wyprawy (%d etapów).", len(d.Waypoints)),
	})
	exp.UpdatedAt = env.At
	e.byID[d.ID] = exp

	return nil
}

func (e *Expeditions) applyLaunched(env eventlog.Envelope) error {
	var d ExpeditionLaunchedData
	if err := json.Unmarshal(env.Data, &d); err != nil {
		return fmt.Errorf("scout: bad %s data: %w", env.Type, err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	exp, ok := e.byID[d.ID]
	if !ok {
		return nil
	}

	exp.Status = StatusRunning
	exp.MissionID = d.MissionID

	if len(d.RuntimeHandle) > 0 {
		exp.RuntimeHandle = make(map[string]string, len(d.RuntimeHandle))
		maps.Copy(exp.RuntimeHandle, d.RuntimeHandle)
	}

	// Activate first pending waypoint when Scout departs.
	hasActive := false

	for _, wp := range exp.Waypoints {
		if wp.Status == WaypointActive {
			hasActive = true

			break
		}
	}

	if !hasActive {
		for i := range exp.Waypoints {
			if exp.Waypoints[i].Status == WaypointPending {
				ts := env.At
				exp.Waypoints[i].Status = WaypointActive
				exp.Waypoints[i].UpdatedAt = &ts

				break
			}
		}
	}

	msg := strings.TrimSpace(d.Note)
	if msg == "" {
		msg = "Zwiadowca wyruszył na wyprawę badawczą."
	}

	exp.Journal = append(exp.Journal, api.ScoutJournalEntry{
		At:      env.At,
		Actor:   "scout",
		Message: msg,
	})
	exp.UpdatedAt = env.At
	e.byID[d.ID] = exp

	return nil
}

func (e *Expeditions) applyWaypointUpdated(env eventlog.Envelope) error {
	var d WaypointUpdatedData
	if err := json.Unmarshal(env.Data, &d); err != nil {
		return fmt.Errorf("scout: bad %s data: %w", env.Type, err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	exp, ok := e.byID[d.ID]
	if !ok {
		return nil
	}

	wpTitle, found := updateWaypointInSlice(exp.Waypoints, d, env.At)
	if !found {
		return nil
	}

	syncExpeditionStatusFromWaypoint(&exp, d.Status, env.At)

	actor := strings.TrimSpace(d.Actor)
	if actor == "" {
		actor = "scout"
	}

	msg := fmt.Sprintf("Etap „%s” → %s", wpTitle, d.Status)
	if d.Note != "" {
		msg += ": " + d.Note
	}

	exp.Journal = append(exp.Journal, api.ScoutJournalEntry{
		At:         env.At,
		Actor:      actor,
		Message:    msg,
		WaypointID: d.WaypointID,
	})
	exp.UpdatedAt = env.At
	e.byID[d.ID] = exp

	return nil
}

func updateWaypointInSlice(wps []api.ScoutWaypoint, d WaypointUpdatedData, at time.Time) (string, bool) {
	for i := range wps {
		if wps[i].ID != d.WaypointID {
			continue
		}

		wps[i].Status = d.Status
		if d.Note != "" {
			wps[i].Note = d.Note
		}

		if d.SourcesCount != nil {
			wps[i].SourcesCount = *d.SourcesCount
		}

		ts := at
		wps[i].UpdatedAt = &ts

		return wps[i].Title, true
	}

	return "", false
}

func syncExpeditionStatusFromWaypoint(exp *api.ScoutExpedition, wpStatus string, at time.Time) {
	switch {
	case wpStatus == WaypointActive && (exp.Status == StatusPlanned || exp.Status == StatusPaused):
		exp.Status = StatusRunning
	case wpStatus == WaypointBlocked && exp.Status == StatusRunning:
		exp.Status = StatusPaused
	}

	if !exp.HasReport {
		return
	}

	for _, wp := range exp.Waypoints {
		if wp.Status != WaypointDone {
			return
		}
	}

	exp.Status = StatusDone
	fin := at
	exp.FinishedAt = &fin
}

func (e *Expeditions) applyJournalAppended(env eventlog.Envelope) error {
	var d JournalAppendedData
	if err := json.Unmarshal(env.Data, &d); err != nil {
		return fmt.Errorf("scout: bad %s data: %w", env.Type, err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	exp, ok := e.byID[d.ID]
	if !ok {
		return nil
	}

	exp.Journal = append(exp.Journal, api.ScoutJournalEntry{
		At:         env.At,
		Actor:      d.Actor,
		Message:    d.Message,
		WaypointID: d.WaypointID,
	})
	exp.UpdatedAt = env.At
	e.byID[d.ID] = exp

	return nil
}

func (e *Expeditions) applyReportSaved(env eventlog.Envelope) error {
	var d ReportSavedData
	if err := json.Unmarshal(env.Data, &d); err != nil {
		return fmt.Errorf("scout: bad %s data: %w", env.Type, err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	exp, ok := e.byID[d.ID]
	if !ok {
		return nil
	}

	exp.HasReport = true
	if d.Complete {
		exp.Status = StatusDone
		fin := env.At
		exp.FinishedAt = &fin

		for i := range exp.Waypoints {
			if exp.Waypoints[i].Status == WaypointActive || exp.Waypoints[i].Status == WaypointPending {
				ts := env.At
				exp.Waypoints[i].Status = WaypointDone
				exp.Waypoints[i].UpdatedAt = &ts
			}
		}
	}

	msg := "Zapisano raport z wyprawy."
	if d.Summary != "" {
		msg = "Raport zapisany: " + d.Summary
	}

	exp.Journal = append(exp.Journal, api.ScoutJournalEntry{
		At:      env.At,
		Actor:   "scout",
		Message: msg,
	})
	exp.UpdatedAt = env.At
	e.byID[d.ID] = exp

	return nil
}

func (e *Expeditions) applyStopped(env eventlog.Envelope) error {
	var d ExpeditionStoppedData
	if err := json.Unmarshal(env.Data, &d); err != nil {
		return fmt.Errorf("scout: bad %s data: %w", env.Type, err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	exp, ok := e.byID[d.ID]
	if !ok {
		return nil
	}

	exp.Status = StatusStopped
	fin := env.At
	exp.FinishedAt = &fin

	msg := "Wyprawa zatrzymana przez właściciela."
	if d.Reason != "" {
		msg = "Wyprawa zatrzymana: " + d.Reason
	}

	exp.Journal = append(exp.Journal, api.ScoutJournalEntry{
		At:      env.At,
		Actor:   "owner",
		Message: msg,
	})
	exp.UpdatedAt = env.At
	e.byID[d.ID] = exp

	return nil
}

func (e *Expeditions) applyExported(env eventlog.Envelope) error {
	var d ReportExportedData
	if err := json.Unmarshal(env.Data, &d); err != nil {
		return fmt.Errorf("scout: bad %s data: %w", env.Type, err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	exp, ok := e.byID[d.ID]
	if !ok {
		return nil
	}

	exp.ExportedPath = d.Project + "/" + d.Path
	exp.Journal = append(exp.Journal, api.ScoutJournalEntry{
		At:      env.At,
		Actor:   "owner",
		Message: fmt.Sprintf("Wyeksportowano raport do projektu %s (%s).", d.Project, d.Path),
	})
	exp.UpdatedAt = env.At
	e.byID[d.ID] = exp

	return nil
}

func (e *Expeditions) applySandboxProvisioned(env eventlog.Envelope) error {
	var d SandboxProvisionedData
	if err := json.Unmarshal(env.Data, &d); err != nil {
		return fmt.Errorf("scout: bad %s data: %w", env.Type, err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	exp, ok := e.byID[d.ID]
	if !ok {
		return nil
	}

	sb := d.Sandbox
	exp.Sandbox = &sb

	msg := strings.TrimSpace(d.Note)
	if msg == "" {
		msg = fmt.Sprintf("Przygotowano kontener badawczy OpenShell + Marimo (`%s`, port %d).", sb.SandboxName, sb.MarimoPort)
	}

	exp.Journal = append(exp.Journal, api.ScoutJournalEntry{
		At:      env.At,
		Actor:   "scholar",
		Message: msg,
	})
	exp.UpdatedAt = env.At
	e.byID[d.ID] = exp

	return nil
}

// Get returns a deep copy of one expedition by id.
func (e *Expeditions) Get(id string) (api.ScoutExpedition, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	exp, ok := e.byID[id]
	if !ok {
		return api.ScoutExpedition{}, false
	}

	return cloneExpedition(exp), true
}

// List returns expeditions matching f sorted newest first.
func (e *Expeditions) List(f ExpeditionFilter) []api.ScoutExpedition {
	e.mu.RLock()
	defer e.mu.RUnlock()

	out := make([]api.ScoutExpedition, 0, len(e.byID))
	for _, exp := range e.byID {
		if f.Project != "" && exp.Project != f.Project {
			continue
		}

		if f.Status != "" && exp.Status != f.Status {
			continue
		}

		out = append(out, cloneExpedition(exp))
	}

	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}

		return out[i].ID > out[j].ID
	})

	return out
}

func cloneExpedition(in api.ScoutExpedition) api.ScoutExpedition {
	out := in
	out.Budget = cloneBudget(in.Budget)
	out.Sandbox = cloneSandbox(in.Sandbox)
	out.EquipmentIDs = slices.Clone(in.EquipmentIDs)
	out.Waypoints = cloneWaypoints(in.Waypoints)
	out.Journal = slices.Clone(in.Journal)

	if len(in.RuntimeHandle) > 0 {
		out.RuntimeHandle = make(map[string]string, len(in.RuntimeHandle))
		maps.Copy(out.RuntimeHandle, in.RuntimeHandle)
	}

	if in.FinishedAt != nil {
		c := *in.FinishedAt
		out.FinishedAt = &c
	}

	return out
}

func cloneWaypoints(in []api.ScoutWaypoint) []api.ScoutWaypoint {
	out := make([]api.ScoutWaypoint, len(in))
	for i, wp := range in {
		out[i] = wp
		if wp.UpdatedAt != nil {
			c := *wp.UpdatedAt
			out[i].UpdatedAt = &c
		}
	}

	return out
}

func cloneBudget(in *api.ScoutBudget) *api.ScoutBudget {
	if in == nil {
		return nil
	}

	c := *in

	return &c
}

func cloneSandbox(in *api.ScoutSandboxConfig) *api.ScoutSandboxConfig {
	if in == nil {
		return nil
	}

	c := *in

	return &c
}
