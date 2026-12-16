package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// GlobalStreamSlug is the valid eventlog project slug used for expeditions that
// are not bound to a specific registered repository.
const GlobalStreamSlug = "scout-global"

// Scout event types stored in the append-only event log.
const (
	EventExpeditionCreated  = "ScoutExpeditionCreated"
	EventPlanUpdated        = "ScoutPlanUpdated"
	EventExpeditionLaunched = "ScoutExpeditionLaunched"
	EventWaypointUpdated    = "ScoutWaypointUpdated"
	EventJournalAppended    = "ScoutJournalAppended"
	EventReportSaved        = "ScoutReportSaved"
	EventExpeditionStopped  = "ScoutExpeditionStopped"
	EventReportExported     = "ScoutReportExported"
	EventSandboxProvisioned = "ScoutSandboxProvisioned"
)

// Expedition status values.
const (
	StatusPlanned = "planned"
	StatusRunning = "running"
	StatusPaused  = "paused"
	StatusDone    = "done"
	StatusStopped = "stopped"
	StatusFailed  = "failed"
)

// Waypoint status values.
const (
	WaypointPending = "pending"
	WaypointActive  = "active"
	WaypointDone    = "done"
	WaypointBlocked = "blocked"
)

// Runtime mode values.
const (
	RuntimeModeRex = "rex"
	RuntimeModeAPI = "api"
)

// Scout domain sentinel errors.
var (
	ErrEmptyTopic           = errors.New("scout: research topic must not be empty")
	ErrExpeditionNotFound   = errors.New("scout: expedition not found")
	ErrExpeditionNotRunning = errors.New("scout: expedition is not running")
	ErrWaypointNotFound     = errors.New("scout: waypoint not found")
	ErrBadWaypointStatus    = errors.New("scout: invalid waypoint status (use pending, active, done, blocked)")
	ErrEmptyWaypoints       = errors.New("scout: expedition plan must have at least one waypoint")
	ErrEmptyMessage         = errors.New("scout: journal note must not be empty")
	ErrEmptyReport          = errors.New("scout: report markdown must not be empty")
	ErrNoReportToExport     = errors.New("scout: expedition has no saved report yet")
	ErrBadRuntimeMode       = errors.New("scout: unsupported runtime_mode (use rex or api)")
	ErrAPIRuntimePending    = errors.New("scout: native API runtime (INK-7) is not enabled yet — use Rex CLI mode or copy the command preview")
	ErrBadExportPath        = errors.New("scout: invalid export filename")
)

// IsValidWaypointStatus reports whether s is a supported waypoint status.
func IsValidWaypointStatus(s string) bool {
	return s == WaypointPending || s == WaypointActive || s == WaypointDone || s == WaypointBlocked
}

// ExpeditionCreatedData is the payload of ScoutExpeditionCreated.
type ExpeditionCreatedData struct {
	ID           string                  `json:"id"`
	Topic        string                  `json:"topic"`
	Objective    string                  `json:"objective,omitempty"`
	Project      string                  `json:"project,omitempty"`
	RuntimeMode  string                  `json:"runtime_mode"`
	Profile      string                  `json:"profile,omitempty"`
	Model        string                  `json:"model,omitempty"`
	Effort       string                  `json:"effort,omitempty"`
	AutoStart    bool                    `json:"auto_start,omitempty"`
	Budget       *api.ScoutBudget        `json:"budget,omitempty"`
	Sandbox      *api.ScoutSandboxConfig `json:"sandbox,omitempty"`
	EquipmentIDs []string                `json:"equipment_ids,omitempty"`
	ScholarNote  string                  `json:"scholar_note,omitempty"`
	Waypoints    []api.ScoutWaypoint     `json:"waypoints"`
}

// PlanUpdatedData is the payload of ScoutPlanUpdated.
type PlanUpdatedData struct {
	ID           string              `json:"id"`
	Objective    string              `json:"objective,omitempty"`
	ScholarNote  string              `json:"scholar_note,omitempty"`
	EquipmentIDs []string            `json:"equipment_ids,omitempty"`
	Waypoints    []api.ScoutWaypoint `json:"waypoints"`
}

