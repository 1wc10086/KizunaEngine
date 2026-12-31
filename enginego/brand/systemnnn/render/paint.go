package render

import (
	"encoding/binary"
	"math"
)

// PictureBlend selects CPicture's blend contract. Standard is the layer
// painter's normal source-over; the two PC modes reproduce the x86 CPicture
// MMX weight rules.
type PictureBlend int

const (
	// PictureStandard is normal source-over with the layer painter weights.
	PictureStandard PictureBlend = iota
	// PicturePcColorAdd is CPicture's colour-add contract.
	PicturePcColorAdd
	// PicturePcTranslucent is CPicture's translucent contract.
	PicturePcTranslucent
)

// PictureStyle carries the optional CPicture parameters. The zero value is
// fully transparent (Opacity 0) unlike the C++ aggregate defaults, so use
// DefaultPictureStyle when no fields are supplied.
type PictureStyle struct {
	Opacity  int
	Add      [3]int
	Alpha    bool
	ColorKey bool
	Additive bool
	Blend    PictureBlend
}

// DefaultPictureStyle matches the C++ default member initializers.
func DefaultPictureStyle() PictureStyle {
	return PictureStyle{Opacity: 100, Alpha: true, Blend: PictureStandard}
}

// PaintTexture draws a texture rectangle unscaled at origin.
func PaintTexture(out *Surface, texture *Texture, source Rect, origin Point, opacity int) {
	picture(out, texture, source, Rect{origin.X, origin.Y, source.Width, source.Height},
		opacity, [3]int{}, true, false, false, PictureStandard)
}

// PaintTextureStyle is the CPicture-style entry point used by masked,
// colour-add and additive asset operations. Colouring only keys out pixels
// when the texture has no alpha mask.
func PaintTextureStyle(out *Surface, texture *Texture, source Rect, origin Point, style PictureStyle) {
	picture(out, texture, source, Rect{origin.X, origin.Y, source.Width, source.Height},
		style.Opacity, style.Add, style.Alpha && texture.HasMask,
		style.Alpha && style.ColorKey, style.Additive, style.Blend)
}

// PaintRectangle fills bounds with a colour at opacity percent.
func PaintRectangle(out *Surface, bounds Rect, color [3]int, opacity int) {
	if opacity <= 0 || bounds.Width <= 0 || bounds.Height <= 0 {
		return
	}
	if bounds.X <= 0 && bounds.Y <= 0 && int64(bounds.X)+int64(bounds.Width) >= int64(out.Width) &&
		int64(bounds.Y)+int64(bounds.Height) >= int64(out.Height) {
		// CTransBoxFill uses floor(percent*256/100) and then truncates /256.
		tintScaled(out, color, minInt(opacity, 100)*256/100, 256, 0)
		return
	}
	solid := Texture{
		CanvasWidth: 1, CanvasHeight: 1,
		Width: 1, Height: 1,
		RGBA: []byte{byte(channel(color[0])), byte(channel(color[1])), byte(channel(color[2])), 255},
	}
	picture(out, &solid, Rect{0, 0, 1, 1}, bounds, opacity, [3]int{}, false, false, false, PicturePcTranslucent)
}

func channel(v int) uint {
	return uint(clampIntRange(v, 0, 255))
}

// tint blends the whole surface toward a colour. The two instantiations in the
// reference differ: layers use scale 255 with rounding 127, while the
// rectangle fill uses scale 256 without rounding.
func tint(out *Surface, value [3]int, alpha int) {
	tintScaled(out, value, alpha, 255, 127)
}

func tintScaled(out *Surface, value [3]int, alpha int, scale, rounding uint) {
	if alpha <= 0 {
		return
	}
	c := [3]uint{channel(value[0]), channel(value[1]), channel(value[2])}
	a := uint(minInt(alpha, int(scale)))
	normalize := func(v uint) byte {
		if scale == 256 {
			return byte(v >> 8)
		}
		return byte(v / scale)
	}
	if c[0] == c[1] && c[1] == c[2] {
		if a == scale {
			for i := range out.RGB {
				out.RGB[i] = byte(c[0])
			}
			return
		}
		inverse := scale - a
		bias := c[0]*a + rounding
		for i, pixel := range out.RGB {
			out.RGB[i] = normalize(uint(pixel)*inverse + bias)
		}
		return
	}
	for i := 0; i+2 < len(out.RGB); i += 3 {
		for j := uint(0); j < 3; j++ {
			out.RGB[i+int(j)] = normalize(uint(out.RGB[i+int(j)])*(scale-a) + c[j]*a + rounding)
		}
	}
}

