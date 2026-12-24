package recordcheck

import "github.com/mkubasz/agentink/internal/platform/api"

// Command is one result of a gate row: the request body of
// POST /v1/projects/{slug}/specs/{id}/checks/{row}/results.
type Command = api.RecordCheckRequest
