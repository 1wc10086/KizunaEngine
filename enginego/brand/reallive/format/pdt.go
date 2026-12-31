package format

import "sort"

// Serial animations (`snm*`, `SERIALPDT_*`, module 1:34): images shown
// one after another on DC 0 (optionally stretched to an area), or one
// image tiled over an area and scrolled. Each of 256 buffers has a
// foreground and a background slot; the background ones start when the
// background is promoted (`grpOpenBg` and friends).
//
// The Rust reference draws onto a Surface. This port draws onto Image, the
// shared pixel buffer, and implements the reference's Blend::Mask as
// source-alpha-over.

// PDTShapeKind selects how a PDTShape places frames.
type PDTShapeKind int

const (
	// PDTShapeKindAt places frames at a point.
	PDTShapeKindAt PDTShapeKind = iota
	// PDTShapeKindStretch stretches frames over an area.
	PDTShapeKindStretch
	// PDTShapeKindScroll tiles the first frame over an area and moves it
	// by (DX, DY) over the animation's time.
	PDTShapeKindScroll
)

// PDTShape is where and how an animation's frames are drawn.
type PDTShape struct {
	Kind PDTShapeKind
	// X, Y are the position for PDTShapeKindAt.
	X, Y int32
	// Area is the destination for PDTShapeKindStretch and the tiled
	// window for PDTShapeKindScroll.
	Area Rect
	// DX, DY are the scroll distance over the whole animation.
	DX, DY int32
}

// PDTShapeAt builds a point shape.
func PDTShapeAt(x, y int32) PDTShape {
	return PDTShape{Kind: PDTShapeKindAt, X: x, Y: y}
}

// PDTShapeStretch builds an area-stretched shape.
func PDTShapeStretch(area Rect) PDTShape {
	return PDTShape{Kind: PDTShapeKindStretch, Area: area}
}

// PDTShapeScroll builds a tiled, scrolled shape.
func PDTShapeScroll(area Rect, dx, dy int32) PDTShape {
	return PDTShape{Kind: PDTShapeKindScroll, Area: area, DX: dx, DY: dy}
}

// PDTFrame is one image and how long it stays on screen.
type PDTFrame struct {
	Image *Image
	Time  uint64
}

// PDTAnimation is one serial animation (the reference's SerialPdt).
type PDTAnimation struct {
	Shape    PDTShape
	Frames   []PDTFrame
	Looped   bool
	Finished bool

	start uint64
	// paused covers the reference's Option<Option<u64>>: not paused,
	// paused without a clock yet (held ready), or paused at a time.
	paused   bool
	held     bool
	pausedAt uint64
	// drawn is what was drawn last (frame index, or scroll step), so
	// unchanged frames are not redrawn.
	drawn    int64
	hasDrawn bool
	// restart is set when a background slot is promoted: the clock starts
	// again at the next update.
	restart bool
}

// PDTNewAnimation starts an animation at now. An empty frame list is
// already finished.
func PDTNewAnimation(shape PDTShape, frames []PDTFrame, looped bool, now uint64) *PDTAnimation {
	return &PDTAnimation{
		Shape:    shape,
		Frames:   frames,
		Looped:   looped,
		Finished: len(frames) == 0,
		start:    now,
	}
}

// Hold sets up the animation without running it until Resume (the
// `*_READY` / `*_PAUSE` forms). It returns the animation for chaining.
func (a *PDTAnimation) Hold() *PDTAnimation {
	a.paused = true
	a.held = true
	return a
}

// Pause stops the clock at now. It does nothing when already paused.
func (a *PDTAnimation) Pause(now uint64) {
	if !a.paused {
		a.paused = true
		a.held = false
		a.pausedAt = now
	}
}

// Resume restarts the clock at now, shifting the start so elapsed time does
// not jump.
func (a *PDTAnimation) Resume(now uint64) {
	if !a.paused {
		return
	}
	if a.held {
		a.start = now
	} else if now > a.pausedAt {
		a.start += now - a.pausedAt
	}
	a.paused = false
	a.held = false
}

// Add appends frames. A finished non-looping animation becomes live again.
func (a *PDTAnimation) Add(frames []PDTFrame) {
	a.Frames = append(a.Frames, frames...)
	if len(a.Frames) > 0 && !a.Looped {
		a.Finished = false
	}
}

// total is the animation's length: all frame times, except that a scroll
// only lasts as long as its first frame.
func (a *PDTAnimation) total() uint64 {
	if a.Shape.Kind == PDTShapeKindScroll {
		if len(a.Frames) == 0 {
			return 0
		}
		return a.Frames[0].Time
	}
	var total uint64
	for _, frame := range a.Frames {
		total += frame.Time
	}
	return total
}

