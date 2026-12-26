package daemon

import "syscall"

// peerPID is the process on the other end of a unix socket.
func peerPID(fd uintptr) int {
	cred, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	if err != nil {
		return 0
	}

	return int(cred.Pid)
}
