package mission

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/agents/domain/telemetry"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// Mission and batched-round event types in the agents context (ADR 0013).
const (
	EventBatchConfirmed      = "AnswerBatchConfirmed"
	EventQuestionWithdrawn   = "QuestionWithdrawn"
	EventMissionQueued       = "MissionQueued"
	EventMissionLaunching    = "MissionLaunching"
	EventMissionRunning      = "MissionRunning"
	EventMissionFinished     = "MissionFinished"
	EventMissionFailed       = "MissionFailed"
	EventMissionStopped      = "MissionStopped"
	EventMissionReopened     = "MissionReopened"
	EventMissionRequeued     = "MissionRequeued"
	EventMissionPrepStarted  = "MissionPrepStarted"
	EventMissionPrepFinished = "MissionPrepFinished"
	EventMissionPrepFailed   = "MissionPrepFailed"
	// EventMissionEndConfirmed frees the folder of a mission whose agent might still
	// have run when the mission ended.
	EventMissionEndConfirmed = "MissionEndConfirmed"
	// EventMissionWorktreeRemoved says that the mission's own directory is gone.
	EventMissionWorktreeRemoved = "MissionWorktreeRemoved"
)

// Two-stage read-only pre-clarification states (ADR 0077).
const (
	PrepStatePreClarifying = "pre_clarifying"
	PrepStateReady         = "ready"
	PrepStateFailed        = "failed"
)

// Who confirmed the end of a mission's agent.
const (
	EndConfirmedByRex   = "rex"
	EndConfirmedByOwner = "owner"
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
	MaxMissionsLimit     = 500
)

// IsTerminalMissionStatus reports whether status is a sticky terminal mission state.
func IsTerminalMissionStatus(status string) bool {
	return status == MissionStatusFinished || status == MissionStatusFailed || status == MissionStatusStopped
}

// IsActiveMissionStatus reports whether status counts against active concurrency.
func IsActiveMissionStatus(status string) bool {
	return status == MissionStatusQueued || status == MissionStatusLaunching || status == MissionStatusRunning
}

// QueuedData is the payload of MissionQueued.
type QueuedData struct {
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
	AgentSessionID string                 `json:"agent_session_id,omitempty"`
	SkillItems     []api.SkillPreviewItem `json:"skill_items,omitempty"`
	Host           string                 `json:"host,omitempty"`   // the machine it runs on; empty for this one
	Origin         string                 `json:"origin,omitempty"` // panel or terminal, for a mission on a machine
	// Listed: the hub wrote it down from a machine's list and never launched it
	// (it was restored from a copy, or the machine made it up).
	Listed bool `json:"listed,omitempty"`
	// ShareFolder: it does not wait for another mission of its folder.
	ShareFolder bool `json:"share_folder,omitempty"`
	// Worktree is set when it has a directory of its own; Cwd then lies in it.
	Worktree        *Worktree `json:"worktree,omitempty"`
	Tags            []string  `json:"tags,omitempty"`
	SkipPermissions bool      `json:"skip_permissions,omitempty"`
	// Restorable: everything that its launch needs is here, so a hub that was
	// restarted can go on with it.
	Restorable bool       `json:"restorable,omitempty"`
	DependsOn  []string   `json:"depends_on,omitempty"`
	NotBefore  *time.Time `json:"not_before,omitempty"`
	PreClarify bool       `json:"pre_clarify,omitempty"`
	AutoExit   bool       `json:"auto_exit,omitempty"`
}

// RequeuedData is the payload of MissionRequeued: what the owner said about
// a mission that waits. It keeps its place in the queue.
type RequeuedData struct {
	MissionID      string     `json:"mission_id"`
	ShareFolder    bool       `json:"share_folder,omitempty"`
	Worktree       *Worktree  `json:"worktree,omitempty"`
	Cwd            string     `json:"cwd,omitempty"` // in the worktree
	NotBefore      *time.Time `json:"not_before,omitempty"`
	ClearNotBefore bool       `json:"clear_not_before,omitempty"`
	RetryPrep      bool       `json:"retry_prep,omitempty"`
}

// PrepStartedData is the payload of MissionPrepStarted.
type PrepStartedData struct {
	MissionID string `json:"mission_id"`
	RoundID   string `json:"round_id"`
}

// PrepFinishedData is the payload of MissionPrepFinished.
type PrepFinishedData struct {
	MissionID   string   `json:"mission_id"`
	RoundID     string   `json:"round_id"`
	Summary     string   `json:"summary,omitempty"`
	QuestionIDs []string `json:"question_ids,omitempty"`
}

// PrepFailedData is the payload of MissionPrepFailed.
type PrepFailedData struct {
	MissionID string `json:"mission_id"`
	RoundID   string `json:"round_id,omitempty"`
	Reason    string `json:"reason"`
}

