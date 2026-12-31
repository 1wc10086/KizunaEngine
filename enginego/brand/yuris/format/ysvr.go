package format

import (
	"encoding/binary"
	"math"

	"kizuna/enginego/brand/yuris/diag"
)

// ysv.ybn（魔数 YSVR）变量声明记录（无名字；变量 = 纯槽位 id）。
//
// 两个记录布局，由**结构闭合**判定（不按版本号硬编码）：
//   - WithFlag（0.495 ERIS、v555 精确闭合）：kind u8, flag u8, file_id u16,
//     slot u16, ty u8, dims u8（8 字节头）。
//   - NoFlag（v474 商业样本精确闭合）：没有 flag 字节，7 字节头。
//
// flag 在 NoFlag 布局下按 0（基础恢复组）处理。
//
//	+0x00 char[4] "YSVR"
//	+0x04 u32     版本（诊断字段；不参与布局选择）
//	+0x08 u16     条数
//	+0x0A 记录[条数]（变长，无对齐填充）:
//	        kind     1=全局 2=局部（随脚本装载） 3=静态
//	        [flag]   恢复组号；仅 WithFlag 布局存在
//	        file_id  u16，局部变量所属脚本号（kind==2 时有意义）
//	        slot     u16，变量槽位
//	        ty       1=INT 2=FLT 3=STR 0=仅声明无初值
//	        dims     维数；>0 时随后 dims × u32 各维大小
//	        初值: ty=1 → i64；ty=2 → f64；ty=3 → u16 长度 + 字节；ty=0 → 无

// YsvLayout 是 YSVR 记录头布局。
type YsvLayout int

const (
	YsvWithFlag YsvLayout = iota
	YsvNoFlag
)

func (l YsvLayout) String() string {
	if l == YsvWithFlag {
		return "with-flag"
	}
	return "no-flag"
}

func (l YsvLayout) headerLen() int {
	if l == YsvWithFlag {
		return 8
	}
	return 7
}

// fieldOffsets 返回 (file_id, slot, ty) 在记录头内的偏移。
func (l YsvLayout) fieldOffsets() (int, int, int) {
	if l == YsvWithFlag {
		return 2, 4, 6
	}
	return 1, 3, 5
}

// Init 是变量初值。对应 Rust 的 `Init::{None,Int,Float,Str}` 枚举。
//
// 用"Kind + 三个字段"而不是 Go 接口/联合：声明表是诊断与回封都要读的热
// 结构，接口会让每个元素一次装箱分配，且 Nil 判断散落各处。
type Init struct {
	Kind  byte
	Int   int64
	Float float64
	Str   []byte
}

// Init.Kind 的取值（与 Rust 枚举分支一一对应）。
const (
	// InitNone 是 ty=0：仅声明，无初值段（ERIS 语料实测 452 条）。
	InitNone byte = iota
	// InitInt 是 ty=1：i64 初值。
	InitInt
	// InitFloat 是 ty=2：f64 初值（按位参与比较）。
	InitFloat
	// InitStr 是 ty=3：u16 长度 + 原始字节（内嵌 YSTB 参数数据同款形态）。
	InitStr
)

// VarDecl 是一条变量声明。
type VarDecl struct {
	Kind   byte
	Flag   byte
	FileID uint16
	Slot   uint16
	Ty     byte
	Dims   []uint32
	Init   Init
}

// VarDecls 是已解码的变量声明表。
type VarDecls struct {
	Version uint32
	Layout  YsvLayout
	Decls   []VarDecl
}

// ParseVarDecls 解码 ysv.ybn 字节。
//
// 两种记录头布局都作为候选；只有"条数走完 + 恰好闭合（允许尾部零填充）"
// 的布局才被接受。版本号只用于诊断，不参与判定。
func ParseVarDecls(buf []byte, origin string) (VarDecls, diag.Diag) {
	var out VarDecls
	header, d := ReadHeader(buf, origin, [4]byte{'Y', 'S', 'V', 'R'})
	if d.Code != "" {
		return out, d
	}
	out.Version = header.Version
	count := int(U16At(buf, 8))
	var firstErr diag.Diag
	for _, layout := range []YsvLayout{YsvWithFlag, YsvNoFlag} {
		decls, consumed, d := parseYsvrRecords(buf, count, origin, layout)
		if d.Code == "" && IsZeroTail(buf, consumed) {
			out.Layout = layout
			out.Decls = decls
			return out, diag.Diag{}
		}
		if firstErr.Code == "" {
			if d.Code != "" {
				firstErr = d
			} else {
				firstErr = diag.AtData(diag.Fatal(diag.CodeYsvField, diag.BoundaryFormat), origin, consumed,
					"%s 布局走完 %d 条后仍有 %d 字节非零尾部", layout, count, len(buf)-consumed)
			}
		}
	}
	if firstErr.Code == "" {
		firstErr = diag.AtData(diag.Fatal(diag.CodeYsvField, diag.BoundaryFormat), origin, 0x0A,
			"ysv.ybn 无任何结构闭合的记录布局")
	}
	return out, firstErr
}

