package render

// RIOSUB.DLL's colour changes of a picture's pixels (ScnVm.RioSub.cpp:
// rsS25ChangeHSL, rsS25ChangeColorBalance, rsS25ChangeCBHSL and their HSL to
// RGB step). The arithmetic is the DLL's in float64 (each operation rounded,
// in its order) with cvttsd2si truncation, so the bytes match the DLL's.
//
// Channel order follows the native code: each pixel is handled as the triple
// (byte 3, byte 2, byte 1) of a four-byte picture pixel (red, green, blue).
// A Surface stores blue, green, red, (alpha), so the triple is read from
// Pix[off+2], Pix[off+1], Pix[off] and written back there; three-byte
// surfaces work the same way with a three-byte stride. The alpha byte of a
// four-byte surface is never touched.

const (
	rioC333  = 0.333
	rioHalf  = 0.5
	rioSeven = 0.7
)

// rioUnit clamps below 0 to 0 and above 1 to 1 (a NaN stays, as comisd/minsd
// leave it).
func rioUnit(x float64) float64 {
	if 0 > x {
		return 0
	}
	if 1 < x {
		return 1
	}
	return x
}

// rioPercent is a DLL argument in percent: v/100 clamped to -1..1.
func rioPercent(v int) float64 {
	x := float64(v) / 100.0
	if -1.0 > x {
		return -1.0
	}
	if 1.0 < x {
		return 1.0
	}
	return x
}

// rioMaxMin is the largest and smallest of the three channels (a/b/c are
// bytes 3/2/1), picked exactly as the DLL picks them.
func rioMaxMin(a, b, c float64) (max, min float64) {
	max = a
	if b > max {
		max = b
	}
	if c > max {
		max = c
	}
	min = b
	if a > min {
		min = a
	}
	if c < min {
		min = c
	}
	return max, min
}

// rioHueSaturation is the hue and saturation of (a, b, c); light comes from
// (max+min)/2. A grey pixel has hue -1 and saturation 0.
func rioHueSaturation(a, b, c, max, min float64) (hue, saturation float64) {
	if max == min {
		return -1.0, 0.0
	}
	d := max - min
	s := min + max
	if rioHalf < s*rioHalf {
		s = 2.0 - max - min
	}
	saturation = d / s
	if d == 0.0 {
		d = 1.0
	}
	if a == max {
		hue = (b - c) / d
	} else if b == max {
		hue = (c - a)/d + 2.0
	} else {
		hue = (a - b)/d + 4.0
	}
	hue /= 6.0
	if hue < 0.0 {
		hue += 1.0
	}
	return hue, saturation
}

// rioFromHsl is the DLL's HSL to RGB step: the three channels (bytes 3/2/1).
func rioFromHsl(hue, saturation, light float64) (a, b, c float64) {
	if saturation == 0.0 {
		return light, light, light
	}
	var q float64
	if rioHalf < light {
		q = light + saturation - light*saturation
	} else {
		q = (saturation + 1.0) * light
	}
	h6 := hue * 6.0
	p := light + light - q
	channel := func(t float64) float64 {
		if t <= 6.0 {
			if t < 0.0 {
				t += 6.0
			}
		} else {
			t -= 6.0
		}
		if 1.0 <= t {
			if 3.0 <= t {
				if t < 4.0 {
					return (q-p)*(4.0-t) + p
				}
				return p
			}
			return q
		}
		return (q-p)*t + p
	}
	return channel(h6 + 2.0), channel(h6), channel(h6 - 2.0)
}

// rioToByte stores a double as a byte the way the DLL does: cvttsd2si (which
// truncates, and yields INT_MIN out of range, whose low byte is 0).
func rioToByte(x float64) byte {
	if x >= -2147483648.0 && x < 2147483648.0 {
		return byte(int(x))
	}
	return 0
}

// rioBalance is the colour balance of one pixel (bytes 3/2/1 from 0 to 1) by
// red, green, blue (from -1 to 1): each channel plus weight*amount, the
// weight following the pixel's light. It also returns that light.
func rioBalance(a, b, c, r, g, bl float64) (oa, ob, oc, light float64) {
	max, min := rioMaxMin(a, b, c)
	light = (min + max) * rioHalf
	w1 := (light-rioC333)*4.0 + rioHalf
	w2 := rioHalf - (light+rioC333-1.0)*4.0
	weight := rioUnit(w2) * rioUnit(w1) * rioSeven
	return rioUnit(weight*r + a), rioUnit(weight*g + b), rioUnit(weight*bl + c), light
}

// rioEachPixel applies f to every pixel of s as (byte 3, byte 2, byte 1).
func rioEachPixel(s *Surface, f func(b3, b2, b1 byte) (byte, byte, byte)) {
	if s == nil || (s.BPP != 3 && s.BPP != 4) || s.Width <= 0 || s.Height <= 0 {
		return
	}
	for y := 0; y < s.Height; y++ {
		row := y * s.Stride
		if row < 0 || row+s.Width*s.BPP > len(s.Pix) {
			break
		}
		for x := 0; x < s.Width; x++ {
			off := row + x*s.BPP
			nb3, nb2, nb1 := f(s.Pix[off+2], s.Pix[off+1], s.Pix[off])
			s.Pix[off+2] = nb3
			s.Pix[off+1] = nb2
			s.Pix[off] = nb1
		}
	}
}

