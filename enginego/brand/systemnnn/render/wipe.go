package render

import (
	"errors"
	"math"
)

// ShardExtent is the coordinate space of the default shatter mesh.
const ShardExtent = 1024

// Wipe errors replace the reference's exceptions.
var (
	// ErrWipeDimensions means the output/before/after surfaces disagree or
	// exceed the render limits.
	ErrWipeDimensions = errors.New("render: incompatible wipe surface dimensions")
	// ErrWipeBuffers means a surface's byte buffer does not match its size.
	ErrWipeBuffers = errors.New("render: incompatible wipe pixel buffers")
)

// SupportsWipe reports whether the transition registry knows this type.
// Unknown types still cross-fade in DrawWipe, matching the reference.
func SupportsWipe(wipeType int) bool { return wipeType >= 0 && wipeType <= 95 }

type wipe struct {
	output *Surface
	before *Surface
	after  *Surface
	frame  uint32
	frames uint32
	width  int
	height int
}

func (w *wipe) scale(length int) int {
	return int(int64(length) * int64(w.frame) / int64(w.frames))
}

func (w *wipe) remaining(length int) int {
	return int(int64(length) * int64(w.frames-w.frame) / int64(w.frames))
}

func (w *wipe) reverse() {
	w.before, w.after = w.after, w.before
	w.frame = w.frames - w.frame
}

func (w *wipe) offset(x, y int) int {
	return (y*w.output.Width + x) * 3
}

// rectangle copies a clipped source rectangle to (dx,dy). Source coordinates
// are in the same canvas space as the output, as in the reference wipe code.
func (w *wipe) rectangle(source *Surface, x, y, width, height, dx, dy int) {
	left := maxInt(maxInt(0, -x), -dx)
	right := minInt(minInt(width, w.width-x), w.width-dx)
	top := maxInt(maxInt(0, -y), -dy)
	bottom := minInt(minInt(height, w.height-y), w.height-dy)
	if left >= right || top >= bottom {
		return
	}
	bytes := (right - left) * 3
	for row := top; row < bottom; row++ {
		dst := w.offset(dx+left, dy+row)
		src := w.offset(x+left, y+row)
		copy(w.output.RGB[dst:dst+bytes], source.RGB[src:src+bytes])
	}
}

func (w *wipe) span(source *Surface, y, left, right int) {
	if y < 0 || y >= w.height {
		return
	}
	left = clampIntRange(left, 0, w.width)
	right = clampIntRange(right, 0, w.width)
	if right <= left {
		return
	}
	at := w.offset(left, y)
	copy(w.output.RGB[at:at+(right-left)*3], source.RGB[at:at+(right-left)*3])
}

func (w *wipe) pixel(source *Surface, x, y, dx, dy int) {
	if x < 0 || y < 0 || x >= w.width || y >= w.height || dx < 0 || dy < 0 || dx >= w.width || dy >= w.height {
		return
	}
	dst := w.offset(dx, dy)
	src := w.offset(x, y)
	copy(w.output.RGB[dst:dst+3], source.RGB[src:src+3])
}

func (w *wipe) repeatPixel(source *Surface, x, y, left, right int) {
	if y < 0 || y >= w.height || left >= right || x < 0 || x >= w.width {
		return
	}
	src := w.offset(x, y)
	dst := w.offset(left, y)
	for col := left; col < right; col++ {
		copy(w.output.RGB[dst:dst+3], source.RGB[src:src+3])
		dst += 3
	}
}

// edge reveals `after` left of x and `before` right of it, with a soft
// gradient ramp in between.
func (w *wipe) edge(y, x, gradient int) {
	left := clampIntRange(x, 0, w.width)
	right := clampIntRange(x+gradient, 0, w.width)
	w.span(w.after, y, 0, left)
	w.span(w.before, y, right, w.width)
	step := 256 / maxInt(1, gradient)
	for col := left; col < right; col++ {
		alpha := 256 - (col-x)*step
		at := w.offset(col, y)
		for i := at; i < at+3; i++ {
			w.output.RGB[i] = byte(((int(w.before.RGB[i]) * (256 - alpha)) >> 8) +
				((int(w.after.RGB[i]) * alpha) >> 8))
		}
	}
}

// nextRandom is the Windows CRT 15-bit sequence used by the original wipes.
func nextRandom(seed *uint32) uint32 {
	*seed = *seed*214013 + 2531011
	return (*seed >> 16) & 0x7fff
}

// randomAt advances the CRT generator's affine recurrence in logarithmic
// time, so resuming a wipe produces the same samples regardless of draw order.
func randomAt(position uint64) uint32 {
	seed, multiply, addend := uint32(1), uint32(214013), uint32(2531011)
	for position != 0 {
		if position&1 != 0 {
			seed = seed*multiply + addend
		}
		addend *= multiply + 1
		multiply *= multiply
		position >>= 1
	}
	return seed
}

