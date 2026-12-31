package vm

import (
	"os"
	"path/filepath"
	"runtime"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
)

type dcTypeface struct {
	source *opentype.Font
	faces  map[int32]font.Face
	file   *os.File
}

type dcFonts struct {
	sources []dcTypeface
}

// These faces are loaded only when the script or a save capture needs
// actual glyph pixels. Normal gameplay still sends positioned glyphs to Flutter.
func (s *Sys) drawingFonts() *dcFonts {
	if s.dcFonts != nil {
		return s.dcFonts
	}
	fonts := &dcFonts{}
	paths := filepath.SplitList(os.Getenv("REALLIVE_FONT"))
	switch runtime.GOOS {
	case "android":
		paths = append(paths, "/system/fonts/NotoSansCJK-Regular.ttc", "/system/fonts/NotoSansCJKjp-Regular.otf")
	case "windows":
		root := filepath.Join(os.Getenv("WINDIR"), "Fonts")
		paths = append(paths, filepath.Join(root, "msgothic.ttc"), filepath.Join(root, "meiryo.ttc"))
	case "darwin":
		paths = append(paths, "/System/Library/Fonts/ヒラギノ角ゴシック W4.ttc")
	default:
		paths = append(paths, "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc", "/usr/share/fonts/truetype/fonts-japanese-gothic.ttf")
	}
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		collection, err := opentype.ParseCollectionReaderAt(file)
		if err != nil || collection.NumFonts() == 0 {
			_ = file.Close()
			continue
		}
		source, _ := collection.Font(0)
		for index := 0; index < min(8, collection.NumFonts()); index++ {
			candidate, err := collection.Font(index)
			if err == nil {
				if glyph, _ := candidate.GlyphIndex(nil, 'あ'); glyph != 0 {
					source = candidate
					break
				}
			}
		}
		if source == nil {
			_ = file.Close()
			continue
		}
		fonts.sources = append(fonts.sources, dcTypeface{source: source, file: file})
		if len(fonts.sources) == 4 {
			break
		}
	}
	if latin, err := opentype.Parse(goregular.TTF); err == nil {
		fonts.sources = append(fonts.sources, dcTypeface{source: latin})
	}
	s.dcFonts = fonts
	return fonts
}

func (s *Sys) ReleaseDrawingFonts() {
	if s.dcFonts == nil {
		return
	}
	for _, source := range s.dcFonts.sources {
		for _, face := range source.faces {
			_ = face.Close()
		}
		if source.file != nil {
			_ = source.file.Close()
		}
	}
	s.dcFonts = nil
}

func (f *dcFonts) face(r rune, size int32) font.Face {
	for i := range f.sources {
		source := &f.sources[i]
		index, err := source.source.GlyphIndex(nil, r)
		if err != nil || index == 0 {
			continue
		}
		if existing := source.faces[size]; existing != nil {
			return existing
		}
		if len(source.faces) >= 32 {
			for _, face := range source.faces {
				_ = face.Close()
			}
			clear(source.faces)
		}
		face, err := opentype.NewFace(source.source, &opentype.FaceOptions{Size: float64(size), DPI: 72})
		if err == nil {
			if source.faces == nil {
				source.faces = make(map[int32]font.Face)
			}
			source.faces[size] = face
			return face
		}
	}
	return nil
}

// PaintSceneGlyph rasterizes a scene glyph before an opaque movie can cover it.
func (s *Sys) PaintSceneGlyph(dst *gfx.Surface, glyph SelPaintOp) {
	s.paintDCGlyph(dst, glyph)
}

func (s *Sys) paintDCGlyph(dst *gfx.Surface, glyph SelPaintOp) {
	size := clamp(glyph.Size, 1, 256)
	face := s.drawingFonts().face(glyph.Char, size)
	if face == nil || glyph.Alpha == 0 {
		return
	}
	draw := func(x, y int32, rgb [3]uint8) {
		bounds, mask, origin, _, ok := face.Glyph(fixed.P(int(x), int(y)+face.Metrics().Ascent.Ceil()), glyph.Char)
		if !ok {
			return
		}
		for py := max(0, bounds.Min.Y); py < min(int(dst.Height), bounds.Max.Y); py++ {
			for px := max(0, bounds.Min.X); px < min(int(dst.Width), bounds.Max.X); px++ {
				_, _, _, coverage := mask.At(origin.X+px-bounds.Min.X, origin.Y+py-bounds.Min.Y).RGBA()
				alpha := (coverage >> 8) * uint32(glyph.Alpha) / 255
				if alpha == 0 {
					continue
				}
				at := (py*int(dst.Width) + px) * 4
				remaining := uint32(dst.RGBA[at+3]) * (255 - alpha) / 255
				total := alpha + remaining
				for c := range rgb {
					dst.RGBA[at+c] = uint8((uint32(rgb[c])*alpha + uint32(dst.RGBA[at+c])*remaining) / total)
				}
				dst.RGBA[at+3] = uint8(total)
			}
		}
	}
	if glyph.Shadow != nil {
		draw(glyph.X+1, glyph.Y+1, *glyph.Shadow)
	}
	draw(glyph.X, glyph.Y, [3]uint8{glyph.Colour[0], glyph.Colour[1], glyph.Colour[2]})
}

func grpTextout(m *Machine, args grpArgs) error {
	value, err := args.str(m, 0)
	if err != nil {
		return err
	}
	v, err := grpInts(m, args, 1, 4)
	if err != nil {
		return err
	}
	colour, err := args.rgb(m, 5)
	if err != nil {
		return err
	}
	target, err := m.Sys.Gfx.DCMut(v[2])
	if err != nil {
		return err
	}
	x, size := v[0], max(1, v[3])
	for _, c := range value {
		m.Sys.paintDCGlyph(target, SelPaintOp{Char: c, X: x, Y: v[1], Size: size, Colour: colour, Alpha: 255})
		x += int32(format.CellWidth(c)) * size / 2
	}
	return nil
}
