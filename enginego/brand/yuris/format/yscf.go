package format

import (
	"strings"

	"kizuna/enginego/brand/yuris/diag"
)

// yscfg.ybn（魔数 YSCF）引擎配置（分辨率、扩展名优先序、开关、标题）。
//
// 六个头部布局，由**宽高范围 + 标题长度 + 文件尾精确闭合**裁决
// （多个候选同时闭合 = 不唯一 = 失败，不按"第一个能解析的"取）：
//
//   - New（0.495 ERIS）：宽 +0x10/高 +0x14，+0x4C u16 titleLen，+0x4E 标题；
//     含 3 个 filePriority 字段。
//   - Old（v459/0.466、v474 商业包）：宽 +0x10/高 +0x14，+0x40 u16 titleLen。
//   - V292（官方 0.292）：宽 +0x14/高 +0x18，+0x40 u16 titleLen。
//   - V263（0.263 商业样本）：宽 +0x14/高 +0x18，+0x3C u16 titleLen。
//   - V255（官方 0.255）：宽 +0x14/高 +0x18，+0x30 u16 titleLen。
//   - V500（v500 商业包）：宽 +0x10/高 +0x14，+0x58 u16 titleLen，+0x5A 标题。
//
// V263/V500 的字段偏移与参考 `YscfLayout` 一一对应：V263 的固定区与 V292
// 同型（+0x2C 起四个 dword），只是标题长度前移到 +0x3C；V500 的主体与 New
// 同型（+0x2C..+0x48 的七个 dword + +0x48 未命名字段），标题长度前移到
// +0x58，并保留 +0x1C 的图像扩展名优先序。缺任何一个布局都会让对应版本
// 的工程在 ParseYscf 处直接报 fmt.yscf.field。
//
// 宽高的引擎侧校验（0.495 FUN_0045dbb0；0.292 FUN_0043f3a4 同型）：
//
//	if (width != 0 || height != 0)
//	    error if (0x1F80 < (u32)(width  - 0x80) || 0x1FF0 < (u32)(height - 0x10));
//
// 等价于：宽 ∈ 0x80..=0x2000，高 ∈ 0x10..=0x2000，且宽高必须同时为 0 或
// 同时有效（单独为 0 时减法下溢 → 巨大无符号值 → 报错）。

// YscfLayout 是 YSCF 头部布局。
type YscfLayout int

const (
	YscfNew YscfLayout = iota
	YscfOld
	YscfV292
	YscfV263
	YscfV255
	YscfV500
)

func (l YscfLayout) String() string {
	switch l {
	case YscfNew:
		return "new"
	case YscfOld:
		return "old"
	case YscfV292:
		return "v292"
	case YscfV263:
		return "v263"
	case YscfV500:
		return "v500"
	default:
		return "v255"
	}
}

func (l YscfLayout) widthOff() int {
	switch l {
	case YscfNew, YscfOld, YscfV500:
		return 0x10
	default:
		return 0x14
	}
}

func (l YscfLayout) heightOff() int { return l.widthOff() + 4 }

func (l YscfLayout) titleLenOff() int {
	switch l {
	case YscfNew:
		return 0x4C
	case YscfOld, YscfV292:
		return 0x40
	case YscfV263:
		return 0x3C
	case YscfV500:
		return 0x58
	default:
		return 0x30
	}
}

func (l YscfLayout) titleOff() int { return l.titleLenOff() + 2 }

// AllYscfLayouts 是布局候选（固定顺序，对应 Rust `YscfLayout::ALL`）。
//
// 顺序只影响"多个布局同时闭合"时的首个错误文案，不影响裁决的唯一性：
// 裁决看的是"恰好一个闭合"，谁先谁后都一样。
var AllYscfLayouts = []YscfLayout{YscfNew, YscfOld, YscfV292, YscfV263, YscfV255, YscfV500}

// HasImageExtOrder 报告本布局是否携带 +0x1C 的图像扩展名优先序。
// 0.255 的固定区到 +0x30 就结束；该区域没有已取证字段，按 0 处理。
func (l YscfLayout) HasImageExtOrder() bool { return l != YscfV255 }

// Yscf 是已解码的引擎配置。
type Yscf struct {
	Version         uint32
	Layout          YscfLayout
	Width           uint32
	Height          uint32
	Flag18          uint32
	ImageExtOrder   [8]byte
	SoundExtOrder   [4]byte
	Flag28          uint32
	Switches        [8]byte
	FilePriorityRaw [7]uint32
	Unknown34       [0x14]byte
	Unknown48       uint32
	Title           []byte
}

