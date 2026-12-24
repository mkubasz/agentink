package recordcheck

import "github.com/mkubasz/agentink/internal/platform/api"

// Command is one result of a gate row: the request body of
// POST /v1/projects/{slug}/specs/{id}/checks/{row}/results.
type Command = api.RecordCheckRequest

// WaiveCommand asks the owner to let the spec go on without a row's result: the
// request body of POST /v1/projects/{slug}/specs/{id}/checks/{row}/waiver.
type WaiveCommand = api.WaiveCheckRequest

// PassCommand is the owner's own result for a row: the request body of
// POST /v1/projects/{slug}/specs/{id}/checks/{row}/pass.
type PassCommand = api.PassCheckRequest
