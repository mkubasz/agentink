package hook

import "time"

// The limit is for an agent that waits. A test waits for the record.
func init() { Deadline = time.Minute }
