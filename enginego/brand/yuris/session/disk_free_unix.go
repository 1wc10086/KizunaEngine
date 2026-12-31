//go:build linux || darwin || freebsd || dragonfly || openbsd

package session

import (
	"math/bits"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// The first save may be made before its directory exists. Query the game root
// in that case; the VM only receives the result, not a platform filesystem API.
func diskFreeAt(saveDir string) uint64 {
	for _, path := range [...]string{saveDir, filepath.Dir(saveDir)} {
		var fs unix.Statfs_t
		if err := unix.Statfs(path, &fs); err == nil && fs.Bsize > 0 {
			hi, lo := bits.Mul64(uint64(fs.Bavail), uint64(fs.Bsize))
			if hi == 0 {
				return lo
			}
			return 0
		}
	}
	return 0
}