// ExpeditionLaunchedData is the payload of ScoutExpeditionLaunched.
type ExpeditionLaunchedData struct {
	ID            string            `json:"id"`
	RuntimeMode   string            `json:"runtime_mode"`
	MissionID     string            `json:"mission_id,omitempty"`
	RuntimeHandle map[string]string `json:"runtime_handle,omitempty"`
	Note          string            `json:"note,omitempty"`
}

// WaypointUpdatedData is the payload of ScoutWaypointUpdated.
type WaypointUpdatedData struct {
	ID           string `json:"id"`
	WaypointID   string `json:"waypoint_id"`
	Status       string `json:"status"`
	Note         string `json:"note,omitempty"`
	SourcesCount *int   `json:"sources_count,omitempty"`
	Actor        string `json:"actor,omitempty"`
}

// JournalAppendedData is the payload of ScoutJournalAppended.
type JournalAppendedData struct {
	ID         string `json:"id"`
	Actor      string `json:"actor"`
	Message    string `json:"message"`
	WaypointID string `json:"waypoint_id,omitempty"`
}

// ReportSavedData is the payload of ScoutReportSaved.
type ReportSavedData struct {
	ID       string `json:"id"`
	Complete bool   `json:"complete,omitempty"`
	Summary  string `json:"summary,omitempty"`
}

// ExpeditionStoppedData is the payload of ScoutExpeditionStopped.
type ExpeditionStoppedData struct {
	ID     string `json:"id"`
	Reason string `json:"reason,omitempty"`
}

// ReportExportedData is the payload of ScoutReportExported.
type ReportExportedData struct {
	ID      string `json:"id"`
	Project string `json:"project"`
	Path    string `json:"path"`
}

// SandboxProvisionedData is the payload of ScoutSandboxProvisioned.
type SandboxProvisionedData struct {
	ID      string                 `json:"id"`
	Sandbox api.ScoutSandboxConfig `json:"sandbox"`
	Note    string                 `json:"note,omitempty"`
}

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

// DecideCreate validates inputs and produces the ExpeditionCreatedData event payload.
func DecideCreate(id string, req api.CreateScoutExpeditionRequest, resolvedEquip []api.ScoutEquipmentItem) (ExpeditionCreatedData, error) {
	topic := strings.TrimSpace(req.Topic)
	if topic == "" {
		return ExpeditionCreatedData{}, ErrEmptyTopic
	}

	runtimeMode := strings.TrimSpace(req.RuntimeMode)
	if runtimeMode == "" {
		runtimeMode = RuntimeModeRex
	}

	if runtimeMode != RuntimeModeRex && runtimeMode != RuntimeModeAPI {
		return ExpeditionCreatedData{}, fmt.Errorf("%w: %q", ErrBadRuntimeMode, runtimeMode)
	}

	scholarNote, generatedWaypoints := BuildScholarPlan(topic, req.Objective, resolvedEquip)
	if strings.TrimSpace(req.ScholarNote) != "" {
		scholarNote = strings.TrimSpace(req.ScholarNote)
	}

	waypoints := generatedWaypoints
	if len(req.Waypoints) > 0 {
		waypoints = NormalizeWaypoints(req.Waypoints)
		if len(waypoints) == 0 {
			return ExpeditionCreatedData{}, ErrEmptyWaypoints
		}
	}

	equipIDs := make([]string, 0, len(resolvedEquip))
	for _, eq := range resolvedEquip {
		equipIDs = append(equipIDs, eq.ID)
	}

	budget := cloneBudget(req.Budget)
	if budget == nil {
		budget = &api.ScoutBudget{MaxTurns: 40, TimeoutMinutes: 45}
	}

	var sandbox *api.ScoutSandboxConfig
	if req.Sandbox != nil && req.Sandbox.Enabled {
		sandbox = DefaultSandboxConfig(id, topic, req.Sandbox)
	}

	return ExpeditionCreatedData{
		ID:           id,
		Topic:        topic,
		Objective:    strings.TrimSpace(req.Objective),
		Project:      strings.TrimSpace(req.Project),
		RuntimeMode:  runtimeMode,
		Profile:      strings.TrimSpace(req.Profile),
		Model:        strings.TrimSpace(req.Model),
		Effort:       strings.TrimSpace(req.Effort),
		AutoStart:    req.AutoStart,
		Budget:       budget,
		Sandbox:      sandbox,
		EquipmentIDs: equipIDs,
		ScholarNote:  scholarNote,
		Waypoints:    waypoints,
	}, nil
}