// copyOpaqueRow drops the alpha byte of four RGBA pixels at a time using the
// little-endian packing of the reference. Rows can be unaligned after clipping.
func copyOpaqueRow(dest, source []byte, count int) {
	for count >= 4 {
		a := binary.LittleEndian.Uint32(source[0:])
		b := binary.LittleEndian.Uint32(source[4:])
		c := binary.LittleEndian.Uint32(source[8:])
		d := binary.LittleEndian.Uint32(source[12:])
		first := (a & 0xffffff) | (b << 24)
		middle := ((b >> 8) & 0xffff) | (c << 16)
		last := ((c >> 16) & 0xff) | (d << 8)
		binary.LittleEndian.PutUint32(dest[0:], first)
		binary.LittleEndian.PutUint32(dest[4:], middle)
		binary.LittleEndian.PutUint32(dest[8:], last)
		source = source[16:]
		dest = dest[12:]
		count -= 4
	}
	for i := 0; i < count; i++ {
		dest[0], dest[1], dest[2] = source[0], source[1], source[2]
		source = source[4:]
		dest = dest[3:]
	}
}

// picture is the single layer painter shared by the layer effects and
// CPicture asset operations. It keeps the reference's clipping order:
// destination clip first, then source/content clip, with integer division
// sampling for scaled draws.
func picture(out *Surface, t *Texture, src, dst Rect, percent int, add [3]int,
	useAlpha, colorKey, additive bool, blend PictureBlend) {
	if percent <= 0 || src.Width <= 0 || src.Height <= 0 || dst.Width <= 0 || dst.Height <= 0 {
		return
	}
	cut := t.Content()
	x0 := maxInt(0, dst.X)
	y0 := maxInt(0, dst.Y)
	x1 := int(min64(int64(out.Width), int64(dst.X)+int64(dst.Width)))
	y1 := int(min64(int64(out.Height), int64(dst.Y)+int64(dst.Height)))
	if x1 <= x0 || y1 <= y0 {
		return
	}
	colorKey = colorKey && !t.HasMask
	if src.Width == dst.Width && src.Height == dst.Height && percent >= 100 && add == [3]int{} &&
		useAlpha && !colorKey && !additive && blend == PictureStandard {
		sx := maxInt(src.X, cut.X)
		sy := maxInt(src.Y, cut.Y)
		ex := min64(int64(src.X)+int64(src.Width), int64(cut.X)+int64(cut.Width))
		ey := min64(int64(src.Y)+int64(src.Height), int64(cut.Y)+int64(cut.Height))
		if ex > int64(sx) && ey > int64(sy) {
			_ = blitTexture(out, t,
				Rect{sx - cut.X, sy - cut.Y, int(ex - int64(sx)), int(ey - int64(sy))},
				Point{dst.X + sx - src.X, dst.Y + sy - src.Y}, BlendSource32Mmx)
		}
		return
	}
	opacity := uint(minInt(100, percent))
	for i := range add {
		add[i] = clampIntRange(add[i], -255, 255)
	}
	paintPixel := func(dstPixel, srcPixel []byte) {
		if colorKey && len(t.RGBA) >= 4 && srcPixel[0] == t.RGBA[0] &&
			srcPixel[1] == t.RGBA[1] && srcPixel[2] == t.RGBA[2] {
			return
		}
		if additive {
			for c := 0; c < 3; c++ {
				dstPixel[c] = byte(minInt(255,
					int(uint(dstPixel[c])+channel(int(srcPixel[c])+add[c])*opacity/100)))
			}
			return
		}
		if blend != PictureStandard {
			p := opacity * 256 / 100
			mask := uint(255)
			if useAlpha {
				mask = uint(srcPixel[3])
			}
			if useAlpha && mask == 0 {
				return
			}
			a, inverse := p, uint(256)-p
			copyPixel := false
			if blend == PicturePcColorAdd && useAlpha {
				if p == 256 {
					a = mask
				} else {
					a = (mask * p) >> 8
				}
				inverse = 255 - a
				copyPixel = a == 255
			} else if blend == PicturePcTranslucent && useAlpha && mask != 255 {
				a = (mask * p) >> 8
				inverse = 255 - a
			}
			for c := 0; c < 3; c++ {
				value := channel(int(srcPixel[c]) + add[c])
				if copyPixel {
					dstPixel[c] = byte(value)
				} else {
					dstPixel[c] = byte((value*a + uint(dstPixel[c])*inverse) >> 8)
				}
			}
			return
		}
		var a uint
		if useAlpha {
			a = (uint(srcPixel[3])*opacity + 50) / 100
		} else {
			a = (255*opacity + 50) / 100
		}
		if a == 0 {
			return
		}
		for c := 0; c < 3; c++ {
			value := channel(int(srcPixel[c]) + add[c])
			if a == 255 {
				dstPixel[c] = byte(value)
			} else {
				dstPixel[c] = byte(((value * a) >> 8) + ((uint(dstPixel[c]) * (256 - a)) >> 8))
			}
		}
	}
	if src.Width == dst.Width && src.Height == dst.Height {
		// Unscaled layers only need the clip calculation once per rectangle.
		sourceX := int64(src.X - dst.X)
		sourceY := int64(src.Y - dst.Y)
		left := max64(sourceX+int64(x0), int64(cut.X))
		top := max64(sourceY+int64(y0), int64(cut.Y))
		right := min64(sourceX+int64(x1), int64(cut.X)+int64(cut.Width))
		bottom := min64(sourceY+int64(y1), int64(cut.Y)+int64(cut.Height))
		if left >= right || top >= bottom {
			return
		}
		destX := int(left - sourceX)
		textureX := int(left - int64(cut.X))
		copyPixels := !useAlpha && opacity == 100 && add == [3]int{} && !colorKey && !additive &&
			blend == PictureStandard
		for y := top; y < bottom; y++ {
			destOff := (int(y-sourceY)*out.Width + destX) * 3
			pixelOff := (int(y-int64(cut.Y))*t.PixelWidth() + textureX) * 4
			dest := out.RGB[destOff:]
			pixel := t.RGBA[pixelOff:]
			if copyPixels {
				copyOpaqueRow(dest, pixel, int(right-left))
			} else {
				for x := left; x < right; x++ {
					paintPixel(dest[:3], pixel[:4])
					pixel = pixel[4:]
					dest = dest[3:]
				}
			}
		}
		return
	}
	for y := y0; y < y1; y++ {
		sy := int64(src.Y) + (int64(y-dst.Y)*int64(src.Height))/int64(dst.Height) - int64(cut.Y)
		if sy < 0 || sy >= int64(cut.Height) {
			continue
		}
		di := (y*out.Width + x0) * 3
		for x := x0; x < x1; x++ {
			sx := int64(src.X) + (int64(x-dst.X)*int64(src.Width))/int64(dst.Width) - int64(cut.X)
			if sx < 0 || sx >= int64(cut.Width) {
				// The reference advances its destination cursor in the loop
				// post-expression even when the sample is skipped.
				di += 3
				continue
			}
			si := (int(sy)*t.PixelWidth() + int(sx)) * 4
			paintPixel(out.RGB[di:di+3], t.RGBA[si:si+4])
			di += 3
		}
	}
}

