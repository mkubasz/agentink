package acceptplan

import "github.com/mkubasz/agentink/internal/platform/api"

// Command asks to accept the plan of a spec as the checkout in Folder has it.
type Command = api.AcceptPlanRequest

// Ready asks whether a spec, as the checkout in Folder has it, may move.
type Ready = api.ReadyRequest
