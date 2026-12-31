package render

// Sprite is one 32-byte sprite-list entry of the scripting engine. Tint is
// the raw +0x1C word: its low byte is blue, then green, then red (the order
// FUN_0044346A reads). Flags keep the original layout: bit 31 shown, bits
// 28-30 the blend mode and bits 0-8 the alpha.
type Sprite struct {
	Picture  *Picture
	Frame    int
	Flags     uint32
	Priority  uint32
	X, Y      int
	Value     int
	Tint      uint32
}

// Sprite flag masks.
const (
	SpriteShown     uint32 = 0x80000000
	SpriteBlend     uint32 = 0x70000000
	SpriteAlphaMask uint32 = 0x1FF
)

// Shown reports whether bit 31 is set.
func (s *Sprite) Shown() bool { return s.Flags&SpriteShown != 0 }

// spriteDrawable mirrors ScnVm::SpriteDrawable. It may remove a blend bit
// when the alpha makes the blend indistinguishable from a copy.
func spriteDrawable(flags *uint32) bool {
	if *flags&0x0C000000 != 0 {
		return true
	}
	mode := *flags & 0x70000000
	alpha := *flags & 0x1FF
	switch mode {
	case 0:
		return true
	case 0x10000000:
		return alpha != 0
	case 0x40000000:
		if alpha == 0 {
			return false
		}
		if alpha >= 0x100 {
			*flags &^= 0x70000000
		}
		return true
	case 0x50000000, 0x60000000, 0x70000000:
		return alpha != 0
	default: // 0x20000000 and 0x30000000
		if alpha == 0 {
			*flags &^= 0x70000000
		}
		return true
	}
}

type composeTarget struct {
	dst             *Surface
	originX, originY int
	width, height    int
}

// Compose draws a sprite list into a 24-bit surface, following
// FUN_00439E10: shown entries only, in increasing unsigned priority, list
// order for equal priorities, each frame clipped to the target.
//
// order is optional scratch storage. Pass a slice of capacity len(sprites)
// to keep the frame loop allocation-free; nil is accepted for a one-shot call.
func Compose(dst *Surface, sprites []Sprite, clip *Rect, order []int) error {
	if dst == nil || dst.BPP != 3 {
		return errComposeBPP
	}
	if len(sprites) == 0 {
		return nil
	}
	target := composeTarget{dst: dst, width: dst.Width, height: dst.Height}
	if clip != nil {
		c := (*clip).Clip(dst.Width, dst.Height)
		if c.IsEmpty() {
			return nil
		}
		target.originX = c.L
		target.originY = c.T
		target.width = c.Width()
		target.height = c.Height()
	}
	if order == nil || cap(order) < len(sprites) {
		order = make([]int, len(sprites))
	}
	order = order[:len(sprites)]
	for i := range order {
		order[i] = i
	}
	// Stable insertion sort by unsigned priority. Sprite lists are short;
	// this keeps the hot path free of closure allocations.
	for i := 1; i < len(order); i++ {
		key := order[i]
		kp := sprites[key].Priority
		j := i - 1
		for j >= 0 && sprites[order[j]].Priority > kp {
			order[j+1] = order[j]
			j--
		}
		order[j+1] = key
	}
	for _, index := range order {
		sp := &sprites[index]
		flags := sp.Flags
		if !sp.HasShownBit() || !spriteDrawable(&flags) {
			continue
		}
		drawSprite(&target, sp, flags)
	}
	return nil
}

var errComposeBPP = renderError("render: Compose needs a 24-bit surface")

type renderError string

func (e renderError) Error() string { return string(e) }

// HasShownBit reports the raw flag test FUN_00439E10 makes: the entry is
// skipped when bit 31 is clear (flags is non-negative as an int32).
func (s *Sprite) HasShownBit() bool { return s.Flags&0x80000000 != 0 }

