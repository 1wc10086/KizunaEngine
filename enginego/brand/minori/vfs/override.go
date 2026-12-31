package vfs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// OverrideMount 是游戏目录里的 override 覆盖层。
//
// 所有键都经过 canonicalRelativePath：ASCII 小写、"/" 分隔。
// 符号链接一律忽略，避免覆盖层把读取引到游戏目录之外。
type OverrideMount struct {
	files map[string]string
}

// OpenOverride 递归扫描 override 目录并建立索引。
func OpenOverride(root string) (*OverrideMount, error) {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("override 目录不存在: %s", root)
	}
	if err := validateOverrideConfig(root); err != nil {
		return nil, err
	}
	mount := &OverrideMount{files: make(map[string]string)}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		key, err := canonicalRelativePath(relative)
		if err != nil {
			return err
		}
		if previous, exists := mount.files[key]; exists {
			return fmt.Errorf("override 大小写折叠后重名 %s: %s / %s", key, previous, relative)
		}
		mount.files[key] = path
		return nil
	})
	if err != nil {
		return nil, err
	}
	return mount, nil
}

// validateOverrideConfig 校验可选的 override.toml。
//
// 只认两个字段：format_version 必须为 1，script_encoding 必须是 UTF-8。
// 读不到文件时保持与 Rust 参考一致：直接忽略，不阻止启动。
func validateOverrideConfig(root string) error {
	text, err := os.ReadFile(filepath.Join(root, "override.toml"))
	if err != nil || !utf8.Valid(text) {
		return nil
	}
	for _, raw := range strings.Split(string(text), "\n") {
		line := raw
		if hash := strings.IndexByte(line, '#'); hash >= 0 {
			line = line[:hash]
		}
		line = strings.TrimSpace(line)
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), "\"'")
		switch key {
		case "format_version":
			if value != "1" {
				return fmt.Errorf("不支持的 override format_version=%s", value)
			}
		case "script_encoding":
			if !strings.EqualFold(value, "utf-8") {
				return fmt.Errorf("override 脚本目前只支持 UTF-8，不支持 %s", value)
			}
		}
	}
	return nil
}

// Path 按组名与资源名查找文件。
func (m *OverrideMount) Path(group, name string) (string, bool) {
	if m == nil {
		return "", false
	}
	canonical, ok := CanonicalResourceName(name)
	if !ok {
		return "", false
	}
	path, ok := m.files[group+"/"+canonical]
	return path, ok
}

// PathByKey 按已规范化的完整键查找（键再做一次 ASCII 小写折叠）。
func (m *OverrideMount) PathByKey(key string) (string, bool) {
	if m == nil {
		return "", false
	}
	path, ok := m.files[asciiLower(key)]
	return path, ok
}

// Read 读取一个覆盖文件；读取失败按不存在处理。
func (m *OverrideMount) Read(group, name string) ([]byte, bool) {
	path, ok := m.Path(group, name)
	if !ok {
		return nil, false
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return bytes, true
}

// Contains 报告覆盖层里是否有这个资源。
func (m *OverrideMount) Contains(group, name string) bool {
	_, ok := m.Path(group, name)
	return ok
}

// HasPrefix 报告是否有键以 prefix 开头（例如 "scr/"）。
func (m *OverrideMount) HasPrefix(prefix string) bool {
	if m == nil {
		return false
	}
	for key := range m.files {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

// Len 返回覆盖文件数。
func (m *OverrideMount) Len() int {
	if m == nil {
		return 0
	}
	return len(m.files)
}
