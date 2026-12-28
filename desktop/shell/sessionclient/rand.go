package sessionclient

import "math/rand/v2"

// randFloat is the default jitter: it spreads reconnects, it protects nothing.
func randFloat() float64 {
	return rand.Float64() //nolint:gosec // jitter is not a secret
}
