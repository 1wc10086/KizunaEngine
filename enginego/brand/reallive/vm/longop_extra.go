package vm

// Screen-animating long operations, ported from the Rust reference
// (crates/reallive/src/longop.rs, TransitionOp to the end).
//
// The Rust ops write their frames into Graphics, but the Go gfx.Graphics does
// not carry presentation state (transition frame, ...): screen.go keeps it in
// ScreenState, which the session owns. Transition and flash therefore publish
// their frame both on the op (Frame) and, when the caller passes one, into a
// *ScreenState, so ScreenComposeWith can show it instead of the live scene.
// DC 0 itself is not touched by either op, like the reference.

import (
	"math"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
)

// LongOpExtraProgress is the progress of a timed operation, 0..1: it is over
// immediately for a non-positive duration or while fast-forwarding
// (progress() in the reference).
func LongOpExtraProgress(m *Machine, start uint64, time int32) float64 {
	if time <= 0 || m.Sys.ShouldFastForward() {
		return 1
	}
	t := float64(m.Sys.Now()-start) / float64(time)
	return min(max(t, 0), 1)
}

// LongOpExtraLerpRect interpolates each component of a rectangle, rounding
// like the reference's lerp_rect.
func LongOpExtraLerpRect(a, b format.Rect, t float64) format.Rect {
	mix := func(x, y int32) int32 {
		return int32(math.Round(float64(x) + float64(y-x)*t))
	}
	return format.NewRect(mix(a.X, b.X), mix(a.Y, b.Y), mix(a.W, b.W), mix(a.H, b.H))
}

// LongOpTransition is a screen transition from Before to After: it drives the
// Graphics-owned transition (gfx.Graphics.Transition) so the effect is
// rendered once and shown by the composition path, and mirrors its frame for
// callers that read the op directly.
type LongOpTransition struct {
	Transition    EffectTransition
	Before, After *gfx.Surface
	Start         uint64
	// State receives the rendered frame, or nil to only fill Frame.
	State *ScreenState
	// Frame is the last rendered frame, nil once the transition ended.
	Frame *gfx.Surface
	// Running is the Graphics transition this op drives, nil before it
	// starts and once it has ended.
	Running *gfx.Transition
}

// LongOpNewTransition starts a transition at the current time. It also starts
// the Graphics transition, which owns the rendering from then on.
func LongOpNewTransition(m *Machine, transition EffectTransition, before, after *gfx.Surface, state *ScreenState) *LongOpTransition {
	op := &LongOpTransition{
		Transition: transition,
		Before:     before,
		After:      after,
		Start:      m.Sys.Now(),
		State:      state,
	}
	if m.Sys.Gfx != nil {
		op.Running = m.Sys.Gfx.StartTransition(gfx.TransitionParams{
			Time:          transition.Time,
			Style:         transition.Style,
			Direction:     transition.Direction,
			Interpolation: transition.Interpolation,
			XSize:         transition.XSize,
			YSize:         transition.YSize,
			A:             transition.A,
			B:             transition.B,
			Opacity:       transition.Opacity,
			C:             transition.C,
		}, before, after, op.Start)
	}
	return op
}

// Step advances the transition through Graphics and mirrors its frame.
func (o *LongOpTransition) Step(m *Machine) (bool, error) {
	now := m.Sys.Now()
	time := uint64(max(o.Transition.Time, 0))
	skip := m.Sys.ShouldFastForward() || m.Sys.Settings.SkipAnimations
	if skip || time == 0 || now >= o.Start+time {
		o.Frame = nil
		o.Running = nil
		if m.Sys.Gfx != nil {
			m.Sys.Gfx.EndTransition()
			m.Sys.Gfx.Dirty = true
		}
		if o.State != nil {
			o.State.TransitionFrame = nil
		}
		return true, nil
	}
	if m.Sys.Gfx != nil {
		m.Sys.Gfx.UpdateTransition(now)
		o.Running = m.Sys.Gfx.Transition
		o.Frame = m.Sys.Gfx.TransitionFrame
	}
	if o.Frame == nil {
		// Without a Graphics transition (or before its first frame) render
		// the effect directly.
		t := float64(now-o.Start) / float64(time)
		t = EffectEased(o.Transition.Style, t)
		o.Frame = EffectRender(o.Transition, t, o.Before, o.After)
	}
	if o.State != nil {
		o.State.TransitionFrame = o.Frame
	}
	return false, nil
}

