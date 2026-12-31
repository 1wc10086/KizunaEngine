package render

import "math"

// waterfall is effect 91: a parallax waterfall read from another slot's
// texture with gravity-driven row wrapping.
func waterfall(out *Surface, layers *[32]Layer, slot uint) {
	layer := &layers[slot]
	p := func(i int) int { return param(layer, i) }
	texture := referencedPicture(layers, slot, p(4))
	if texture == nil || !texture.HasMask || p(7) != 2 || texture.CanvasHeight < 1 {
		return
	}
	w, h := texture.CanvasWidth, texture.CanvasHeight
	length := int(duration(layer))
	tick := minInt(length, maxInt(0, layer.EffectState.Distance))
	if p(5) > 0 {
		period := (int64(h)*100 + int64(p(5)) - 1) / int64(p(5))
		if period <= int64(length) {
			tick = maxInt(0, layer.EffectState.Distance) % int(period)
		}
	}
	v, gravity := float64(p(5))*0.01, float64(p(6))*0.01
	shift := float64(tick) * v
	bottom := int(min64(int64(out.Height), int64(p(2))+int64(p(3))))
	for y := maxInt(0, p(2)); y < bottom; y++ {
		row := y - p(2)
		square := v*v + 2*gravity*float64(row)
		if square <= 0 {
			continue
		}
		speed := math.Sqrt(square)
		phase := float64(row) - shift
		if gravity != 0 {
			phase = (speed-v)*v/gravity - shift
		}
		wrapped := int(math.Mod(math.Trunc(phase+0.5), float64(h)))
		sourceY := (wrapped + h) % h
		opacity := int(clampF(v/speed*256+0.5, 0, 256))
		picturePixels(out, texture, Rect{0, sourceY, w, 1}, Rect{p(1), y, w, 1},
			func(pixel, sample []byte) {
				if sample[3] == 0 {
					return
				}
				source := opacity
				if sample[3] != 255 {
					source = int(sample[3]) * opacity / 256
				}
				target := 255 - source
				if sample[3] == 255 {
					target = 256 - source
				}
				for c := 0; c < 3; c++ {
					pixel[c] = byte((int(sample[c])*source + int(pixel[c])*target) >> 8)
				}
			})
	}
}

// charaNoise is effect 106's draw: a character shifted per row by the noise
// raster.
func charaNoise(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	t := l.Texture
	dst := destination(l)
	alpha := 256
	if param(l, 9) != 100 || param(l, 10) != 100 {
		alpha = clampIntRange(interpolate(l, clampInt(int64(param(l, 10))*256),
			clampInt(int64(param(l, 9))*256), param(l, 11), param(l, 12))/100, 0, 256)
	}
	bottom := int(min64(int64(out.Height), int64(dst.Y)+int64(t.CanvasHeight)))
	for y := maxInt(0, dst.Y); y < bottom; y++ {
		if y >= len(l.EffectState.Raster) {
			continue
		}
		py := int64(dst.X) + int64(l.EffectState.Raster[y])
		right := min64(int64(out.Width), py+int64(t.CanvasWidth))
		for x := max64(0, py); x < right; x++ {
			src := texel(t, clampInt(x-py), y-dst.Y)
			a := alpha * src[3] / 256
			if a == 0 {
				continue
			}
			at := (y*out.Width + int(x)) * 3
			for c := 0; c < 3; c++ {
				if a >= 255 {
					out.RGB[at+c] = byte(src[c])
				} else {
					out.RGB[at+c] = byte((src[c]*a + int(out.RGB[at+c])*(256-a)) >> 8)
				}
			}
		}
	}
}

