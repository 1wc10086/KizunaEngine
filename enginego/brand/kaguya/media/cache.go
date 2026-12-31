// Package media shares the host audio cache between the two Kaguya runtimes.
package media

import (
	"os"
	"path/filepath"

	"kizuna/enginego/core"
)

// AudioDir keeps decoded files in the same installation namespace as
// engine.log. Standalone callers without Flutter still need an absolute
// private path so that a failed lookup never writes into the working directory.
func AudioDir(cacheRoot, gameDir string) string {
	if cacheRoot == "" {
		dir, err := os.UserCacheDir()
		if err != nil || !filepath.IsAbs(dir) {
			return ""
		}
		cacheRoot = filepath.Join(dir, "kizuna")
	}
	dir := core.GameCacheDir(cacheRoot, gameDir)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "kaguya", "audio")
}
