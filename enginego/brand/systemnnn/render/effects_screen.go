package render

import "math"

// blurScreenPicture is effect 77: a box blur of the whole screen sampled from
// the layer texture with a rolling window.
func blurScreenPicture(out *Surface, l *Layer, kx, ky int) {
	if l.Texture == nil {
		return
	}
	dst := destination(l)
	t := l.Texture
	w, h := out.Width, out.Height
	srcX, srcY := int64(-dst.X), int64(-dst.Y)
	if srcX < 0 || srcY < 0 || srcX+int64(w) > int64(dst.Width) || srcY+int64(h) > int64(dst.Height) ||
		srcX+int64(w) > int64(t.CanvasWidth) || srcY+int64(h) > int64(t.CanvasHeight) {
		return
	}
	if kx == 1 && ky == 1 {
		paint(out, t, Rect{0, 0, dst.Width, dst.Height}, Rect{dst.X, dst.Y, dst.Width, dst.Height}, 100, [3]int{}, false)
		return
	}
	if kx > w || ky > h {
		return
	}
	cols := make([][3]int, w)
	update := func(y, direction int) {
		for x := 0; x < w; x++ {
			pixel := texel(t, int(srcX)+x, int(srcY)+y)
			for c := 0; c < 3; c++ {
				cols[x][c] += pixel[c] * direction
			}
		}
	}
	for y := 0; y < ky; y++ {
		update(y, 1)
	}
	endX, endY := w-(kx-1), h-(ky-1)
	div := minInt(32767, 65536/(kx*ky))
	previousY := 0
	for y := 0; y < h; y++ {
		sourceY := y * endY / h
		if sourceY != previousY {
			update(previousY, -1)
			update(previousY+ky, 1)
			previousY = sourceY
		}
		var sums [3]int
		for x := 0; x < kx; x++ {
			for c := 0; c < 3; c++ {
				sums[c] += cols[x][c]
			}
		}
		previousX := 0
		for x := 0; x < w; x++ {
			sourceX := x * endX / w
			if sourceX != previousX {
				for c := 0; c < 3; c++ {
					sums[c] += cols[previousX+kx][c] - cols[previousX][c]
				}
				previousX = sourceX
			}
			di := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				out.RGB[di+c] = byte((((sums[c] >> 1) * div) >> 16) << 1)
			}
		}
	}
}

var blurReciprocals = func() [257]int {
	var values [257]int
	for size := 1; size <= 256; size++ {
		values[size] = minInt(32767, 32768/size)
	}
	return values
}()

