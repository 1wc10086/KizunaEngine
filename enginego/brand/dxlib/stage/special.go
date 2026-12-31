// Package stage projects DxLib's 1280x720 screen. Brand geometry, tables and
// panels live here; the session owns script state and input.
//
// This file models SORETUMA's ネトラレーダー ("NTR radar"), the native command
// 0x2f handler at 0x423528. PURE_GODDESS's 0x2f (0x422c08) is its conquest
// map board, not this screen, so this type is only used by SORETUMA.
package stage

import (
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"

	"kizuna/enginego/core/layers"
)

// RadarPoint is one "mapctrl" row: a background, the hidden difference spot
// the player must find, and three decreasing detection bands.
//
// SORETUMA's MAPCTRL rows are six comma fields:
//
//	background,x,y,band1,band2,band3
//
// The native handler reads the row selected by 0x6c9dc4 and measures the
// pointer with one Euclidean distance per frame:
//
//	d < band1 -> phase 1 (slowest warning pulse)
//	d < band2 -> phase 2
//	d < band3 -> phase 3 (fastest pulse, the checkpoint)
//
// The manual describes the same rule: as the cursor approaches the change the
// warning sound and the radar blink speed up, and the point where they are
// fastest is the checkpoint. A click there branches the scenario (result 1);
// the 戻る button bypasses it (result 2).
type RadarPoint struct {
	Asset string
	At    image.Point // hidden difference spot
	Bands [3]int      // native order: widest to narrowest
}

// RadarPhase mirrors the native 0x6f40c8 phase word.
const (
	RadarIdle       RadarPhase = iota // 0: no warning
	RadarNear                         // 1: band 1
	RadarCloser                       // 2: band 2
	RadarCheckpoint                   // 3: band 3; a click branches
	RadarAtBack                       // 4: pointer on the 戻る dial
	RadarFlash                        // 5: checkpoint confirmation flash
	RadarIntro                        // 6: opening gauge sweep
)

type RadarPhase uint8

// RadarResult is the value the screen leaves in native word 0x6c9dc6.
const (
	RadarNone   RadarResult = iota
	RadarTarget             = 1 // branch at the hidden difference
	RadarBypass             = 2 // leave without the checkpoint
)

type RadarResult uint8

// Native geometry. Both installs use a 1280x720 canvas; the handler adds the
// window origin (0x6eb330/0x6eb334) when it blits.
const (
	radarBackX, radarBackY   = 0x438, 0x20e // n_return1/n_return2 origin
	radarBackInset           = 0x50         // dial centre inside the button
	radarBackRadius          = 0x50         // native `cmp dist,0x50`
	radarCursorDX            = -0x38
	radarCursorDY            = -0x39
	radarGaugeX, radarGaugeY = 0x1ea, 0x168
	radarIntroEnd            = 0xd8 // sweep counter (216 frames)
	radarFlashStep           = 4    // 0x423988: counter += 4
	radarFlashEnd            = 0x100
	radarBlinkMask           = 0x1ff
)

// Assets the handler loads; all are present in SORETUMA's md_gra2.med.
const (
	RadarCursor     = "CUR1"
	RadarCursorGlow = "CUR1A"
	RadarReturn     = "N_RETURN1"
	RadarReturnHot  = "N_RETURN2"
	RadarWarning    = "WARNING_BASE"
	RadarNeedle     = "WARNING_W"
)

// Proximity cues: one per band, plus the gauge intro.
const (
	RadarBeep1 = "SSE11"
	RadarBeep2 = "SSE12"
	RadarBeep3 = "SSE13"
	RadarBeep0 = "SSE14"
)

// radarBlinkStep is the per-band pulse increment from 0x682a54 (0,8,16,32).
var radarBlinkStep = [4]int{0, 8, 16, 32}

// Radar is one invocation of the screen. The session supplies the row index
// (native 0x6c9dc4) and forwards pointer positions and clicks.
type Radar struct {
	Points []RadarPoint
	Target int
	Cursor image.Point
	Phase  RadarPhase
	Done   bool
	Blink  int
	result RadarResult
}