func curtainWipe(w *wipe, vertical bool) {
	size := w.width
	if vertical {
		size = w.height
	}
	blocks := (size + 31) / 32
	position := w.scale(blocks + 16)
	complete := clampIntRange(position-15, 0, blocks)
	for at := 0; at < size; at += 16 {
		block := at / 32
		var exposed int
		if block < complete {
			exposed = 16
		} else if block >= position {
			exposed = 0
		} else {
			exposed = maxInt(0, minInt(position+1, 15)-(block-complete))
		}
		n := minInt(16, size-at)
		end := minInt(n, exposed)
		if vertical {
			w.rectangle(w.after, 0, at, w.width, end, 0, at)
			w.rectangle(w.before, 0, at+end, w.width, n-end, 0, at+end)
		} else {
			w.rectangle(w.after, at, 0, end, w.height, at, 0)
			w.rectangle(w.before, at+end, 0, n-end, w.height, at+end, 0)
		}
	}
}

func zebraWipe(w *wipe) {
	half := w.height / 2
	exposed := w.scale(half)
	for y := 0; y < w.height; y++ {
		row := half - y/2
		var reveal bool
		if y%2 == 0 {
			reveal = row < exposed
		} else {
			reveal = row >= half-exposed
		}
		if reveal {
			w.span(w.after, y, 0, w.width)
		} else {
			w.span(w.before, y, 0, w.width)
		}
	}
}

func slideWipe(w *wipe, shiftOld bool) {
	start := w.remaining(w.width + w.height)
	for y := 0; y < w.height; y++ {
		edge := clampIntRange(start-y, 0, w.width)
		if shiftOld {
			w.rectangle(w.before, w.width-edge, y, edge, 1, 0, y)
		} else {
			w.rectangle(w.before, 0, y, edge, 1, 0, y)
		}
		w.rectangle(w.after, 0, y, w.width-edge, 1, edge, y)
	}
}

func circleWipe(input wipe, reverse, warp bool) {
	w := &input
	if reverse {
		w.reverse()
	}
	cx, cy := w.width/2, w.height/2
	radius := w.scale(int(math.Sqrt(float64(cx*cx+cy*cy))) + 1)
	for y := 0; y < w.height; y++ {
		dy := y - cy
		square := radius*radius - dy*dy
		span := 0
		if square > 0 {
			span = int(math.Sqrt(float64(square)) + 0.5)
		}
		left := maxInt(0, cx-span)
		right := minInt(w.width, cx+span)
		if span >= cx && square > 0 && !warp {
			right = w.width
		}
		w.span(w.before, y, 0, left)
		if warp {
			// Warp uses the same mask as Circle but consumes both sources
			// from their left edges as successive spans are copied.
			w.rectangle(w.after, 0, y, right-left, 1, left, y)
			w.rectangle(w.before, left, y, w.width-right, 1, right, y)
		} else {
			w.span(w.after, y, left, right)
			w.span(w.before, y, right, w.width)
		}
	}
}

func clockWipe(w *wipe) {
	count, total := w.frame, w.frames
	quarter, half := total/4, total/2
	third := uint32(uint64(3) * uint64(total) / 4)
	cx, cy := w.width/2, w.height/2
	tangent := math.Abs(math.Tan(6.28318 * float64(count) / float64(total)))
	if count == quarter || count == third {
		tangent = float64(cx + 1)
	}
	for y := 0; y < w.height; y++ {
		dx := int(math.Min(float64(cx), math.Abs(float64(y-cy))*tangent+0.5))
		switch {
		case count <= quarter:
			end := cx
			if y <= cy {
				end = cx + dx
			}
			w.span(w.before, y, 0, cx)
			w.span(w.after, y, cx, end)
			w.span(w.before, y, end, w.width)
		case count <= third:
			start := cx
			if y <= cy {
				start = cx
			} else if count <= half {
				start = cx + dx
			} else {
				start = cx - dx
			}
			w.span(w.before, y, 0, start)
			w.span(w.after, y, start, w.width)
		default:
			left := cx
			if y <= cy {
				left = cx - dx
			}
			w.span(w.after, y, 0, left)
			if y <= cy {
				w.span(w.before, y, left, cx)
			} else {
				w.span(w.after, y, left, cx)
			}
			w.span(w.after, y, cx, w.width)
		}
	}
}

func moveWipe(input wipe, wipeType int) {
	w := &input
	if wipeType >= 14 {
		w.reverse()
	}
	x, y := w.remaining(w.width), w.remaining(w.height)
	dx := [4]int{0, 1, 0, -1}
	dy := [4]int{-1, 0, 1, 0}
	direction := (wipeType - 10) % 4
	w.rectangle(w.before, 0, 0, w.width, w.height, 0, 0)
	w.rectangle(w.after, 0, 0, w.width, w.height, dx[direction]*x, dy[direction]*y)
}

func doorWipe(input wipe, wipeType int) {
	w := &input
	if wipeType >= 20 {
		w.reverse()
	}
	if wipeType%2 == 0 {
		center := w.height / 2
		delta := w.remaining(center)
		w.rectangle(w.before, 0, center-delta, w.width, delta*2, 0, center-delta)
		w.rectangle(w.after, 0, 0, w.width, center, 0, -delta)
		w.rectangle(w.after, 0, center, w.width, w.height-center, 0, center+delta)
	} else {
		center := w.width / 2
		delta := w.remaining(center)
		w.rectangle(w.before, center-delta, 0, delta*2, w.height, center-delta, 0)
		w.rectangle(w.after, 0, 0, center, w.height, -delta, 0)
		w.rectangle(w.after, center, 0, w.width-center, w.height, center+delta, 0)
	}
}