// drawSprite is FUN_0043A040: clip a frame to the target and draw its rows.
func drawSprite(target *composeTarget, sp *Sprite, flags uint32) {
	if sp.Picture == nil {
		return
	}
	frame := sp.Picture.Frame(sp.Frame)
	if frame == nil || frame.Width == 0 || frame.Height == 0 || len(frame.Rows) == 0 {
		return
	}
	width := frame.Width
	rows := min(frame.Height, len(frame.Rows))
	y := sp.Y - target.originY + frame.OriginY
	bottom := rows + y
	rowIndex := 0
	var dstY int
	if y < 0 {
		if bottom <= 0 {
			return
		}
		rows += y
		rowIndex = -y
		dstY = 0
	} else {
		if y >= target.height {
			return
		}
		dstY = y
	}
	if bottom-target.height > 0 {
		rows -= bottom - target.height
	}
	x := sp.X - target.originX + frame.OriginX
	right := width + x - 1
	skip := 0
	visible := 0
	var dstX int
	if x < 0 {
		if right < 0 {
			return
		}
		skip = -x
		visible = width - skip
		if right >= target.width {
			visible = target.width
		}
		dstX = 0
	} else {
		if x >= target.width {
			return
		}
		dstX = x
		if right >= target.width {
			visible = width + target.width - right - 1
		} else {
			visible = width
		}
	}
	if rows <= 0 || visible <= 0 {
		return
	}
	blend, hasBlend := makeSpriteBlend(flags, sp.Tint)
	var blendPtr *spriteBlend
	if hasBlend {
		blendPtr = &blend
	}
	offset := (target.originY+dstY)*target.dst.Stride + (target.originX+dstX)*3
	for i := 0; i < rows; i++ {
		index := rowIndex + i
		if index < 0 || index >= len(frame.Rows) {
			break
		}
		if offset+visible*3 > len(target.dst.Pix) {
			break
		}
		row := target.dst.Pix[offset : offset+visible*3]
		drawRowRuns(row, &frame.Rows[index], skip, visible, offset, blendPtr)
		offset += target.dst.Stride
	}
}

// FrameRect mirrors FUN_004116A0: a frame's rectangle in frame coordinates.
func FrameRect(p *Picture, frame int) (Rect, bool) {
	f := p.Frame(frame)
	if f == nil {
		return Rect{}, false
	}
	return f.Bounds(), true
}

// HitTarget is one visible button entry.
type HitTarget struct {
	Value int
	X, Y  int
	W, H  int
	Shown bool
}

// HitTargets returns the list's entries that have a value and a picture.
func HitTargets(sprites []Sprite) []HitTarget {
	targets := make([]HitTarget, 0, len(sprites))
	for i := range sprites {
		sp := &sprites[i]
		f := sp.Picture.Frame(sp.Frame)
		if sp.Value == -1 || f == nil || f.Width <= 0 || f.Height <= 0 {
			continue
		}
		targets = append(targets, HitTarget{Value: sp.Value, X: f.OriginX + sp.X, Y: f.OriginY + sp.Y, W: f.Width, H: f.Height, Shown: sp.Shown()})
	}
	return targets
}

// HitAt mirrors FUN_004114B0: from the highest unsigned priority down, the
// first entry whose frame has a non-transparent run under the point wins.
func HitAt(sprites []Sprite, x, y int) int {
	current := ^uint32(0)
	for {
		next := uint32(0)
		more := false
		for i := len(sprites) - 1; i >= 0; i-- {
			sp := &sprites[i]
			priority := sp.Priority
			if priority != current {
				if priority < current && next <= priority {
					next = priority
					more = true
				}
				continue
			}
			f := sp.Picture.Frame(sp.Frame)
			if f == nil || sp.Picture == nil {
				return -1
			}
			if f.Width == 0 || f.Height == 0 {
				continue
			}
			top := f.OriginY + sp.Y
			if top > y || y >= f.Height+top {
				continue
			}
			rowIndex := y - top
			if rowIndex < 0 || rowIndex >= len(f.Rows) {
				continue
			}
			left := f.OriginX + sp.X
			if left > x || x >= f.Width+left {
				continue
			}
			px := x - left
			if f.Rows[rowIndex].HitTest(px) {
				return sp.Value
			}
		}
		if !more {
			return -1
		}
		current = next
	}
}

// HitTest reports whether the row has a non-transparent run at pixel x.
func (r *Row) HitTest(x int) bool {
	if x < 0 || x >= r.Pixels {
		return false
	}
	cursor := runCursor{data: r.Data}
	pos := 0
	for pos < r.Pixels {
		method, count, _, _, ok := cursor.next()
		if !ok {
			return false
		}
		pos += count
		if x < pos {
			return method != RunTransparent
		}
	}
	return false
}

// DrawOnPicture is FUN_004437C0: draw a sprite frame over one frame of a
// 32-bit picture with alpha-first pixels. It materialises the target row,
// applies the run, then stores it back in run form. scratch is optional and
// may be reused between calls.
func DrawOnPicture(dst *Picture, dstFrame int, sp *Sprite) bool {
	return DrawPictureOverPicture(dst, dstFrame, sp.Picture, sp.Frame, sp.X, sp.Y, nil)
}

