package session

import (
	"math"

	"kizuna/enginego/brand/systemnnn/render"
	"kizuna/enginego/brand/systemnnn/textlayout"
)

type menuReveal struct {
	wait, frames int
	kind, dx, dy int
	stagger      bool
}

func readSystemMenuReveal(config map[string]string) menuReveal {
	kind := textlayout.Clamp(textlayout.Number(config, "MenuPrintType", 1), 0, 6)
	if kind == 0 {
		return menuReveal{}
	}
	return menuReveal{kind: kind, frames: textlayout.Clamp(textlayout.Number(config, "MenuPrintTime", 0), 0, 1000), stagger: true}
}

func readMenuReveal(config map[string]string) menuReveal {
	n := textlayout.Number
	return menuReveal{
		wait:   textlayout.Clamp(n(config, "menuStartWaitTime", 0), 0, 1000),
		frames: textlayout.Clamp(n(config, "menuStartEffectTime", 0), 0, 1000),
		kind:   textlayout.Clamp(n(config, "menuStartEffectType", 0), 0, 23),
		dx:     textlayout.Clamp(n(config, "menuStartDeltaX", 0), -8192, 8192),
		dy:     textlayout.Clamp(n(config, "menuStartDeltaY", 0), -8192, 8192),
	}
}

func (r menuReveal) ready(frame int) bool { return frame >= r.wait+r.frames }

type revealSample struct {
	area, clip render.Rect
	alpha      int
}

// sample reproduces the original entrance ordering before buttons take input.
// Clip is expressed in destination pixels so sliding and cropping keep the
// same source scaling throughout the animation.
func (r menuReveal) sample(bounds render.Rect, index, count, frame int) revealSample {
	s := revealSample{area: bounds, clip: bounds, alpha: 100}
	if r.ready(frame) {
		return s
	}
	if frame <= r.wait || bounds.Empty() {
		s.alpha = 0
		return s
	}
	progress := float64(frame-r.wait) / float64(max(1, r.frames))
	kind := r.kind / 2
	if r.kind&1 != 0 && !r.stagger && kind < 6 {
		s.alpha = int(math.Round(progress * 100))
	}
	if kind >= 6 || r.stagger {
		delay := 1 / float64(max(1, count)*2+1)
		local := (progress - float64(index)*delay) / (1 - float64(count)*delay)
		local = max(0, min(1, local))
		if local == 0 {
			s.alpha = 0
			return s
		}
		w, h := int(float64(bounds.Width)*local), int(float64(bounds.Height)*local)
		style := kind - 5
		if r.stagger {
			style = r.kind
		}
		switch style {
		case 1:
			s.clip.Height = h
			s.area.Y -= bounds.Height - h
		case 2:
			s.clip.Y += bounds.Height - h
			s.clip.Height = h
			s.area.Y += bounds.Height - h
		case 3:
			s.clip.Width = w
			s.area.X -= bounds.Width - w
		case 4:
			s.clip.X += bounds.Width - w
			s.clip.Width = w
			s.area.X += bounds.Width - w
		case 5:
			s.clip.Y += (bounds.Height - h) / 2
			s.clip.Height = h
		case 6:
			s.clip.X += (bounds.Width - w) / 2
			s.clip.Width = w
		}
		return s
	}
	if kind >= 3 {
		if kind != 4 {
			s.area.Width = int(float64(bounds.Width) * progress)
		}
		if kind != 5 {
			s.area.Height = int(float64(bounds.Height) * progress)
		}
		s.area.X += (bounds.Width - s.area.Width) / 2
		s.area.Y += (bounds.Height - s.area.Height) / 2
	} else {
		angle := 0.0
		if kind != 0 {
			angle = float64(index) / float64(max(1, count))
			if kind == 2 {
				angle += progress
			}
			angle *= math.Pi * 2
		}
		dx, dy := float64(r.dx)*(1-progress), float64(r.dy)*(1-progress)
		s.area.X += int(dx*math.Cos(angle) - dy*math.Sin(angle))
		s.area.Y += int(dx*math.Sin(angle) + dy*math.Cos(angle))
	}
	s.clip = s.area
	return s
}

func (s revealSample) source(rect render.Rect) (render.Rect, render.Rect) {
	if s.area.Empty() || s.clip.Empty() || s.alpha <= 0 {
		return render.Rect{}, render.Rect{}
	}
	left := max(s.clip.X, s.area.X)
	top := max(s.clip.Y, s.area.Y)
	right := min(s.clip.X+s.clip.Width, s.area.X+s.area.Width)
	bottom := min(s.clip.Y+s.clip.Height, s.area.Y+s.area.Height)
	if left >= right || top >= bottom {
		return render.Rect{}, render.Rect{}
	}
	x0 := (left - s.area.X) * rect.Width / s.area.Width
	y0 := (top - s.area.Y) * rect.Height / s.area.Height
	x1 := (right - s.area.X) * rect.Width / s.area.Width
	y1 := (bottom - s.area.Y) * rect.Height / s.area.Height
	return render.Rect{X: rect.X + x0, Y: rect.Y + y0, Width: x1 - x0, Height: y1 - y0},
		render.Rect{X: left, Y: top, Width: right - left, Height: bottom - top}
}
