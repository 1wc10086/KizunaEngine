package session

import (
	"sort"
	"kizuna/enginego/brand/softpal/gfx"
	"kizuna/enginego/brand/softpal/vm"
)

func (s *Session) bitmapDrawsLocked() []spriteDraw {
	m := s.machine
	if m == nil {
		return nil
	}
	depth := m.ADVDepth()
	if m.HistoryActive() {
		depth = m.HistoryDepth()
	}
	var draws []spriteDraw
	for _, line := range s.bitmapRuns {
		lineDepth := depth
		if line.HasDepth {
			lineDepth = line.Depth
		}
		sprite, ok := s.bitmapLineLocked(line)
		if !ok {
			continue
		}
		if line.HasOpacity {
			sprite.Alpha = int32(line.Opacity)
		}
		if len(line.RevealBands) == 0 {
			draws = append(draws, spriteDraw{sprite: sprite, depth: lineDepth})
			continue
		}
		for _, band := range line.RevealBands {
			left := max(0, line.X+band.Left-sprite.X)
			right := min(sprite.Width, line.X+band.Right-sprite.X)
			if left >= right {
				continue
			}
			fragment := sprite
			fragment.X += left
			fragment.Rect = [4]int32{left, 0, right, sprite.Height}
			fragment.Alpha = int32(band.Opacity)*sprite.Alpha/64
			draws = append(draws, spriteDraw{sprite: fragment, depth: lineDepth})
		}
	}
	if s.showWaitMarkLocked() {
		line := m.ADVVisual(m.Text.Lines[len(m.Text.Lines)-1])
		font := m.Font
		font.Size = line.Size
		x := line.X + font.Measure(line.Text)
		mark := s.waitMarkLocked(x, line.Y+4, m.Font.ExName, line.Color)
		if line.HasOpacity {
			mark.Alpha = int32(line.Opacity)
		}
		draws = append(draws, spriteDraw{sprite:mark, depth:depth})
	}
	sort.SliceStable(draws, func(i,j int) bool { return draws[i].depth < draws[j].depth })
	return draws
}

func (s *Session) showWaitMarkLocked() bool {
	m := s.machine
	return m != nil && m.Text.Visible && m.Text.ShowWaitMark &&
		s.totalMS-m.Text.RevealStartMS >= m.Text.RevealMS && len(m.Text.Lines) != 0
}

type bitmapLineKey struct {
	Text string
	Size int32
	Color, Outline uint32
	FontRevision uint32
	Effect, FontType int32
}

type waitMarkCache struct {
	Name string
	Color uint32
	Frame int
	Sprite vm.Sprite
}

func (s *Session) bitmapLineLocked(line vm.TextLine) (vm.Sprite, bool) {
	font := &s.machine.Font
	key := bitmapLineKey{line.Text, line.Size, line.Color, line.Outline, font.BitmapRevision, font.Effect, font.Type}
	if cached, found := s.bitmapLines[key]; found {
		return placeBitmapLine(cached, line)
	}
	cached, ok := s.rasterizeBitmapLineLocked(line)
	if !ok {
		return vm.Sprite{}, false
	}
	if s.bitmapLines == nil || len(s.bitmapLines) >= 96 {
		s.bitmapLines = make(map[bitmapLineKey]vm.Sprite)
	}
	s.bitmapLines[key] = cached
	return placeBitmapLine(cached, line)
}

func placeBitmapLine(sprite vm.Sprite, line vm.TextLine) (vm.Sprite, bool) {
	if line.ClipWidth > 0 {
		right := min(sprite.Width, line.ClipWidth-sprite.X)
		if right <= 0 {
			return vm.Sprite{}, false
		}
		sprite.Rect = [4]int32{0, 0, right, sprite.Height}
	}
	sprite.X += line.X
	sprite.Y += line.Y
	return sprite, true
}