func paintOverWipe(w *wipe) {
	edge := w.scale(w.width * 2)
	for y := 0; y < w.height; y++ {
		if edge < w.width {
			w.repeatPixel(w.before, maxInt(0, edge-1), y, 0, edge)
			w.span(w.before, y, edge, w.width)
		} else {
			exposed := edge - w.width
			w.span(w.after, y, 0, exposed)
			w.repeatPixel(w.after, exposed, y, exposed, w.width)
		}
	}
}

func gravityWipe(w *wipe, moveOld bool) {
	fall := uint32(maxInt(1, int(uint64(9)*uint64(w.frames)/17)))
	firstBounce := uint32(maxInt(1, int(uint64(6)*uint64(w.frames)/17)))
	elapsed := float64(w.frame)
	gravity := 2.0 * float64(w.height) / (float64(fall) * float64(fall))
	velocity := gravity * float64(fall)
	var height float64
	if w.frame < fall {
		t := elapsed / float64(fall)
		height = float64(w.height) * (1.0 - t*t)
	} else if w.frame-fall < firstBounce {
		t := elapsed - float64(fall)
		height = velocity*t/3.0 - gravity*t*t/2.0
	} else {
		t := elapsed - float64(fall) - float64(firstBounce)
		height = velocity*t/9.0 - gravity*t*t/2.0
	}
	offset := clampIntRange(int(height+0.5), 0, w.height)
	if moveOld {
		w.rectangle(w.before, 0, 0, w.width, offset, 0, w.height-offset)
		w.rectangle(w.after, 0, 0, w.width, w.height-offset, 0, 0)
	} else {
		w.rectangle(w.before, 0, w.height-offset, w.width, offset, 0, w.height-offset)
		w.rectangle(w.after, 0, offset, w.width, w.height-offset, 0, 0)
	}
}

func rasterWipe(w *wipe, blackEdges bool) {
	second := w.frame >= w.frames/2
	source := w.before
	if second {
		source = w.after
	}
	span := w.frame
	if second {
		span = w.frames - w.frame
	}
	amplitude := 1.8 * float64(w.width) * float64(span) / float64(w.frames)
	radians := 3.14159 * 8.0 / float64(w.height)
	for y := 0; y < w.height; y++ {
		phase := (float64(y) + 10.0*float64(w.frame)) * radians
		displacement := clampIntRange(int(math.Cos(phase)*amplitude+0.5), 1-w.width, w.width-1)
		left := maxInt(0, -displacement)
		right := w.width - maxInt(0, displacement)
		w.rectangle(source, maxInt(0, displacement), y, right-left, 1, left, y)
		if !blackEdges {
			w.repeatPixel(source, 0, y, 0, left)
			w.repeatPixel(source, w.width-1, y, right, w.width)
		} else {
			row := w.offset(0, y)
			clear(w.output.RGB[row : row+left*3])
			clear(w.output.RGB[row+right*3 : row+w.width*3])
		}
	}
}

func shapeRow(w *wipe, y int, lengths []int) {
	x := 0
	reveal := false
	for _, length := range lengths {
		end := minInt(w.width, x+maxInt(0, length))
		if reveal {
			w.span(w.after, y, x, end)
		} else {
			w.span(w.before, y, x, end)
		}
		x = end
		reveal = !reveal
	}
	w.span(w.before, y, x, w.width)
}

func shapeSpan(w *wipe, y, left, right int) {
	start := clampIntRange(left, 0, w.width)
	end := clampIntRange(right+1, start, w.width)
	shapeRow(w, y, []int{start, end - start})
}

func shapeLobes(w *wipe, y, left, right, left2, right2 int) {
	// The original six-segment mask uses an inclusive left lobe and counts
	// the centre gap from the clamped right edge of that lobe.
	left = clampIntRange(left, 0, w.width)
	right = minInt(right, w.width-1)
	gap := minInt(left2, w.width) + 1 - maxInt(0, right)
	shapeRow(w, y, []int{left, right + 1 - left, gap, right2 - left2})
}

func scanX(from, to, row, begin, end int) int {
	return from + (to-from)*(row-begin)/maxInt(1, end-begin)
}

