package engine

import (
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"kizuna/enginego/brand/minori/text"
	"kizuna/enginego/core"
)

// nativeFont supplies the reference engine's real glyph advances and baseline.
// Keep one face per size for the lifetime of the session; repeated glyphs use
// the same rasterizer instead of reopening the font for every frame.
type nativeFont struct {
	source *opentype.Font
	name string
	faces map[int32]font.Face
}

func parseNativeFont(data []byte,name string,index int) *nativeFont {
	if len(data)==0 { return nil }
	collection,err:=opentype.ParseCollection(data)
	if err!=nil { return nil }
	if index<0 || index>=collection.NumFonts() { index=0 }
	source,err:=collection.Font(index)
	if err!=nil { return nil }
	return &nativeFont{source:source,name:name,faces:make(map[int32]font.Face)}
}

// Game-provided fonts outrank the platform face just as in the reference VFS.
// Use the Android collection's Japanese face or Simplified Chinese face as
// appropriate; on other platforms the host can still present text runs.
func (r *Runtime) loadNativeFont() {
	if r.Vfs!=nil {
		if data,name,ok:=r.Vfs.OverrideFont();ok {
			r.font=parseNativeFont(data,name,0)
		}
		if r.font==nil {
			if data,name,ok:=r.Vfs.GameFont();ok {
				r.font=parseNativeFont(data,name,0)
			}
		}
	}
	if r.font==nil {
		for _,path:=range []string{"/system/fonts/NotoSansCJK-Regular.ttc",filepath.Join(os.Getenv("WINDIR"),"Fonts","msgothic.ttc")} {
			data,err:=os.ReadFile(path)
			if err!=nil { continue }
			index:=0
			if r.Vfs!=nil && r.Vfs.IsChinese() { index=2 }
			r.font=parseNativeFont(data,filepath.Base(path),index)
			if r.font!=nil { break }
		}
	}
}

func (f *nativeFont) face(size int32) font.Face {
	if size<=0 { return nil }
	if face:=f.faces[size];face!=nil { return face }
	face,err:=opentype.NewFace(f.source,&opentype.FaceOptions{Size:float64(size),DPI:72,Hinting:font.HintingNone})
	if err!=nil { return nil }
	f.faces[size]=face
	return face
}

func (f *nativeFont) Advance(r rune,size float32) float32 {
	if face:=f.face(int32(math.Round(float64(size))));face!=nil {
		if advance,ok:=face.GlyphAdvance(r);ok { return float32(advance)/64 }
	}
	return (text.HeuristicMetrics{}).Advance(r,size)
}

func (f *nativeFont) Ascent(size float32) float32 {
	if face:=f.face(int32(math.Round(float64(size))));face!=nil {
		return float32(face.Metrics().Ascent)/64
	}
	return (text.HeuristicMetrics{}).Ascent(size)
}

func (r *Runtime) textMetrics() text.Metrics {
	if r.font!=nil { return r.font }
	return text.HeuristicMetrics{}
}

func (f *nativeFont) close() {
	for _,face:=range f.faces { _=face.Close() }
}

// Draw the positioned text runs directly on the opaque stage. Missing glyphs
// retain their individual TextRun so the platform fallback can display them.
func (r *Runtime) rasterizeText() {
	if r.font==nil || r.surface==nil { return }
	dst:=&image.RGBA{Pix:r.surface.Pix,Stride:r.surface.W*4,Rect:image.Rect(0,0,r.surface.W,r.surface.H)}
	var fallback []core.TextRun
	for _,run:=range r.collector.Runs() {
		face:=r.font.face(run.Size)
		if face==nil { fallback=append(fallback,run);continue }
		available:=true
		for _,ch:=range run.Text {
			if _,ok:=face.GlyphAdvance(ch);!ok { available=false;break }
		}
		if !available { fallback=append(fallback,run);continue }
		draw:=func(x,y int32,argb uint32) {
			c:=color.NRGBA{R:uint8(argb>>16),G:uint8(argb>>8),B:uint8(argb),A:uint8(argb>>24)}
			drawer:=font.Drawer{Dst:dst,Src:image.NewUniform(c),Face:face,Dot:fixed.P(int(x),int(y))}
			drawer.DrawString(run.Text)
		}
		if run.ShadowColor!=0 {
			draw(run.X+run.ShadowX,run.Y+run.ShadowY,run.ShadowColor)
		}
		draw(run.X,run.Y,run.Color)
	}
	r.collector.Reset()
	for _,run:=range fallback { r.collector.AddCore(run) }
}

var _ text.Metrics = (*nativeFont)(nil)
