// 跨文件共享的小工具。
//
// varSlice 是移植的关键粘合剂：上游大量代码把 `vmvar_t *` 当作数组指针
// （`var[i]`），Go 的 *uint16 不能下标。这里用 unsafe.Slice 还原 C 的数组
// 视图语义，长度必须由调用方按 vSliceSize（页内剩余空间）给出，与上游一致。
package engine

import (
	"errors"
	"unsafe"

	"kizuna/enginego/brand/xsystem35/gfx"
)

// errNoScenarioPage 表示剧本页号不存在（ALD 里没有该页）。
var errNoScenarioPage = errors.New("xsystem35: scenario page not found")

// absInt 返回绝对值（Go 标准库没有 int 版本）。
func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// varSlice 把变量指针看成 C 数组。
func varSlice(p *VMVar, n int) []VMVar {
	if p == nil || n <= 0 {
		return nil
	}
	return unsafe.Slice(p, n)
}

// varIndex 对应 C 的 p[i]：对变量页内的指针做下标访问。
//
// 这是有意保留的“裸指针”语义：上游把 vmvar_t* 当无界数组用，
// 越界检查由调用方（页大小）负责。集中在这里，便于审查。
func varIndex(p *VMVar, i int) *VMVar {
	if p == nil {
		return nil
	}
	return (*VMVar)(unsafe.Add(unsafe.Pointer(p), uintptr(i)*unsafe.Sizeof(*p)))
}

// gfxEncoding 把 VM 的文本编码映射到图形层的编码枚举。
func (e *Engine) gfxEncoding() gfx.CharacterEncoding {
	switch e.Encoding {
	case UTF8:
		return gfx.EncodingUTF8
	case GBK:
		return gfx.EncodingGBK
	default:
		return gfx.EncodingShiftJIS
	}
}

// han2zen 对应 nact.c sys_addMsg 的半角转全角。
func (e *Engine) han2zen(s string) string { return gfx.Han2Zen(s, e.gfxEncoding()) }

// zen2han 对应全角转半角。
func (e *Engine) zen2han(s string) string { return gfx.Zen2Han(s, e.gfxEncoding()) }
