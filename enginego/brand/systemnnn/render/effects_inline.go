package render

import "math"

// ordinary draws a layer's picture with its interpolated rectangle.
func ordinary(out *Surface, l *Layer, background bool) {
	if l.Texture == nil {
		return
	}
	src := l.Source
	dst := destination(l)
	src.Width = minInt(src.Width, dst.Width)
	src.Height = minInt(src.Height, dst.Height)
	dst.Width = src.Width
	dst.Height = src.Height
	normalPicture(out, l.Texture, src, dst, !background && !l.Opaque)
}

// geometry ports the Geo* family. 88/95/113/117 collapse to a flat fill; the
// 114/118 pair animates an ellipse/box after the ordinary picture; 87/89/115/116
// animate ellipse rings.
func geometry(out *Surface, l *Layer, background bool) {
	if l.Effect == 88 || l.Effect == 95 || l.Effect == 113 || l.Effect == 117 {
		start := 0
		if l.Effect == 113 {
			start = 1
		}
		box(out, 0, 0, out.Width, out.Height,
			[3]int{param(l, start) & 255, param(l, start+1) & 255, param(l, start+2) & 255}, 100)
		return
	}
	ordinary(out, l, background)
	if l.Effect == 114 || l.Effect == 118 {
		count := int64(l.Count)
		total := int64(duration(l)) - int64(param(l, 1)) - int64(param(l, 2))
		frame := count - int64(param(l, 1))
		if total <= 0 || frame < 0 || frame >= total {
			return
		}
		at := func(start, end int) int {
			return clampInt(int64(param(l, start)) +
				(int64(param(l, end))-int64(param(l, start)))*frame/total)
		}
		area := Ellipse{at(13, 15), at(14, 16), at(3, 5), at(4, 6)}
		color := [3]int{at(7, 10), at(8, 11), at(9, 12)}
		// GeoBoxAdd uses the ellipse fill in the PC implementation.
		if l.Effect == 118 {
			ellipseOverlay(out, area, nil, color, 100, false)
		} else {
			box(out, area.X, area.Y, area.RX, area.RY, color, 100)
		}
		return
	}
	at := func(start, end, curve int) int {
		return interpolate(l, param(l, start), param(l, end), param(l, curve), param(l, curve+1))
	}
	if l.Effect == 87 || l.Effect == 115 {
		outer := Ellipse{at(9, 1, 11), at(10, 2, 11), at(13, 3, 15), at(14, 4, 15)}
		color := [3]int{at(17, 5, 20), at(18, 6, 20), at(19, 7, 20)}
		ellipseOverlay(out, outer, nil, color, at(22, 8, 23), l.Effect == 115)
		return
	}
	outer := Ellipse{at(13, 1, 17), at(14, 2, 17), at(19, 3, 23), at(20, 4, 23)}
	inner := Ellipse{at(15, 5, 17), at(16, 6, 17), at(21, 7, 23), at(22, 8, 23)}
	color := [3]int{at(25, 9, 28), at(26, 10, 28), at(27, 11, 28)}
	ellipseOverlay(out, outer, &inner, color, at(30, 12, 31), l.Effect == 116)
}

// mosaicEffect is effect 43: block-average sampling inside a script rectangle.
func mosaicEffect(out *Surface, l *Layer) {
	bw := maxInt(1, param(l, 1))
	bh := maxInt(1, param(l, 2))
	left := clampIntRange(param(l, 3), 0, out.Width)
	top := clampIntRange(param(l, 4), 0, out.Height)
	right := int(clampInt64(int64(param(l, 3))+int64(param(l, 5)), 0, int64(out.Width)))
	bottom := int(clampInt64(int64(param(l, 4))+int64(param(l, 6)), 0, int64(out.Height)))
	var samples [101]uint32
	seed := l.EffectState.Seed ^ (l.Count * 0x9e3779b9)
	for i := range samples {
		samples[i] = randomNext(&seed) % 16384
	}
	n := 0
	for y := top; bottom-y >= bh; y += bh {
		for x := left; right-x >= bw; x += bw {
			r := samples[n%len(samples)]
			n++
			sx := x + int((r&255)%uint32(bw))
			sy := y + int((r>>8)%uint32(bh))
			si := (sy*out.Width + sx) * 3
			color := [3]byte{out.RGB[si], out.RGB[si+1], out.RGB[si+2]}
			for yy := y; yy < y+bh; yy++ {
				for xx := x; xx < x+bw; xx++ {
					di := (yy*out.Width + xx) * 3
					copy(out.RGB[di:di+3], color[:])
				}
			}
		}
	}
}

// gradientEffect is effect 50: a vertical additive gradient band.
func gradientEffect(out *Surface, l *Layer) {
	var first, last [3]int
	for i := 0; i < 3; i++ {
		first[i] = interpolate(l, param(l, 9+i), param(l, 1+i), param(l, 7), param(l, 8))
		last[i] = interpolate(l, param(l, 12+i), param(l, 4+i), param(l, 7), param(l, 8))
	}
	h := param(l, 16)
	if h <= 0 {
		return
	}
	for y := 0; y < h; y++ {
		var add [3]int
		for i := 0; i < 3; i++ {
			add[i] = clampInt(int64(first[i]) + int64(last[i]-first[i])*int64(y)/int64(h))
		}
		screenAdd(out, add, param(l, 15)+y, 1)
	}
}