// ParseRadar reads SORETUMA's six-field MAPCTRL rows and skips the
// '#RULE_MAP' header and comments. The bands must be positive and strictly
// descending, otherwise the native last-match loop cannot find the checkpoint.
func ParseRadar(lines []string) (Radar, error) {
	var r Radar
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if inactiveTableLine(line) || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ":") {
			continue
		}
		parts := csv(line)
		if len(parts) != 6 {
			return Radar{}, fmt.Errorf("dxlib: radar row %d has %d fields, want 6", i+1, len(parts))
		}
		if parts[0] == "" {
			return Radar{}, fmt.Errorf("dxlib: radar row %d has no asset", i+1)
		}
		x, err := strconv.Atoi(parts[1])
		if err != nil || x < 0 || x > 8192 {
			return Radar{}, fmt.Errorf("dxlib: radar row %d has invalid x %q", i+1, parts[1])
		}
		y, err := strconv.Atoi(parts[2])
		if err != nil || y < 0 || y > 8192 {
			return Radar{}, fmt.Errorf("dxlib: radar row %d has invalid y %q", i+1, parts[2])
		}
		var bands [3]int
		for b := range bands {
			v, err := strconv.Atoi(parts[3+b])
			if err != nil || v <= 0 || v > 8192 {
				return Radar{}, fmt.Errorf("dxlib: radar row %d has invalid band %q", i+1, parts[3+b])
			}
			bands[b] = v
		}
		if bands[1] >= bands[0] || bands[2] >= bands[1] {
			return Radar{}, fmt.Errorf("dxlib: radar row %d bands are not descending", i+1)
		}
		r.Points = append(r.Points, RadarPoint{Asset: parts[0], At: image.Pt(x, y), Bands: bands})
	}
	if len(r.Points) == 0 {
		return Radar{}, fmt.Errorf("dxlib: MAPCTRL has no radar rows")
	}
	return r, nil
}

// Begin selects the row and enters the gauge sweep, as the handler does after
// loading its five images and starting SSE14. The argument is the native 1-based
// word at 0x6c9dc4; zero is the handler's early return (no screen at all).
func (r *Radar) Begin(selection int) error {
	if selection == 0 {
		// 0x4235ce: `cmp word [0x6c9dc4],0; jne ...` — zero returns without
		// loading or drawing anything.
		r.Target, r.Phase, r.Blink = -1, RadarIdle, 0
		r.Done, r.result = true, RadarNone
		return nil
	}
	if selection < 0 || selection > len(r.Points) {
		return fmt.Errorf("dxlib: radar selection %d of %d rows", selection, len(r.Points))
	}
	r.Target = selection - 1
	r.Phase = RadarIntro
	r.Blink = 0
	r.Done = false
	r.result = RadarNone
	return nil
}

// Selection is the native 1-based row index the screen is showing.
func (r *Radar) Selection() int { return r.Target + 1 }

// Cue returns the proximity sound that starts when the phase changes: SSE14 for
// the gauge sweep, SSE11/SSE12/SSE13 for the three bands, "" for idle and for
// the post-click phases (the native code changes a cue only when the phase
// differs from the previous frame).
func (r *Radar) Cue() string {
	switch r.Phase {
	case RadarIntro:
		return RadarBeep0
	case RadarNear:
		return RadarBeep1
	case RadarCloser:
		return RadarBeep2
	case RadarCheckpoint:
		return RadarBeep3
	}
	return ""
}

func (r *Radar) point() *RadarPoint {
	if r.Target < 0 || r.Target >= len(r.Points) {
		return nil
	}
	return &r.Points[r.Target]
}

func (r *Radar) Result() RadarResult { return r.result }

// Bands returns the selected row's bands, widest first.
func (r *Radar) Bands() [3]int {
	if p := r.point(); p != nil {
		return p.Bands
	}
	return [3]int{}
}

// BackCenter is the native 戻る hit centre: 0x50 inside the n_return blit.
func (r *Radar) BackCenter() image.Point {
	return image.Pt(radarBackX+radarBackInset, radarBackY+radarBackInset)
}

func distance(dx, dy int) int {
	n := dx*dx + dy*dy
	d := int(math.Sqrt(float64(n)))
	for (d+1)*(d+1) <= n {
		d++
	}
	for d > 0 && d*d > n {
		d--
	}
	return d
}

func (r *Radar) proximity() int {
	p := r.point()
	if p == nil {
		return 0
	}
	d := distance(r.Cursor.X-p.At.X, r.Cursor.Y-p.At.Y)
	level := 0
	// The native loop keeps the last band wider than the distance. ParseRadar
	// enforces descending bands so that this is also the tightest match.
	for i, band := range p.Bands {
		if band > d {
			level = i + 1
		}
	}
	return level
}