// LaunchingData is the payload of MissionLaunching.
type LaunchingData struct {
	MissionID   string `json:"mission_id"`
	RuntimeKind string `json:"runtime_kind"`
	HostNote    string `json:"host_note,omitempty"` // what the machine is doing, or what it waits for
	Reason      string `json:"reason,omitempty"`    // why a machine refused to stop it
	// Where the mission's folder stood when its turn came; empty outside a repository.
	StartCommit string `json:"start_commit,omitempty"`
	StartDirty  int    `json:"start_dirty,omitempty"`
}

// EndState is where a mission's folder stood when the mission ended; empty
// outside a repository.
type EndState struct {
	EndCommit string `json:"end_commit,omitempty"`
	EndDirty  int    `json:"end_dirty,omitempty"`
}

// RunningData is the payload of MissionRunning.
type RunningData struct {
	MissionID      string            `json:"mission_id"`
	RuntimeKind    string            `json:"runtime_kind"`
	Handle         map[string]string `json:"handle,omitempty"`
	AgentSessionID string            `json:"agent_session_id,omitempty"`
	HostNote       string            `json:"host_note,omitempty"`
	Reason         string            `json:"reason,omitempty"`       // why a machine refused to stop it
	RemoteDir      string            `json:"remote_dir,omitempty"`   // on the machine; never a path here
	StartCommit    string            `json:"start_commit,omitempty"` // what the machine's branch starts from
	StartDirty     int               `json:"start_dirty,omitempty"`
	Skipped        []string          `json:"skipped,omitempty"` // skills and documents the machine does not have
}

// ReopenedByOwner is the Reason of a MissionReopened whose agent the hub started.
const ReopenedByOwner = "reopened by owner"

// ReopenedData is the payload of MissionReopened: transitions a terminal
// mission back to running when the owner reopens or resumes the agent session.
type ReopenedData struct {
	MissionID      string            `json:"mission_id"`
	RuntimeKind    string            `json:"runtime_kind,omitempty"`
	Handle         map[string]string `json:"handle,omitempty"`
	ClearHandle    bool              `json:"clear_handle,omitempty"`
	AgentSessionID string            `json:"agent_session_id,omitempty"`
	Model          string            `json:"model,omitempty"`
	Reason         string            `json:"reason,omitempty"`
	// StartCommit and StartDirty are the mission's start: this one, when it never left
	// the queue before.
	StartCommit string `json:"start_commit,omitempty"`
	StartDirty  int    `json:"start_dirty,omitempty"`
}

// FinishedData is the payload of MissionFinished.
type FinishedData struct {
	MissionID string            `json:"mission_id"`
	ExitCode  int               `json:"exit_code"`
	Trace     *runtime.RunTrace `json:"trace,omitempty"`
	EndState
}

// FailedData is the payload of MissionFailed.
type FailedData struct {
	MissionID string            `json:"mission_id"`
	ExitCode  *int              `json:"exit_code,omitempty"`
	Reason    string            `json:"reason"`
	Trace     *runtime.RunTrace `json:"trace,omitempty"`
	// EndUnconfirmed: the agent may still run in the mission's folder.
	EndUnconfirmed bool `json:"end_unconfirmed,omitempty"`
	EndState
}

// StoppedData is the payload of MissionStopped.
type StoppedData struct {
	MissionID string `json:"mission_id"`
	Reason    string `json:"reason,omitempty"`
	// EndUnconfirmed: the agent may still run in the mission's folder.
	EndUnconfirmed bool `json:"end_unconfirmed,omitempty"`
	EndState
}

// EndConfirmedData is the payload of MissionEndConfirmed.
type EndConfirmedData struct {
	MissionID string `json:"mission_id"`
	By        string `json:"by"` // EndConfirmedByRex or EndConfirmedByOwner
}

// Filter narrows listed missions.
type Filter struct {
	Project string
	Status  string
	Limit   int
}

// Missions is the replay-rebuilt projection of every agent mission.
// Terminal states (finished, failed, stopped) are sticky and never overwritten
// by late poll events.
type Missions struct {
	mu          sync.RWMutex
	stateLockMu sync.Mutex
	stateLocks  map[string]*sync.Mutex
	byID        map[string]api.MissionView
	byKey       map[string]string // project\x00idempotency_key -> mission_id
	bySession   map[string]string // profile\x00agent_session_id -> mission_id
	activeIDs   map[string]struct{}
	inFlightIDs map[string]struct{}
	runningIDs  map[string]struct{}
	onHostIDs   map[string]struct{} // active on another machine: never counted or inspected here
	telemetry   map[string]*telemetry.MissionTelemetryState
	profiles    *profiles.Catalog     // names each view's WaitKeys
	launches    map[string]string     // project\x00branch -> the machine of the hub's last launch on it
	listedIDs   map[string]struct{}   // written down from a machine's list, never launched here
	hubLaunched map[string]struct{}   // the hub started its agent, at least once
	unsureIDs   map[string]struct{}   // ended, and their agents may still run
	waiting     map[string]QueuedData // queued here, with all that their launch needs
	claims      claims
}