// DrawPictureOverPicture draws srcFrame of src over dst's frame. The
// destination must be four bytes per pixel (a layer picture); the source may
// be three or four (native DrawRow32 draws BGR runs opaque over the target).
// The native alpha-first byte order is used. scratch may hold at least max
// width*4 bytes and is reused for the target row.
func DrawPictureOverPicture(dst *Picture, dstFrame int, src *Picture, srcFrame, x, y int, scratch []byte) bool {
	df := dst.Frame(dstFrame)
	sf := src.Frame(srcFrame)
	if df == nil || sf == nil || df.BPP != 4 || (sf.BPP != 3 && sf.BPP != 4) || sf.Width == 0 || sf.Height == 0 {
		return false
	}
	width, rows := sf.Width, min(sf.Height, len(sf.Rows))
	dy := y + sf.OriginY
	dx := x + sf.OriginX
	bottom := rows + dy
	rowIndex := 0
	dstY := 0
	if dy < 0 {
		if bottom <= 0 {
			return false
		}
		rows += dy
		rowIndex = -dy
	} else {
		if dy >= df.Height {
			return false
		}
		dstY = dy
	}
	if bottom-df.Height > 0 {
		rows -= bottom - df.Height
	}
	right := width + dx - 1
	skip := 0
	visible := 0
	dstX := 0
	if dx < 0 {
		if right < 0 {
			return false
		}
		skip = -dx
		visible = width - skip
		if right >= df.Width {
			visible = df.Width
		}
	} else {
		if dx >= df.Width {
			return false
		}
		dstX = dx
		if right >= df.Width {
			visible = width + df.Width - right - 1
		} else {
			visible = width
		}
	}
	if rows <= 0 || visible <= 0 {
		return false
	}
	need := max(df.Width*4, visible*4)
	if scratch == nil || cap(scratch) < need {
		scratch = make([]byte, need)
	}
	scratch = scratch[:need]
	for i := 0; i < rows; i++ {
		srcIndex := rowIndex + i
		dstRow := dstY + i
		if srcIndex >= len(sf.Rows) || dstRow >= len(df.Rows) {
			break
		}
		native := scratch[:df.Width*4]
		df.Rows[dstRow].nativeRowInto(native)
		drawRunOverABGR(native, dstX, visible, &sf.Rows[srcIndex], skip)
		df.Rows[dstRow] = rowFromNative(df.Width, 4, native)
	}
	return true
}

// drawRunOverABGR applies one source row's runs over the native target row.
func drawRunOverABGR(target []byte, dstX, visible int, row *Row, skip int) {
	cursor := runCursor{data: row.Data}
	pos := 0
	endVisible := skip + visible
	for pos < endVisible {
		method, count, dataAt, _, ok := cursor.next()
		if !ok {
			break
		}
		start := max(pos, skip)
		stop := min(pos+count, endVisible)
		if start < stop {
			n := stop - start
			off := dataAt
			switch method {
			case RunBGR:
				off += (start - pos) * 3
			case RunBGRA:
				off += (start - pos) * 4
			}
			d := (dstX + start - skip) * 4
			applyRunOverABGR(target, d, method, n, row.Data, off)
		}
		pos += count
	}
}

func applyRunOverABGR(target []byte, d int, method RunMethod, n int, data []byte, off int) {
	switch method {
	case RunBGR:
		for i := 0; i < n; i++ {
			o := d + i*4
			s := off + i*3
			target[o] = 0xFF
			target[o+1] = data[s]
			target[o+2] = data[s+1]
			target[o+3] = data[s+2]
		}
	case RunColor:
		// The executable reads a fourth payload byte that the three-byte run
		// does not own; its value is discarded by the shift, so use zero.
		var color uint32
		if off+3 < len(data) {
			color = binaryLE32(data[off:])
		} else if off+2 < len(data) {
			color = uint32(data[off]) | uint32(data[off+1])<<8 | uint32(data[off+2])<<16
		}
		color = color<<8 | 0xFF
		for i := 0; i < n; i++ {
			putLE32(target[d+i*4:], color)
		}
	case RunBGRA:
		for i := 0; i < n; i++ {
			o := d + i*4
			s := off + i*4
			putLE32(target[o:], overABGR(binaryLE32(target[o:]), binaryLE32(data[s:])))
		}
	default:
		if method >= RunColorA {
			color := binaryLE32(data[off:])
			for i := 0; i < n; i++ {
				o := d + i*4
				putLE32(target[o:], overABGR(binaryLE32(target[o:]), color))
			}
		}
	}
}

