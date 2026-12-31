package rt

import "strconv"

// 图层 ID 路径规范化（对应参考 yu-gfx/src/path.rs）。
//
// 手册 basic/layer.html：
//   - ID 是路径语义：`/`、`.`、`:`（根）、`..` 可用；
//   - 默认根图层组是 `W0`，当前路径初始在其中；
//   - `ID` 末尾 `/` = 图层组（文件夹）。
//
// 引擎证据（会话 F 重新锚定）：`FUN_004141e4` 把「基准路径 + ID」规范化
// （`:` 根、`/` 层级、`.`/`..`、空串），`FUN_00414559` 用 MurmurHash 查层表；
// `FUN_00413dc8` 对 TID/MID 走同一套解析。IDNO 的拼接方式已重新锚定：
// `<ID>.<十进制>`（见 NormalizePath 的锚点；DIV-GFX-027 勘误）。
//
// 规范化结果以 `:/` 开头、无尾部 `/`；组/层的区别由调用方单独记录。

// DEFAULT_BASE 是默认根图层组（手册 basic/layer.html）。
const DEFAULT_BASE = "W0"

// ParsedPath 是解析结果。
type ParsedPath struct {
	// Path 是规范化路径（`:/W0/ABC`）。
	Path LayerID
	// IsDir 表示 ID 末尾 `/`（图层组）。
	IsDir bool
}

// NormalizePath 规范化一个图层 ID。
//
// idno 存在时拼成 `<ID>.<十进制>`——**点分隔**（DIV-GFX-027 勘误，
// 2026-11-03）。证据（0.495 官方处理体，capstone 线性反汇编）：
//
//   - YMV（0x458f51..0x458f96）、YMVEND（0x459ad5..0x459b14）、
//     YMVINFO（0x459c06..0x459c41）三处同型：先把 ID 拷进缓冲，再从
//     常量 0x808354（字节 `2e 00 00 00`，即 `"."`）追加一个点，最后
//     以缓冲 NUL 位置为目标调用 0x46a7c0（__ultoa，基数 10）追加十进制；
//   - CGACT 的同型块 0x42c533..0x42c576（点常量同址）与
//     0x42c735..0x42c77c 亦同。
//
// 早前把 0x42c542..0x42c54c 那段**点追加循环**误读成 itoa 追加，因而
// 去掉了点（旧口径「多了一个点」不成立；语料 0 次使用 IDNO，差异未暴露）。
func NormalizePath(id []byte, idno *int64, trailingSlash bool) ParsedPath {
	// 快速路径：CG/CGEND/CGINFO/SOUND 的 ID 绝大多数是形如 `ABC`、`sp_1_2`
	// 的**单段相对名**（无 IDNO、无 `:`、无 `/`、无 `.`/`..`）。这类输入
	// 规范化后必然等于 `:/W0/<id>`，通用路径要建多份切片。
	//
	// 判定条件与通用路径严格等价：`:` 开头会走绝对分支、含 `/` 会切段、
	// 恰为 `.`/`..` 会被跳过/回退、其余含 `.` 的段原样保留 —— 这里只在
	// 「唯一一段且不等于 `.`/`..`」时命中，结果逐字节相同。
	if idno == nil && !trailingSlash && len(id) > 0 &&
		!(len(id) == 1 && id[0] == '.') &&
		!(len(id) == 2 && id[0] == '.' && id[1] == '.') &&
		!containsByte(id, '/') && id[0] != ':' {
		out := make([]byte, 0, len(id)+5)
		out = append(out, ':', '/', 'W', '0', '/')
		out = append(out, id...)
		return ParsedPath{Path: LayerID(out), IsDir: false}
	}
	bytes := id
	if idno != nil {
		b := make([]byte, 0, len(id)+1+len(strconv.FormatInt(*idno, 10)))
		b = append(b, id...)
		b = append(b, '.')
		b = append(b, strconv.FormatInt(*idno, 10)...)
		bytes = b
	}
	return NormalizePathBytes(bytes, trailingSlash)
}

func containsByte(b []byte, c byte) bool {
	for _, x := range b {
		if x == c {
			return true
		}
	}
	return false
}

// NormalizePathBytes 规范化已拼接 IDNO 的字节串。
func NormalizePathBytes(bytes []byte, trailingSlash bool) ParsedPath {
	isDir := trailingSlash
	rest := bytes
	// 尾部分隔符 = 目录标记（`ABC/`、`:/W3/`）。
	for len(rest) > 0 && rest[len(rest)-1] == '/' {
		isDir = true
		rest = rest[:len(rest)-1]
	}
	absolute := len(rest) > 0 && rest[0] == ':'
	if absolute {
		rest = rest[1:]
		for len(rest) > 0 && rest[0] == '/' {
			rest = rest[1:]
		}
	}

	// segs 是规范化后的段序列；`..` 只弹栈（在根处钳位）。
	var segs [][]byte
	if !absolute {
		segs = append(segs, []byte(DEFAULT_BASE))
	}
	start := 0
	for i := 0; i <= len(rest); i++ {
		if i < len(rest) && rest[i] != '/' {
			continue
		}
		seg := rest[start:i]
		start = i + 1
		if len(seg) == 0 || (len(seg) == 1 && seg[0] == '.') {
			continue
		}
		if len(seg) == 2 && seg[0] == '.' && seg[1] == '.' {
			if len(segs) > 0 {
				segs = segs[:len(segs)-1]
			}
			continue
		}
		segs = append(segs, seg)
	}

	out := make([]byte, 0, len(bytes)+2)
	out = append(out, ':', '/')
	for i, seg := range segs {
		if i > 0 {
			out = append(out, '/')
		}
		out = append(out, seg...)
	}
	return ParsedPath{Path: LayerID(out), IsDir: isDir}
}

// PathParent 返回父路径；根（`:/`）返回 ok=false。
func PathParent(path LayerID) (LayerID, bool) {
	if string(path) == ":/" {
		return nil, false
	}
	pos := -1
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' {
			pos = i
			break
		}
	}
	if pos < 0 {
		return nil, false
	}
	if pos <= 1 {
		return LayerID(":/"), true
	}
	return append(LayerID(nil), path[:pos]...), true
}

// PathDepth 返回路径深度（根 = 0；`:/W0` = 1）。
func PathDepth(path LayerID) int {
	if string(path) == ":/" {
		return 0
	}
	n := 0
	for _, b := range path {
		if b == '/' {
			n++
		}
	}
	return n
}

// PathLeaf 返回路径的最后一段（显示用）。
func PathLeaf(path LayerID) []byte {
	i := -1
	for k := len(path) - 1; k >= 0; k-- {
		if path[k] == '/' {
			i = k
			break
		}
	}
	if i < 0 {
		return path
	}
	return path[i+1:]
}

// PathChild 返回子路径。
func PathChild(parent LayerID, name []byte) LayerID {
	b := append(make([]byte, 0, len(parent)+1+len(name)), parent...)
	if len(b) == 0 || b[len(b)-1] != '/' {
		b = append(b, '/')
	}
	b = append(b, name...)
	return LayerID(b)
}

// PathIsRoot 报告是否为根（`:/`）。
func PathIsRoot(path LayerID) bool { return string(path) == ":/" }
