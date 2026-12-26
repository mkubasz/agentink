package daemon

import "syscall"

// solLocal and localPeerPID are SOL_LOCAL and LOCAL_PEERPID of <sys/un.h>.
const (
	solLocal     = 0
	localPeerPID = 0x002
)

// peerPID is the process on the other end of a unix socket.
func peerPID(fd uintptr) int {
	pid, err := syscall.GetsockoptInt(int(fd), solLocal, localPeerPID)
	if err != nil {
		return 0
	}

	return pid
}
