package render

import (
	"math"
)

// sin256 and cos256 are the engine's 256-step circle tables (WinMain
// 0x4C410C / 0x4C58BC), computed with the same double-precision formula.
var sin256, cos256 [256]int

func init() {
	for i := 0; i < 256; i++ {
		a := float64(i) * (2 * math.Pi / 256)
		sin256[i] = int(math.Sin(a) * 256)
		cos256[i] = int(math.Cos(a) * 256)
	}
}

// FillSurface fills a surface rectangle with a 0x00BBGGRR colour. A 32-bit
// surface's fourth byte is zero (04D8 / FUN_00417BF0).
func FillSurface(s *Surface, r Rect, color uint32) {
	if s == nil {
		return
	}
	s.FillRectA(r, byte(color>>16), byte(color>>8), byte(color), 0)
}

// BlendRowsLevel is ScnVm::BlendRows with source2 as a grey level: each byte
// becomes (level*b + a*v)/(a+b), or the MMX-block formula in the aligned
// middle. Both surfaces must be 24-bit and the destination rectangle is
// clipped to dst.
func BlendRowsLevel(dst *Surface, dstRect Rect, src *Surface, srcRect Rect, level, a, b int) bool {
	if dst == nil || src == nil || dst.BPP != 3 || src.BPP != 3 {
		return false
	}
	sum := a + b
	if sum == 0 {
		return false
	}
	dr := dstRect.Clip(dst.Width, dst.Height)
	if dr.IsEmpty() {
		return false
	}
	var tableA, tableB [256]byte
	for v := 0; v < 256; v++ {
		tableA[v] = byte((uint64(uint32(level))*uint64(uint32(b)) + uint64(uint32(a))*uint64(uint32(v))) / uint64(uint32(sum)))
	}
	m := int(uint64(uint32(a)) * 256 / uint64(uint32(sum)))
	k := int(uint64(uint32(b)) * uint64(uint32(level)) / uint64(uint32(sum)))
	for y := dr.T; y < dr.B; y++ {
		sy := srcRect.T + (y - dstRect.T)
		if sy < 0 || sy >= src.Height {
			continue
		}
		aOff := sy*src.Stride + srcRect.L*3
		dOff := y*dst.Stride + dr.L*3
		rowBytes := (dr.R - dr.L) * 3
		if aOff < 0 || aOff+rowBytes > len(src.Pix) {
			continue
		}
		blendRow(dst.Pix[dOff:dOff+rowBytes], src.Pix[aOff:aOff+rowBytes], nil, rowBytes, dOff, &tableA, &tableB, m, k, true, level)
	}
	return true
}

// BlendRows is ScnVm::BlendRows with two source pictures: dst = A*a + B*b per
// byte of the row. Rectangles are expressed in pixels; the source positions
// follow the destination's clipped left and top edges.
func BlendRows(dst *Surface, dstRect Rect, a *Surface, aRect Rect, b *Surface, bRect Rect, wa, wb int) bool {
	if dst == nil || a == nil || b == nil || dst.BPP != 3 || a.BPP != 3 || b.BPP != 3 {
		return false
	}
	sum := wa + wb
	if sum == 0 {
		return false
	}
	dr := dstRect.Clip(dst.Width, dst.Height)
	if dr.IsEmpty() {
		return false
	}
	var tableA, tableB [256]byte
	StepTable(tableA[:], wa, sum)
	StepTable(tableB[:], wb, sum)
	m := int(uint64(uint32(wa)) * 256 / uint64(uint32(sum)))
	for y := dr.T; y < dr.B; y++ {
		ay := aRect.T + (y - dstRect.T)
		by := bRect.T + (y - dstRect.T)
		if ay < 0 || ay >= a.Height || by < 0 || by >= b.Height {
			continue
		}
		aOff := ay*a.Stride + aRect.L*3
		bOff := by*b.Stride + bRect.L*3
		dOff := y*dst.Stride + dr.L*3
		rowBytes := (dr.R - dr.L) * 3
		if aOff < 0 || bOff < 0 || aOff+rowBytes > len(a.Pix) || bOff+rowBytes > len(b.Pix) {
			continue
		}
		blendRow(dst.Pix[dOff:dOff+rowBytes], a.Pix[aOff:aOff+rowBytes], b.Pix[bOff:bOff+rowBytes], rowBytes, dOff, &tableA, &tableB, m, 0, false, 0)
	}
	return true
}