// shiftScreen scrolls the composed canvas in place, optionally painting the
// exposed edge with a colour. The reference copies the old surface first, so
// the source rows stay stable while the destination moves.
func shiftScreen(out *Surface, dx, dy int, fill [3]int, colorEdges bool) {
	if dx == 0 && dy == 0 {
		return
	}
	old := acquireRGB(len(out.RGB))
	defer releaseRGB(old)
	copy(old, out.RGB)
	if colorEdges {
		tint(out, fill, 255)
	}
	w, h := out.Width, out.Height
	begin := maxInt(0, dx)
	end := minInt(w, w+dx)
	if end <= begin {
		return
	}
	for y := maxInt(0, dy); y < minInt(h, h+dy); y++ {
		src := ((y-dy)*w + (begin - dx)) * 3
		dst := (y*w + begin) * 3
		copy(out.RGB[dst:dst+(end-begin)*3], old[src:src+(end-begin)*3])
	}
}

// box fills a clipped rectangle with a flat colour at percent opacity.
func box(out *Surface, x, y, width, height int, color [3]int, percent int) {
	alpha := clampIntRange(percent, 0, 100) * 256 / 100
	right := min64(int64(out.Width), int64(x)+int64(width))
	bottom := min64(int64(out.Height), int64(y)+int64(height))
	for yy := maxInt(0, y); yy < int(bottom); yy++ {
		for xx := maxInt(0, x); xx < int(right); xx++ {
			i := (yy*out.Width + xx) * 3
			for c := 0; c < 3; c++ {
				out.RGB[i+c] = byte((clampIntRange(color[c], 0, 255)*alpha +
					int(out.RGB[i+c])*(256-alpha)) >> 8)
			}
		}
	}
}

