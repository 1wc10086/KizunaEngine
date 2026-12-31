package render

import "math"

// shake is effect 18: shifts the composed canvas by a repeating step.
func shake(out *Surface, l *Layer) {
	if l.Count >= duration(l) {
		return
	}
	steps := [4]int{-16, -12, 16, 12}
	shift := steps[(duration(l)-l.Count)%4]
	vertical := param(l, 1) != 0
	span := out.Width
	if vertical {
		span = out.Height
	}
	span -= absInt(shift)
	if span <= 0 {
		return
	}
	stride := out.Width * 3
	unit := 3
	if vertical {
		unit = stride
	}
	from := maxInt(0, shift) * unit
	to := maxInt(0, -shift) * unit
	size := span * unit
	if vertical {
		copy(out.RGB[to:to+size], out.RGB[from:from+size])
	} else {
		for row := 0; row < len(out.RGB); row += stride {
			copy(out.RGB[row+to:row+to+size], out.RGB[row+from:row+from+size])
		}
	}
}

// relief is effect 33: a cheap emboss comparing each pixel with its right
// neighbour, then repeating each row's penultimate pixel at the edge.
func relief(out *Surface, l *Layer) {
	amount := clampIntRange(fixedPercent(l, param(l, 3), param(l, 2), param(l, 1), param(l, 4)), 0, 256)
	pairs := len(out.RGB) / 6
	end := 0
	if pairs > 0 {
		end = (pairs - 1) * 6
	}
	for i := 0; i < end; i++ {
		current := int(out.RGB[i])
		difference := current - int(out.RGB[i+3])
		bias := 0
		if difference < 0 {
			bias = 1
		}
		raised := 128 + (difference-bias)/2
		out.RGB[i] = byte((raised*amount)>>8 + (current*(256-amount))>>8)
	}
	stride := out.Width * 3
	if stride >= 6 {
		for endRow := stride; endRow <= len(out.RGB); endRow += stride {
			copy(out.RGB[endRow-3:endRow], out.RGB[endRow-6:endRow-3])
		}
	}
}

// stretch is effect 36: a texture-canvas-sized zoom sampled with block
// averaging for the common 2x..5x reductions.
func stretch(out *Surface, l *Layer) {
	w, h := out.Width, out.Height
	if l.Texture == nil || l.Texture.CanvasWidth != w || l.Texture.CanvasHeight != h {
		return
	}
	texture := l.Texture
	factor := clampIntRange(interpolate(l, 0, 256, param(l, 5), param(l, 6)), 0, 256)
	x := clampIntRange(param(l, 1), 0, w-1)
	y := clampIntRange(param(l, 2), 0, h-1)
	right := x + clampIntRange(param(l, 3), 1, w-x)
	bottom := y + clampIntRange(param(l, 4), 1, h-y)
	left := x - x*factor/256
	top := y - y*factor/256
	destW := right + (w-right)*factor/256 - left
	destH := bottom + (h-bottom)*factor/256 - top
	if destW <= 0 || destH <= 0 {
		return
	}
	block := 0
	for divisor := 2; divisor <= 5; divisor++ {
		if w/divisor == destW && h/divisor == destH {
			block = divisor
			break
		}
	}
	stepY := h * 256 / destH
	for dy := 0; dy < destH; dy++ {
		for dx := 0; dx < destW; dx++ {
			var pixel [4]int
			if block == 2 {
				a := texel(texture, dx*2, dy*2)
				b := texel(texture, dx*2+1, dy*2)
				c := texel(texture, dx*2, dy*2+1)
				// The original two-pixel MMX filter doubles the lower-left sample.
				for k := 0; k < 3; k++ {
					pixel[k] = (a[k] + b[k] + c[k]*2) / 4
				}
			} else if block > 2 {
				for by := 0; by < block; by++ {
					for bx := 0; bx < block; bx++ {
						color := texel(texture, dx*block+bx, dy*block+by)
						for k := 0; k < 3; k++ {
							pixel[k] += color[k]
						}
					}
				}
				for k := 0; k < 3; k++ {
					pixel[k] /= block * block
				}
			} else {
				pixel = texel(texture, dx*w/destW, dy*stepY/256)
			}
			index := ((top+dy)*out.Width + left + dx) * 3
			if index < 0 || index+3 > len(out.RGB) {
				continue
			}
			out.RGB[index] = byte(pixel[0])
			out.RGB[index+1] = byte(pixel[1])
			out.RGB[index+2] = byte(pixel[2])
		}
	}
}

