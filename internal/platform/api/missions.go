package api

import (
	"time"
)

// KeyAction is one key the owner may press in an agent's terminal from the
// hub while the agent waits; its profile declares it.
type KeyAction struct {
	// Key is a rex send-key name, such as "1", "escape" or "ctrl+k".
	Key   string `json:"key"`
	Label string `json:"label"`
	// Tone is how the button looks: primary, quiet or danger.
	Tone string `json:"tone,omitempty"`
	// Answers is true when the press answers the wait, so the hub shows the
	// agent working before its next hook; false for one that only opens a view.
	Answers bool `json:"answers,omitempty"`
}

// PendingPermission is one open tool call or permission prompt waiting on the
// owner, ordered FIFO by arrival.
type PendingPermission struct {
	Tool          string     `json:"tool,omitempty"`
	Detail        string     `json:"detail,omitempty"`
	SubagentID    string     `json:"subagent_id,omitempty"`
	ToolCallID    string     `json:"tool_call_id,omitempty"`
	Since         time.Time  `json:"since"`
	LastKeySent   string     `json:"last_key_sent,omitempty"`
	LastKeySentAt *time.Time `json:"last_key_sent_at,omitempty"`
}

// ProfileSummary describes one operator-allowlisted agent CLI profile exposed to UI/CLI.
type ProfileSummary struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	DefaultModel    string   `json:"default_model,omitempty"`
	DefaultEffort   string   `json:"default_effort,omitempty"`
	DefaultWorkflow string   `json:"default_workflow,omitempty"`
	AllowedModels   []string `json:"allowed_models,omitempty"`
	AllowedEfforts  []string `json:"allowed_efforts,omitempty"`
}

// SkillPreviewItem is one resolved skill or repo-doc read-first pointer.
type SkillPreviewItem struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Label  string `json:"label,omitempty"`
	Reason string `json:"reason,omitempty"`
	RuleID string `json:"rule_id,omitempty"`
}

// MissionPreviewRequest is POST /v1/projects/{slug}/missions/preview or POST /v1/missions/preview.
type MissionPreviewRequest struct {
	Project         string   `json:"project,omitempty"`
	Cwd             string   `json:"cwd,omitempty"`
	Profile         string   `json:"profile,omitempty"`
	Model           string   `json:"model,omitempty"`
	Effort          string   `json:"effort,omitempty"`
	SpecID          string   `json:"spec_id,omitempty"`
	Workflow        string   `json:"workflow,omitempty"`
	Stage           string   `json:"stage,omitempty"`
	Prompt          string   `json:"prompt,omitempty"`
	Tags            []string `json:"tags,omitempty"`
	SkipPermissions bool     `json:"skip_permissions,omitempty"`
	// Host is the registered machine the mission runs on; empty is this one.
	Host string `json:"host,omitempty"`
	// Worktree asks how many files it would not have in a directory of its own.
	Worktree bool `json:"worktree,omitempty"`
}

// MissionPreviewResponse is returned by POST /v1/projects/{slug}/missions/preview or POST /v1/missions/preview.
type MissionPreviewResponse struct {
	Preamble       string             `json:"preamble"`
	Items          []SkillPreviewItem `json:"items"`
	Warnings       []string           `json:"warnings,omitempty"`
	CommandPreview string             `json:"command_preview"`
	BriefPreview   string             `json:"brief_preview"`
	Cwd            string             `json:"cwd,omitempty"`
	// HostPreview is set when the request names a machine.
	HostPreview *HostPreview `json:"host_preview,omitempty"`
	// Worktree is set when it does not.
	Worktree *WorktreePreview `json:"worktree,omitempty"`
}

// WorktreePreview says whether the mission could have a directory of its own.
type WorktreePreview struct {
	// Refused is spec for a mission that leads one, and no_repository where nothing is
	// committed; empty when it could have one.
	Refused string `json:"refused,omitempty"`
	// Uncommitted counts the files that it would not have there.
	Uncommitted int `json:"uncommitted,omitempty"`
}

