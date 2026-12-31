package render

// subpixelRowKind selects the edge and vertical weights of a destination row.
type subpixelRowKind uint8

const (
	subpixelTopOne subpixelRowKind = iota
	subpixelTopTwo
	subpixelMiddleOne
	subpixelMiddleTwo
	subpixelBottomOne
	subpixelBottomTwo
)

func subpixelTwoRows(kind subpixelRowKind) bool {
	return kind == subpixelTopTwo || kind == subpixelMiddleTwo || kind == subpixelBottomTwo
}

type subpixelWeights struct {
	ax, bx, tailX, srcTailX uint32
	copy                    bool
	averageEdge             bool
	l70, l78, l80, l88      lanes
	l50, l58, l60, l68      lanes
	b0, b8, c0, c8          lanes
	d0, d4, d8, dc          uint16
}

// SubpixelOptions selects the build-specific variants of Subpixel32.
type SubpixelOptions struct {
	// V250 is v2.50's build: it draws one middle row fewer and omits the
	// partly covered bottom row.
	V250 bool
	// AverageEdge is Sis△Camp's edge average for the partly covered right
	// pixel of a two-row middle.
	AverageEdge bool
	// BottomTwo draws the bottom row when the source fraction crosses into
	// another row (Sis△Camp/Raillore behaviour).
	BottomTwo bool
}

type subpixelRowWork struct {
	kind   subpixelRowKind
	source int
	target int
}

// SubpixelWork holds the reusable row list and output pixels of Subpixel32.
type SubpixelWork struct {
	rows   []subpixelRowWork
	output []uint32
}

