//go:build linux

package format

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func lockProfileFile(file *os.File) error {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EOPNOTSUPP) {
		// Android's emulated shared storage can reject flock while accepting
		// OFD record locks. Like flock, these locks belong to an open file
		// description, so competing handles in the same process still conflict
		// and the kernel releases ownership when the process terminates.
		return lockProfileRecord(file)
	}
	return err
}

func lockProfileRecord(file *os.File) error {
	lock := unix.Flock_t{
		Type:   unix.F_WRLCK,
		Whence: 0, // SEEK_SET: lock the entire file, including future writes.
	}
	return unix.FcntlFlock(file.Fd(), unix.F_OFD_SETLK, &lock)
}
