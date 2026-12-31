package vm

// Screen composition: the Go port of crates/reallive/src/screen.rs from
// siglus_rs-main.
//
// The Rust reference composes the screen from device context 0, the HIK
// background, tone curves, the object tree and the text windows, then applies
// the transition frame, shake, screen zoom, flash, movie and UI overlays.
//
// The scene is composited in Go. The player receives positioned glyphs,
// while script captures rasterize the text into their device context.

import (
	"math"
	"sort"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
)

// ScreenOffset is one shake offset in pixels. Zoom scales the picture by
// 1+Zoom around the centre (0 means no zoom).
type ScreenOffset struct {
	DX   float64
	DY   float64
	Zoom float64
}

// ScreenShakeLayers selects which layers follow the layer shake offset, the
// `layers` value of the reference's shake_offsets.
type ScreenShakeLayers struct {
	Background bool
	Objects    bool
	Window     bool
	Text       bool
}

// ScreenShake is the shake state at one moment: the offset applied to the
// whole screen and the offset applied to individual layers.
type ScreenShake struct {
	Screen ScreenOffset
	Layer  ScreenOffset
	Layers ScreenShakeLayers
}

// ScreenZoom is the screen zoom: Percent of the frame fills the screen,
// centred on (X, Y). 0 and 100 mean no zoom, like the reference's None.
type ScreenZoom struct {
	Percent int32
	X       int32
	Y       int32
}

// ScreenTone is one tone curve: channel 0..2 (R, G, B) maps a value to its
// shaded value. The VM carries no curve tables, so the session supplies the
// mapping that the reference's tone_curves.apply_to would evaluate.
type ScreenTone func(channel int, value uint8) uint8

// ScreenState is the presentation state screen.rs reads from System and
// Graphics that the Go gfx.Graphics does not model. A nil state means none of
// it is active.
type ScreenState struct {
	// TransitionFrame is the frame captured when a transition started. While
	// it is set it is shown instead of the live scene.
	TransitionFrame *gfx.Surface
	Shake           ScreenShake
	// Zoom is the screen zoom, nil when off.
	Zoom *ScreenZoom
	// BackgroundTone and ForegroundTone are applied under and over the
	// objects, matching the reference's background_tone/foreground_tone.
	BackgroundTone ScreenTone
	ForegroundTone ScreenTone
	// Hik is the running HIK renderer. gfx.Graphics only records the HIK name
	// and offset (gfx.HikState) because the script and its images belong to
	// the session; hand the renderer in here so composition can draw it.
	Hik *HikRenderer
}

// ScreenShowFlags is screen.rs's show_flags: the optional object groups
// enabled in the player settings.
func ScreenShowFlags(sys *Sys) gfx.ShowFlags {
	flags := gfx.ShowFlags{}
	if sys != nil {
		flags.Object1 = sys.Settings.ShowObject[0]
		flags.Object2 = sys.Settings.ShowObject[1]
		flags.Weather = sys.Settings.ShowWeather
	}
	return flags
}

// ScreenRound rounds like Rust's f64::round (halves away from zero); Go's
// math.Round has the same rule, so this only narrows to int32.
func ScreenRound(value float64) int32 { return int32(math.Round(value)) }

// ScreenComposeScene is the scene as it currently stands, ignoring a running
// transition. It matches compose_scene, which composes with the text windows.
func ScreenComposeScene(sys *Sys) *gfx.Surface {
	return ScreenComposeLayers(sys, true)
}

// ScreenComposeLayers captures the background, objects and optional window
// assets before whole-screen presentation effects.
func ScreenComposeLayers(sys *Sys, windows bool) *gfx.Surface {
	return ScreenComposeLayersWith(sys, windows, nil)
}

