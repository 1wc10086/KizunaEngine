//go:build !linux && !darwin && !freebsd && !dragonfly && !openbsd && !windows

package session

// Zero is the reference result on hosts without a disk capacity provider.
func diskFreeAt(string) uint64 { return 0 }
