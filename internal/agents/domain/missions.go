package domain

import (
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// Mission and batched-round event types in the agents context (ADR 0013).
const (
	EventBatchConfirmed   = "AnswerBatchConfirmed"
	EventMissionQueued    = "MissionQueued"
	EventMissionLaunching = "MissionLaunching"
	EventMissionRunning   = "MissionRunning"
	EventMissionFinished  = "MissionFinished"
	EventMissionFailed    = "MissionFailed"
	EventMissionStopped   = "MissionStopped"
)

// Mission lifecycle states.
const (
	MissionStatusQueued    = "queued"
	MissionStatusLaunching = "launching"
	MissionStatusRunning   = "running"
	MissionStatusFinished  = "finished"
	MissionStatusFailed    = "failed"
	MissionStatusStopped   = "stopped"
)

// GlobalMissionProject is the valid eventlog project slug used for standalone
// missions launched without a registered repository.
const GlobalMissionProject = "missions-global"

// StreamProject returns a non-empty eventlog slug for a mission's project.
func StreamProject(project string) string {
	if s := strings.TrimSpace(project); s != "" {
		return s
	}

	return GlobalMissionProject
}

// Default & maximum list limits for missions.
const (
	DefaultMissionsLimit = 50
	MaxMissionsLimit     = 200
)

// IsTerminalMissionStatus reports whether status is a sticky terminal mission state.
func IsTerminalMissionStatus(status string) bool {
	return status == MissionStatusFinished || status == MissionStatusFailed || status == MissionStatusStopped
}

// IsActiveMissionStatus reports whether status counts against active concurrency.
func IsActiveMissionStatus(status string) bool {
	return status == MissionStatusQueued || status == MissionStatusLaunching || status == MissionStatusRunning
}

// MissionQueuedData is the payload of MissionQueued.
type MissionQueuedData struct {
	MissionID      string                 `json:"mission_id"`
	Project        string                 `json:"project"`
	Cwd            string                 `json:"cwd,omitempty"`
	SpecID         string                 `json:"spec_id,omitempty"`
	Workflow       string                 `json:"workflow,omitempty"`
	Stage          string                 `json:"stage,omitempty"`
	Profile        string                 `json:"profile"`
	Model          string                 `json:"model,omitempty"`
	Effort         string                 `json:"effort,omitempty"`
	Prompt         string                 `json:"prompt,omitempty"`
	RuntimeKind    string                 `json:"runtime_kind"`
	IdempotencyKey string                 `json:"idempotency_key,omitempty"`
	SkillItems     []api.SkillPreviewItem `json:"skill_items,omitempty"`
}

// MissionLaunchingData is the payload of MissionLaunching.
type MissionLaunchingData struct {
	MissionID   string `json:"mission_id"`
	RuntimeKind string `json:"runtime_kind"`
}

// MissionRunningData is the payload of MissionRunning.
type MissionRunningData struct {
	MissionID   string            `json:"mission_id"`
	RuntimeKind string            `json:"runtime_kind"`
	Handle      map[string]string `json:"handle,omitempty"`
}

// MissionFinishedData is the payload of MissionFinished.
type MissionFinishedData struct {
	MissionID string    `json:"mission_id"`
	ExitCode  int       `json:"exit_code"`
	Trace     *RunTrace `json:"trace,omitempty"`
}

// MissionFailedData is the payload of MissionFailed.
type MissionFailedData struct {
	MissionID string    `json:"mission_id"`
	ExitCode  *int      `json:"exit_code,omitempty"`
	Reason    string    `json:"reason"`
	Trace     *RunTrace `json:"trace,omitempty"`
}

// MissionStoppedData is the payload of MissionStopped.
type MissionStoppedData struct {
	MissionID string `json:"mission_id"`
	Reason    string `json:"reason,omitempty"`
}

// MissionFilter narrows listed missions.
type MissionFilter struct {
	Project string
	Status  string
	Limit   int
}

// Missions is the replay-rebuilt projection of every agent mission.
// Terminal states (finished, failed, stopped) are sticky and never overwritten
// by late poll events.
type Missions struct {
	mu    sync.RWMutex
	byID  map[string]api.MissionView
	byKey map[string]string // project\x00idempotency_key -> mission_id
}

// NewMissions returns an empty Missions projection.
func NewMissions() *Missions {
	return &Missions{
		byID:  map[string]api.MissionView{},
		byKey: map[string]string{},
	}
}

// Apply folds one mission lifecycle event; unrelated event types are ignored.
func (m *Missions) Apply(e eventlog.Envelope) error {
	switch e.Type {
	case EventMissionQueued:
		return m.applyQueued(e)
	case EventMissionLaunching:
		return m.applyLaunching(e)
	case EventMissionRunning:
		return m.applyRunning(e)
	case EventMissionFinished:
		return m.applyFinished(e)
	case EventMissionFailed:
		return m.applyFailed(e)
	case EventMissionStopped:
		return m.applyStopped(e)
	case EventMissionStateChanged:
		return m.applyStateChanged(e)
	default:
		return nil
	}
}

func (m *Missions) applyQueued(e eventlog.Envelope) error {
	var d MissionQueuedData
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("agents: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	id := d.MissionID
	if id == "" {
		id = missionID(e.Subject)
	}

	proj := d.Project
	if proj == "" && e.Project != GlobalMissionProject {
		proj = e.Project
	}

	view := api.MissionView{
		MissionID:      id,
		Project:        proj,
		Cwd:            d.Cwd,
		SpecID:         d.SpecID,
		Workflow:       d.Workflow,
		Stage:          d.Stage,
		Profile:        d.Profile,
		Model:          d.Model,
		Effort:         d.Effort,
		Prompt:         d.Prompt,
		RuntimeKind:    d.RuntimeKind,
		Status:         MissionStatusQueued,
		IdempotencyKey: d.IdempotencyKey,
		SkillItems:     append([]api.SkillPreviewItem(nil), d.SkillItems...),
		CreatedAt:      e.At,
		UpdatedAt:      e.At,
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.byID[id] = view
	if d.IdempotencyKey != "" {
		m.byKey[idempKey(StreamProject(proj), d.IdempotencyKey)] = id
	}

	return nil
}

func (m *Missions) applyLaunching(e eventlog.Envelope) error {
	id := missionID(e.Subject)

	m.mu.Lock()
	defer m.mu.Unlock()

	view, ok := m.byID[id]
	if !ok || IsTerminalMissionStatus(view.Status) {
		return nil
	}

	view.Status = MissionStatusLaunching
	view.UpdatedAt = e.At
	m.byID[id] = view

	return nil
}

func (m *Missions) applyRunning(e eventlog.Envelope) error {
	var d MissionRunningData
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("agents: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	id := d.MissionID
	if id == "" {
		id = missionID(e.Subject)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	view, ok := m.byID[id]
	if !ok || IsTerminalMissionStatus(view.Status) {
		return nil
	}

	view.Status = MissionStatusRunning
	if d.RuntimeKind != "" {
		view.RuntimeKind = d.RuntimeKind
	}

	if len(d.Handle) > 0 {
		view.Handle = cloneStringMap(d.Handle)
	}

	view.UpdatedAt = e.At
	m.byID[id] = view

	return nil
}

func (m *Missions) applyFinished(e eventlog.Envelope) error {
	var d MissionFinishedData
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("agents: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	id := d.MissionID
	if id == "" {
		id = missionID(e.Subject)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	view, ok := m.byID[id]
	if !ok || IsTerminalMissionStatus(view.Status) {
		return nil
	}

	code := d.ExitCode
	fin := e.At
	view.Status = MissionStatusFinished
	view.ExitCode = &code
	view.UpdatedAt = e.At
	view.FinishedAt = &fin
	m.byID[id] = view

	return nil
}

func (m *Missions) applyFailed(e eventlog.Envelope) error {
	var d MissionFailedData
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("agents: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	id := d.MissionID
	if id == "" {
		id = missionID(e.Subject)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	view, ok := m.byID[id]
	if !ok || IsTerminalMissionStatus(view.Status) {
		return nil
	}

	fin := e.At
	view.Status = MissionStatusFailed
	view.Reason = d.Reason

	if d.ExitCode != nil {
		code := *d.ExitCode
		view.ExitCode = &code
	}

	view.UpdatedAt = e.At
	view.FinishedAt = &fin
	m.byID[id] = view

	return nil
}

func (m *Missions) applyStopped(e eventlog.Envelope) error {
	var d MissionStoppedData
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("agents: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	id := d.MissionID
	if id == "" {
		id = missionID(e.Subject)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	view, ok := m.byID[id]
	if !ok || IsTerminalMissionStatus(view.Status) {
		return nil
	}

	fin := e.At
	view.Status = MissionStatusStopped
	view.Reason = d.Reason
	view.UpdatedAt = e.At
	view.FinishedAt = &fin
	m.byID[id] = view

	return nil
}

// applyStateChanged folds the activity state; it is apart from the sticky
// lifecycle status, so a terminal mission still takes its last state.
func (m *Missions) applyStateChanged(e eventlog.Envelope) error {
	var d MissionStateChangedData
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("agents: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	id := d.MissionID
	if id == "" {
		id = missionID(e.Subject)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	view, ok := m.byID[id]
	if !ok {
		return nil
	}

	since := d.Since
	view.ActivityState = d.State
	view.ActivityTool = d.Tool
	view.ActivityDetail = d.Detail
	view.ActivitySince = &since
	m.byID[id] = view

	return nil
}

// ActivityStateOf returns a mission's current activity state.
func ActivityStateOf(v api.MissionView) ActivityState {
	st := ActivityState{State: v.ActivityState, Tool: v.ActivityTool, Detail: v.ActivityDetail}
	if v.ActivitySince != nil {
		st.Since = *v.ActivitySince
	}

	return st
}

// Get returns one mission by id.
func (m *Missions) Get(id string) (api.MissionView, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	view, ok := m.byID[id]
	if !ok {
		return api.MissionView{}, false
	}

	return cloneMissionView(view), true
}

// FindByIdempotencyKey returns an existing non-failed mission for (project, key).
func (m *Missions) FindByIdempotencyKey(project, key string) (api.MissionView, bool) {
	if key == "" {
		return api.MissionView{}, false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	id, ok := m.byKey[idempKey(StreamProject(project), key)]
	if !ok {
		return api.MissionView{}, false
	}

	view, ok := m.byID[id]
	if !ok || view.Status == MissionStatusFailed {
		return api.MissionView{}, false
	}

	return cloneMissionView(view), true
}

// Active returns every mission currently in queued, launching, or running state.
func (m *Missions) Active() []api.MissionView {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]api.MissionView, 0)

	for _, v := range m.byID {
		if IsActiveMissionStatus(v.Status) {
			out = append(out, cloneMissionView(v))
		}
	}

	sortMissionsDesc(out)

	return out
}

// ActiveCount returns the number of active missions.
func (m *Missions) ActiveCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	n := 0

	for _, v := range m.byID {
		if IsActiveMissionStatus(v.Status) {
			n++
		}
	}

	return n
}

// List returns missions matching f sorted newest first, bounded by Limit
// (default 50, max 200).
func (m *Missions) List(f MissionFilter) []api.MissionView {
	limit := f.Limit
	if limit <= 0 {
		limit = DefaultMissionsLimit
	}

	if limit > MaxMissionsLimit {
		limit = MaxMissionsLimit
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]api.MissionView, 0, len(m.byID))

	for _, v := range m.byID {
		if f.Project != "" {
			if f.Project == GlobalMissionProject {
				if v.Project != "" {
					continue
				}
			} else if v.Project != f.Project {
				continue
			}
		}

		if f.Status != "" && !matchMissionStatus(v.Status, f.Status) {
			continue
		}

		out = append(out, cloneMissionView(v))
	}

	sortMissionsDesc(out)

	if len(out) > limit {
		out = out[:limit]
	}

	return out
}

func matchMissionStatus(status, filter string) bool {
	if filter == "active" {
		return IsActiveMissionStatus(status)
	}

	return status == filter
}

func sortMissionsDesc(out []api.MissionView) {
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}

		return out[i].MissionID > out[j].MissionID
	})
}

func cloneMissionView(v api.MissionView) api.MissionView {
	v.Handle = cloneStringMap(v.Handle)
	v.SkillItems = append([]api.SkillPreviewItem(nil), v.SkillItems...)

	if v.ExitCode != nil {
		c := *v.ExitCode
		v.ExitCode = &c
	}

	if v.FinishedAt != nil {
		t := *v.FinishedAt
		v.FinishedAt = &t
	}

	if v.ActivitySince != nil {
		t := *v.ActivitySince
		v.ActivitySince = &t
	}

	v.InboxAt = InboxAt(v)

	return v
}

// IdlePromptDelay is how long a turn waits for the owner before the Inbox
// shows it, as Claude's own idle_prompt reminder does.
const IdlePromptDelay = 60 * time.Second

// AgyCommandPermissionDelay is the brief grace window before an agy
// BypassSandbox run_command surfaces in the Inbox, so already-allowlisted fast
// commands finish cleanly without flickering in Inbox.
const AgyCommandPermissionDelay = 2 * time.Second

// InboxAt is when a mission waiting on the owner enters the Inbox: at once
// for an explicit permission (or after a 2s grace for agy run_command), after
// IdlePromptDelay for a prompt; nil for any other state and for a mission that
// ended (AQ5 A).
func InboxAt(v api.MissionView) *time.Time {
	if v.ActivitySince == nil || IsTerminalMissionStatus(v.Status) {
		return nil
	}

	var at time.Time

	switch v.ActivityState {
	case ActivityAwaitingPermission:
		at = *v.ActivitySince
		if strings.EqualFold(v.Profile, AgentAgy) && strings.EqualFold(v.ActivityTool, "run_command") {
			at = at.Add(AgyCommandPermissionDelay)
		}
	case ActivityAwaitingPrompt:
		at = v.ActivitySince.Add(IdlePromptDelay)
	default:
		return nil
	}

	return &at
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}

	out := make(map[string]string, len(in))
	maps.Copy(out, in)

	return out
}

func missionID(subject string) string {
	return strings.TrimPrefix(subject, "mission/")
}

func idempKey(project, key string) string {
	return project + "\x00" + key
}

// ValidateIdempotencyKey enforces the Rex 128-byte cap and rejects control characters.
func ValidateIdempotencyKey(key string) error {
	if len(key) > 128 {
		return fmt.Errorf("%w: length %d", ErrBadIdempotencyKey, len(key))
	}

	for _, r := range key {
		if r < 0x20 || r == 0x7f {
			return ErrBadIdempotencyKey
		}
	}

	return nil
}

// HandleFromView extracts a LaunchHandle from a MissionView.
func HandleFromView(v api.MissionView) LaunchHandle {
	return LaunchHandle{
		RuntimeKind: v.RuntimeKind,
		Data:        cloneStringMap(v.Handle),
	}
}

// Now is used by mission tests when a deterministic clock is not injected.
var Now = time.Now
