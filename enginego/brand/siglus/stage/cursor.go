// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"image"
	"math"

	"kizuna/enginego/core"
)

type mouseCursor struct {
	name     string
	frames   []*picture
	current  sprite
	revision uint64
}

func (r *Runtime) cursorFrames(name string) []*picture {
	a, _, err := r.store.loadFrom(name, 0, false, true)
	if err != nil {
		return nil
	}
	frames := make([]*picture, 0, len(a.frames))
	for index := range a.frames {
		p, err := r.store.frame(a, int32(index))
		if err != nil || p.Width != 32 || p.Height != 32 {
			// Siglus rejects the entire cursor when any pattern is invalid.
			return nil
		}
		frames = append(frames, p)
	}
	return frames
}

// SetMouseCursor samples an engine-managed G00 cursor for presentation only.
// Keeping it outside the stage tree excludes it from captures and frozen WIPE
// inputs, and prevents SCREEN.EFFECT/QUAKE from moving it away from its hotspot.
func (r *Runtime) SetMouseCursor(name string, x, y int32, speedMS, elapsedMS int64, visible bool) bool {
	c := &r.cursor
	var next sprite
	if visible && name != "" {
		if c.name != name {
			c.name, c.frames = name, r.cursorFrames(name)
		}
		if len(c.frames) != 0 {
			index := int64(0)
			if speedMS > 0 {
				index = max(0, elapsedMS) / speedMS % int64(len(c.frames))
			}
			p := c.frames[index]
			next = sprite{
				pic: p, ax: 1, by: 1, alpha: 255,
				src: image.Rect(0, 0, p.Width, p.Height), dstClip: r.bounds,
				tx: float64(clampToI32(int64(x) - int64(p.CenterX))),
				ty: float64(clampToI32(int64(y) - int64(p.CenterY))),
			}
		}
	}
	if next.pic != c.current.pic || next.tx != c.current.tx || next.ty != c.current.ty {
		c.revision++
		c.current = next
	}
	return next.pic != nil
}

// HasAnimatedMouseCursor keeps modal player views polling at playback cadence
// while the visible cursor has multiple frames.
func (r *Runtime) HasAnimatedMouseCursor() bool {
	return r.cursor.current.pic != nil && len(r.cursor.frames) > 1
}

func (r *Runtime) appendCursorOp(dl *core.DrawList) {
	cursor := &r.cursor.current
	if cursor.pic == nil || dl.Unsupported != "" || len(dl.Passes) == 0 {
		return
	}
	op, ok := cursor.drawOp(r.bounds, 0)
	if ok {
		// A terminal sorter keeps the game cursor above stage text when
		// the host merges glyph runs and image draw operations.
		op.Order, op.Layer, op.Seq = math.MaxInt32, math.MaxInt32, math.MaxInt32
		screen := &dl.Passes[len(dl.Passes)-1]
		screen.Ops = append(screen.Ops, op)
		r.addTexture(dl, cursor.pic)
	}
}

func (r *Runtime) paintCursor(dst []byte) {
	if r.cursor.current.pic != nil {
		r.cursor.current.blit(dst, r.bounds.Dx())
	}
}