// blendRow port BlendRow: the first bytes use the stepping tables, the aligned
// middle uses the MMX formulas and the tail returns to the tables.
func blendRow(out, rowA, rowB []byte, n, dstAddress int, tableA, tableB *[256]byte, m, k int, level bool, levelValue int) {
	head := (-dstAddress) & 7
	start := min(head&3, n)
	rest := n - start
	afterFour := rest
	if rest >= 4 && head&4 != 0 {
		afterFour = rest - 4
	}
	end := n - afterFour%4
	if level {
		for i := 0; i < start; i++ {
			out[i] = tableA[rowA[i]]
		}
		vm, vk := uint16(m), uint16(k)
		for i := start; i < end; i++ {
			v := uint16(uint16(uint16(rowA[i])*vm)>>8) + vk
			if v > 255 {
				v = 255
			}
			out[i] = byte(v)
		}
		for i := end; i < n; i++ {
			out[i] = tableA[rowA[i]]
		}
		return
	}
	wa, wb := uint16(m), uint16(256-m)
	for i := 0; i < start; i++ {
		out[i] = tableA[rowA[i]] + tableB[rowB[i]]
	}
	for i := start; i < end; i++ {
		sum := uint16(uint16(rowA[i])*wa) + uint16(uint16(rowB[i])*wb)
		out[i] = byte(sum >> 8)
	}
	for i := end; i < n; i++ {
		out[i] = tableA[rowA[i]] + tableB[rowB[i]]
	}
}

// ShowAtLevel makes dst a copy of src at a brightness 0-255: 0 is black, 255
// a copy, between them the 0500 blend.
func ShowAtLevel(dst, src *Surface, level int) bool {
	if dst == nil || src == nil || dst.BPP != 3 || src.BPP != 3 {
		return false
	}
	if level == 0 {
		dst.Clear(0, 0, 0, 255)
		return true
	}
	if level == 255 {
		return CopyRect(dst, RectOf(0, 0, dst.Width, dst.Height), src, RectOf(0, 0, min(dst.Width, src.Width), min(dst.Height, src.Height)))
	}
	return BlendRowsLevel(dst, RectOf(0, 0, dst.Width, dst.Height), src, RectOf(0, 0, dst.Width, dst.Height), level, level, 255-level)
}

// RuleBlend is FUN_00437B40: a mask-picture transition over the destination.
// t's bit 31 inverts the mask, bit 30 selects the hard threshold and the low
// 30 bits are the soft value.
func RuleBlend(dst, rule, a, b *Surface, t int) bool {
	if dst == nil || rule == nil || a == nil || dst.BPP != 3 || rule.BPP != 3 || a.BPP != 3 {
		return false
	}
	if b != nil && b.BPP != 3 {
		return false
	}
	pixels := dst.Width * dst.Height
	bytes := int(uint32(pixels*3)>>2) * 4
	if bytes <= 0 || bytes > len(dst.Pix) || bytes > len(rule.Pix) || bytes > len(a.Pix) {
		return false
	}
	var sb []byte
	if b != nil {
		if bytes > len(b.Pix) {
			return false
		}
		sb = b.Pix
	}
	invert := t < 0
	hard := t&0x40000000 != 0
	value := t & 0x3FFFFFFF
	threshold := int16(0x100 - value)
	for i := 0; i < bytes; i++ {
		r := rule.Pix[i]
		if invert {
			r ^= 0xFF
		}
		if hard {
			if int(r) > int(threshold) {
				dst.Pix[i] = a.Pix[i]
			} else if sb != nil {
				dst.Pix[i] = sb[i]
			} else {
				dst.Pix[i] = 0
			}
			continue
		}
		sum := int(r) + value
		var kk int
		if sum >= 0x10000 {
			kk = 255
		} else {
			kk = min(255, max(0, (sum&0xFFFF)-255))
		}
		if sb == nil {
			dst.Pix[i] = byte(min(255, int(a.Pix[i])*kk>>8))
		} else {
			v := min(255, min(0xFFFF, int(a.Pix[i])*kk+int(sb[i])*(256-kk))>>8)
			dst.Pix[i] = byte(v)
		}
	}
	return true
}