// ScreenComposeLayersWith is ScreenComposeLayers with the extra presentation
// state (shake offsets, tone curves, HIK renderer) the Go graphics system does
// not carry.
func ScreenComposeLayersWith(sys *Sys, windows bool, state *ScreenState) *gfx.Surface {
	if sys == nil || sys.Gfx == nil {
		return gfx.NewSurface(0, 0)
	}
	graphics := sys.Gfx
	now := sys.Now()
	show := ScreenShowFlags(sys)

	_, background, objects, windowShift, textShift := sys.SceneMotion(now)
	if state != nil {
		delta := [2]int32{ScreenRound(state.Shake.Layer.DX), ScreenRound(state.Shake.Layer.DY)}
		if state.Shake.Layers.Background {
			background = delta
		}
		if state.Shake.Layers.Objects {
			objects = delta
		}
		if state.Shake.Layers.Window {
			windowShift = delta
		}
		if state.Shake.Layers.Text {
			textShift = delta
		}
	}

	dc0, err := graphics.DC(0)
	if err != nil {
		return gfx.NewSurface(graphics.Width, graphics.Height)
	}
	var frame *gfx.Surface
	if background != [2]int32{} {
		// The reference shifts the background by blitting DC 0 into a fresh
		// surface; the copy blend leaves the uncovered border transparent.
		frame = gfx.NewSurface(dc0.Width, dc0.Height)
		frame.Blit(dc0, dc0.Rect(), background[0], background[1], 255, gfx.BlendCopy, nil)
	} else {
		// The Rust surface is copy-on-write and cloned; copying the pixels has
		// the same observable behaviour.
		frame = dc0.Clone()
	}

	if state != nil && state.Hik != nil {
		state.Hik.Render(frame, now)
	} else {
		sys.DrawHikBackground(frame, now)
	}
	if state != nil && state.BackgroundTone != nil {
		ScreenApplyTone(frame, state.BackgroundTone)
	} else {
		sys.ApplyLayerTone(frame, false)
	}

	for _, object := range graphics.RenderObjectsWithTone(frame, now, show, objects, sys.ObjectTone) {
		for _, run := range object.Runs {
			sys.paintDCGlyph(frame, SelPaintOp{Char: run.Char,
				X: object.X+ScreenRound(float64(run.X)*object.ScaleX),
				Y: object.Y+ScreenRound(float64(run.Y)*object.ScaleY),
				Size: ScreenRound(float64(run.Size)*object.ScaleY),
				Colour: [4]uint8{run.Colour[0], run.Colour[1], run.Colour[2], 255}, Alpha: uint8(object.Alpha)})
		}
	}

	if state != nil && state.ForegroundTone != nil {
		ScreenApplyTone(frame, state.ForegroundTone)
	} else {
		sys.ApplyLayerTone(frame, true)
	}
	if windows {
		DrawMessageWindows(sys, frame, nil, windowShift, textShift, func(glyph SelPaintOp) {
			sys.paintDCGlyph(frame, glyph)
		})
	}
	return frame
}

// ScreenCompose is what the player sees this frame, with no extra presentation
// state.
func ScreenCompose(sys *Sys) *gfx.Surface {
	return ScreenComposeWith(sys, nil)
}

