// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import "math"

// E-mote composition semantics shared by the software rasterizer. This file is
// a behavioural port of the siglus_rs E-mote renderer:
//
//   - crates/siglus_scene_vm/src/render_plan/emote.rs
//       (native_blend_index, plan_emote_draws, stencil_groups_for_sprite)
//   - crates/siglus_scene_vm/src/render/emote.rs
//       (native_blend_state, the per-draw stencil pass sequence, the feedback
//       history texture)
//   - vendor/eluna_rs/src/emote.rs
//       (build_feedback_history_sprite, apply_feedback_specialized_pass)
//
// The reference renders into an Rgba8Unorm target that is later sampled as a
// texture, so its colour blend is not unpremultiplied. The Go canvas is
// straight-alpha NRGBA; blend results are converted back to straight alpha at
// the end of a draw (see toStraight), which keeps the presented pixels
// equivalent while preserving the canvas contract.

// blendFactor mirrors wgpu::BlendFactor. Dst and OneMinusDst are per-channel
// destination colour; the alpha factors reference the alpha channel.
type blendFactor uint8

const (
	blendZero blendFactor = iota
	blendOne
	blendSrcAlpha
	blendOneMinusSrcAlpha
	blendDst
	blendOneMinusDst
)

type blendOp uint8

const (
	blendAdd blendOp = iota
	blendReverseSubtract
)

type blendComponent struct {
	src, dst blendFactor
	op       blendOp
}

type blendState struct {
	color, alpha blendComponent
}

// nativeBlendIndex maps a decoded-frame blend mode to its 0..5 pipeline slot.
// The high nibble (0x10, MODULATE2X) is stripped before the lookup; anything
// outside 0..=5 falls back to Normal.
func nativeBlendIndex(blendMode uint32) int {
	low := blendMode & 0xFF0F
	if low <= 5 {
		return int(low)
	}
	return 0
}

// nativeBlendState is the D3D fixed-function blend state used by the E-mote
// shader. Keep the factor/op table in sync with render/emote.rs.
func nativeBlendState(blendMode uint32) blendState {
	switch blendMode & 0xFF0F {
	case 1:
		return blendState{
			color: blendComponent{blendSrcAlpha, blendOne, blendAdd},
			alpha: blendComponent{blendZero, blendOne, blendAdd},
		}
	case 2, 5:
		return blendState{
			color: blendComponent{blendSrcAlpha, blendOne, blendReverseSubtract},
			alpha: blendComponent{blendZero, blendOne, blendAdd},
		}
	case 3:
		return blendState{
			color: blendComponent{blendDst, blendOneMinusSrcAlpha, blendAdd},
			alpha: blendComponent{blendZero, blendOne, blendAdd},
		}
	case 4:
		return blendState{
			color: blendComponent{blendOneMinusDst, blendOne, blendAdd},
			alpha: blendComponent{blendZero, blendOne, blendAdd},
		}
	default:
		return blendState{
			color: blendComponent{blendSrcAlpha, blendOneMinusSrcAlpha, blendAdd},
			alpha: blendComponent{blendOne, blendOneMinusSrcAlpha, blendAdd},
		}
	}
}

func blendFactorValue(f blendFactor, src, dst [4]float64, ch int) float64 {
	switch f {
	case blendZero:
		return 0
	case blendOne:
		return 1
	case blendSrcAlpha:
		return src[3]
	case blendOneMinusSrcAlpha:
		return 1 - src[3]
	case blendDst:
		return dst[ch]
	case blendOneMinusDst:
		return 1 - dst[ch]
	}
	return 0
}

// blendPixelFloat applies one blend state to straight-alpha RGBA colours.
// ReverseSubtract is dstFactor*dst - srcFactor*src (wgpu BlendOperation;
// eluna soft blend RevSubtract), not a swapped Add.
func blendPixelFloat(dst, src [4]float64, st blendState) [4]float64 {
	var out [4]float64
	for ch := 0; ch < 3; ch++ {
		srcTerm := blendFactorValue(st.color.src, src, dst, ch) * src[ch]
		dstTerm := blendFactorValue(st.color.dst, src, dst, ch) * dst[ch]
		if st.color.op == blendReverseSubtract {
			out[ch] = dstTerm - srcTerm
		} else {
			out[ch] = srcTerm + dstTerm
		}
	}
	srcTerm := blendFactorValue(st.alpha.src, src, dst, 3) * src[3]
	dstTerm := blendFactorValue(st.alpha.dst, src, dst, 3) * dst[3]
	if st.alpha.op == blendReverseSubtract {
		out[3] = dstTerm - srcTerm
	} else {
		out[3] = srcTerm + dstTerm
	}
	return out
}

