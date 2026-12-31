// config.toml 解析：移植 rfvp 的 game_config.rs 子集（[game] 段的 hcb/nls 两键，
// 值可引号可裸写、# 注释），外加 Go 侧的路径防穿越（解析本身只回原文，校验在用处）。
package layout

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/fvp/script"
)

// Config 是 [game] 段的两个键（均可缺省）。
type Config struct {
	HCB string
	NLS string // 原文小写化前的字符串，由 script.ParseNLS 校验
}

// loadConfig 读取指定的 config.toml；文件不存在返回零值无错误。
func loadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Config{}, nil
		}
		return Config{}, err
	}
	return ParseConfig(string(data))
}

// ParseConfig 按 Rust parse 语义：未闭合段头/未终止字符串/坏 nls 均报错并指出行号；
// 非 [game] 段与未知键跳过。
func ParseConfig(text string) (Config, error) {
	var cfg Config
	section := ""
	lines := strings.Split(text, "\n")
	for idx, raw := range lines {
		lineNo := idx + 1
		line := strings.TrimSpace(stripTOMLComment(raw))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if !strings.HasSuffix(line, "]") {
				return cfg, fmt.Errorf("line %d: unclosed section header", lineNo)
			}
			section = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		eq := strings.Index(line, "=")
		if eq < 0 {
			return cfg, fmt.Errorf("line %d: expected `key = value`", lineNo)
		}
		key := strings.TrimSpace(line[:eq])
		value, ok := unquoteTOML(strings.TrimSpace(line[eq+1:]))
		if !ok {
			return cfg, fmt.Errorf("line %d: unterminated string", lineNo)
		}
		if section != "game" {
			continue
		}
		switch key {
		case "hcb":
			if value == "" {
				return cfg, fmt.Errorf("line %d: `hcb` is empty", lineNo)
			}
			cfg.HCB = value
		case "nls":
			if _, err := script.ParseNLS(value); err != nil {
				return cfg, fmt.Errorf("line %d: %v", lineNo, err)
			}
			cfg.NLS = value
		}
	}
	return cfg, nil
}

// stripTOMLComment 去掉不在字符串内的 # 后半段（Rust strip_comment 同义）。
func stripTOMLComment(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote == 0 {
			if c == '"' || c == '\'' {
				quote = c
			} else if c == '#' {
				return line[:i]
			}
		} else if c == quote {
			quote = 0
		}
	}
	return line
}

// unquoteTOML 去成对引号；半截引号视为未终止。
func unquoteTOML(v string) (string, bool) {
	if len(v) >= 1 && (v[0] == '"' || v[0] == '\'') {
		q := v[0]
		if len(v) < 2 || v[len(v)-1] != q {
			return "", false
		}
		return v[1 : len(v)-1], true
	}
	return v, true
}

// resolveInDir 把相对路径解析进 dir 内：绝对路径与任何 ".." 逃逸都拒绝（防穿越）。
// hcb 名大小写敏感地按原样拼接；存在性由调用方查。
func resolveInDir(dir, rel string) (string, bool) {
	rel = strings.ReplaceAll(rel, "\\", "/")
	if rel == "" || !filepath.IsLocal(filepath.FromSlash(rel)) || strings.Contains(rel, ":") {
		return "", false
	}
	return filepath.Join(dir, filepath.FromSlash(rel)), true
}