// meltDown is effect 32: smears one row downward.
func meltDown(out *Surface, l *Layer) {
	rows := out.Height - 1
	top := rows - clampIntRange(interpolate(l, 0, rows, param(l, 1), param(l, 2)), 0, rows)
	stride := out.Width * 3
	if top < 0 || top >= out.Height {
		return
	}
	src := out.RGB[top*stride : top*stride+stride]
	for y := top + 1; y <= rows; y++ {
		copy(out.RGB[y*stride:(y+1)*stride], src)
	}
}

// scrollingPicture is effect 39: tiles the picture at the wrapping offset.
func scrollingPicture(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	w, h := out.Width, out.Height
	tick := uint32(1)
	if duration(l) != 0 {
		tick = l.Count
	}
	wrap := func(speed, length int) int {
		phase := int64(speed) * int64(tick) % int64(length)
		if phase < 0 {
			phase += int64(length)
		}
		return int(phase)
	}
	dx := wrap(param(l, 1), w)
	dy := wrap(param(l, 2), h)
	for _, y := range [2]int{dy - h, dy} {
		for _, x := range [2]int{dx - w, dx} {
			paint(out, l.Texture, Rect{0, 0, w, h}, Rect{x, y, w, h}, 100, [3]int{}, false)
		}
	}
}

// curtain is effect 68: two coloured bands closing from top and bottom.
func curtain(out *Surface, l *Layer) {
	w, h := out.Width, out.Height
	effectType, delay := param(l, 6), param(l, 7)
	top := clampIntRange(interpolate(l, 0, param(l, 1), effectType, delay), 0, h)
	end := clampInt(int64(h) - int64(param(l, 1)) - int64(param(l, 2)))
	bottom := clampIntRange(interpolate(l, 0, end, effectType, delay), 0, h-top)
	var color [3]int
	for c := 0; c < 3; c++ {
		color[c] = interpolate(l, param(l, 8+c), param(l, 3+c), param(l, 11), param(l, 12)) & 255
	}
	box(out, 0, 0, w, top, color, 100)
	box(out, 0, h-bottom, w, bottom, color, 100)
}

// target is effect 103: four moving crosshair lines.
func target(out *Surface, l *Layer) {
	w, h := out.Width, out.Height
	line := clampIntRange(param(l, 5), 1, maxInt(w, h))
	percent := interpolate(l, clampInt(int64(param(l, 12))*100), 10000, param(l, 10), param(l, 11))
	move := func(start, end int) int {
		return clampInt(int64(start) + (int64(end)-int64(start))*int64(percent)/10000)
	}
	x1 := move(0, param(l, 1))
	x2 := move(w-line, clampInt(int64(param(l, 1))+int64(param(l, 3))-int64(line)))
	y1 := move(0, param(l, 2))
	y2 := move(h-line, clampInt(int64(param(l, 2))+int64(param(l, 4))-int64(line)))
	color := [3]int{param(l, 6), param(l, 7), param(l, 8)}
	effectType := param(l, 9)
	for _, rc := range [4]Rect{{x1, 0, line, h}, {x2, 0, line, h}, {0, y1, w, line}, {0, y2, w, line}} {
		if effectType == 0 || effectType == 1 {
			opacity := param(l, 13)
			if effectType == 0 {
				opacity = 100
			}
			box(out, rc.X, rc.Y, rc.Width, rc.Height, color, opacity)
			continue
		}
		right := int(min64(int64(w), int64(rc.X)+int64(rc.Width)))
		bottom := int(min64(int64(h), int64(rc.Y)+int64(rc.Height)))
		for y := maxInt(0, rc.Y); y < bottom; y++ {
			for x := maxInt(0, rc.X); x < right; x++ {
				at := (y*out.Width + x) * 3
				for c := 0; c < 3; c++ {
					out.RGB[at+c] = byte(clampIntRange(int(out.RGB[at+c])+
						clampIntRange(color[c], -255, 255), 0, 255))
				}
			}
		}
	}
}