// Subpixel32 is ScnVm.Subpixel32: a 1/16-pixel copy without scaling. The
// destination rectangle's width and height are also the source extent; srcX
// and srcY are the source position in 1/16 pixels. Both surfaces must be
// 32-bit BGRA.
//
// An optional SubpixelWork may be supplied as the last argument.
func Subpixel32(dst *Surface, dstRect Rect, src *Surface, srcX, srcY int, opts SubpixelOptions, work ...*SubpixelWork) bool {
	var wk *SubpixelWork
	if len(work) > 0 {
		wk = work[0]
	}
	if wk == nil {
		wk = &SubpixelWork{}
	}
	if dst == nil || src == nil || dst.BPP != 4 || src.BPP != 4 {
		return false
	}
	dtx, dty := dstRect.L, dstRect.T
	stx, sty := srcX, srcY
	w, h := dstRect.Width(), dstRect.Height()
	if dtx < 0 || dty < 0 || stx < 0 || sty < 0 || w < 0 || h < 0 {
		return true
	}
	ax := uint32(-dtx) & 15
	bx := uint32(-stx) & 15
	ay := uint32(-dty) & 15
	by := uint32(-sty) & 15
	d0 := (bx - ax) & 15
	d4 := (ax - bx) & 15
	d8 := (by - ay) & 15
	dc := (ay - by) & 15
	middle := uint32(w-int(ax)) >> 4
	tailX := uint32(w-int(ax)) & 15
	srcTailX := uint32(w-int(bx)) & 15
	rowsMiddle := uint32(h-int(ay)) >> 4
	tailY := uint32(h-int(ay)) & 15
	srcTailY := uint32(h-int(by)) & 15
	if middle == 0 || rowsMiddle == 0 || middle > 0x10000 || rowsMiddle > 0x10000 {
		return false
	}

	k := subpixelWeights{
		ax: ax, bx: bx, tailX: tailX, srcTailX: srcTailX,
		copy:        d0 == 0,
		averageEdge: opts.AverageEdge,
		l70:         lanes4(16, ax),
		l78:         lanes4(16, ay),
		l80:         lanes4(16, tailX),
		l88:         lanes4(16, tailY),
		l50:         lanes4(d0, bx),
		l58:         lanes4(d8, by),
		l60:         lanes4(d4, srcTailX),
		l68:         lanes4(dc, srcTailY),
		b0:          lanes4(d0, d0),
		b8:          lanes4(d4, d4),
		c0:          lanes4(d8, d8),
		c8:          lanes4(dc, dc),
		d0:          uint16(d0),
		d4:          uint16(d4),
		d8:          uint16(d8),
		dc:          uint16(dc),
	}
	if opts.AverageEdge {
		k.l60 = lanes4(d4, d4)
	}

	rows := wk.rows[:0]
	srcRow := sty >> 4
	dstRow := dty >> 4
	if ay != 0 {
		if ay > by {
			rows = append(rows, subpixelRowWork{subpixelTopTwo, srcRow, dstRow})
			srcRow++
		} else {
			rows = append(rows, subpixelRowWork{subpixelTopOne, srcRow, dstRow})
			if ay == by {
				srcRow++
			}
		}
		dstRow++
	}
	middleKind := subpixelMiddleOne
	if ay != by {
		middleKind = subpixelMiddleTwo
	}
	drawn := rowsMiddle
	if opts.V250 && middleKind == subpixelMiddleTwo && rowsMiddle >= 2 {
		drawn = rowsMiddle - 1
	}
	for r := uint32(0); r < drawn; r++ {
		rows = append(rows, subpixelRowWork{middleKind, srcRow, dstRow})
		srcRow++
		dstRow++
	}
	if tailY != 0 && !opts.V250 && (tailY <= srcTailY || opts.BottomTwo) {
		kind := subpixelBottomOne
		if tailY > srcTailY {
			kind = subpixelBottomTwo
		}
		rows = append(rows, subpixelRowWork{kind, srcRow, dstRow})
	}

	outPixels := boolInt(ax != 0) + int(middle) + boolInt(tailX != 0)
	dstX := dtx >> 4
	srcXBase := stx >> 4
	wk.rows = rows
	output := resizeU32(wk.output, outPixels)
	wk.output = output
	for i := range rows {
		row := &rows[i]
		two := subpixelTwoRows(row.kind)
		p := func(x int) lanes { return readPixelLanes(src, srcXBase+x, row.source) }
		var q func(x int) lanes
		if two {
			q = func(x int) lanes { return readPixelLanes(src, srcXBase+x, row.source+1) }
		}
		subpixelRowPixels(row.kind, &k, p, q, output, int(middle))
		for o, pixel := range output {
			StorePixel(dst, dstX+o, row.target, pixel)
		}
	}
	return true
}

func storePacked(out []uint32, o int, v lanes) {
	out[o] = v.pack()
}

func storeWords(out []uint32, o int, v lanes) {
	out[o] = uint32(v[0]) | uint32(v[1])<<16
}

func middleAcross(out []uint32, o int, p func(int) lanes, s, n int, d0, d4 uint16) {
	a, b := broadcast(uint32(d0)), broadcast(uint32(d4))
	for i := 0; i < n; i++ {
		v := p(s + i).mul(a).add(p(s+i+1).mul(b)).shift(4)
		out[o+i] = v.pack()
	}
}

func middleVertical(out []uint32, o int, p, q func(int) lanes, s, n int, d8, dc uint16) {
	a, b := broadcast(uint32(d8)), broadcast(uint32(dc))
	for i := 0; i < n; i++ {
		v := p(s + i).mul(a).add(q(s+i).mul(b)).shift(4)
		out[o+i] = v.pack()
	}
}

func middleBilinear(out []uint32, o int, p, q func(int) lanes, s, n int, k *subpixelWeights) {
	wa := uint16(k.d0 * k.d8)
	wb := uint16(k.d4 * k.d8)
	wc := uint16(k.d0 * k.dc)
	wd := uint16(k.d4 * k.dc)
	a, b, c, d := broadcast(uint32(wa)), broadcast(uint32(wb)), broadcast(uint32(wc)), broadcast(uint32(wd))
	for i := 0; i < n; i++ {
		v := p(s + i).mul(a).add(p(s+i+1).mul(b)).add(q(s+i).mul(c)).add(q(s+i+1).mul(d)).shift(8)
		out[o+i] = v.pack()
	}
}

