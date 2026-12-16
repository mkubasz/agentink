package registerspec

import "github.com/mkubasz/agentink/internal/platform/api"

// Command registers one spec file: the body of POST /v1/projects/{slug}/specs.
type Command = api.RegisterSpecRequest