// UseProfiles sets the catalog whose keys a waiting mission's view offers.
func (m *Missions) UseProfiles(c *profiles.Catalog) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.profiles = c
}

// NewMissions returns an empty Missions projection.
func NewMissions() *Missions {
	return &Missions{
		byID:        map[string]api.MissionView{},
		byKey:       map[string]string{},
		bySession:   map[string]string{},
		activeIDs:   map[string]struct{}{},
		inFlightIDs: map[string]struct{}{},
		runningIDs:  map[string]struct{}{},
		onHostIDs:   map[string]struct{}{},
		telemetry:   map[string]*telemetry.MissionTelemetryState{},
		launches:    map[string]string{},
		listedIDs:   map[string]struct{}{},
		hubLaunched: map[string]struct{}{},
		unsureIDs:   map[string]struct{}{},
		waiting:     map[string]QueuedData{},
		stateLocks:  map[string]*sync.Mutex{},
	}
}

// LockState serializes read-decide-publish activity state transitions for one
// mission across concurrent callers (e.g. dispatchmission.SendInput and
// recordactivity.publishState). Callers must not hold m.mu when calling
// LockState.
func (m *Missions) LockState(missionID string) func() {
	m.stateLockMu.Lock()
	if m.stateLocks == nil {
		m.stateLocks = map[string]*sync.Mutex{}
	}

	l, ok := m.stateLocks[missionID]
	if !ok {
		l = &sync.Mutex{}
		m.stateLocks[missionID] = l
	}
	m.stateLockMu.Unlock()

	l.Lock()

	return l.Unlock
}

func (m *Missions) indexSessionLocked(profile, sessionID, missionID string) {
	if s := strings.TrimSpace(sessionID); s != "" && missionID != "" {
		m.bySession[agentSessionKey(profile, s)] = missionID
	}
}

func (m *Missions) syncStatusIndexLocked(id, status string) {
	onHost := m.byID[id].Host != ""
	if onHost && IsActiveMissionStatus(status) {
		m.onHostIDs[id] = struct{}{}
	} else {
		delete(m.onHostIDs, id)
	}

	if IsActiveMissionStatus(status) {
		m.activeIDs[id] = struct{}{}
	} else {
		delete(m.activeIDs, id)
	}

	if !onHost && (status == MissionStatusLaunching || status == MissionStatusRunning) {
		m.inFlightIDs[id] = struct{}{}
	} else {
		delete(m.inFlightIDs, id)
	}

	if !onHost && status == MissionStatusRunning {
		m.runningIDs[id] = struct{}{}
	} else {
		delete(m.runningIDs, id)
	}

	if m.byID[id].EndUnconfirmed {
		m.unsureIDs[id] = struct{}{}
	} else {
		delete(m.unsureIDs, id)
	}

	if status != MissionStatusQueued {
		delete(m.waiting, id)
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
	case EventMissionReopened:
		return m.applyReopened(e)
	case EventMissionRequeued:
		return m.applyRequeued(e)
	case EventMissionEndConfirmed:
		m.applyEndConfirmed(e)

		return nil
	case EventMissionWorktreeRemoved:
		return m.applyWorktreeRemoved(e)
	case activity.EventMissionStateChanged:
		return m.applyStateChanged(e)
	default:
		return m.applyPrepEvent(e)
	}
}

func (m *Missions) applyPrepEvent(e eventlog.Envelope) error {
	switch e.Type {
	case EventMissionPrepStarted:
		return m.applyPrepStarted(e)
	case EventMissionPrepFinished:
		return m.applyPrepFinished(e)
	case EventMissionPrepFailed:
		return m.applyPrepFailed(e)
	default:
		return nil
	}
}

func (m *Missions) applyQueued(e eventlog.Envelope) error {
	var d QueuedData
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

	var notBefore *time.Time

	if d.NotBefore != nil {
		t := d.NotBefore.UTC()
		notBefore = &t
		d.NotBefore = &t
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
		AgentSessionID: strings.TrimSpace(d.AgentSessionID),
		SkillItems:     append([]api.SkillPreviewItem(nil), d.SkillItems...),
		Host:           d.Host,
		Origin:         d.Origin,
		Worktree:       d.Worktree.view(),
		DependsOn:      slices.Clone(d.DependsOn),
		NotBefore:      notBefore,
		PreClarify:     d.PreClarify,
		AutoExit:       d.AutoExit,
		CreatedAt:      e.At,
		UpdatedAt:      e.At,
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.byID[id] = view
	m.syncStatusIndexLocked(id, view.Status)
	m.indexSessionLocked(view.Profile, view.AgentSessionID, id)

	if d.IdempotencyKey != "" {
		m.byKey[idempKey(StreamProject(proj), d.IdempotencyKey)] = id
	}

	if d.Restorable && d.Host == "" {
		d.MissionID, d.Project = id, proj
		m.waiting[id] = d
	}

	switch {
	case d.Listed:
		m.listedIDs[id] = struct{}{}
	case d.Host != "" && d.Origin != runtime.OriginTerminal:
		m.launches[proj+"\x00"+api.HostBranch(d.SpecID, id)] = d.Host
	}

	return nil
}

// LastLaunch is the machine of the hub's last launch on a branch of a project;
// empty when it made none.
func (m *Missions) LastLaunch(project, branch string) string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.launches[project+"\x00"+branch]
}

