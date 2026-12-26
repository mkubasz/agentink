package api

import (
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
