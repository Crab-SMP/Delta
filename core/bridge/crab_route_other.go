//go:build !linux

package bridge

import "net"

func routeMS(net.Conn) int64 { return 0 }