// LoadedAtInit 是引擎初始化装载视角：只收全局与静态（kind 1/3）。
func (v *VarDecls) LoadedAtInit() []VarDecl {
	var out []VarDecl
	for i := range v.Decls {
		if v.Decls[i].Kind == 1 || v.Decls[i].Kind == 3 {
			out = append(out, v.Decls[i])
		}
	}
	return out
}

// LoadedForScript 是引擎按脚本装载视角：只收该脚本号的局部声明。
func (v *VarDecls) LoadedForScript(fileID uint16) []VarDecl {
	var out []VarDecl
	for i := range v.Decls {
		if v.Decls[i].Kind == 2 && v.Decls[i].FileID == fileID {
			out = append(out, v.Decls[i])
		}
	}
	return out
}

func parseYsvrRecords(buf []byte, count int, origin string, layout YsvLayout) ([]VarDecl, int, diag.Diag) {
	headLen := layout.headerLen()
	fidOff, slotOff, tyOff := layout.fieldOffsets()
	at := 0x0A
	decls := make([]VarDecl, 0, min(count, 8192))
	for i := 0; i < count; i++ {
		headEnd, d := CheckedAt(at, headLen, origin)
		if d.Code != "" {
			return nil, 0, d
		}
		if headEnd > len(buf) {
			return nil, 0, Truncated(origin, headEnd, len(buf), "YSVR 记录头")
		}
		kind := buf[at]
		flag := byte(0)
		if layout == YsvWithFlag {
			flag = buf[at+1]
		}
		fileID := U16At(buf, at+fidOff)
		slot := U16At(buf, at+slotOff)
		ty := buf[at+tyOff]
		dims := int(buf[at+tyOff+1])
		if kind < 1 || kind > 3 {
			return nil, 0, diag.AtData(diag.Fatal(diag.CodeYsvField, diag.BoundaryFormat), origin, at,
				"变量种类字节非法: %d（%s 布局）", kind, layout)
		}
		if ty > 3 {
			return nil, 0, diag.AtData(diag.Fatal(diag.CodeYsvField, diag.BoundaryFormat), origin, at+tyOff,
				"变量类型字节非法: %d（%s 布局）", ty, layout)
		}
		at = headEnd
		dimSizes := make([]uint32, 0, dims)
		for j := 0; j < dims; j++ {
			dimEnd, d := CheckedAt(at, 4, origin)
			if d.Code != "" {
				return nil, 0, d
			}
			if dimEnd > len(buf) {
				return nil, 0, Truncated(origin, dimEnd, len(buf), "YSVR 维度表")
			}
			dimSizes = append(dimSizes, U32At(buf, at))
			at = dimEnd
		}
		init := Init{}
		switch ty {
		case 0:
			init.Kind = InitNone
		case 1, 2:
			valueEnd, d := CheckedAt(at, 8, origin)
			if d.Code != "" {
				return nil, 0, d
			}
			if valueEnd > len(buf) {
				return nil, 0, Truncated(origin, valueEnd, len(buf), "YSVR 数值初值")
			}
			if ty == 1 {
				init.Kind = InitInt
				init.Int = int64(binary.LittleEndian.Uint64(buf[at:valueEnd]))
			} else {
				init.Kind = InitFloat
				init.Float = math.Float64frombits(binary.LittleEndian.Uint64(buf[at:valueEnd]))
			}
			at = valueEnd
		default:
			body, d := CheckedAt(at, 2, origin)
			if d.Code != "" {
				return nil, 0, d
			}
			if body > len(buf) {
				return nil, 0, Truncated(origin, body, len(buf), "YSVR 串初值长度")
			}
			length := int(U16At(buf, at))
			end, d := CheckedAt(body, length, origin)
			if d.Code != "" {
				return nil, 0, d
			}
			if end > len(buf) {
				return nil, 0, Truncated(origin, end, len(buf), "YSVR 串初值")
			}
			init.Kind = InitStr
			init.Str = append([]byte(nil), buf[body:end]...)
			at = end
		}
		decls = append(decls, VarDecl{Kind: kind, Flag: flag, FileID: fileID, Slot: slot, Ty: ty, Dims: dimSizes, Init: init})
	}
	return decls, at, diag.Diag{}
}