func starWipe(input wipe, reverse bool) {
	w := &input
	if reverse {
		w.reverse()
	}
	radius := 1.8 * float64(w.width) * float64(w.frame) / float64(w.frames)
	inner := radius * (3.0 - math.Sqrt(5.0)) / 2.0
	sin18, cos18 := math.Sin(3.14159/10.0), math.Cos(3.14159/10.0)
	sin36, cos36 := math.Sin(3.14159/5.0), math.Cos(3.14159/5.0)
	cx, cy := w.width/2, w.height/2
	y0 := int(-radius + 0.5)
	y1 := int(-radius*sin18 + 0.5)
	y3 := int(inner*sin18 + 0.5)
	y4 := int(inner + 0.5)
	y5 := int(radius*cos36 + 0.5)
	x1 := int(-inner*sin36 + 0.5)
	x2 := int(-radius * cos18)
	x3 := int(-inner*cos18 + 0.5)
	x5 := int(-radius*sin36 + 0.5)
	for y := 0; y < w.height; y++ {
		row := y - cy
		switch {
		case row < y0 || row >= y5:
			w.span(w.before, y, 0, w.width)
		case row < y1:
			x := scanX(0, x1, row, y0, y1-1)
			shapeSpan(w, y, cx+x, cx-x)
		case row < y3:
			x := scanX(x2, x3, row, y1, y3-1)
			shapeSpan(w, y, cx+x, cx-x)
		case row < y4:
			x := scanX(x3, x5, row, y3, y5)
			shapeSpan(w, y, cx+x, cx-x)
		default:
			x := scanX(x3, x5, row, y3, y5-1)
			split := scanX(0, x5, row, y4, y5-1)
			shapeLobes(w, y, cx+x, cx+split, cx-split, cx-x)
		}
	}
}

func heartWipe(input wipe, reverse bool) {
	w := &input
	if reverse {
		w.reverse()
	}
	radius := 0.6 * float64(w.width) * float64(w.frame) / float64(w.frames)
	radius2 := radius * radius
	diagonal := radius * math.Sqrt(2.0) / 2.0
	cx, cy := w.width/2, w.height/2
	top := int(-radius - diagonal + 0.5)
	middle := int(-diagonal + 0.5)
	tip := int(radius*2.0 + 0.5)
	baseX := int(-radius - diagonal + 0.5)
	spanAt := func(distance int) float64 {
		return math.Sqrt(math.Max(0, radius2-float64(distance)*float64(distance)))
	}
	round := func(x float64) int { return int(x + 0.5) }
	for y := 0; y < w.height; y++ {
		row := y - cy
		switch {
		case row < top || row > tip:
			w.span(w.before, y, 0, w.width)
		case row <= middle:
			x := spanAt(middle - row)
			shapeLobes(w, y, round(float64(cx)-radius-x), round(float64(cx)-radius+x),
				round(float64(cx)+radius-x), round(float64(cx)+radius+x))
		case row <= 0:
			x := spanAt(row - middle - 1)
			shapeSpan(w, y, round(float64(cx)-radius-x), round(float64(cx)+radius+x))
		default:
			x := scanX(baseX, 0, row, 1, tip)
			shapeSpan(w, y, cx+x, cx-x)
		}
	}
}

type starRow struct {
	count int
	x     [4]int
}

func (r *starRow) add(position int, right bool) {
	if right && r.count == 2 {
		r.x[1] = maxInt(r.x[1], position)
	} else if r.count < 4 && (r.count%2 != 0) == right {
		r.x[r.count] = position
		r.count++
	}
}

func turningStar(input wipe, reverse, slow bool) {
	w := &input
	if reverse {
		w.reverse()
	}
	radius := 1.8 * float64(w.width) * float64(w.frame) / float64(w.frames)
	inner := radius * (3.0 - math.Sqrt(5.0)) / 2.0
	span := 720
	if slow {
		span = 216
	}
	rotation := w.scale(span) % 72
	cx, cy := w.width/2, w.height/2
	const radians = 3.14159 / 180.0
	var points [10]Point
	for i := 0; i < 5; i++ {
		degree := rotation + 198 + i*72
		outer := float64(degree%360) * radians
		inside := float64((degree+36)%360) * radians
		points[i] = Point{int(float64(cx) + radius*math.Cos(outer) + 0.5), int(float64(cy) + radius*math.Sin(outer) + 0.5)}
		points[i+5] = Point{int(float64(cx) + inner*math.Cos(inside) + 0.5), int(float64(cy) + inner*math.Sin(inside) + 0.5)}
	}
	type edge struct {
		from, to int
		right    bool
	}
	edges := [10]edge{
		{0, 9, false}, {0, 5, true}, {9, 4, false}, {8, 4, true}, {1, 5, false},
		{1, 6, true}, {8, 3, false}, {7, 3, true}, {2, 7, true}, {6, 2, true},
	}
	rows := make([]starRow, w.height)
	for _, e := range edges {
		start, end := points[e.from], points[e.to]
		right := e.right
		if end.Y < start.Y {
			start, end = end, start
			right = !right
		}
		for y := maxInt(0, start.Y); y <= minInt(w.height-1, end.Y); y++ {
			rows[y].add(scanX(start.X, end.X, y, start.Y, end.Y), right)
		}
	}
	for y := 0; y < w.height; y++ {
		row := rows[y]
		if row.count == 0 {
			w.span(w.before, y, 0, w.width)
			continue
		}
		for i := row.count; i < 4; i++ {
			row.x[i] = w.width
		}
		for i := range row.x {
			row.x[i] = clampIntRange(row.x[i], 0, w.width)
		}
		shapeRow(w, y, []int{row.x[0], row.x[1] - row.x[0], row.x[2] - row.x[1], row.x[3] - row.x[2]})
	}
}