// ScreenComposeWith ports compose(): the transition frame (or the live scene),
// then shake, screen zoom, flash, movie and the host overlays.
func ScreenComposeWith(sys *Sys, state *ScreenState) *gfx.Surface {
	var frame *gfx.Surface
	if state != nil && state.TransitionFrame != nil {
		// A running transition shows the frame captured when it started, so
		// the scene underneath is not recomposed.
		frame = state.TransitionFrame.Clone()
	} else {
		frame = ScreenComposeLayersWith(sys, true, state)
	}
	if sys == nil || sys.Gfx == nil {
		return frame
	}
	now := sys.Now()

	if state != nil {
		frame = ScreenShakeFrame(frame, state.Shake.Screen)
		if state.Zoom != nil {
			frame = ScreenZoomFrame(frame, *state.Zoom)
		}
	}

	if flash := sys.Gfx.Flash; flash != nil {
		if alpha := flash.Alpha(now); alpha > 0 {
			area := frame.Rect()
			if flash.Area != nil {
				area = *flash.Area
			}
			frame.Fill(area, [4]uint8{flash.Colour[0], flash.Colour[1], flash.Colour[2], 255}, alpha)
		}
	}

	if sys.Movie != nil {
		sys.Movie.Blit(frame)
	}
	for _, item := range UIDrawOverlay(sys, frame) {
		x := item.Rect.X
		for _, char := range item.Text {
			sys.paintDCGlyph(frame, SelPaintOp{Char: char, X: x, Y: item.Rect.Y,
				Size: item.FontSize, Colour: [4]uint8{item.Colour[0], item.Colour[1], item.Colour[2], 255}, Alpha: 255})
			x += UIRenderTextWidth(string(char), item.FontSize)
		}
	}
	return frame
}

// Blit places the current picture over screen effects and below overlays.
func (movie *Movie) Blit(frame *gfx.Surface) {
	picture := movie.Picture
	if picture == nil {
		return
	}
	dest := frame.Rect()
	if movie.Dest != nil {
		dest = *movie.Dest
	}
	if picture.Width == dest.W && picture.Height == dest.H {
		frame.Blit(picture, picture.Rect(), dest.X, dest.Y, 255, gfx.BlendCopy, nil)
		return
	}
	frame.StretchBlit(picture, picture.Rect(), dest, 255, gfx.BlendCopy)
}

// ScreenShakeFrame shifts and scales the whole frame around its centre, the
// screen-level shake of compose().
func ScreenShakeFrame(frame *gfx.Surface, offset ScreenOffset) *gfx.Surface {
	if frame == nil || (offset.DX == 0 && offset.DY == 0 && offset.Zoom == 0) {
		return frame
	}
	dest := ScreenShakeTarget(frame.Rect(), offset)
	shaken := gfx.NewSurface(frame.Width, frame.Height)
	shaken.StretchBlit(frame, frame.Rect(), dest, 255, gfx.BlendCopy)
	return shaken
}

// ScreenShakeTarget is the pixel destination shared by the bitmap and glyphs.
func ScreenShakeTarget(bounds format.Rect, offset ScreenOffset) format.Rect {
	scale := 1.0 + offset.Zoom
	width, height := float64(bounds.W), float64(bounds.H)
	return format.NewRect(
		ScreenRound(width*(1-scale)/2+offset.DX),
		ScreenRound(height*(1-scale)/2+offset.DY),
		ScreenRound(width*scale),
		ScreenRound(height*scale),
	)
}

// ScreenZoomFrame shows the part of the frame that fills it, centred on
// (X, Y): the screen zoom of compose().
func ScreenZoomFrame(frame *gfx.Surface, zoom ScreenZoom) *gfx.Surface {
	if frame == nil || zoom.Percent <= 0 || zoom.Percent == 100 {
		return frame
	}
	source := ScreenZoomSource(frame.Rect(), zoom)
	zoomed := gfx.NewSurface(frame.Width, frame.Height)
	zoomed.StretchBlit(frame, source, frame.Rect(), 255, gfx.BlendCopy)
	return zoomed
}

// ScreenZoomSource is the source viewport shared by bitmap and glyphs.
func ScreenZoomSource(bounds format.Rect, zoom ScreenZoom) format.Rect {
	if zoom.Percent <= 0 || zoom.Percent == 100 {
		return bounds
	}
	width := bounds.W * 100 / zoom.Percent
	height := bounds.H * 100 / zoom.Percent
	x := min(max(zoom.X-width/2, 0), max(bounds.W-width, 0))
	y := min(max(zoom.Y-height/2, 0), max(bounds.H-height, 0))
	return format.NewRect(x, y, width, height)
}

