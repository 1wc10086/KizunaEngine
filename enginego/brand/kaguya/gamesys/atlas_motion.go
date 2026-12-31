package gamesys

import (
	"image"
	"time"
)

// CFpsTimer defaults to 60 Hz. Dx9SpriteNode::vfunc_6 (KA-0083,
// 0x45ea80) displays the new cel before counting down the extra holds.
// A zero therefore lasts one update, and five lasts six updates.
func atlasHold(ticks int) time.Duration {
	return (time.Duration(min(60000, max(0, ticks))) + 1) * (time.Second / 60)
}

// Sample from the original start so late ticks do not slow the loop.
func sampleAtlas(frames []tile, start *time.Time, now time.Time) (tile, time.Time) {
	if start.IsZero() || now.Before(*start) {
		*start = now
	}
	var period time.Duration
	for _, f := range frames {
		period += atlasHold(f.ticks)
	}
	pos := now.Sub(*start) % period
	for _, f := range frames {
		pos -= atlasHold(f.ticks)
		if pos < 0 {
			return f, now.Add(-pos)
		}
	}
	return frames[0], now.Add(atlasHold(0))
}

// The origin belongs to the complete animation. KA-0073 moves from x=0
// through x=39, so classifying each frame separately loses the last two.
func cursorOrigin(product string, first tile) image.Point {
	switch product {
	case "KA-0073":
		return image.Pt(826, 524)
	case "KA-0081", "KA-0085":
		return image.Pt(824, 526)
	}
	if first.x < 32 && first.y < 32 {
		return image.Pt(867, 529)
	}
	return image.Point{}
}

// Each bit corresponds to the local chapter counter. The flags live in
// CMapView's chapter records (0x5d35d4 and 0x6a3b10). Script suffixes
// disagree with those flags in both editions.
func (s *Session) eventMask() uint8 {
	m := &s.routeMap
	if len(m.hearts) == 0 || len(m.routes) != 4 {
		return 0
	}
	var chapters [4]uint8
	switch s.progress.product {
	case "KA-065":
		chapters = [4]uint8{2, 2, 2, 2}
	case "KA-0083":
		chapters = [4]uint8{0b11011, 0b10110, 0b01110, 0b11110}
	default:
		return 0
	}
	var mask uint8
	for i, route := range m.routes {
		// KA-065 moves one actor between hovered cards. KA-0083
		// creates a separate actor for every marked route on entry.
		if s.progress.product == "KA-065" && s.buttonHover != route.key {
			continue
		}
		n := s.variables[route.sequence]
		if n >= 0 && n < 8 && chapters[i]&(1<<n) != 0 {
			mask |= 1 << i
		}
	}
	return mask
}

func (s *Session) drawMapHearts(buttons []menuButton) {
	mask := s.eventMask()
	if mask == 0 {
		return
	}
	m := &s.routeMap
	frame, due := sampleAtlas(m.hearts, &m.heartStart, time.Now())
	s.visual.nextFrame = due
	for i, b := range buttons {
		if mask&(1<<i) == 0 || len(b.states) == 0 {
			continue
		}
		t := frame
		t.x += b.states[0].x + 6
		t.y += b.states[0].y + 11
		s.drawTile(t)
	}
}
