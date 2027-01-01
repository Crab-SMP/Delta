//go:build linux

package bridge

import (
	"net"
	"syscall"

	"golang.org/x/sys/unix"
)

// routeMS is the shortest round trip the kernel has seen on a connection: to the player, or only to the proxy when they
// come through that.
func routeMS(c net.Conn) int64 {
	s, ok := c.(syscall.Conn)
	if !ok {
		return 0
	}
	raw, err := s.SyscallConn()
	if err != nil {
		return 0
	}
	var us uint32
	_ = raw.Control(func(fd uintptr) {
		if i, err := unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO); err == nil {
			us = i.Min_rtt
		}
	})
	if us == 0 || us == 1<<32-1 {
		return 0
	}
	return int64(us+500) / 1000
}
