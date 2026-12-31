// 全角字形来源：替代 PC-98 汉字 ROM。
//
// UK2.EXE 通过 int 18h AH=14h / 端口 A1h-A5h 从汉字 ROM 取 16x16 的
// JIS X 0208 字形。真实 ROM 的转储可以放在游戏目录（KANJI16.ROM，94x94
// 个单元、每单元 32 字节、按行排列）或通过 UK2_KANJI_ROM 指定；否则使用
// 内嵌的公有领域 Shinonome 16 点阵字体。半角字形仍来自游戏自己的
// kana.pdt1，与原版一致。
//
// 这个文件对应参考实现的 engine/font.rs。
package font

import (
	_ "embed"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// TextEncoding 是游戏双字节文本的编码。原版是 Shift-JIS；其它编码用于
// 翻译补丁，其双字节字符从系统 CJK 字体栅格化（PC-98 汉字 ROM 只覆盖 JIS）。
type TextEncoding int

const (
	ShiftJIS TextEncoding = iota
	GBK
	Big5
	Korean
)

// ForeignGlyph 是非 Shift-JIS 双字节字符在文本管线里的标记，放在它的
// 两个字节之前。
const ForeignGlyph byte = 0xff

// IsSingleByte 判断 c 是否单独构成一个字符。
func (e TextEncoding) IsSingleByte(c byte) bool {
	switch e {
	case ShiftJIS:
		return c < 0x80 || (c >= 0xa0 && c < 0xe0)
	default:
		return c < 0x81 || c == 0xff
	}
}

// encoding 返回对应的 Go 编码。
func (e TextEncoding) encoding() encoding.Encoding {
	switch e {
	case GBK:
		return simplifiedchinese.GBK
	case Big5:
		return traditionalchinese.Big5
	case Korean:
		return korean.EUCKR
	default:
		return japanese.ShiftJIS
	}
}

// ForeignFont 是从 TrueType 字体来的、用于非 Shift-JIS 文本的 16x16 字形。
type ForeignFont struct {
	encoding TextEncoding
	font     *opentype.Font
	cache    map[[2]byte][32]byte
}

// CJK_FONTS 是桌面系统上常见的 CJK 字体路径。
var CJK_FONTS = []string{
	"/System/Library/Fonts/PingFang.ttc",
	"/System/Library/Fonts/Hiragino Sans GB.ttc",
	"/System/Library/Fonts/AppleSDGothicNeo.ttc",
	"/System/Library/Fonts/ヒラギノ角ゴシック W4.ttc",
	"/Library/Fonts/Arial Unicode.ttf",
	`C:\Windows\Fonts\msyh.ttc`,
	`C:\Windows\Fonts\simsun.ttc`,
	`C:\Windows\Fonts\mingliub.ttc`,
	`C:\Windows\Fonts\malgun.ttf`,
	"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
	"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
	"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
	"/usr/share/fonts/OTF/NotoSansCJK-Regular.ttc",
	"/usr/share/fonts/wenquanyi/wqy-microhei/wqy-microhei.ttc",
	"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
	"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
}

// ANDROID_CJK_FONTS 是 Android 系统字体路径。
var ANDROID_CJK_FONTS = []string{
	"/system/fonts/NotoSansCJK-Regular.ttc",
	"/system/fonts/NotoSansCJK.ttc",
	"/system/fonts/NotoSansMonoCJK-Regular.ttc",
	"/system/fonts/NotoSerifCJK-Regular.ttc",
	"/system/fonts/NotoSansSC-Regular.otf",
	"/system/fonts/NotoSansHans-Regular.otf",
	"/system/fonts/NotoSansTC-Regular.otf",
	"/system/fonts/NotoSansHant-Regular.otf",
	"/system/fonts/NotoSansKR-Regular.otf",
	"/system/fonts/DroidSansFallback.ttf",
	"/system/fonts/DroidSansFallbackFull.ttf",
}

// LoadForeignFont 找一款覆盖目标编码的系统 CJK 字体；找不到时返回
// 一个空字体，Glyph 会给出空字形。
func LoadForeignFont(encoding TextEncoding) *ForeignFont {
	probe := '汉'
	switch encoding {
	case Korean:
		probe = '한'
	case Big5:
		probe = '體'
	}
	out := &ForeignFont{encoding: encoding, cache: make(map[[2]byte][32]byte)}
	for _, group := range [][]string{CJK_FONTS, ANDROID_CJK_FONTS} {
		for _, path := range group {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			if typeface := loadTypeface(data, probe); typeface != nil {
				out.font = typeface
				return out
			}
		}
	}
	return out
}

// loadTypeface 在字体集合的前 8 个字体里找包含 probe 字形的那个。
func loadTypeface(data []byte, probe rune) *opentype.Font {
	collection, err := opentype.ParseCollection(data)
	if err != nil {
		return nil
	}
	limit := collection.NumFonts()
	if limit > 8 {
		limit = 8
	}
	for index := 0; index < limit; index++ {
		typeface, err := collection.Font(index)
		if err != nil {
			continue
		}
		var buffer sfnt.Buffer
		glyph, err := typeface.GlyphIndex(&buffer, probe)
		if err == nil && glyph != 0 {
			return typeface
		}
	}
	return nil
}

// Encoding 返回这个字体服务的文本编码。
func (f *ForeignFont) Encoding() TextEncoding { return f.encoding }

// Glyph 返回双字节字符的 16x16 字形（每行两字节）。
func (f *ForeignFont) Glyph(lead, trail byte) [32]byte {
	key := [2]byte{lead, trail}
	if glyph, ok := f.cache[key]; ok {
		return glyph
	}
	var out [32]byte
	text, err := f.encoding.encoding().NewDecoder().Bytes([]byte{lead, trail})
	if err == nil && f.font != nil && len(text) > 0 {
		r, _ := utf8.DecodeRune(text)
		face, faceErr := opentype.NewFace(f.font, &opentype.FaceOptions{
			Size:    16,
			DPI:     72,
			Hinting: font.HintingNone,
		})
		if faceErr == nil {
			out = rasterize(face, r)
			face.Close()
		}
	}
	if f.cache == nil {
		f.cache = make(map[[2]byte][32]byte)
	}
	f.cache[key] = out
	return out
}

// rasterize 把一个字符画进 16x16 的点阵，覆盖度阈值与原版一致（0.45）。
func rasterize(face font.Face, r rune) [32]byte {
	var out [32]byte
	bounds, _, ok := face.GlyphBounds(r)
	if !ok {
		return out
	}
	width := bounds.Max.X - bounds.Min.X
	height := bounds.Max.Y - bounds.Min.Y
	dx := (16<<6-width)/2 - bounds.Min.X
	dy := (16<<6-height)/2 - bounds.Min.Y
	mask := image.NewAlpha(image.Rect(0, 0, 16, 16))
	drawer := font.Drawer{
		Dst:  mask,
		Src:  image.White,
		Face: face,
		Dot:  fixed.Point26_6{X: dx, Y: dy},
	}
	drawer.DrawString(string(r))
	for py := 0; py < 16; py++ {
		for px := 0; px < 16; px++ {
			if float64(mask.AlphaAt(px, py).A)/255 >= 0.45 {
				out[py*2+px/8] |= 0x80 >> (px % 8)
			}
		}
	}
	return out
}

//go:embed shinonome_jis16.bin
var shinonome []byte

// CELL_COUNT 是 94x94 的 JIS 单元数。
const CELL_COUNT = 94 * 94

// KanjiRom 是一份 94x94 的 16x16 汉字点阵。
type KanjiRom struct {
	data []byte
}

// LoadKanjiRom 先找 UK2_KANJI_ROM，再找游戏目录的 KANJI16.ROM，
// 都没有或格式不对时使用内嵌字体。
func LoadKanjiRom(gameRoot string) (*KanjiRom, error) {
	var candidate string
	found := false
	if path, ok := os.LookupEnv("UK2_KANJI_ROM"); ok {
		candidate, found = path, true
	} else {
		path := filepath.Join(gameRoot, "KANJI16.ROM")
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			candidate, found = path, true
		}
	}
	if found {
		data, err := os.ReadFile(candidate)
		if err != nil {
			return nil, fmt.Errorf("uk2: failed to read kanji ROM %s: %w", candidate, err)
		}
		if len(data) >= CELL_COUNT*32 {
			return &KanjiRom{data: data}, nil
		}
	}
	return embedded(), nil
}

