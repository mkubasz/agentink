package api

import "time"

// ScoutEquipmentItem describes one search/browser tool in the Scout's equipment
// loadout. Raw API tokens are never serialized in HTTP responses; only HasToken
// and a masked TokenHint are exposed.
type ScoutEquipmentItem struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Category      string            `json:"category"`
	Description   string            `json:"description,omitempty"`
	EnvVar        string            `json:"env_var,omitempty"`
	RequiresToken bool              `json:"requires_token"`
	Enabled       bool              `json:"enabled"`
	HasToken      bool              `json:"has_token"`
	TokenHint     string            `json:"token_hint,omitempty"`
	Options       map[string]string `json:"options,omitempty"`
	Builtin       bool              `json:"builtin"`
	UpdatedAt     *time.Time        `json:"updated_at,omitempty"`
}

// UpsertScoutEquipmentRequest is PUT /v1/scout/equipment/{id}.
// Token is a pointer: nil preserves the stored secret, "" clears it, and any
// non-empty string replaces it inside the 0600 local vault.
type UpsertScoutEquipmentRequest struct {
	Name          string            `json:"name,omitempty"`
	Category      string            `json:"category,omitempty"`
	Description   string            `json:"description,omitempty"`
	EnvVar        string            `json:"env_var,omitempty"`
	RequiresToken *bool             `json:"requires_token,omitempty"`
	Enabled       *bool             `json:"enabled,omitempty"`
	Token         *string           `json:"token,omitempty"`
	Options       map[string]string `json:"options,omitempty"`
}

// ScoutWaypoint is one stage in the Scholar's research plan rendered as a
// landmark on the animated PixiJS Scout Map.
type ScoutWaypoint struct {
	ID           string     `json:"id"`
	Title        string     `json:"title"`
	Goal         string     `json:"goal,omitempty"`
	Kind         string     `json:"kind,omitempty"`
	Status       string     `json:"status"`
	X            float64    `json:"x"`
	Y            float64    `json:"y"`
	Note         string     `json:"note,omitempty"`
	SourcesCount int        `json:"sources_count,omitempty"`
	UpdatedAt    *time.Time `json:"updated_at,omitempty"`
}

// ScoutJournalEntry is one timestamped log line from the Scholar, Scout, or Owner.
type ScoutJournalEntry struct {
	At         time.Time `json:"at"`
	Actor      string    `json:"actor"`
	Message    string    `json:"message"`
	WaypointID string    `json:"waypoint_id,omitempty"`
}

// ScoutBudget bounds autonomous turns and duration for long-running expeditions
// (prepared for the future INK-7 APIRuntime and surfaced in Rex prompts).
type ScoutBudget struct {
	MaxTurns       int `json:"max_turns,omitempty"`
	TimeoutMinutes int `json:"timeout_minutes,omitempty"`
}

// ScoutSandboxConfig describes the optional OpenShell + Python 3.14 + Marimo
// research implementation container attached to a Scout expedition.
type ScoutSandboxConfig struct {
	Enabled        bool   `json:"enabled"`
	Provider       string `json:"provider,omitempty"`
	Template       string `json:"template,omitempty"`
	SandboxName    string `json:"sandbox_name,omitempty"`
	ImageTag       string `json:"image_tag,omitempty"`
	WorkspaceDir   string `json:"workspace_dir,omitempty"`
	MarimoPort     int    `json:"marimo_port,omitempty"`
	MarimoURL      string `json:"marimo_url,omitempty"`
	NotebookPath   string `json:"notebook_path,omitempty"`
	PolicyPath     string `json:"policy_path,omitempty"`
	DockerfilePath string `json:"dockerfile_path,omitempty"`
	Status         string `json:"status,omitempty"`
}

// ScoutSandboxCommands holds copy-ready NVIDIA OpenShell + Marimo CLI commands.
type ScoutSandboxCommands struct {
	PolicyLintCmd     string `json:"policy_lint_cmd"`
	BuildImageCmd     string `json:"build_image_cmd"`
	CreateCmd         string `json:"create_cmd"`
	MarimoCmd         string `json:"marimo_cmd"`
	ForwardCmd        string `json:"forward_cmd"`
	ConnectCmd        string `json:"connect_cmd"`
	LogsCmd           string `json:"logs_cmd"`
	StopCmd           string `json:"stop_cmd,omitempty"`
	UploadNotebookCmd string `json:"upload_notebook_cmd,omitempty"`
	LocalMarimo       string `json:"local_marimo_cmd"`
}

// ScoutSandboxStatus is returned by GET /v1/scout/expeditions/{id}/sandbox and
// POST /v1/scout/expeditions/{id}/sandbox/{init,start,stop}.
type ScoutSandboxStatus struct {
	ExpeditionID       string               `json:"expedition_id"`
	Config             ScoutSandboxConfig   `json:"config"`
	Commands           ScoutSandboxCommands `json:"commands"`
	Files              []string             `json:"files,omitempty"`
	PolicyPreview      string               `json:"policy_preview,omitempty"`
	OpenShellInstalled bool                 `json:"openshell_installed"`
	DockerInstalled    bool                 `json:"docker_installed"`
	UVInstalled        bool                 `json:"uv_installed"`
	MarimoReachable    bool                 `json:"marimo_reachable"`
	MarimoProbeError   string               `json:"marimo_probe_error,omitempty"`
	RunnerState        string               `json:"runner_state,omitempty"`
	RunnerError        string               `json:"runner_error,omitempty"`
	RunnerUpdatedAt    *time.Time           `json:"runner_updated_at,omitempty"`
}

