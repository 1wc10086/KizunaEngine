// Package font 加载 AVG32 的 TrueType/OpenType 轮廓字体和 FN.DAT 书本字模。
// FN.DAT 按 JIS 区码存放 24×24 的反向覆盖度位图。

package font

const (
	// NovelFontBytes 是每个 24x24 4bpp 字模的字节数(12 字节 × 24 行)。
	NovelFontBytes = 12 * 24
	// NovelFontSize 是原版 FN.DAT 的完整大小。
	NovelFontSize = 2_544_768
)

// NovelFont 是 `NVL_SYSTEM` 的位图字体。
type NovelFont struct {
	data []byte
}

// NewNovelFont 包装一份 FN.DAT。
func NewNovelFont(data []byte) *NovelFont { return &NovelFont{data: data} }

// SjisToJis 把 Shift-JIS 双字节码换成 JIS X 0208 的 row/cell 码。
//
// 换算规则来自原版:FN.DAT 按 JIS 区码顺序排列,Shift-JIS 的区偏移
// (0x81..0x9F、0xE0..0xEF)与 JIS 的 0x21..0x7E 不是线性关系,
// 中间还要处理 0x9F 之后区号 +0x100 的跳变。
func SjisToJis(sjis uint16) (uint16, bool) {
	low := int32(sjis & 0xff)
	high := (int32(sjis) - 0x8100) & 0xff00
	base := int32(0x2100)
	if low > 0x7f {
		if low >= 0x9f {
			if low > 0xfc {
				return 0, false
			}
			base += 0x100
			low -= 0x5f
		} else {
			low -= 1
		}
	} else if low == 0x7f || low < 0x40 {
		return 0, false
	}
	low -= 0x1f
	if high >= 0x1f00 {
		if high < 0x5f00 || high > 0x6e00 {
			return 0, false
		}
		high -= 0x5f00
		base += 0x5f00 - 0x2100
	}
	return uint16((high << 1) + base + low), true
}

// Glyph 返回 Shift-JIS 码对应的 12x24 字节(24x24 半字节)字模。
//
// 越界时返回位置 0 的字模而不是空:原版对未知字符画的是表头第一个字形,
// 返回空会让书本模式整行缺字、行高也不对。
func (f *NovelFont) Glyph(sjis uint16) []byte {
	jis, ok := SjisToJis(sjis)
	if !ok {
		return nil
	}
	index := int32(jis) - 0x2121
	high, low := index>>8, index&0xff
	position := int((high*0x5e + low) * NovelFontBytes)
	if position < 0 {
		position = 0
	}
	if position > NovelFontSize-NovelFontBytes || position+NovelFontBytes > len(f.data) {
		position = 0
	}
	if position+NovelFontBytes > len(f.data) {
		return nil
	}
	return f.data[position : position+NovelFontBytes]
}