type shardEdge struct {
	points    []Point
	last      int
	index     int
	direction int
	row       int
}

func (e *shardEdge) point(i int) Point { return e.points[clampIntRange(i, 0, e.last)] }

func (e *shardEdge) height() int { return e.point(e.index+e.direction).Y - e.point(e.index).Y }

func (e *shardEdge) x() int {
	start, end := e.point(e.index), e.point(e.index+e.direction)
	fraction := float32(1) / float32(maxInt(1, e.height()))
	return int(float32(start.X) + (float32(end.X-start.X) * float32(e.row) * fraction) + 0.5)
}

func (e *shardEdge) advance() {
	e.row++
	if e.row >= e.height() {
		e.index += e.direction
		e.row = 0
	}
}

func (e *shardEdge) finishPrevious() {
	e.index -= e.direction
	e.row = e.height()
}

func shatterWipe(input wipe, reverse bool) {
	w := &input
	if reverse {
		w.reverse()
	}
	w.rectangle(w.after, 0, 0, w.width, w.height, 0, 0)
	vertices := make([]Point, len(defaultShardMesh.vertices))
	for i := range vertices {
		vertices[i] = scaleShardVertex(defaultShardMesh.vertices[i], w.width, w.height)
	}
	hold := w.frames / 5
	early := float32(10.0*0.001) * float32(minInt(int(w.frame), int(hold)))
	burst := float32(math.Hypot(float64(w.width), float64(w.height))) / 30.0 * 0.3
	elapsed := float32(int(w.frame) - minInt(int(w.frame), int(hold)))
	duration := float32(w.frames - hold)
	if duration == 0 {
		duration = 1
	}
	for _, face := range defaultShardMesh.faces {
		count := face[0]
		var polygon [10]Point
		var center Point
		bottom := 0
		for i := 0; i < count; i++ {
			point := vertices[face[i+1]]
			polygon[i] = point
			center.X += point.X
			center.Y += point.Y
			bottom = maxInt(bottom, point.Y)
		}
		polygon[count] = polygon[0]
		x := center.X/count - w.width/2
		y := center.Y/count - w.height/2
		angle := math.Atan2(float64(y), float64(x))
		speed := 30.0 * (1.0 + math.Max(1.0, math.Hypot(float64(x), float64(y)))/200.0)
		offset := func(velocity float32) int {
			return int(velocity*early + velocity*elapsed*burst/duration + 0.5)
		}
		dx := offset(float32(math.Cos(angle) * speed))
		dy := offset(float32(math.Sin(angle) * speed))
		top := polygon[0].Y
		if bottom+dy < 0 || top+dy >= w.height || dx <= -w.width || dx >= w.width {
			continue
		}
		left := shardEdge{points: polygon[:], last: count, index: 0, direction: 1}
		right := shardEdge{points: polygon[:], last: count, index: count, direction: -1}
		if right.height() == 0 {
			right.index--
		}
		for sy := top; sy <= bottom && sy+dy < w.height; sy++ {
			from, to := left.x(), right.x()
			if to > from && sy+dy >= 0 {
				w.rectangle(w.before, from, sy, to-from+1, 1, from+dx, sy+dy)
			}
			left.advance()
			right.advance()
			if sy == bottom-1 && (left.height() == 0 || right.height() == 0) {
				left.finishPrevious()
				right.finishPrevious()
			}
		}
	}
}

func gazaWipe(input wipe, reverse bool, gradient int) {
	w := &input
	if reverse {
		w.reverse()
	}
	seed := uint32(1)
	for y := 0; y < w.height; y++ {
		start := -int(nextRandom(&seed))*w.width/32768 - gradient
		end := w.width + int(nextRandom(&seed))*w.width/65536
		w.edge(y, start+w.scale(end-start), gradient)
	}
}

func beachWipe(input wipe, reverse bool, gradient int) {
	w := &input
	if reverse {
		w.reverse()
	}
	const radians = 3.14159 / 180.0
	phase := [3]int{0, 70, 250}
	wave := [3]int{2, 3, 7}
	time := [3]int{35, 53, 21}
	count := int(w.frame % 360)
	amplitude := [3]float64{8.0, 5.0, 2.0}
	for i := range amplitude {
		amplitude[i] *= float64(w.width) * (math.Sin(float64((count*time[i])%360)*radians) + 1.5) / 500.0
	}
	start := int(int64(w.width)*13*int64(w.frame)/(10*int64(w.frames))) - w.width*3/20
	for y := 0; y < w.height; y++ {
		x := float64(start)
		for i := range amplitude {
			x += amplitude[i] * math.Sin(float64((phase[i]+count*17+wave[i]*y)%360)*radians)
		}
		w.edge(y, int(x+0.5), gradient)
	}
}

