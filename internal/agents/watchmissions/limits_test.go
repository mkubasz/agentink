package watchmissions_test

import (
	"time"

	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

// The limit of git is for an end that waits. A test waits for the answer.
func init() { gitrepo.StateTimeout = time.Minute }
