package format

import (
	"kizuna/enginego/brand/yuris/diag"
)

// yst_list.ybn（魔数 YSTL）脚本清单：记录下标 → 源脚本名 + 统计。
//
// 两个记录尾布局，由**结构闭合**判定：
//   - Old16：filetime(8) + var_count(4) + label_count(4)（16 字节尾）。
//   - New20：同上再追加 text_count(4)（20 字节尾）。
//
// 工具对版本阈值互相矛盾，而真包 v474 实际是 Old16 —— 所以版本只记录，
// 布局由"条数走完 + 恰好闭合"裁决。
//
//	+0x00 char[4] "YSTL"
//	+0x04 u32     版本（诊断字段；不参与布局选择）
//	+0x08 u32     条数
//	+0x0C 记录[条数]:
//	        u32  index      脚本槽位号 = yst%05d 的编号
//	        u32  name_len
//	        u8[] name       源脚本相对路径（CP932 字节）
//	        u32  filetime_high
//	        u32  filetime_low
//	        u32  var_count
//	        u32  label_count
//	        [u32 text_count]  仅 New20

// YstlLayout 是 YSTL 记录尾布局。
type YstlLayout int

const (
	YstlOld16 YstlLayout = iota
	YstlNew20
)

func (l YstlLayout) String() string {
	if l == YstlOld16 {
		return "old16"
	}
	return "new20"
}

func (l YstlLayout) tailLen() int {
	if l == YstlOld16 {
		return 0x10
	}
	return 0x14
}

// Entry 是一条脚本清单记录。
type Entry struct {
	Index      uint32
	Name       []byte
	FileTime   uint64
	VarCount   uint32
	LabelCount uint32
	TextCount  uint32
}

// HasScript 报告是否存在对应的 yst%05d.ybn（无哨兵值即视为有）。
func (e Entry) HasScript() bool {
	return e.VarCount != ^uint32(0) && e.LabelCount != ^uint32(0)
}

// ScriptList 是已解码的脚本清单。
type ScriptList struct {
	Version uint32
	Layout  YstlLayout
	Entries []Entry
}

// ParseScriptList 解码 yst_list.ybn 字节。
func ParseScriptList(buf []byte, origin string) (ScriptList, diag.Diag) {
	var out ScriptList
	header, d := ReadHeader(buf, origin, [4]byte{'Y', 'S', 'T', 'L'})
	if d.Code != "" {
		return out, d
	}
	out.Version = header.Version
	// 条数是 u32，按 **uint64** 循环：u32→int 在 32 位目标上是负数，`i<count`
	// 会整体跳过，于是"4 亿条 + 全零尾部"的文件会被当成合法的空清单接受。
	// 参考实现按 usize 计数，第一条记录就越界失败（fmt.truncated）。
	count := uint64(header.Word08)
	var firstErr diag.Diag
	// 候选顺序 New20 → Old16（与参考实现一致；裁决看闭合，不看顺序）。
	for _, layout := range []YstlLayout{YstlNew20, YstlOld16} {
		entries, consumed, d := parseYstlRecords(buf, count, origin, layout)
		if d.Code == "" && IsZeroTail(buf, consumed) {
			out.Layout = layout
			out.Entries = entries
			return out, diag.Diag{}
		}
		if firstErr.Code == "" {
			if d.Code != "" {
				firstErr = d
			} else {
				firstErr = diag.AtData(diag.Fatal(diag.CodeYstlField, diag.BoundaryFormat), origin, consumed,
					"%s 布局走完 %d 条后仍有 %d 字节非零尾部", layout, count, len(buf)-consumed)
			}
		}
	}
	if firstErr.Code == "" {
		firstErr = diag.AtData(diag.Fatal(diag.CodeYstlField, diag.BoundaryFormat), origin, 0x0C,
			"yst_list.ybn 无任何结构闭合的记录尾布局")
	}
	return out, firstErr
}

func parseYstlRecords(buf []byte, count uint64, origin string, layout YstlLayout) ([]Entry, int, diag.Diag) {
	tailLen := layout.tailLen()
	at := 0x0C
	capacity := capacityHint(count, 4096)
	entries := make([]Entry, 0, capacity)
	for i := uint64(0); i < count; i++ {
		recEnd, d := CheckedAt(at, 8, origin)
		if d.Code != "" {
			return nil, 0, d
		}
		if recEnd > len(buf) {
			return nil, 0, Truncated(origin, recEnd, len(buf), "YSTL 记录头")
		}
		index := U32At(buf, at)
		nameLen := U32At(buf, at+4)
		nameAt := at + 8
		// name_len 是 u32：用 uint64 求 tailAt，避免 u32→int 在 32 位目标上变负
		// 数后让下面的"记录尾越界"检查恒假（随后切片 panic）。Rust 的
		// `name_at.checked_add(name_len)` 后紧跟 `end > buf.len()`，实际观测到的
		// 失败形态就是 fmt.truncated("YSTL 记录尾")，这里保持同一最终诊断。
		tailAtU64 := uint64(nameAt) + uint64(nameLen)
		endU64 := tailAtU64 + uint64(tailLen)
		if endU64 > uint64(len(buf)) {
			return nil, 0, truncated64(origin, endU64, len(buf), "YSTL 记录尾")
		}
		tailAt, end := int(tailAtU64), int(endU64)
		tail := buf[tailAt:end]
		word := func(i int) uint32 { return U32At(tail, i) }
		e := Entry{
			Index:      index,
			Name:       append([]byte(nil), buf[nameAt:tailAt]...),
			FileTime:   uint64(word(0))<<32 | uint64(word(4)),
			VarCount:   word(8),
			LabelCount: word(12),
		}
		if layout == YstlNew20 {
			e.TextCount = word(16)
		}
		entries = append(entries, e)
		at = end
	}
	return entries, at, diag.Diag{}
}
