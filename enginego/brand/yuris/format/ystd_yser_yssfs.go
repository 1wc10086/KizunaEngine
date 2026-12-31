package format

import (
	"kizuna/enginego/brand/yuris/diag"
)

// yst.ybn（魔数 YSTD）变量槽位表头。
//
//	+0x00 char[4] "YSTD"
//	+0x04 u32     版本 —— 0.495 引擎显式校验 == 495；商业构建各有自己的值。
//	               **读取不校验**，只记录（版本是构建戳，不是布局选择器）。
//	+0x08 u32     varCount（槽位数 = varCount + 1，下标 0 保留；每槽 64 字节）
//	+0x0C u32     未知（引擎存入 DAT_0080174c；原样保留）

// YstdHeader 是已解码的槽位表头。
type YstdHeader struct {
	Version  uint32
	VarCount uint32
	Unknown  uint32
}

// ParseYstdHeader 解码 yst.ybn 字节（头 + varCount 自洽；版本只记录）。
func ParseYstdHeader(buf []byte, origin string) (YstdHeader, diag.Diag) {
	var out YstdHeader
	header, d := ReadHeader(buf, origin, [4]byte{'Y', 'S', 'T', 'D'})
	if d.Code != "" {
		return out, d
	}
	if len(buf) < 16 {
		return out, Truncated(origin, 16, len(buf), "YSTD 头")
	}
	out.Version = header.Version
	out.VarCount = U32At(buf, 8)
	out.Unknown = U32At(buf, 0x0C)
	if out.VarCount == ^uint32(0) {
		return out, diag.AtData(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat), origin, 8,
			"YSTD varCount = u32::MAX，槽位数 varCount+1 溢出")
	}
	return out, diag.Diag{}
}

// SlotCount 是槽位数（= varCount + 1，下标 0 保留）。
//
// 饱和而不是回绕：ParseYstdHeader 已拒绝 u32::MAX，但直接构造的
// YstdHeader 可能是任意值（测试/反序列化）。旧实现用 +1 会回绕成 0，
// 把"最坏情况下有很多槽"变成"一个槽都没有"，后果是静默丢掉全部变量。
// SlotCount 是只读查询，饱和到 u32::MAX 与 Rust `saturating_add(1)` 一致。
func (h YstdHeader) SlotCount() uint32 {
	if h.VarCount == ^uint32(0) {
		return ^uint32(0)
	}
	return h.VarCount + 1
}

// --- yser ---

// yse.ybn（魔数 YSER）名称表：u32 id + NUL 结尾名字。
//
//	+0x00 char[4] "YSER"
//	+0x04 u32     版本
//	+0x08 u32     条数
//	+0x0C u32     观测为 0
//	+0x10 记录[条数]: u32 id, char[] name（NUL 结尾，CP932）

// YserEntry 是一条 id ↔ 名字记录。
type YserEntry struct {
	ID   uint32
	Name []byte
}

// YserTable 是已解码的名称表。
type YserTable struct {
	Entries []YserEntry
}

// ParseYserTable 解码 yse.ybn 字节。
func ParseYserTable(buf []byte, origin string) (YserTable, diag.Diag) {
	var out YserTable
	header, d := ReadHeader(buf, origin, [4]byte{'Y', 'S', 'E', 'R'})
	if d.Code != "" {
		return out, d
	}
	// 条数是 u32，按 **uint64** 循环：u32→int 在 32 位目标上是负数，`i<count`
	// 会整体跳过，于是"4 亿条 + 全零尾部"的文件被当成合法的空表接受。
	// 参考实现按 usize 计数，第一条记录就越界失败。
	count := uint64(header.Word08)
	at := 0x10
	out.Entries = make([]YserEntry, 0, capacityHint(count, 4096))
	for i := uint64(0); i < count; i++ {
		nameAt, d := CheckedAt(at, 4, origin)
		if d.Code != "" {
			return out, d
		}
		if nameAt > len(buf) {
			return out, Truncated(origin, nameAt, len(buf), "YSER 记录头")
		}
		id := U32At(buf, at)
		end, d := FindNul(buf, nameAt, origin, "YSER 名字")
		if d.Code != "" {
			return out, d
		}
		out.Entries = append(out.Entries, YserEntry{ID: id, Name: append([]byte(nil), buf[nameAt:end]...)})
		at = end + 1
	}
	return out, diag.Diag{}
}

// --- yssfs ---

// yssfs.dat 是「セーブファイル設定.exe」写出的存档路径设置（明文定长记录）。
//
// 整文件 0x80 字节 = 0x20 个 u32 小端；字段 _SAVE_PATH_TYPE 在字节偏移 0x54。
// 官方只接受 0..=3（逐个 if (v == n) global = n;），其余值保持全局初值 0；
// 文件缺失/过短同样得 0 —— 三种情况在官方都等价于 0，这里不区分。

const (
	YssfsLen                = 0x80
	YssfsSavePathTypeOffset = 0x54
)

// SavePathType 从 yssfs.dat 字节解出存档路径类型。
func SavePathType(buf []byte) uint32 {
	if len(buf) < YssfsSavePathTypeOffset+4 {
		return 0
	}
	v := U32At(buf, YssfsSavePathTypeOffset)
	if v <= 3 {
		return v
	}
	return 0
}