// SaveScoutSandboxFileRequest is PUT /v1/scout/expeditions/{id}/sandbox/file.
type SaveScoutSandboxFileRequest struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// SaveScoutSandboxFileResponse is returned by PUT /v1/scout/expeditions/{id}/sandbox/file.
type SaveScoutSandboxFileResponse struct {
	Path           string `json:"path"`
	AbsPath        string `json:"abs_path"`
	Bytes          int    `json:"bytes"`
	SyncedToRunner bool   `json:"synced_to_runner"`
	SyncWarning    string `json:"sync_warning,omitempty"`
}

// InitScoutSandboxRequest is POST /v1/scout/expeditions/{id}/sandbox/init.
type InitScoutSandboxRequest struct {
	MarimoPort  int   `json:"marimo_port,omitempty"`
	AllowPyPI   *bool `json:"allow_pypi,omitempty"`
	AllowGitHub *bool `json:"allow_github,omitempty"`
	AllowArXiv  *bool `json:"allow_arxiv,omitempty"`
}

// ScoutExpedition is one long-running research expedition planned by the Scholar
// and carried out by the Scout.
type ScoutExpedition struct {
	ID             string              `json:"id"`
	Topic          string              `json:"topic"`
	Objective      string              `json:"objective,omitempty"`
	CampaignRef    string              `json:"campaign_ref,omitempty"`
	Project        string              `json:"project,omitempty"`
	Status         string              `json:"status"`
	RuntimeMode    string              `json:"runtime_mode"`
	Profile        string              `json:"profile,omitempty"`
	Model          string              `json:"model,omitempty"`
	Effort         string              `json:"effort,omitempty"`
	AutoStart      bool                `json:"auto_start"`
	Budget         *ScoutBudget        `json:"budget,omitempty"`
	Sandbox        *ScoutSandboxConfig `json:"sandbox,omitempty"`
	EquipmentIDs   []string            `json:"equipment_ids,omitempty"`
	ScholarNote    string              `json:"scholar_note,omitempty"`
	Waypoints      []ScoutWaypoint     `json:"waypoints"`
	Journal        []ScoutJournalEntry `json:"journal,omitempty"`
	MissionID      string              `json:"mission_id,omitempty"`
	RuntimeHandle  map[string]string   `json:"runtime_handle,omitempty"`
	HasReport      bool                `json:"has_report"`
	ExportedPath   string              `json:"exported_path,omitempty"`
	ReportMarkdown string              `json:"report_markdown,omitempty"`
	CreatedAt      time.Time           `json:"created_at"`
	UpdatedAt      time.Time           `json:"updated_at"`
	FinishedAt     *time.Time          `json:"finished_at,omitempty"`
}

// CreateScoutExpeditionRequest is POST /v1/scout/expeditions.
type CreateScoutExpeditionRequest struct {
	Topic        string              `json:"topic"`
	Objective    string              `json:"objective,omitempty"`
	CampaignRef  string              `json:"campaign_ref,omitempty"`
	Project      string              `json:"project,omitempty"`
	RuntimeMode  string              `json:"runtime_mode,omitempty"`
	Profile      string              `json:"profile,omitempty"`
	Model        string              `json:"model,omitempty"`
	Effort       string              `json:"effort,omitempty"`
	AutoStart    bool                `json:"auto_start,omitempty"`
	Budget       *ScoutBudget        `json:"budget,omitempty"`
	Sandbox      *ScoutSandboxConfig `json:"sandbox,omitempty"`
	EquipmentIDs []string            `json:"equipment_ids,omitempty"`
	ScholarNote  string              `json:"scholar_note,omitempty"`
	Waypoints    []ScoutWaypoint     `json:"waypoints,omitempty"`
}

// UpdateScoutPlanRequest is PUT /v1/scout/expeditions/{id}/plan.
type UpdateScoutPlanRequest struct {
	Objective    string          `json:"objective,omitempty"`
	ScholarNote  string          `json:"scholar_note,omitempty"`
	EquipmentIDs []string        `json:"equipment_ids,omitempty"`
	Waypoints    []ScoutWaypoint `json:"waypoints"`
}

// UpdateScoutWaypointRequest is POST /v1/scout/expeditions/{id}/waypoints/{wpId}.
type UpdateScoutWaypointRequest struct {
	Status       string `json:"status"`
	Note         string `json:"note,omitempty"`
	SourcesCount *int   `json:"sources_count,omitempty"`
	Actor        string `json:"actor,omitempty"`
}

// AppendScoutNoteRequest is POST /v1/scout/expeditions/{id}/notes.
type AppendScoutNoteRequest struct {
	Actor      string `json:"actor,omitempty"`
	Message    string `json:"message"`
	WaypointID string `json:"waypoint_id,omitempty"`
}

// SaveScoutReportRequest is POST /v1/scout/expeditions/{id}/report.
type SaveScoutReportRequest struct {
	Markdown string `json:"markdown"`
	Complete bool   `json:"complete,omitempty"`
	Summary  string `json:"summary,omitempty"`
}

// ExportScoutReportRequest is POST /v1/scout/expeditions/{id}/export.
type ExportScoutReportRequest struct {
	Project  string `json:"project"`
	Filename string `json:"filename,omitempty"`
}

// ExportScoutReportResponse is returned by POST /v1/scout/expeditions/{id}/export.
type ExportScoutReportResponse struct {
	Project string `json:"project"`
	Path    string `json:"path"`
}

// ScoutPreviewResponse is returned by GET /v1/scout/expeditions/{id}/preview.
type ScoutPreviewResponse struct {
	ExpeditionID   string   `json:"expedition_id"`
	RuntimeMode    string   `json:"runtime_mode"`
	EquippedTools  []string `json:"equipped_tools,omitempty"`
	EnvVarNames    []string `json:"env_var_names,omitempty"`
	CommandPreview string   `json:"command_preview,omitempty"`
	BriefPreview   string   `json:"brief_preview"`
}