// bossDeath is effect 48: the picture collapses row by row with jitter.
func bossDeath(out *Surface, l *Layer) {
	if l.Texture == nil || l.Count >= duration(l) {
		return
	}
	texture := l.Texture
	h := out.Height
	w := texture.CanvasWidth
	keep := int64(param(l, 1))
	length := max64(1, int64(duration(l))-keep)
	tick := clampInt64(int64(l.Count)-keep, 0, length)
	first := int(tick * int64(h) / length)
	jitter := maxInt(0, interpolate(l, param(l, 3), param(l, 2), param(l, 4), param(l, 5)))
	percent := interpolate(l, param(l, 8), param(l, 7), param(l, 9), param(l, 10))
	left := destination(l).X
	seed := l.EffectState.Seed ^ (l.Count * 0x9e3779b9)
	rows := minInt(h-first, texture.CanvasHeight)
	for y := 0; y < rows; y++ {
		shift := 0
		if jitter != 0 {
			shift = int((randomNext(&seed) & 0x7fff) % uint32(2*jitter))
			shift -= jitter
		}
		src := Rect{0, y, w, 1}
		dst := Rect{clampInt(int64(left) + int64(shift)), first + y, w, 1}
		if param(l, 6) != 0 {
			translucentPicture(out, texture, src, dst, percent)
		} else {
			normalPicture(out, texture, src, dst, true)
		}
	}
}

// camouflage is effect 72: copies the screen shifted by a growing amount
// through the texture's mask.
func camouflage(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	texture := l.Texture
	dst := destination(l)
	shift := maxInt(0, interpolate(l, param(l, 3), param(l, 1), param(l, 5), param(l, 6)))
	x0 := dst.X + texture.ContentX
	y0 := dst.Y + texture.ContentY
	right := int(min64(int64(out.Width), int64(x0)+int64(texture.Width))) - shift
	bottom := int(min64(int64(out.Height), int64(y0)+int64(texture.Height)))
	offset := shift * 3
	for y := maxInt(0, y0); y < bottom; y++ {
		for x := maxInt(0, x0); x < right; x++ {
			i := ((y-y0)*texture.PixelWidth() + (x - x0)) * 4
			if texture.RGBA[i+3] == 0 {
				continue
			}
			at := (y*out.Width + x) * 3
			if at+offset+3 > len(out.RGB) {
				continue
			}
			for c := 0; c < 3; c++ {
				out.RGB[at+c] = out.RGB[at+offset+c]
			}
		}
	}
}

