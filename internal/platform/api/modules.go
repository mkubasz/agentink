package api

import "time"

// ModuleDependency points a module at a path in another registered project
// (INK-17).
type ModuleDependency struct {
	Project string `json:"project"`
	Path    string `json:"path"`
	Note    string `json:"note,omitempty"`
}

// ProjectModule is one path the owner marked in a project's module map. The
// path is a file or a directory relative to the project, matched by whole
// segments. Importance "high" is what the panel calls a critical module.
type ProjectModule struct {
	Path         string             `json:"path"`
	Name         string             `json:"name"`
	Importance   string             `json:"importance"`
	Priority     string             `json:"priority"`
	Note         string             `json:"note,omitempty"`
	Dependencies []ModuleDependency `json:"dependencies,omitempty"`
}

// ProjectModules is a project's module map. Revision 0 is a project whose map
// was never saved.
type ProjectModules struct {
	Project       string          `json:"project"`
	Revision      int             `json:"revision"`
	ProductionRef string          `json:"production_ref"`
	Modules       []ProjectModule `json:"modules"`
	UpdatedAt     *time.Time      `json:"updated_at,omitempty"`
}

// ProjectModulesResponse is GET and PUT /v1/projects/{slug}/modules: the map
// and the paths that do not exist now, of its modules in the project folder and
// of their dependencies in the other projects' folders.
type ProjectModulesResponse struct {
	ProjectModules

	MissingPaths        []string           `json:"missing_paths,omitempty"`
	MissingDependencies []ModuleDependency `json:"missing_dependencies,omitempty"`
}

// SetProjectModulesRequest is PUT /v1/projects/{slug}/modules: the whole map,
// and the revision the edit started from.
type SetProjectModulesRequest struct {
	Revision      int             `json:"revision"`
	ProductionRef string          `json:"production_ref"`
	Modules       []ProjectModule `json:"modules"`
}

// Why ShippedModulesResponse has no full list.
const (
	// ShippedNoCritical is a map without a critical module.
	ShippedNoCritical = "no_critical"
	// ShippedNotGit is a project folder outside any git repository.
	ShippedNotGit = "not_git"
	// ShippedNoRef is a production ref this machine does not have.
	ShippedNoRef = "no_ref"
	// ShippedSlow is a history git did not read through in time.
	ShippedSlow = "slow"
)

// ShippedCommit is one commit of the production ref that touched critical
// modules, with their names.
type ShippedCommit struct {
	Hash    string    `json:"hash"`
	At      time.Time `json:"at"`
	Title   string    `json:"title"`
	Modules []string  `json:"modules"`
}

// ShippedModulesResponse is GET /v1/projects/{slug}/modules/shipped (INK-17):
// the newest commits first, as the ref stands on this machine. RefMovedAt is
// when it last moved here, and absent when git did not record it.
type ShippedModulesResponse struct {
	ProductionRef string          `json:"production_ref"`
	RefCommit     string          `json:"ref_commit,omitempty"`
	RefCommitAt   *time.Time      `json:"ref_commit_at,omitempty"`
	RefMovedAt    *time.Time      `json:"ref_moved_at,omitempty"`
	Commits       []ShippedCommit `json:"commits"`
	Truncated     bool            `json:"truncated,omitempty"`
	Problem       string          `json:"problem,omitempty"`
}