// AddSubtract is 04FB/04FC: dst +/- src*a/256 byte by byte over 24-bit pixels.
func AddSubtract(dst *Surface, dstRect Rect, src *Surface, srcRect Rect, a int, add bool) bool {
	if dst == nil || src == nil || dst.BPP != 3 || src.BPP != 3 {
		return false
	}
	r := dstRect.Clip(dst.Width, dst.Height)
	if r.IsEmpty() {
		return false
	}
	// FUN_00417790 moves the source rectangle with the destination's clips.
	sx := srcRect.L + (r.L - dstRect.L)
	sy := srcRect.T + (r.T - dstRect.T)
	width, rows := r.Width(), r.Height()
	head := (width * 3) & 7
	for y := 0; y < rows; y++ {
		dy, syr := r.T+y, sy+y
		if syr < 0 || syr >= src.Height {
			continue
		}
		dOff := dy*dst.Stride + r.L*3
		sOff := syr*src.Stride + sx*3
		n := width * 3
		if sOff < 0 || sOff+n > len(src.Pix) || dOff+n > len(dst.Pix) {
			continue
		}
		for k := 0; k < n; k++ {
			part := (int(src.Pix[sOff+k]) * a >> 8) & 0xFF
			cur := int(dst.Pix[dOff+k])
			var v int
			if add {
				v = min(255, cur+part)
			} else if k >= head {
				v = max(0, cur-part)
			} else {
				// The MMX path's first bytes subtract the other way round.
				v = max(0, part-cur)
			}
			dst.Pix[dOff+k] = byte(v)
		}
	}
	return true
}

// Mosaic is 0564: size x size blocks whose colour is sampled from src. A
// size under one is a plain BitBlt.
func Mosaic(dst *Surface, dstRect Rect, src *Surface, srcRect Rect, size int) bool {
	if dst == nil || src == nil || dst.BPP != 3 || src.BPP != 3 {
		return false
	}
	s := srcRect
	d := dstRect
	// ClipRect(s, d, dstWidth, dstHeight): the source rectangle is clipped
	// and the destination follows its edges.
	if s.L > dst.Width || s.T > dst.Height {
		return false
	}
	if s.L < 0 {
		if s.R <= 0 {
			return false
		}
		d.L -= s.L
		d.R -= s.R
		s.L = 0
	}
	if s.T < 0 {
		if s.B <= 0 {
			return false
		}
		d.T -= s.T
		d.B -= s.B
		s.T = 0
	}
	if s.R > dst.Width {
		s.R = dst.Width
	}
	if s.B > dst.Height {
		s.B = dst.Height
	}
	if d.Width() <= 0 || d.Height() <= 0 || s.Width() <= 0 || s.Height() <= 0 {
		return false
	}
	if size < 1 {
		return Blit(dst, dstRect.L, dstRect.T, dstRect.Width(), dstRect.Height(), src, srcRect.L, srcRect.T)
	}
	if dstRect.L >= dst.Width || dstRect.T >= dst.Height || dstRect.R <= 0 || dstRect.B <= 0 {
		return false
	}
	right := d.R - d.L + s.L
	bottom := s.T + (d.B - d.T)
	half := size / 2
	sampleRow := half
	color := [3]byte{}
	for top := s.T; top < bottom; top += size {
		end := min(top+size, bottom)
		if bottom <= sampleRow {
			sampleRow = bottom - 1
		}
		if s.L < right {
			sampleColumn := half
			for left := s.L; left < right; left += size {
				off := sampleColumn*src.BPP + sampleRow*src.Stride
				if off >= 0 && off+3 <= len(src.Pix) {
					color[0], color[1], color[2] = src.Pix[off], src.Pix[off+1], src.Pix[off+2]
				}
				sampleColumn += size
				if right <= sampleColumn {
					sampleColumn = right - 1
				}
				n := size
				if right < left+size {
					n = right - left
				}
				for row := top; row < end; row++ {
					dy := row - s.T + d.T
					if dy < 0 || dy >= dst.Height {
						continue
					}
					dx := left - s.L + d.L
					for i := 0; i < n; i++ {
						px := dx + i
						if px < 0 || px >= dst.Width {
							continue
						}
						o := dy*dst.Stride + px*3
						dst.Pix[o], dst.Pix[o+1], dst.Pix[o+2] = color[0], color[1], color[2]
					}
				}
			}
		}
		sampleRow += size
	}
	return true
}