// Name identifies the operation in diagnostics.
func (o *LongOpTransition) Name() string { return "transition" }

// LongOpZoom is `grpZoom`: it stretches an area of a DC that moves from From
// to To into Dest on DC 0. The source DC is snapshotted at construction, like
// the reference's Rc<Surface> clone, so later DC writes do not leak into the
// animation.
type LongOpZoom struct {
	Source         *gfx.Surface
	From, To, Dest format.Rect
	Time           int32
	Start          uint64
}

// LongOpNewZoom snapshots the source DC and starts the zoom.
func LongOpNewZoom(m *Machine, dc int32, from, to, dest format.Rect, time int32) (*LongOpZoom, error) {
	source, err := m.Sys.Gfx.DC(dc)
	if err != nil {
		return nil, err
	}
	return &LongOpZoom{
		Source: source.Clone(),
		From:   from,
		To:     to,
		Dest:   dest,
		Time:   time,
		Start:  m.Sys.Now(),
	}, nil
}

// Step draws the current zoom frame.
func (o *LongOpZoom) Step(m *Machine) (bool, error) {
	t := LongOpExtraProgress(m, o.Start, o.Time)
	area := LongOpExtraLerpRect(o.From, o.To, t)
	dc0, err := m.Sys.Gfx.DCMut(0)
	if err != nil {
		return false, err
	}
	dc0.StretchBlit(o.Source, area, o.Dest, 255, gfx.BlendCopy)
	return t >= 1, nil
}

// Name identifies the operation in diagnostics.
func (o *LongOpZoom) Name() string { return "zoom" }

// LongOpFlash is `grpFlash`: it fills an area with a colour briefly, then
// shows the scene again. DC 0 is not modified; the frame goes to State.
type LongOpFlash struct {
	// Rect is the flashed area, nil for the whole frame.
	Rect   *format.Rect
	Colour [4]uint8
	Time   int32
	Start  uint64
	State  *ScreenState
	Frame  *gfx.Surface
}

// LongOpNewFlash starts a flash at the current time.
func LongOpNewFlash(m *Machine, rect *format.Rect, colour [4]uint8, time int32, state *ScreenState) *LongOpFlash {
	return &LongOpFlash{Rect: rect, Colour: colour, Time: time, Start: m.Sys.Now(), State: state}
}

// Step draws the current flash frame.
func (o *LongOpFlash) Step(m *Machine) (bool, error) {
	if LongOpExtraProgress(m, o.Start, o.Time) >= 1 {
		o.Frame = nil
		if o.State != nil {
			o.State.TransitionFrame = nil
		}
		m.Sys.Gfx.Dirty = true
		return true, nil
	}
	frame := ScreenComposeScene(m.Sys)
	area := frame.Rect()
	if o.Rect != nil {
		area = *o.Rect
	}
	frame.Fill(area, o.Colour, 255)
	o.Frame = frame
	if o.State != nil {
		o.State.TransitionFrame = frame
	}
	return false, nil
}

// Name identifies the operation in diagnostics.
func (o *LongOpFlash) Name() string { return "flash" }

// LongOpPan is `grpPan`, `grpShift` or `grpSlide`: it scrolls an area of a DC
// through a window of DC 0. Kind selects the variant (406 pan, 407 shift,
// anything else slide).
type LongOpPan struct {
	Kind   int32
	Source *gfx.Surface
	// A, B are the start and end positions for pan; for shift/slide A is the
	// source position and B the block size.
	A, B      [2]int32
	Window    format.Rect
	Direction int32
	Time      int32
	Start     uint64
	// Underneath is DC 0 inside Window when the operation started; shift and
	// slide paint the old contents around the incoming block from it.
	Underneath *gfx.Surface
}

