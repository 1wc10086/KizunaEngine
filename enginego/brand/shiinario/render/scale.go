package render

import "math/bits"

// ScaleEntry is one destination row/column of a scale table: flags 0x80
// (partly covered first source pixel), 0x40 (partly covered last one) and
// optionally 0x20 (a column copy the executable selects), the number of whole
// source pixels between, and the weights of the two partial pixels.
type ScaleEntry struct {
	Flags        int
	Count        int
	First, Last  uint32
}

const scaleLanes = 0x0000FFFF0000FFFF

// ScaleDivider is the reciprocal division used by ScnVm.Scale32 and
// ScnVm.Enlarge32: low32(x*K)/S with the executable's rounding.
type ScaleDivider struct {
	k          uint32
	multiplier uint32
	shift      int
	bias       int
}

// NewScaleDivider prepares the divider for the source size s and constant k.
func NewScaleDivider(s, k uint32) ScaleDivider {
	var d ScaleDivider
	d.k = k
	d.shift = 31 - bits.LeadingZeros32(s)
	if s == 1<<uint(d.shift) {
		d.bias = -1
		return d
	}
	dividend := (uint64(1) << uint(d.shift)) << 32
	q := dividend / uint64(s)
	r := dividend % uint64(s)
	if r <= uint64(s)>>1 {
		d.bias = 1
	} else {
		d.bias = 0
	}
	d.multiplier = uint32(q) + uint32(d.bias^1)
	return d
}

// Divide returns the table weight for x.
func (d ScaleDivider) Divide(x uint32) uint32 {
	t := x * d.k
	if d.bias >= 0 {
		biased := t + uint32(d.bias)
		if biased < t {
			t = d.multiplier
		} else {
			t = uint32(uint64(biased) * uint64(d.multiplier) >> 32)
		}
	}
	return t >> uint(d.shift)
}

// ScaleWeight is the pmaddwd-derived weight, >>> 21.
func ScaleWeight(a, b uint32) uint32 {
	v := int32(int16(a))*int32(int16(b)) + int32(int16(a>>16))*int32(int16(b>>16))
	return uint32(uint32(v) >> 21)
}

// buildScaleTable ports ScaleTable. It returns false where the x86 code would
// not end: no destination pixels or a destination smaller than the source
// quantisation permits.
func buildScaleTable(s, d, sourceStart, destinationStart, destinationEnd, k uint32, columns bool, table []ScaleEntry) ([]ScaleEntry, bool) {
	table = table[:0]
	divider := NewScaleDivider(s, k)
	esi := (sourceStart & 15) * d >> 4
	lead := (0 - destinationStart) & 15
	n := ((d - lead) >> 4) + boolU32(lead != 0)
	if n == 0 || n > 0x10000 {
		return table, false
	}
	if cap(table) < int(n)+1 {
		table = make([]ScaleEntry, 0, int(n)+1)
	}
	first := lead != 0
	for i := uint32(0); i < n; i++ {
		var count, flags, eax, ebx, wFirst, wLast uint32
		stage := 0
		done := false
		for !done {
			switch stage {
			case 0:
				if !first {
					ebx = s
					stage = 1
					continue
				}
				first = false
				ebx = lead * s >> 4
				eax = (16 - (sourceStart & 15)) * d >> 4
				switch {
				case ebx < eax:
					stage = 6
				case ebx == eax:
					if esi == 0 {
						stage = 4
					} else {
						if columns {
							flags |= 0x20
						}
						ebx = 0
						stage = 2
					}
				default:
					if esi == 0 {
						stage = 4
					} else if ebx >= d {
						stage = 1
					} else {
						ebx -= eax
						eax = d - esi
						if columns {
							flags |= 0x20
						}
						stage = 2
					}
				}
			case 1: // Generic
				if esi == 0 {
					stage = 3
				} else {
					ebx = ebx + esi - d
					eax = d - esi
					stage = 2
				}
			case 2: // First
				wFirst = divider.Divide(eax)
				flags |= 0x80
				esi = 0
				stage = 3
			case 3: // Whole
				for ebx >= d {
					ebx -= d
					count++
				}
				stage = 5
			case 4: // SubtractOnce
				for {
					ebx -= d
					count++
					if ebx < d {
						break
					}
				}
				stage = 5
			case 5: // AfterWhole
				if ebx == 0 {
					stage = 7
				} else {
					stage = 6
				}
			case 6: // Last
				wLast = divider.Divide(ebx)
				flags |= 0x40
				esi += ebx
				stage = 7
			case 7: // Store
				if count > (s>>4)+2 {
					return table, false
				}
				table = append(table, ScaleEntry{Flags: int(flags), Count: int(count), First: wFirst, Last: wLast})
				done = true
			}
		}
	}
	if end := destinationEnd & 15; end != 0 {
		var count, flags, wFirst, wLast uint32
		ebx := end * s >> 4
		if esi != 0 {
			eax := d - esi
			if eax >= ebx {
				eax = ebx
				ebx = 0
			} else {
				ebx -= eax
			}
			wFirst = divider.Divide(eax)
			flags |= 0x80
		}
		for ebx >= d {
			ebx -= d
			count++
		}
		if ebx != 0 {
			wLast = divider.Divide(ebx)
			flags |= 0x40
		}
		if count > (s>>4)+2 {
			return table, false
		}
		table = append(table, ScaleEntry{Flags: int(flags), Count: int(count), First: wFirst, Last: wLast})
	}
	return table, true
}

