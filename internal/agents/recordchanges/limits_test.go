package recordchanges_test

import (
	"time"

	"github.com/mkubasz/agentink/internal/agents/recordchanges"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

// The limits of git are for a mission that waits. A test waits for the answer.
func init() {
	recordchanges.LookTimeout, gitrepo.StateTimeout = time.Minute, time.Minute
}
