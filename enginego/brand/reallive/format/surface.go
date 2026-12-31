package format

// Software RGBA compositor: the pixel operations behind RealLive's grp/rec
// functions. Colour is straight (not premultiplied); the alpha channel is
// the mask that Mask operations respect.

import "math"

// Blend selects how source pixels are combined with the destination.
type Blend int

const (
	// BlendCopy replaces the destination, blended by opacity.
	BlendCopy Blend = iota
	// BlendMask alpha-blends using the source mask.
	BlendMask
	BlendAdd
	// BlendSub subtracts the inverted source (grpSub).
	BlendSub
	BlendMaskAdd
	BlendMaskSub
	BlendAnd
	BlendOr
)

// UsesMask reports whether the blend mode reads the source alpha channel.
func (b Blend) UsesMask() bool {
	switch b {
	case BlendMask, BlendMaskAdd, BlendMaskSub:
		return true
	}
	return false
}

// ExternalMask is an external mask applied during a blit (WithMask,
// InvMask). Mask pixels are greyscale: the level is stored in every channel.
type ExternalMask struct {
	Mask      *Surface
	Invert    bool
	OffsetX   int32
	OffsetY   int32
	Levels    int32
	Threshold int32
}

// level samples the mask at destination (x, y), tiling it over the target.
func (m *ExternalMask) level(x, y int32) uint32 {
	mx := x + m.OffsetX
	my := y + m.OffsetY
	value := int32(255)
	if m.Mask != nil && m.Mask.Width > 0 && m.Mask.Height > 0 {
		mx = remEuclid(mx, int32(m.Mask.Width))
		my = remEuclid(my, int32(m.Mask.Height))
		value = int32(m.Mask.Pixel(mx, my)[0])
	}
	if m.Invert {
		value = 255 - value
	}
	if m.Levels > 1 {
		step := 255.0 / float64(m.Levels-1)
		value = int32(math.Round(float64(value)/step) * step)
	}
	if m.Threshold != 0 {
		value = value * m.Threshold / 256
	}
	return uint32(clampI32(value, 0, 255))
}

// Surface is an RGBA bitmap: 4 bytes per pixel, row-major, R,G,B,A.
type Surface struct {
	Width  int
	Height int
	Pixels []byte
}

// NewSurface returns a black, fully opaque surface.
func NewSurface(width, height int) *Surface {
	if width < 0 {
		width = 0
	}
	if height < 0 {
		height = 0
	}
	s := &Surface{Width: width, Height: height, Pixels: make([]byte, width*height*4)}
	for i := 3; i < len(s.Pixels); i += 4 {
		s.Pixels[i] = 255
	}
	return s
}

// FromImage wraps (a copy of) an decoded image's pixels.
func FromImage(im Image) *Surface {
	return &Surface{
		Width:  im.Width,
		Height: im.Height,
		Pixels: append([]byte(nil), im.Pixels...),
	}
}

// Rect is the surface bounds.
func (s *Surface) Rect() Rect {
	return NewRect(0, 0, int32(s.Width), int32(s.Height))
}

// Pixel returns the RGBA value at (x, y), or transparent black outside.
func (s *Surface) Pixel(x, y int32) [4]byte {
	if x < 0 || y < 0 || x >= int32(s.Width) || y >= int32(s.Height) {
		return [4]byte{}
	}
	at := s.at(x, y)
	return [4]byte{s.Pixels[at], s.Pixels[at+1], s.Pixels[at+2], s.Pixels[at+3]}
}

func (s *Surface) at(x, y int32) int {
	return (int(y)*s.Width + int(x)) * 4
}

// Fill paints rect with colour, blending the RGB channels by opacity. A
// full-opacity fill also writes the colour's alpha channel.
func (s *Surface) Fill(rect Rect, colour [4]byte, opacity uint8) {
	rect = rect.Intersect(s.Rect())
	alpha := uint32(opacity)
	for y := rect.Y; y < rect.Bottom(); y++ {
		for x := rect.X; x < rect.Right(); x++ {
			at := s.at(x, y)
			if alpha == 255 {
				copy(s.Pixels[at:at+4], colour[:])
				continue
			}
			for c := 0; c < 3; c++ {
				s.Pixels[at+c] = lerp(s.Pixels[at+c], colour[c], alpha)
			}
		}
	}
}

