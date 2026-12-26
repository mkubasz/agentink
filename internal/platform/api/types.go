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
