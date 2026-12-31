package render

import "math"

// shardsInit builds effect 81's fragment mesh. p13 selects the mesh source:
// 2 = script mesh, 1 = procedural grid (shape p14), anything else = the
// default shatter star.
func shardsInit(l *Layer, width, height int, mesh *FragmentMesh) {
	p := func(i int) int { return param(l, i) }
	var vertices []Point
	var faces [][]int
	shape, level := p(14), clampIntRange(p(15), 0, 32)
	switch {
	case p(13) == 2 && mesh != nil:
		vertices = append(vertices, mesh.Vertices...)
		for _, face := range mesh.Faces {
			faces = append(faces, append([]int(nil), face...))
		}
	case p(13) == 1 && shape >= 0 && shape <= 2:
		rows := (level + 1) * 2
		cols := rows * 4 / 3
		noise := clampIntRange(p(16), 0, 4)
		blockX, blockY := width/cols, height/rows
		rx := blockX * noise / 10
		if shape == 2 {
			rx /= 2
		}
		ry := blockY * noise / 10
		rnd := func(n int) int {
			return int(randomNext(&l.EffectState.Seed) % uint32(maxInt(1, n)))
		}
		if shape < 2 {
			stride := cols + 1
			if shape == 0 {
				stride = cols + 2
			}
			for j := 0; j <= rows; j++ {
				for i := 0; i < stride; i++ {
					x, y := width*i/cols, height*j/rows
					if shape == 0 && j&1 != 0 {
						x -= blockX / 2
					}
					if noise > 0 {
						x += rnd(rx*2+1) - rx
						y += rnd(ry*2+1) - ry
					}
					if j == 0 {
						y = 0
					}
					if j == rows {
						y = height - 1
					}
					if i == 0 {
						x = 0
					}
					if shape == 1 && i == cols {
						x = width - 1
					}
					if shape == 0 && ((j&1 != 0 && i == cols+1) || (j&1 == 0 && i >= cols)) {
						x = width - 1
					}
					vertices = append(vertices, Point{x, y})
				}
			}
			if shape == 0 {
				for j := 0; j < rows; j += 2 {
					up := stride * j
					center := stride * (j + 1)
					down := stride * (j + 2)
					for i := 0; i < cols; i++ {
						if vertices[up+i].Y < vertices[up+i+1].Y {
							faces = append(faces, []int{up + i, center + i + 1, up + i + 1})
						} else {
							faces = append(faces, []int{up + i + 1, up + i, center + i + 1})
						}
						faces = append(faces, []int{up + i, center + i, center + i + 1})
					}
					faces = append(faces, []int{up + cols, center + cols, center + cols + 1})
					for i := 0; i < cols; i++ {
						if vertices[center+i].Y < vertices[center+i+1].Y {
							faces = append(faces, []int{center + i, down + i, center + i + 1})
						} else {
							faces = append(faces, []int{center + i + 1, center + i, down + i})
						}
						faces = append(faces, []int{center + i + 1, down + i, down + i + 1})
					}
					if vertices[center+cols].Y < vertices[center+cols+1].Y {
						faces = append(faces, []int{center + cols, down + cols, center + cols + 1})
					} else {
						faces = append(faces, []int{center + cols + 1, center + cols, down + cols})
					}
				}
			} else {
				for j := 0; j < rows; j++ {
					up := stride * j
					down := stride * (j + 1)
					for i := 0; i < cols; i++ {
						if vertices[up+i].Y < vertices[up+i+1].Y {
							faces = append(faces, []int{up + i, down + i, down + i + 1, up + i + 1})
						} else {
							faces = append(faces, []int{up + i + 1, up + i, down + i, down + i + 1})
						}
					}
				}
			}
		} else {
			yDown := 0
			for j := 0; j < rows; j++ {
				yUp := yDown
				yDown = (j + 1) * blockY
				if noise > 0 {
					yDown += rnd(ry*2+1) - ry
				}
				if j == rows-1 {
					yDown = height - 1
				}
				for i := 0; i <= cols+1; i++ {
					x := i * blockX
					if j&1 != 0 {
						x -= blockX / 2
					}
					if noise > 0 {
						x += rnd(rx*2+1) - rx
					}
					if i == 0 {
						x = 0
					}
					if (j&1 != 0 && i == cols+1) || (j&1 == 0 && i >= cols) {
						x = width - 1
					}
					vertices = append(vertices, Point{x, yUp}, Point{x, yDown})
				}
			}
			for j := 0; j < rows; j++ {
				for i := 0; i < cols+(j&1); i++ {
					left := (j*(cols+2) + i) * 2
					right := left + 2
					faces = append(faces, []int{left, left + 1, right + 1, right})
				}
			}
		}
	default:
		for _, point := range defaultShardMesh.vertices {
			vertices = append(vertices, ScaleShardVertex(point, width, height))
		}
		for _, face := range defaultShardMesh.faces {
			faces = append(faces, append([]int(nil), face[1:1+face[0]]...))
		}
	}
	state := l.EffectState
	state.Shards = state.Shards[:0]
	for _, face := range faces {
		if len(face) == 0 {
			continue
		}
		valid := true
		for _, index := range face {
			if index < 0 || index >= len(vertices) {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		first := len(face)
		if first >= len(vertices) {
			first = face[len(face)-1]
		}
		x, y := int64(vertices[first].X), int64(vertices[first].Y)
		for i := 0; i+1 < len(face); i++ {
			x += int64(vertices[face[i]].X)
			y += int64(vertices[face[i]].Y)
		}
		x /= int64(len(face))
		y /= int64(len(face))
		dx, dy := float64(x)-float64(p(3)), float64(y)-float64(p(4))
		radius := math.Max(1.0, math.Hypot(dx, dy))
		speed := float64(p(1)) * 0.01 * 30.0 * (1.0 + radius/200.0)
		angle := math.Atan2(dy, dx)
		shard := Shard{
			SpeedX:  float32(math.Cos(angle) * speed),
			SpeedY:  float32(math.Sin(angle) * speed),
			Gravity: float32(p(2)) * 0.01,
		}
		for _, i := range face {
			shard.Points = append(shard.Points, [2]int{vertices[i].X, vertices[i].Y})
		}
		state.Shards = append(state.Shards, shard)
	}
}

// shards is effect 81's scanline polygon draw.
func shards(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	texture := l.Texture
	width, height := out.Width, out.Height
	time := interpolate(l, 0, int(duration(l)), param(l, 7), param(l, 8))
	alpha := clampIntRange(interpolate(l, clampInt(int64(param(l, 10))*256),
		clampInt(int64(param(l, 9))*256), param(l, 11), param(l, 12))/100, 0, 256)
	for _, shard := range l.EffectState.Shards {
		early := minInt(time, param(l, 5))
		earlyTime := float64(int64(early)*int64(param(l, 6))) * 0.001
		dx := earlyTime * float64(shard.SpeedX)
		dy := earlyTime * float64(shard.SpeedY)
		late := int64(time) - int64(param(l, 5))
		if late > 0 {
			t := float64(late)
			dx += float64(shard.SpeedX) * t
			dy += float64(shard.SpeedY)*t + 0.5*float64(shard.Gravity)*t*t
		}
		if dx < float64(-width) || dx > float64(width)*2 || dy < float64(-height) || dy > float64(height)*2 {
			continue
		}
		ox, oy := int(dx+0.5), int(dy+0.5)
		if len(shard.Points) < 3 {
			continue
		}
		points := make([][2]int, len(shard.Points)+1)
		copy(points, shard.Points)
		points[len(shard.Points)] = shard.Points[0]
		n := len(points) - 1
		at := func(index int) [2]int { return points[clampIntRange(index, 0, n)] }
		minY, maxY := points[0][1], points[0][1]
		for _, point := range points {
			minY = minInt(minY, point[1])
			maxY = maxInt(maxY, point[1])
		}
		sizeY := maxY - minY + 1
		left, right := 0, n
		if at(right)[1] == at(right - 1)[1] {
			right--
		}
		leftCount, rightCount := 0, 0
		leftSpan := at(left + 1)[1] - at(left)[1]
		rightSpan := at(right - 1)[1] - at(right)[1]
		for row := 0; row < sizeY; row++ {
			y := int64(points[0][1]) + int64(oy) + int64(row)
			sy := int64(points[0][1]) + int64(row)
			if y >= int64(height) {
				break
			}
			lf := float32(at(left)[0]) + float32(at(left + 1)[0]-at(left)[0])*float32(leftCount)*
				(1.0/float32(maxInt(1, leftSpan))) + 0.5
			rf := float32(at(right)[0]) + float32(at(right - 1)[0]-at(right)[0])*float32(rightCount)*
				(1.0/float32(maxInt(1, rightSpan))) + 0.5
			start, end := int(lf), int(rf)
			if y >= 0 && sy >= 0 && sy < int64(texture.CanvasHeight) && end > start {
				from := max64(0, int64(start)+int64(ox))
				to := min64(int64(width-1), int64(end)+int64(ox))
				for x := from; x <= to; x++ {
					sx := x - int64(ox)
					if sx < 0 || sx >= int64(texture.CanvasWidth) {
						continue
					}
					src := texel(texture, clampInt(sx), clampInt(sy))
					index := (int(y)*out.Width + int(x)) * 3
					for c := 0; c < 3; c++ {
						if alpha == 256 {
							out.RGB[index+c] = byte(src[c])
						} else {
							out.RGB[index+c] = byte((src[c]*alpha + int(out.RGB[index+c])*(256-alpha)) >> 8)
						}
					}
				}
			}
			leftCount++
			if leftCount >= leftSpan {
				left++
				leftCount = 0
				leftSpan = at(left + 1)[1] - at(left)[1]
			}
			rightCount++
			if rightCount >= rightSpan {
				right--
				rightCount = 0
				rightSpan = at(right - 1)[1] - at(right)[1]
			}
			if row == sizeY-2 && (leftSpan == 0 || rightSpan == 0) {
				left--
				right++
				leftSpan = at(left + 1)[1] - at(left)[1]
				rightSpan = at(right - 1)[1] - at(right)[1]
				leftCount = leftSpan
				rightCount = rightSpan
			}
		}
	}
}

// perspective is effect 67: a vanishing-point perspective stretch.
func perspective(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	t := l.Texture
	w, h := out.Width, out.Height
	if t.CanvasWidth < 1 || t.CanvasHeight < 1 {
		return
	}
	dv := uint32(maxInt(1, int(duration(l))))
	lerp := func(first, last int) int {
		return clampInt(int64(param(l, first)) +
			(int64(param(l, last))-int64(param(l, first)))*int64(minU32(l.Count, dv))/int64(dv))
	}
	dist1 := lerp(6, 1)
	dist2 := lerp(7, 2)
	height := lerp(8, 3)
	percent := lerp(9, 4)
	top := maxInt(0, lerp(12, 10))
	bottom := minInt(h-1, lerp(13, 11))
	if top > bottom {
		return
	}
	if height == 0 {
		height = 1
	}
	percent = maxInt(1, percent)
	th1 := math.Atan2(float64(dist1), float64(height))
	th2 := math.Atan2(float64(dist2), float64(height))
	radius := math.Hypot(float64(dist1), float64(height))
	scale := 100.0 / (radius * float64(percent))
	rows := bottom - top + 1
	dst := destination(l)
	addX := -int64(dst.X) + int64(t.CanvasWidth/2)
	addY := -int64(dst.Y)
	yy := 0.0
	masked := param(l, 5) == 2 && t.HasMask
	for i := 0; i < rows; i++ {
		angle := th1 + (th2-th1)*float64(i)/float64(rows)
		dot := float64(height) / math.Cos(angle) * scale
		if !finite(dot) || dot < 0 || !finite(yy) || yy > 1.0e10 {
			return
		}
		sy := int64(yy+0.5) + addY
		step := int64(clampF(dot*65536.0, 0, 1.0e12))
		xfixed := addX*65536 - step*int64(w/2)
		if sy >= 0 && sy < int64(t.CanvasHeight) {
			for x := 0; x < w; x++ {
				sx := xfixed >> 16
				xfixed += step
				if sx < 0 || sx >= int64(t.CanvasWidth) {
					continue
				}
				src := texel(t, clampInt(sx), clampInt(sy))
				at := ((top+i)*out.Width + x) * 3
				for c := 0; c < 3; c++ {
					if masked {
						out.RGB[at+c] = byte((src[c]*src[3] + int(out.RGB[at+c])*(255-src[3])) >> 8)
					} else {
						out.RGB[at+c] = byte(src[c])
					}
				}
			}
		}
		yy += dot
	}
}

// maskWipe is effect 60: cross-fade two pictures through a mask texture.
func maskWipe(out *Surface, layers *[32]Layer, slot uint, saved *Surface) {
	l := &layers[slot]
	endSlot, maskSlot := param(l, 1), param(l, 2)
	w, h := out.Width, out.Height
	if maskSlot < 0 || maskSlot >= len(layers) {
		return
	}
	maskLayer := &layers[maskSlot]
	if maskLayer.Texture == nil {
		return
	}
	mask := maskLayer.Texture
	if mask.CanvasWidth < w || mask.CanvasHeight < h {
		return
	}
	var start *Texture
	if param(l, 6) == 0 {
		start = l.Texture
	}
	var end *Texture
	if param(l, 7) == 0 {
		if endSlot < 0 || endSlot >= len(layers) {
			return
		}
		end = layers[endSlot].Texture
	}
	if (start != nil && (start.CanvasWidth < w || start.CanvasHeight < h)) ||
		(end != nil && (end.CanvasWidth < w || end.CanvasHeight < h)) {
		return
	}
	if (param(l, 6) == 0 && start == nil) || (param(l, 7) == 0 && end == nil) {
		return
	}
	if (param(l, 6) != 0 || param(l, 7) != 0) &&
		(saved.Width != out.Width || saved.Height != out.Height || len(saved.RGB) != len(out.RGB)) {
		return
	}
	maskOrigin := windowOrigin(out, maskLayer, mask)
	startOrigin := Point{}
	if start != nil {
		startOrigin = windowOrigin(out, l, start)
	}
	endOrigin := Point{}
	if end != nil {
		endOrigin = windowOrigin(out, &layers[endSlot], end)
	}
	progress := interpolate(l, param(l, 9), param(l, 8), param(l, 4), param(l, 5))
	multi := int64(clampIntRange(param(l, 3), 0, 127))
	minus := 256 * multi
	wide := 256 + minus
	position := clampInt64(int64(progress)*wide/100, 0, wide) - minus
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			m := texel(mask, maskOrigin.X+x, maskOrigin.Y+y)
			a := [4]int{}
			if start != nil {
				a = texel(start, startOrigin.X+x, startOrigin.Y+y)
			}
			b := [4]int{}
			if end != nil {
				b = texel(end, endOrigin.X+x, endOrigin.Y+y)
			}
			at := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				weight := clampInt64(int64(m[c])*multi+position, 0, 255)
				first, last := int(saved.RGB[at+c]), int(saved.RGB[at+c])
				if start != nil {
					first = a[c]
				}
				if end != nil {
					last = b[c]
				}
				out.RGB[at+c] = byte((int64(first)*(256-weight) + int64(last)*weight) >> 8)
			}
		}
	}
}