// LaunchedHere says whether the hub launched a mission, rather than writing it
// down from a machine's list.
func (m *Missions) LaunchedHere(id string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	_, known := m.byID[id]
	_, listed := m.listedIDs[id]

	return known && !listed
}

func (m *Missions) applyLaunching(e eventlog.Envelope) error {
	var d LaunchingData
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("agents: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	id := missionID(e.Subject)

	m.mu.Lock()
	defer m.mu.Unlock()

	view, ok := m.byID[id]
	if !ok || IsTerminalMissionStatus(view.Status) {
		return nil
	}

	view.Status = MissionStatusLaunching
	view.HostNote = d.HostNote
	view.StartedAt = cmp.Or(view.StartedAt, &e.At)

	if d.StartCommit != "" {
		view.StartCommit, view.StartDirty = d.StartCommit, d.StartDirty
	}

	if view.Host != "" {
		view.Reason = d.Reason // a refused Stop's, until the next news
	}

	view.UpdatedAt = e.At
	m.byID[id] = view
	m.hubLaunched[id] = struct{}{}
	m.syncStatusIndexLocked(id, view.Status)

	return nil
}

func (m *Missions) applyRequeued(e eventlog.Envelope) error {
	var d RequeuedData
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("agents: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	id := missionID(e.Subject)

	m.mu.Lock()
	defer m.mu.Unlock()

	if view, ok := m.byID[id]; ok && view.Status == MissionStatusQueued {
		view.UpdatedAt = e.At
		if d.Worktree != nil {
			view.Worktree, view.Cwd = d.Worktree.view(), d.Cwd
		}

		switch {
		case d.ClearNotBefore:
			view.NotBefore = nil
		case d.NotBefore != nil:
			t := d.NotBefore.UTC()
			view.NotBefore = &t
		}

		if d.RetryPrep && view.PrepState == PrepStateFailed {
			view.PrepState = ""
			view.PrepError = ""
		}

		m.byID[id] = view
	}

	if order, ok := m.waiting[id]; ok {
		m.waiting[id] = order.Requeued(d)
	}

	return nil
}

func (m *Missions) applyPrepStarted(e eventlog.Envelope) error {
	var d PrepStartedData
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("agents: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	id := cmp.Or(d.MissionID, missionID(e.Subject))

	m.mu.Lock()
	defer m.mu.Unlock()

	if view, ok := m.byID[id]; ok && view.Status == MissionStatusQueued {
		view.PrepState = PrepStatePreClarifying
		view.PrepRoundID = d.RoundID
		view.PrepQuestionIDs = nil
		view.PrepError = ""
		view.UpdatedAt = e.At
		m.byID[id] = view
	}

	return nil
}

func (m *Missions) applyPrepFinished(e eventlog.Envelope) error {
	var d PrepFinishedData
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("agents: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	id := cmp.Or(d.MissionID, missionID(e.Subject))

	m.mu.Lock()
	defer m.mu.Unlock()

	if view, ok := m.byID[id]; ok && view.Status == MissionStatusQueued {
		view.PrepState = PrepStateReady
		view.PrepRoundID = cmp.Or(d.RoundID, view.PrepRoundID)
		view.PrepQuestionIDs = slices.Clone(d.QuestionIDs)
		view.PrepError = ""
		view.UpdatedAt = e.At
		m.byID[id] = view
	}

	return nil
}

func (m *Missions) applyPrepFailed(e eventlog.Envelope) error {
	var d PrepFailedData
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("agents: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	id := cmp.Or(d.MissionID, missionID(e.Subject))

	m.mu.Lock()
	defer m.mu.Unlock()

	if view, ok := m.byID[id]; ok && view.Status == MissionStatusQueued {
		view.PrepState = PrepStateFailed
		view.PrepRoundID = cmp.Or(d.RoundID, view.PrepRoundID)
		view.PrepError = d.Reason
		view.UpdatedAt = e.At
		m.byID[id] = view
	}

	return nil
}

// Waiting returns what the queued missions of this machine were launched with, the
// oldest first. One that an older hub queued without saying all of it is left out.
func (m *Missions) Waiting() []QueuedData {
	m.mu.RLock()
	defer m.mu.RUnlock()

	// The log is read project by project, so its order is not the queue's.
	return slices.SortedFunc(maps.Values(m.waiting), func(a, b QueuedData) int {
		return cmp.Or(
			m.byID[a.MissionID].CreatedAt.Compare(m.byID[b.MissionID].CreatedAt),
			strings.Compare(a.MissionID, b.MissionID),
		)
	})
}

// IsWaiting reports whether Waiting has the mission.
func (m *Missions) IsWaiting(id string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	_, ok := m.waiting[id]

	return ok
}

func (m *Missions) applyEndConfirmed(e eventlog.Envelope) {
	id := missionID(e.Subject)

	m.mu.Lock()
	defer m.mu.Unlock()

	if view, ok := m.byID[id]; ok && view.EndUnconfirmed {
		view.EndUnconfirmed = false
		view.UpdatedAt = e.At
		m.byID[id] = view
		m.syncStatusIndexLocked(id, view.Status)
	}
}

// keepLatePaneLocked notes the pane of a mission that ended before Rex answered its
// launch: with it Rex can be asked whether the agent runs.
func (m *Missions) keepLatePaneLocked(view api.MissionView, handle map[string]string) {
	if view.EndUnconfirmed && len(view.Handle) == 0 {
		view.Handle = cloneStringMap(handle)
		m.byID[view.MissionID] = view
	}
}

func (m *Missions) applyRunning(e eventlog.Envelope) error {
	var d RunningData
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

	if IsTerminalMissionStatus(view.Status) {
		m.keepLatePaneLocked(view, d.Handle)

		return nil
	}

	// On a machine this event also carries a new note of a mission that runs.
	if view.Host == "" || view.Status != MissionStatusRunning {
		delete(m.telemetry, id)
	}

	view.Status = MissionStatusRunning
	view.HostNote = d.HostNote

	if view.Host != "" {
		view.Reason = d.Reason // a refused Stop's, until the next news
	}

	view.RemoteDir = cmp.Or(d.RemoteDir, view.RemoteDir)
	view.StartedAt = cmp.Or(view.StartedAt, &e.At)

	if view.StartCommit == "" {
		view.StartCommit, view.StartDirty = d.StartCommit, d.StartDirty
	}

	if len(d.Skipped) > 0 {
		view.HostSkipped = slices.Clone(d.Skipped)
	}

	if d.RuntimeKind != "" {
		view.RuntimeKind = d.RuntimeKind
	}

	if len(d.Handle) > 0 {
		view.Handle = cloneStringMap(d.Handle)
	}

	if s := strings.TrimSpace(d.AgentSessionID); s != "" {
		view.AgentSessionID = s
	}

	view.UpdatedAt = e.At
	m.byID[id] = view
	m.syncStatusIndexLocked(id, view.Status)
	m.indexSessionLocked(view.Profile, view.AgentSessionID, id)

	return nil
}

func (m *Missions) applyReopened(e eventlog.Envelope) error {
	var d ReopenedData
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

	view.Status = MissionStatusRunning
	view.ExitCode = nil
	view.FinishedAt = nil
	view.Reason = ""
	view.EndCommit, view.EndDirty = "", 0
	view.EndUnconfirmed = false
	view.StartedAt = cmp.Or(view.StartedAt, &e.At) // it may have been stopped in the queue

	if view.StartCommit == "" {
		view.StartCommit, view.StartDirty = d.StartCommit, d.StartDirty
	}

	if d.RuntimeKind != "" {
		view.RuntimeKind = d.RuntimeKind
	}

	switch {
	case len(d.Handle) > 0:
		view.Handle = cloneStringMap(d.Handle)
	case d.ClearHandle:
		view.Handle = nil
	}

	if s := strings.TrimSpace(d.AgentSessionID); s != "" {
		view.AgentSessionID = s
	}

	if d.Model != "" {
		view.Model = d.Model
	}

	view.UpdatedAt = e.At
	m.byID[id] = view
	delete(m.telemetry, id)
	m.syncStatusIndexLocked(id, view.Status)
	m.indexSessionLocked(view.Profile, view.AgentSessionID, id)

	if d.Reason == ReopenedByOwner {
		m.hubLaunched[id] = struct{}{}
	}

	return nil
}

func (m *Missions) applyFinished(e eventlog.Envelope) error {
	var d FinishedData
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
	view.HostNote = ""
	view.Reason = "" // a refused Stop's is old news
	view.ExitCode = &code
	view.EndCommit, view.EndDirty = d.EndCommit, d.EndDirty
	view.UpdatedAt = e.At
	view.FinishedAt = &fin
	m.byID[id] = view
	delete(m.telemetry, id)
	m.syncStatusIndexLocked(id, view.Status)

	return nil
}

func (m *Missions) applyFailed(e eventlog.Envelope) error {
	var d FailedData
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
	view.HostNote = ""
	view.Reason = d.Reason

	if d.ExitCode != nil {
		code := *d.ExitCode
		view.ExitCode = &code
	}

	view.EndUnconfirmed = d.EndUnconfirmed
	view.EndCommit, view.EndDirty = d.EndCommit, d.EndDirty
	view.UpdatedAt = e.At
	view.FinishedAt = &fin
	m.byID[id] = view
	delete(m.telemetry, id)
	m.syncStatusIndexLocked(id, view.Status)

	return nil
}

func (m *Missions) applyStopped(e eventlog.Envelope) error {
	var d StoppedData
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
	view.HostNote = ""
	view.Reason = d.Reason
	view.EndUnconfirmed = d.EndUnconfirmed
	view.EndCommit, view.EndDirty = d.EndCommit, d.EndDirty
	view.UpdatedAt = e.At
	view.FinishedAt = &fin
	m.byID[id] = view
	delete(m.telemetry, id)
	m.syncStatusIndexLocked(id, view.Status)

	return nil
}

// applyStateChanged folds the activity state; it is apart from the sticky
// lifecycle status, so a terminal mission still takes its last state.
func (m *Missions) applyStateChanged(e eventlog.Envelope) error {
	var d activity.MissionStateChangedData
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
	view.ActivitySubagentID = d.SubagentID
	view.ActivityToolCallID = d.ToolCallID
	view.PendingPermissions = activity.ClonePendingPermissions(d.PendingPermissions)
	view.ActivitySince = &since

	if s := strings.TrimSpace(d.AgentSessionID); s != "" {
		view.AgentSessionID = s
		m.indexSessionLocked(view.Profile, s, id)
	}

	m.byID[id] = view

	return nil
}

// ActivityStateOf returns a mission's current activity state.
func ActivityStateOf(v api.MissionView) activity.State {
	st := activity.State{
		State:              v.ActivityState,
		Tool:               v.ActivityTool,
		Detail:             v.ActivityDetail,
		SubagentID:         v.ActivitySubagentID,
		ToolCallID:         v.ActivityToolCallID,
		PendingPermissions: activity.ClonePendingPermissions(v.PendingPermissions),
	}
	if v.ActivitySince != nil {
		st.Since = *v.ActivitySince
	}

	return st
}

// UpdateActivityTelemetry folds one live activity record into the in-memory
// subagent & shell telemetry of an active mission and reports whether the
// visible telemetry snapshot changed.
func (m *Missions) UpdateActivityTelemetry(missionID string, rec api.MissionActivity) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.seenLocked(missionID, rec.At)

	view, ok := m.byID[missionID]
	if !ok || IsTerminalMissionStatus(view.Status) {
		return false
	}

	st := m.telemetry[missionID]
	if st == nil {
		st = telemetry.NewMissionTelemetryState()
		m.telemetry[missionID] = st
	}

	return st.ApplyActivity(rec)
}

// UpdateRuntimeTelemetry folds one runtime Inspect result (Rex / OS process
// tree) into the live shell & nested-agent telemetry of an active mission and
// reports whether the visible telemetry snapshot changed.
func (m *Missions) UpdateRuntimeTelemetry(missionID string, res runtime.InspectResult) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	view, ok := m.byID[missionID]
	if !ok || IsTerminalMissionStatus(view.Status) {
		return false
	}

	st := m.telemetry[missionID]
	if st == nil {
		st = telemetry.NewMissionTelemetryState()
		m.telemetry[missionID] = st
	}

	return st.ApplyRuntimeInspect(res)
}

// HydrateActivityTelemetry replays a running mission's saved activity records
// after startup so active subagents and background shells survive hub restarts.
func (m *Missions) HydrateActivityTelemetry(missionID string, recs []api.MissionActivity) {
	if len(recs) == 0 {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.seenLocked(missionID, recs[len(recs)-1].At)

	view, ok := m.byID[missionID]
	if !ok || IsTerminalMissionStatus(view.Status) {
		return
	}

	st := m.telemetry[missionID]
	if st == nil {
		st = telemetry.NewMissionTelemetryState()
		m.telemetry[missionID] = st
	}

	for _, rec := range recs {
		st.ApplyActivity(rec)
	}
}

// SeenOnHost notes when a machine last reported about a mission there.
func (m *Missions) SeenOnHost(missionID string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.seenLocked(missionID, at)
}

func (m *Missions) seenLocked(missionID string, at time.Time) {
	view, ok := m.byID[missionID]
	if !ok || view.Host == "" || at.IsZero() || (view.LastItemAt != nil && !at.After(*view.LastItemAt)) {
		return
	}

	view.LastItemAt = &at
	m.byID[missionID] = view
}

// OnHost returns the active missions of one machine, or of all of them when host
// is empty.
func (m *Missions) OnHost(host string) []api.MissionView {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]api.MissionView, 0, len(m.onHostIDs))

	for id := range m.onHostIDs {
		if v := m.byID[id]; host == "" || v.Host == host {
			out = append(out, m.cloneMissionViewLocked(v))
		}
	}

	sortMissionsDesc(out)

	return out
}

// Get returns one mission by id.
func (m *Missions) Get(id string) (api.MissionView, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	view, ok := m.byID[id]
	if !ok {
		return api.MissionView{}, false
	}

	return m.cloneMissionViewLocked(view), true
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

	return m.cloneMissionViewLocked(view), true
}

// FindByAgentSession returns the mission bound to (profile, agentSessionID),
// regardless of whether it is currently active or terminal, so resuming the
// same coding-agent session reattaches to its existing mission record.
func (m *Missions) FindByAgentSession(profile, sessionID string) (api.MissionView, bool) {
	s := strings.TrimSpace(sessionID)
	if s == "" {
		return api.MissionView{}, false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	id, ok := m.bySession[agentSessionKey(profile, s)]
	if !ok {
		return api.MissionView{}, false
	}

	view, ok := m.byID[id]
	if !ok || view.Host != "" { // a session here is never one on another machine
		return api.MissionView{}, false
	}

	return m.cloneMissionViewLocked(view), true
}

// Active returns every mission currently in queued, launching, or running state,
// those on other machines too.
func (m *Missions) Active() []api.MissionView {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]api.MissionView, 0, len(m.activeIDs))

	for id := range m.activeIDs {
		if v, ok := m.byID[id]; ok {
			out = append(out, m.cloneMissionViewLocked(v))
		}
	}

	sortMissionsDesc(out)

	return out
}

// Running returns every mission currently running on this machine in O(running) time.
func (m *Missions) Running() []api.MissionView {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]api.MissionView, 0, len(m.runningIDs))

	for id := range m.runningIDs {
		if v, ok := m.byID[id]; ok {
			out = append(out, m.cloneMissionViewLocked(v))
		}
	}

	sortMissionsDesc(out)

	return out
}