// line draws one anti-aliased-free software line segment at percent opacity.
func line(out *Surface, x0, y0, x1, y1 float32, color [3]int, percent int) {
	if percent <= 0 {
		return
	}
	dx, dy := x1-x0, y1-y0
	extent := float32(math.Max(math.Max(float64(absFloat32(dx)), float64(absFloat32(dy))), 1))
	steps := int(math.Min(float64(extent+1), 100000))
	inverse := 1 / extent
	a := clampIntRange(percent, 0, 100) * 255 / 100
	for i := 0; i < steps; i++ {
		fraction := float32(i) * inverse
		x := int(clampF(float64(x0+dx*fraction+0.5), -100000, 100000))
		y := int(clampF(float64(y0+dy*fraction+0.5), -100000, 100000))
		if x < 0 || y < 0 || x >= out.Width || y >= out.Height {
			continue
		}
		di := (y*out.Width + x) * 3
		for c := 0; c < 3; c++ {
			out.RGB[di+c] = byte((int(out.RGB[di+c])*(255-a) + clampIntRange(color[c], 0, 255)*a) >> 8)
		}
	}
}

func absFloat32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// Ellipse is a centre/radii shape used by the geometry effects and sun flares.
type Ellipse struct {
	X, Y, RX, RY int
}

// Span returns the clipped horizontal extent [left,right) of one row.
func (e Ellipse) Span(row, width int) [2]int {
	distance := int64(row) - int64(e.Y)
	if abs64(distance) > int64(e.RY) {
		return [2]int{}
	}
	normalized := float64(distance) / float64(e.RY)
	radius := int(math.Sqrt(math.Max(0, 1-normalized*normalized))*float64(e.RX) + 0.5)
	bound := func(n int64) int {
		return int(clampInt64(n, 0, int64(width)))
	}
	return [2]int{bound(int64(e.X) - int64(radius)), bound(int64(e.X) + int64(radius) + 1)}
}