// taclip is effect 136: a character clipped by a line or square with an
// optional outline.
func taclip(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	t := l.Texture
	p := func(i int) int { return param(l, i) }
	v := interpolate(l, 0, 10000, p(33), p(34))
	vector := func(end, start int) int {
		return clampInt(int64(p(start)) + (int64(p(end))-int64(p(start)))*int64(v)/10000)
	}
	cx, cy := vector(1, 29), vector(2, 30)
	vx, vy := vector(3, 31), vector(4, 32)
	if vx == 0 && vy == 0 {
		vx = 1
	}
	square := p(5) != 0
	if square && (vx == 0 || vy == 0) {
		return
	}
	ps := interpolate(l, clampInt(int64(p(7))*100), clampInt(int64(p(6))*100), p(8), p(9))
	alpha256 := int(clampInt64(int64(ps)*255/10000, 0, 256))
	fade := 255
	if p(10) != 0 {
		fade = clampIntRange(interpolate(l, 0, 255, p(12), p(11)), 0, 255)
	}
	dst := destination(l)
	right := int(min64(int64(out.Width), int64(dst.X)+int64(t.CanvasWidth)))
	bottom := int(min64(int64(out.Height), int64(dst.Y)+int64(t.CanvasHeight)))
	for y := maxInt(0, dst.Y); y < bottom; y++ {
		for x := maxInt(0, dst.X); x < right; x++ {
			if !clipVisible(x, y, cx, cy, vx, vy, square) {
				continue
			}
			src := texel(t, clampInt(int64(x)-int64(dst.X)), clampInt(int64(y)-int64(dst.Y)))
			if src[3] == 0 {
				continue
			}
			alpha := ((src[3] + 1) * alpha256) >> 8
			di := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				flash := int(clampInt64((255-int64(fade))*int64(p(13+c))/255, 0, 255))
				col := src[c]
				if p(10) != 0 {
					col = minInt(255, ((src[c]*fade)>>8)+flash)
				}
				out.RGB[di+c] = byte((col*alpha + int(out.RGB[di+c])*(256-alpha)) >> 8)
			}
		}
	}
	lineSize := clampIntRange(p(16), 0, maxInt(out.Width, out.Height)*2)
	if lineSize == 0 {
		return
	}
	linePercent := interpolate(l, p(21), p(17), p(22), p(23))
	var color [3]int
	for c := 0; c < 3; c++ {
		color[c] = interpolate(l, p(24+c), p(18+c), p(27), p(28))
	}
	if !square {
		if absInt(vx) > absInt(vy) {
			f := float32(vy) / float32(vx)
			x0 := float32(-lineSize)
			x1 := float32(out.Width) + float32(lineSize)
			y0 := (float32(cx) + float32(lineSize)) * -f
			y0 += float32(cy)
			y1 := f * (float32(out.Width) + float32(lineSize) - float32(cx))
			y1 += float32(cy)
			for i := 0; i < lineSize; i++ {
				offset := float32(i) - float32(lineSize/2)
				line(out, x0, y0+offset, x1, y1+offset, color, linePercent)
			}
		} else {
			f := float32(vx) / float32(vy)
			y0 := float32(-lineSize)
			y1 := float32(out.Height) + float32(lineSize)
			x0 := (float32(cy) + float32(lineSize)) * -f
			x0 += float32(cx)
			x1 := f * (float32(out.Height) + float32(lineSize) - float32(cy))
			x1 += float32(cx)
			for i := 0; i < lineSize; i++ {
				offset := float32(i) - float32(lineSize/2)
				line(out, x0+offset, y0, x1+offset, y1, color, linePercent)
			}
		}
		return
	}
	squareX2 := int64(cx) + int64(vx)
	squareY2 := int64(cy) + int64(vy)
	if vy > 0 {
		squareY2--
	} else {
		squareY2++
	}
	x0 := min64(int64(cx), squareX2)
	x1 := max64(int64(cx), squareX2)
	y0 := min64(int64(cy), int64(cy)+int64(vy))
	y1 := max64(int64(cy), int64(cy)+int64(vy))
	left := clampInt(x0 - int64(lineSize/2))
	top := clampInt(y0 - int64(lineSize/2))
	width := clampInt(x1 - x0 + int64(lineSize))
	box(out, left, top, width, lineSize, color, linePercent)
	lower := maxInt(clampInt(y1-int64(lineSize/2)), clampInt(int64(top)+int64(lineSize)))
	lowerHeight := clampInt(max64(0, y1-int64(lineSize/2)+int64(lineSize)-int64(lower)))
	box(out, left, lower, width, lowerHeight, color, linePercent)
	gap := clampInt(int64(lower) - int64(top) - int64(lineSize))
	if gap > 0 {
		box(out, left, clampInt(int64(top)+int64(lineSize)), lineSize, gap, color, linePercent)
		r := clampInt(x1 - int64(lineSize/2))
		if int64(r) >= int64(left)+int64(lineSize) {
			box(out, r, clampInt(int64(top)+int64(lineSize)), lineSize, gap, color, linePercent)
		}
	}
}