// ScreenApplyTone maps every pixel of frame through a tone curve. Alpha is
// left alone: tones only shade colour.
func ScreenApplyTone(frame *gfx.Surface, tone ScreenTone) {
	if frame == nil || tone == nil {
		return
	}
	for at := 0; at+3 < len(frame.RGBA); at += 4 {
		frame.RGBA[at] = tone(0, frame.RGBA[at])
		frame.RGBA[at+1] = tone(1, frame.RGBA[at+1])
		frame.RGBA[at+2] = tone(2, frame.RGBA[at+2])
	}
}

// ScreenDrawOp draws one reduced gfx.DrawOp into frame.
//
// Image ops are scaled into their destination box with the op's alpha. Rect
// ops (filter objects) only carry the area and alpha, not the colour pipeline,
// so they are shaded black at that alpha and the host applies the real filter.
// Text ops are left to the host font renderer: this brand draws text outside
// the VM.
func ScreenDrawOp(frame *gfx.Surface, op gfx.DrawOp) {
	if frame == nil {
		return
	}
	alpha := uint8(min(max(op.Alpha, 0), 255))
	switch op.Kind {
	case gfx.DrawOpImage:
		if op.Image == nil || op.W <= 0 || op.H <= 0 {
			return
		}
		// DrawOp carries a decoded image, while Surface blits a Surface: the
		// conversion copies the pattern once per op. Reusing StretchBlit keeps
		// the reference's bilinear scaling and masked blending.
		source := gfx.SurfaceFromImage(*op.Image)
		frame.StretchBlit(source, op.Src, format.NewRect(op.X, op.Y, op.W, op.H), alpha, gfx.BlendMask)
	case gfx.DrawOpRect:
		frame.Fill(format.NewRect(op.X, op.Y, op.W, op.H), [4]uint8{0, 0, 0, 255}, alpha)
	case gfx.DrawOpText:
		// The host renders text from the text system, not from this op.
	}
}

// ScreenCapture composes the scene as it stands into a new buffer: the frame a
// transition captures before it starts.
func ScreenCapture(sys *Sys) *gfx.Surface {
	return ScreenComposeScene(sys)
}

// ScreenCaptureBank holds frames captured from the screen by number
// (CAPTUREBANK). The Rust reference keeps them in Graphics; here the session
// owns the bank so screen composition stays a standalone file.
type ScreenCaptureBank struct {
	buffers map[int32]*gfx.Surface
}

// NewScreenCaptureBank returns an empty bank.
func NewScreenCaptureBank() *ScreenCaptureBank {
	return &ScreenCaptureBank{buffers: make(map[int32]*gfx.Surface)}
}

// Capture stores a copy of frame under number (a nil frame frees the slot).
func (b *ScreenCaptureBank) Capture(number int32, frame *gfx.Surface) {
	if b.buffers == nil {
		b.buffers = make(map[int32]*gfx.Surface)
	}
	if frame == nil {
		delete(b.buffers, number)
		return
	}
	b.buffers[number] = frame.Clone()
}

// Frame returns a copy of the frame captured under number; the caller owns it.
func (b *ScreenCaptureBank) Frame(number int32) (*gfx.Surface, bool) {
	frame, ok := b.buffers[number]
	if !ok || frame == nil {
		return nil, false
	}
	return frame.Clone(), true
}

// Numbers lists the occupied slots in ascending order.
func (b *ScreenCaptureBank) Numbers() []int32 {
	numbers := make([]int32, 0, len(b.buffers))
	for number := range b.buffers {
		numbers = append(numbers, number)
	}
	sort.Slice(numbers, func(i, j int) bool { return numbers[i] < numbers[j] })
	return numbers
}

// Delete frees one slot.
func (b *ScreenCaptureBank) Delete(number int32) { delete(b.buffers, number) }

// Clear frees every slot.
func (b *ScreenCaptureBank) Clear() { b.buffers = make(map[int32]*gfx.Surface) }
