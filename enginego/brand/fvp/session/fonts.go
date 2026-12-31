package session

import (
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"kizuna/enginego/brand/fvp/script"
)

type fvpFontSource struct {
	file   *os.File
	font   *opentype.Font
	family string
	faces  map[int]font.Face
}

type fontGlyphKey struct {
	family string
	size   int
	glyph  rune
}

type measuredGlyph struct {
	face font.Face
	advance, ascent int32
	mask *image.Alpha
	bounds image.Rectangle
	rasterized bool
}

type fvpFonts struct {
	sources []fvpFontSource
	glyphs  map[fontGlyphKey]*measuredGlyph
	lookup  func(int32) (string, bool)
}

func openFVPFonts(dir string, nls script.NLS, lookup func(int32) (string, bool)) *fvpFonts {
	f := &fvpFonts{lookup: lookup, glyphs: make(map[fontGlyphKey]*measuredGlyph)}
	paths := filepath.SplitList(os.Getenv("FVP_FONT"))
	for _, base := range []string{dir, filepath.Join(dir, "fonts")} {
		entries, _ := os.ReadDir(base)
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			switch strings.ToLower(filepath.Ext(entry.Name())) {
			case ".ttf", ".otf", ".ttc":
				paths = append(paths, filepath.Join(base, entry.Name()))
			}
		}
	}
	switch runtime.GOOS {
	case "android":
		paths = append(paths, "/system/fonts/NotoSansCJK-Regular.ttc", "/system/fonts/NotoSerifCJK-Regular.ttc")
	case "windows":
		base := filepath.Join(os.Getenv("WINDIR"), "Fonts")
		paths = append(paths, filepath.Join(base, "msgothic.ttc"), filepath.Join(base, "msmincho.ttc"))
	case "darwin":
		paths = append(paths, "/System/Library/Fonts/ヒラギノ角ゴシック W4.ttc", "/System/Library/Fonts/PingFang.ttc")
	default:
		paths = append(paths, "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/opentype/noto/NotoSerifCJK-Regular.ttc")
	}
	for _, path := range paths {
		f.addFont(path, nls)
	}
	return f
}

func (f *fvpFonts) addFont(path string, nls script.NLS) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	collection, err := opentype.ParseCollectionReaderAt(file)
	if err != nil || collection.NumFonts() == 0 {
		_ = file.Close()
		return
	}
	// The Android collection contains several regional faces. Prefer the
	// script's language for Han variants while keeping game-supplied faces.
	var primary *opentype.Font
	var family string
	region := " JP"
	if nls == script.NlsGBK {
		region = " SC"
	}
	for i := 0; i < collection.NumFonts(); i++ {
		face, err := collection.Font(i)
		if err != nil {
			continue
		}
		name, _ := face.Name(nil, 1) // sfnt NameIDFamily
		if primary == nil || strings.HasSuffix(name, region) {
			primary, family = face, name
		}
		if strings.HasSuffix(name, region) {
			break
		}
	}
	if primary == nil {
		_ = file.Close()
		return
	}
	f.sources = append(f.sources, fvpFontSource{file: file, font: primary, family: family, faces: make(map[int]font.Face)})
}

func (f *fvpFonts) measure(id int32, r rune, size float32) (int32, int32, bool) {
	g := f.glyph(id, r, size)
	if g == nil {
		return 0, 0, false
	}
	return g.advance, g.ascent, true
}

func (f *fvpFonts) glyph(id int32, r rune, size float32) *measuredGlyph {
	family, _ := f.lookup(id)
	size64 := max(64, min(256*64, int(size*64+0.5)))
	key := fontGlyphKey{family, size64, r}
	if cached, ok := f.glyphs[key]; ok {
		return cached
	}
	if len(f.glyphs) >= 2048 {
		clear(f.glyphs)
	}
	// Prefer the named face. Then use FontFallbackSet's general strategy:
	// pick the first CJK/system face that contains the requested glyph.
	for _, exact := range []bool{true, false} {
		for i := range f.sources {
			src := &f.sources[i]
			if strings.EqualFold(src.family, family) != exact {
				continue
			}
			index, err := src.font.GlyphIndex(nil, r)
			if err != nil || index == 0 {
				continue
			}
			face := src.faces[size64]
			if face == nil {
				if len(src.faces) >= 16 {
					for _, old := range src.faces {
						_ = old.Close()
					}
					clear(src.faces)
					clear(f.glyphs)
				}
				face, err = opentype.NewFace(src.font, &opentype.FaceOptions{Size: float64(size64)/64, DPI: 72})
				if err != nil {
					continue
				}
				src.faces[size64] = face
			}
			advance, _ := face.GlyphAdvance(r)
			g := &measuredGlyph{face: face, advance: int32(advance.Ceil()), ascent: int32(face.Metrics().Ascent.Ceil())}
			f.glyphs[key] = g
			return g
		}
	}
	f.glyphs[key] = nil
	return nil
}

func (f *fvpFonts) mask(id int32, r rune, size float32) (*image.Alpha, image.Rectangle) {
	g := f.glyph(id, r, size)
	if g == nil {
		return nil, image.Rectangle{}
	}
	if !g.rasterized {
		g.rasterized = true
		bounds, mask, origin, _, ok := g.face.Glyph(fixed.Point26_6{}, r)
		if ok && !bounds.Empty() {
			g.bounds = bounds
			g.mask = image.NewAlpha(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
			draw.Draw(g.mask, g.mask.Bounds(), mask, origin, draw.Src)
		}
	}
	return g.mask, g.bounds
}

func (f *fvpFonts) close() {
	if f == nil {
		return
	}
	for _, source := range f.sources {
		for _, face := range source.faces {
			_ = face.Close()
		}
		_ = source.file.Close()
	}
}
