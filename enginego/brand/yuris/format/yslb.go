package format

import (
	"kizuna/enginego/brand/yuris/diag"
)

// ysl.ybn（魔数 YSLB）全局标签表：标签名 → 脚本号 + 位置等字段。
//
// 布局（ERIS 语料实测；引擎装载器 FUN_0045e0d0 把 +0x0C 的 0x400 字节块整块
// 拷入 DAT_007ad600 并把首 4 字节清零）：
//
//	+0x00 char[4] "YSLB"
//	+0x04 u32     版本
//	+0x08 u32     条数（0.495 语料 = 1941）
//	+0x0C byte[0x400]  名字索引块（疑似桶偏移，语义待证；原样保留）
//	+0x40C 记录[条数]:
//	        +0x00 u8        name_len
//	        +0x01 byte[n]   name        标签名（CP932 字节）
//	        +1+n   u32      field_a     （疑似名字哈希；待证）
//	        +5+n   u32      field_b     （疑似脚本内指令位置；待证）
//	        +9+n   u16      script_no   脚本号 = yst%05d 编号（实证）
//	        +B+n   u8       field_d     （→ 引擎任务 +0x3E；待证）
//	        +C+n   u8       field_e     （→ 引擎任务 +0x244；待证）
//	步长 = 0x0D + name_len

const HashBlockBytes = 0x400

// LabelRecord 是一条全局标签记录。
type LabelRecord struct {
	Name     []byte
	FieldA   uint32
	FieldB   uint32
	ScriptNo uint16
	FieldD   byte
	FieldE   byte
}

// YslLabels 是已解码的全局标签表。
type YslLabels struct {
	Version   uint32
	HashBlock [HashBlockBytes]byte
	Entries   []LabelRecord
}

// ParseYslLabels 解码 ysl.ybn 字节。
func ParseYslLabels(buf []byte, origin string) (YslLabels, diag.Diag) {
	var out YslLabels
	header, d := ReadHeader(buf, origin, [4]byte{'Y', 'S', 'L', 'B'})
	if d.Code != "" {
		return out, d
	}
	out.Version = header.Version
	// 条数是 u32，按 **uint64** 循环（32 位目标上 u32→int 会变负数、循环整体
	// 跳过，"4 亿条 + 全零尾巴"就成了合法空表）。Rust 用 usize 计数。
	count := uint64(header.Word08)
	blockAt := 0x0C
	recordsAt := blockAt + HashBlockBytes
	if recordsAt > len(buf) {
		return out, Truncated(origin, recordsAt, len(buf), "YSLB 索引块")
	}
	copy(out.HashBlock[:], buf[blockAt:recordsAt])
	at := recordsAt
	out.Entries = make([]LabelRecord, 0, capacityHint(count, 8192))
	for i := uint64(0); i < count; i++ {
		if at+1 > len(buf) {
			return out, Truncated(origin, at+1, len(buf), "YSLB 名字长度")
		}
		nameLen := int(buf[at])
		nameAt := at + 1
		tailAt := nameAt + nameLen
		end := tailAt + 12
		if end < tailAt {
			return out, Limit(origin, nameAt, "YSLB 记录尾")
		}
		if end > len(buf) {
			return out, Truncated(origin, end, len(buf), "YSLB 记录尾")
		}
		out.Entries = append(out.Entries, LabelRecord{
			Name:     append([]byte(nil), buf[nameAt:tailAt]...),
			FieldA:   U32At(buf, tailAt),
			FieldB:   U32At(buf, tailAt+4),
			ScriptNo: U16At(buf, tailAt+8),
			FieldD:   buf[tailAt+10],
			FieldE:   buf[tailAt+11],
		})
		at = end
	}
	return out, diag.Diag{}
}

// Find 按名字精确查找（字节级比较；标签名以 CP932 字节为键）。
func (y *YslLabels) Find(name []byte) *LabelRecord {
	for i := range y.Entries {
		if bytesEqual(y.Entries[i].Name, name) {
			return &y.Entries[i]
		}
	}
	return nil
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