// Wave is 0566: rows (or with bit 0 of flags columns) shifted by a sine wave.
func Wave(dst *Surface, dstRect Rect, src *Surface, srcRect Rect, phase, step, height, flags int) bool {
	if dst == nil || src == nil || dst.BPP != 3 || src.BPP != 3 {
		return false
	}
	x, y, w, h := dstRect.L, dstRect.T, dstRect.Width(), dstRect.Height()
	sx, sy := srcRect.L, srcRect.T
	r := dstRect.Clip(dst.Width, dst.Height)
	if r.IsEmpty() {
		return false
	}
	phase32 := uint32(phase)*0x100 + uint32(step)
	if flags&1 == 0 {
		for row := 0; row < h; row++ {
			offset := sin256[(phase32>>8)&0xFF] * height >> 16
			phase32 += uint32(step)
			ty, fy := y+row, sy+row
			if offset < 0 {
				Blit(dst, x, ty, w+offset, 1, src, sx-offset, fy)
				Blit(dst, x+w+offset, ty, -offset, 1, src, sx, fy)
			} else {
				Blit(dst, x, ty, offset, 1, src, sx+w-offset, fy)
				Blit(dst, x+offset, ty, w-offset, 1, src, sx, fy)
			}
		}
	} else {
		for column := 0; column < w; column++ {
			offset := sin256[(phase32>>8)&0xFF] * height >> 16
			phase32 += uint32(step)
			tx, fx := x+column, sx+column
			if offset < 0 {
				Blit(dst, tx, y, 1, w+offset, src, fx, sy-offset)
				Blit(dst, tx, y+w+offset, 1, -offset, src, fx, sy)
			} else {
				Blit(dst, tx, y, 1, offset, src, fx, sy+w-offset)
				Blit(dst, tx, y+offset, 1, w-offset, src, fx, sy)
			}
		}
	}
	return true
}

// RippleWork caches the quarter-surface distance and angle tables of 056C.
type RippleWork struct {
	width, height int
	distance      []int
	angle         []uint8
}

func (r *RippleWork) ensure(s *Surface) {
	hw, hh := s.Width>>1, s.Height>>1
	if r.width == hw && r.height == hh {
		return
	}
	r.width, r.height = hw, hh
	if cap(r.distance) < hw*hh {
		r.distance = make([]int, hw*hh)
		r.angle = make([]uint8, hw*hh)
	} else {
		r.distance = r.distance[:hw*hh]
		r.angle = r.angle[:hw*hh]
	}
	k := 0
	for row := 0; row < hh; row++ {
		dy := hh - row
		for col := 0; col < hw; col++ {
			dx := hw - col
			r.distance[k] = int(math.Sqrt(float64(dx*dx + dy*dy)))
			if dx == dy {
				r.angle[k] = 223
			} else {
				r.angle[k] = uint8(int(math.Atan2(float64(-dy), float64(dx))*(128/math.Pi) + 256.0))
			}
			k++
		}
	}
}

