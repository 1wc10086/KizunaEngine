package render

// lanes is one pixel as four 16-bit words, the representation ScnVm.Enlarge32
// and ScnVm.Subpixel32 use for the MMX arithmetic.
type lanes [4]uint16

func unpackPixel(p uint32) lanes {
	return lanes{uint16(p), uint16(p >> 8), uint16(p >> 16), uint16(p >> 24)}
}

func (a lanes) add(b lanes) lanes {
	var r lanes
	for i := range r {
		r[i] = a[i] + b[i] // wraps at 16 bits, like paddw
	}
	return r
}

func (a lanes) mul(b lanes) lanes {
	var r lanes
	for i := range r {
		r[i] = a[i] * b[i] // pmullw's low word
	}
	return r
}

func (a lanes) shift8() lanes {
	return a.shift(8)
}

func (a lanes) shift(n uint) lanes {
	var r lanes
	for i := range r {
		r[i] >>= n
	}
	return r
}

func (a lanes) pack() uint32 {
	var v uint32
	for i := 0; i < 4; i++ {
		n := a[i]
		if n > 255 {
			n = 255
		}
		v |= uint32(n) << (8 * i)
	}
	return v
}

func broadcast(v uint32) lanes {
	w := uint16(v)
	return lanes{w, w, w, w}
}

func lanes4(w, alpha uint32) lanes {
	return lanes{uint16(w), uint16(w), uint16(w), uint16(alpha)}
}

// enlargePartWeight is PartWeight: lanes 0-2 = part*257/whole and lane 3 the
// covered fraction scaled the same way.
func enlargePartWeight(part, whole, covered uint32) lanes {
	product := uint64(part) * 257
	q := uint32(product / uint64(whole))
	alpha := uint32(uint64(uint32(product)) * uint64(covered) / uint64(whole))
	alpha >>= 4
	return lanes{uint16(q), uint16(q), uint16(q), uint16(alpha)}
}

type enlargeRowKind uint8

const (
	enlargeSingle enlargeRowKind = iota
	enlargeTwo
	enlargeWholeSingle
	enlargeWholeTwo
)

type enlargeColumn struct {
	w0, w1 lanes
	count  int
}

type enlargeTable struct {
	left, right  *enlargeColumn
	leftTwo     bool
	rightTwo    bool
	middle      []enlargeColumn
	start       int
	dw, sw      int
	wholeCols   int
}

type enlargeRowWork struct {
	kind    enlargeRowKind
	source  int // source row index
	weight  lanes
	upper   lanes
	lower   lanes
	target  int
}

func enlargeTwoRows(kind enlargeRowKind) bool {
	return kind == enlargeTwo || kind == enlargeWholeTwo
}

func enlargePixel(read func(x int) lanes, two bool, wUpper, wLower lanes, x int) lanes {
	if !two {
		return read(x)
	}
	return read(x).mul(wUpper).add(read(x).mul(wLower)).shift8()
}

func enlargeOut(v lanes, weighted bool, rowWeight lanes) uint32 {
	v = v.shift8()
	if weighted {
		v = v.mul(rowWeight).shift8()
	}
	return v.pack()
}

func enlargeFull(v lanes, weighted bool, rowWeight lanes) uint32 {
	if weighted {
		v = v.mul(rowWeight).shift8()
	}
	return v.pack()
}

// EnlargeWork holds the reusable column table, row list and output pixels of
// Enlarge32. Pass one to that function to keep a frame loop allocation-free.
type EnlargeWork struct {
	middle []enlargeColumn
	rows   []enlargeRowWork
	output []uint32
}