// ParseYscf 解码 yscfg.ybn 字节，执行引擎侧的字段校验。
func ParseYscf(buf []byte, origin string) (Yscf, diag.Diag) {
	var out Yscf
	header, d := ReadHeader(buf, origin, [4]byte{'Y', 'S', 'C', 'F'})
	if d.Code != "" {
		return out, d
	}
	var accepted []Yscf
	var firstErr diag.Diag
	for _, layout := range AllYscfLayouts {
		y, d := parseYscfWithLayout(buf, origin, header.Version, layout)
		if d.Code == "" {
			accepted = append(accepted, y)
			continue
		}
		if firstErr.Code == "" {
			firstErr = d
		}
	}
	switch len(accepted) {
	case 1:
		return accepted[0], diag.Diag{}
	case 0:
		if firstErr.Code == "" {
			firstErr = diag.AtData(diag.Fatal(diag.CodeYscfField, diag.BoundaryFormat), origin, 0x10,
				"yscfg.ybn 无任何结构闭合的头部布局")
		}
		return out, firstErr
	default:
		// 列出同时闭合的全部布局名：Rust 文案是「多个布局同时闭合(a/b/…)」，
		// golden 对拍与人工排查都靠这串名字判断"哪两种布局的判别条件撞了"。
		names := make([]string, 0, len(accepted))
		for _, y := range accepted {
			names = append(names, y.Layout.String())
		}
		return out, diag.AtData(diag.Fatal(diag.CodeYscfField, diag.BoundaryFormat), origin, 0x10,
			"yscfg.ybn 有多个布局同时闭合(%s)，无法唯一裁决", strings.Join(names, "/"))
	}
}

func parseYscfWithLayout(buf []byte, origin string, version uint32, layout YscfLayout) (Yscf, diag.Diag) {
	var out Yscf
	titleLenOff := layout.titleLenOff()
	titleOff := layout.titleOff()
	if len(buf) < titleOff {
		return out, Truncated(origin, titleOff, len(buf), "YSCF 头部")
	}
	out.Version = version
	out.Layout = layout
	out.Width = U32At(buf, layout.widthOff())
	out.Height = U32At(buf, layout.heightOff())
	if layout == YscfV255 {
		out.Flag28 = 0
	} else {
		out.Flag28 = U32At(buf, 0x28)
	}
	titleLen := int(U16At(buf, titleLenOff))
	// 引擎的宽高校验：无符号减法（宽高任一为 0 而另一非 0 时下溢报错）。
	if out.Width != 0 || out.Height != 0 {
		if out.Width-0x80 > 0x1F80 {
			return out, diag.AtData(diag.Fatal(diag.CodeYscfField, diag.BoundaryFormat), origin, layout.widthOff(),
				"画面宽 %#x 不在 0x80..=0x2000（引擎无符号判定）", out.Width)
		}
		if out.Height-0x10 > 0x1FF0 {
			return out, diag.AtData(diag.Fatal(diag.CodeYscfField, diag.BoundaryFormat), origin, layout.heightOff(),
				"画面高 %#x 不在 0x10..=0x2000（引擎无符号判定）", out.Height)
		}
	}
	if out.Flag28 > 1 {
		return out, diag.AtData(diag.Fatal(diag.CodeYscfField, diag.BoundaryFormat), origin, 0x28,
			"开关 +0x28 = %d，只允许 0/1", out.Flag28)
	}
	if titleLen > 0x80 {
		return out, diag.AtData(diag.Fatal(diag.CodeYscfField, diag.BoundaryFormat), origin, titleLenOff,
			"标题长度 %d 超过 0x80", titleLen)
	}
	end, d := CheckedAt(titleOff, titleLen, origin)
	if d.Code != "" {
		return out, d
	}
	if end > len(buf) {
		return out, Truncated(origin, end, len(buf), "YSCF 标题")
	}
	if !IsZeroTail(buf, end) {
		return out, diag.AtData(diag.Fatal(diag.CodeYscfField, diag.BoundaryFormat), origin, end,
			"%s 布局走完标题后仍有 %d 字节非零尾部", layout, len(buf)-end)
	}
	out.Title = append([]byte(nil), buf[titleOff:end]...)

	switch layout {
	case YscfNew, YscfV500:
		for i := 0; i < 7; i++ {
			out.FilePriorityRaw[i] = U32At(buf, 0x2C+i*4)
		}
		copy(out.Switches[:], buf[0x2C:0x34])
		copy(out.Unknown34[:], buf[0x34:0x48])
		out.Unknown48 = U32At(buf, 0x48)
		out.Flag18 = U32At(buf, 0x18)
	case YscfOld:
		copy(out.Unknown34[:0x0C], buf[0x34:0x40])
		out.Flag18 = U32At(buf, 0x18)
	case YscfV292, YscfV263:
		// FilePriorityRaw 只取引擎 FUN_0043f3a4 实际读的 +0x2C/+0x30/+0x34/+0x38
		// 四个 dword，其余三个按 0（不臆造未取证字段）。V263 与 V292 同型。
		for i := 0; i < 4; i++ {
			out.FilePriorityRaw[i] = U32At(buf, 0x2C+i*4)
		}
		// Flag18 **必须保持 0**：V292/V263 的 +0x18 是画面高（heightOff == 0x18），
		// 不是开关。Rust 的这两条分支显式给 flag_18 = 0；旧实现把它读成画面高，
		// 等于把 600/720 这类值当"开关"暴露给上层，会让宿主误判引擎配置。
	case YscfV255:
		// 固定区更短，扩展名序一类字段不存在（按 0）。
	}
	if layout.HasImageExtOrder() {
		copy(out.ImageExtOrder[:], buf[0x1C:0x24])
		copy(out.SoundExtOrder[:], buf[0x24:0x28])
	}
	return out, diag.Diag{}
}