// embedded 返回内嵌的 Shinonome 字体。
func embedded() *KanjiRom {
	data := make([]byte, len(shinonome))
	copy(data, shinonome)
	return &KanjiRom{data: data}
}

// JisGlyph 返回 JIS 码 0xHHLL 的 16x16 字形（每行两字节）。
func (k *KanjiRom) JisGlyph(jis uint16) [32]byte {
	row := int(jis >> 8)
	col := int(jis & 0xff)
	var out [32]byte
	if row >= 0x21 && row <= 0x7e && col >= 0x21 && col <= 0x7e {
		at := ((row-0x21)*94 + (col - 0x21)) * 32
		copy(out[:], k.data[at:at+32])
	}
	return out
}

// SjisToJis 把 Shift-JIS 双字节码（lead, trail）转换成 JIS。
func SjisToJis(lead, trail byte) uint16 {
	l := uint16(lead)
	t := uint16(trail)
	if l >= 0xe0 {
		l -= 0x40
	}
	row := (l-0x81)*2 + 0x21
	var col uint16
	if t >= 0x9f {
		row++
		col = t - 0x7e
	} else {
		col = t - 0x1f
		if t >= 0x80 {
			col--
		}
	}
	return row<<8 | col
}

// SjisGlyph 返回 Shift-JIS 双字节码的字形。
func (k *KanjiRom) SjisGlyph(lead, trail byte) [32]byte {
	return k.JisGlyph(SjisToJis(lead, trail))
}
