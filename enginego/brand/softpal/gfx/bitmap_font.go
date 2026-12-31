package gfx

import (
	"encoding/binary"
	"errors"

	"kizuna/enginego/brand/softpal/format"
)

type BitmapFont struct {
	data []byte
	lookupEnd int
	height, ascent int32
	nls format.Nls
}

type BitmapGlyph struct {
	OffsetX, OffsetY int32
	Advance int32
	Stride, Height int
	Coverage []byte
}

const coverageLimit = 16 * 1024 * 1024

// ParseBitmapFont checks the lookup offsets once so glyph lookup can borrow
// immutable coverage from the original PAL resource at its native size.
func ParseBitmapFont(data []byte, nls format.Nls) (*BitmapFont, error) {
	const footerSize = 56
	if len(data) < 0x84+footerSize {
		return nil, errors.New("PAL font table or footer is missing")
	}
	footer := len(data)-footerSize
	tableEnd := uint64(fontWord(data, 0x80))
	if tableEnd < 0x84 || tableEnd > uint64(footer) || tableEnd%4 != 0 {
		return nil, errors.New("PAL font table length is invalid")
	}
	for i:=0; i<int(tableEnd); i+=4 {
		offset := uint64(fontWord(data, i))
		if offset == 0 { continue }
		if offset < tableEnd || offset+24 > uint64(footer) {
			return nil, errors.New("PAL font glyph header is outside the resource")
		}
		at := int(offset)
		w,h,n := uint64(fontWord(data, at)),uint64(fontWord(data, at+4)),uint64(fontWord(data, at+20))
		if n > coverageLimit || offset+24+n > uint64(footer) ||
			(n != 0 && (h == 0 || (n/h)&^3 == 0 || (n/h)&^3 < w || ((n/h)&^3)*h != n)) {
			return nil, errors.New("PAL font glyph coverage is invalid")
		}
	}
	height := int32(fontWord(data,footer))
	if height <= 0 { return nil, errors.New("PAL font cell height is invalid") }
	return &BitmapFont{data:data,lookupEnd:int(tableEnd),height:height,ascent:int32(fontWord(data,footer+4)),nls:nls},nil
}

func fontWord(data []byte, at int) uint32 { return binary.LittleEndian.Uint32(data[at:]) }

func (f *BitmapFont) glyphOffset(ch rune) int {
	if ch >= 0 && ch < 128 {
		if int(ch)*4 >= f.lookupEnd { return 0 }
		return int(fontWord(f.data,int(ch)*4))
	}
	encoded, err := f.nls.Encode(string(ch))
	if err != nil { return 0 }
	var slot int
	switch len(encoded) {
	case 1: slot = int(encoded[0])
	case 2: slot = int(encoded[0]+0x80)*255+int(encoded[1])
	default: return 0
	}
	if slot*4 >= f.lookupEnd { return 0 }
	return int(fontWord(f.data,slot*4))
}

func (f *BitmapFont) Baseline(size int32) int32 {
	return int32(float32(f.ascent)*float32(size)/float32(f.height))
}