// blurCharacter is effects 125/126: a masked box blur over a character.
// Effect 126 treats the picture as an opaque background and can cache the
// completed full-canvas result.
func blurCharacter(out *Surface, l *Layer, kx, ky int, background, cacheBackground bool) {
	if l.Texture == nil {
		return
	}
	dst := destination(l)
	t := l.Texture
	if kx == 1 && ky == 1 {
		normalPicture(out, t, Rect{0, 0, dst.Width, dst.Height},
			Rect{dst.X, dst.Y, dst.Width, dst.Height}, !background)
		return
	}
	if !background && !t.HasMask {
		return
	}
	clipLeft := maxInt(0, t.ContentX)
	clipTop := maxInt(0, t.ContentY)
	clipRight := int(min64(int64(t.CanvasWidth), min64(int64(dst.Width), int64(t.ContentX)+int64(t.Width))))
	clipBottom := int(min64(int64(t.CanvasHeight), min64(int64(dst.Height), int64(t.ContentY)+int64(t.Height))))
	if clipLeft >= clipRight || clipTop >= clipBottom {
		return
	}
	xl, xr := kx/2, kx-kx/2
	yt, yb := ky/2, ky-ky/2
	left := clampInt64(int64(dst.X)+int64(clipLeft)-int64(xl), 0, int64(out.Width))
	right := clampInt64(int64(dst.X)+int64(clipRight)+int64(xr), 0, int64(out.Width))
	top := clampInt64(int64(dst.Y)+int64(clipTop)-int64(yt), 0, int64(out.Height))
	bottom := clampInt64(int64(dst.Y)+int64(clipBottom)+int64(yb), 0, int64(out.Height))
	if left >= right || top >= bottom {
		return
	}
	cacheable := cacheBackground && len(out.RGB) <= 3300000 && left == 0 && top == 0 &&
		right == int64(out.Width) && bottom == int64(out.Height) &&
		int64(dst.X)+int64(clipLeft) < int64(xr) && int64(dst.Y)+int64(clipTop) < int64(yb) &&
		int64(dst.X)+int64(clipRight)+int64(xl) >= right && int64(dst.Y)+int64(clipBottom)+int64(yt) >= bottom
	if cacheable {
		cache := l.EffectState.BackgroundBlur
		if cache != nil && cache.Texture == l.Texture && cache.KernelX == kx && cache.KernelY == ky &&
			cache.Pixels.Width == out.Width && cache.Pixels.Height == out.Height &&
			cache.Destination == dst {
			copy(out.RGB, cache.Pixels.RGB)
			return
		}
	}
	padding := kx + 1
	columns := make([][4]int, clipRight-clipLeft+2*padding)
	repeatBottom := !background && param(l, 8) != 0 && clipBottom > 1
	update := func(row, direction int, repeat bool) {
		if row < clipTop {
			return
		}
		if row >= clipBottom {
			if !repeat {
				return
			}
			row = clipBottom - 1
		}
		for x := clipLeft; x < clipRight; x++ {
			pixel := texel(t, x, row)
			col := &columns[x-clipLeft+padding]
			alpha := 1
			if !background {
				alpha = pixel[3]
			}
			for c := 0; c < 3; c++ {
				col[c] += pixel[c] * alpha * direction
			}
			col[3] += alpha * direction
		}
	}
	sourceTop := clampInt(int64(top) - int64(dst.Y))
	for row := sourceTop - yt; row < sourceTop+yb; row++ {
		update(row, 1, false)
	}
	div := minInt(32767, 65536/(kx*ky))
	column := func(x int) [4]int {
		index := x - clipLeft + padding
		if index < 0 || index >= len(columns) {
			return [4]int{}
		}
		return columns[index]
	}
	for y := top; y < bottom; y++ {
		sy := clampInt(int64(y) - int64(dst.Y))
		initialX := clampInt(int64(left) - int64(dst.X))
		var sum [4]int
		for x := initialX - xl; x < initialX+xr; x++ {
			col := column(x)
			for c := 0; c < 4; c++ {
				sum[c] += col[c]
			}
		}
		for x := left; x < right; x++ {
			if sum[3] > 0 {
				di := (int(y)*out.Width + int(x)) * 3
				reciprocal := 0
				if background {
					reciprocal = blurReciprocals[sum[3]]
				}
				for c := 0; c < 3; c++ {
					var pixel int
					if background {
						pixel = ((sum[c] >> 1) * reciprocal) >> 14
					} else {
						scaled := (sum[c]>>16)*div + ((((sum[c]&65535)>>1)*div)>>16)<<1
						alpha := ((((sum[3] >> 1) * div) >> 16) << 1) + 1
						pixel = clampIntRange((scaled+int(out.RGB[di+c])*(255-alpha))>>8, 0, 255)
					}
					out.RGB[di+c] = byte(pixel)
				}
			}
			sx := clampInt(int64(x) - int64(dst.X))
			leaving := column(sx - xl)
			entering := column(sx + xr)
			for c := 0; c < 4; c++ {
				sum[c] += entering[c] - leaving[c]
			}
		}
		update(sy-yt, -1, repeatBottom)
		update(sy+yb, 1, repeatBottom)
	}
	if cacheable {
		l.EffectState.BackgroundBlur = &BlurredBackground{
			Texture: l.Texture, Destination: dst, KernelX: kx, KernelY: ky, Pixels: out.Clone(),
		}
	}
}