// InFolders returns the missions of this machine that work in their folders, the
// oldest first: those whose agent the hub started. A session that a person opened
// is not among them, nor a mission that a person went on with outside Rex: nobody
// tells the hub for sure when such a one is over.
func (m *Missions) InFolders() []api.MissionView {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.inFoldersLocked(m.inFlightIDs)
}

// UnsureInFolders returns the ended missions whose agent may still work in their
// folders, the oldest first, by the same rule as InFolders.
func (m *Missions) UnsureInFolders() []api.MissionView {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.inFoldersLocked(m.unsureIDs)
}

func (m *Missions) inFoldersLocked(ids map[string]struct{}) []api.MissionView {
	var out []api.MissionView

	for id := range ids {
		v := m.byID[id]
		if _, ours := m.hubLaunched[id]; ours && v.RuntimeKind != runtime.RuntimeKindExternal {
			out = append(out, m.cloneMissionViewLocked(v))
		}
	}

	sortMissionsDesc(out)
	slices.Reverse(out)

	return out
}

// ActiveCount returns the number of active missions (queued, launching, running) on
// this machine in O(1) time.
func (m *Missions) ActiveCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return len(m.activeIDs) - len(m.onHostIDs)
}

// InFlightCount returns the number of missions currently occupying a live runtime
// slot (launching or running) in O(1) time.
func (m *Missions) InFlightCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return len(m.inFlightIDs)
}

