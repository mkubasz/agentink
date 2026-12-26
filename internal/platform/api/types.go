// Package api holds the wire types of agentinkd's local HTTP API, shared by the
// slices that serve them and the CLI client that calls them. It depends on
// nothing but the standard library, so both sides can import it.
package api

import "time"

// Project is a registered repository (ADR 0001, projects context).
type Project struct {
	Slug         string    `json:"slug"`
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	SpecsDir     string    `json:"specs_dir"`
	Orchestrator string    `json:"orchestrator"`
	Type         string    `json:"type,omitempty"`
	Tags         []string  `json:"tags,omitempty"`
	Place        string    `json:"place,omitempty"`
	RegisteredAt time.Time `json:"registered_at"`
}

// RegisterProjectRequest is POST /v1/projects.
type RegisterProjectRequest struct {
	Slug         string   `json:"slug"`
	Name         string   `json:"name,omitempty"`
	Path         string   `json:"path"`
	SpecsDir     string   `json:"specs_dir,omitempty"`
	Orchestrator string   `json:"orchestrator,omitempty"`
	Type         string   `json:"type,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	Place        string   `json:"place,omitempty"`
}

// Device is a reader with WebDAV access to some projects (ADR 0001, ink).
type Device struct {
	Name      string     `json:"name"`
	Profile   string     `json:"profile"`
	Projects  []string   `json:"projects"`
	AddedAt   time.Time  `json:"added_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

// AddDeviceRequest is POST /v1/devices.
type AddDeviceRequest struct {
	Name     string   `json:"name"`
	Profile  string   `json:"profile,omitempty"`
	Projects []string `json:"projects"`
}

// AddDeviceResponse carries the token exactly once.
type AddDeviceResponse struct {
	Device Device `json:"device"`
	Token  string `json:"token"`
	WebDAV string `json:"webdav,omitempty"`
}

// Status is GET /v1/status.
type Status struct {
	Version            string           `json:"version"`
	DataDir            string           `json:"data_dir"`
	Render             string           `json:"render"` // "on", or why rendering is off
	WebDAV             string           `json:"webdav"` // the address the readers use, or why it is off
	HTTP               string           `json:"http,omitempty"`
	Projects           int              `json:"projects"`
	OpenQuestions      int              `json:"open_questions"`
	AgentLaunchEnabled bool             `json:"agent_launch_enabled"`
	MaxActiveMissions  int              `json:"max_active_missions"`
	AgentProfiles      []ProfileSummary `json:"agent_profiles,omitempty"`
}

// Error is every non-2xx body. MissionID names the mission that is in the way,
// when one is.
type Error struct {
	Error     string `json:"error"`
	MissionID string `json:"mission_id,omitempty"`
}

// EventStreamMessage is one SSE payload pushed on GET /v1/events.
type EventStreamMessage struct {
	ID      string    `json:"id"`
	Type    string    `json:"type"`
	Project string    `json:"project"`
	Subject string    `json:"subject"`
	At      time.Time `json:"at"`
	Reason  string    `json:"reason,omitempty"`
}

// Mission activity kinds (ADR 0016): what an agent hook reported, normalized.
// hub_stopped and hub_started are written by agentinkd only.
const (
	ActivitySessionStart      = "session_start"
	ActivityPrompt            = "prompt"
	ActivityToolStart         = "tool_start"
	ActivityToolEnd           = "tool_end"
	ActivityToolFailed        = "tool_failed"
	ActivityNotification      = "notification"
	ActivityPermissionRequest = "permission_request"
	ActivitySubagentStart     = "subagent_start"
	ActivitySubagentStop      = "subagent_stop"
	ActivityTurnEnd           = "turn_end"
	// ActivityAssistantMessage is an agent's message mid-turn (before its
	// tool calls); the turn's last reply stays on turn_end (INK-15).
	ActivityAssistantMessage = "assistant_message"
	// ActivityThinking is the visible reasoning of an agent's message.
	ActivityThinking   = "thinking"
	ActivitySessionEnd = "session_end"
	ActivityHubStopped = "hub_stopped"
	ActivityHubStarted = "hub_started"
)

// ClippedText is a masked text field of an activity record; over the clip
// budget it holds the head and the tail and says how long the original was.
type ClippedText struct {
	Text          string `json:"text"`
	Clipped       bool   `json:"clipped,omitempty"`
	OriginalBytes int    `json:"original_bytes,omitempty"`
}

// MissionActivity is one line of <data>/activity/<id>/activity.jsonl and the
// body of POST /v1/missions/{id}/activity (without seq, which agentinkd assigns).
type MissionActivity struct {
	Seq            int64        `json:"seq,omitempty"`
	OriginSeq      *OriginSeq   `json:"origin_seq,omitempty"` // of a record from a registered machine
	At             time.Time    `json:"at"`
	MissionID      string       `json:"mission_id"`
	Project        string       `json:"project,omitempty"`
	Agent          string       `json:"agent"`
	AgentSessionID string       `json:"agent_session_id,omitempty"`
	Kind           string       `json:"kind"`
	Tool           string       `json:"tool,omitempty"`
	ToolCallID     string       `json:"tool_call_id,omitempty"`
	SubagentID     string       `json:"subagent_id,omitempty"`
	SubagentType   string       `json:"subagent_type,omitempty"`
	Input          *ClippedText `json:"input,omitempty"`
	Output         *ClippedText `json:"output,omitempty"`
	Text           *ClippedText `json:"text,omitempty"`
	Idle           bool         `json:"idle,omitempty"`
}

// OriginSeq is the number that a machine gave to a record: it stays the same when
// the record comes again.
type OriginSeq struct {
	Epoch string `json:"epoch"`
	N     uint64 `json:"n"`
}

// MissionActivityPage is GET /v1/missions/{id}/activity.
type MissionActivityPage struct {
	Records      []MissionActivity `json:"records"`
	State        string            `json:"state,omitempty"`
	Since        *time.Time        `json:"since,omitempty"`
	NextAfter    int64             `json:"next_after"`
	TotalRecords int               `json:"total_records,omitempty"`
	TotalMatched int               `json:"total_matched,omitempty"`
	Filtered     bool              `json:"filtered,omitempty"`
}

// MissionChangedFile is one path that differs from the mission's base in
// GET /v1/missions/{id}/changes (INK-13). ByAgent marks the mission's own; in
// one with no recorded start those are the paths its Write/Edit records named.
type MissionChangedFile struct {
	Path      string     `json:"path"`
	Status    string     `json:"status"`
	Untracked bool       `json:"untracked,omitempty"`
	Additions int        `json:"additions"`
	Deletions int        `json:"deletions"`
	Binary    bool       `json:"binary,omitempty"`
	ByAgent   bool       `json:"by_agent,omitempty"`
	Writes    int        `json:"writes,omitempty"`
	LastSeq   int64      `json:"last_seq,omitempty"`
	LastAt    *time.Time `json:"last_at,omitempty"`
	// Base is the commit that holds the old side: the mission's start, or the
	// parent of the first commit of the file when that was made on a branch without
	// the start. It is empty for a new file and, with no_start, for HEAD. At is the
	// commit that holds the new side, empty when that is the file on disk.
	Base string `json:"base,omitempty"`
	At   string `json:"at,omitempty"`
	// Group is mission, other or before (ADR 0034). Why explains other (unknown,
	// mission:<id> or commit_outside) and Evidence mission (hook, commit, mtime
	// or directory: it lies in the mission's own).
	Group    string   `json:"group,omitempty"`
	Why      string   `json:"why,omitempty"`
	Evidence []string `json:"evidence,omitempty"`
	// Shared marks a file of the mission that somebody else also changed, and
	// ChangedAfterEnd one that is no longer as the mission left it.
	Shared          bool `json:"shared,omitempty"`
	ChangedAfterEnd bool `json:"changed_after_end,omitempty"`
	// Branch holds the mission's commit of the file when HEAD does not.
	Branch string `json:"branch,omitempty"`
	// SHA256 names the content of the new side, so that a reader sees when it is
	// another one. It is empty for a deleted file.
	SHA256 string `json:"sha256,omitempty"`
	// Critical marks a file of a module the owner marked as important in the
	// project's map; Module is that module's name.
	Critical bool   `json:"critical,omitempty"`
	Module   string `json:"module,omitempty"`
	// UsedBy names the projects whose modules depend on this file.
	UsedBy []string `json:"used_by,omitempty"`
}

// MissionChangesResponse is GET /v1/missions/{id}/changes: what changed in the
// mission's folder since StartCommit, committed or not. The files of critical
// modules come first, then those other projects use, the mission's own, the
// rest, and what was there before it. Base and BaseCommit are HEAD now.
// StartCommit is empty when the branch had no commit then. Notes name what the
// list lacks: no_start, base_gone, dir_gone, incomplete.
type MissionChangesResponse struct {
	MissionID   string               `json:"mission_id"`
	Project     string               `json:"project,omitempty"`
	Root        string               `json:"root"`
	Base        string               `json:"base"`
	BaseCommit  string               `json:"base_commit,omitempty"`
	StartCommit string               `json:"start_commit,omitempty"`
	Notes       []string             `json:"notes,omitempty"`
	Files       []MissionChangedFile `json:"files"`
	AgentFiles  int                  `json:"agent_files"`
	Additions   int                  `json:"additions"`
	Deletions   int                  `json:"deletions"`
	Truncated   bool                 `json:"truncated,omitempty"`
}

// ReviewComment is the owner's comment on lines of a file a mission changed.
type ReviewComment struct {
	ID        string `json:"comment_id"`
	Path      string `json:"path"`
	Side      string `json:"side"` // old or new
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	// SHA256 is the file's content when the comment was written, and Quote its
	// first commented lines: they say whether the lines are still the same.
	SHA256    string    `json:"sha256"`
	Quote     string    `json:"quote,omitempty"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// MissionReview is one round of the owner's review of a mission's changes
// (ADR 0034). Delivery says whether the agent heard of a review that asks for
// changes: not_sent, sending, sent or failed; it is empty for any other.
type MissionReview struct {
	ID             string          `json:"review_id"`
	MissionID      string          `json:"mission_id"`
	Project        string          `json:"project"`
	Status         string          `json:"status"` // open or finished
	Verdict        string          `json:"verdict,omitempty"`
	Note           string          `json:"note,omitempty"`
	Comments       []ReviewComment `json:"comments"`
	OpenedAt       time.Time       `json:"opened_at"`
	FinishedAt     *time.Time      `json:"finished_at,omitempty"`
	Delivery       string          `json:"delivery,omitempty"`
	DeliveredBy    string          `json:"delivered_by,omitempty"` // input or reopen
	DeliveredAt    *time.Time      `json:"delivered_at,omitempty"`
	DeliveryReason string          `json:"delivery_reason,omitempty"`
	// DeliveryHeldBy is the mission that works in the folder of an ended one, whose
	// agent was therefore not started for the review.
	DeliveryHeldBy string `json:"delivery_held_by,omitempty"`
}

// DeliverReviewRequest is POST /v1/reviews/{rid}/deliver; the body is optional.
type DeliverReviewRequest struct {
	// ShareFolder starts the agent of an ended mission also where another one works.
	ShareFolder bool `json:"share_folder,omitempty"`
}

// MissionReviewsResponse is GET /v1/missions/{id}/reviews. A write names the
// Revision it was made against; Finished is newest first.
type MissionReviewsResponse struct {
	MissionID string          `json:"mission_id"`
	Revision  int             `json:"revision"`
	Open      *MissionReview  `json:"open"`
	Finished  []MissionReview `json:"finished"`
}

// ReviewCommentPlace is where a comment stands in the file as it is now.
// Outdated says that its lines are not there any more, or not only once.
type ReviewCommentPlace struct {
	StartLine int  `json:"start_line"`
	EndLine   int  `json:"end_line"`
	Outdated  bool `json:"outdated,omitempty"`
}

// PutReviewCommentRequest is PUT /v1/missions/{id}/review/comments/{cid}: a new
// comment, or new words for one that is there.
type PutReviewCommentRequest struct {
	Revision  int    `json:"revision"`
	Path      string `json:"path"`
	Side      string `json:"side"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	SHA256    string `json:"sha256"`
	Quote     string `json:"quote"`
	Text      string `json:"text"`
}

// FinishReviewRequest is POST /v1/missions/{id}/review/finish. Close, only with
// accept, also stops the mission.
type FinishReviewRequest struct {
	Revision int    `json:"revision"`
	Verdict  string `json:"verdict"` // accept or changes
	Note     string `json:"note,omitempty"`
	Close    bool   `json:"close,omitempty"`
}

// FinishReviewResponse holds the finished review. CloseError is why the mission
// was not stopped though the review was accepted.
type FinishReviewResponse struct {
	Review     MissionReview `json:"review"`
	Closed     bool          `json:"closed,omitempty"`
	CloseError string        `json:"close_error,omitempty"`
}

// AttachmentResponse is returned by POST /v1/attachments when uploading an
// image, screenshot, or document to <data>/attachments/<id>/<name>.
type AttachmentResponse struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	IsImage     bool   `json:"is_image"`
}

