package cli

import (
	"time"

	"github.com/mkubasz/agentink/internal/cli/hook"
)

// The limit is for an agent that waits. A test waits for the record.
func init() { hook.Deadline = time.Minute }
