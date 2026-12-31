package render

import (
	"math"
	"sort"
)

type shapePoint struct {
	x, y int
}

func shapeKey(x, y int) uint64 { return uint64(uint32(x))<<32 | uint64(uint32(y)) }

func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

func ceilDiv(a, b int64) int64 { return -floorDiv(-a, b) }

// ---- Bezier32: GDI's hybrid forward differencing in 32-bit arithmetic ----

const (
	bezInitialShift      = 10
	bezAdditionalShift   = 3
	bezShift             = bezInitialShift + bezAdditionalShift
	bezRound             int32 = 1 << (bezShift - 1)
	bezInitialTestMargin int32 = 6 * 0x2aa0
	bezTestMargin        int32 = bezInitialTestMargin << bezAdditionalShift
	bezMaxSize           int32 = -16384 // 0xFFFFC000
)

type bezBasis32 struct{ e0, e1, e2, e3 int32 }

func bezAbs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func bezMax32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func newBezBasis32(p1, p2, p3, p4 int32) bezBasis32 {
	return bezBasis32{
		e0: p1 << bezInitialShift,
		e1: (p4 - p1) << bezInitialShift,
		e2: (6 * (p2 - p3 - p3 + p4)) << bezInitialShift,
		e3: (6 * (p1 - p2 - p2 + p3)) << bezInitialShift,
	}
}

func (b bezBasis32) parentErrorDividedBy4() int32 {
	return bezMax32(bezAbs32(b.e3), bezAbs32(b.e2+b.e2-b.e3))
}
func (b bezBasis32) err() int32      { return bezMax32(bezAbs32(b.e2), bezAbs32(b.e3)) }
func (b bezBasis32) value() int32    { return (b.e0 + bezRound) >> bezShift }
func (b *bezBasis32) lazyHalve(shift int32) {
	b.e2 = (b.e2 + b.e3) >> 1
	b.e1 = (b.e1 - (b.e2 >> shift)) >> 1
}
func (b *bezBasis32) steadyState(shift int32) {
	b.e0 <<= bezAdditionalShift
	b.e1 <<= bezAdditionalShift
	s := shift - bezAdditionalShift
	if s < 0 {
		b.e2 <<= -s
		b.e3 <<= -s
	} else {
		b.e2 >>= s
		b.e3 >>= s
	}
}
func (b *bezBasis32) halveStepSize() {
	b.e2 = (b.e2 + b.e3) >> 3
	b.e1 = (b.e1 - b.e2) >> 1
	b.e3 >>= 2
}
func (b *bezBasis32) doubleStepSize() {
	b.e1 += b.e1 + b.e2
	b.e3 <<= 2
	b.e2 = (b.e2 << 3) - b.e3
}
func (b *bezBasis32) takeStep() {
	b.e0 += b.e1
	temp := b.e2
	b.e1 += temp
	b.e2 += temp - b.e3
	b.e3 = temp
}

func bezier32Flatten(p [4]shapePoint, out []shapePoint) ([]shapePoint, bool) {
	left := min(min(p[0].x, p[1].x), min(p[2].x, p[3].x)) - 16
	top := min(min(p[0].y, p[1].y), min(p[2].y, p[3].y)) - 16
	x0 := int32(p[0].x - left)
	x1 := int32(p[1].x - left)
	x2 := int32(p[2].x - left)
	x3 := int32(p[3].x - left)
	y0 := int32(p[0].y - top)
	y1 := int32(p[1].y - top)
	y2 := int32(p[2].y - top)
	y3 := int32(p[3].y - top)
	if (x0|x1|x2|x3|y0|y1|y2|y3)&bezMaxSize != 0 {
		return out, false
	}
	x := newBezBasis32(x0, x1, x2, x3)
	y := newBezBasis32(y0, y1, y2, y3)
	shift, steps := int32(0), int32(1)
	for x.err() > bezInitialTestMargin<<shift || y.err() > bezInitialTestMargin<<shift {
		shift += 2
		x.lazyHalve(shift)
		y.lazyHalve(shift)
		steps <<= 1
	}
	x.steadyState(shift)
	y.steadyState(shift)
	x.takeStep()
	y.takeStep()
	steps--
	for {
		out = append(out, shapePoint{x: int(x.value()) + left, y: int(y.value()) + top})
		if steps == 0 {
			return out, true
		}
		if bezMax32(x.err(), y.err()) > bezTestMargin {
			x.halveStepSize()
			y.halveStepSize()
			steps <<= 1
		}
		for steps&1 == 0 && x.parentErrorDividedBy4() <= bezTestMargin>>2 && y.parentErrorDividedBy4() <= bezTestMargin>>2 {
			x.doubleStepSize()
			y.doubleStepSize()
			steps >>= 1
		}
		steps--
		x.takeStep()
		y.takeStep()
	}
}

