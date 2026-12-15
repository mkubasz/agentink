// Package api holds the wire types of inkd's local HTTP API, shared by the
// slices that serve them and the CLI client that calls them. It depends on
// nothing but the standard library, so both sides can import it.
package api

import (
	"encoding/json"
	"time"
)

// Project is a registered repository (ADR 0001, projects context).
type Project struct {
	Slug         string    `json:"slug"`
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	SpecsDir     string    `json:"specs_dir"`
	Orchestrator string    `json:"orchestrator"`
	Type         string    `json:"type,omitempty"`
	Tags         []string  `json:"tags,omitempty"`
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
}

// AskRequest is POST /v1/questions: a question (contracts/question.schema.json)
// for a project named explicitly or found by the caller's working directory.
type AskRequest struct {
	Project  string          `json:"project,omitempty"`
	Cwd      string          `json:"cwd,omitempty"`
	Question json.RawMessage `json:"question"`
}

// AskResponse is what POST /v1/questions returns.
type AskResponse struct {
	QuestionID string `json:"question_id"`
	Project    string `json:"project"`
	Rev        int    `json:"rev"`
	Status     string `json:"status"`
}

// InboxRow is one line of the owner's inbox.
type InboxRow struct {
	QuestionID string     `json:"question_id"`
	Project    string     `json:"project"`
	Rev        int        `json:"rev,omitempty"`
	Kind       string     `json:"kind"`
	Title      string     `json:"title"`
	Critical   bool       `json:"critical"`
	Status     string     `json:"status"`
	SpecID     string     `json:"spec_id,omitempty"`
	PlanID     string     `json:"plan_id,omitempty"`
	Area       string     `json:"area,omitempty"`
	Tags       []string   `json:"tags,omitempty"`
	AskedAt    time.Time  `json:"asked_at"`
	AnsweredAt *time.Time `json:"answered_at,omitempty"`
}

// Question is GET /v1/questions/{id}: where one question stands and, once
// the owner confirmed it, the answer (contracts/answer.schema.json) and the
// owner's words. Answer is empty while Status is before "confirmed".
type Question struct {
	QuestionID  string          `json:"question_id"`
	Project     string          `json:"project"`
	Rev         int             `json:"rev,omitempty"`
	Kind        string          `json:"kind"`
	Title       string          `json:"title"`
	Critical    bool            `json:"critical"`
	Status      string          `json:"status"`
	SpecID      string          `json:"spec_id,omitempty"`
	PlanID      string          `json:"plan_id,omitempty"`
	Area        string          `json:"area,omitempty"`
	Tags        []string        `json:"tags,omitempty"`
	Question    json.RawMessage `json:"question,omitempty"`
	AskedAt     time.Time       `json:"asked_at"`
	Answer      json.RawMessage `json:"answer,omitempty"`
	Words       string          `json:"words,omitempty"`
	ConfirmedAt *time.Time      `json:"confirmed_at,omitempty"`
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
	Version       string `json:"version"`
	DataDir       string `json:"data_dir"`
	Render        string `json:"render"` // "on", or why rendering is off
	WebDAV        string `json:"webdav"` // the address the readers use, or why it is off
	HTTP          string `json:"http,omitempty"`
	Projects      int    `json:"projects"`
	OpenQuestions int    `json:"open_questions"`
}

// Error is every non-2xx body.
type Error struct {
	Error string `json:"error"`
}

// AnswerField is one structured field of an answer (contracts/answer.schema.json).
type AnswerField struct {
	Kind       string  `json:"kind"`
	Value      any     `json:"value"`
	Confidence float64 `json:"confidence"`
	Confirmed  bool    `json:"confirmed,omitempty"`
	Crop       string  `json:"crop,omitempty"`
}

// ConfirmAnswerRequest is POST /v1/questions/{id}/answer from the browser panel.
type ConfirmAnswerRequest struct {
	QuestionRev int                    `json:"question_rev"`
	Fields      map[string]AnswerField `json:"fields"`
	Words       string                 `json:"words"`
	Actor       string                 `json:"actor,omitempty"`
}

// EventStreamMessage is one SSE payload pushed on GET /v1/events.
type EventStreamMessage struct {
	ID      string    `json:"id"`
	Type    string    `json:"type"`
	Project string    `json:"project"`
	Subject string    `json:"subject"`
	At      time.Time `json:"at"`
}

// SpecTask is one checklist item parsed from a spec's ## Plan section.
type SpecTask struct {
	Index int    `json:"index"`
	Text  string `json:"text"`
	Done  bool   `json:"done"`
}

// SpecSummary is one Kanban card / compact spec list row.
type SpecSummary struct {
	Project       string   `json:"project"`
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Path          string   `json:"path"`
	Step          string   `json:"step"`
	Status        string   `json:"status"`
	Column        string   `json:"column"`
	Level         string   `json:"level,omitempty"`
	Mode          string   `json:"mode,omitempty"`
	Branch        string   `json:"branch,omitempty"`
	Area          string   `json:"area,omitempty"`
	PlanID        string   `json:"plan_id,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	Summary       string   `json:"summary,omitempty"`
	Updated       string   `json:"updated,omitempty"`
	SpecHash      string   `json:"spec_hash"`
	TasksTotal    int      `json:"tasks_total"`
	TasksDone     int      `json:"tasks_done"`
	OpenQuestions int      `json:"open_questions"`
	Archived      bool     `json:"archived,omitempty"`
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
	TasksTotal int    `json:"tasks_total,omitempty"`
	TasksDone  int    `json:"tasks_done,omitempty"`
}

// PlanView is one base plan from docs/plans/*.md with its linked spec queue.
type PlanView struct {
	Project    string     `json:"project"`
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	Path       string     `json:"path"`
	TotalCount int        `json:"total_count"`
	DoneCount  int        `json:"done_count"`
	Items      []PlanItem `json:"items"`
}
