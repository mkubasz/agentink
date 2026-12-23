package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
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
	ErrBadCampaignRef       = errors.New("scout: campaign_ref must look like <campaign>/<theatre> in lowercase kebab-case")
	ErrBadRuntimeMode       = errors.New("scout: unsupported runtime_mode (use rex or api)")
	ErrAPIRuntimePending    = errors.New("scout: native API runtime (INK-7) is not enabled yet — use Rex CLI mode or copy the command preview")
	ErrBadExportPath        = errors.New("scout: invalid export filename")
)

// IsValidWaypointStatus reports whether s is a supported waypoint status.
func IsValidWaypointStatus(s string) bool {
	return s == WaypointPending || s == WaypointActive || s == WaypointDone || s == WaypointBlocked
}

// campaignRefPattern is <campaign>/<theatre>, both lowercase kebab-case (ADR 0030).
var campaignRefPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*/[a-z0-9]+(-[a-z0-9]+)*$`)

// ExpeditionCreatedData is the payload of ScoutExpeditionCreated.
type ExpeditionCreatedData struct {
	ID           string                  `json:"id"`
	Topic        string                  `json:"topic"`
	Objective    string                  `json:"objective,omitempty"`
	CampaignRef  string                  `json:"campaign_ref,omitempty"`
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

// resolveRuntimeMode defaults an empty mode to rex and rejects an unknown one.
func resolveRuntimeMode(raw string) (string, error) {
	mode := strings.TrimSpace(raw)
	if mode == "" {
		return RuntimeModeRex, nil
	}

	if mode != RuntimeModeRex && mode != RuntimeModeAPI {
		return "", fmt.Errorf("%w: %q", ErrBadRuntimeMode, mode)
	}

	return mode, nil
}

// DecideCreate validates inputs and produces the ExpeditionCreatedData event payload.
func DecideCreate(id string, req api.CreateScoutExpeditionRequest, resolvedEquip []api.ScoutEquipmentItem) (ExpeditionCreatedData, error) {
	topic := strings.TrimSpace(req.Topic)
	if topic == "" {
		return ExpeditionCreatedData{}, ErrEmptyTopic
	}

	runtimeMode, err := resolveRuntimeMode(req.RuntimeMode)
	if err != nil {
		return ExpeditionCreatedData{}, err
	}

	campaignRef := strings.TrimSpace(req.CampaignRef)
	if campaignRef != "" && !campaignRefPattern.MatchString(campaignRef) {
		return ExpeditionCreatedData{}, fmt.Errorf("%w: %q", ErrBadCampaignRef, campaignRef)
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
		CampaignRef:  campaignRef,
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
