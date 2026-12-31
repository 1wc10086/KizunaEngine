// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"image"
	"math"
)

// ClearButtonFocus hands ownership of focus back to the physical pointer.
func (r *Runtime) ClearButtonFocus() { r.buttonFocus = nil }

type buttonTarget struct {
	object *object
	point  image.Point
}

func (r *Runtime) buttonTargets() []buttonTarget {
	var targets []buttonTarget
	seen := make(map[*object]bool)
	for _, stage := range [...]int{front, next, back} {
		sprites := r.collectStage(nil, stage, buttonHitContext{enabled: true})
		rendered := len(sprites)
		bound := make(map[*object]bool)
		sprites = append(sprites, r.collectFallback(stage)...)
		for i := range sprites {
			s := &sprites[i]
			o := s.obj
			if i < rendered {
				// A child texture can supply its parent's registered hit area.
				o = s.hitOwner
			}
			if !r.buttonEligible(o) || seen[o] {
				continue
			}
			if o.groupNo >= 0 {
				group := r.groupAt(stage, int(o.groupNo))
				if group == nil || !group.started {
					continue
				}
			}
			if i >= rendered && bound[o] {
				continue
			}
			bound[o] = bound[o] || s.pic != nil
			if point, ok := s.buttonTargetPoint(r.bounds); ok {
				targets = append(targets, buttonTarget{o, point})
				seen[o] = true
			}
		}
	}
	return targets
}

func (r *Runtime) MoveButtonFocus(dx, dy int32) (image.Point, bool) {
	targets := r.buttonTargets()
	var current, hovered, first *buttonTarget
	for i := range targets {
		t := &targets[i]
		if t.object == r.buttonFocus {
			current = t
		}
		if t.object.btnHit {
			hovered = t
		}
		if first == nil || t.object.btnNo < first.object.btnNo ||
			t.object.btnNo == first.object.btnNo && (t.point.Y < first.point.Y ||
				t.point.Y == first.point.Y && t.point.X < first.point.X) {
			first = t
		}
	}
	if current == nil {
		current = hovered
	}
	next := first
	if current != nil {
		next = current
		best := int64(math.MaxInt64)
		for i := range targets {
			t := &targets[i]
			if score, ok := directionScore(current.point, t.point, dx, dy); ok && score < best {
				next, best = t, score
			}
		}
	}
	r.buttonFocus = nil
	if next == nil {
		return image.Point{}, false
	}
	// Pointer and keyboard share the same occlusion rules. A target can
	// overlap another button, so focus follows the actual pointer hit.
	hit, ok := r.findButton(int32(next.point.X), int32(next.point.Y))
	if !ok {
		return image.Point{}, false
	}
	for _, t := range targets {
		if t.object == hit.obj {
			r.buttonFocus = hit.obj
			return next.point, true
		}
	}
	return image.Point{}, false
}

// FocusedButtonPoint validates the focus against the current scene. The target
// may have moved or disappeared since the last direction key.
func (r *Runtime) FocusedButtonPoint() (image.Point, bool) {
	focus := r.buttonFocus
	r.ClearButtonFocus()
	if focus != nil {
		for _, target := range r.buttonTargets() {
			if target.object == focus {
				hit, ok := r.findButton(int32(target.point.X), int32(target.point.Y))
				return target.point, ok && hit.obj == focus
			}
		}
	}
	return image.Point{}, false
}

func directionScore(from, to image.Point, dx, dy int32) (int64, bool) {
	x, y := int64(to.X)-int64(from.X), int64(to.Y)-int64(from.Y)
	forward := x*int64(dx) + y*int64(dy)
	cross := x*int64(dy) - y*int64(dx)
	if cross < 0 {
		cross = -cross
	}
	return forward + 2*cross, forward > 0 && cross <= 2*forward
}

func (s *sprite) dstClipContains(x, y int32) bool {
	return image.Pt(int(x), int(y)).In(s.dstClip)
}

func (s *sprite) buttonTargetPoint(bounds image.Rectangle) (image.Point, bool) {
	clip := bounds.Intersect(s.dstClip)
	tryUV := func(u, v float64) (image.Point, bool) {
		x := float64(s.src.Min.X) + float64(s.src.Dx())*u
		y := float64(s.src.Min.Y) + float64(s.src.Dy())*v
		point := image.Pt(int(math.Round(s.ax*x+s.bx*y+s.tx)), int(math.Round(s.ay*x+s.by*y+s.ty)))
		return point, point.In(clip) && s.containsPoint(int32(point.X), int32(point.Y))
	}
	for _, uv := range [...][2]float64{{.5, .5}, {.25, .25}, {.75, .25}, {.25, .75}, {.75, .75}} {
		if point, ok := tryUV(uv[0], uv[1]); ok {
			return point, true
		}
	}
	// The reference samples an 8×8 grid when the usual points land in
	// transparent pixels or outside the destination clip.
	for y := 1; y < 8; y++ {
		for x := 1; x < 8; x++ {
			if point, ok := tryUV(float64(x)/8, float64(y)/8); ok {
				return point, true
			}
		}
	}
	return image.Point{}, false
}
