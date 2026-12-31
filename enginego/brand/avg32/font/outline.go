package font

import (
	"fmt"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"runtime"

	imagefont "golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// GlyphBitmap 保存相对字笔基线的位置和 8 位覆盖度。PDT 与菜单帧可以使用
// 同一字模，即使它们的像素格式和呈现时机不同。
type GlyphBitmap struct {
	Left, Top     int
	Width, Height int
	Coverage     []byte
}

type outlineFace struct {
	font   *sfnt.Font
	em     int64
	height int64
}

type glyphKey struct {
	character rune
	size      int32
}

// Outline 按会话缓存字模。TTC 通过 ReaderAt 按需读取，避免为每个游戏
// 把数十 MB 的 Android 系统字体整份复制到 Go 堆。
type Outline struct {
	faces      []outlineFace
	files      []*os.File
	buffer     sfnt.Buffer
	cache      map[glyphKey]*GlyphBitmap
	cacheBytes int
}

// LoadOutline 优先加载 AVG32_FONT 指定的轮廓字体。自定义字体缺字时依次
// 尝试系统 CJK 字体和内置 Latin 字体。显式字体加载失败时仍提供回退。
func LoadOutline(overridePath string) (*Outline, error) {
	outline := &Outline{cache: make(map[glyphKey]*GlyphBitmap)}
	var overrideErr error
	if overridePath != "" {
		overrideErr = outline.addFile(overridePath, false)
		if overrideErr != nil {
			overrideErr = fmt.Errorf("AVG32_FONT %q: %w", overridePath, overrideErr)
		}
	}
	for _, path := range systemFontPaths() {
		if outline.addFile(path, true) == nil {
			break
		}
	}
	if latin, err := sfnt.Parse(goregular.TTF); err == nil {
		if face, ok := newOutlineFace(latin); ok {
			outline.faces = append(outline.faces, face)
		}
	}
	return outline, overrideErr
}

func systemFontPaths() []string {
	switch runtime.GOOS {
	case "android":
		return []string{
			"/system/fonts/NotoSansCJK-Regular.ttc",
			"/system/fonts/NotoSansJP-Regular.otf",
			"/system/fonts/NotoSerifCJK-Regular.ttc",
			"/system/fonts/DroidSansJapanese.ttf",
			"/system/fonts/DroidSansFallbackFull.ttf",
			"/system/fonts/DroidSansFallback.ttf",
			"/system/fonts/SysSans-Hans-Regular.ttf",
			"/system/fonts/SysSans-Hant-Regular.ttf",
		}
	case "windows":
		root := os.Getenv("WINDIR")
		if !filepath.IsAbs(root) {
			root = `C:\Windows`
		}
		return []string{
			filepath.Join(root, "Fonts", "msgothic.ttc"),
			filepath.Join(root, "Fonts", "YuGothM.ttc"),
			filepath.Join(root, "Fonts", "meiryo.ttc"),
		}
	case "darwin", "ios":
		return []string{
			"/System/Library/Fonts/ヒラギノ角ゴシック W4.ttc",
			"/System/Library/Fonts/ヒラギノ角ゴシック W3.ttc",
			"/System/Library/Fonts/Supplemental/Osaka.ttf",
			"/System/Library/Fonts/LanguageSupport/PingFang.ttc",
			"/Library/Fonts/Arial Unicode.ttf",
		}
	default:
		return []string{
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/opentype/noto/NotoSerifCJK-Regular.ttc",
			"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/fonts-japanese-gothic.ttf",
			"/usr/share/fonts/opentype/ipa-gothic/ipag.ttf",
			"/usr/share/fonts/truetype/takao-gothic/TakaoGothic.ttf",
			"/usr/local/share/fonts/noto/NotoSansCJK-Regular.ttc",
		}
	}
}

func (o *Outline) addFile(path string, system bool) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	collection, err := sfnt.ParseCollectionReaderAt(file)
	if err != nil {
		_ = file.Close()
		return err
	}
	var fallback outlineFace
	for i := 0; i < min(collection.NumFonts(), 16); i++ {
		parsed, err := collection.Font(i)
		if err != nil {
			continue
		}
		face, ok := newOutlineFace(parsed)
		if !ok {
			continue
		}
		// 验证轮廓本身可读。某些 Android 字体的 cmap 可解析，但
		// CFF2 轮廓不受 sfnt 支持，这种情况应继续尝试旧版 CJK 字体。
		if face.hasOutline('あ') && face.hasOutline('漢') {
			o.faces = append(o.faces, face)
			o.files = append(o.files, file)
			return nil
		}
		if !system && fallback.font == nil && (face.hasOutline('漢') || face.hasOutline('A')) {
			fallback = face
		}
	}
	if fallback.font != nil {
		o.faces = append(o.faces, fallback)
		o.files = append(o.files, file)
		return nil
	}
	_ = file.Close()
	return fmt.Errorf("no usable outline font in %s", path)
}

