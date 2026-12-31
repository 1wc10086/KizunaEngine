package game

import (
	"os"
	"path/filepath"
	"strings"
)

// ConfigPath 返回实际配置文件路径。DOS 文件名不区分大小写，
// Android/Linux 上必须保留目录中真实的拼写。
func ConfigPath(dir string) (string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.EqualFold(entry.Name(), "UK2.CFG") {
			return filepath.Join(dir, entry.Name()), true
		}
	}
	return "", false
}

// FindGameDir 统一游戏库与运行时的资源根定位。优先检查根目录，
// 再检查安装器布局和一级子目录（例如 DOS 发行包的 SK）。
func FindGameDir(dir string) (string, bool) {
	for _, candidate := range []string{dir, filepath.Join(dir, "setupdata", "gamedata")} {
		if _, ok := ConfigPath(candidate); ok {
			return candidate, true
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			candidate := filepath.Join(dir, entry.Name())
			if _, ok := ConfigPath(candidate); ok {
				return candidate, true
			}
		}
	}
	return "", false
}
