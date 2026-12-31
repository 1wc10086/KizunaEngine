//go:build windows

package glyph

import (
	"os"
	"path/filepath"
)

// systemFontDirs 返回 Windows 的系统字体目录（%WINDIR%\Fonts 与用户字体）。
func systemFontDirs() []string {
	dirs := []string{}
	if windir := os.Getenv("WINDIR"); windir != "" {
		dirs = append(dirs, filepath.Join(windir, "Fonts"))
	} else {
		dirs = append(dirs, `C:\Windows\Fonts`)
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		dirs = append(dirs, filepath.Join(local, "Microsoft", "Windows", "Fonts"))
	}
	return dirs
}