// contrastEffect is effect 31: pushes every channel away from 128.
func contrastEffect(out *Surface, l *Layer) {
	conv := func(n int) int { return clampInt(254 - int64(n)*508/100) }
	amount := clampIntRange(interpolate(l, conv(param(l, 4)), conv(param(l, 3)), param(l, 1), param(l, 2)), -254, 254)
	for i, channel := range out.RGB {
		out.RGB[i] = byte(clampIntRange(128+(int(channel)-128)*amount/256, 0, 255))
	}
}

// greyEffect is effects 128/129: desaturate, optionally sepia, whole screen.
func greyEffect(out *Surface, l *Layer) {
	weight := clampIntRange(interpolate(l, clampInt(int64(param(l, 4))*256),
		clampInt(int64(param(l, 3))*256), param(l, 1), param(l, 2))/100, 0, 256)
	color := [3]int{param(l, 5), param(l, 6), param(l, 7)}
	if l.Effect == 128 {
		screenGrey(out, weight, &color)
	} else {
		screenGrey(out, weight, nil)
	}
}

// sepiaEffect is effects 124/127: tint only the character's texels.
func sepiaEffect(out *Surface, l *Layer) {
	weight := clampIntRange(interpolate(l, clampInt(int64(param(l, 4))*256),
		clampInt(int64(param(l, 3))*256), param(l, 1), param(l, 2))/100, 0, 256)
	sepia := [3]int{param(l, 5) & 255, param(l, 6) & 255, param(l, 7) & 255}
	characterPixels(out, l, func(dst, src []byte) {
		a := int(src[3])
		if a == 0 {
			return
		}
		y := ((int(src[2])*29 + int(src[1])*150) >> 8) + ((int(src[0]) * 76) >> 8)
		for c := 0; c < 3; c++ {
			shade := y
			if l.Effect == 127 {
				shade = (y * sepia[c]) >> 8
			}
			v := (shade*weight + int(src[c])*(256-weight)) >> 8
			if a == 255 {
				dst[c] = byte(v)
			} else {
				dst[c] = byte((v*(a+1) + int(dst[c])*(255-a)) >> 8)
			}
		}
	})
}

// channelAddEffect is effect 131: add (or subtract) a scaled copy of the
// texture channels.
func channelAddEffect(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	percent := interpolate(l, param(l, 2), param(l, 1), param(l, 3), param(l, 4))
	scale := absInt(percent) * 256 / 100
	characterPixels(out, l, func(dst, src []byte) {
		a := int(src[3])
		if a == 0 || percent == 0 {
			return
		}
		for c := 0; c < 3; c++ {
			amount := minInt(255, (int(src[c])*scale)>>8)
			v := clampIntRange(int(dst[c])+signAmount(percent, amount), 0, 255)
			dst[c] = byte(((v * a) >> 8) + ((int(dst[c]) * (256 - a)) >> 8))
		}
	})
}

func signAmount(percent, amount int) int {
	if percent < 0 {
		return -amount
	}
	return amount
}

// splineMoveEffect is effects 62/119: quadratic/cubic Bezier translation.
func splineMoveEffect(out *Surface, l *Layer, background bool) {
	if l.Texture == nil {
		return
	}
	cubic := l.Effect == 62
	var t10000 int
	if cubic {
		t10000 = interpolate(l, 0, 10000, param(l, 9), param(l, 10))
	} else {
		t10000 = interpolate(l, 0, 10000, param(l, 7), param(l, 8))
	}
	t := float32(t10000) * 0.0001
	coord := func(axis int) int {
		return spline(t, float32(param(l, 1+axis)), float32(param(l, 3+axis)),
			float32(param(l, 5+axis)), float32(param(l, 7+axis)), cubic)
	}
	dst := destination(l)
	src := Rect{0, 0, l.Texture.CanvasWidth, l.Texture.CanvasHeight}
	normalPicture(out, l.Texture, src,
		Rect{clampInt(int64(dst.X) + int64(coord(0))), clampInt(int64(dst.Y) + int64(coord(1))),
			src.Width, src.Height}, !background)
}

// wrapScrollEffect is effect 94: POLESCROLL tiles the texture with the
// accumulated state offset.
func wrapScrollEffect(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	x, y := l.EffectState.OffsetX, l.EffectState.OffsetY
	width, height := out.Width, out.Height
	if x < 0 {
		x += width
	}
	if y < 0 {
		y += height
	}
	for j := -1; j <= 0; j++ {
		for i := -1; i <= 0; i++ {
			paint(out, l.Texture, Rect{0, 0, width, height},
				Rect{x + i*width, y + j*height, width, height}, 100, [3]int{}, false)
		}
	}
}

// finite helps the math-heavy renderers reject NaN/inf like the reference's
// std::isfinite checks.
func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