// Update advances to now, drawing onto dc when what shows changed. It
// reports whether it drew.
func (a *PDTAnimation) Update(dc *Image, now uint64) bool {
	if a.Finished {
		return false
	}
	if a.restart {
		a.start = now
		a.restart = false
	}
	var at uint64
	switch {
	case a.paused && a.held:
		return false
	case a.paused:
		at = a.pausedAt
	default:
		at = now
	}
	total := a.total()
	var elapsed uint64
	if at > a.start {
		elapsed = at - a.start // saturating: a clock before start is 0
	}
	if total == 0 || elapsed >= total {
		if a.Looped && total > 0 {
			elapsed %= total
		} else {
			elapsed = total
			// A paused animation stays unfinished: it will continue.
			a.Finished = !a.paused
		}
	}
	if a.Shape.Kind == PDTShapeKindScroll {
		return a.updateScroll(dc, elapsed, total)
	}
	return a.updateFrames(dc, elapsed)
}

// updateScroll tiles the first frame over the shape's area, offset by the
// elapsed fraction of (DX, DY).
func (a *PDTAnimation) updateScroll(dc *Image, elapsed, total uint64) bool {
	if len(a.Frames) == 0 || a.Frames[0].Image == nil {
		return false
	}
	image := a.Frames[0].Image
	p := 1.0
	if total != 0 {
		p = float64(elapsed) / float64(total)
	}
	// Truncation toward zero matches the reference's `as i32` casts.
	ox := int32(float64(a.Shape.DX) * p)
	oy := int32(float64(a.Shape.DY) * p)
	step := int64(ox)<<32 | int64(uint32(oy))
	if a.hasDrawn && a.drawn == step {
		return false
	}
	a.drawn, a.hasDrawn = step, true

	w, h := int32(image.Width), int32(image.Height)
	if w <= 0 || h <= 0 {
		return false
	}
	area := a.Shape.Area
	// The first tile starts at or before the area's corner.
	rx := ox % w
	if rx < 0 {
		rx += w
	}
	ry := oy % h
	if ry < 0 {
		ry += h
	}
	x0 := area.X + rx
	if rx > 0 {
		x0 -= w
	}
	y0 := area.Y + ry
	if ry > 0 {
		y0 -= h
	}
	for y := y0; y < area.Bottom(); y += h {
		for x := x0; x < area.Right(); x += w {
			d := NewRect(x, y, w, h).Intersect(area)
			if !d.Empty() {
				s := NewRect(d.X-x, d.Y-y, d.W, d.H)
				PDTBlitMask(dc, image, s, d.X, d.Y)
			}
		}
	}
	return true
}

// updateFrames picks the frame covering elapsed and draws it.
func (a *PDTAnimation) updateFrames(dc *Image, elapsed uint64) bool {
	if len(a.Frames) == 0 {
		return false
	}
	index := len(a.Frames) - 1
	left := elapsed
	for i, frame := range a.Frames {
		if left < frame.Time {
			index = i
			break
		}
		left -= frame.Time
	}
	if a.hasDrawn && a.drawn == int64(index) {
		return false
	}
	a.drawn, a.hasDrawn = int64(index), true
	image := a.Frames[index].Image
	if image == nil {
		return false
	}
	region := NewRect(0, 0, int32(image.Width), int32(image.Height))
	if len(image.Regions) > 0 {
		region = image.Regions[0].Rect
	}
	switch a.Shape.Kind {
	case PDTShapeKindStretch:
		PDTStretchBlitMask(dc, image, region, a.Shape.Area)
	case PDTShapeKindAt:
		PDTBlitMask(dc, image, region, a.Shape.X, a.Shape.Y)
	}
	return true
}

// PDTSerial holds the foreground and background slots by buffer.
type PDTSerial struct {
	FG map[int32]*PDTAnimation
	BG map[int32]*PDTAnimation
}

// PDTNewSerial returns an empty set of slots. The zero PDTSerial works too:
// Layer allocates maps on demand.
func PDTNewSerial() *PDTSerial { return &PDTSerial{} }

// Layer returns the foreground or background slots. Like the reference's
// &mut BTreeMap, the returned map aliases the serial's storage.
func (s *PDTSerial) Layer(back bool) map[int32]*PDTAnimation {
	if back {
		if s.BG == nil {
			s.BG = make(map[int32]*PDTAnimation)
		}
		return s.BG
	}
	if s.FG == nil {
		s.FG = make(map[int32]*PDTAnimation)
	}
	return s.FG
}