// Enlarge32 is ScnVm.Enlarge32: the enlarging case of the 1/16-pixel zoom and
// pan copy. Every destination pixel mixes up to 2x2 source pixels. Both
// surfaces must be 32-bit BGRA. The code follows the executable's walk, so
// the partly covered first-column quirk (a row from one source row reusing
// the pixel after its accumulator emptied) is kept.
//
// An optional EnlargeWork may be supplied as the last argument.
func Enlarge32(dst *Surface, dstRect Rect, src *Surface, srcRect Rect, work ...*EnlargeWork) bool {
	var w *EnlargeWork
	if len(work) > 0 {
		w = work[0]
	}
	if w == nil {
		w = &EnlargeWork{}
	}
	if dst == nil || src == nil || dst.BPP != 4 || src.BPP != 4 {
		return false
	}
	dW, dH := dstRect.Width(), dstRect.Height()
	sW, sH := srcRect.Width(), srcRect.Height()
	if dW == 0 || dH == 0 || sW == 0 || sH == 0 {
		return true
	}
	if dW < 0 || dH < 0 || sW < 0 || sH < 0 || dstRect.L < 0 || dstRect.T < 0 || srcRect.L < 0 || srcRect.T < 0 {
		return false
	}
	wholeCols := (dstRect.R >> 4) - ((dstRect.L + 15) >> 4)
	wholeRows := (dstRect.B >> 4) - ((dstRect.T + 15) >> 4)
	if wholeCols <= 0 || wholeRows <= 0 || wholeCols > 0x10000 || wholeRows > 0x10000 {
		return false
	}
	left := 16 - (dstRect.L & 15)
	right := dstRect.R & 15
	top := 16 - (dstRect.T & 15)
	weightBottom := dstRect.B & 15
	start := int((16 - (srcRect.L & 15)) * dW >> 4)
	hasLeft := left&15 != 0
	hasRight := right&15 != 0

	var table enlargeTable
	table.start = start
	table.dw, table.sw, table.wholeCols = dW, sW, wholeCols
	w.middle = w.middle[:0]
	colDivider := NewScaleDivider(uint32(sW), 257)
	ebp := start
	if hasLeft {
		covered := uint32(left) * uint32(sW) >> 4
		if uint32(ebp) >= covered {
			table.left = &enlargeColumn{w0: lanes{0x101, 0x101, 0x101, uint16((257 * left) >> 4)}, count: int(covered)}
			ebp -= int(covered)
			if ebp == 0 {
				ebp = dW
			}
		} else {
			table.leftTwo = true
			if covered == 0 {
				return false
			}
			table.left = &enlargeColumn{
				w1:    enlargePartWeight(covered-uint32(ebp), covered, uint32(left)),
				w0:    enlargePartWeight(uint32(ebp), covered, uint32(left)),
				count: ebp + dW - int(covered),
			}
			ebp = ebp + dW - int(covered)
		}
	}
	for c := 0; c < wholeCols; c++ {
		if ebp >= sW {
			ebp -= sW
			if ebp == 0 {
				ebp = dW
			}
			continue
		}
		w.middle = append(w.middle, enlargeColumn{
			w0: broadcast(colDivider.Divide(uint32(ebp))),
			w1: broadcast(colDivider.Divide(uint32(sW - ebp))),
		})
		ebp += dW - sW
	}
	table.middle = w.middle
	if hasRight {
		covered := uint32(right) * uint32(sW) >> 4
		if uint32(ebp) >= covered {
			table.right = &enlargeColumn{w0: lanes{0x101, 0x101, 0x101, uint16((257 * right) >> 4)}}
		} else {
			table.rightTwo = true
			if covered == 0 {
				return false
			}
			table.right = &enlargeColumn{
				w0: enlargePartWeight(uint32(ebp), covered, uint32(right)),
				w1: enlargePartWeight(covered-uint32(ebp), covered, uint32(right)),
			}
		}
	}

	rowDivider := NewScaleDivider(uint32(sH), 257)
	rows := w.rows[:0]
	srcRow := srcRect.T >> 4
	dstRow := dstRect.T >> 4
	acc := int((16 - (srcRect.T & 15)) * dH >> 4)
	partRow := func(part uint32, last bool) bool {
		covered := part * uint32(sH) >> 4
		if uint32(acc) >= covered {
			rows = append(rows, enlargeRowWork{
				kind:   enlargeSingle,
				source: srcRow,
				weight: lanes{0x101, 0x101, 0x101, uint16((257 * part) >> 4)},
				target: dstRow,
			})
			if !last {
				acc -= int(covered)
				if acc == 0 {
					acc = dH
					srcRow++
				}
			}
		} else {
			if covered == 0 {
				return false
			}
			rows = append(rows, enlargeRowWork{
				kind:   enlargeTwo,
				source: srcRow,
				upper:  enlargePartWeight(uint32(acc), covered, part),
				lower:  enlargePartWeight(covered-uint32(acc), covered, part),
				target: dstRow,
			})
			if !last {
				srcRow++
				acc = acc + dH - int(covered)
			}
		}
		dstRow++
		return true
	}
	if top&15 != 0 && !partRow(uint32(top), false) {
		return false
	}
	for r := 0; r < wholeRows; r++ {
		if acc >= sH {
			acc -= sH
			rows = append(rows, enlargeRowWork{kind: enlargeWholeSingle, source: srcRow, target: dstRow})
			if acc == 0 {
				srcRow++
				acc = dH
			}
		} else {
			rows = append(rows, enlargeRowWork{
				kind:   enlargeWholeTwo,
				source: srcRow,
				upper:  broadcast(rowDivider.Divide(uint32(acc))),
				lower:  broadcast(rowDivider.Divide(uint32(sH - acc))),
				target: dstRow,
			})
			srcRow++
			acc += dH - sH
		}
		dstRow++
	}
	if weightBottom&15 != 0 && !partRow(uint32(weightBottom), true) {
		return false
	}

	outPixels := boolInt(hasLeft) + wholeCols + boolInt(hasRight)
	w.rows = rows
	output := resizeU32(w.output, outPixels)
	w.output = output
	readPixels := func(row int) func(x int) lanes {
		return func(x int) lanes {
			return readPixelLanes(src, srcRect.L>>4+x, row)
		}
	}
	for i := range rows {
		row := &rows[i]
		upper := readPixels(row.source)
		var lower func(x int) lanes
		if enlargeTwoRows(row.kind) {
			lower = readPixels(row.source + 1)
		}
		two := enlargeTwoRows(row.kind)
		weighted := row.kind == enlargeSingle
		rowWeight := row.weight
		wUpper, wLower := row.upper, row.lower
		read := func(x int) lanes {
			if two {
				return upper(x).mul(wUpper).add(lower(x).mul(wLower)).shift8()
			}
			return upper(x)
		}
		enlargeWalk(&table, read, two, weighted, rowWeight, output)
		for o := 0; o < outPixels; o++ {
			StorePixel(dst, dstRect.L>>4+o, row.target, output[o])
		}
	}
	return true
}

