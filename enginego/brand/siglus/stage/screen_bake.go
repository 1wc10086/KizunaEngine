// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"image"
	"math"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/core"
)

type screenBakeKey struct {
	sprite sprite
	sourceRevision, maskRevision uint32
}

// projectScreenSprite converts only the affected rectangle into a texture.
// A transformed screen-space mask then keeps the rest of the frame in the
// GPU draw list, including its original text ordering and blend operators.
func (r *Runtime) projectScreenSprite(s sprite) (sprite, bool) {
	key := screenBakeKey{sprite: s, sourceRevision: s.pic.rev}
	key.sprite.hitOwner, key.sprite.obj = nil, nil
	key.sprite.seq, key.sprite.order, key.sprite.layer = 0, 0, 0
	key.sprite.wipeOrder, key.sprite.wipeLayer = 0, 0
	key.sprite.stage, key.sprite.objIndex = 0, 0
	if s.maskPic != nil {
		key.maskRevision = s.maskPic.rev
	}
	left, top, right, bottom := s.pixelBounds()
	rect := image.Rect(left, top, right, bottom)
	det := s.ax*s.by-s.ay*s.bx
	if rect.Empty() || det == 0 {
		return sprite{}, false
	}
	p := r.screenBakes[key]
	if p == nil {
		pixels := make([]byte, rect.Dx()*rect.Dy()*4)
		dx, dy, ex, ey := s.by/det, -s.ay/det, -s.bx/det, s.ax/det
		effects := s.hasEffects()
		for y := top; y < bottom; y++ {
			screenX, screenY := float64(left)+0.5-s.tx, float64(y)+0.5-s.ty
			sx, sy := dx*screenX+ex*screenY, dy*screenX+ey*screenY
			for x := left; x < right; x++ {
				if sx >= float64(s.src.Min.X) && sx < float64(s.src.Max.X) &&
					sy >= float64(s.src.Min.Y) && sy < float64(s.src.Max.Y) {
					i := (int(sy)*s.pic.Width+int(sx))*4
					j := ((y-top)*rect.Dx()+x-left)*4
					s.projectScreenPixel(pixels[j:j+4], s.pic.Pixels[i:i+4], x, y, effects)
				}
				sx, sy = sx+dx, sy+dy
			}
		}
		p = r.store.newPicture(format.G00Frame{
			Width: rect.Dx(), Height: rect.Dy(),
			OriginalWidth: rect.Dx(), OriginalHeight: rect.Dy(), Pixels: pixels,
		})
		// Bound retained derived pixels independently of the asset cache.
		const cacheBytes = 24 << 20
		if r.screenBakeBytes+len(pixels) > cacheBytes {
			clear(r.screenBakes)
			r.screenBakeBytes = 0
		}
		if len(pixels) <= cacheBytes {
			if r.screenBakes == nil {
				r.screenBakes = make(map[screenBakeKey]*picture)
			}
			r.screenBakes[key] = p
			r.screenBakeBytes += len(pixels)
		}
	}
	s.pic, s.maskPic = p, nil
	s.src, s.dstClip = image.Rect(0, 0, rect.Dx(), rect.Dy()), r.bounds
	s.ax, s.ay, s.bx, s.by = 1, 0, 0, 1
	s.tx, s.ty, s.alpha = float64(left), float64(top), 255
	s.mono, s.reverse, s.bright, s.dark, s.colorRate = 0, 0, 0, 0, 0
	s.colorAdd = [3]int32{}
	s.opaque, s.alphaTest, s.obj = false, false, nil
	return s, true
}

func (s *sprite) projectScreenPixel(dst, src []byte, x, y int, effects bool) {
	var masked [4]byte
	if m := s.maskPic; m != nil {
		mx := int(math.Floor(float64(x)+0.5-float64(s.maskOffX)+float64(m.CenterX)))
		my := int(math.Floor(float64(y)+0.5-float64(s.maskOffY)+float64(m.CenterY)))
		mx, my = min(max(mx, 0), m.Width-1), min(max(my, 0), m.Height-1)
		i := (my*m.Width+mx)*4
		for c := range masked {
			masked[c] = byte(uint32(src[c])*uint32(m.Pixels[i+c])/255)
		}
		src = masked[:]
	}
	a := int32(src[3])*s.alpha/255
	if s.alphaTest && a == 0 {
		return
	}
	if s.opaque {
		s.writeOpaque(dst, src, effects)
		dst[3] = 255
		return
	}
	if a == 0 {
		return
	}
	lum := (int32(src[2])*2989+int32(src[1])*5886+int32(src[0])*1145)/10000
	for c := 0; c < 3; c++ {
		dst[c] = byte(s.effectChannel(src, c, lum, effects))
	}
	dst[3] = byte(a)
}

func (r *Runtime) projectDrawSprite(s sprite, caps core.DrawListCapabilities) (core.DrawOp, *picture, bool) {
	if caps&core.DrawListSiglusBlend != 0 && (s.maskPic != nil || s.opaque || s.hasEffects()) {
		var ok bool
		s, ok = r.projectScreenSprite(s)
		if !ok {
			return core.DrawOp{}, nil, true
		}
	}
	op, ok := s.drawOp(r.bounds, caps)
	if ok && s.blend == 2 {
		op.Blend = core.DrawBlendSiglusSubtract
	}
	return op, s.pic, ok
}