// Outline draws a one-pixel outline (grpOutline).
func (s *Surface) Outline(rect Rect, colour [4]byte, opacity uint8) {
	if rect.Empty() {
		return
	}
	s.Fill(NewRect(rect.X, rect.Y, rect.W, 1), colour, opacity)
	s.Fill(NewRect(rect.X, rect.Bottom()-1, rect.W, 1), colour, opacity)
	s.Fill(NewRect(rect.X, rect.Y+1, 1, rect.H-2), colour, opacity)
	s.Fill(NewRect(rect.Right()-1, rect.Y+1, 1, rect.H-2), colour, opacity)
}

// mapPixels applies f to the RGB channels of every pixel in rect, blending
// the result by opacity. Alpha is left untouched.
func (s *Surface) mapPixels(rect Rect, opacity uint8, f func([3]byte) [3]byte) {
	rect = rect.Intersect(s.Rect())
	alpha := uint32(opacity)
	for y := rect.Y; y < rect.Bottom(); y++ {
		for x := rect.X; x < rect.Right(); x++ {
			at := s.at(x, y)
			old := [3]byte{s.Pixels[at], s.Pixels[at+1], s.Pixels[at+2]}
			next := f(old)
			for c := 0; c < 3; c++ {
				s.Pixels[at+c] = lerp(old[c], next[c], alpha)
			}
		}
	}
}

// Invert inverts the RGB channels of rect.
func (s *Surface) Invert(rect Rect, opacity uint8) {
	s.mapPixels(rect, opacity, func(p [3]byte) [3]byte {
		return [3]byte{255 - p[0], 255 - p[1], 255 - p[2]}
	})
}

// Mono converts rect to greyscale using the engine's luma weights.
func (s *Surface) Mono(rect Rect, opacity uint8) {
	s.mapPixels(rect, opacity, func(p [3]byte) [3]byte {
		grey := byte((uint32(p[0])*77 + uint32(p[1])*151 + uint32(p[2])*28) >> 8)
		return [3]byte{grey, grey, grey}
	})
}

// Colour applies grpColour/grpLight: positive components screen, negative
// ones multiply.
func (s *Surface) Colour(rect Rect, rgb [3]int32, opacity uint8) {
	s.mapPixels(rect, opacity, func(p [3]byte) [3]byte {
		return ApplyTint(p, rgb)
	})
}

// Blit copies srcRect of src to (dx, dy), combining with blend and an
// optional external mask.
func (s *Surface) Blit(src *Surface, srcRect Rect, dx, dy int32, opacity uint8, blend Blend, mask *ExternalMask) {
	// Clip against both surfaces, shifting the destination when the
	// source rectangle starts outside src.
	requested := srcRect
	srcRect = srcRect.Intersect(src.Rect())
	dx += srcRect.X - requested.X
	dy += srcRect.Y - requested.Y
	if dx < 0 {
		srcRect.X -= dx
		srcRect.W += dx
		dx = 0
	}
	if dy < 0 {
		srcRect.Y -= dy
		srcRect.H += dy
		dy = 0
	}
	srcRect.W = min(srcRect.W, int32(s.Width)-dx)
	srcRect.H = min(srcRect.H, int32(s.Height)-dy)
	if srcRect.Empty() || opacity == 0 {
		return
	}
	op := uint32(opacity)
	for row := int32(0); row < srcRect.H; row++ {
		sy := srcRect.Y + row
		ty := dy + row
		for column := int32(0); column < srcRect.W; column++ {
			sx := srcRect.X + column
			tx := dx + column
			p := src.Pixel(sx, sy)
			alpha := op
			if blend.UsesMask() {
				alpha = alpha * uint32(p[3]) / 255
			}
			if mask != nil {
				alpha = alpha * mask.level(tx, ty) / 255
			}
			if alpha == 0 {
				continue
			}
			at := s.at(tx, ty)
			combine(s.Pixels[at:at+4], p, alpha, blend, op)
		}
	}
}

