// 本文件对应上游 src/font.c / font.h 的字体配置与度量部分。
//
// 字形栅格化（FreeType face 加载、glyph cache、blit_glyph）不移植：
// Kizuna 的宿主用 Flutter 平台字体绘制 core.TextRun，Go 只保留会影响
// 布局的 FontSpec、字体名/索引和抗锯齿开关。
//
// 跳过并说明理由：
//   - font_select/open_face/load_glyph/get_glyph/text_width/glyph_hash/
//     glyph_key_equal/glyph_destroy：字形加载、缓存与栅格化，由宿主完成；
//   - font_get_cache_stats：没有字形缓存可统计；
//   - load_mincho_font（__EMSCRIPTEN__）：Android+Flutter 宿主不需要。
package gfx

import "kizuna/enginego/core"

// FontSpec 对应 font.h 的 FontSpec：字体类型、字重、字号（像素）。
type FontSpec struct {
	Type   int
	Weight int
	Size   int
}

// fontState 对应 font.c 的静态 this。字体文件名/索引只在配置层保留：
// 宿主用平台字体，不需要真正打开文件；antialias 仍作为绘制提示保留。
var fontState struct {
	antialias bool
	name      [FontTypeMax]string
	index     [FontTypeMax]int
}

// FontInit 对应 font_init：清空字形缓存（本移植没有缓存）并关闭抗锯齿。
func FontInit() {
	fontState.antialias = false
}

// SetFontName 对应 font_set_name_and_index。
func SetFontName(fontType int, name string, index int) {
	if fontType < 0 || fontType >= FontTypeMax {
		core.Logf("font: Invalid font type %d", fontType)
		return
	}
	fontState.name[fontType] = name
	fontState.index[fontType] = index
}

// SetFontAntialias 对应 font_set_antialias。
func SetFontAntialias(enable bool) { fontState.antialias = enable }

// GetFontAntialias 对应 font_get_antialias。
func GetFontAntialias() bool { return fontState.antialias }

// MeasureText 对应 font_measure_text。s 是原始 SJIS 字节串（gfx 内部不转码）。
//
// 宽度的近似：上游按每个字形在 TTF 里的 advance 累加；宿主字体度量不可见，
// 这里按字符格估算：双字节（全角）= size，单字节（ASCII/半角假名）= size/2。
// 高度：上游是 ascent+descent，这里取字号（宿主字体的行高由宿主决定）。
// 字重不改变 advance（上游的合成加粗也不改 advance）。
func MeasureText(spec FontSpec, s string) (w, h int) {
	h = spec.Size
	for i := 0; i < len(s) && s[i] != 0; {
		n := sjisCharLen(s[i:])
		if n == 0 {
			break
		}
		if n == 2 {
			w += spec.Size
		} else {
			w += spec.Size / 2
		}
		i += n
	}
	return w, h
}

// FontCellOverhang 对应 font_cell_overhang：字形高出字符格顶部的行数。
// 宿主字体度量替代 TTF 度量后，DrawString 的基线与字符格使用同一套
// 4/5 近似，所以 overhang 为 0。
func FontCellOverhang(spec FontSpec) int { return 0 }

// RenderText 对应 font_render_text，但不再栅格化：文字以 core.TextRun
// 交给 Flutter 绘制，因此返回 nil。只需要宽度的调用点改用 MeasureText，
// 需要绘制时用 (*AGS).DrawString。
func RenderText(spec FontSpec, s string, color Color, antialias bool) *Surface {
	return nil
}