func clampInt64(v, low, high int64) int64 {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

// ellipseOverlay paints an ellipse (optionally with an elliptical hole).
// Additive mode adds the raw colour, otherwise the colour is pre-multiplied
// by the opacity gain and source-over blended.
func ellipseOverlay(out *Surface, outer Ellipse, hole *Ellipse, color [3]int, percent int, additive bool) {
	if outer.RX < 1 || outer.RY < 1 || (hole != nil && (hole.RX < 1 || hole.RY < 1)) {
		return
	}
	strength := clampIntRange(percent, 0, 100)
	gain := strength * 256 / 100
	remain := (100 - strength) * 256 / 100
	for i := range color {
		if additive {
			color[i] = int(clampInt64(int64(color[i])*int64(percent)/100, -255, 255))
		} else {
			color[i] = clampIntRange(color[i], 0, 255) * gain
		}
	}
	fill := func(y, start, end int) {
		pixel := (y*out.Width + start) * 3
		for x := start; x < end; x++ {
			for c := 0; c < 3; c++ {
				if additive {
					out.RGB[pixel+c] = byte(clampIntRange(int(out.RGB[pixel+c])+color[c], 0, 255))
				} else {
					out.RGB[pixel+c] = byte((int(out.RGB[pixel+c])*remain + color[c]) >> 8)
				}
			}
			pixel += 3
		}
	}
	top := max64(0, int64(outer.Y)-int64(outer.RY))
	bottom := min64(int64(out.Height), int64(outer.Y)+int64(outer.RY)+1)
	for row := top; row < bottom; row++ {
		y := int(row)
		span := outer.Span(y, out.Width)
		if hole != nil {
			inner := hole.Span(y, out.Width)
			fill(y, span[0], minInt(inner[0], span[1]))
			fill(y, maxInt(inner[1], span[0]), span[1])
		} else {
			fill(y, span[0], span[1])
		}
	}
}

// screenAdd adds a colour to a horizontal band of the canvas.
func screenAdd(out *Surface, add [3]int, top, height int) {
	for y := maxInt(0, top); y < minInt(out.Height, top+height); y++ {
		for x := 0; x < out.Width; x++ {
			at := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				out.RGB[at+c] = byte(clampInt64(int64(out.RGB[at+c])+int64(add[c]), 0, 255))
			}
		}
	}
}

// screenGrey desaturates the whole canvas toward luma (optionally sepia).
func screenGrey(out *Surface, weight int, sepia *[3]int) {
	for i := 0; i+2 < len(out.RGB); i += 3 {
		y := (int(out.RGB[i])*76 + int(out.RGB[i+1])*150 + int(out.RGB[i+2])*29) >> 8
		for j := 0; j < 3; j++ {
			target := y
			if sepia != nil {
				target = (y * clampIntRange(sepia[j], 0, 255)) >> 8
			}
			out.RGB[i+j] = byte((int(out.RGB[i+j])*(256-weight) + target*weight) >> 8)
		}
	}
}

// texel samples a texture in canvas coordinates, honouring the content crop.
// Samples outside the visible region read as transparent black.
func texel(t *Texture, x, y int) [4]int {
	x -= t.ContentX
	y -= t.ContentY
	if x < 0 || y < 0 || x >= t.Width || y >= t.Height {
		return [4]int{}
	}
	i := (y*t.PixelWidth() + x) * 4
	return [4]int{int(t.RGBA[i]), int(t.RGBA[i+1]), int(t.RGBA[i+2]), int(t.RGBA[i+3])}
}

// picturePixels walks a source/destination rectangle pair and hands each
// visible texel pair to fn. The texture stays in its own canvas coordinates,
// so the source rectangle is shifted by content origin exactly like texel.
func picturePixels(out *Surface, texture *Texture, src, dst Rect, fn func(dstPixel, sample []byte)) {
	width := minInt(dst.Width, src.Width)
	height := minInt(dst.Height, src.Height)
	bottom := min64(int64(out.Height), int64(dst.Y)+int64(height))
	right := min64(int64(out.Width), int64(dst.X)+int64(width))
	for y := maxInt(0, dst.Y); y < int(bottom); y++ {
		for x := maxInt(0, dst.X); x < int(right); x++ {
			sx := int64(src.X) + int64(x-dst.X) - int64(texture.ContentX)
			sy := int64(src.Y) + int64(y-dst.Y) - int64(texture.ContentY)
			if sx < 0 || sy < 0 || sx >= int64(texture.Width) || sy >= int64(texture.Height) {
				continue
			}
			si := (int(sy)*texture.PixelWidth() + int(sx)) * 4
			di := (y*out.Width + x) * 3
			fn(out.RGB[di:di+3], texture.RGBA[si:si+4])
		}
	}
}