func boolU32(v bool) uint32 {
	if v {
		return 1
	}
	return 0
}

// ScaleWork holds the reusable tables of Scale32. Keep one per render thread
// or surface; passing nil makes a temporary one.
type ScaleWork struct {
	Rows, Columns []ScaleEntry
	ColShape      []int
	ColWx         []uint32
	RowY          []int
}

// Scale32 is the main ScnVm.Scale32 area-average scaler. All four
// coordinates are in 1/16 pixels, like the scripts' zoom/pan rectangles:
// dstRect and srcRect are half-open. It requires 32-bit BGRA surfaces and
// returns false for rectangles the x86 code cannot scale.
//
// Only the main Oreimo/Re:Rem path is reproduced. The Can Fes! firstLast and
// Oshikake! Entremets carryShared register quirks are not; the ordinary
// area-average result is written instead.
func Scale32(dst *Surface, dstRect Rect, src *Surface, srcRect Rect, work *ScaleWork) bool {
	if dst == nil || src == nil || dst.BPP != 4 || src.BPP != 4 {
		return false
	}
	dw, dh := dstRect.Width(), dstRect.Height()
	sw, sh := srcRect.Width(), srcRect.Height()
	if dw == 0 || dh == 0 || sw == 0 || sh == 0 {
		return true
	}
	if dw < 0 || dh < 0 || sw < 0 || sh < 0 {
		return false
	}
	if work == nil {
		work = &ScaleWork{}
	}
	var ok bool
	work.Rows, ok = buildScaleTable(uint32(sh), uint32(dh), uint32(srcRect.T), uint32(dstRect.T), uint32(dstRect.B), 0x5ADC, false, work.Rows)
	if !ok {
		return false
	}
	work.Columns, ok = buildScaleTable(uint32(sw), uint32(dw), uint32(srcRect.L), uint32(dstRect.L), uint32(dstRect.R), 0x5ADD, true, work.Columns)
	if !ok {
		return false
	}
	divRows := NewScaleDivider(uint32(sh), 0x5ADC)
	divCols := NewScaleDivider(uint32(sw), 0x5ADD)
	fullRow := divRows.Divide(uint32(dh))
	fullCol := divCols.Divide(uint32(dw))

	nc := len(work.Columns)
	if nc == 0 {
		return false
	}
	work.ColShape = resizeInt(work.ColShape, nc*4)
	work.ColWx = resizeU32(work.ColWx, nc*2)
	x := 0
	for c := 0; c < nc; c++ {
		e := &work.Columns[c]
		colA := x
		if e.Flags&0x80 != 0 {
			colA++
		}
		colB := colA + e.Count
		work.ColShape[4*c] = x
		work.ColShape[4*c+1] = colA
		work.ColShape[4*c+2] = colB
		work.ColShape[4*c+3] = e.Flags & 0xC0
		work.ColWx[2*c] = e.First
		work.ColWx[2*c+1] = e.Last
		x += e.Count + boolInt(e.Flags&0x80 != 0)
	}
	nr := len(work.Rows)
	work.RowY = resizeInt(work.RowY, nr+1)
	work.RowY[0] = 0
	for r := 0; r < nr; r++ {
		work.RowY[r+1] = work.RowY[r] + work.Rows[r].Count + boolInt(work.Rows[r].Flags&0x80 != 0)
	}

	srcRowBase := srcRect.T >> 4
	srcColBase := srcRect.L >> 4
	dstRowBase := dstRect.T >> 4
	dstColBase := dstRect.L >> 4
	out := [4]byte{}
	for r := 0; r < nr; r++ {
		e := &work.Rows[r]
		p := work.RowY[r]
		hasFirst := e.Flags&0x80 != 0
		hasWhole := e.Count > 0
		hasLast := e.Flags&0x40 != 0
		for c := 0; c < nc; c++ {
			f := work.ColShape[4*c]
			colA := work.ColShape[4*c+1]
			colB := work.ColShape[4*c+2]
			flags := work.ColShape[4*c+3]
			var l, h uint64
			nonOpaque := 0
			wFirst := ScaleWeight(work.ColWx[2*c], e.First)
			wWhole := ScaleWeight(fullCol, fullRow)
			wLast := ScaleWeight(work.ColWx[2*c+1], e.Last)
			addPartial := func(rowY, x int, w uint32, count bool) {
				pl, ph, clear := surfacePixelLanes(src, srcColBase+x, rowY)
				l += pl * uint64(w)
				h += ph * uint64(w)
				if count {
					nonOpaque += clear
				}
			}
			addWholePartial := func(x int, w uint32) {
				var sl, sh uint64
				for k := 0; k < e.Count; k++ {
					rowY := srcRowBase + p + boolInt(hasFirst) + k
					pl, ph, clear := surfacePixelLanes(src, srcColBase+x, rowY)
					pl, ph = isolateLanes(pl, ph)
					sl += pl
					sh += ph
					nonOpaque += clear
				}
				l += (sl & scaleLanes) * uint64(w)
				h += (sh & scaleLanes) * uint64(w)
			}
			// Each kind of source row (the partly covered first row, the
			// whole rows, the partly covered last row) contributes the
			// column's partial first and last pixels, exactly as ScalePart
			// does. The shared first pixel of columns after the first is
			// left out of the opaque test for the partial rows (skipShared).
			if hasFirst {
				if flags&0x80 != 0 {
					addPartial(srcRowBase+p, f, wFirst, c == 0)
				}
				if flags&0x40 != 0 {
					addPartial(srcRowBase+p, colB, wFirst, true)
				}
			}
			if hasWhole {
				if flags&0x80 != 0 {
					addWholePartial(f, wWhole)
				}
				var sl, sh uint64
				for k := 0; k < e.Count; k++ {
					rowY := srcRowBase + p + boolInt(hasFirst) + k
					for px := colA; px < colB; px++ {
						pl, ph, clear := surfacePixelLanes(src, srcColBase+px, rowY)
						pl, ph = isolateLanes(pl, ph)
						sl += pl
						sh += ph
						nonOpaque += clear
					}
				}
				l += (sl & scaleLanes) * uint64(wWhole)
				h += (sh & scaleLanes) * uint64(wWhole)
				if flags&0x40 != 0 {
					addWholePartial(colB, wWhole)
				}
			}
			if hasLast {
				lastRow := srcRowBase + p + boolInt(hasFirst) + e.Count
				if flags&0x80 != 0 {
					addPartial(lastRow, f, wLast, c == 0)
				}
				if flags&0x40 != 0 {
					addPartial(lastRow, colB, wLast, true)
				}
			}
			l &= scaleLanes
			h &= scaleLanes
			out[0] = byte(l >> 8)
			out[1] = byte(h >> 8)
			out[2] = byte(l >> 40)
			if nonOpaque == 0 {
				out[3] = 0xFF
			} else {
				out[3] = byte(h >> 40)
			}
			dx := dstColBase + c
			dy := dstRowBase + r
			StorePixel(dst, dx, dy, uint32(out[0])|uint32(out[1])<<8|uint32(out[2])<<16|uint32(out[3])<<24)
		}
	}
	return true
}

