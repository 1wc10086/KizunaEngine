//go:build !(linux || darwin || freebsd || dragonfly || netbsd || openbsd || windows)

package format

import "os"

// Platforms without a native lock implementation retain exclusive creation.
func acquireProfileLock(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0644)
}

func releaseProfileLock(file *os.File) {
	_ = file.Close()
	_ = os.Remove(file.Name())
}