// simpleLayerWipe is effect 59: runs the transition registry between two
// textures (or the saved screen).
func simpleLayerWipe(out *Surface, layers *[32]Layer, slot uint, saved *Surface) {
	l := &layers[slot]
	wipeType := param(l, 1)
	second := param(l, 2)
	if !SupportsWipe(wipeType) {
		return
	}
	w, h := out.Width, out.Height
	var firstBuffer, secondBuffer Surface
	firstBuffer.Width, firstBuffer.Height = out.Width, out.Height
	secondBuffer.Width, secondBuffer.Height = out.Width, out.Height
	firstBuffer.RGB = acquireRGB(len(out.RGB))
	secondBuffer.RGB = acquireRGB(len(out.RGB))
	defer releaseRGB(firstBuffer.RGB)
	defer releaseRGB(secondBuffer.RGB)
	source := func(item *Layer, useSaved bool, storage *Surface) *Surface {
		if useSaved {
			if len(saved.RGB) == 0 {
				return nil
			}
			return saved
		}
		if item.Texture == nil || item.Texture.CanvasWidth < w || item.Texture.CanvasHeight < h {
			return nil
		}
		origin := windowOrigin(out, item, item.Texture)
		clear(storage.RGB)
		paint(storage, item.Texture, Rect{origin.X, origin.Y, w, h}, Rect{0, 0, w, h}, 100, [3]int{}, false)
		return storage
	}
	if param(l, 7) == 0 && (second < 0 || second >= len(layers)) {
		return
	}
	first := source(l, param(l, 8) != 0, &firstBuffer)
	lastLayer := l
	if param(l, 7) == 0 {
		lastLayer = &layers[second]
	}
	last := source(lastLayer, param(l, 7) != 0, &secondBuffer)
	if first == nil || last == nil {
		return
	}
	scale := func(v int) int { return clampInt(int64(v) * 100) }
	progress := clampIntRange(interpolate(l, scale(param(l, 6)), scale(param(l, 5)), param(l, 3), param(l, 4)), 0, 10000)
	_ = DrawWipe(out, first, last, wipeType, uint32(progress), 10000)
}

// rememberedEdges is effect 26: vignette-like brightening driven by the
// layer's accumulated distance counter.
func rememberedEdges(out *Surface, l *Layer) {
	temporal := [4]float64{0.0345698, 0.002178934, 0.04425678, 0.001234786}
	phases := [4]float64{0, 4, 11, 15}
	spatial := [4]float64{0.05145735, 0.0362343, 0.053232, 0.03417}
	amplitude := [4]float64{15, 23, 17, 20}
	swing := [4]float64{0.3, 0.22, 0.27, 0.19}
	swingPhase := [4]float64{2, 3, 5, 7}
	w, h := out.Width, out.Height
	arc := minInt(100, (h-1)/2)
	count := float64(l.EffectState.Distance)
	var angle, scale [4]float64
	for i := range angle {
		angle[i] = count*temporal[i]*3.14159 + phases[i]
		scale[i] = amplitude[i] * (1.5 + math.Cos(count*swing[i]+swingPhase[i]))
	}
	bounds := func(row int) [2]int {
		var offset [4]float64
		for i := range offset {
			offset[i] = math.Cos(angle[i]+float64(row)*spatial[i]) * scale[i]
		}
		return [2]int{int(offset[0]+offset[1]+0.5) + 64, int(offset[2]+offset[3]+0.5) + w - 64}
	}
	upper := bounds(arc)
	lower := bounds(h - arc - 1)
	for y := 0; y < h; y++ {
		pair := bounds(y)
		left, right := pair[0], pair[1]
		if y < arc {
			delta := int(math.Sin(float64(arc-y)*3.14159/float64(2*arc)) * 0.4 * float64(upper[1]-upper[0]))
			left = minInt(w/2-1, left+delta)
			right = maxInt(w/2+1, right-delta)
		} else if y >= h-arc {
			span := lower[1] - lower[0]
			delta := int(math.Sin(float64(y-(h-arc))*3.14159/float64(2*arc)) * 0.4 * float64(span))
			left = minInt(span/2-1, left+delta)
			right = maxInt(span/2+1, right-delta)
		}
		startLeft := left + 64
		startRight := right - 64
		row := y * out.Width * 3
		brighten := func(x, amount int) {
			if x < 0 || x >= w {
				return
			}
			for c := 0; c < 3; c++ {
				channel := int(out.RGB[row+x*3+c]) + amount
				out.RGB[row+x*3+c] = byte(minInt(255, channel))
			}
		}
		if startLeft >= 0 {
			for x := 0; x < minInt(w, (startLeft/2+1)*2); x++ {
				brighten(x, (startLeft/2-x/2)*4)
			}
		}
		if startRight >= 0 && startRight < w {
			for x := startRight / 2 * 2; x < w/2*2; x++ {
				brighten(x, (x/2-startRight/2)*4)
			}
		}
	}
}

