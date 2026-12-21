//go:build !darwin && !linux

package hostd

// peerPID is unknown here: no hook names the agent's program.
func peerPID(uintptr) int { return 0 }
