package textops

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/runtime"
)

type fontKey struct {
	family string
	height, width int
	bold, italic bool
}

type fontGlyphKey struct {
	style fontKey
	r rune
}

type textGlyphKey struct {
	style fontKey
	text string
}

type fontGlyph struct {
	mask runtime.GlyphMask
	advance, height int
}

// Fonts owns the font handles and glyph cache for one SCN session. OpenType
// files are read by offset so large system collections stay backed by disk.
type Fonts struct {
	files []*os.File
	families map[string]*opentype.Font
	faces map[fontKey]font.Face
	cache map[fontGlyphKey]fontGlyph
	textCache map[textGlyphKey]fontGlyph
	system, latin *opentype.Font
	initialized bool
	cacheBytes int
}

func NewFonts() *Fonts {
	return &Fonts{
		families: make(map[string]*opentype.Font),
		faces: make(map[fontKey]font.Face),
		cache: make(map[fontGlyphKey]fontGlyph),
		textCache: make(map[textGlyphKey]fontGlyph),
	}
}

func (f *Fonts) Close() {
	for _, face := range f.faces {
		_ = face.Close()
	}
	for _, file := range f.files {
		_ = file.Close()
	}
	clear(f.faces)
	clear(f.families)
	clear(f.cache)
	clear(f.textCache)
	f.files = nil
	f.system, f.latin = nil, nil
}

func fontFamily(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= '！' && r <= '～' {
			r -= '！' - '!'
		}
		if unicode.IsSpace(r) || r == '@' {
			return -1
		}
		return unicode.ToLower(r)
	}, name)
}

func (f *Fonts) addCollection(collection *opentype.Collection) int {
	count := 0
	for i := 0; i < min(collection.NumFonts(), 64); i++ {
		face, err := collection.Font(i)
		if err != nil {
			continue
		}
		if _, found := f.families[""]; !found {
			f.families[""] = face
		}
		for _, id := range [...]sfnt.NameID{sfnt.NameIDFamily, sfnt.NameIDFull, sfnt.NameIDPostScript} {
			if name, err := face.Name(nil, id); err == nil && name != "" {
				f.families[fontFamily(name)] = face
			}
		}
		count++
	}
	return count
}

// AddMemoryFonts implements AddFontMemResourceEx for SCN-owned font bytes.
func (f *Fonts) AddMemoryFonts(data []byte) int {
	collection, err := opentype.ParseCollection(data)
	if err != nil {
		return 0
	}
	count := f.addCollection(collection)
	if count != 0 {
		f.clearCache()
	}
	return count
}

func (f *Fonts) clearCache() {
	for _, face := range f.faces {
		_ = face.Close()
	}
	clear(f.faces)
	clear(f.cache)
	clear(f.textCache)
	f.cacheBytes = 0
}

func (f *Fonts) initialize() {
	if f.initialized {
		return
	}
	f.initialized = true
	f.latin, _ = opentype.Parse(goregular.TTF)
	// Prefer a Japanese CJK face. New Android releases can use CFF2 for
	// Noto Sans, so try the CFF1 serif and vendor TrueType faces too.
	// Collections put the Japanese Noto face first.
	for _, path := range []string{
		filepath.Join(os.Getenv("WINDIR"), "Fonts", "msgothic.ttc"),
		"/system/fonts/NotoSansCJK-Regular.ttc",
		"/system/fonts/NotoSansJP-Regular.otf",
		"/system/fonts/NotoSerifCJK-Regular.ttc",
		"/system/fonts/SysSans-Hant-Regular.ttf",
		"/system/fonts/SysSans-Hans-Regular.ttf",
		"/System/Library/Fonts/ヒラギノ角ゴシック W3.ttc",
		"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/opentype/ipa-gothic/ipag.ttf",
	} {
		if !filepath.IsAbs(path) {
			continue
		}
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		collection, err := opentype.ParseCollectionReaderAt(file)
		if err == nil && collection.NumFonts() != 0 {
			face, err := collection.Font(0)
			if err == nil && usableJapaneseFont(face) {
				f.system = face
				f.files = append(f.files, file)
				break
			}
		}
		_ = file.Close()
	}
}

