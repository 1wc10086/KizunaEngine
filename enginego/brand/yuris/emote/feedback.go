// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"image"
)

// Type-10 Feedback rendering.
//
// A Feedback layer samples the previous framebuffer through a synthetic sprite
// and decays its transform/opacity/colour each frame (eluna
// apply_feedback_specialized_pass). The Go canvas is the framebuffer, so the
// previous frame is retained in feedbackHistory and sampled by the rasterizer.
//
// Lifecycle is held by the player (Player.feedback) and by each poseLayer
// (feedbackBounds / composite mask lists are parsed in model.go). No package
// registry is used, so a Fork starts with a fresh history.

// feedbackHistory retains the previous frame's pixels.
type feedbackHistory struct {
	img   image.NRGBA
	valid bool
}

func (h *feedbackHistory) push(canvas *image.NRGBA) {
	if canvas == nil || canvas.Bounds().Empty() {
		h.valid = false
		return
	}
	if h.img.Bounds() != canvas.Bounds() {
		h.img = *image.NewNRGBA(canvas.Bounds())
	}
	copy(h.img.Pix, canvas.Pix)
	h.valid = true
}

func (h *feedbackHistory) texture() (*image.NRGBA, bool) {
	if !h.valid {
		return nil, false
	}
	return &h.img, true
}

// feedbackPlayerState is held on Player and lazily initialized by the render
// side. Fork resets the pointer so a copy never shares the template's history.
type feedbackPlayerState struct {
	enabled bool
	history feedbackHistory
}

func (p *Player) feedbackState() *feedbackPlayerState {
	if p.feedback == nil {
		p.feedback = &feedbackPlayerState{}
	}
	return p.feedback
}

func (p *Player) feedbackEnabled() bool { return p.feedback != nil && p.feedback.enabled }

// HasFeedbackLayers reports whether the model contains a type-10 Feedback
// layer. The Siglus entry uses it to opt in without touching YU-RIS players.
func (p *Player) HasFeedbackLayers() bool {
	if p.model == nil {
		return false
	}
	_, ok := p.model.warnings[layerKindFeedback]
	return ok
}

// ResetFeedback clears the previous-frame history.
// Called when a Siglus E-mote timeline is stopped or restarted so a stale
// echo cannot leak across unrelated poses.
func (p *Player) ResetFeedback() {
	if p.feedback == nil {
		return
	}
	p.feedback.history.valid = false
}

// SetFeedbackEnabled turns on previous-frame sampling for this player.
func (p *Player) SetFeedbackEnabled(enabled bool) { p.feedbackState().enabled = enabled }

// captureFeedbackHistory retains the frame just rendered. It runs at the end of
// drawSprites so the next frame samples this one; the first frame has no
// history, matching the reference ("no prior framebuffer yet").
func (p *Player) captureFeedbackHistory() {
	if !p.feedbackEnabled() || p.canvas == nil {
		return
	}
	p.feedbackState().history.push(p.canvas)
}

func (p *Player) feedbackTexture() (*image.NRGBA, bool) {
	if !p.feedbackEnabled() {
		return nil, false
	}
	return p.feedbackState().history.texture()
}