func (f *BitmapFont) Glyph(ch rune, size int32, registered, raster bool) (BitmapGlyph, bool) {
	at := f.glyphOffset(ch)
	if at == 0 || size <= 0 { return BitmapGlyph{}, false }
	if size > 2048 { return BitmapGlyph{}, false }
	g := BitmapGlyph{
		OffsetX:int32(fontWord(f.data,at+8)), OffsetY:int32(fontWord(f.data,at+12)),
		Advance:int32(int16(binary.LittleEndian.Uint16(f.data[at+16:]))),
	}
	n, h := int(fontWord(f.data, at+20)), int(fontWord(f.data, at+4))
	if n == 0 { return g, true }
	stride := (n/h)&^3
	if size == f.height {
		g.Stride,g.Height = stride,h
		if raster { g.Coverage = f.data[at+24:at+24+n] }
		return g,true
	}
	scale := float32(size)/float32(f.height)
	w, scaledH := max(1,int(float32(stride)*scale)),max(1,int(float32(h)*scale))
	if !registered { w = (w+3)&^3 }
	scaledStride := (w+3)&^3
	if int64(scaledStride)*int64(scaledH) > coverageLimit { return BitmapGlyph{},false }
	g.OffsetX = nonzeroSigned(int32(float32(g.OffsetX)*scale))
	g.OffsetY = nonzeroSigned(int32(float32(g.OffsetY)*scale))
	g.Advance = max(int32(w), nonzeroSigned(int32(float32(g.Advance)*scale)))
	g.Stride,g.Height = scaledStride,scaledH
	if raster {
		g.Coverage = make([]byte, scaledStride*scaledH)
		resampleGlyph(g.Coverage, scaledStride, w, scaledH, f.data[at+24:at+24+n], stride, h)
	}
	return g,true
}

func nonzeroSigned(x int32) int32 {
	if x == 0 { return 1 }
	return x
}

// PAL's bilinear coverage scaler uses 8-bit fractions, zero-valued
// right/bottom neighbors and the source stride including row padding.
func resampleGlyph(dst []byte, stride, width, height int, src []byte, sw, sh int) {
	dx,dy := int(256/(float32(width)/float32(sw))),int(256/(float32(height)/float32(sh)))
	at := func(x,y int) int {
		if x >= sw || y >= sh { return 0 }
		return int(src[y*sw+x])
	}
	for y:=0; y<height; y++ {
		yf:=y*dy
		iy,fy:=yf>>8,yf&255
		for x:=0; x<width; x++ {
			xf:=x*dx
			ix,fx:=xf>>8,xf&255
			top := (256-fx)*at(ix,iy)+fx*at(ix+1,iy)
			bottom := (256-fx)*at(ix,iy+1)+fx*at(ix+1,iy+1)
			dst[y*stride+x] = byte(((256-fy)*top+fy*bottom)>>16)
		}
	}
}

// DrawBitmapGlyph applies the original six-bit coverage stamp and effect
// masks. Out-of-surface writes are clipped before indexing the pixel buffer.
func DrawBitmapGlyph(dst []byte, width, height, x, y int, glyph BitmapGlyph, color, outline uint32, effect int32) {
	stamp := func(dx,dy int, argb uint32, mode int) {
		rgb := [3]byte{byte(argb>>16),byte(argb>>8),byte(argb)}
		for i,coverage := range glyph.Coverage {
			if coverage == 0 { continue }
			px,py:=x+dx+i%glyph.Stride,y+dy+i/glyph.Stride
			if px<0 || py<0 || px>=width || py>=height { continue }
			a:=byte(coverage*4-1)
			pixel:=dst[(py*width+px)*4:][:4]
			if mode==1 {
				for c:=range rgb { pixel[c] |= rgb[c] }
				pixel[3] |= byte(argb>>24)|a
			} else if mode==0 || a==255 || pixel[3]==0 {
				copy(pixel,rgb[:])
				pixel[3]=byte(argb>>24)|a
			} else {
				for c,v:=range rgb { pixel[c]=byte((int(v)*int(a)+int(pixel[c])*(255-int(a)))>>8) }
				pixel[3]=byte((255*int(a)+int(pixel[3])*(255-int(a)))>>8)
			}
		}
	}
	offset:=1
	switch effect {
	case 1:
		for _,p:=range [][2]int{{1,0},{0,1},{2,1},{1,2}} { stamp(p[0],p[1],outline,1) }
	case 2:
		stamp(2,2,outline,0)
	case 3:
		offset=2
		for dy:=-2;dy<=2;dy++ {
			for dx:=-2;dx<=2;dx++ {
				if max(dx,-dx)+max(dy,-dy)<=2 && (dx!=0 || dy!=0) { stamp(dx+2,dy+2,outline,1) }
			}
		}
	}
	stamp(offset,offset,color,2)
}
