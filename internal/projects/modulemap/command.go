package modulemap

import "github.com/mkubasz/agentink/internal/platform/api"

// Command is one save of a project's module map: the request body of
// PUT /v1/projects/{slug}/modules.
type Command = api.SetProjectModulesRequest