// movingMaskWipe is effect 101: a mask that both displaces and blends two
// pictures over time.
func movingMaskWipe(out *Surface, layers *[32]Layer, slot uint, saved *Surface) {
	layer := &layers[slot]
	p := func(i int) int { return param(layer, i) }
	scale := func(v int) int { return clampInt(int64(v) * 512 / 100) }
	phase := interpolate(layer, scale(p(9)), scale(p(8)), p(3), p(4))
	w, h := out.Width, out.Height
	canvas := Rect{0, 0, w, h}
	hasSaved := saved.Width == out.Width && saved.Height == out.Height && len(saved.RGB) == len(out.RGB)
	fromIndex := func(index int) *Layer {
		if index >= 0 && index < len(layers) {
			return &layers[index]
		}
		return nil
	}
	picture := func(item *Layer) *Texture {
		if item != nil && item.Texture != nil && item.Texture.CanvasWidth >= w && item.Texture.CanvasHeight >= h {
			return item.Texture
		}
		return nil
	}
	getFirst, getLast := p(5) != 0, p(6) != 0
	lastLayer := fromIndex(p(1))
	var first *Texture
	if !getFirst {
		first = picture(layer)
	}
	if (getFirst && !hasSaved) || (!getFirst && first == nil) {
		return
	}
	if phase == 0 {
		if first != nil {
			paint(out, first, canvas, canvas, 100, [3]int{}, false)
		} else {
			copySurface(out, saved)
		}
		return
	}
	var last *Texture
	if !getLast {
		last = picture(lastLayer)
	}
	if (getLast && !hasSaved) || (!getLast && last == nil) {
		return
	}
	if phase >= 512 {
		if last != nil {
			paint(out, last, canvas, canvas, 100, [3]int{}, false)
		} else {
			copySurface(out, saved)
		}
		return
	}
	maskLayer := fromIndex(p(2))
	mask := picture(maskLayer)
	if mask == nil {
		return
	}
	maskAt := windowOrigin(out, maskLayer, mask)
	firstAt := Point{}
	if first != nil {
		firstAt = windowOrigin(out, layer, first)
	}
	lastAt := Point{}
	if last != nil {
		lastAt = windowOrigin(out, lastLayer, last)
	}
	intensity := clampIntRange(phase, 0, 256)
	if phase > 256 {
		intensity = clampIntRange(512-phase, 0, 256)
	}
	weight := clampIntRange(phase/4, 0, 128)
	if p(7) != 0 {
		if phase < 256 {
			weight = 0
		} else {
			weight = 128
		}
	}
	offset := func(channel int) int {
		product := (channel - 128) * intensity
		if product < 0 {
			return (product - 255) / 256
		}
		return product / 256
	}
	sample := func(texture *Texture, origin Point, x, y int) [4]int {
		if texture != nil {
			return texel(texture, x+origin.X, y+origin.Y)
		}
		at := (y*out.Width + x) * 3
		return [4]int{int(saved.RGB[at]), int(saved.RGB[at+1]), int(saved.RGB[at+2]), 0}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			vector := texel(mask, x+maskAt.X, y+maskAt.Y)
			sx := clampIntRange(x+offset(vector[2]), 0, w-1)
			sy := clampIntRange(y+offset(vector[1]), 0, h-1)
			a := sample(first, firstAt, sx, sy)
			b := sample(last, lastAt, sx, sy)
			at := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				out.RGB[at+c] = byte(((a[c] * (128 - weight)) >> 7) + ((b[c] * weight) >> 7))
			}
		}
	}
}