// LaunchMissionRequest is POST /v1/projects/{slug}/missions or POST /v1/missions.
type LaunchMissionRequest struct {
	Project         string   `json:"project,omitempty"`
	Cwd             string   `json:"cwd,omitempty"`
	Profile         string   `json:"profile,omitempty"`
	Model           string   `json:"model,omitempty"`
	Effort          string   `json:"effort,omitempty"`
	SpecID          string   `json:"spec_id,omitempty"`
	Workflow        string   `json:"workflow,omitempty"`
	Stage           string   `json:"stage,omitempty"`
	Prompt          string   `json:"prompt"`
	Tags            []string `json:"tags,omitempty"`
	IdempotencyKey  string   `json:"idempotency_key,omitempty"`
	SkipPermissions bool     `json:"skip_permissions,omitempty"`
	// Host is the registered machine the mission runs on; empty is this one.
	Host string `json:"host,omitempty"`
	// ShareFolder starts the mission also where another one works.
	ShareFolder bool `json:"share_folder,omitempty"`
	// Worktree gives the mission a directory and a branch of its own.
	Worktree bool `json:"worktree,omitempty"`
	// DependsOn lists upstream mission IDs that must finish cleanly before launch.
	DependsOn []string `json:"depends_on,omitempty"`
	// NotBefore delays launch until this UTC timestamp (RFC 3339).
	NotBefore *time.Time `json:"not_before,omitempty"`
	// PreClarify runs read-only pre-clarification before execution dispatch.
	PreClarify bool `json:"pre_clarify,omitempty"`
	// AutoExit runs the profile in non-interactive print/exit-0 mode when allowed.
	AutoExit bool `json:"auto_exit,omitempty"`
}

// MissionWait is why a mission is still in the queue. Reason is folder, with the
// mission that works there or is before it; folder_unsure, with an ended mission
// whose agent may still work there; or slots.
type MissionWait struct {
	Reason    string `json:"reason"`
	MissionID string `json:"mission_id,omitempty"`
	// CanWorktree says that a directory of its own would let it start.
	CanWorktree bool `json:"can_worktree,omitempty"`
}

// MissionWorktree is a mission's own directory and branch in the project's repository.
type MissionWorktree struct {
	Dir    string `json:"dir"`
	Branch string `json:"branch"`
	// Removed is set once the owner had the hub take the directory away; Commit is
	// where it stood then, when somebody could tell.
	Removed bool   `json:"removed,omitempty"`
	Commit  string `json:"commit,omitempty"`
	// Leftovers says that Dir still has files, which could not be deleted.
	Leftovers bool `json:"leftovers,omitempty"`
}

// WorktreeRefusal is the answer when a mission's own directory stays: Reasons say what
// would be lost. Without any, Ignored are the files that git ignores there, and the
// owner may confirm them.
type WorktreeRefusal struct {
	Error   string           `json:"error"`
	Reasons []WorktreeReason `json:"reasons,omitempty"`
	Ignored []string         `json:"ignored,omitempty"`
}

