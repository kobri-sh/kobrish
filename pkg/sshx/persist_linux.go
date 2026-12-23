//go:build linux && !android

package sshx

import (
	"net"

	"golang.org/x/sys/unix"
)

// persist has TCP look for the server at least every 10 s after an outage rather
// than every two minutes (Linux 6.15+), and go on for 15 minutes, which that
// would shorten. Best effort.
func persist(c net.Conn) {
	tc, ok := c.(*net.TCPConn)
	if !ok {
		return
	}
	raw, err := tc.SyscallConn()
	if err != nil {
		return
	}
	raw.Control(func(fd uintptr) {
		const tcpRTOMaxMS = 44
		if unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT, 15*60*1000) == nil {
			unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, tcpRTOMaxMS, 10*1000)
		}
	})
}