// FileContentResponse is returned by GET /v1/files/content for the embedded
// CodeMirror 6 viewer and unified diff review modal.
type FileContentResponse struct {
	Path      string `json:"path"`
	RelPath   string `json:"rel_path,omitempty"`
	Root      string `json:"root,omitempty"`
	Language  string `json:"language,omitempty"`
	Content   string `json:"content"`
	Original  string `json:"original,omitempty"`
	HasDiff   bool   `json:"has_diff,omitempty"`
	Size      int64  `json:"size"`
	LineCount int    `json:"line_count"`
	// SHA256 and OriginalSHA256 name what the new and the old side show; a review
	// comment keeps the one of the side it is on.
	SHA256         string `json:"sha256"`
	OriginalSHA256 string `json:"original_sha256"`
	// Comments says where the comments of the mission's open review stand on this
	// file, by comment id. It is there only when the request names the mission.
	Comments map[string]ReviewCommentPlace `json:"comments,omitempty"`
}

// FileSearchItem is one entry returned by GET /v1/files/search.
type FileSearchItem struct {
	Rel string `json:"rel"`
	Abs string `json:"abs"`
	Dir bool   `json:"dir,omitempty"`
}

// FileSearchResponse is returned by GET /v1/files/search for project path
// picking and @ autocomplete.
type FileSearchResponse struct {
	Root  string           `json:"root"`
	Files []FileSearchItem `json:"files"`
}

// PickFolderResponse is returned by POST /v1/system/pick-folder.
type PickFolderResponse struct {
	Path      string `json:"path,omitempty"`
	Name      string `json:"name,omitempty"`
	Slug      string `json:"slug,omitempty"`
	Type      string `json:"type,omitempty"`
	SpecsDir  string `json:"specs_dir,omitempty"`
	IsGit     bool   `json:"is_git,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

// InstallProjectRequest is POST /v1/projects/{slug}/install.
type InstallProjectRequest struct {
	SyncSkills     bool     `json:"sync_skills"`
	CreateSpecsDir bool     `json:"create_specs_dir"`
	Agents         []string `json:"agents,omitempty"`
}

// InstallProjectResponse is returned by POST /v1/projects/{slug}/install.
type InstallProjectResponse struct {
	Project         string   `json:"project"`
	Path            string   `json:"path"`
	SpecsDirCreated bool     `json:"specs_dir_created,omitempty"`
	SkillsChanged   int      `json:"skills_changed"`
	Targets         []string `json:"targets,omitempty"`
}
