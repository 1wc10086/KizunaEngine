// 文件路径解析与大小写不敏感查找：filecheck.c 的移植。
//
// System3.x 的脚本里写的是 Windows 风格的文件名（大小写随意、可能不带目录），
// 而 Android 共享存储区分大小写，所以要像上游一样在存档目录/当前目录里做
// 大小写不敏感匹配。
package engine

import (
	"os"
	"path/filepath"
	"strings"
)

// fcInit 对应 fc_init：建立存档目录并记住它。
func (e *Engine) fcInit(name string) {
	_ = os.MkdirAll(name, 0o755)
	e.SavePath = name
}

// fcSearch 对应上游 static fc_search：
// 不含 '/' 时在 dir 里大小写不敏感匹配；含 '/' 时做精确存在检查。
func fcSearch(fname, dir string) string {
	if !strings.Contains(fname, "/") {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return ""
		}
		for _, entry := range entries {
			if strings.EqualFold(fname, entry.Name()) {
				return filepath.Join(dir, entry.Name())
			}
		}
		return ""
	}
	full := filepath.Join(dir, filepath.FromSlash(fname))
	if _, err := os.Stat(full); err == nil {
		return full
	}
	return ""
}

// fcGetPath 对应 fc_get_path：找到真实大小写，找不到就返回约定路径。
func (e *Engine) fcGetPath(fname string) string {
	if p := fcSearch(fname, e.SavePath); p != "" {
		return p
	}
	return filepath.Join(e.SavePath, filepath.FromSlash(fname))
}

// fcExists 对应 fc_exists。
func (e *Engine) fcExists(fname string) bool {
	_, err := os.Stat(e.fcGetPath(fname))
	return err == nil
}

// fcOpen 对应 fc_open：读时先找存档目录再找当前目录；写时自动建父目录。
func (e *Engine) fcOpen(fname string, typ byte) *os.File {
	full := fcSearch(fname, e.SavePath)
	if full == "" {
		if typ == 'r' {
			full = fcSearch(fname, e.GameDir)
			if full == "" {
				return nil
			}
		} else {
			full = filepath.Join(e.SavePath, filepath.FromSlash(fname))
		}
	}
	flag := os.O_RDONLY
	if typ == 'w' {
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		flag = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	fp, err := os.OpenFile(full, flag, 0o644)
	if err != nil {
		return nil
	}
	return fp
}

// fcBackupOldfile 对应 fc_backup_oldfile：覆盖前把旧文件改名成 ".<old>"。
func fcBackupOldfile(filename string) {
	if filename == "" {
		return
	}
	_ = os.Rename(filename, filename+".")
}

// mkdirP 对应 mkdir_p：逐级创建目录。
func mkdirP(path string) int {
	if err := os.MkdirAll(path, 0o755); err != nil {
		return -1
	}
	return 0
}