func mosaicWipe(input wipe) {
	w := &input
	half := uint32(maxInt(1, int(w.frames/2)))
	if w.frame >= half {
		w.reverse()
	}
	block := int(clampInt64(int64((uint64(w.frame)+1)*64/uint64(half)), 1, 64))
	seed := w.frame + 1
	limit := func(size int) uint32 {
		if size%block == 0 {
			return uint32(block)
		}
		return uint32(size % block)
	}
	dx := int(nextRandom(&seed) % limit(w.width))
	dy := int(nextRandom(&seed) % limit(w.height))
	stride := w.width * 3
	for y := 0; y < w.height; y += block {
		first := w.offset(0, y)
		for x := 0; x < w.width; x += block {
			// The reference reads past the row end into the next row for
			// the sample; keep the contiguous read while staying in bounds.
			sampleAt := w.offset(x+dx, y+dy)
			var sample []byte
			if sampleAt+3 <= len(w.before.RGB) {
				sample = w.before.RGB[sampleAt : sampleAt+3]
			} else {
				sample = []byte{0, 0, 0}
			}
			dst := first + x*3
			for i := 0; i < minInt(block, w.width-x); i++ {
				copy(w.output.RGB[dst:dst+3], sample)
				dst += 3
			}
		}
		for row := 1; row < minInt(block, w.height-y); row++ {
			copy(w.output.RGB[first+row*stride:first+row*stride+stride], w.output.RGB[first:first+stride])
		}
	}
}

func randomStripWipe(w *wipe) {
	// Each frame consumes one new CRT sample per row. Re-rendering a frame or
	// resuming mid-wipe recreates the same samples independently of order.
	seed := randomAt(uint64(w.frame) * uint64(uint32(w.height)))
	for y := 0; y < w.height; y++ {
		source := w.before
		if nextRandom(&seed)%w.frames < w.frame {
			source = w.after
		}
		w.span(source, y, 0, w.width)
	}
}

func addWipe(input wipe) {
	w := &input
	half := uint32(maxInt(1, int(w.frames/2)))
	if w.frame >= half {
		w.reverse()
		half = uint32(maxInt(1, int(w.frames-half)))
	}
	gain := int(min64(256, int64(256)*int64(w.frame)/int64(half)))
	for i := range w.output.RGB {
		w.output.RGB[i] = byte(minInt(255, int(w.before.RGB[i])+((int(w.after.RGB[i])*gain)>>8)))
	}
}

func turnPageWipe(w *wipe) {
	fold := w.scale(w.height)
	reflected := minInt(maxInt(0, fold-1), w.height-fold)
	w.rectangle(w.after, 0, 0, w.width, fold, 0, 0)
	for y := 0; y < reflected; y++ {
		w.rectangle(w.after, 0, fold-2-y, w.width, 1, 0, fold+y)
	}
	w.rectangle(w.before, 0, fold+reflected, w.width, w.height-fold-reflected, 0, fold+reflected)
}

func blindRows(w *wipe, first, last, travel int, down bool) {
	direction := -1
	if down {
		direction = 1
	}
	row := first + travel
	if down {
		row = last - travel
	}
	edge := clampIntRange(row, first, last)
	start, end := edge, last
	if down {
		start, end = first, edge
	}
	w.rectangle(w.before, 0, start, w.width, end-start, 0, start)
	speed := 0
	for source := row; ; source += direction {
		if down {
			if source >= last {
				break
			}
		} else if source < first {
			break
		}
		if row >= first && row < last && source >= first && source < last {
			w.rectangle(w.before, 0, source, w.width, 1, 0, row)
		}
		speed = minInt(8, speed+1)
		row += direction * speed
	}
}

func blindsWipe(input wipe, wipeType int) {
	w := &input
	if wipeType%2 != 0 {
		w.reverse()
	}
	distance := w.height + w.height/8 + 28
	w.rectangle(w.after, 0, 0, w.width, w.height, 0, 0)
	if wipeType < 4 {
		blindRows(w, 0, w.height, w.scale(distance), wipeType < 2)
	} else {
		half := w.height / 2
		travel := w.scale(distance / 2)
		blindRows(w, 0, half, travel, false)
		blindRows(w, half, w.height, travel, true)
	}
}

func multiplyWipe(input wipe) {
	w := &input
	half := uint32(maxInt(1, int(w.frames/2)))
	if w.frame > half {
		w.reverse()
	}
	alpha := int(uint64(256) * uint64(w.frame) / uint64(half))
	for i := range w.output.RGB {
		before := int(w.before.RGB[i])
		after := int(w.after.RGB[i])
		w.output.RGB[i] = byte((before*(256-alpha) + ((before*after)>>8)*alpha) >> 8)
	}
}

func pushWipe(w *wipe, direction int) {
	dx := [4]int{0, -1, 0, 1}
	dy := [4]int{1, 0, -1, 0}
	x := w.scale(w.width) * dx[direction]
	y := w.scale(w.height) * dy[direction]
	w.rectangle(w.before, 0, 0, w.width, w.height, x, y)
	w.rectangle(w.after, 0, 0, w.width, w.height, x-w.width*dx[direction], y-w.height*dy[direction])
}

func diagonalWipe(input wipe, direction int) {
	w := &input
	if direction >= 2 {
		w.reverse()
	}
	const gradient = 64
	offset := w.scale(gradient+w.width+w.height) - gradient
	for y := 0; y < w.height; y++ {
		distance := y
		if direction == 1 || direction == 2 {
			distance = w.height - y
		}
		w.edge(y, offset-distance, gradient)
	}
}