// ---- Bezier64: GDI's 64-bit cracker in 36.28 fixed point ----

const (
	bz64Fraction = 28
	bz64ErrorHi  = int64((6 * (1 << 15)) >> (32 - bz64Fraction)) << 32
	bz64ErrorLo  = int64(4) << 32
)

type bezBasis64 struct{ e0, e1, e2, e3 int64 }

func newBezBasis64(p1, p2, p3, p4 int64) bezBasis64 {
	return bezBasis64{
		e0: p1 << bz64Fraction,
		e1: (p4 - p1) << bz64Fraction,
		e2: (3 * (p2 - 2*p3 + p4)) << (bz64Fraction + 1),
		e3: (3 * (p1 - 2*p2 + p3)) << (bz64Fraction + 1),
	}
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
func (b bezBasis64) parentError() int64 { return max64(abs64(b.e3<<2), abs64((b.e2<<3)-(b.e3<<2))) }
func (b bezBasis64) err() int64         { return max64(abs64(b.e2), abs64(b.e3)) }
func (b bezBasis64) value() int         { return int((b.e0 + (int64(1) << (bz64Fraction - 1))) >> bz64Fraction) }
func bzR(v int64) int                  { return int((v + (int64(1) << (bz64Fraction - 1))) >> bz64Fraction) }
func (b *bezBasis64) untransform(a0, a1, a2, a3 *int) {
	p2 := 3 * b.e1
	p1 := p2 + p2 - b.e2
	p2 = p1 + p1 - b.e3
	p1 -= b.e3 + b.e3
	p1 = p1/18 + b.e0
	p2 = p2/18 + b.e0
	*a0 = bzR(b.e0)
	*a1 = bzR(p1)
	*a2 = bzR(p2)
	*a3 = bzR(b.e0 + b.e1)
}
func (b *bezBasis64) halveStepSize() {
	b.e2 = (b.e2 + b.e3) >> 3
	b.e1 = (b.e1 - b.e2) >> 1
	b.e3 >>= 2
}
func (b *bezBasis64) doubleStepSize() {
	b.e1 = (b.e1 << 1) + b.e2
	b.e3 <<= 2
	b.e2 = (b.e2 << 3) - b.e3
}
func (b *bezBasis64) takeStep() {
	b.e0 += b.e1
	temp := b.e2
	b.e1 += b.e2
	b.e2 += temp - b.e3
	b.e3 = temp
}

func bezier64Flatten(p [4]shapePoint, out []shapePoint) []shapePoint {
	xHigh := newBezBasis64(int64(p[0].x), int64(p[1].x), int64(p[2].x), int64(p[3].x))
	yHigh := newBezBasis64(int64(p[0].y), int64(p[1].y), int64(p[2].y), int64(p[3].y))
	stepsHigh, stepsLow := 1, 0
	for xHigh.err() > bz64ErrorHi || yHigh.err() > bz64ErrorHi {
		stepsHigh <<= 1
		xHigh.halveStepSize()
		yHigh.halveStepSize()
	}
	var xLow, yLow bezBasis64
	for {
		if stepsLow == 0 {
			var a0, a1, a2, a3, b0, b1, b2, b3 int
			xHigh.untransform(&a0, &a1, &a2, &a3)
			yHigh.untransform(&b0, &b1, &b2, &b3)
			xLow = newBezBasis64(int64(a0), int64(a1), int64(a2), int64(a3))
			yLow = newBezBasis64(int64(b0), int64(b1), int64(b2), int64(b3))
			stepsLow = 1
			for xLow.err() > bz64ErrorLo || yLow.err() > bz64ErrorLo {
				stepsLow <<= 1
				xLow.halveStepSize()
				yLow.halveStepSize()
			}
			stepsHigh--
			if stepsHigh != 0 {
				xHigh.takeStep()
				yHigh.takeStep()
				if xHigh.err() > bz64ErrorHi || yHigh.err() > bz64ErrorHi {
					stepsHigh <<= 1
					xHigh.halveStepSize()
					yHigh.halveStepSize()
				}
				for stepsHigh&1 == 0 && xHigh.parentError() <= bz64ErrorHi && yHigh.parentError() <= bz64ErrorHi {
					xHigh.doubleStepSize()
					yHigh.doubleStepSize()
					stepsHigh >>= 1
				}
			}
		}
		xLow.takeStep()
		yLow.takeStep()
		out = append(out, shapePoint{x: xLow.value(), y: yLow.value()})
		stepsLow--
		if stepsLow == 0 && stepsHigh == 0 {
			return out
		}
		if xLow.err() > bz64ErrorLo || yLow.err() > bz64ErrorLo {
			stepsLow <<= 1
			xLow.halveStepSize()
			yLow.halveStepSize()
		}
		for stepsLow&1 == 0 && xLow.parentError() <= bz64ErrorLo && yLow.parentError() <= bz64ErrorLo {
			xLow.doubleStepSize()
			yLow.doubleStepSize()
			stepsLow >>= 1
		}
	}
}

// ellipsePath is the GDI-compatible path of Ellipse(l,t,r,b) in 28.4 units.
func ellipsePath(left, top, right, bottom int) []shapePoint {
	const kappa = 4 * (math.Sqrt2 - 1) / 3
	w, h := right-left, bottom-top
	cx, cy := left+w/2, top+h/2
	ox := int(math.Ceil(kappa * float64(w) / 2))
	oy := int(math.Floor(kappa * float64(h) / 2))
	control := [13]shapePoint{
		{right, cy}, {right, cy - oy}, {cx + ox, top}, {cx, top},
		{cx - ox, top}, {left, cy - oy}, {left, cy},
		{left, cy + oy}, {cx - ox, bottom}, {cx, bottom},
		{cx + ox, bottom}, {right, cy + oy}, {right, cy},
	}
	points := []shapePoint{control[0]}
	for i := 0; i < 4; i++ {
		var seg [4]shapePoint
		copy(seg[:], control[3*i:3*i+4])
		var ok bool
		points, ok = bezier32Flatten(seg, points)
		if !ok {
			points = bezier64Flatten(seg, points)
		}
	}
	if len(points) > 1 && points[len(points)-1] == points[0] {
		points = points[:len(points)-1]
	}
	return points
}

// Ellipse draws GDI's Ellipse into a surface. brush is 0x00BBGGRR; pen may be
// nil or PS_NULL. The path, scan fill and one-pixel pen follow DibShapes.cpp.
func Ellipse(dst *Surface, l, t, r, b int, brush *Color, pen *Pen) {
	if dst == nil || (dst.BPP != 3 && dst.BPP != 4) {
		return
	}
	penWidth := 0
	if pen != nil && pen.Style != PenNull {
		penWidth = max(1, pen.Width)
	}
	if l > r {
		l, r = r, l
	}
	if t > b {
		t, b = b, t
	}
	if l == r || t == b {
		return
	}
	if pen != nil && pen.Style == PenInsideFrame && penWidth > 1 {
		l += penWidth / 2
		t += penWidth / 2
		r -= (penWidth - 1) / 2
		b -= (penWidth - 1) / 2
	}
	if penWidth == 0 {
		if brush != nil {
			shapeFill(dst, ellipsePath(16*l-8, 16*t-8, 16*(r-1)-8, 16*(b-1)-8), uint32(*brush), nil)
		}
		return
	}
	path := ellipsePath(16*l, 16*t, 16*(r-1), 16*(b-1))
	var wideSet map[uint64]bool
	var widePixels []shapePoint
	if penWidth > 1 {
		var line []shapePoint
		shapeStroke(path, &line, dst.Width, dst.Height)
		r2 := float64(penWidth*penWidth) / 4.0
		reach := penWidth/2 + 1
		wideSet = make(map[uint64]bool, len(line)*(2*reach+1)*(2*reach+1))
		for _, c := range line {
			for dy := -reach; dy <= reach; dy++ {
				for dx := -reach; dx <= reach; dx++ {
					if float64(dx*dx+dy*dy) <= r2 {
						key := shapeKey(c.x+dx, c.y+dy)
						if !wideSet[key] {
							wideSet[key] = true
							widePixels = append(widePixels, shapePoint{c.x + dx, c.y + dy})
						}
					}
				}
			}
		}
	}
	if brush != nil {
		shapeFill(dst, path, uint32(*brush), wideSet)
	}
	if penWidth > 1 {
		for _, p := range widePixels {
			shapeSet(dst, p.x, p.y, uint32(pen.Color))
		}
	} else {
		var line []shapePoint
		shapeStroke(path, &line, dst.Width, dst.Height)
		for _, p := range line {
			shapeSet(dst, p.x, p.y, uint32(pen.Color))
		}
	}
}

func shapeSet(s *Surface, x, y int, color uint32) {
	if x < 0 || y < 0 || x >= s.Width || y >= s.Height {
		return
	}
	off := y*s.Stride + x*s.BPP
	if off+2 >= len(s.Pix) {
		return
	}
	s.Pix[off] = byte(color >> 16)
	s.Pix[off+1] = byte(color >> 8)
	s.Pix[off+2] = byte(color)
	if s.BPP == 4 {
		s.Pix[off+3] = 0
	}
}

type shapeEdge struct{ x0, y0, x1, y1 int }

func shapeFill(s *Surface, polygon []shapePoint, color uint32, except map[uint64]bool) {
	n := len(polygon)
	if n < 3 {
		return
	}
	edges := make([]shapeEdge, 0, n)
	for i := 0; i < n; i++ {
		a := polygon[i]
		b := polygon[(i+1)%n]
		if a.y != b.y {
			if a.y < b.y {
				edges = append(edges, shapeEdge{a.x, a.y, b.x, b.y})
			} else {
				edges = append(edges, shapeEdge{b.x, b.y, a.x, a.y})
			}
		}
	}
	if len(edges) == 0 {
		return
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].y0 < edges[j].y0 })
	active := make([]shapeEdge, 0, len(edges))
	crossings := make([]int64, len(edges))
	next := 0
	maxY := -1 << 31
	for _, e := range edges {
		if e.y1 > maxY {
			maxY = e.y1
		}
	}
	row := int(max(ceilDiv(int64(edges[0].y0), 16), 0))
	for ; 16*int64(row) < int64(maxY) && row < s.Height; row++ {
		y := 16 * int64(row)
		for next < len(edges) && int64(edges[next].y0) <= y {
			active = append(active, edges[next])
			next++
		}
		// Remove edges whose bottom is on or above this row.
		kept := active[:0]
		for _, e := range active {
			if int64(e.y1) > y {
				kept = append(kept, e)
			}
		}
		active = kept
		count := 0
		for _, e := range active {
			den := int64(e.y1 - e.y0)
			num := int64(e.x0)*den + int64(e.x1-e.x0)*(y-int64(e.y0))
			first := ceilDiv(num, 16*den)
			k := count
			count++
			for ; k > 0 && crossings[k-1] > first; k-- {
				crossings[k] = crossings[k-1]
			}
			crossings[k] = first
		}
		for k := 0; k+1 < count; k += 2 {
			first := int(max(crossings[k], 0))
			end := int(min(crossings[k+1], int64(s.Width)))
			for x := first; x < end; x++ {
				if except != nil && except[shapeKey(x, row)] {
					continue
				}
				shapeSet(s, x, row, color)
			}
		}
	}
}