// lampVisibility recomputes effect 109's on/off state.
func lampVisibility(l *Layer) {
	state := l.EffectState
	if state.LampMode == 2 {
		state.LampVisible = false
		return
	}
	if state.LampMode == 1 {
		state.LampVisible = true
		return
	}
	div := max64(1, int64(param(l, 4))+int64(param(l, 5)))
	state.LampVisible = int64(state.LampTime)%div < int64(param(l, 4))
	if param(l, 6) > 0 && uint32(randomNext(&state.Seed)%100) < uint32(param(l, 6)) {
		state.LampVisible = !state.LampVisible
	}
}

// lampTick advances effect 109's random lamp timer.
func lampTick(l *Layer) {
	state := l.EffectState
	if l.Count > 10000 {
		l.Count = 0
	}
	state.LampTime--
	if state.LampTime < 0 {
		effectType := state.LampMode
		next, base := 0, param(l, 1)
		if effectType == 0 {
			span := clampInt64(int64(param(l, 2))+int64(param(l, 3)), 1, math.MaxInt32)
			if int64(randomNext(&state.Seed)%uint32(span)) < int64(param(l, 2)) {
				next, base = 1, param(l, 2)
			} else {
				next, base = 2, param(l, 3)
			}
		}
		state.LampMode = next
		time := int64(base)
		if base > 0 {
			time += int64(randomNext(&state.Seed)%uint32(base)) - int64(base/2)
		}
		state.LampTime = maxInt(1, clampInt(time))
	}
	lampVisibility(l)
}

// oldLamp is effect 109's draw.
func oldLamp(out *Surface, l *Layer) {
	if l.Texture == nil || !l.EffectState.LampVisible {
		return
	}
	t := l.Texture
	dst := destination(l)
	normalPicture(out, t, Rect{0, 0, t.CanvasWidth, t.CanvasHeight},
		Rect{dst.X, dst.Y, t.CanvasWidth, t.CanvasHeight}, true)
}

// scratchSpawn seeds one film scratch of effect 55.
func scratchSpawn(l *Layer, scratch *FilmScratch) {
	state := l.EffectState
	rnd := func(n int64) int {
		return int(randomNext(&state.Seed) % uint32(clampInt64(n, 1, math.MaxInt32)))
	}
	scratch.Change = rnd(20) + 10
	jitter := max64(1, int64(maxInt(1, param(l, 11)))*int64(param(l, 10))/100)
	delta := int64(rnd(jitter))
	if rnd(100) < 50 {
		delta = -delta
	}
	scratch.Life = maxInt(1, clampInt(int64(param(l, 10))+delta))
	span := max64(1, int64(param(l, 3))-int64(param(l, 6))+1)
	scratch.X = (int64(rnd(span)) + int64(param(l, 1))) * 256
	scratch.Speed = int64(rnd(1024) + 128)
	if rnd(100) < 50 {
		scratch.Speed = -scratch.Speed
	}
}

// scratchTick animates effect 55's scratches.
func scratchTick(l *Layer) {
	state := l.EffectState
	for i := range state.Scratches {
		scratch := &state.Scratches[i]
		scratch.Life--
		if scratch.Life <= 0 {
			scratchSpawn(l, scratch)
		}
		scratch.Change--
		if scratch.Change <= 0 {
			scratch.Change = int(randomNext(&state.Seed)%20) + 10
			scratch.Speed = int64(randomNext(&state.Seed)%1024) + 128
			if randomNext(&state.Seed)%100 < 50 {
				scratch.Speed = -scratch.Speed
			}
		}
		minimum := int64(param(l, 1)) * 256
		maximum := (int64(param(l, 1)) + int64(param(l, 3)) - int64(param(l, 6)) + 1) * 256
		x := scratch.X + scratch.Speed
		if x >= maximum {
			x = maximum - 1
			scratch.Speed = -scratch.Speed
		}
		if x < minimum {
			x = minimum
			scratch.Speed = -scratch.Speed
		}
		scratch.X = x
		scratch.Visible = int(randomNext(&state.Seed)%100) < param(l, 12)
		if scratch.Visible {
			low, high := minInt(param(l, 13), param(l, 14)), maxInt(param(l, 13), param(l, 14))
			span := min64(math.MaxInt32, int64(high)-int64(low)+1)
			scratch.Percent = clampInt(int64(low) + int64(randomNext(&state.Seed)%uint32(span)))
		}
	}
}

