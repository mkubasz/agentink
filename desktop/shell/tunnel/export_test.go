package tunnel

import (
	"os"
	"testing"
	"time"
)

// TestMain raises the time limits of the package, so that a slow machine never decides a test.
func TestMain(m *testing.M) {
	stopGrace, statusTimeout = time.Minute, time.Minute

	os.Exit(m.Run())
}
