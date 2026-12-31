package session

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

func diskFreeAt(saveDir string) uint64 {
	for _, path := range [...]string{saveDir, filepath.Dir(saveDir)} {
		name, err := windows.UTF16PtrFromString(path)
		if err != nil {
			continue
		}
		var free uint64
		if err := windows.GetDiskFreeSpaceEx(name, &free, nil, nil); err == nil {
			return free
		}
	}
	return 0
}
