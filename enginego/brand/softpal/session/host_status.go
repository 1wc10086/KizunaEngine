package session

import (
	"net"
	"runtime"
)

func hostTouchAvailable() bool {
	return runtime.GOOS == "android" || runtime.GOOS == "ios"
}

func (s *Session) hostStatus(index uint16, selector int32) uint64 {
	if index != 88 {
		return platformHostStatus(index, selector, s.root)
	}
	// PAL inspects local interfaces only. A mixture of LAN and WAN flags
	// is an unknown status to the wrapper.
	interfaces, err := net.Interfaces()
	if err != nil {
		return 0
	}
	var flags uint64
	for _, link := range interfaces {
		const active = net.FlagUp | net.FlagRunning
		if link.Flags&active != active || link.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := link.Addrs()
		if err != nil || len(addrs) == 0 {
			continue
		}
		if link.Flags&net.FlagPointToPoint != 0 {
			flags |= 2
		} else {
			flags |= 1
		}
	}
	if flags == 3 {
		return 0
	}
	return flags
}