// SwapWith exchanges srcRect of other with the same-sized area at (dx, dy).
func (s *Surface) SwapWith(other *Surface, srcRect Rect, dx, dy int32) {
	for row := int32(0); row < srcRect.H; row++ {
		for column := int32(0); column < srcRect.W; column++ {
			sx, sy := srcRect.X+column, srcRect.Y+row
			tx, ty := dx+column, dy+row
			if !other.Rect().Contains(sx, sy) || !s.Rect().Contains(tx, ty) {
				continue
			}
			a := other.at(sx, sy)
			b := s.at(tx, ty)
			for c := 0; c < 4; c++ {
				other.Pixels[a+c], s.Pixels[b+c] = s.Pixels[b+c], other.Pixels[a+c]
			}
		}
	}
}

// StretchBlit scales srcRect of src into dstRect (bilinear).
func (s *Surface) StretchBlit(src *Surface, srcRect, dstRect Rect, opacity uint8, blend Blend) {
	if srcRect.Empty() || dstRect.Empty() {
		return
	}
	clip := dstRect.Intersect(s.Rect())
	sxScale := float64(srcRect.W) / float64(dstRect.W)
	syScale := float64(srcRect.H) / float64(dstRect.H)
	op := uint32(opacity)
	for ty := clip.Y; ty < clip.Bottom(); ty++ {
		for tx := clip.X; tx < clip.Right(); tx++ {
			fx := float64(srcRect.X) + (float64(tx-dstRect.X)+0.5)*sxScale - 0.5
			fy := float64(srcRect.Y) + (float64(ty-dstRect.Y)+0.5)*syScale - 0.5
			p := sampleBilinear(src, fx, fy, srcRect)
			alpha := op
			if blend.UsesMask() {
				alpha = alpha * uint32(p[3]) / 255
			}
			if alpha == 0 {
				continue
			}
			at := s.at(tx, ty)
			combine(s.Pixels[at:at+4], p, alpha, blend, op)
		}
	}
}

// RotateBlit is grpRotate: scales srcRect by scale (percent), rotates it
// clockwise by angleTenths (tenths of a degree) around origin (source
// coordinates) and places that point at dest, clipped to clip.
func (s *Surface) RotateBlit(src *Surface, srcRect Rect, origin, dest [2]float64, clip Rect, angleTenths int32, scale [2]float64, opacity uint8, blend Blend) {
	t := NewTransform(origin, dest, float64(angleTenths)/10.0, [2]float64{scale[0] / 100.0, scale[1] / 100.0})
	s.DrawTransformed(src, srcRect, t, clip, opacity, blend, nil)
}

// Transform draws srcRect through t without a tint.
func (s *Surface) Transform(src *Surface, srcRect Rect, t Transform, clip Rect, opacity uint8, blend Blend) {
	s.DrawTransformed(src, srcRect, t, clip, opacity, blend, nil)
}

// DrawTransformed draws srcRect of src through an affine transform; tint
// optionally post-processes each source pixel.
func (s *Surface) DrawTransformed(src *Surface, srcRect Rect, t Transform, clip Rect, opacity uint8, blend Blend, tint func([4]byte) [4]byte) {
	srcRect = srcRect.Intersect(src.Rect())
	if srcRect.Empty() || opacity == 0 {
		return
	}
	bounds := t.Bounds(srcRect).Intersect(clip).Intersect(s.Rect())
	op := uint32(opacity)
	identity := t.IsTranslation()
	for ty := bounds.Y; ty < bounds.Bottom(); ty++ {
		for tx := bounds.X; tx < bounds.Right(); tx++ {
			fx, fy := t.Inverse(float64(tx)+0.5, float64(ty)+0.5)
			var p [4]byte
			if identity {
				sx, sy := int32(math.Floor(fx)), int32(math.Floor(fy))
				if !srcRect.Contains(sx, sy) {
					continue
				}
				p = src.Pixel(sx, sy)
			} else {
				if fx < float64(srcRect.X)-0.5 || fy < float64(srcRect.Y)-0.5 ||
					fx > float64(srcRect.Right())+0.5 || fy > float64(srcRect.Bottom())+0.5 {
					continue
				}
				p = sampleBilinear(src, fx-0.5, fy-0.5, srcRect)
			}
			if tint != nil {
				p = tint(p)
			}
			alpha := op
			if blend.UsesMask() {
				alpha = alpha * uint32(p[3]) / 255
			}
			if alpha == 0 {
				continue
			}
			at := s.at(tx, ty)
			combine(s.Pixels[at:at+4], p, alpha, blend, op)
		}
	}
}