func squareScale(extent int, elapsed, duration uint32) int {
	numerator := uint64(elapsed) * uint64(elapsed)
	if extent == 0 {
		return 0
	}
	if numerator <= math.MaxUint64/uint64(uint32(extent)) {
		return int((numerator * uint64(uint32(extent))) / (uint64(duration) * uint64(duration)))
	}
	ratio := float64(elapsed) / float64(duration)
	return int(float64(extent) * ratio * ratio)
}

func slotsWipe(w *wipe, count int, horizontal bool) {
	if w.frame >= w.frames-1 {
		w.rectangle(w.after, 0, 0, w.width, w.height, 0, 0)
		return
	}
	turns := [5]int{2, 3, 5, 4, 1}
	length, breadth := w.height, w.width
	if horizontal {
		length, breadth = w.width, w.height
	}
	bandWidth := breadth / count
	for i := 0; i < count; i++ {
		start := i * bandWidth
		size := bandWidth
		if i == count-1 {
			size = breadth - start
		}
		delay := uint32(count + 1 - i)
		duration := uint32(1)
		if w.frames > delay {
			duration = w.frames - delay
		}
		elapsed := uint32(0)
		if w.frame < duration {
			elapsed = duration - w.frame
		}
		revolution := length * 2
		position := squareScale((turns[i]*2+1)*length, elapsed, duration) % revolution
		if i%2 != 0 {
			position = -position
		}
		position = (position + length + revolution) % revolution
		band := func(source *Surface, shift int) {
			if horizontal {
				w.rectangle(source, 0, start, length, size, shift, start)
			} else {
				w.rectangle(source, start, 0, size, length, start, shift)
			}
		}
		band(w.before, position-revolution)
		band(w.after, position-length)
		band(w.before, position)
	}
}

func zoomWipe(input wipe, level int) {
	w := &input
	half := uint32(maxInt(1, int(w.frames/2)))
	if w.frame >= half {
		w.reverse()
	}
	progress := minInt(int(w.frame), int(half))
	divisor := 4 << level
	crop := func(size int) (int, int) {
		middle := size / 2
		radius := size / divisor / 2
		interpolate := func(distance int) int {
			return int(int64(distance) * int64(progress) / int64(half))
		}
		begin := interpolate(middle - radius)
		end := size + interpolate(middle+radius-size)
		return begin, maxInt(1, end-begin)
	}
	left, cw := crop(w.width)
	top, ch := crop(w.height)
	dx := cw * 65536 / w.width
	dy := ch * 65536 / w.height
	for y := 0; y < w.height; y++ {
		sy := top + ((y * dy) >> 16)
		for x := 0; x < w.width; x++ {
			w.pixel(w.before, left+((x*dx)>>16), sy, x, y)
		}
	}
}

func centerWipe(input wipe, reverse, transparent bool) {
	w := &input
	if reverse {
		w.reverse()
	}
	halfX := w.scale(w.width) / 2
	halfY := w.scale(w.height) / 2
	left := w.width/2 - halfX
	top := w.height/2 - halfY
	width := halfX * 2
	height := halfY * 2
	w.rectangle(w.before, 0, 0, w.width, w.height, 0, 0)
	if width == 0 || height == 0 {
		return
	}
	dx := w.width * 65536 / width
	dy := w.height * 65536 / height
	alpha := w.scale(100) * 256 / 100
	for y := 0; y < height; y++ {
		sy := (y * dy) >> 16
		for x := 0; x < width; x++ {
			sx := (x * dx) >> 16
			if !transparent {
				w.pixel(w.after, sx, sy, left+x, top+y)
			} else {
				if sx < 0 || sy < 0 || sx >= w.width || sy >= w.height {
					continue
				}
				pixelAt := w.offset(sx, sy)
				if w.after.RGB[pixelAt] == w.after.RGB[0] && w.after.RGB[pixelAt+1] == w.after.RGB[1] &&
					w.after.RGB[pixelAt+2] == w.after.RGB[2] {
					continue
				}
				dst := w.offset(left+x, top+y)
				for c := 0; c < 3; c++ {
					w.output.RGB[dst+c] = byte(((int(w.after.RGB[pixelAt+c]) * alpha) >> 8) +
						((int(w.output.RGB[dst+c]) * (255 - alpha)) >> 8))
				}
			}
		}
	}
}

func pointedEdgeWipe(input wipe, reverse bool, gradient int) {
	w := &input
	if reverse {
		w.reverse()
	}
	slope := (w.height / 2) * 2
	position := w.scale(w.width+slope+gradient) - gradient
	for y := 0; y < w.height; y++ {
		distance := 2 * y
		if y >= w.height/2 {
			distance = 2 * (w.height - y)
		}
		shift := slope - distance
		if reverse {
			shift = distance
		}
		w.edge(y, position-shift, gradient)
	}
}