// characterPixels is picturePixels over a layer's own source rectangle.
func characterPixels(out *Surface, layer *Layer, fn func(dstPixel, sample []byte)) {
	if layer.Texture != nil {
		picturePixels(out, layer.Texture, layer.Source, destination(layer), fn)
	}
}

// normalPicture draws a layer texture, falling back to a colour-key copy when
// the texture has no mask and alpha is requested. The reference only keys
// against the texture's first texel.
func normalPicture(out *Surface, t *Texture, src, dst Rect, alpha bool) {
	if dst.X >= out.Width || dst.Y >= out.Height {
		return
	}
	if !alpha || t.HasMask {
		paint(out, t, src, dst, 100, [3]int{}, alpha)
		return
	}
	key := texel(t, 0, 0)
	right := min64(int64(out.Width), int64(dst.X)+int64(minInt(src.Width, dst.Width)))
	bottom := min64(int64(out.Height), int64(dst.Y)+int64(minInt(src.Height, dst.Height)))
	for y := maxInt(0, dst.Y); y < int(bottom); y++ {
		for x := maxInt(0, dst.X); x < int(right); x++ {
			sx := int64(src.X) + int64(x-dst.X)
			sy := int64(src.Y) + int64(y-dst.Y)
			if sx < 0 || sy < 0 || sx >= int64(t.CanvasWidth) || sy >= int64(t.CanvasHeight) {
				continue
			}
			color := texel(t, int(sx), int(sy))
			if color[0] == key[0] && color[1] == key[1] && color[2] == key[2] {
				continue
			}
			di := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				out.RGB[di+c] = byte(color[c])
			}
		}
	}
}

// paint is the effects-internal painter: picture with no colour key or
// additive flag.
func paint(out *Surface, t *Texture, src, dst Rect, percent int, add [3]int, alpha bool) {
	picture(out, t, src, dst, percent, add, alpha, false, false, PictureStandard)
}

// PaintTextureRect scales a source region in the texture's untrimmed canvas.
// Keeping that coordinate system is necessary for DWQ art with trimmed margins.
func PaintTextureRect(out *Surface, texture *Texture, source, target Rect, opacity int) {
	picture(out, texture, source, target, opacity, [3]int{}, true, false, false, PictureStandard)
}

// PaintTextureTransition blends two equally sized atlas cells in premultiplied
// space before compositing them. Drawing them separately would attenuate the
// first cell twice and make an opaque cursor flicker during a cross-fade.
func PaintTextureTransition(out *Surface, texture *Texture, a, b, target Rect, percent, opacity int) {
	if target.Empty() || opacity <= 0 {
		return
	}
	if percent >= 100 || a == b {
		PaintTextureRect(out, texture, a, target, opacity)
		return
	}
	if percent <= 0 {
		PaintTextureRect(out, texture, b, target, opacity)
		return
	}
	cut := texture.Content()
	pixel := func(r Rect, x, y int) []byte {
		tx, ty := r.X+x*r.Width/target.Width-cut.X, r.Y+y*r.Height/target.Height-cut.Y
		if tx < 0 || ty < 0 || tx >= cut.Width || ty >= cut.Height {
			return nil
		}
		at := (ty*cut.Width + tx) * 4
		return texture.RGBA[at : at+4]
	}
	for y := max(0, -target.Y); y < min(target.Height, out.Height-target.Y); y++ {
		for x := max(0, -target.X); x < min(target.Width, out.Width-target.X); x++ {
			p, q := pixel(a, x, y), pixel(b, x, y)
			weightP, weightQ := 0, 0
			if p != nil {
				weightP = int(p[3]) * percent * opacity / 100
			}
			if q != nil {
				weightQ = int(q[3]) * (100 - percent) * opacity / 100
			}
			at := ((target.Y+y)*out.Width + target.X + x) * 3
			for c := 0; c < 3; c++ {
				value := int(out.RGB[at+c]) * (25500 - weightP - weightQ)
				if weightP != 0 {
					value += int(p[c]) * weightP
				}
				if weightQ != 0 {
					value += int(q[c]) * weightQ
				}
				out.RGB[at+c] = byte((value + 12750) / 25500)
			}
		}
	}
}