// oldFilm is effect 55's draw.
func oldFilm(out *Surface, l *Layer) {
	color := [3]int{param(l, 7), param(l, 8), param(l, 9)}
	for i := range l.EffectState.Scratches {
		scratch := &l.EffectState.Scratches[i]
		if scratch.Visible {
			box(out, clampInt(scratch.X/256), param(l, 2), param(l, 6), param(l, 4), color, scratch.Percent)
		}
	}
}

// raster is effect 23: a horizontal sine distortion.
func raster(out *Surface, l *Layer) {
	width, height := out.Width, out.Height
	if width < 2 {
		return
	}
	amplitude := interpolate(l, clampInt(int64(param(l, 1))*100), clampInt(int64(param(l, 2))*100),
		param(l, 3), param(l, 4))
	if amplitude < 100 {
		return
	}
	increasing := param(l, 2) > param(l, 1)
	count := int64(l.Count)
	if increasing {
		count = int64(duration(l)) - int64(l.Count)
	}
	sign := int64(1)
	if increasing {
		sign = -1
	}
	for y := 0; y < height; y++ {
		theta := float64(int64(y)*sign+count*10) * (3.14159 * 2 / float64(height) * 3)
		raw := math.Cos(theta)*(float64(amplitude)/100.0) + 0.5
		d := int(clampF(raw, float64(-width), float64(width)))
		if d <= -width {
			d = 1 - width
		}
		if d >= width-1 {
			d = width - 2
		}
		row := y * out.Width * 3
		if d > 0 {
			for x := width - 1; x >= d; x-- {
				for c := 0; c < 3; c++ {
					out.RGB[row+x*3+c] = out.RGB[row+(x-d)*3+c]
				}
			}
			clear(out.RGB[row : row+d*3])
		} else if d < 0 {
			for x := 0; x < width+d; x++ {
				for c := 0; c < 3; c++ {
					out.RGB[row+x*3+c] = out.RGB[row+(x-d)*3+c]
				}
			}
			clear(out.RGB[row+(width+d)*3 : row+width*3])
		}
	}
}

// characterRaster is effect 107: the sine distortion applied to a character.
func characterRaster(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	texture := l.Texture
	width, height := out.Width, out.Height
	alpha := clampIntRange(fixedPercent(l, param(l, 7), param(l, 6), param(l, 8), param(l, 9)), 0, 256)
	if alpha == 0 {
		return
	}
	dst := destination(l)
	swing := float64(interpolate(l, 0, clampInt(int64(param(l, 1))*100), param(l, 4), param(l, 5))) * 0.01
	phase := float64(l.Count) * float64(param(l, 2))
	frequency := 3.14159 * 6.0 * float64(param(l, 3)) * 0.01 / float64(height)
	bottom := int(min64(int64(height), int64(dst.Y)+int64(texture.CanvasHeight)))
	for y := maxInt(0, dst.Y); y < bottom; y++ {
		row := y - dst.Y
		shift := int(clampF(math.Cos((float64(row)+phase)*frequency)*swing+0.5,
			float64(1-width), float64(maxInt(0, width-2))))
		x := clampInt(int64(dst.X) + int64(shift))
		w := texture.CanvasWidth
		picturePixels(out, texture, Rect{0, row, w, 1}, Rect{x, y, w, 1}, func(pixel, sample []byte) {
			weight := (int(sample[3]) * alpha) >> 8
			if weight == 0 {
				return
			}
			for c := 0; c < 3; c++ {
				if weight == 255 {
					pixel[c] = sample[c]
				} else {
					pixel[c] = byte((int(sample[c])*weight + int(pixel[c])*(256-weight)) >> 8)
				}
			}
		})
	}
}