// Crop returns the pixels of rect as a new surface.
func (s *Surface) Crop(rect Rect) *Surface {
	out := NewSurface(int(max(rect.W, 0)), int(max(rect.H, 0)))
	out.Blit(s, rect, 0, 0, 255, BlendCopy, nil)
	return out
}

// ApplyTint screens for positive components and multiplies for negative
// ones.
func ApplyTint(p [3]byte, rgb [3]int32) [3]byte {
	out := p
	for c := 0; c < 3; c++ {
		v := clampI32(rgb[c], -255, 255)
		x := int32(p[c])
		if v >= 0 {
			out[c] = byte(255 - (255-x)*(255-v)/255)
		} else {
			out[c] = byte(x * (255 + v) / 255)
		}
	}
	return out
}

// combine merges source s into destination d. alpha is the effective
// per-pixel opacity (opacity scaled by mask channels).
func combine(d []byte, s [4]byte, alpha uint32, blend Blend, opacity uint32) {
	switch blend {
	case BlendCopy:
		if alpha == 255 {
			copy(d, s[:])
		} else {
			for c := 0; c < 3; c++ {
				d[c] = lerp(d[c], s[c], alpha)
			}
			// Copy fades the destination alpha by the command opacity, not
			// the per-pixel alpha.
			d[3] = lerp(d[3], s[3], opacity)
		}
	case BlendMask:
		for c := 0; c < 3; c++ {
			d[c] = lerp(d[c], s[c], alpha)
		}
		d[3] = byte(min(uint32(d[3])+(255-uint32(d[3]))*alpha/255, 255))
	case BlendAdd, BlendMaskAdd:
		for c := 0; c < 3; c++ {
			d[c] = byte(min(uint32(d[c])+uint32(s[c])*alpha/255, 255))
		}
	case BlendSub, BlendMaskSub:
		for c := 0; c < 3; c++ {
			inverted := 255 - uint32(s[c])
			d[c] = byte(max(int32(d[c])-int32(inverted*alpha/255), 0))
		}
	case BlendAnd:
		for c := 0; c < 3; c++ {
			d[c] = lerp(d[c], d[c]&s[c], alpha)
		}
	case BlendOr:
		for c := 0; c < 3; c++ {
			d[c] = lerp(d[c], d[c]|s[c], alpha)
		}
	}
}

// lerp interpolates dst toward src by alpha/255 with rounding.
func lerp(dst, src byte, alpha uint32) byte {
	return byte((uint32(dst)*(255-alpha) + uint32(src)*alpha + 127) / 255)
}

// sampleBilinear samples src at (fx, fy) clamped to bounds, interpolating
// premultiplied values so transparent edges do not bleed colour.
func sampleBilinear(src *Surface, fx, fy float64, bounds Rect) [4]byte {
	if bounds.Empty() {
		return [4]byte{}
	}
	x0 := math.Floor(fx)
	y0 := math.Floor(fy)
	tx := fx - x0
	ty := fy - y0
	xi0, yi0 := int32(x0), int32(y0)
	clampX := func(x int32) int32 { return clampI32(x, bounds.X, bounds.Right()-1) }
	clampY := func(y int32) int32 { return clampI32(y, bounds.Y, bounds.Bottom()-1) }
	pixels := [4][4]byte{
		src.Pixel(clampX(xi0), clampY(yi0)),
		src.Pixel(clampX(xi0+1), clampY(yi0)),
		src.Pixel(clampX(xi0), clampY(yi0+1)),
		src.Pixel(clampX(xi0+1), clampY(yi0+1)),
	}
	weights := [4]float64{
		(1 - tx) * (1 - ty),
		tx * (1 - ty),
		(1 - tx) * ty,
		tx * ty,
	}
	var alpha float64
	for i, p := range pixels {
		alpha += float64(p[3]) * weights[i]
	}
	var out [4]byte
	for c := 0; c < 3; c++ {
		var premultiplied float64
		for i, p := range pixels {
			premultiplied += float64(p[c]) * float64(p[3]) * weights[i]
		}
		if alpha > 0 {
			out[c] = byte(math.Round(clampF(premultiplied/alpha, 0, 255)))
		}
	}
	out[3] = byte(math.Round(clampF(alpha, 0, 255)))
	return out
}