// RunningCount returns the number of missions currently in running state in O(1) time.
func (m *Missions) RunningCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return len(m.runningIDs)
}

// Working is the missions of this machine that worked between the two times, as
// far as they ever left the queue.
func (m *Missions) Working(from, until time.Time) []api.MissionView {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var out []api.MissionView

	for _, v := range m.byID {
		if v.Host != "" || v.Status == MissionStatusQueued || Start(v).After(until) || (v.FinishedAt != nil && v.FinishedAt.Before(from)) {
			continue
		}

		out = append(out, m.cloneMissionViewLocked(v))
	}

	return out
}

// Start is when a mission left the queue; one that an older hub ended
// there has only the time it was asked for.
func Start(v api.MissionView) time.Time {
	if v.StartedAt != nil {
		return *v.StartedAt
	}

	return v.CreatedAt
}

// List returns missions matching f sorted newest first, bounded by Limit
// (default 50, max 200).
func (m *Missions) List(f Filter) []api.MissionView {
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

		out = append(out, m.cloneMissionViewLocked(v))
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

func (m *Missions) cloneMissionViewLocked(v api.MissionView) api.MissionView {
	out := cloneMissionView(v)

	if IsTerminalMissionStatus(out.Status) {
		out.PendingPermissions = nil
	} else if p, err := m.profiles.Get(out.Profile); err == nil && out.Profile != "" {
		out.WaitKeys = p.WaitKeys(ActivityStateOf(out))
	}

	if !IsTerminalMissionStatus(out.Status) {
		if st := m.telemetry[out.MissionID]; st != nil {
			snap := st.Snapshot()
			out.HasSubagents = snap.HasSubagents
			out.SubagentCount = snap.SubagentCount
			out.Subagents = snap.Subagents
			out.HasShells = snap.HasShells
			out.ShellCount = snap.ShellCount
			out.Shells = snap.Shells
			out.FinishedSubagentCount = snap.FinishedSubagentCount
			out.FinishedSubagents = snap.FinishedSubagents
			out.FinishedShellCount = snap.FinishedShellCount
			out.FinishedShells = snap.FinishedShells
		}
	}

	return out
}

func cloneMissionView(v api.MissionView) api.MissionView {
	v.Handle = cloneStringMap(v.Handle)
	v.SkillItems = append([]api.SkillPreviewItem(nil), v.SkillItems...)
	v.HostSkipped = slices.Clone(v.HostSkipped)
	v.DependsOn = slices.Clone(v.DependsOn)
	v.PrepQuestionIDs = slices.Clone(v.PrepQuestionIDs)
	v.PendingPermissions = activity.ClonePendingPermissions(v.PendingPermissions)

	if v.NotBefore != nil {
		t := *v.NotBefore
		v.NotBefore = &t
	}

	if v.Worktree != nil {
		w := *v.Worktree
		v.Worktree = &w
	}

	if v.ExitCode != nil {
		c := *v.ExitCode
		v.ExitCode = &c
	}

	if v.StartedAt != nil {
		t := *v.StartedAt
		v.StartedAt = &t
	}

	if v.FinishedAt != nil {
		t := *v.FinishedAt
		v.FinishedAt = &t
	}

	if v.ActivitySince != nil {
		t := *v.ActivitySince
		v.ActivitySince = &t
	}

	if v.LastItemAt != nil {
		t := *v.LastItemAt
		v.LastItemAt = &t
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

// PermissionAnswerCooldown is how long an answered tool-backed permission stays
// out of the Inbox while waiting for PostToolUse. Fast commands finish before
// it elapses; if the terminal prompt still waits (e.g. a key arrived during agy
// auto-mode evaluation or missed), the mission re-surfaces in Inbox so the
// owner can click again.
const PermissionAnswerCooldown = 5 * time.Second

// InboxAt is when a mission waiting on the owner enters the Inbox: at once
// for an explicit permission (or after a 2s grace for agy run_command, and
// PermissionAnswerCooldown after an Inbox key press while awaiting PostToolUse),
// after IdlePromptDelay for a prompt; nil for any other state and for a mission
// that ended (AQ5 A).
func InboxAt(v api.MissionView) *time.Time {
	if v.ActivitySince == nil || IsTerminalMissionStatus(v.Status) {
		return nil
	}

	var at time.Time

	switch v.ActivityState {
	case activity.ActivityAwaitingPermission:
		at = *v.ActivitySince
		if strings.EqualFold(v.Profile, activity.AgentAgy) && strings.EqualFold(v.ActivityTool, "run_command") {
			at = at.Add(AgyCommandPermissionDelay)
		}

		if len(v.PendingPermissions) > 0 && v.PendingPermissions[0].LastKeySentAt != nil {
			if cooldown := v.PendingPermissions[0].LastKeySentAt.Add(PermissionAnswerCooldown); cooldown.After(at) {
				at = cooldown
			}
		}
	case activity.ActivityAwaitingPrompt:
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

func agentSessionKey(profile, sessionID string) string {
	return strings.ToLower(strings.TrimSpace(profile)) + "\x00" + strings.TrimSpace(sessionID)
}

// ValidateIdempotencyKey enforces the Rex 128-byte cap and rejects control characters.
func ValidateIdempotencyKey(key string) error {
	if len(key) > 128 {
		return fmt.Errorf("%w: length %d", runtime.ErrBadIdempotencyKey, len(key))
	}

	for _, r := range key {
		if r < 0x20 || r == 0x7f {
			return runtime.ErrBadIdempotencyKey
		}
	}

	return nil
}

// HandleFromView extracts a LaunchHandle from a MissionView.
func HandleFromView(v api.MissionView) runtime.LaunchHandle {
	if v.Host != "" {
		return runtime.HostHandle(v.Host, v.MissionID)
	}

	return runtime.LaunchHandle{
		RuntimeKind: v.RuntimeKind,
		Data:        cloneStringMap(v.Handle),
	}
}

// Now is used by mission tests when a deterministic clock is not injected.
var Now = time.Now