// nativeTextureStage is the fragment pre-stage of emote.wgsl: MODULATE2X
// doubles RGB, modes 3/4 premultiply RGB by alpha, mode 5 inverts RGB. Alpha
// is left untouched.
func nativeTextureStage(c [4]float64, blendMode uint32) [4]float64 {
	out := c
	if blendMode&0xF0 == 0x10 {
		for i := 0; i < 3; i++ {
			out[i] = min(out[i]*2, 1)
		}
	}
	switch blendMode & 0xFF0F {
	case 3, 4:
		for i := 0; i < 3; i++ {
			out[i] *= c[3]
		}
	case 5:
		for i := 0; i < 3; i++ {
			out[i] = 1 - out[i]
		}
	}
	return out
}

// toStraight converts a blended colour from the reference's texture-space
// (non-unpremultiplied) convention to the straight-alpha canvas convention.
// A fully transparent result stays zeroed.
func toStraight(c [4]float64) [4]float64 {
	if c[3] <= 0 {
		return [4]float64{}
	}
	out := c
	for i := 0; i < 3; i++ {
		out[i] = c[i] / c[3]
	}
	return out
}

// composeShaderPixel is the full per-fragment pipeline for one E-mote texel:
// shader pre-stage followed by the native blend state, returned in straight
// alpha for the Go canvas.
func composeShaderPixel(dst, src [4]float64, blendMode uint32) [4]float64 {
	stage := nativeTextureStage(src, blendMode)
	return toStraight(blendPixelFloat(dst, stage, nativeBlendState(blendMode)))
}

// --- draw planning -----------------------------------------------------------

// drawPass mirrors eluna::EmoteDrawPass. MaskGeneration and
// StencilCompositeMask sprites only feed stencil groups; they are not colour
// draws.
type drawPass uint8

const (
	passNormal drawPass = iota
	passMaskGeneration
	passStencilCompositeMask
	passFiltered
)

// stencilSprite is the neutral, model-free view of one drawable used by the
// planner. key is the structural native draw key; parent is the nearest
// stencil-ready ancestor key.
type stencilSprite struct {
	key       string
	parent    string
	phase     int      // stencilType & 3
	composite bool     // stencilType & 4 (or a non-empty composite source list)
	sources   []string // composite mask source keys; empty means "own sprite"
	feedback  bool
	visible   bool
	opacity   float64
	pass      drawPass
	blend     uint32
	draw      spriteDraw
}

// stencilLayer is the layer-state view used to walk stencil ancestry.
type stencilLayer struct {
	key       string
	parent    string
	phase     int
	composite bool
	sources   []string
}

// stencilGroup is one stencil phase group: all sources are rasterised at the
// same reference value, then the reference advances (phase 1) or the group is
// applied at the final reference (phase 2).
type stencilGroup struct {
	phase   int
	sources []string
}

// plannedDraw is one colour draw in painter order.
type plannedDraw struct {
	sprite  stencilSprite
	blend   int
	groups  []stencilGroup
	initial uint32
	final   uint32
}

// planStencilGroups reproduces render_plan::emote::stencil_groups_for_sprite.
// The chain walks nearest-ancestor-first; each phase contributes one group per
// ancestor, and phase 1 advances the final reference by one (saturating 255).
func planStencilGroups(sprite stencilSprite, layers map[string]stencilLayer) ([]stencilGroup, uint32, uint32) {
	var chain []stencilLayer
	seen := make(map[string]bool)
	for cursor := sprite.parent; cursor != ""; {
		if seen[cursor] {
			break
		}
		seen[cursor] = true
		info, ok := layers[cursor]
		if !ok {
			break
		}
		if info.phase == 1 || info.phase == 2 {
			chain = append(chain, info)
		}
		cursor = info.parent
	}
	if len(chain) == 0 {
		return nil, 0, 0
	}
	var initial uint32
	for _, info := range chain {
		if info.phase == 2 {
			initial = 1
			break
		}
	}
	final := initial
	var groups []stencilGroup
	for _, phase := range [...]int{1, 2} {
		for _, info := range chain {
			if info.phase != phase {
				continue
			}
			keys := []string{info.key}
			if info.composite {
				keys = append([]string(nil), info.sources...)
			}
			groups = append(groups, stencilGroup{phase: phase, sources: keys})
			if phase == 1 {
				final = min(final+1, 255)
			}
		}
	}
	return groups, initial, final
}

// planEmoteDraws reproduces render_plan::emote::plan_emote_draws: visible,
// non-mask sprites in emission order, each with its stencil groups.
func planEmoteDraws(sprites []stencilSprite, layers map[string]stencilLayer) []plannedDraw {
	var draws []plannedDraw
	for _, s := range sprites {
		if !s.visible || s.opacity <= 0 {
			continue
		}
		if s.pass == passMaskGeneration || s.pass == passStencilCompositeMask {
			continue
		}
		groups, initial, final := planStencilGroups(s, layers)
		draws = append(draws, plannedDraw{
			sprite:  s,
			blend:   nativeBlendIndex(s.blend),
			groups:  groups,
			initial: initial,
			final:   final,
		})
	}
	return draws
}

