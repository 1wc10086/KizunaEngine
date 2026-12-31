//go:build linux

package session

import (
	"math/bits"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func platformHostStatus(index uint16, selector int32, root string) uint64 {
	switch index {
	case 97:
		return linuxMemoryStatus(selector)
	case 98:
		if selector < 0 || selector > 2 {
			return 0
		}
		var stats unix.Statfs_t
		if unix.Statfs(root, &stats) != nil {
			return 0
		}
		blockSize := stats.Frsize
		if blockSize <= 0 {
			blockSize = stats.Bsize
		}
		blocks := [...]uint64{uint64(stats.Bavail), uint64(stats.Blocks), uint64(stats.Bfree)}
		high, low := bits.Mul64(blocks[selector], uint64(blockSize))
		if high == 0 {
			return low
		}
	case 99:
		if selector == 5 {
			selector = 1
		}
		if selector < 0 || selector > 2 {
			return 0
		}
		release, err := os.ReadFile("/proc/sys/kernel/osrelease")
		if err != nil {
			return 0
		}
		parts := strings.Split(string(release), ".")
		if int(selector) < len(parts) {
			digits := parts[selector]
			if end := strings.IndexFunc(digits, func(r rune) bool { return r < '0' || r > '9' }); end >= 0 {
				digits = digits[:end]
			}
			value, _ := strconv.ParseUint(digits, 10, 32)
			return value
		}
	}
	return 0
}

func linuxMemoryStatus(selector int32) uint64 {
	// The VM shifts selector zero's percentage by twenty, so it always
	// reads as zero regardless of available memory.
	if selector < 1 || selector > 4 {
		return 0
	}
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	name := [...]string{"", "MemTotal", "MemAvailable", "CommitLimit", "CommitLimit"}[selector]
	value := procMemoryBytes(string(data), name)
	if selector == 4 {
		value -= min(value, procMemoryBytes(string(data), "Committed_AS"))
	}
	return value
}

func procMemoryBytes(info, name string) uint64 {
	for line := range strings.SplitSeq(info, "\n") {
		key, raw, ok := strings.Cut(line, ":")
		if !ok || key != name {
			continue
		}
		fields := strings.Fields(raw)
		if len(fields) == 2 && fields[1] == "kB" {
			value, err := strconv.ParseUint(fields[0], 10, 54)
			if err == nil {
				return value << 10
			}
		}
		break
	}
	return 0
}