// glyphText assembles a translated cell that may represent two letters or a
// grapheme. Keep its mask reusable across measurement and drawing passes.
func (f *Fonts) glyphText(rec *record, text string) (fontGlyph, bool) {
	first, size := utf8.DecodeRuneInString(text)
	if size == len(text) {
		return f.glyph(rec, first)
	}
	key := textGlyphKey{
		style: fontKey{fontFamily(rec.face), rec.height, rec.width, rec.weight >= 600, rec.italic != 0},
		text: text,
	}
	if glyph, ok := f.textCache[key]; ok {
		return glyph, true
	}
	type part struct {
		mask runtime.GlyphMask
		x int
	}
	var local [4]part
	parts := local[:0]
	var bounds render.Rect
	advance, height := 0, 0
	for _, r := range text {
		glyph, ok := f.glyph(rec, r)
		if !ok {
			return fontGlyph{}, false
		}
		mask := glyph.mask
		parts = append(parts, part{mask, advance + mask.Left})
		bounds = bounds.Union(render.RectOf(advance+mask.Left, mask.Top, mask.Width, mask.Height))
		advance += glyph.advance
		height = max(height, glyph.height)
	}
	w, h := bounds.Width(), bounds.Height()
	if w < 0 || h < 0 || w > 2048 || h > 2048 || w*h > 1<<20 {
		return fontGlyph{}, false
	}
	pixels := make([]byte, w*h)
	for _, part := range parts {
		for y := 0; y < part.mask.Height; y++ {
			at := (part.mask.Top-bounds.T+y)*w + part.x-bounds.L
			for x := 0; x < part.mask.Width; x++ {
				pixels[at+x] = max(pixels[at+x], part.mask.Coverage[y*part.mask.Width+x])
			}
		}
	}
	out := fontGlyph{
		mask: runtime.GlyphMask{Width: w, Height: h, Left: bounds.L, Top: bounds.T, Coverage: pixels},
		advance: advance, height: height,
	}
	if len(f.textCache) < 512 && f.cacheBytes+len(pixels) <= 4<<20 {
		f.textCache[key] = out
		f.cacheBytes += len(pixels)
	}
	return out, true
}

func (f *Fonts) glyph(rec *record, r rune) (fontGlyph, bool) {
	f.initialize()
	height := rec.height
	if height < 0 {
		height = -height
	}
	if height == 0 {
		height = 16
	}
	if height > 512 || rec.width > 512 {
		return fontGlyph{}, false
	}
	key := fontKey{fontFamily(rec.face), height, max(rec.width, 0), rec.weight >= 600, rec.italic != 0}
	glyphKey := fontGlyphKey{key, r}
	if known, ok := f.cache[glyphKey]; ok {
		return known, true
	}
	if len(f.cache)+len(f.textCache) >= 4096 || f.cacheBytes >= 4<<20 || len(f.faces) >= 64 {
		f.clearCache()
	}

	source := f.families[key.family]
	if !hasGlyph(source, r) {
		source = f.system
	}
	if !hasGlyph(source, r) {
		source = f.latin
	}
	if !hasGlyph(source, r) {
		return fontGlyph{}, false
	}
	// Store sizes by source as well, since the same requested face may
	// fall back on a per-character basis.
	faceKey := key
	switch source {
	case f.system:
		faceKey.family = "\x00system"
	case f.latin:
		faceKey.family = "\x00latin"
	}
	face := f.faces[faceKey]
	if face == nil {
		face, _ = opentype.NewFace(source, &opentype.FaceOptions{
			Size: float64(height), DPI: 72, Hinting: font.HintingFull,
		})
		if face == nil {
			return fontGlyph{}, false
		}
		f.faces[faceKey] = face
	}
	ascent := face.Metrics().Ascent.Ceil()
	box, mask, origin, advance, ok := face.Glyph(fixed.P(0, ascent), r)
	if !ok {
		return fontGlyph{}, false
	}
	advancePx := advance.Round()
	w, h := box.Dx(), box.Dy()
	left := box.Min.X
	if key.width > 0 && advancePx > 0 {
		target := key.width
		if r < 0x80 {
			target = max(target/2, 1)
		}
		w = (w*target + advancePx-1)/advancePx
		left = left*target/advancePx
		advancePx = target
	}
	if w < 0 || w > 2048 || h < 0 || h > 2048 || w*h > 1<<20 {
		return fontGlyph{}, false
	}
	shear, embolden := 0, 0
	if key.italic {
		shear = (h+3)/4
	}
	if key.bold && w != 0 {
		embolden = max(1, height/24)
	}
	stride := w + shear + embolden
	bits := make([]byte, stride*h)
	for y := 0; y < h && w > 0; y++ {
		shift := 0
		if shear != 0 {
			shift = (h-1-y)/4
		}
		for x := 0; x < w; x++ {
			_, _, _, a := mask.At(origin.X+x*box.Dx()/w, origin.Y+y).RGBA()
			coverage := byte((a*64 + 32767)/65535)
			pos := y*stride + x + shift
			for extra := 0; extra <= embolden; extra++ {
				bits[pos+extra] = max(bits[pos+extra], coverage)
			}
		}
	}
	out := fontGlyph{
		mask: runtime.GlyphMask{Width: stride, Height: h, Left: left, Top: box.Min.Y, Coverage: bits},
		advance: advancePx, height: height,
	}
	f.cache[glyphKey] = out
	f.cacheBytes += len(bits)
	return out, true
}

func usableJapaneseFont(face *opentype.Font) bool {
	var buffer sfnt.Buffer
	for _, r := range "あ漢" {
		index, err := face.GlyphIndex(&buffer, r)
		if err != nil || index == 0 {
			return false
		}
		if _, err := face.LoadGlyph(&buffer, index, fixed.I(16), nil); err != nil {
			return false
		}
	}
	return true
}

func hasGlyph(f *opentype.Font, r rune) bool {
	if f == nil {
		return false
	}
	index, err := f.GlyphIndex(nil, r)
	return err == nil && index != 0
}