func newOutlineFace(f *sfnt.Font) (outlineFace, bool) {
	em := int(f.UnitsPerEm())
	if em <= 0 {
		return outlineFace{}, false
	}
	metrics, err := f.Metrics(nil, fixed.I(em), imagefont.HintingNone)
	if err != nil {
		return outlineFace{}, false
	}
	height := int64(metrics.Ascent) + int64(metrics.Descent)
	if height <= 0 {
		return outlineFace{}, false
	}
	return outlineFace{font: f, em: int64(fixed.I(em)), height: height}, true
}

func (f outlineFace) hasOutline(r rune) bool {
	index, err := f.font.GlyphIndex(nil, r)
	if err != nil || index == 0 {
		return false
	}
	segments, err := f.font.LoadGlyph(nil, index, fixed.I(16), nil)
	return err == nil && len(segments) > 0
}

func (o *Outline) Close() {
	if o == nil {
		return
	}
	for _, file := range o.files {
		_ = file.Close()
	}
	o.files = nil
	o.faces = nil
	clear(o.cache)
	o.cacheBytes = 0
}

// Glyph 按 Rust 的 ab_glyph 高度定义换算字号，使基线和原版排版使用
// 同一个行高。sfnt 的 ppem 以 em 为单位，需用 ascent + descent 折算。
func (o *Outline) Glyph(character rune, size int32) *GlyphBitmap {
	if o == nil || size > 512 || character == ' ' || character == '\u3000' {
		return nil
	}
	key := glyphKey{character, max(size, 1)}
	if glyph, ok := o.cache[key]; ok {
		return glyph
	}
	var result *GlyphBitmap
	for _, face := range o.faces {
		index, err := face.font.GlyphIndex(&o.buffer, character)
		if err != nil || index == 0 {
			continue
		}
		ppem := fixed.Int26_6((int64(fixed.I(int(key.size)))*face.em + face.height/2) / face.height)
		segments, err := face.font.LoadGlyph(&o.buffer, index, max(ppem, 1), nil)
		if err == nil {
			result = rasterize(segments)
			break
		}
	}
	if result == nil && character >= 0x80 {
		// 没有对应系统字形时，上屏一个可见替代符，脚本字格宽度仍由原文决定。
		result = o.Glyph('?', size)
	}

	bytes := 0
	if result != nil {
		bytes = len(result.Coverage)
	}
	if len(o.cache) >= 4096 || o.cacheBytes+bytes > 4<<20 {
		clear(o.cache)
		o.cacheBytes = 0
	}
	o.cache[key] = result
	o.cacheBytes += bytes
	return result
}

func rasterize(segments sfnt.Segments) *GlyphBitmap {
	bounds := segments.Bounds()
	left, top := bounds.Min.X.Floor(), bounds.Min.Y.Floor()
	width, height := bounds.Max.X.Ceil()-left, bounds.Max.Y.Ceil()-top
	if width <= 0 || height <= 0 || width > 1024 || height > 1024 {
		return nil
	}
	raster := vector.NewRasterizer(width, height)
	raster.DrawOp = draw.Src
	xOrigin, yOrigin := fixed.I(left), fixed.I(top)
	point := func(point fixed.Point26_6) (float32, float32) {
		return float32(point.X-xOrigin) / 64, float32(point.Y-yOrigin) / 64
	}
	for _, segment := range segments {
		x, y := point(segment.Args[0])
		switch segment.Op {
		case sfnt.SegmentOpMoveTo:
			raster.MoveTo(x, y)
		case sfnt.SegmentOpLineTo:
			raster.LineTo(x, y)
		case sfnt.SegmentOpQuadTo:
			endX, endY := point(segment.Args[1])
			raster.QuadTo(x, y, endX, endY)
		case sfnt.SegmentOpCubeTo:
			nextX, nextY := point(segment.Args[1])
			endX, endY := point(segment.Args[2])
			raster.CubeTo(x, y, nextX, nextY, endX, endY)
		}
	}
	mask := image.NewAlpha(image.Rect(0, 0, width, height))
	raster.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	return &GlyphBitmap{Left: left, Top: top, Width: width, Height: height, Coverage: mask.Pix}
}