// DecideUpdatePlan validates an updated expedition plan.
func DecideUpdatePlan(exp api.ScoutExpedition, req api.UpdateScoutPlanRequest) (PlanUpdatedData, error) {
	wps := NormalizeWaypoints(req.Waypoints)
	if len(wps) == 0 {
		return PlanUpdatedData{}, ErrEmptyWaypoints
	}

	return PlanUpdatedData{
		ID:           exp.ID,
		Objective:    strings.TrimSpace(req.Objective),
		ScholarNote:  strings.TrimSpace(req.ScholarNote),
		EquipmentIDs: slices.Clone(req.EquipmentIDs),
		Waypoints:    wps,
	}, nil
}

// DecideUpdateWaypoint validates a waypoint status update.
func DecideUpdateWaypoint(exp api.ScoutExpedition, wpID string, req api.UpdateScoutWaypointRequest) (WaypointUpdatedData, error) {
	status := strings.TrimSpace(req.Status)
	if !IsValidWaypointStatus(status) {
		return WaypointUpdatedData{}, fmt.Errorf("%w: %q", ErrBadWaypointStatus, status)
	}

	exists := false

	for _, wp := range exp.Waypoints {
		if wp.ID == wpID {
			exists = true

			break
		}
	}

	if !exists {
		return WaypointUpdatedData{}, fmt.Errorf("%w: %q", ErrWaypointNotFound, wpID)
	}

	return WaypointUpdatedData{
		ID:           exp.ID,
		WaypointID:   wpID,
		Status:       status,
		Note:         strings.TrimSpace(req.Note),
		SourcesCount: req.SourcesCount,
		Actor:        strings.TrimSpace(req.Actor),
	}, nil
}

// ReportStore reads and writes expedition Markdown reports under <data>/scouts/<id>/report.md.
type ReportStore struct {
	root string
}

// NewReportStore creates a ReportStore rooted at <dataDir>/scouts.
func NewReportStore(dataDir string) *ReportStore {
	return &ReportStore{root: filepath.Join(dataDir, "scouts")}
}

// Save writes markdown to <root>/<id>/report.md with mode 0600.
func (s *ReportStore) Save(id, markdown string) (string, error) {
	p, err := s.pathFor(id)
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(filepath.Dir(p), dirPerm); err != nil {
		return "", fmt.Errorf("scout: mkdir report dir: %w", err)
	}

	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(markdown), vaultPerm); err != nil {
		return "", fmt.Errorf("scout: write report: %w", err)
	}

	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)

		return "", fmt.Errorf("scout: rename report: %w", err)
	}

	return p, nil
}

// Load reads <root>/<id>/report.md if present.
func (s *ReportStore) Load(id string) (string, bool, error) {
	p, err := s.pathFor(id)
	if err != nil {
		return "", false, err
	}

	raw, err := os.ReadFile(p) //nolint:gosec // validated inside s.root via pathFor
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}

		return "", false, fmt.Errorf("scout: read report: %w", err)
	}

	return string(raw), true, nil
}

func (s *ReportStore) pathFor(id string) (string, error) {
	if id == "" || strings.ContainsAny(id, `/\.`) {
		return "", fmt.Errorf("%w: bad expedition id", ErrExpeditionNotFound)
	}

	return filepath.Join(s.root, id, "report.md"), nil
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