// ---- One-pixel pen ----

var penNudge = [4][2]int{{2, 1}, {-2, 1}, {-2, 1}, {2, 1}}

func dirOf(dx, dy int64) int {
	d := 0
	if dx <= 0 {
		d |= 1
	}
	if dy <= 0 {
		d |= 2
	}
	return d
}
func sign64(v int64) int64 {
	if v > 0 {
		return 1
	}
	if v < 0 {
		return -1
	}
	return 0
}
func nudged(x, y int64, dir int) bool {
	a, b := int64(penNudge[dir][0]), int64(penNudge[dir][1])
	var d int64
	if x != 0 {
		d += sign64(x) * a
	} else {
		d += bitAbs(a)
	}
	if y != 0 {
		d += sign64(y) * b
	} else {
		d += bitAbs(b)
	}
	return d < 0
}
func bitAbs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
func inDiamond(x, y int64, diagonal bool, dir int) bool {
	f := bitAbs(x) + bitAbs(y)
	if f < 8 {
		return true
	}
	if f != 8 {
		return false
	}
	if diagonal {
		return nudged(x, y, dir)
	}
	return (x == 8 && y == 0) || (x == 0 && y == 8)
}
func endPixel(q shapePoint, diagonal bool, dir int) (int64, int64) {
	cx := floorDiv(int64(q.x+8), 16)
	cy := floorDiv(int64(q.y+8), 16)
	for y := cy - 1; y <= cy+1; y++ {
		for x := cx - 1; x <= cx+1; x++ {
			if inDiamond(int64(q.x)-16*x, int64(q.y)-16*y, diagonal, dir) {
				return x, y
			}
		}
	}
	return -1 << 63, -1 << 63
}
func meets(p shapePoint, dx, dy, cx, cy int64, diagonal bool, dir int) bool {
	x0 := int64(p.x) - cx
	y0 := int64(p.y) - cy
	in := func(n, d int64) bool {
		if d < 0 {
			n, d = -n, -d
		}
		x := x0*d + dx*n
		y := y0*d + dy*n
		f := bitAbs(x) + bitAbs(y)
		return f < 8*d || (diagonal && f == 8*d && nudged(x, y, dir))
	}
	within := func(n, d int64) bool {
		if d > 0 {
			return n > 0 && n < d
		}
		return n < 0 && n > d
	}
	onLine := func(x, y int64) bool {
		return dx*(y-y0) == dy*(x-x0) &&
			min(x0, x0+dx) <= x && x <= max(x0, x0+dx) &&
			min(y0, y0+dy) <= y && y <= max(y0, y0+dy)
	}
	if in(0, 1) || in(1, 1) {
		return true
	}
	if dx != 0 && within(-x0, dx) && in(-x0, dx) {
		return true
	}
	if dy != 0 && within(-y0, dy) && in(-y0, dy) {
		return true
	}
	if diagonal {
		return false
	}
	return onLine(8, 0) || onLine(0, 8)
}
func shapeLine(p, q shapePoint, pixels *[]shapePoint, width, height int) {
	dx := int64(q.x - p.x)
	dy := int64(q.y - p.y)
	if dx == 0 && dy == 0 {
		return
	}
	diagonal := bitAbs(dx) == bitAbs(dy)
	dir := dirOf(dx, dy)
	endX, endY := endPixel(q, diagonal, dir)
	tryPixel := func(x, y int64) {
		if (x != endX || y != endY) && meets(p, dx, dy, 16*x, 16*y, diagonal, dir) {
			*pixels = append(*pixels, shapePoint{int(x), int(y)})
		}
	}
	if bitAbs(dx) >= bitAbs(dy) {
		from := max(floorDiv(int64(min(p.x, q.x)-8), 16), -1)
		to := min(ceilDiv(int64(max(p.x, q.x)+8), 16), int64(width))
		for x := from; x <= to; x++ {
			y := floorDiv(int64(p.y)+floorDiv(dy*(16*x-int64(p.x)), dx), 16)
			for yy := y - 1; yy <= y+2; yy++ {
				tryPixel(x, yy)
			}
		}
	} else {
		from := max(floorDiv(int64(min(p.y, q.y)-8), 16), -1)
		to := min(ceilDiv(int64(max(p.y, q.y)+8), 16), int64(height))
		for y := from; y <= to; y++ {
			x := floorDiv(int64(p.x)+floorDiv(dx*(16*y-int64(p.y)), dy), 16)
			for xx := x - 1; xx <= x+2; xx++ {
				tryPixel(xx, y)
			}
		}
	}
}
func shapeStroke(polygon []shapePoint, pixels *[]shapePoint, width, height int) {
	n := len(polygon)
	if n == 1 {
		return
	}
	for i := 0; i < n; i++ {
		p, q := polygon[i], polygon[(i+1)%n]
		if max(p.x, q.x) < -16 || min(p.x, q.x) > 16*width || max(p.y, q.y) < -16 || min(p.y, q.y) > 16*height {
			continue
		}
		shapeLine(p, q, pixels, width, height)
	}
}
