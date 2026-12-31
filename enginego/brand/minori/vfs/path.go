package vfs

import (
	"fmt"
	"path/filepath"
	"strings"
)

// asciiLower 只折叠 ASCII 大写字母，对应 Rust 的 to_ascii_lowercase。
//
// 不能直接用 strings.ToLower：PAZ 条目名可能是 CP932/GBK，
// Unicode 折叠会改变非 ASCII 字符，破坏与原始索引的大小写匹配。
func asciiLower(s string) string {
	changed := false
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c - 'A' + 'a'
			changed = true
		}
	}
	if !changed {
		return s
	}
	return string(b)
}

// CanonicalResourceName 规范化资源路径：反斜杠等同斜杠，去掉空段与 "."，
// 逐段做 ASCII 小写折叠。
//
// 返回 false 表示路径为空或含 ".."、":"、NUL。拒绝 ".." 是为了保证
// 资源名永远不能越过游戏目录；":" 用于挡住 Windows 盘符与备用数据流。
func CanonicalResourceName(name string) (string, bool) {
	name = strings.ReplaceAll(name, "\\", "/")
	parts := make([]string, 0, 8)
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." {
			continue
		}
		if part == ".." || strings.ContainsAny(part, ":\x00") {
			return "", false
		}
		parts = append(parts, asciiLower(part))
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "/"), true
}

// canonicalRelativePath 规范化 override 目录里的相对路径。
//
// 与资源名不同，这里拒绝 "." 与 ".." 组件而不是丢弃：override 目录来自外部输入，
// 任何可疑路径都应当直接报错，而不是被悄悄改写。
func canonicalRelativePath(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("override 路径非法: %q", path)
	}
	if filepath.IsAbs(path) || strings.HasPrefix(path, "/") {
		return "", fmt.Errorf("override 路径非法: %s", path)
	}
	parts := make([]string, 0, 8)
	for _, part := range strings.Split(strings.ReplaceAll(path, "\\", "/"), "/") {
		if part == "" {
			continue
		}
		if part == "." || part == ".." {
			return "", fmt.Errorf("override 路径非法: %s", path)
		}
		if strings.ContainsAny(part, ":\x00") {
			return "", fmt.Errorf("override 路径包含非法字符: %s", path)
		}
		parts = append(parts, asciiLower(part))
	}
	if len(parts) == 0 {
		return "", fmt.Errorf("override 路径非法: %q", path)
	}
	return strings.Join(parts, "/"), nil
}

// SqzFrameKey 返回 SQZ 单帧在图片缓存里的键。
//
// 保留资源后缀：渲染器靠 *_ad/_ml/_sc 后缀选择混合模式，
// 帧缓存键必须与原始名字得到同样的混合模式。
func SqzFrameKey(name string, frame int) (string, bool) {
	canonical, ok := CanonicalResourceName(name)
	if !ok {
		return "", false
	}
	var stem string
	switch {
	case strings.HasSuffix(canonical, ".sqz"):
		stem = canonical[:len(canonical)-len(".sqz")]
	case strings.HasSuffix(canonical, ".png"):
		stem = canonical[:len(canonical)-len(".png")]
	default:
		return "", false
	}
	return fmt.Sprintf("~sqz/%d/%s.png", frame, stem), true
}