// surfacePixelLanes reads one BGRA pixel as the two 64-bit lane words Scale32
// uses: channels 0 and 2 in lo, channels 1 and 3 in hi. clear is one when
// alpha is not 255.
func surfacePixelLanes(s *Surface, x, y int) (lo, hi uint64, clear int) {
	if x < 0 || y < 0 || x >= s.Width || y >= s.Height {
		return 0, 0, 1
	}
	off := y*s.Stride + x*4
	b, g, r, a := s.Pix[off], s.Pix[off+1], s.Pix[off+2], s.Pix[off+3]
	lo = uint64(b) | uint64(r)<<32
	hi = uint64(g) | uint64(a)<<32
	if a != 0xFF {
		clear = 1
	}
	return lo, hi, clear
}

func isolateLanes(lo, hi uint64) (uint64, uint64) { return lo & scaleLanes, hi & scaleLanes }

// ceilDiv16 rounds a non-negative 1/16-pixel coordinate up to a whole pixel.
func ceilDiv16(v int) int { return (v + 15) >> 4 }

func resizeInt(s []int, n int) []int {
	if cap(s) < n {
		return make([]int, n)
	}
	return s[:n]
}

func resizeU32(s []uint32, n int) []uint32 {
	if cap(s) < n {
		return make([]uint32, n)
	}
	return s[:n]
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// ScaleArea is the shared area-average fallback for the Miko Dashi
// ScaleArea/Ero-On! Scale16 family. Coordinates are in 1/16 pixels like
// Scale32 and both surfaces must be 32-bit. opaque sets the fourth byte to FF
// (Royal Bouquet's variant).
func ScaleArea(dst *Surface, dstRect Rect, src *Surface, srcRect Rect, opaque bool) bool {
	if dst == nil || src == nil || dst.BPP != 4 || src.BPP != 4 {
		return false
	}
	dw, dh := dstRect.Width(), dstRect.Height()
	sw, sh := srcRect.Width(), srcRect.Height()
	if dw <= 0 || dh <= 0 || sw <= 0 || sh <= 0 {
		return false
	}
	if dw < sw || dh < sh {
		// Upscaling belongs to Enlarge; this fallback only averages down.
		return false
	}
	for dy := 0; dy < dh>>4; dy++ {
		for dx := 0; dx < dw>>4; dx++ {
			// Source span of this destination pixel, in 1/16 units.
			x0 := dx * sw / dw
			x1 := (dx + 1) * sw / dw
			y0 := dy * sh / dh
			y1 := (dy + 1) * sh / dh
			if x1 <= x0 {
				x1 = x0 + 1
			}
			if y1 <= y0 {
				y1 = y0 + 1
			}
			var sum [4]uint32
			sx0 := x0 / 16
			sx1 := ceilDiv16(x1)
			sy0 := y0 / 16
			sy1 := ceilDiv16(y1)
			for sy := sy0; sy < sy1 && sy < ceilDiv16(sh); sy++ {
				for sx := sx0; sx < sx1 && sx < ceilDiv16(sw); sx++ {
					// Fractions of a source pixel this destination pixel
					// covers, in 1/16 units, scaled to 256ths.
					loX := max(16*sx, x0)
					hiX := min(16*sx+16, x1)
					loY := max(16*sy, y0)
					hiY := min(16*sy+16, y1)
					if hiX <= loX || hiY <= loY {
						continue
					}
					wx := uint32(0)
					if x1-x0 == 0 {
						wx = 256
					} else {
						wx = uint32(hiX-loX) * 256 / uint32(x1-x0)
					}
					wy := uint32(0)
					if y1-y0 == 0 {
						wy = 256
					} else {
						wy = uint32(hiY-loY) * 256 / uint32(y1-y0)
					}
					w := (wx * wy & 0xFFFF) >> 8
					if w == 0 {
						w = 1
					}
					b, g, rr, a := uint32(0), uint32(0), uint32(0), uint32(0)
					pxX := srcRect.L>>4 + sx
					pxY := srcRect.T>>4 + sy
					if pxX >= 0 && pxX < src.Width && pxY >= 0 && pxY < src.Height {
						px := pxY*src.Stride + pxX*4
						b = uint32(src.Pix[px])
						g = uint32(src.Pix[px+1])
						rr = uint32(src.Pix[px+2])
						a = uint32(src.Pix[px+3])
					}
					sum[0] = (sum[0] + b*w) & 0xFFFF
					sum[1] = (sum[1] + g*w) & 0xFFFF
					sum[2] = (sum[2] + rr*w) & 0xFFFF
					sum[3] = (sum[3] + a*w) & 0xFFFF
				}
			}
			pixel := sum[0]>>8 | (sum[1]>>8)<<8 | (sum[2]>>8)<<16 | (sum[3]>>8)<<24
			if opaque {
				pixel = (pixel & 0x00FFFFFF) | 0xFF000000
			}
			StorePixel(dst, dstRect.L>>4+dx, dstRect.T>>4+dy, pixel)
		}
	}
	return true
}

// StretchCopy is StretchBlt SRCCOPY: an exact copy when the sizes match,
// otherwise nearest-neighbour pixels.
func StretchCopy(dst *Surface, dstRect Rect, src *Surface, srcRect Rect) bool {
	if dstRect.Width() == srcRect.Width() && dstRect.Height() == srcRect.Height() {
		return Blit(dst, dstRect.L, dstRect.T, dstRect.Width(), dstRect.Height(), src, srcRect.L, srcRect.T)
	}
	return softStretch(dst, dstRect, src, srcRect)
}

// SoftStretch is the engine's nearest-neighbour stretch (051E with bit 31),
// with 16.16 steps and truncated source coordinates.
func SoftStretch(dst *Surface, dstRect Rect, src *Surface, srcRect Rect) bool {
	return softStretch(dst, dstRect, src, srcRect)
}

func softStretch(dst *Surface, dstRect Rect, src *Surface, srcRect Rect) bool {
	if dst == nil || src == nil || dst.BPP != src.BPP || dstRect.Width() == 0 || dstRect.Height() == 0 || srcRect.Width() == 0 || srcRect.Height() == 0 {
		return false
	}
	dw, dh := dstRect.Width(), dstRect.Height()
	sw, sh := srcRect.Width(), srcRect.Height()
	if dw == 0 || dh == 0 || sw == 0 || sh == 0 {
		return false
	}
	dr := dstRect.Clip(dst.Width, dst.Height)
	if dr.IsEmpty() {
		return false
	}
	for y := dr.T; y < dr.B; y++ {
		fy := srcRect.T + (y-dstRect.T)*sh/dh
		if fy < 0 || fy >= src.Height {
			continue
		}
		for x := dr.L; x < dr.R; x++ {
			fx := srcRect.L + (x-dstRect.L)*sw/dw
			if fx < 0 || fx >= src.Width {
				continue
			}
			off := fy*src.Stride + fx*src.BPP
			doff := y*dst.Stride + x*dst.BPP
			copy(dst.Pix[doff:doff+dst.BPP], src.Pix[off:off+src.BPP])
		}
	}
	return true
}