// feedbackDraw builds the synthetic sprite for a kind==10 layer. Spatial
// definition (eluna build_feedback_history_sprite +
// apply_feedback_specialized_pass):
//
//   - center = authored screenBounds midpoint ((l+r)/2,(t+b)/2) in layer
//     model space; width/height are absolute extents. The Go quad is the
//     bounds rectangle itself (sorted), transformed by the decayed world
//     matrix; for positive bounds this is identical to eluna's
//     center-pivot sprite (scale=+1, rotation=0) under the same matrix.
//   - Negative authored extents: eluna flips UV (uv_left/right swapped) and
//     sprite scale sign about center. The rectangle as a set is unchanged,
//     so Go sorts the quad and flips sampling via quadFlipX/quadFlipY.
//   - Decay root = motion-scope root layer's raw position (eluna
//     root_positions[path==motion_scope_root_path], fallback own position),
//     carried in poseContext.motionRoot (canvas space here, minus view to
//     world). Position decays root+(pos-root)*decay on x,y,z.
//
// It returns false when feedback is disabled, no history exists yet, or the
// model did not publish screenBounds.
func (p *Player) feedbackDraw(l *poseLayer, s poseState, ctx poseContext, f poseSample, env emoteDrawEnv) (stencilComposedDraw, bool) {
	if l.kind != 10 || !p.feedbackEnabled() || !f.drawable || !l.hasFeedbackBounds {
		return stencilComposedDraw{}, false
	}
	timespan := 0.0
	if s.hasFeedbackTimespan {
		timespan = s.feedbackTimespan
	}
	tex, ok := p.feedbackTexture()
	if !ok {
		return stencilComposedDraw{}, false
	}
	// Eluna StepFrameFeedback (sub_10352800) decays the CURRENT frame's
	// linear_state/colors/opacity/raw_position exactly once per evaluation;
	// there is no persistent sprite to compound. Build fresh from the
	// current sample every call (the previous cached-sprite version decayed
	// the first frame's values again each frame, and a single inactive frame
	// permanently zeroed opacity).
	built, ok := buildFeedbackSprite(l.feedbackBounds, timespan, uint32(s.blend), s.colors, ctx.z, ctx.alpha, f.drawable)
	if !ok {
		return stencilComposedDraw{}, false
	}
	built.scaleX = s.linear.sx
	built.scaleY = s.linear.sy
	built.rotation = s.linear.angle
	built.shearX = s.linear.shx
	built.shearY = s.linear.shy
	built.flipX = s.linear.flipX
	built.flipY = s.linear.flipY
	// World position = canvas translation minus the view offset.
	viewX := float64(p.w)/2 - p.origin[0]
	viewY := float64(p.h)/2 - p.origin[1]
	built.position = [3]float64{ctx.matrix.x - viewX, ctx.matrix.y - viewY, ctx.z}
	// Decay root = motion-scope root raw position (canvas holder minus
	// view); unset holder (direct unit constructions) falls back to own
	// position, matching eluna's unwrap_or(raw_position).
	built.root = built.position
	if ctx.motionRoot != nil && ctx.motionRoot.isSet {
		built.root = [3]float64{ctx.motionRoot.pos[0] - viewX, ctx.motionRoot.pos[1] - viewY, ctx.motionRoot.pos[2]}
	}
	runtime := feedbackRuntime{timespan: timespan, bounds: l.feedbackBounds}
	advanceFeedback(&runtime, f.drawable, p.frameDelta)
	if !runtime.active {
		return stencilComposedDraw{}, false
	}
	applyFeedbackDecay(&built, runtime.decay)
	if built.opacity <= 0 {
		return stencilComposedDraw{}, false
	}
	// Rebuild the world matrix from the decayed linear channels + position,
	// then re-apply the view (world -> canvas). The authored bounds quad is in
	// the layer's model space, so it is transformed by the same world matrix.
	linear := linearPose{
		sx: built.scaleX, sy: built.scaleY, angle: built.rotation,
		shx: built.shearX, shy: built.shearY,
		flipX: built.flipX, flipY: built.flipY,
	}
	world := linear.matrix(l.order)
	world.x, world.y = built.position[0], built.position[1]
	view := identity
	view.x, view.y = viewX, viewY
	matrix := view.then(world)
	rect := tex.Bounds()
	// Rasterizer quad must be sorted; negative authored extents flip sampling.
	b := l.feedbackBounds
	sortedQuad := [4]float64{
		min(b[0], b[2]), min(b[1], b[3]),
		max(b[0], b[2]), max(b[1], b[3]),
	}
	// Type-10 is the final specialized pass: it is NOT clipped by ancestor
	// stencil groups, type-7 clip rects, type-12 wipe or ancestor canvas
	// clip intersections. Only the canvas bounds gate the quad raster.
	// (env is therefore intentionally unused for the feedback draw.)
	_ = env
	clipRect := rect
	if p.canvas != nil {
		clipRect = p.canvas.Bounds()
	}
	return stencilComposedDraw{
		draw: spriteDraw{
			tex: tex, icon: Icon{Rect: rect, OriginX: 0, OriginY: 0},
			matrix: matrix, clip: clipRect, z: built.z,
			opacity: built.opacity, colors: built.colors, blend: int(built.blend),
			quadFlipX: b[2] < b[0], quadFlipY: b[3] < b[1],
		},
		label:    l.label,
		feedback: true,
		hasQuad:  true,
		quad:     sortedQuad,
	}, true
}