// Ripple is 056C: circular ripples of a quarter of the surface mirrored into
// the other three quarters. work may be nil for a one-shot call.
func Ripple(dst, src *Surface, phase, frequency, height int, work *RippleWork) bool {
	if dst == nil || src == nil || dst.BPP != 3 || src.BPP != 3 {
		return false
	}
	if work == nil {
		work = &RippleWork{}
	}
	work.ensure(dst)
	w, h, pitch := dst.Width, dst.Height, dst.Stride
	hw, hh := w>>1, h>>1
	shift := -(phase >> 8)
	multiplier := int8(uint8(frequency))
	black := [3]byte{}
	k := 0
	for row := 0; row < hh; row++ {
		top := row * pitch
		bottom := (h - 1 - row) * pitch
		for col := 0; col < hw; col++ {
			index := uint8(int8(uint8(work.distance[k]+shift)) * multiplier)
			amount := truncatingShift(sin256[index] * height)
			angle := work.angle[k]
			ox := truncatingShift(cos256[angle] * amount)
			oy := truncatingShift(sin256[angle] * amount)
			left := ox + col
			right := w - ox - col - 1
			up := row - oy
			down := oy - row + h - 1
			tl := top + col*3
			tr := top + (w-1-col)*3
			bl := bottom + col*3
			br := bottom + (w-1-col)*3
			if left < 0 || right >= w || up < 0 || down >= h {
				copy(dst.Pix[tl:tl+3], black[:])
				copy(dst.Pix[tr:tr+3], black[:])
				copy(dst.Pix[bl:bl+3], black[:])
				copy(dst.Pix[br:br+3], black[:])
				k++
				continue
			}
			readPixel := func(y, x int, dstAt int) {
				srcAt := y*pitch + x*3
				if srcAt < 0 || srcAt+3 > len(src.Pix) {
					copy(dst.Pix[dstAt:dstAt+3], black[:])
					return
				}
				copy(dst.Pix[dstAt:dstAt+3], src.Pix[srcAt:srcAt+3])
			}
			readPixel(up, left, tl)
			readPixel(up, right, tr)
			readPixel(down, left, bl)
			readPixel(down, right, br)
			k++
		}
	}
	dst.MarkDirty(RectOf(0, 0, w, h))
	return true
}

// truncatingShift is (v + (v<0 ? 0xFF : 0)) >> 8.
func truncatingShift(v int) int {
	if v < 0 {
		return (v + 0xFF) >> 8
	}
	return v >> 8
}

// RotateZoom is 0574: a 32-bit frame rotated and zoomed into another, with
// 32.32 fixed-point sampling. Rectangles are in pixels; angle is degrees.
func RotateZoom(dst *Surface, dstRect Rect, src *Surface, srcRect Rect, angleDeg, zoomX, zoomY float32, tx, ty int, keep bool, color uint32) bool {
	if dst == nil || src == nil || dst.BPP != 4 || src.BPP != 4 {
		return false
	}
	x, y, w, h := dstRect.L, dstRect.T, dstRect.Width(), dstRect.Height()
	if w <= 0 || h <= 0 {
		return false
	}
	if zoomX == 0 || zoomY == 0 {
		return false
	}
	cx := -((w + x + x) / 2)
	cy := -((h + y + y) / 2)
	sx, sy := srcRect.L, srcRect.T
	sxEnd, syEnd := srcRect.R, srcRect.B
	radians := float64(angleDeg) * (math.Pi / 180)
	sinv := int64(math.Sin(radians) * 4294967296.0)
	cosv := int64(math.Cos(radians) * 4294967296.0)
	mul := func(a, b int64) int64 { return a * b }
	u0 := divideTruncated(mul(int64(cx), cosv)-mul(int64(cy), sinv)+(int64(tx)<<32), zoomX)
	v0 := divideTruncated(mul(int64(cy), cosv)+mul(int64(cx), sinv)+(int64(ty)<<32), zoomY)
	dux := divideTruncated(cosv, zoomX)
	dvx := divideTruncated(sinv, zoomY)
	turned := radians + math.Pi/2
	duy := truncateToLong(math.Cos(turned) * 4294967296.0 / float64(zoomX))
	dvy := truncateToLong(math.Sin(turned) * 4294967296.0 / float64(zoomY))

	l, t, r, b := x, y, x+w, y+h
	if l > dst.Width || t > dst.Height {
		return false
	}
	if l < 0 {
		if r <= 0 {
			return false
		}
		l = 0
	}
	if t < 0 {
		if b <= 0 {
			return false
		}
		t = 0
	}
	r = min(r, dst.Width)
	b = min(b, dst.Height)
	for yy := t; yy < b; yy++ {
		u := mul(int64(yy), duy) + u0
		v := mul(int64(yy), dvy) + v0
		for xx := l; xx < r; xx++ {
			fx := int(int64(u) >> 32)
			fy := int(int64(v) >> 32)
			if fx >= sx && fx < sxEnd && fy >= sy && fy < syEnd {
				StorePixel(dst, xx, yy, SamplePixel(src, fx, fy))
			} else if !keep {
				StorePixel(dst, xx, yy, color)
			}
			u += dux
			v += dvx
		}
	}
	return true
}