// movieWarp is effect 105: a radial twist around a script point.
func movieWarp(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	texture := l.Texture
	time := 10000 - interpolate(l, 0, 10000, param(l, 5), param(l, 6))
	rotation := clampInt(int64(param(l, 3)) * int64(time) / 10000)
	opacity := clampIntRange(interpolate(l, param(l, 8), param(l, 7), param(l, 9), param(l, 10)), 0, 100)
	if opacity == 0 {
		return
	}
	scaled := func(n int) int { return clampInt(int64(n) * 10) }
	zoom := 1000.0 / float64(maxInt(1, interpolate(l, scaled(param(l, 12)), scaled(param(l, 11)), param(l, 13), param(l, 14))))
	dst := destination(l)
	centerX := int64(dst.X) + int64(param(l, 1))
	centerY := int64(dst.Y) + int64(param(l, 2))
	maxDX := math.Max(math.Abs(float64(centerX)), math.Abs(float64(int64(texture.CanvasWidth)-centerX)))
	maxDY := math.Max(math.Abs(float64(centerY)), math.Abs(float64(int64(texture.CanvasHeight)-centerY)))
	maxDistance := math.Hypot(maxDX, maxDY) + 2
	radius := maxInt(1, minInt(texture.CanvasWidth, texture.CanvasHeight)/2)
	turns := [360][2]float64{}
	for i := range turns {
		angle := float64(i) * 3.14159 / 180.0
		turns[i] = [2]float64{math.Cos(angle), math.Sin(angle)}
	}
	for y := 0; y < out.Height; y++ {
		for x := 0; x < out.Width; x++ {
			dx := float64(x - param(l, 1))
			dy := float64(y - param(l, 2))
			distance := math.Sqrt(dx*dx + dy*dy)
			scaledDistance := distance * zoom
			if scaledDistance > maxDistance {
				continue
			}
			magnitude := math.Max(1, math.Trunc(scaledDistance))
			twist := math.Trunc(float64(rotation) * math.Trunc(scaledDistance*10) / float64(radius*10))
			degrees := int(math.Mod(twist, 360))
			turn := turns[absInt(degrees)]
			sine := turn[1]
			if degrees < 0 {
				sine = -turn[1]
			}
			nx, ny := 1.0, 0.0
			if distance != 0 {
				nx, ny = dx/distance, dy/distance
			}
			sx := centerX + int64((nx*turn[0]-ny*sine)*magnitude+0.5)
			sy := centerY + int64((ny*turn[0]+nx*sine)*magnitude+0.5)
			if sx < 0 || sy < 0 || sx >= int64(texture.CanvasWidth) || sy >= int64(texture.CanvasHeight) {
				continue
			}
			source := texel(texture, int(sx), int(sy))
			weight := source[3] * opacity / 100
			if weight == 0 {
				continue
			}
			at := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				if weight == 255 {
					out.RGB[at+c] = byte(source[c])
				} else {
					out.RGB[at+c] = byte((source[c]*weight + int(out.RGB[at+c])*(256-weight)) >> 8)
				}
			}
		}
	}
}