func doublePointedEdgeWipe(input wipe, reverse bool) {
	w := &input
	if reverse {
		w.reverse()
	}
	slope := w.height / 2
	position := w.scale(w.width/2 + slope)
	for y := 0; y < w.height; y++ {
		distance := y
		if y >= w.height/2 {
			distance = w.height - y
		}
		left := clampIntRange(position-slope+distance, 0, w.width/2)
		right := w.width - left
		w.span(w.after, y, 0, left)
		w.span(w.before, y, left, right)
		w.span(w.after, y, right, w.width)
	}
}

// DrawWipe renders one transition frame from before to after into output.
// Frame 0 is the before image and frame >= frames is the after image, which
// keeps the endpoint frames exact. Unknown types cross-fade.
func DrawWipe(output, before, after *Surface, wipeType int, frame, frames uint32) error {
	if output == nil || before == nil || after == nil {
		return ErrWipeDimensions
	}
	width, height := output.Width, output.Height
	pixels := int64(width) * int64(height)
	if pixels <= 0 || width > MaxDimension || height > MaxDimension || pixels > MaxPixels ||
		before.Width != width || before.Height != height || after.Width != width || after.Height != height {
		return ErrWipeDimensions
	}
	bytes := int(pixels) * 3
	if len(output.RGB) != bytes || len(before.RGB) != bytes || len(after.RGB) != bytes {
		return ErrWipeBuffers
	}
	w := wipe{output: output, before: before, after: after, frame: frame, frames: frames,
		width: width, height: height}
	if frame == 0 || frame >= frames {
		image := before
		if frame >= frames {
			image = after
		}
		copy(output.RGB, image.RGB)
		return nil
	}
	switch {
	case wipeType == 1 || wipeType == 2:
		curtainWipe(&w, wipeType == 2)
	case wipeType == 3:
		zebraWipe(&w)
	case wipeType == 4 || wipeType == 5:
		slideWipe(&w, wipeType == 5)
	case wipeType >= 6 && wipeType <= 8:
		circleWipe(w, wipeType == 7, wipeType == 8)
	case wipeType == 9:
		clockWipe(&w)
	case wipeType >= 10 && wipeType <= 17:
		moveWipe(w, wipeType)
	case wipeType >= 18 && wipeType <= 21:
		doorWipe(w, wipeType)
	case wipeType == 22:
		paintOverWipe(&w)
	case wipeType == 23 || wipeType == 73:
		gravityWipe(&w, wipeType == 73)
	case wipeType == 24 || wipeType == 25:
		gazaWipe(w, wipeType == 25, 0)
	case wipeType == 26 || wipeType == 27:
		rasterWipe(&w, wipeType == 27)
	case wipeType == 28 || wipeType == 29:
		starWipe(w, wipeType == 29)
	case wipeType == 30 || wipeType == 31:
		heartWipe(w, wipeType == 31)
	case wipeType == 32 || wipeType == 33 || wipeType == 78 || wipeType == 79:
		turningStar(w, wipeType%2 != 0, wipeType >= 78)
	case wipeType == 34 || wipeType == 35:
		shatterWipe(w, wipeType == 35)
	case wipeType == 36 || wipeType == 37:
		beachWipe(w, wipeType == 37, 0)
	case wipeType == 38:
		mosaicWipe(w)
	case wipeType == 39:
		randomStripWipe(&w)
	case wipeType == 40:
		addWipe(w)
	case wipeType == 41:
		turnPageWipe(&w)
	case wipeType >= 42 && wipeType <= 47:
		blindsWipe(w, wipeType-42)
	case wipeType >= 48 && wipeType <= 53:
		gazaWipe(w, wipeType >= 51, 64<<((wipeType-48)%3))
	case wipeType >= 54 && wipeType <= 59:
		beachWipe(w, wipeType >= 57, 64<<((wipeType-54)%3))
	case wipeType == 60:
		multiplyWipe(w)
	case wipeType >= 61 && wipeType <= 64:
		pushWipe(&w, wipeType-61)
	case wipeType >= 65 && wipeType <= 68:
		diagonalWipe(w, wipeType-65)
	case wipeType >= 69 && wipeType <= 72:
		slotsWipe(&w, wipeType-67, false)
	case wipeType >= 74 && wipeType <= 77:
		slotsWipe(&w, wipeType-72, true)
	case wipeType >= 80 && wipeType <= 83:
		zoomWipe(w, wipeType-80)
	case wipeType >= 84 && wipeType <= 87:
		centerWipe(w, wipeType%2 != 0, wipeType >= 86)
	case wipeType >= 88 && wipeType <= 93:
		gradient := 64
		if wipeType >= 90 {
			if wipeType%2 != 0 {
				gradient = 256
			}
		}
		pointedEdgeWipe(w, wipeType == 89 || wipeType >= 92, gradient)
	case wipeType == 94 || wipeType == 95:
		doublePointedEdgeWipe(w, wipeType == 95)
	default:
		alpha := uint32(uint64(frame) * 256 / uint64(frames))
		for i := range output.RGB {
			output.RGB[i] = byte((uint32(before.RGB[i])*(256-alpha) + uint32(after.RGB[i])*alpha + 128) >> 8)
		}
	}
	return nil
}