// dualMask is effects 78/121: a picture combined with another layer's mask.
func dualMask(out *Surface, layers *[32]Layer, slot uint) {
	layer := &layers[slot]
	p := func(i int) int { return param(layer, i) }
	dappled := layer.Effect == 78
	maskSlot := p(1)
	if layer.Texture == nil || !layer.Texture.HasMask || maskSlot < 0 || maskSlot >= len(layers) {
		return
	}
	mask := &layers[maskSlot]
	if mask.Texture == nil || !mask.Texture.HasMask {
		return
	}
	origin := p(8)
	first := destination(layer)
	if dappled && origin >= 0 && origin < len(layers) {
		first = destination(&layers[origin])
	}
	second := destination(mask)
	left := maxInt(0, maxInt(first.X, second.X))
	top := maxInt(0, maxInt(first.Y, second.Y))
	right := int(min64(int64(out.Width), min64(int64(first.X)+int64(layer.Texture.CanvasWidth),
		int64(second.X)+int64(mask.Texture.CanvasWidth))))
	bottom := int(min64(int64(out.Height), min64(int64(first.Y)+int64(layer.Texture.CanvasHeight),
		int64(second.Y)+int64(mask.Texture.CanvasHeight))))
	scale := func(v int) int { return clampInt(int64(v) * 100) }
	opacity := int(clampInt64(int64(interpolate(layer, scale(p(3)), scale(p(2)), p(4), p(5)))*256/10000, 0, 256))
	fade := p(6) != 0
	strength := 256
	if fade {
		strength = clampIntRange(interpolate(layer, 0, 255, p(7), p(8)), 0, 255)
	}
	var tint [3]int
	if dappled {
		for c := 0; c < 3; c++ {
			tint[c] = clampIntRange(interpolate(layer, p(5+c), p(2+c), p(9), p(10)), -255, 255)
		}
	} else if fade {
		for c := 0; c < 3; c++ {
			tint[c] = (255 - strength) * clampIntRange(p(9+c), 0, 255) / 255
		}
	}
	for y := top; y < bottom; y++ {
		for x := left; x < right; x++ {
			source := texel(layer.Texture, x-first.X, y-first.Y)
			matte := texel(mask.Texture, x-second.X, y-second.Y)
			if source[3] == 0 || matte[3] == 0 {
				continue
			}
			at := (y*out.Width + x) * 3
			if dappled {
				a, b := source[3], matte[3]
				if a == 255 {
					a = 256
				}
				if b == 255 {
					b = 256
				}
				alpha := a * b >> 8
				for c := 0; c < 3; c++ {
					out.RGB[at+c] = byte(clampIntRange(int(out.RGB[at+c])+tint[c]*alpha/256, 0, 255))
				}
				continue
			}
			alpha := (((matte[3] + 1) * source[3]) >> 8) * opacity >> 8
			for c := 0; c < 3; c++ {
				pixel := ((source[c] * strength) >> 8) + tint[c]
				out.RGB[at+c] = byte((pixel*alpha + int(out.RGB[at+c])*(256-alpha)) >> 8)
			}
		}
	}
}