// --- type-10 feedback --------------------------------------------------------

// feedbackRuntime is the per-layer feedback state advanced once per frame.
type feedbackRuntime struct {
	timespan float64
	decay    float64
	bounds   [4]float64
	active   bool
}

// advanceFeedback reproduces the active/decay decision of
// MMotionPlayer::StepFrameFeedback (sub_10352800).
func advanceFeedback(rt *feedbackRuntime, visible bool, deltaTicks float64) {
	rt.active = visible && deltaTicks != 0 && rt.timespan != 0
	if !rt.active {
		rt.decay = 0
		return
	}
	rt.decay = (deltaTicks / 60) / rt.timespan
}

// feedbackPowChannel is the per-channel decay used by the feedback pass.
func feedbackPowChannel(value, neutral, decay float64) float64 {
	base := max(max(value, 1)/neutral, 1e-300)
	return min(max(powSign(base, decay)*neutral, 0), 255)
}

func powSign(base, exponent float64) float64 {
	if base >= 0 {
		return math.Pow(base, exponent)
	}
	return -math.Pow(-base, exponent)
}

// feedbackSprite is the synthetic sprite that samples the previous frame.
type feedbackSprite struct {
	bounds   [4]float64
	width    float64
	height   float64
	centerX  float64
	centerY  float64
	scaleX   float64
	scaleY   float64
	rotation float64
	shearX   float64
	shearY   float64
	flipX    bool
	flipY    bool
	opacity  float64
	blend    uint32
	colors   [4]uint32
	z        float64
	position [3]float64
	root     [3]float64
}

// buildFeedbackSprite reproduces build_feedback_history_sprite: center is the
// authored bounds midpoint, width/height are absolute extents, and the sign
// of each authored extent becomes the sprite flip (scale sign / UV flip).
func buildFeedbackSprite(bounds [4]float64, timespan float64, blend uint32, colors [4]uint32, z, opacity float64, visible bool) (feedbackSprite, bool) {
	width := bounds[2] - bounds[0]
	height := bounds[3] - bounds[1]
	if !isFinite(width) || !isFinite(height) || math.Abs(width) <= 1e-8 || math.Abs(height) <= 1e-8 {
		return feedbackSprite{}, false
	}
	return feedbackSprite{
		bounds: bounds, width: math.Abs(width), height: math.Abs(height),
		centerX: (bounds[0] + bounds[2]) * 0.5, centerY: (bounds[1] + bounds[3]) * 0.5,
		scaleX: boolSign(width >= 0), scaleY: boolSign(height >= 0),
		flipX: width < 0, flipY: height < 0,
		opacity: opacity, blend: blend, colors: colors, z: z,
	}, visible && math.Abs(timespan) > 1e-8
}

// applyFeedbackDecay reproduces the transform/opacity/colour decay of
// apply_feedback_specialized_pass for one active feedback layer.
func applyFeedbackDecay(s *feedbackSprite, decay float64) {
	if s.rotation >= 180 {
		s.rotation = 360 - (360-s.rotation)*decay
	} else {
		s.rotation *= decay
	}
	if math.Abs(s.width) > 1e-8 {
		s.scaleX = powSign(s.scaleX*32/math.Abs(s.width), decay)
	}
	if math.Abs(s.height) > 1e-8 {
		s.scaleY = powSign(s.scaleY*32/math.Abs(s.height), decay)
	}
	s.shearX *= decay
	s.shearY *= decay
	for i := range s.position {
		s.position[i] = s.root[i] + (s.position[i]-s.root[i])*decay
	}
	s.opacity = min(max(math.Pow(max(s.opacity, 1.0/255), decay), 0), 1)
	neutral := 255.0
	if s.blend&0xF0 == 0x10 {
		neutral = 128
	}
	for i, packed := range s.colors {
		r := feedbackPowChannel(float64(packed>>24&0xff), neutral, decay)
		g := feedbackPowChannel(float64(packed>>16&0xff), neutral, decay)
		b := feedbackPowChannel(float64(packed>>8&0xff), neutral, decay)
		a := feedbackPowChannel(float64(packed&0xff), 255, decay)
		s.colors[i] = uint32(math.Round(r))<<24 | uint32(math.Round(g))<<16 | uint32(math.Round(b))<<8 | uint32(math.Round(a))
	}
}

func boolSign(positive bool) float64 {
	if positive {
		return 1
	}
	return -1
}

func isFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