// LongOpNewPan snapshots the source DC and DC 0 under the window, and starts
// the scroll.
//
// rec means B is already a size; grpShift/grpSlide otherwise give the block as
// corners, so it is converted to a size here (the reference does the same for
// every kind but 406).
func LongOpNewPan(m *Machine, kind int32, rec bool, dc int32, a, b [2]int32, window format.Rect, direction, time int32) (*LongOpPan, error) {
	source, err := m.Sys.Gfx.DC(dc)
	if err != nil {
		return nil, err
	}
	dc0, err := m.Sys.Gfx.DC(0)
	if err != nil {
		return nil, err
	}
	// gfx.Surface has no crop: blit the window into a window-sized surface.
	// Blit keeps the destination aligned when the window sticks out of DC 0,
	// so the result is the same as the reference's crop.
	underneath := gfx.NewSurface(window.W, window.H)
	underneath.Blit(dc0, window, 0, 0, 255, gfx.BlendCopy, nil)
	if kind != 406 && !rec {
		b = [2]int32{b[0] - a[0] + 1, b[1] - a[1] + 1}
	}
	return &LongOpPan{
		Kind:       kind,
		Source:     source.Clone(),
		A:          a,
		B:          b,
		Window:     window,
		Direction:  direction,
		Time:       time,
		Start:      m.Sys.Now(),
		Underneath: underneath,
	}, nil
}

// Step draws the current scroll frame.
func (o *LongOpPan) Step(m *Machine) (bool, error) {
	t := LongOpExtraProgress(m, o.Start, o.Time)
	w := o.Window
	dc0, err := m.Sys.Gfx.DCMut(0)
	if err != nil {
		return false, err
	}
	if o.Kind == 406 {
		x := int32(math.Round(float64(o.A[0]) + float64(o.B[0]-o.A[0])*t))
		y := int32(math.Round(float64(o.A[1]) + float64(o.B[1]-o.A[1])*t))
		dc0.Blit(o.Source, format.NewRect(x, y, w.W, w.H), w.X, w.Y, 255, gfx.BlendCopy, nil)
		return t >= 1, nil
	}
	// Direction: 0 down, 1 up, 2 right, 3 left.
	horizontal, positive := false, true
	switch o.Direction {
	case 0:
		horizontal, positive = false, true
	case 1:
		horizontal, positive = false, false
	case 2:
		horizontal, positive = true, true
	default:
		horizontal, positive = true, false
	}
	span := o.B[1]
	if horizontal {
		span = o.B[0]
	}
	shown := int32(math.Round(float64(span) * t))
	var block format.Rect
	if horizontal {
		block = format.NewRect(o.A[0], o.A[1], o.B[0], w.H)
	} else {
		block = format.NewRect(o.A[0], o.A[1], w.W, o.B[1])
	}
	var bx, by int32
	switch {
	case !horizontal && positive:
		bx, by = w.X, w.Y-span+shown
	case !horizontal && !positive:
		bx, by = w.X, w.Y+w.H-shown
	case horizontal && positive:
		bx, by = w.X-span+shown, w.Y
	default:
		bx, by = w.X+w.W-shown, w.Y
	}
	canvas := gfx.NewSurface(w.W, w.H)
	if o.Kind == 407 {
		// Shift: the old contents move out ahead of the new block.
		var ox, oy int32
		switch {
		case !horizontal && positive:
			ox, oy = w.X, w.Y+shown
		case !horizontal && !positive:
			ox, oy = w.X, w.Y-shown
		case horizontal && positive:
			ox, oy = w.X+shown, w.Y
		default:
			ox, oy = w.X-shown, w.Y
		}
		canvas.Blit(o.Underneath, o.Underneath.Rect(), ox-w.X, oy-w.Y, 255, gfx.BlendCopy, nil)
	} else {
		// Slide: the new block moves in over the old contents.
		canvas.Blit(o.Underneath, o.Underneath.Rect(), 0, 0, 255, gfx.BlendCopy, nil)
	}
	canvas.Blit(o.Source, block, bx-w.X, by-w.Y, 255, gfx.BlendCopy, nil)
	dc0.Blit(canvas, canvas.Rect(), w.X, w.Y, 255, gfx.BlendCopy, nil)
	return t >= 1, nil
}

// Name identifies the operation in diagnostics.
func (o *LongOpPan) Name() string { return "pan" }