// ripple is effect 69: a wave-driven displacement blending two pictures.
func ripple(out *Surface, layers *[32]Layer, slot uint, saved *Surface) {
	w, h := out.Width, out.Height
	if w < 32 || h < 32 {
		return
	}
	layer := &layers[slot]
	p := func(i int) int { return param(layer, i) }
	next := p(1)
	after := &layers[clampIntRange(next, 0, len(layers)-1)]
	var first *Texture
	if p(15) == 0 {
		first = layer.Texture
	}
	var last *Texture
	if next == -1 {
		last = first
	} else if p(16) == 0 {
		last = after.Texture
	}
	firstSaved := p(15) != 0
	lastSaved := p(16) != 0
	if next == -1 {
		lastSaved = firstSaved
	}
	validSaved := saved.Width == out.Width && saved.Height == out.Height && len(saved.RGB) == len(out.RGB)
	if (firstSaved && !validSaved) || (!firstSaved && first == nil) ||
		(lastSaved && !validSaved) || (!lastSaved && last == nil) {
		return
	}
	start := destination(layer)
	end := start
	if next != -1 {
		end = destination(after)
	}
	length := maxInt(1, int(duration(layer)))
	tick := interpolate(layer, 0, p(0), p(13), p(14))
	hold := int64(p(11))
	time := max64(1, int64(length)-hold)
	elapsed := clampInt64(int64(tick)-hold, 0, time)
	lastWeight := int((elapsed * 100 / time) * 256 / 100)
	firstWeight := int(((time - elapsed) * 100 / time) * 256 / 100)
	strength := math.Max(0, float64(p(4))-float64(tick)*float64(clampIntRange(p(8), 0, 100))*0.01)
	span := int64(p(12)) + 10
	wavelength := maxInt(1, p(5))
	front := int64(tick) * int64(maxInt(1, p(6)))
	rotation := -int64(tick) * int64(p(7)) % int64(wavelength)
	maxDistance := int(math.Hypot(float64(w), float64(h)))
	amplitudes := make([]int, maxDistance+1)
	for i := 1; i <= maxDistance; i++ {
		depth := front - int64(i)
		if depth < 0 || depth >= span {
			continue
		}
		envelope := float64(depth) / 10
		if depth >= 10 {
			envelope = float64(span-depth) / float64(span-10)
		}
		angle := float64((rotation+int64(i))%int64(wavelength)) * 6.28318 / float64(wavelength)
		sample := int64(math.Cos(angle)*envelope*strength + 0.5)
		wrapped := int((sample * 256) & 65535)
		if wrapped >= 32768 {
			wrapped -= 65536
		}
		amplitudes[i] = wrapped
	}
	sample := func(texture *Texture, x, y int64) [4]int {
		if texture != nil {
			if x < 0 || y < 0 || x >= int64(texture.CanvasWidth) || y >= int64(texture.CanvasHeight) {
				return [4]int{}
			}
			return texel(texture, int(x), int(y))
		}
		if x < 0 || y < 0 || x >= int64(w) || y >= int64(h) {
			return [4]int{}
		}
		at := (int(y)*out.Width + int(x)) * 3
		return [4]int{int(saved.RGB[at]), int(saved.RGB[at+1]), int(saved.RGB[at+2]), 0}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx := float64(x - p(2))
			dy := float64(y - p(3))
			distance := math.Max(1.0, math.Sqrt(dx*dx+dy*dy))
			bucket := int(math.Min(distance+0.5, float64(maxDistance)))
			strengthAt := amplitudes[bucket]
			tx, ty := x, y
			if strengthAt != 0 {
				lane := x % 4
				normalX := dx
				if lane > 1 {
					normalX -= float64(lane - 1)
				}
				nx := int(normalX*256/distance + 0.5)
				ny := int(dy*256/distance + 0.5)
				tx += int(math.Floor(float64(nx) * float64(strengthAt) / 65536.0))
				ty += int(math.Floor(float64(ny) * float64(strengthAt) / 65536.0))
			}
			a := sample(first, int64(tx)-int64(start.X), int64(ty)-int64(start.Y))
			b := sample(last, int64(tx)-int64(end.X), int64(ty)-int64(end.Y))
			at := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				out.RGB[at+c] = byte((a[c]*firstWeight + b[c]*lastWeight) >> 8)
			}
		}
	}
}