// slashBlur is effect 76: a directional rolling blur of the texture.
func slashBlur(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	texture := l.Texture
	dst := destination(l)
	width, height := out.Width, out.Height
	originX, originY := int64(-dst.X), int64(-dst.Y)
	if originX < 0 || originY < 0 || originX+int64(width) > int64(texture.CanvasWidth) ||
		originY+int64(height) > int64(texture.CanvasHeight) {
		return
	}
	effectType := param(l, 1)
	if effectType < 0 || effectType > 3 {
		return
	}
	vertical := effectType < 2
	axis, lanes := height, width/2*2
	if vertical {
		axis, lanes = height, width/2*2
	} else {
		axis, lanes = width, height
	}
	percent := clampIntRange(interpolate(l, 0, 100, param(l, 2), param(l, 3)), 0, 100)
	span := clampIntRange(percent*clampIntRange(param(l, 4), 1, 255)/100, 0, axis)
	if span <= 1 {
		normalPicture(out, texture, Rect{0, 0, texture.CanvasWidth, texture.CanvasHeight},
			Rect{dst.X, dst.Y, texture.CanvasWidth, texture.CanvasHeight}, false)
		return
	}
	travel := percent * maxInt(0, axis-maxInt(span, param(l, 5))) / 100
	begin, end := travel, axis-span
	if effectType%2 != 0 {
		begin, end = 0, axis-travel-span
	}
	reciprocal := minInt(32767, 65536/span)
	x0, y0 := int(originX), int(originY)
	for lane := 0; lane < lanes; lane++ {
		sample := func(position int) [4]int {
			if vertical {
				return texel(texture, x0+lane, y0+position)
			}
			return texel(texture, x0+position, y0+lane)
		}
		var sum [3]int
		for i := 0; i < span; i++ {
			pixel := sample(begin + i)
			for c := 0; c < 3; c++ {
				sum[c] += pixel[c]
			}
		}
		current := begin
		for step := 0; step < axis; step++ {
			next := begin + (end-begin)*maxInt(0, step-1)/axis
			if next > current {
				before := sample(current)
				after := sample(current + span)
				for c := 0; c < 3; c++ {
					sum[c] += after[c] - before[c]
				}
				current++
			}
			x, y := lane, step
			if !vertical {
				x, y = step, lane
			}
			at := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				out.RGB[at+c] = byte((sum[c] / 2 * reciprocal >> 16) * 2)
			}
		}
	}
}

// kagerou is effect 22: a heat-haze row displacement.
func kagerou(out *Surface, l *Layer) {
	width, height := out.Width, out.Height
	if height < 1 {
		return
	}
	start := clampIntRange(param(l, 1), 0, height-1)
	length := clampIntRange(param(l, 2), 1, height-start)
	total := 1.0
	if param(l, 3) > 0 && l.Count < uint32(param(l, 3)) {
		total = float64(l.Count) / float64(param(l, 3))
	}
	mh, mw, ms := float64(param(l, 4))/100.0, float64(param(l, 5))/100.0, float64(param(l, 6))/100.0
	row := width * 3
	for y := start; y < start+length; y++ {
		scale := 3.14159 * 2 / float64(height)
		a := (float64(y)*(float64(param(l, 8))*mw) + float64(param(l, 9))*ms*float64(l.Count)) * scale
		b := (float64(y)*(float64(param(l, 11))*mw) - float64(param(l, 12))*ms*float64(l.Count)) * scale
		c := (float64(y)*(float64(param(l, 14))*mw) - float64(param(l, 15))*ms*float64(l.Count)) * scale
		offset := total*(math.Cos(a)*float64(param(l, 7))*mh+math.Cos(b)*float64(param(l, 10))*mh+
			math.Cos(c)*float64(param(l, 13))*mh) + 0.5
		d := int(clampF(offset, float64(1-width), float64(width-1)))
		base := y * row
		if d >= 0 {
			for x := 0; x < width-d; x++ {
				for ch := 0; ch < 3; ch++ {
					to := base + x*3 + ch
					from := base + (x+d)*3 + ch
					out.RGB[to] = byte(((int(out.RGB[to]) * 160) >> 8) + ((int(out.RGB[from]) * 96) >> 8))
				}
			}
		} else {
			for x := width - 1; x >= -d; x-- {
				for ch := 0; ch < 3; ch++ {
					to := base + x*3 + ch
					from := base + (x+d)*3 + ch
					out.RGB[to] = byte(((int(out.RGB[to]) * 160) >> 8) + ((int(out.RGB[from]) * 96) >> 8))
				}
			}
		}
	}
}