// Promote lets the background slots take over the foreground ones (on a
// background promotion). Animations that were running restart their clock
// so they are visible for a full cycle.
func (s *PDTSerial) Promote() {
	background := s.BG
	s.BG = nil
	if s.FG == nil {
		s.FG = make(map[int32]*PDTAnimation)
	}
	for buffer, animation := range background {
		if !animation.paused {
			animation.restart = true
		}
		s.FG[buffer] = animation
	}
}

// Update advances every foreground slot: per frame, true when DC 0 changed.
// Buffers are visited in ascending order, matching the reference's BTreeMap
// (later buffers draw on top).
func (s *PDTSerial) Update(dc *Image, now uint64) bool {
	keys := make([]int32, 0, len(s.FG))
	for buffer := range s.FG {
		keys = append(keys, buffer)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	drew := false
	for _, buffer := range keys {
		// No short-circuit: every slot must advance even after a draw.
		if s.FG[buffer].Update(dc, now) {
			drew = true
		}
	}
	return drew
}

// Running reports whether slots are still running. buf selects one buffer;
// nil asks about every buffer. Background slots wait for a promotion, not
// for time, so they are never "running".
func (s *PDTSerial) Running(back bool, buf *int32) bool {
	if back {
		return false
	}
	if buf != nil {
		animation, ok := s.FG[*buf]
		return ok && !animation.Finished
	}
	for _, animation := range s.FG {
		if !animation.Finished {
			return true
		}
	}
	return false
}

// PDTBlitMask copies srcRect out of src onto dst at (x, y) with mask
// blending (source alpha over the destination), clipped to both images.
func PDTBlitMask(dst, src *Image, srcRect Rect, x, y int32) {
	if dst == nil || src == nil || srcRect.Empty() {
		return
	}
	for row := int32(0); row < srcRect.H; row++ {
		sy := srcRect.Y + row
		if sy < 0 || sy >= int32(src.Height) {
			continue
		}
		dy := y + row
		if dy < 0 || dy >= int32(dst.Height) {
			continue
		}
		for col := int32(0); col < srcRect.W; col++ {
			sx := srcRect.X + col
			if sx < 0 || sx >= int32(src.Width) {
				continue
			}
			dx := x + col
			if dx < 0 || dx >= int32(dst.Width) {
				continue
			}
			source := (int(sy)*src.Width + int(sx)) * 4
			target := (int(dy)*dst.Width + int(dx)) * 4
			if source+4 > len(src.Pixels) || target+4 > len(dst.Pixels) {
				continue
			}
			PDTBlendPixel(dst.Pixels[target:target+4], src.Pixels[source:source+4])
		}
	}
}

// PDTStretchBlitMask scales srcRect out of src to fill area on dst with mask
// blending. Sampling is nearest-neighbour, matching the reference's simple
// software stretch.
func PDTStretchBlitMask(dst, src *Image, srcRect, area Rect) {
	if dst == nil || src == nil || srcRect.Empty() || area.Empty() {
		return
	}
	if srcRect.W <= 0 || srcRect.H <= 0 || area.W <= 0 || area.H <= 0 {
		return
	}
	clipped := area.Intersect(NewRect(0, 0, int32(dst.Width), int32(dst.Height)))
	for dy := clipped.Y; dy < clipped.Bottom(); dy++ {
		sy := srcRect.Y + int32(int64(dy-area.Y)*int64(srcRect.H)/int64(area.H))
		if sy < 0 || sy >= int32(src.Height) {
			continue
		}
		for dx := clipped.X; dx < clipped.Right(); dx++ {
			sx := srcRect.X + int32(int64(dx-area.X)*int64(srcRect.W)/int64(area.W))
			if sx < 0 || sx >= int32(src.Width) {
				continue
			}
			source := (int(sy)*src.Width + int(sx)) * 4
			target := (int(dy)*dst.Width + int(dx)) * 4
			if source+4 > len(src.Pixels) || target+4 > len(dst.Pixels) {
				continue
			}
			PDTBlendPixel(dst.Pixels[target:target+4], src.Pixels[source:source+4])
		}
	}
}

// PDTBlendPixel blends one RGBA source pixel over one destination pixel.
// The reference's Blend::Mask is the alpha mask, so this is plain
// source-over; fully opaque pixels are a fast copy.
func PDTBlendPixel(dst, src []byte) {
	alpha := uint32(src[3])
	switch alpha {
	case 0:
		return
	case 255:
		copy(dst, src)
		return
	}
	inverse := 255 - alpha
	for channel := 0; channel < 3; channel++ {
		dst[channel] = byte((uint32(src[channel])*alpha + uint32(dst[channel])*inverse + 127) / 255)
	}
	dst[3] = byte(alpha + uint32(dst[3])*inverse/255)
}