// subpixelRowPixels ports SubpixelRowPixels: left edge, whole pixels, right
// edge.
func subpixelRowPixels(kind subpixelRowKind, k *subpixelWeights, p, q func(int) lanes, out []uint32, middle int) {
	two := subpixelTwoRows(kind)
	wyP, wyQ := k.c0, k.c8
	if kind == subpixelTopTwo {
		wyP = k.l58
	}
	if kind == subpixelBottomTwo {
		wyQ = k.l68
	}
	v := k.l88
	if kind == subpixelTopOne {
		v = k.l78
	}
	s, o := 0, 0

	if k.ax != 0 {
		switch {
		case k.ax <= k.bx:
			var x lanes
			if two {
				x = p(s).mul(wyP).add(q(s).mul(wyQ)).mul(k.l70)
				storePacked(out, o, x.shift(8))
			} else if kind == subpixelMiddleOne {
				x = p(s).mul(k.l70)
				storePacked(out, o, x.shift(4))
			} else {
				x = p(s).mul(k.l70).mul(v)
				storePacked(out, o, x.shift(8))
			}
			if k.ax == k.bx {
				s++
			}
		case two:
			m1 := q(s).mul(k.l50).mul(wyQ)
			x := p(s).mul(k.l50).mul(wyP).add(m1)
			x = x.add(p(s+1).mul(k.b8).mul(wyP)).add(q(s+1).mul(k.b8).mul(wyQ))
			storeWords(out, o, x.shift(8).add(m1))
			s++
		default:
			x := p(s).mul(k.l50).add(p(s+1).mul(k.b8))
			if kind == subpixelMiddleOne {
				storePacked(out, o, x.shift(4))
			} else {
				storePacked(out, o, x.mul(v).shift(8))
			}
			s++
		}
		o++
	}

	// Whole pixels.
	if two {
		if k.copy {
			middleVertical(out, o, p, q, s, middle, k.d8, k.dc)
		} else {
			middleBilinear(out, o, p, q, s, middle, k)
		}
	} else if k.copy {
		for i := 0; i < middle; i++ {
			out[o+i] = p(s + i).pack()
		}
	} else {
		middleAcross(out, o, p, s, middle, k.d0, k.d4)
	}
	s += middle
	o += middle

	if k.tailX != 0 {
		switch {
		case k.tailX <= k.srcTailX:
			var x lanes
			if two {
				x = p(s).mul(wyP).add(q(s).mul(wyQ)).mul(k.l80)
				storePacked(out, o, x.shift(8))
			} else if kind == subpixelMiddleOne {
				x = p(s).mul(k.l80)
				storePacked(out, o, x.shift(4))
			} else {
				x = p(s).mul(k.l80).mul(v)
				storePacked(out, o, x.shift(8))
			}
		case k.averageEdge && kind == subpixelMiddleTwo:
			pa, qa, pb, qb := p(s), q(s), p(s+1), q(s+1)
			var v lanes
			for j := 0; j < 4; j++ {
				v[j] = (pa[j] + qa[j] + pb[j] + qb[j]) >> 2
			}
			storePacked(out, o, v)
		case two:
			x := p(s).mul(k.b0).mul(wyP).add(q(s).mul(k.b0).mul(wyQ))
			x = x.add(p(s+1).mul(k.l60).mul(wyP)).add(q(s+1).mul(k.l60).mul(wyQ))
			storeWords(out, o, x.shift(8))
		default:
			x := p(s).mul(k.b0).add(p(s+1).mul(k.l60))
			if kind == subpixelMiddleOne {
				storePacked(out, o, x.shift(4))
			} else {
				storePacked(out, o, x.mul(v).shift(8))
			}
		}
	}
}