// BlendPictures is op_0563 (FUN_004111A0): dst = A*fa/256 + B*fb/256 per
// byte, alpha included, over the clipped destination rectangle. a and b
// source positions follow the clipped left/top edges.
func BlendPictures(dst *Picture, dstFrame int, dstRect Rect, a *Picture, aFrame, ax, ay int, b *Picture, bFrame, bx, by, fa, fb int) bool {
	df := dst.Frame(dstFrame)
	af := a.Frame(aFrame)
	bf := b.Frame(bFrame)
	if df == nil || af == nil || bf == nil || df.BPP != af.BPP || df.BPP != bf.BPP {
		return false
	}
	l, t, r, btm := dstRect.L, dstRect.T, dstRect.R, dstRect.B
	if l > df.Width || t > df.Height {
		return false
	}
	if l < 0 {
		if r <= 0 {
			return false
		}
		ax -= l
		bx -= l
		l = 0
	}
	if t < 0 {
		if btm <= 0 {
			return false
		}
		ay -= t
		by -= t
		t = 0
	}
	r = min(r, df.Width)
	btm = min(btm, df.Height)
	width, rows := r-l, btm-t
	if width <= 0 || rows <= 0 {
		return false
	}
	fa32, fb32 := uint32(fa), uint32(fb)
	lineA := make([]byte, width*df.BPP)
	lineB := make([]byte, width*df.BPP)
	line := make([]byte, width*df.BPP)
	for y := 0; y < rows; y++ {
		if ay+y < 0 || ay+y >= len(af.Rows) || by+y < 0 || by+y >= len(bf.Rows) {
			continue
		}
		aRow, bRow := &af.Rows[ay+y], &bf.Rows[by+y]
		aPix, bPix := lineA, lineB
		copyLineFromRow(aPix, aRow, ax, width)
		copyLineFromRow(bPix, bRow, bx, width)
		for k := 0; k < width*df.BPP; k++ {
			sum := uint32((uint32(aPix[k])*fa32)>>8) + uint32((uint32(bPix[k])*fb32)>>8)
			if sum > 255 {
				sum = 255
			}
			line[k] = byte(sum)
		}
		native := df.Rows[t+y].NativePixels()
		copy(native[l*df.BPP:(r)*df.BPP], line)
		df.Rows[t+y] = rowFromNative(df.Width, df.BPP, native)
	}
	return true
}

// copyLineFromRow copies width pixels starting at native pixel x from a run
// row into dst. Pixels outside the row become zero.
func copyLineFromRow(dst []byte, row *Row, x, width int) {
	for i := range dst[:width*row.BPP] {
		dst[i] = 0
	}
	for px := 0; px < width; px++ {
		srcX := x + px
		if srcX < 0 || srcX >= row.Pixels {
			continue
		}
		// Locate the run containing srcX and extract the pixel.
		cursor := runCursor{data: row.Data}
		pos := 0
		for pos < row.Pixels {
			method, count, dataAt, _, ok := cursor.next()
			if !ok {
				break
			}
			if srcX < pos+count {
				o := px * row.BPP
				switch method {
				case RunBGR:
					s := dataAt + (srcX-pos)*3
					if row.BPP == 4 {
						dst[o], dst[o+1], dst[o+2], dst[o+3] = 0xFF, row.Data[s], row.Data[s+1], row.Data[s+2]
					} else {
						dst[o], dst[o+1], dst[o+2] = row.Data[s], row.Data[s+1], row.Data[s+2]
					}
				case RunColor:
					if row.BPP == 4 {
						dst[o], dst[o+1], dst[o+2], dst[o+3] = 0xFF, row.Data[dataAt], row.Data[dataAt+1], row.Data[dataAt+2]
					} else {
						dst[o], dst[o+1], dst[o+2] = row.Data[dataAt], row.Data[dataAt+1], row.Data[dataAt+2]
					}
				case RunBGRA:
					s := dataAt + (srcX-pos)*4
					dst[o], dst[o+1], dst[o+2], dst[o+3] = row.Data[s], row.Data[s+1], row.Data[s+2], row.Data[s+3]
				default:
					if method >= RunColorA {
						dst[o], dst[o+1], dst[o+2], dst[o+3] = row.Data[dataAt], row.Data[dataAt+1], row.Data[dataAt+2], row.Data[dataAt+3]
					}
				}
				break
			}
			pos += count
		}
	}
}
