// Package vfs 是 yuris 的数据源抽象与路径归一（对应参考实现的 yu-vfs）。
//
// 契约：散盘目录、`.ypf` 封包、内存夹具在 DataSource 之上是同一个程序；
// 路径归一只在 LookupKey 构造时做一次（**逐字节**分隔符统一 + 多字节整对
// ASCII 折叠）；数据只读，写存档走独立 SaveDir（不在本包范围）。
package vfs

import (
	"strings"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// LookupKey 是归一后的字节查找键。空键表示挂载根。
type LookupKey struct {
	// raw 是归一后的字节；不导出，避免调用方绕过归一直接构造。
	raw []byte
}

// Root 是根键（空路径）。
func Root() LookupKey { return LookupKey{} }

// NewLookupKey 从原始路径字节构造。空路径、纯分隔符都归一为根。
func NewLookupKey(raw []byte, codec format.Codec) (LookupKey, diag.Diag) {
	components, d := splitComponents(raw, codec)
	if d.Code != "" {
		return LookupKey{}, d
	}
	var out []byte
	for i, component := range components {
		if i > 0 {
			out = append(out, '/')
		}
		out = append(out, normalizeComponent(component, codec)...)
	}
	return LookupKey{raw: out}, diag.Diag{}
}

// AsBytes 返回归一后的字节。
func (k LookupKey) AsBytes() []byte { return k.raw }

// IsRoot 报告是否根键。
func (k LookupKey) IsRoot() bool { return len(k.raw) == 0 }

// Components 返回归一后的组件切片（根返回空表）。
func (k LookupKey) Components() [][]byte {
	if len(k.raw) == 0 {
		return nil
	}
	parts := strings.Split(string(k.raw), "/")
	out := make([][]byte, len(parts))
	for i, p := range parts {
		out[i] = []byte(p)
	}
	return out
}

// Parent 返回父路径。根没有父（返回零值与 false）；顶层组件的父是根。
func (k LookupKey) Parent() (LookupKey, bool) {
	if len(k.raw) == 0 {
		return LookupKey{}, false
	}
	i := strings.LastIndexByte(string(k.raw), '/')
	if i < 0 {
		return LookupKey{}, true
	}
	return LookupKey{raw: k.raw[:i]}, true
}

// FileName 返回最后一个组件（根返回零值与 false）。
func (k LookupKey) FileName() ([]byte, bool) {
	if len(k.raw) == 0 {
		return nil, false
	}
	i := strings.LastIndexByte(string(k.raw), '/')
	if i < 0 {
		return k.raw, true
	}
	return k.raw[i+1:], true
}

// Display 是诊断/测试用的可读形式。
func (k LookupKey) Display() string { return string(k.raw) }

// splitComponents 把原始路径**逐字节**切成组件。空组件被折叠。
//
// 官方引擎对路径只做逐字节比较，没有"前导字节表"概念（参考 key.rs
// splitComponents 注释：2026-11-29 证据修正）。旧实现按码表跳双字节，
// 遇到包内文件名是 GBK 编码而查找用 CP932 码表的工程时，GBK 尾字节
// 0xE5 会把后面的 `\` 当尾字节吞掉，而查询侧用 `/` 时被吞的是 `/`，
// 两边归一结果不一致 ⇒ 资源全部查不到。反过来，CP932 文件名里尾字节
// 恰好是 0x5C 的多字节字符在官方也只是字节 0x5C，与分隔符没有区别；
// 逐字节统一对条目名和查询两侧自洽。
//
// codec 只为调用面稳定保留；切分本身不查码表（大小写折叠仍按码表，
// 见 normalizeComponent）。
func splitComponents(raw []byte, codec format.Codec) ([][]byte, diag.Diag) {
	_ = codec
	var out [][]byte
	var current []byte
	flush := func() (diag.Diag, bool) {
		if len(current) == 0 {
			return diag.Diag{}, false
		}
		switch string(current) {
		case ".":
			// 当前目录：词法上不改变路径。
		case "..":
			// 父目录：弹出上一个组件；栈空 ⇒ 已经越过挂载根。
			if len(out) == 0 {
				return pathError(raw, "`..` escapes the mount root after lexical normalization"), true
			}
			out = out[:len(out)-1]
		default:
			out = append(out, append([]byte(nil), current...))
		}
		current = current[:0]
		return diag.Diag{}, false
	}
	i := 0
	for i < len(raw) {
		b := raw[i]
		if b == 0 {
			return nil, pathError(raw, "NUL byte in lookup key")
		}
		if b == '\\' || b == '/' {
			if d, bad := flush(); bad {
				return nil, d
			}
			i++
			continue
		}
		current = append(current, b)
		i++
	}
	if d, bad := flush(); bad {
		return nil, d
	}
	return out, diag.Diag{}
}

// normalizeComponent 归一单个组件：多字节整对跳过，其余 ASCII A–Z 折叠。
//
// 切分不查码表（见 splitComponents），但大小写折叠仍按码表跳双字节：
// GBK 的 `D5 5A`（「語」）尾字节是 ASCII `Z`，整对语义下不能折成 `z`，
// 否则会与另一个尾字节为 `7A` 的不同字符撞键。条目名与查询两侧用同一
// 码表，折叠结果自洽。
func normalizeComponent(raw []byte, codec format.Codec) []byte {
	out := make([]byte, 0, len(raw))
	i := 0
	for i < len(raw) {
		b := raw[i]
		if b >= 0x80 && codec.IsLead(b) && i+1 < len(raw) {
			out = append(out, b, raw[i+1])
			i += 2
		} else {
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			out = append(out, b)
			i++
		}
	}
	return out
}

func pathError(raw []byte, detail string) diag.Diag {
	return diag.AtData(diag.Recoverable(diag.CodeVfsPath, diag.BoundaryData), string(raw), 0, "%s", detail)
}
