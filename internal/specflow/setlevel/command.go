package setlevel

import "github.com/mkubasz/agentink/internal/platform/api"

// Command is one level change: the request body of
// POST /v1/projects/{slug}/specs/{id}/level.
type Command = api.SetSpecLevelRequest