// RioChangeHsl is rsS25ChangeHSL without its unused hue argument:
// saturation and light in percent. Saturation 0 is the DLL's integer-only
// light path; otherwise saturation moves towards (or away from) full and
// light mixes towards white or black.
func RioChangeHsl(s *Surface, saturation, light int) {
	if s == nil {
		return
	}
	if saturation == 0 {
		// Light alone in integers: towards 255 or towards 0 by
		// light*256/100/256. int32 keeps the C++ int arithmetic.
		k := int32(light) * 256 / 100
		if light < 1 {
			rioEachPixel(s, func(b3, b2, b1 byte) (byte, byte, byte) {
				return byte(int32(b3)*k/256 + int32(b3)),
					byte(int32(b2)*k/256 + int32(b2)),
					byte(int32(b1)*k/256 + int32(b1))
			})
			return
		}
		rioEachPixel(s, func(b3, b2, b1 byte) (byte, byte, byte) {
			return byte((255-int32(b3))*k/256 + int32(b3)),
				byte((255-int32(b2))*k/256 + int32(b2)),
				byte((255-int32(b1))*k/256 + int32(b1))
		})
		return
	}
	sf := float64(saturation) / 100.0
	lf := float64(light) / 100.0
	mix := func(o float64) byte {
		if light == 0 {
			return rioToByte(o * 255.0)
		}
		base := o
		if 0 < light {
			base = 1.0 - o
		}
		return rioToByte((base*lf + o) * 255.0)
	}
	rioEachPixel(s, func(b3, b2, b1 byte) (byte, byte, byte) {
		a := float64(b3) / 255.0
		b := float64(b2) / 255.0
		c := float64(b1) / 255.0
		max, min := rioMaxMin(a, b, c)
		lightness := (min + max) * rioHalf
		hue, sat := rioHueSaturation(a, b, c, max, min)
		base := sat
		if 0 < saturation {
			base = 1.0 - sat
		}
		sat = base*sf + sat
		oa, ob, oc := rioFromHsl(hue, sat, lightness)
		return mix(oa), mix(ob), mix(oc)
	})
}

// RioChangeColorBalance is rsS25ChangeColorBalance: red, green and blue in
// percent. Mode 1 keeps the balanced colour as it is, any other nonzero mode
// keeps each pixel's original light, and mode 0 changes nothing.
func RioChangeColorBalance(s *Surface, red, green, blue, mode int) {
	if s == nil || mode == 0 {
		return
	}
	r := rioPercent(red)
	g := rioPercent(green)
	bl := rioPercent(blue)
	rioEachPixel(s, func(b3, b2, b1 byte) (byte, byte, byte) {
		a, b, c, light := rioBalance(float64(b3)/255.0, float64(b2)/255.0, float64(b1)/255.0, r, g, bl)
		if mode != 1 {
			max, min := rioMaxMin(a, b, c)
			hue, sat := rioHueSaturation(a, b, c, max, min)
			a, b, c = rioFromHsl(hue, sat, light)
		}
		return rioToByte(a * 255.0), rioToByte(b * 255.0), rioToByte(c * 255.0)
	})
}

// RioChangeCbHsl is rsS25ChangeCBHSL without its unused hue argument: the
// colour balance (mode 1 with its new light, any other mode keeping the
// pixel's light), then saturation and light as in RioChangeHsl. Red, green
// and blue are in percent; saturation and light are not clamped.
func RioChangeCbHsl(s *Surface, red, green, blue, mode, saturation, light int) {
	if s == nil {
		return
	}
	r := rioPercent(red)
	g := rioPercent(green)
	bl := rioPercent(blue)
	sf := float64(saturation) / 100.0
	lf := float64(light) / 100.0
	rioEachPixel(s, func(b3, b2, b1 byte) (byte, byte, byte) {
		a, b, c, original := rioBalance(float64(b3)/255.0, float64(b2)/255.0, float64(b1)/255.0, r, g, bl)
		max, min := rioMaxMin(a, b, c)
		lightness := original
		if mode == 1 {
			lightness = (min + max) * rioHalf
		}
		hue, sat := rioHueSaturation(a, b, c, max, min)
		base := sat
		if 0 < saturation {
			base = 1.0 - sat
		}
		sat = base*sf + sat
		oa, ob, oc := rioFromHsl(hue, sat, lightness)
		mix := func(o float64) byte {
			from := o
			if 0 < light {
				from = 1.0 - o
			}
			return rioToByte((from*lf + o) * 255.0)
		}
		return mix(oa), mix(ob), mix(oc)
	})
}