// divideTruncated is the executable's long-by-double division truncated
// towards zero. A NaN/infinite divisor returns the sentinel MinInt64.
func divideTruncated(value int64, divisor float32) int64 {
	if divisor == 0 || math.IsNaN(float64(divisor)) || math.IsInf(float64(divisor), 0) {
		return -1 << 63
	}
	q := int64(float64(value) / float64(divisor))
	return q
}

func truncateToLong(v float64) int64 {
	if math.IsNaN(v) || v >= 9.2233720368547758e18 || v < -9.2233720368547758e18 {
		return -1 << 63
	}
	return int64(v)
}

// PictureToPicture is FUN_00410DC0: copy a rectangle between picture frames,
// clipping to the destination frame. Three-byte pixels entering a four-byte
// frame become FF,B,G,R; four-byte pixels entering a three-byte frame lose
// their alpha byte.
func PictureToPicture(dst *Picture, dstFrame, x, y, w, h int, src *Picture, srcFrame, sx, sy int) bool {
	df := dst.Frame(dstFrame)
	sf := src.Frame(srcFrame)
	if df == nil || sf == nil {
		return false
	}
	d := RectOf(x, y, w, h).Intersect(RectOf(0, 0, df.Width, df.Height))
	if d.IsEmpty() {
		return false
	}
	// FUN_00417790 clipping: source follows the destination's left/top.
	srcX := sx + (d.L - x)
	srcY := sy + (d.T - y)
	width, rows := d.Width(), d.Height()
	srcBPP, dstBPP := sf.BPP, df.BPP
	srcRow := make([]byte, sf.Width*srcBPP)
	for row := 0; row < rows; row++ {
		fromY := srcY + row
		toY := d.T + row
		if fromY < 0 || fromY >= sf.Height || toY < 0 || toY >= df.Height {
			continue
		}
		if fromY >= len(sf.Rows) || toY >= len(df.Rows) {
			continue
		}
		sf.Rows[fromY].nativeRowInto(srcRow)
		dstNative := df.Rows[toY].NativePixels()
		if srcBPP == dstBPP {
			// Bytewise forward copy. For a frame copied onto itself this
			// repeats the bytes just written, as CopyForward does.
			off := srcX * srcBPP
			to := d.L * dstBPP
			for k := 0; k < width*srcBPP; k++ {
				if off+k >= 0 && off+k < len(srcRow) && to+k < len(dstNative) {
					dstNative[to+k] = srcRow[off+k]
				}
			}
		} else if srcBPP == 3 {
			for k := 0; k < width; k++ {
				o := (d.L + k) * 4
				from := (srcX + k) * 3
				if from+2 >= len(srcRow) || o+3 >= len(dstNative) {
					continue
				}
				dstNative[o] = 0xFF
				dstNative[o+1] = srcRow[from]
				dstNative[o+2] = srcRow[from+1]
				dstNative[o+3] = srcRow[from+2]
			}
		} else {
			for k := 0; k < width; k++ {
				o := (d.L + k) * 3
				from := (srcX + k) * 4
				if from+3 >= len(srcRow) || o+2 >= len(dstNative) {
					continue
				}
				dstNative[o] = srcRow[from+1]
				dstNative[o+1] = srcRow[from+2]
				dstNative[o+2] = srcRow[from+3]
			}
		}
		df.Rows[toY] = rowFromNative(df.Width, df.BPP, dstNative)
	}
	return true
}
