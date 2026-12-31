//go:build !windows

package glyph

import (
	"os"
	"path/filepath"
)

// systemFontDirs 返回桌面 Linux/macOS 与 Android 的系统字体目录。
//
// Android：fontdb 上游无 android 分支（空操作），必须显式扫
// /system/fonts 与 /product/fonts（OEM 追加目录）。CJK 落在
// NotoSansCJK-*.ttc / NotoSerifCJK-*.ttc，按扩展名收，TTC 多 face 全入表。
func systemFontDirs() []string {
	dirs := []string{
		"/usr/share/fonts",
		"/usr/local/share/fonts",
		"/System/Library/Fonts",
		"/Library/Fonts",
		"/system/fonts",
		"/product/fonts",
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".fonts"),
			filepath.Join(home, ".local", "share", "fonts"),
			filepath.Join(home, "Library", "Fonts"),
		)
	}
	return dirs
}
