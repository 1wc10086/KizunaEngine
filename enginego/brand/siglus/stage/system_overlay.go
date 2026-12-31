// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"image"
	"math"
	"slices"

	"kizuna/enginego/core"
)

const (
	SystemOverlaySeq       = math.MaxInt32 - 1
	SystemOverlayTextLayer = 1
)

// SetSystemOverlay installs screen-space artwork outside the script object
// tree. The filter and frame must survive wipes without entering save captures.
func (r *Runtime) SetSystemOverlay(bounds image.Rectangle, filter uint32, frame string) {
	r.SetHistoryOverlay(bounds, bounds, filter, 0xff000000, "", frame)
}

func (r *Runtime) SetHistoryOverlay(bounds, filterBounds image.Rectangle, filter, config uint32, filterFile, frame string) {
	if len(r.systemOverlay) == 0 && len(r.systemOverlayItems) == 0 && bounds.Empty() {
		return
	}
	r.systemOverlay = nil
	r.systemOverlayItems = nil
	if !bounds.Intersect(r.bounds).Empty() {
		rgb := [3]int32{int32(config>>16 & 255), int32(config>>8 & 255), int32(config & 255)}
		alpha := int32(config >> 24)
		if p := r.LoadSystemOverlayImage(filterFile, 0).picture; p != nil {
			p = r.bakePicture(p, -1, spriteEffects{colorAdd: rgb})
			r.systemOverlay = append(r.systemOverlay, makeSystemOverlaySprite(p, bounds.Min, r.bounds, alpha))
		} else if filter>>24 != 0 && !filterBounds.Empty() {
			for i, shift := range [...]uint{16, 8, 0} {
				color := min(255, int32(filter>>shift & 255)+rgb[i])
				filter = filter & ^(255<<shift) | uint32(color)<<shift
			}
			r.systemOverlay = append(r.systemOverlay, sprite{
				pic: r.solidPicture(int32(filter)), alpha: alpha,
				ax: float64(filterBounds.Dx()), by: float64(filterBounds.Dy()),
				tx: float64(filterBounds.Min.X), ty: float64(filterBounds.Min.Y),
				src: image.Rect(0, 0, 1, 1), dstClip: r.bounds,
			})
		}
		if p := r.LoadSystemOverlayImage(frame, 0).picture; p != nil {
			r.systemOverlay = append(r.systemOverlay, makeSystemOverlaySprite(p, bounds.Min, r.bounds, 255))
		}
	}
	r.revision++
}

func makeSystemOverlaySprite(p *picture, at image.Point, clip image.Rectangle, alpha int32) sprite {
	return sprite{
		pic: p, alpha: alpha, ax: 1, by: 1,
		tx: float64(at.X-int(p.CenterX)), ty: float64(at.Y-int(p.CenterY)),
		src: image.Rect(0, 0, p.Width, p.Height), dstClip: clip,
	}
}

// SystemOverlayImage holds a resolved G00 pattern so scrolling does not
// revisit the filesystem or decode the same icon for every visible row.
type SystemOverlayImage struct {
	picture *picture
}

func (r *Runtime) LoadSystemOverlayImage(name string, pattern int32) SystemOverlayImage {
	if name == "" {
		return SystemOverlayImage{}
	}
	_, p, err := r.store.load(name, pattern)
	if err != nil {
		return SystemOverlayImage{}
	}
	return SystemOverlayImage{picture: p}
}

type SystemOverlayItem struct {
	Image    SystemOverlayImage
	Position image.Point
	Clip     image.Rectangle
}

func (i SystemOverlayItem) Bounds() image.Rectangle {
	p := i.Image.picture
	if p == nil {
		return image.Rectangle{}
	}
	at := i.Position.Sub(image.Pt(int(p.CenterX), int(p.CenterY)))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(p.Width, p.Height))}
}

func (r *Runtime) SetSystemOverlayItems(items []SystemOverlayItem) {
	if slices.Equal(r.systemOverlayItems, items) {
		return
	}
	r.systemOverlayItems = append(r.systemOverlayItems[:0], items...)
	r.revision++
}

func (r *Runtime) systemOverlaySprites(visit func(sprite)) {
	for _, item := range r.systemOverlay {
		visit(item)
	}
	for _, item := range r.systemOverlayItems {
		bounds := item.Bounds()
		clip := item.Clip.Intersect(r.bounds)
		if bounds.Empty() || clip.Empty() {
			continue
		}
		visit(sprite{
			pic: item.Image.picture, alpha: 255, ax: 1, by: 1,
			tx: float64(bounds.Min.X), ty: float64(bounds.Min.Y),
			src: image.Rect(0, 0, bounds.Dx(), bounds.Dy()), dstClip: clip,
		})
	}
}

func (r *Runtime) appendSystemOverlay(dl *core.DrawList, caps core.DrawListCapabilities) {
	if dl.Unsupported != "" || len(dl.Passes) == 0 {
		return
	}
	screen := &dl.Passes[len(dl.Passes)-1]
	r.systemOverlaySprites(func(item sprite) {
		if op, ok := item.drawOp(r.bounds, caps); ok {
			op.Order, op.Seq = math.MaxInt32-1, SystemOverlaySeq
			screen.Ops = append(screen.Ops, op)
			if op.Kind == core.OpKindLayer {
				r.addTexture(dl, item.pic)
			}
		}
	})
}

func (r *Runtime) paintSystemOverlay(dst []byte) {
	r.systemOverlaySprites(func(item sprite) {
		item.blit(dst, r.bounds.Dx())
	})
}