func readPixelLanes(s *Surface, x, y int) lanes {
	if x < 0 || y < 0 || x >= s.Width || y >= s.Height {
		return lanes{}
	}
	off := y*s.Stride + x*4
	return unpackPixel(binaryLE32(s.Pix[off:]))
}

// enlargeWalk is Enlarge32Walk. read returns the source pixel (already mixed
// for a two-source-row walk) at x.
func enlargeWalk(t *enlargeTable, read func(x int) lanes, two, weighted bool, rowWeight lanes, out []uint32) {
	x, o, ebp, m := 0, 0, t.start, 0
	cur := read(0)
	if t.left != nil {
		left := *t.left
		if !t.leftTwo {
			out[o] = enlargeOut(left.w0.mul(cur), weighted, rowWeight)
			o++
			ebp -= left.count
			if ebp == 0 {
				if two {
					x++
				}
				cur = read(x)
				if !two {
					x++
				}
				ebp = t.dw
			}
		} else {
			next := read(x + 1)
			out[o] = enlargeOut(left.w0.mul(cur).add(left.w1.mul(next)), weighted, rowWeight)
			o++
			cur = next
			x++
			ebp = left.count
		}
	}
	reload := false
	sw, dwSw := t.sw, t.dw-t.sw
	for c := t.wholeCols; ; {
		if ebp >= sw {
			if o < len(out) {
				out[o] = enlargeFull(cur, weighted, rowWeight)
			}
			o++
			ebp -= sw
			if ebp == 0 {
				ebp = t.dw
				x++
				c--
				if c == 0 {
					reload = true
					break
				}
				cur = read(x)
				continue
			}
			c--
			if c == 0 {
				break
			}
			continue
		}
		if m >= len(t.middle) {
			break
		}
		e := t.middle[m]
		m++
		next := read(x + 1)
		if o < len(out) {
			out[o] = enlargeOut(e.w0.mul(cur).add(e.w1.mul(next)), weighted, rowWeight)
		}
		o++
		cur = next
		x++
		ebp += dwSw
		c--
		if c == 0 {
			break
		}
	}
	if t.right != nil {
		if reload {
			cur = read(x)
		}
		if !t.rightTwo {
			if o < len(out) {
				out[o] = enlargeOut(cur.mul(t.right.w0), weighted, rowWeight)
			}
		} else {
			if o < len(out) {
				out[o] = enlargeOut(t.right.w0.mul(cur).add(t.right.w1.mul(read(x+1))), weighted, rowWeight)
			}
		}
	}
}