// WorktreeReason is one thing that keeps a mission's own directory: live and
// end_unconfirmed name the mission, uncommitted, untracked and unmerged count, and git
// has git's own words.
type WorktreeReason struct {
	Reason    string `json:"reason"`
	MissionID string `json:"mission_id,omitempty"`
	Count     int    `json:"count,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// MissionSubagentView describes one active or finished subagent detected inside a mission.
type MissionSubagentView struct {
	ID         string     `json:"id"`
	Role       string     `json:"role,omitempty"`
	AgentType  string     `json:"agent_type,omitempty"`
	Source     string     `json:"source,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// MissionShellView describes one active or finished shell process detected inside a mission.
type MissionShellView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name,omitempty"`
	Command    string     `json:"command,omitempty"`
	Background bool       `json:"background,omitempty"`
	PID        int        `json:"pid,omitempty"`
	Source     string     `json:"source,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// MissionView is one tracked agent mission returned by GET/POST /v1/missions*.
type MissionView struct {
	MissionID      string             `json:"mission_id"`
	Project        string             `json:"project"`
	Cwd            string             `json:"cwd,omitempty"`
	SpecID         string             `json:"spec_id,omitempty"`
	Workflow       string             `json:"workflow,omitempty"`
	Stage          string             `json:"stage,omitempty"`
	Profile        string             `json:"profile"`
	Model          string             `json:"model,omitempty"`
	Effort         string             `json:"effort,omitempty"`
	Prompt         string             `json:"prompt,omitempty"`
	RuntimeKind    string             `json:"runtime_kind"`
	Status         string             `json:"status"`
	IdempotencyKey string             `json:"idempotency_key,omitempty"`
	AgentSessionID string             `json:"agent_session_id,omitempty"`
	Handle         map[string]string  `json:"handle,omitempty"`
	ExitCode       *int               `json:"exit_code,omitempty"`
	Reason         string             `json:"reason,omitempty"`
	SkillItems     []SkillPreviewItem `json:"skill_items,omitempty"`
	CreatedAt      time.Time          `json:"created_at"`
	UpdatedAt      time.Time          `json:"updated_at"`
	FinishedAt     *time.Time         `json:"finished_at,omitempty"`
	// StartCommit and EndCommit are HEAD of the mission's folder when it was
	// launched and when it ended; StartDirty and EndDirty count the paths that
	// were not committed then. All are empty for a mission older than ADR 0034
	// and outside a repository.
	StartCommit string `json:"start_commit,omitempty"`
	StartDirty  int    `json:"start_dirty,omitempty"`
	EndCommit   string `json:"end_commit,omitempty"`
	EndDirty    int    `json:"end_dirty,omitempty"`
	// EndUnconfirmed is set for an ended mission whose agent may still run: it holds
	// its folder until Rex or the owner says that the agent is gone.
	EndUnconfirmed bool `json:"end_unconfirmed,omitempty"`
	// Worktree is set for a mission with a directory of its own; Cwd lies in it.
	Worktree *MissionWorktree `json:"worktree,omitempty"`
	// StartedAt is when the mission left the queue, or was reopened after a stop in
	// it; a later reopen keeps it.
	StartedAt *time.Time `json:"started_at,omitempty"`
	// WaitsFor is set for a queued mission only, as the queue is now.
	WaitsFor *MissionWait `json:"waits_for,omitempty"`
	// DependsOn, NotBefore, PreClarify, AutoExit, and Prep* describe queue dependencies,
	// scheduling, unattended mode, and two-stage read-only pre-clarification state (ADR 0077).
	DependsOn       []string   `json:"depends_on,omitempty"`
	NotBefore       *time.Time `json:"not_before,omitempty"`
	PreClarify      bool       `json:"pre_clarify,omitempty"`
	AutoExit        bool       `json:"auto_exit,omitempty"`
	PrepState       string     `json:"prep_state,omitempty"`
	PrepRoundID     string     `json:"prep_round_id,omitempty"`
	PrepQuestionIDs []string   `json:"prep_question_ids,omitempty"`
	PrepError       string     `json:"prep_error,omitempty"`
	// ActivityState is what the agent is doing now (ADR 0016): working,
	// awaiting_permission, awaiting_prompt or ended; empty before any hook.
	ActivityState  string `json:"activity_state,omitempty"`
	ActivityTool   string `json:"activity_tool,omitempty"`
	ActivityDetail string `json:"activity_detail,omitempty"`
	// ActivitySubagentID names the subagent whose tool call waits on a
	// permission; empty when the root agent's does.
	ActivitySubagentID string     `json:"activity_subagent_id,omitempty"`
	ActivityToolCallID string     `json:"activity_tool_call_id,omitempty"`
	ActivitySince      *time.Time `json:"activity_since,omitempty"`
	// PendingPermissions lists all open permission waits in FIFO order; index 0
	// matches ActivityTool/ActivityDetail/ActivitySubagentID/ActivityToolCallID.
	PendingPermissions []PendingPermission `json:"pending_permissions,omitempty"`
	// WaitKeys are the keys the mission's profile offers for what it waits
	// on now; empty when it waits for nothing or the profile names none.
	WaitKeys []KeyAction `json:"wait_keys,omitempty"`
	// InboxAt is when a waiting mission shows in the Inbox: at once for a
	// permission, 60 s after an idle prompt; nil when it waits for nothing.
	InboxAt *time.Time `json:"inbox_at,omitempty"`
	// Live subagent and shell process telemetry for active missions.
	HasSubagents          bool                  `json:"has_subagents,omitempty"`
	SubagentCount         int                   `json:"subagent_count,omitempty"`
	Subagents             []MissionSubagentView `json:"subagents,omitempty"`
	HasShells             bool                  `json:"has_shells,omitempty"`
	ShellCount            int                   `json:"shell_count,omitempty"`
	Shells                []MissionShellView    `json:"shells,omitempty"`
	FinishedSubagentCount int                   `json:"finished_subagent_count,omitempty"`
	FinishedSubagents     []MissionSubagentView `json:"finished_subagents,omitempty"`
	FinishedShellCount    int                   `json:"finished_shell_count,omitempty"`
	FinishedShells        []MissionShellView    `json:"finished_shells,omitempty"`
	// A mission on a registered machine (ADR 0022): cwd is empty, and remote_dir
	// is a path there, never one to open here.
	Host        string         `json:"host,omitempty"`
	RemoteDir   string         `json:"remote_dir,omitempty"`
	HostNote    string         `json:"host_note,omitempty"`
	HostSkipped []string       `json:"host_skipped,omitempty"`
	Origin      string         `json:"origin,omitempty"`
	LastItemAt  *time.Time     `json:"last_item_at,omitempty"`
	Branch      *MissionBranch `json:"branch,omitempty"`
}

// FocusMissionResponse is POST /v1/missions/{id}/focus.
type FocusMissionResponse struct {
	Focused     bool   `json:"focused"`
	AppSwitched bool   `json:"app_switched"`
	Hint        string `json:"hint,omitempty"`
}

// SendMissionInputRequest is POST /v1/missions/{id}/input or POST /v1/scout/expeditions/{id}/input.
// Supply either Text (bracketed paste + Enter) or Key (single allowlisted terminal key press
// such as "1", "2", "3", "escape" for interactive TUI selectors like Claude Code permissions).
type SendMissionInputRequest struct {
	Text string `json:"text,omitempty"`
	Key  string `json:"key,omitempty"`
}

// SendMissionInputResponse is returned by POST /v1/missions/{id}/input or POST /v1/scout/expeditions/{id}/input.
type SendMissionInputResponse struct {
	MissionID string `json:"mission_id"`
	Sent      bool   `json:"sent"`
}

// RegisterMissionRequest is POST /v1/missions/register (Unix socket only),
// sent by `agentink-cli hook` when a coding agent starts or resumes so AgentInk tracks
// both reopened and manually opened agent sessions.
type RegisterMissionRequest struct {
	MissionID      string `json:"mission_id,omitempty"`
	Project        string `json:"project,omitempty"`
	Cwd            string `json:"cwd,omitempty"`
	Agent          string `json:"agent"`
	AgentSessionID string `json:"agent_session_id,omitempty"`
	Model          string `json:"model,omitempty"`
	Prompt         string `json:"prompt,omitempty"`
	Event          string `json:"event,omitempty"`
	RexSession     string `json:"rex_session,omitempty"`
	RexWindow      string `json:"rex_window,omitempty"`
	RexBlock       string `json:"rex_block,omitempty"`
	RexServer      string `json:"rex_server,omitempty"`
}

// RegisterMissionResponse is returned by POST /v1/missions/register.
type RegisterMissionResponse struct {
	MissionID string      `json:"mission_id"`
	Project   string      `json:"project,omitempty"`
	Reopened  bool        `json:"reopened,omitempty"`
	Created   bool        `json:"created,omitempty"`
	Mission   MissionView `json:"mission"`
}

// ReopenMissionRequest is POST /v1/missions/{id}/reopen.
type ReopenMissionRequest struct {
	Prompt          string `json:"prompt,omitempty"`
	SkipPermissions bool   `json:"skip_permissions,omitempty"`
	// ShareFolder starts it also where another mission works.
	ShareFolder bool `json:"share_folder,omitempty"`
}

// RequeueMissionRequest is POST /v1/missions/{id}/requeue: what a waiting mission
// should not wait for any more, or how its schedule or prep should change.
type RequeueMissionRequest struct {
	ShareFolder    bool       `json:"share_folder,omitempty"`
	Worktree       bool       `json:"worktree,omitempty"`
	NotBefore      *time.Time `json:"not_before,omitempty"`
	ClearNotBefore bool       `json:"clear_not_before,omitempty"`
	RetryPrep      bool       `json:"retry_prep,omitempty"`
}
