//go:build !linux

package session

// Unavailable OS-specific status selectors return the PAL fallback value.
// Network status is portable and is handled by the shared adapter.
func platformHostStatus(uint16, int32, string) uint64 { return 0 }
