//go:build linux || darwin || freebsd || dragonfly || netbsd || openbsd

package format

import (
	"os"
)

func acquireProfileLock(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0644)
	if err != nil {
		return nil, err
	}
	if err := lockProfileFile(file); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func releaseProfileLock(file *os.File) {
	// Keep the lock inode: deleting it while another process is opening it
	// could permit two processes to lock different inodes for one directory.
	_ = file.Close()
}
