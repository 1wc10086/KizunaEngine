package gfx

import (
	"os"
	"path/filepath"
	"runtime"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

type outlineGlyphKey struct {
	character rune
	size int32
}

type OutlineFont struct {
	source *opentype.Font
	file *os.File
	faces map[int32]font.Face
	glyphs map[outlineGlyphKey]BitmapGlyph
	advances map[outlineGlyphKey]int32
}

// OpenOutlineFont uses operating-system fonts, keeping TTC data file-backed.
// Probe an actual Japanese outline because some devices expose a CFF2 font
// whose character map can be read but whose outlines cannot be rasterized.
func OpenOutlineFont() *OutlineFont {
	var paths []string
	switch runtime.GOOS {
	case "android":
		paths = []string{"/system/fonts/NotoSansCJK-Regular.ttc", "/system/fonts/NotoSansJP-Regular.otf",
			"/system/fonts/NotoSerifCJK-Regular.ttc", "/system/fonts/DroidSansJapanese.ttf",
			"/system/fonts/DroidSansFallbackFull.ttf", "/system/fonts/DroidSansFallback.ttf"}
	case "windows":
		dir := filepath.Join(os.Getenv("WINDIR"), "Fonts")
		paths = []string{filepath.Join(dir,"msgothic.ttc"),filepath.Join(dir,"meiryo.ttc")}
	case "darwin", "ios":
		paths = []string{"/System/Library/Fonts/ヒラギノ角ゴシック W4.ttc", "/System/Library/Fonts/Supplemental/Osaka.ttf"}
	default:
		paths = []string{"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc", "/usr/share/fonts/truetype/fonts-japanese-gothic.ttf"}
	}
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		collection, err := opentype.ParseCollectionReaderAt(file)
		if err == nil {
			for i:=0; i<min(16,collection.NumFonts()); i++ {
				source, err := collection.Font(i)
				if err != nil {
					continue
				}
				index, err := source.GlyphIndex(nil,'あ')
				if err != nil || index == 0 {
					continue
				}
				segments, err := source.LoadGlyph(nil,index,fixed.I(20),nil)
				if err == nil && len(segments) > 0 {
					return &OutlineFont{source:source,file:file,faces:make(map[int32]font.Face),glyphs:make(map[outlineGlyphKey]BitmapGlyph),advances:make(map[outlineGlyphKey]int32)}
				}
			}
		}
		_ = file.Close()
	}
	return nil
}

func (f *OutlineFont) Close() {
	if f == nil {
		return
	}
	for _, face := range f.faces {
		_ = face.Close()
	}
	_ = f.file.Close()
}

func (f *OutlineFont) face(size int32) font.Face {
	if f == nil || size <= 0 || size > 256 {
		return nil
	}
	if face := f.faces[size]; face != nil {
		return face
	}
	if len(f.faces) >= 16 {
		for _, face := range f.faces {
			_ = face.Close()
		}
		clear(f.faces)
	}
	face, err := opentype.NewFace(f.source,&opentype.FaceOptions{Size:float64(size),DPI:72})
	if err != nil {
		return nil
	}
	f.faces[size]=face
	return face
}

func (f *OutlineFont) Baseline(size int32) int32 {
	if face := f.face(size); face != nil {
		return int32(face.Metrics().Ascent.Ceil())
	}
	return size
}

// Convert 8-bit outline coverage into PAL's 0..64 coverage values. Cached
// glyphs own the copied mask because opentype reuses its rasterizer buffer.
func (f *OutlineFont) Glyph(ch rune, size int32) (BitmapGlyph,bool) {
	face := f.face(size)
	if face == nil {
		return BitmapGlyph{},false
	}
	key := outlineGlyphKey{ch,size}
	if glyph, ok := f.glyphs[key]; ok {
		return glyph,true
	}
	bounds, mask, origin, advance, ok := face.Glyph(fixed.Point26_6{},ch)
	if !ok {
		return BitmapGlyph{},false
	}
	w,h := bounds.Dx(),bounds.Dy()
	if w < 0 || h < 0 || w > 1024 || h > 1024 {
		return BitmapGlyph{},false
	}
	stride := (w+3)&^3
	glyph := BitmapGlyph{OffsetX:int32(bounds.Min.X),OffsetY:int32(-bounds.Min.Y),Advance:int32(advance.Round()),
		Stride:stride,Height:h,Coverage:make([]byte,stride*h)}
	for y:=0;y<h;y++ {
		for x:=0;x<w;x++ {
			_,_,_,alpha := mask.At(origin.X+x,origin.Y+y).RGBA()
			glyph.Coverage[y*stride+x]=byte((alpha*64+32767)/65535)
		}
	}
	if len(f.glyphs)>=2048 {
		clear(f.glyphs)
	}
	f.glyphs[key]=glyph
	return glyph,true
}

// Advance is shared by layout and the cached glyph surface, so reveal
// thresholds and rendering use the same measured character boundaries.
func (f *OutlineFont) Advance(ch rune,size int32)(int32,bool) {
	face:=f.face(size)
	if face==nil {return 0,false}
	key:=outlineGlyphKey{ch,size}
	if advance,ok:=f.advances[key];ok {return advance,true}
	advance,ok:=face.GlyphAdvance(ch)
	if !ok {return 0,false}
	value:=int32(advance.Round())
	if len(f.advances)>=8192 {clear(f.advances)}
	f.advances[key]=value
	return value,true
}