// water is effect 24: a reflection wobble below the horizon parameter.
func water(out *Surface, l *Layer) {
	width, height := out.Width, out.Height
	start := param(l, 1)
	if start < 0 {
		start = 0
	}
	if start >= height {
		return
	}
	count := l.EffectState.WaterCount
	depth := maxInt(1, height-start)
	for y := start; y < height; y++ {
		k := y - start
		remaining := depth - k
		theta := (float64(-int64(count))*3 + float64(int64(remaining)*int64(remaining)/int64(depth))*4) *
			(3.14159 * 2 / 100.0)
		source := int(math.Cos(theta)*8*float64(k+depth)/float64(depth*2)+0.5) + start - k - 10
		if source >= start {
			source = start - 1
		}
		source = maxInt(0, source)
		src := source * out.Width * 3
		dst := y * out.Width * 3
		if src != dst {
			copy(out.RGB[dst:dst+width*3], out.RGB[src:src+width*3])
		}
	}
}

// zantetsu is effect 86: two halves of the character slide apart along a
// cut line.
func zantetsu(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask || out.Width < 3 || out.Height < 3 {
		return
	}
	t := l.Texture
	w, h := out.Width, out.Height
	angle := clampIntRange(param(l, 1), -90, 90)
	cx := clampIntRange(param(l, 3), 1, w-2)
	cy := clampIntRange(param(l, 4), 1, h-2)
	theta := float64(angle) / 360.0 * (3.14159 * 2.0)
	vx, vy := -math.Sin(theta), math.Cos(theta)
	distance := float64(interpolate(l, 0, 10000, param(l, 7), param(l, 8))) * float64(param(l, 2)) / 10000.0
	offset := func(vector float64, sign float64) int {
		return int(clampF(vector*distance*sign+0.5, -1e9, 1e9))
	}
	alpha := clampIntRange(interpolate(l, param(l, 10), param(l, 9), param(l, 11), param(l, 12)), 0, 100) * 256 / 100
	dst := destination(l)
	for side := 0; side < 2; side++ {
		sign := 0.0
		if side == 0 {
			if param(l, 6) == 1 || param(l, 6) == 3 {
				sign = 1.0
			}
		} else {
			switch param(l, 6) {
			case 2:
				sign = 1.0
			case 3:
				sign = -1.0
			}
		}
		ox, oy := offset(vx, sign), offset(vy, sign)
		left, top := int64(dst.X)+int64(ox), int64(dst.Y)+int64(oy)
		right := min64(int64(w), left+int64(t.CanvasWidth))
		bottom := min64(int64(h), top+int64(t.CanvasHeight))
		for y := max64(0, top); y < bottom; y++ {
			sy := y - top
			if sy >= int64(h) {
				continue
			}
			var cut int
			if angle == -90 {
				if sy < int64(cy) {
					cut = 0
				} else {
					cut = w
				}
			} else if angle == 90 {
				if sy < int64(cy) {
					cut = w
				} else {
					cut = 0
				}
			} else {
				cut = clampIntRange(clampInt(int64(cx)+int64(int(clampF(vx/vy*(float64(sy)-float64(cy))+0.5, -1e9, 1e9)))), 0, w)
			}
			for x := max64(0, left); x < right; x++ {
				sx := x - left
				if side == 0 {
					if sx >= int64(cut) {
						continue
					}
				} else if sx < int64(cut) {
					continue
				}
				src := texel(t, clampInt(sx), clampInt(sy))
				if src[3] == 0 {
					continue
				}
				a := src[3]
				if alpha != 256 {
					a = (src[3] * alpha) >> 8
				}
				at := (int(y)*out.Width + int(x)) * 3
				for c := 0; c < 3; c++ {
					if a == 255 {
						out.RGB[at+c] = byte(src[c])
					} else {
						out.RGB[at+c] = byte(((src[c] * a) >> 8) + ((int(out.RGB[at+c]) * (256 - a)) >> 8))
					}
				}
			}
		}
	}
}