// circularMask is effect 28: an expanding circular vignette.
func circularMask(out *Surface, l *Layer) {
	w, h := out.Width, out.Height
	end := param(l, 3)
	if l.Count >= duration(l) && end >= circleExtent(w, h) {
		return
	}
	color := [3]int{param(l, 5) & 255, param(l, 6) & 255, param(l, 7) & 255}
	if l.Count >= duration(l) && end <= 1 {
		box(out, 0, 0, w, h, color, 100)
		return
	}
	length := int64(maxInt(1, int(duration(l))))
	count := int64(1)
	if duration(l) != 0 {
		count = int64(l.Count)
	}
	count = min64(count, length)
	start := int64(param(l, 4))
	radius := max64(1, start+((int64(end)-start)*count+length/2)/length)
	cx, cy := int64(param(l, 1)), int64(param(l, 2))
	bound := func(x int64) int { return int(clampInt64(x, 0, int64(w))) }
	for y := 0; y < h; y++ {
		dy := abs64(int64(y) - cy)
		if dy >= radius {
			box(out, 0, y, w, 1, color, 100)
			continue
		}
		extent := int64(math.Sqrt(float64((radius-dy)*(radius+dy))) + 0.5)
		left := bound(cx - extent + 1)
		right := bound(cx + extent)
		box(out, 0, y, left, 1, color, 100)
		box(out, right, y, w-right, 1, color, 100)
	}
}

func circleExtent(width, height int) int {
	w, h := int64(width), int64(height)
	return int(math.Sqrt(float64(w*w+h*h/4)) + 0.5)
}

// fusuma is effect 84: splits a texture into sliding panels revealing the
// layer behind it.
func fusuma(out *Surface, layers *[32]Layer, l *Layer) {
	w, h, index := out.Width, out.Height, param(l, 2)
	if l.Texture == nil || index < 0 || index >= len(layers) {
		return
	}
	back := layers[index].Texture
	covers := func(t *Texture) bool { return t.CanvasWidth >= w && t.CanvasHeight >= h }
	if back == nil || !covers(l.Texture) || !covers(back) {
		return
	}
	panel := clampIntRange(param(l, 1), 0, w/2)
	step := clampIntRange(interpolate(l, 0, panel, param(l, 3), param(l, 4)), 0, panel)
	strip := func(texture *Texture, x, from, size int) {
		paint(out, texture, Rect{from, 0, size, h}, Rect{x, 0, size, h}, 100, [3]int{}, false)
	}
	if step == 0 {
		strip(l.Texture, 0, 0, w)
		return
	}
	outer := w/2 - panel
	inner := panel - step
	strip(l.Texture, 0, 0, outer)
	strip(l.Texture, outer, outer+step, inner)
	strip(l.Texture, w-outer-inner, w/2, inner)
	strip(l.Texture, w-outer, w-outer, outer)
	strip(back, outer+inner, outer+inner, step*2)
}

// characterFlash is effect 90: flashes the character silhouette in a colour.
func characterFlash(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	texture := l.Texture
	dst := destination(l)
	on := int64(maxInt(1, param(l, 4)))
	if l.Count >= duration(l) || int64(l.Count)%(on+int64(maxInt(1, param(l, 5)))) < on {
		normalPicture(out, texture, l.Source, dst, true)
		return
	}
	if !texture.HasMask {
		return
	}
	firstX := max64(0, max64(int64(l.Source.X), int64(l.Source.X)-int64(dst.X)))
	firstY := max64(0, max64(int64(l.Source.Y), int64(l.Source.Y)-int64(dst.Y)))
	if firstX >= int64(texture.CanvasWidth) || firstY >= int64(texture.CanvasHeight) {
		return
	}
	key := texel(texture, int(firstX), int(firstY))[3]
	color := [3]byte{byte(param(l, 1)), byte(param(l, 2)), byte(param(l, 3))}
	picturePixels(out, texture, l.Source, dst, func(pixel, sample []byte) {
		if int(sample[3]) != key {
			copy(pixel, color[:])
		}
	})
}
