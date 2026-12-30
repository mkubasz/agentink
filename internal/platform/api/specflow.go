package api

import "time"

// SpecMissionOverlay summarizes the highest-priority active mission linked to a spec card (ADR 0077).
type SpecMissionOverlay struct {
	MissionID  string     `json:"mission_id"`
	State      string     `json:"state"`
	Prepared   bool       `json:"prepared,omitempty"`
	NotBefore  *time.Time `json:"not_before,omitempty"`
	WaitReason string     `json:"wait_reason,omitempty"`
}

// SpecTask is one checklist item parsed from a spec's ## Plan section.
type SpecTask struct {
	Index int    `json:"index"`
	Text  string `json:"text"`
	Done  bool   `json:"done"`
}

// SpecSummary is one Kanban card / compact spec list row.
type SpecSummary struct {
	Project        string              `json:"project"`
	ID             string              `json:"id"`
	Title          string              `json:"title"`
	Path           string              `json:"path"`
	Step           string              `json:"step"`
	Status         string              `json:"status"`
	Column         string              `json:"column"`
	Level          string              `json:"level,omitempty"`
	Mode           string              `json:"mode,omitempty"`
	Branch         string              `json:"branch,omitempty"`
	Area           string              `json:"area,omitempty"`
	PlanID         string              `json:"plan_id,omitempty"`
	Tags           []string            `json:"tags,omitempty"`
	Summary        string              `json:"summary,omitempty"`
	Updated        string              `json:"updated,omitempty"`
	SpecHash       string              `json:"spec_hash"`
	TasksTotal     int                 `json:"tasks_total"`
	TasksDone      int                 `json:"tasks_done"`
	OpenQuestions  int                 `json:"open_questions"`
	Archived       bool                `json:"archived,omitempty"`
	MissionOverlay *SpecMissionOverlay `json:"mission_overlay,omitempty"`
}

// SpecAgentContext holds technical metadata collapsed by default in the UI.
type SpecAgentContext struct {
	Path        string            `json:"path"`
	SpecHash    string            `json:"spec_hash"`
	Vault       string            `json:"vault,omitempty"`
	Frontmatter map[string]string `json:"frontmatter,omitempty"`
	RawMarkdown string            `json:"raw_markdown"`
	LogLines    []string          `json:"log_lines,omitempty"`
	ProjectType string            `json:"project_type,omitempty"`
	ProjectTags []string          `json:"project_tags,omitempty"`
}

// SpecDetail is GET /v1/projects/{slug}/specs/{id}, separating human-first
// summary/checklist from collapsed agent context.
type SpecDetail struct {
	SpecSummary
	Tasks        []SpecTask       `json:"tasks,omitempty"`
	Questions    []InboxRow       `json:"questions,omitempty"`
	AgentContext SpecAgentContext `json:"agent_context"`
}

// MoveSpecRequest is POST /v1/projects/{slug}/specs/{id}/move.
type MoveSpecRequest struct {
	SpecHash string `json:"spec_hash"`
	Column   string `json:"column,omitempty"`
	Step     string `json:"step,omitempty"`
	Status   string `json:"status,omitempty"`
	Note     string `json:"note,omitempty"`
	// Origin is "flow" when flow.sh moves the spec through agentink-cli (INK-8).
	Origin string `json:"origin,omitempty"`
	// Folder is the checkout whose code and plan a guarded move is judged by.
	Folder string `json:"folder,omitempty"`
}

// SetSpecLevelRequest is POST /v1/projects/{slug}/specs/{id}/level (INK-8):
// the hub writes level: and one log line; flow.sh keeps the floor rules.
type SetSpecLevelRequest struct {
	SpecHash string `json:"spec_hash"`
	Level    string `json:"level"`
	Note     string `json:"note"`
	Origin   string `json:"origin,omitempty"`
}

// RegisterSpecRequest is POST /v1/projects/{slug}/specs (INK-8): the hub
// reads a spec file /spec-new wrote; it never writes one.
type RegisterSpecRequest struct {
	Path   string `json:"path"`
	Origin string `json:"origin,omitempty"`
}

// LogSpecRequest is POST /v1/projects/{slug}/specs/{id}/log.
type LogSpecRequest struct {
	SpecHash string `json:"spec_hash"`
	Message  string `json:"message"`
}

// PlanItem is one ordered entry in a base plan's <!-- spec-queue --> list.
type PlanItem struct {
	Ord        int    `json:"ord"`
	SpecID     string `json:"spec_id,omitempty"`
	Title      string `json:"title"`
	Note       string `json:"note,omitempty"`
	Status     string `json:"status"`
	Step       string `json:"step,omitempty"`
	Column     string `json:"column,omitempty"`
	Terminal   bool   `json:"terminal,omitempty"`
	TasksTotal int    `json:"tasks_total,omitempty"`
	TasksDone  int    `json:"tasks_done,omitempty"`
}

// PlanView is one base plan from docs/plans/*.md with its linked spec queue.
type PlanView struct {
	Project    string     `json:"project"`
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	Path       string     `json:"path"`
	Health     string     `json:"health,omitempty"`
	PlanHash   string     `json:"plan_hash,omitempty"`
	TotalCount int        `json:"total_count"`
	DoneCount  int        `json:"done_count"`
	Items      []PlanItem `json:"items"`
}

// CreatePlanRequest is POST /v1/projects/{slug}/plans (ADR 0020).
type CreatePlanRequest struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Health  string `json:"health,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// UpdatePlanRequest is PATCH /v1/projects/{slug}/plans/{id} (ADR 0020).
type UpdatePlanRequest struct {
	PlanHash string  `json:"plan_hash"`
	Health   *string `json:"health"`
}

// PlanResponse wraps a single base plan returned by plan write endpoints.
type PlanResponse struct {
	Plan PlanView `json:"plan"`
}
