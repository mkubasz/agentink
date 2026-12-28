package migrate

import "time"

// Write and MarkMoved expose the journal's writers to the tests of this package.
func (j *Journal) Write(dataDir string, now time.Time) error { return j.write(dataDir, now) }

// MarkMoved records a renamed item.
func (j *Journal) MarkMoved(name string) { j.markMoved(name) }