func (s *Session) rasterizeBitmapLineLocked(line vm.TextLine) (vm.Sprite, bool) {
	font := &s.machine.Font
	bitmap := font.Bitmap(line.Text, line.Size)
	var outline *gfx.OutlineFont
	var baseline int32
	if bitmap != nil {
		baseline = bitmap.Baseline(line.Size)
	} else {
		if !s.outlineProbed {
			s.outlineFont, s.outlineProbed = gfx.OpenOutlineFont(), true
		}
		outline = s.outlineFont
		if outline == nil {
			return vm.Sprite{},false
		}
		baseline = outline.Baseline(line.Size)
	}
	pen := int32(0)
	type placed struct { glyph gfx.BitmapGlyph; x,y int32 }
	glyphs := make([]placed,0,len(line.Text))
	left,top,right,bottom:=int32(0),int32(0),int32(1),line.Size
	for _,ch:=range line.Text {
		if ch!=' ' && ch!='\u3000' {
			var g gfx.BitmapGlyph
			var ok bool
			if bitmap != nil {
				g, ok = bitmap.Glyph(ch,line.Size,font.Registered,true)
			} else {
				g, ok = outline.Glyph(ch,line.Size)
			}
			if !ok { return vm.Sprite{},false }
			x,y:=pen+g.OffsetX,baseline-g.OffsetY
			left,top=min(left,x),min(top,y)
			right,bottom=max(right,x+int32(g.Stride)+4),max(bottom,y+int32(g.Height)+4)
			glyphs=append(glyphs,placed{glyph:g,x:x,y:y})
		}
		pen += font.GlyphAdvance(bitmap,ch,line.Size)
	}
	w,h:=int(right-left),int(bottom-top)
	if w<=0 || h<=0 || int64(w)*int64(h)>16*1024*1024 {
		return vm.Sprite{},false
	}
	pixels:=make([]byte,w*h*4)
	for _, g:=range glyphs {
		gfx.DrawBitmapGlyph(pixels,w,h,int(g.x-left),int(g.y-top),g.glyph,line.Color,line.Outline,font.Effect)
	}
	return vm.Sprite{Surface:pixels,X:left,Y:top,Width:int32(w),Height:int32(h),ScaleX:100,ScaleY:100,Alpha:255},true
}

func (s *Session) waitMarkLocked(x,y int32, name string, color uint32) vm.Sprite {
	var tex *decodedTexture
	if name!="" {
		for _, suffix:=range [...]string{"",".tga",".pgd"} {
			tex=s.loadTexture(name+suffix)
			if tex!=nil { break }
		}
	}
	w,h:=14,14
	frameX:=0
	if tex!=nil {
		w,h=tex.width,tex.height
		if w%h==0 {
			frameX=int(s.totalMS/180)% (w/h) * h
			w=h
		}
	}
	if cached := s.waitMarkCache; cached.Sprite.Surface != nil && cached.Name == name &&
		cached.Color == color && cached.Frame == frameX {
		sprite := cached.Sprite
		sprite.X, sprite.Y = x, y
		return sprite
	}
	pixels:=make([]byte,w*h*4)
	for py:=0;py<h;py++ {
		for px:=0;px<w;px++ {
			coverage:=byte(0)
			if tex!=nil {
				at:=(py*tex.width+frameX+px)*4
				coverage=max(tex.rgba[at],tex.rgba[at+1],tex.rgba[at+2])
			} else if px>=w/2-py/2 && px<w/2+py/2 {
				coverage=255
			}
			at:=(py*w+px)*4
			pixels[at],pixels[at+1],pixels[at+2]=byte(color>>16),byte(color>>8),byte(color)
			pixels[at+3]=byte(uint16(coverage)*uint16(byte(color>>24))/255)
		}
	}
	sprite := vm.Sprite{Surface:pixels,Width:int32(w),Height:int32(h),ScaleX:100,ScaleY:100,Alpha:255}
	s.waitMarkCache = waitMarkCache{Name: name, Color: color, Frame: frameX, Sprite: sprite}
	sprite.X, sprite.Y = x, y
	return sprite
}