// Tick advances one frame and reports whether the screen is finished. This
// fuses the native update (0x423cc4, pointer sampling in phases 0..4 only) with
// the draw-side counters in 0x4238ff (phases 5 and 6).
func (r *Radar) Tick(cursor image.Point) bool {
	if r.Done {
		return true
	}
	r.Cursor = cursor
	switch r.Phase {
	case RadarIntro:
		// Phase 6: the gauge counter runs to 0xd8 and the needle rotates; no
		// pointer work happens until it ends.
		r.Blink++
		if r.Blink >= radarIntroEnd {
			r.Phase, r.Blink = RadarIdle, 0
		}
		return false
	case RadarFlash:
		// Phase 5 (0x42397c): the counter rises by 4 until 0x100, then the
		// screen tears down (0x423c54) and phase returns to 0.
		r.Blink += radarFlashStep
		if r.Blink >= radarFlashEnd {
			r.Done = true
		}
		return r.Done
	}
	level := r.proximity()
	r.Phase = RadarPhase(level)
	if level == 0 {
		// The native phase-0 branch stops the warning loop and clears the pulse.
		r.Blink = 0
	} else {
		r.Blink = (r.Blink + radarBlinkStep[level]) & radarBlinkMask
	}
	dx, dy := cursor.X-r.BackCenter().X, cursor.Y-r.BackCenter().Y
	if distance(dx, dy) < radarBackRadius {
		r.Phase = RadarAtBack
	}
	return false
}

// Click handles a button press; the original only tests the left bit. A
// checkpoint click writes result 1 and ends the screen, the 戻る dial writes
// result 2, and a click during the sweep just cancels the sweep.
func (r *Radar) Click(left bool) (RadarResult, bool) {
	if !left || r.Done {
		return RadarNone, false
	}
	switch r.Phase {
	case RadarIntro:
		// 0x423f27: back to phase 0, stop the gauge sound.
		r.Phase, r.Blink = RadarIdle, 0
		return RadarNone, false
	case RadarCheckpoint:
		// 0x423eed: 0x6c9dc6 = 1, pulse counter 0, phase 5. The flash then
		// runs to completion; Tick reports Done when it tears down.
		r.result = RadarTarget
		r.Phase = RadarFlash
		r.Blink = 0
		return RadarTarget, true
	case RadarAtBack:
		// 0x423f0a: 0x6c9dc6 = 2, clean up, resume the script.
		r.result = RadarBypass
		r.Done = true
		return RadarBypass, true
	}
	return RadarNone, false
}

// FlashAlpha is the white flash level during phase 5. The native draw keeps
// 0xff until the counter passes 0x64, then uses 0xff-2*(counter-0x80).
func (r *Radar) FlashAlpha() byte {
	if r.Phase != RadarFlash {
		return 0
	}
	if r.Blink <= 0x64 {
		return 255
	}
	a := 255 - (r.Blink-0x80)*2
	if a < 0 {
		return 0
	}
	if a > 255 {
		return 255
	}
	return byte(a)
}

// GlowAlpha is the reflected sawtooth opacity of the CUR1a pulse for bands
// 1..3. The native counter is masked to 0..0x1ff and mirrors after 0x100.
func (r *Radar) GlowAlpha() byte {
	if r.Phase < RadarNear || r.Phase > RadarCheckpoint {
		return 0
	}
	b := r.Blink & radarBlinkMask
	if b >= 0x100 {
		b = radarBlinkMask - b
	}
	if b > 255 {
		b = 255
	}
	return byte(b)
}

// Paint adds the screen's immutable layers. The native draw (0x4238ff) blits
// the selected background at the window origin, switches to n_return2 in
// phase 4, then draws the cursor and its glow. Phase 6 also draws the warning
// gauge; the shared layer format has no rotation, so the needle sits at its
// native pivot (0x1ea,0x168).
func (r *Radar) Paint(f *layers.Frame) {
	p := r.point()
	if p == nil {
		return
	}
	f.Add(layers.Sprite(p.Asset, 0, 0))
	back := RadarReturn
	if r.Phase == RadarAtBack {
		back = RadarReturnHot
	}
	f.Add(layers.Sprite(back, radarBackX, radarBackY))
	at := image.Pt(r.Cursor.X+radarCursorDX, r.Cursor.Y+radarCursorDY)
	f.Add(layers.Sprite(RadarCursor, at.X, at.Y))
	if a := r.GlowAlpha(); a > 0 {
		glow := layers.Sprite(RadarCursorGlow, at.X, at.Y)
		glow.Opacity = a
		f.Add(glow)
	}
	if r.Phase == RadarIntro {
		f.Add(layers.Sprite(RadarWarning, 0, 0))
		f.Add(layers.Sprite(RadarNeedle, radarGaugeX, radarGaugeY))
	}
	// Phase 5 draws the white confirmation over the live scene; the caller
	// applies FlashAlpha as a blend because layers have no additive flag.
}