// Transform is an affine map from source to destination coordinates:
// translate the origin to 0, scale, rotate clockwise, translate to dest.
type Transform struct {
	origin [2]float64
	dest   [2]float64
	cos    float64
	sin    float64
	scale  [2]float64
}

// NewTransform builds an affine transform rotating by degrees and scaling
// around origin, whose image lands at dest.
func NewTransform(origin, dest [2]float64, degrees float64, scale [2]float64) Transform {
	radians := degrees * math.Pi / 180
	return Transform{
		origin: origin,
		dest:   dest,
		cos:    math.Cos(radians),
		sin:    math.Sin(radians),
		scale:  scale,
	}
}

// TranslationTransform is a pure translation.
func TranslationTransform(dx, dy float64) Transform {
	return NewTransform([2]float64{}, [2]float64{dx, dy}, 0, [2]float64{1, 1})
}

// IsTranslation reports whether the transform only moves pixels, which
// lets the rasteriser skip bilinear sampling.
func (t Transform) IsTranslation() bool {
	return t.sin == 0 && t.cos == 1 && t.scale == [2]float64{1, 1}
}

// Forward maps source coordinates to destination coordinates.
func (t Transform) Forward(x, y float64) (float64, float64) {
	x = (x - t.origin[0]) * t.scale[0]
	y = (y - t.origin[1]) * t.scale[1]
	return x*t.cos - y*t.sin + t.dest[0], x*t.sin + y*t.cos + t.dest[1]
}

// Inverse maps destination coordinates back to source coordinates.
func (t Transform) Inverse(x, y float64) (float64, float64) {
	x -= t.dest[0]
	y -= t.dest[1]
	rx := x*t.cos + y*t.sin
	ry := -x*t.sin + y*t.cos
	sx := math.Inf(1)
	if t.scale[0] != 0 {
		sx = rx / t.scale[0]
	}
	sy := math.Inf(1)
	if t.scale[1] != 0 {
		sy = ry / t.scale[1]
	}
	return sx + t.origin[0], sy + t.origin[1]
}

// Bounds is the destination bounding box of rect.
func (t Transform) Bounds(rect Rect) Rect {
	corners := [4][2]float64{
		{float64(rect.X), float64(rect.Y)},
		{float64(rect.Right()), float64(rect.Y)},
		{float64(rect.X), float64(rect.Bottom())},
		{float64(rect.Right()), float64(rect.Bottom())},
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, corner := range corners {
		x, y := t.Forward(corner[0], corner[1])
		minX, minY = math.Min(minX, x), math.Min(minY, y)
		maxX, maxY = math.Max(maxX, x), math.Max(maxY, y)
	}
	if math.IsInf(minX, 0) || math.IsInf(maxX, 0) || math.IsNaN(minX) || math.IsNaN(maxX) {
		return Rect{}
	}
	x := floatToI32(math.Floor(minX))
	y := floatToI32(math.Floor(minY))
	return NewRect(x, y, floatToI32(math.Ceil(maxX))-x, floatToI32(math.Ceil(maxY))-y)
}

// remEuclid is the non-negative remainder, like Rust's rem_euclid.
func remEuclid(a, b int32) int32 {
	r := a % b
	if r < 0 {
		r += b
	}
	return r
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func floatToI32(v float64) int32 {
	const (
		minInt32 = -1 << 31
		maxInt32 = 1<<31 - 1
	)
	if v <= minInt32 {
		return minInt32
	}
	if v >= maxInt32 {
		return maxInt32
	}
	return int32(v)
}
