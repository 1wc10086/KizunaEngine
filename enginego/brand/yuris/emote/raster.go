// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"cmp"
	"image"
	"math"
	"slices"
)

// Rendering stays in logical pixels. A reusable target and a hard sample
// budget bound work even when a damaged model puts hundreds of huge meshes on
// screen. The game compositor only sees the final straight-alpha layer.
const maxRasterSamples = 24 << 20

func (p *Player) drawSprites() {
	// Siglus specialized passes share the stencil-capable motion evaluation.
	// Legacy players without stencil opt-in keep their original raster path.
	if p.usesScopedDraws() && p.drawSpritesStencil() {
		p.captureFeedbackHistory()
		p.publishGroundPositions()
		return
	}
	p.buildDraws()
	budget := maxRasterSamples
	for i := range p.draws {
		d := &p.draws[i]
		if d.meshA == nil {
			d.drawFlat(p.canvas, &budget)
		} else {
			d.drawMesh(p.canvas, &budget)
		}
		if budget <= 0 {
			break
		}
	}
	p.captureFeedbackHistory()
}

func (p *Player) usesScopedDraws() bool {
	// Siglus always goes through the scoped walk: it is the only path that
	// runs the native specialized pass sequence (ground/Anchor/MeshChain/
	// Camera/Shape/nested players). YU-RIS keeps the historical raster path
	// unless stencil masks opt in.
	return p.model != nil && (p.siglus || p.model.stencilClip)
}

func quadBounds(a affine, l, t, r, b float64, clip image.Rectangle) image.Rectangle {
	x0, y0 := a.point(l, t)
	x1, y1 := a.point(l, b)
	x2, y2 := a.point(r, t)
	x3, y3 := a.point(r, b)
	return pixelBounds(min(x0, x1, x2, x3), min(y0, y1, y2, y3),
		max(x0, x1, x2, x3), max(y0, y1, y2, y3), clip)
}

func pixelBounds(x0, y0, x1, y1 float64, clip image.Rectangle) image.Rectangle {
	if math.IsNaN(x0) || math.IsNaN(y0) || math.IsNaN(x1) || math.IsNaN(y1) ||
		x0 >= float64(clip.Max.X) || y0 >= float64(clip.Max.Y) || x1 <= float64(clip.Min.X) || y1 <= float64(clip.Min.Y) {
		return image.Rectangle{}
	}
	return image.Rect(int(max(float64(clip.Min.X), math.Floor(x0))),
		int(max(float64(clip.Min.Y), math.Floor(y0))),
		int(min(float64(clip.Max.X), math.Ceil(x1))), int(min(float64(clip.Max.Y), math.Ceil(y1))))
}

func (d *spriteDraw) drawFlat(dst *image.NRGBA, budget *int) {
	inv, ok := d.matrix.inverse()
	if !ok {
		return
	}
	w, h := float64(d.icon.Rect.Dx()), float64(d.icon.Rect.Dy())
	ox, oy := d.icon.OriginX, d.icon.OriginY
	box := quadBounds(d.matrix, -ox, -oy, w-ox, h-oy, d.clip)
	n := box.Dx() * box.Dy()
	if n > *budget {
		*budget = 0
		return
	}
	*budget -= n
	colors := d.cornerColors()
	for y := box.Min.Y; y < box.Max.Y; y++ {
		mx, my := inv.point(float64(box.Min.X)+.5, float64(y)+.5)
		px, py := mx+ox, my+oy
		for x := box.Min.X; x < box.Max.X; x++ {
			if !d.clipModel(mx, my) && px >= 0 && py >= 0 && px < w && py < h {
				d.pixel(dst.Pix[dst.PixOffset(x, y):], px/w, py/h, colors)
			}
			px, py = px+inv.a, py+inv.b
			mx, my = mx+inv.a, my+inv.b
		}
	}
}

// clipRectHit reports whether a model-space point fails the clip rect.
func clipRectHit(enabled bool, rect [4]float64, x, y float64) bool {
	if !enabled {
		return false
	}
	return x < rect[0] || y < rect[1] || x > rect[2] || y > rect[3]
}

// clipModel reports whether a model-space point fails the propagated type-7
// clip rect (strict outside => discard), matching emote.wgsl's clip_rect test.
func (d *spriteDraw) clipModel(x, y float64) bool {
	return clipRectHit(d.hasClipRect, d.clipRect, x, y)
}

// drawQuadFlat rasterises an authored model-space quad (type-10 feedback)
// through the full history texture. u/v come from the quad, not the icon rect.
func (d *spriteDraw) drawQuadFlat(dst *image.NRGBA, quad [4]float64, budget *int) {
	inv, ok := d.matrix.inverse()
	if !ok {
		return
	}
	x0, y0, x1, y1 := quad[0], quad[1], quad[2], quad[3]
	if x1 <= x0 || y1 <= y0 {
		return
	}
	box := quadBounds(d.matrix, x0, y0, x1, y1, d.clip)
	n := box.Dx() * box.Dy()
	if n > *budget {
		*budget = 0
		return
	}
	*budget -= n
	colors := d.cornerColors()
	for y := box.Min.Y; y < box.Max.Y; y++ {
		px, py := inv.point(float64(box.Min.X)+.5, float64(y)+.5)
		for x := box.Min.X; x < box.Max.X; x++ {
			if !d.clipModel(px, py) {
				u := (px - x0) / (x1 - x0)
				v := (py - y0) / (y1 - y0)
				// 负 authored bounds：采样沿该轴翻转（eluna uv 翻转）；quad 本身已排序。
				if d.quadFlipX {
					u = 1 - u
				}
				if d.quadFlipY {
					v = 1 - v
				}
				if u >= 0 && v >= 0 && u <= 1 && v <= 1 {
					d.pixel(dst.Pix[dst.PixOffset(x, y):], u, v, colors)
				}
			}
			px, py = px+inv.a, py+inv.b
		}
	}
}

type vertex struct{ x, y, u, v float64 }

func (d *spriteDraw) drawMesh(dst *image.NRGBA, budget *int) {
	m := d.meshA
	// Two shared rows are sufficient; adjacent triangles use exactly the same
	// vertices and half-open edges, so no seam gets blended twice.
	// 行宽按网格细分动态分配（旧固定 [33] 在 nx>32 时越界 panic）。
	rows := [2][]vertex{make([]vertex, m.nx+1), make([]vertex, m.nx+1)}
	w, h := float64(d.icon.Rect.Dx()), float64(d.icon.Rect.Dy())
	for j := 0; j <= m.ny && *budget > 0; j++ {
		row := rows[j&1]
		v := float64(j) / float64(m.ny)
		for i := 0; i <= m.nx; i++ {
			u := float64(i) / float64(m.nx)
			x, y := m.at(u, v)
			if d.meshB != nil {
				bx, by := d.meshB.at(u, v)
				x, y = lerp(x, bx, d.meshT), lerp(y, by, d.meshT)
			}
			x, y = d.matrix.point(x*w-d.icon.OriginX, y*h-d.icon.OriginY)
			row[i] = vertex{x, y, u, v}
		}
		if j == 0 {
			continue
		}
		prev := rows[(j-1)&1]
		colors := d.cornerColors()
		for i := 0; i < m.nx && *budget > 0; i++ {
			d.triangle(dst, prev[i], prev[i+1], row[i], colors, budget)
			d.triangle(dst, prev[i+1], row[i+1], row[i], colors, budget)
		}
	}
}

func (m *bezierPatch) at(u, v float64) (x, y float64) {
	bu, bv := cubicWeights(u), cubicWeights(v)
	for j, b := range bv {
		for i, a := range bu {
			point := m.xy[j*4+i]
			x += a * b * point[0]
			y += a * b * point[1]
		}
	}
	return
}

func cubicWeights(t float64) [4]float64 {
	s := 1 - t
	return [4]float64{s * s * s, 3 * s * s * t, 3 * s * t * t, t * t * t}
}

type edgePlane struct {
	dx, dy, c float64
	closed    bool
}

func edge(a, b vertex) edgePlane {
	dx, dy := b.x-a.x, b.y-a.y
	return edgePlane{-dy, dx, dy*a.x - dx*a.y, dy < 0 || dy == 0 && dx > 0}
}

func (e edgePlane) at(x, y float64) float64 { return e.dx*x + e.dy*y + e.c }
func (e edgePlane) covers(v float64) bool   { return v > 0 || v == 0 && e.closed }

func (d *spriteDraw) triangle(dst *image.NRGBA, a, b, c vertex, colors [4][4]float64, budget *int) {
	e := edge(a, b)
	area := e.at(c.x, c.y)
	if math.IsNaN(area) || math.IsInf(area, 0) || math.Abs(area) < 1e-8 {
		return
	}
	if area < 0 {
		b, c, area = c, b, -area
	}
	box := pixelBounds(min(a.x, b.x, c.x), min(a.y, b.y, c.y), max(a.x, b.x, c.x), max(a.y, b.y, c.y), d.clip)
	n := box.Dx() * box.Dy()
	if n > *budget {
		*budget = 0
		return
	}
	*budget -= n
	ea, eb, ec := edge(b, c), edge(c, a), edge(a, b)
	invArea := 1 / area
	// Per-fragment type-7 clip: inverse-map the pixel to model space.
	clip := d.hasClipRect
	var model affine
	if clip {
		model, clip = d.matrix.inverse()
	}
	for y := box.Min.Y; y < box.Max.Y; y++ {
		xf, yf := float64(box.Min.X)+.5, float64(y)+.5
		w0, w1, w2 := ea.at(xf, yf), eb.at(xf, yf), ec.at(xf, yf)
		var mx, my float64
		if clip {
			mx, my = model.point(xf, yf)
		}
		for x := box.Min.X; x < box.Max.X; x++ {
			if ea.covers(w0) && eb.covers(w1) && ec.covers(w2) && !clipRectHit(clip, d.clipRect, mx, my) {
				u := (w0*a.u + w1*b.u + w2*c.u) * invArea
				v := (w0*a.v + w1*b.v + w2*c.v) * invArea
				d.pixel(dst.Pix[dst.PixOffset(x, y):], u, v, colors)
			}
			w0, w1, w2 = w0+ea.dx, w1+eb.dx, w2+ec.dx
			mx, my = mx+model.a, my+model.b
		}
	}
}

func (d *spriteDraw) cornerColors() (out [4][4]float64) {
	for i, rgba := range d.colors {
		for c := 0; c < 4; c++ {
			out[i][c] = float64(rgba>>((3-c)*8)&255) / 255
		}
		out[i][3] *= d.opacity
	}
	return
}

func (d *spriteDraw) pixel(dst []byte, u, v float64, colors [4][4]float64) {
	// Sample the authored atlas (not a crop enlarged into an isolated texture).
	// Coordinates are at pixel centers; clamp only at the full page edge.
	r := d.icon.Rect
	x, y := float64(r.Min.X)+u*float64(r.Dx())-.5, float64(r.Min.Y)+v*float64(r.Dy())-.5
	bounds := d.tex.Bounds()
	x, y = bounded(x, float64(bounds.Min.X), float64(bounds.Max.X-1)), bounded(y, float64(bounds.Min.Y), float64(bounds.Max.Y-1))
	x0, y0 := int(math.Floor(x)), int(math.Floor(y))
	x1, y1 := min(x0+1, bounds.Max.X-1), min(y0+1, bounds.Max.Y-1)
	a, b, c, e := d.tex.PixOffset(x0, y0), d.tex.PixOffset(x1, y0), d.tex.PixOffset(x0, y1), d.tex.PixOffset(x1, y1)
	fx, fy := x-float64(x0), y-float64(y0)
	px := d.tex.Pix
	sample := func(i int) float64 {
		top := lerp(float64(px[a+i]), float64(px[b+i]), fx)
		bottom := lerp(float64(px[c+i]), float64(px[e+i]), fx)
		return lerp(top, bottom, fy) / 255 * lerp(lerp(colors[0][i], colors[1][i], u), lerp(colors[2][i], colors[3][i], u), v)
	}
	sa := sample(3)
	// Stencil wipe (type-12): modulate the fragment alpha before the discard,
	// matching emote.wgsl's `c.a = clamp(c.a * wipe.x + wipe.y, 0, 1)`.
	if d.wipe[2] > 0.5 {
		sa = bounded(sa*d.wipe[0]+d.wipe[1], 0, 1)
	}
	// Rust emote.wgsl 的 alpha discard 阈值是 a<=0.003；旧的 64/255 会吃掉
	// 发丝等低 alpha 边缘像素。
	if sa <= 0.003 {
		return
	}
	// native_blend_index masks the MODULATE2X bit; anything outside 0..5 is
	// Normal. Using it here keeps the low nibble and bit 8+ consistent.
	mode := nativeBlendIndex(uint32(d.blend))
	da := float64(dst[3]) / 255
	rgb := [3]float64{sample(0), sample(1), sample(2)}
	if d.blend&0xf0 == 0x10 {
		for i := range rgb {
			rgb[i] = min(rgb[i]*2, 1)
		}
	}
	if mode == 0 || mode > 5 {
		outA := sa + da*(1-sa)
		for i, v := range rgb {
			dst[i] = quantize((v*sa + float64(dst[i])/255*da*(1-sa)) / outA)
		}
		dst[3] = quantize(outA)
		return
	}
	for i, v := range rgb {
		old := float64(dst[i]) / 255
		switch mode {
		case 1:
			old += v * sa
		case 2:
			old -= v * sa
		case 3:
			old *= v*sa + (1 - sa)
		case 4:
			old += v * sa * (1 - old)
		case 5:
			old -= (1 - v) * sa
		}
		dst[i] = quantize(old)
	}
}

func quantize(v float64) uint8 { return uint8(bounded(v, 0, 1)*255 + .5) }

// --- stencilType mask clipping (Siglus; gated, see model.go) ---
//
// Rust semantics (eluna stencil_phase = stencilType&3, render_plan
// stencil_groups, render/emote.rs): a drawable under stencil ancestors is
// clipped by their masks — phase 1 keeps pixels inside the mask's alpha,
// phase 2 keeps pixels outside it. Every colour draw owns an independent
// stencil buffer: it is cleared to the draw's initial reference, phase-1
// groups increment coverage at the running reference, phase-2 groups
// decrement coverage at the final reference, and only texels whose stencil
// value equals the final reference receive colour. Mask-generation writers
// (phase != 0) feed other draws' groups but are never colour draws.
//
// Composite-mask owners (stencilType&4) resolve their authored source list
// when the model publishes it (poseLayer label lookup); without it the
// owner's own sprite is used. The scene walk below mirrors pose.go
// drawLayer/drawMotion (same sample/transform calls) but records each draw's
// stencil ancestor stack. It only runs when the model opted in, so YU-RIS
// rendering is untouched.

func (p *Player) SetStencilClipEnabled(enabled bool) {
	if p.model != nil {
		p.model.stencilClip = enabled
		p.dirty = true
	}
}

func (p *Player) StencilClipEnabled() bool {
	return p.model != nil && p.model.stencilClip
}

// AlphaHitTest reports whether the last rendered canvas has any alpha
// at (x,y) (canvas coordinates). Call Render first; a stale canvas
// answers for the previous frame.
func (p *Player) AlphaHitTest(x, y int32) bool {
	if p.canvas == nil || x < 0 || y < 0 || int(x) >= p.w || int(y) >= p.h {
		return false
	}
	return p.canvas.Pix[p.canvas.PixOffset(int(x), int(y))+3] > 0
}

type stencilWalk struct {
	draws            []stencilComposedDraw
	budget           int
	frames           motionFrameHistory
	emitters         []motionParticleEmitter
	particleScreen   *[4]float64
	particleDelta    float64
	drawingParticles bool
	// pending holds deferred type-3 child players for the current scope walk.
	pending []pendingNestedMotion
}

type motionParticleEmitter struct {
	layer   *motionLayerPose
	clip    image.Rectangle
	stencil []stencilAncestor
	env     emoteDrawEnv
}

func (p *Player) buildStencilDraws() []stencilComposedDraw {
	view := identity
	view.x = float64(p.w)/2 - p.origin[0]
	view.y = float64(p.h)/2 - p.origin[1]
	root := poseContext{matrix: view, linear: linearPose{sx: 1, sy: 1}, alpha: 1, clip: p.canvas.Bounds(), motionRoot: &motionRootState{}}
	walk := stencilWalk{budget: maxModelNodes, frames: motionFrameHistory{previous: p.motionFrames}}
	p.beginSpecializedFrame()
	if p.siglus && (p.model.hasAnchorLayers || p.model.hasParticleLayers || p.model.hasModelLayers) {
		walk.frames.next = make(map[motionFrameKey]poseSample, len(p.motionFrames))
	}
	p.model3d.beginFrame()
	p.drawMotionStencil(&walk, p.base, p.baseClock, root, 0, "", "", "", nil, emoteDrawEnv{})
	// StepFrameParticle runs after all ordinary/nested Model scopes. Children
	// can add their own emitters, which the same queue will visit once.
	if p.siglus && p.model.hasParticleLayers {
		walk.particleDelta = p.particles.beginPass(p)
		walk.drawingParticles = true
		for i := 0; i < len(walk.emitters); i++ {
			emitter := walk.emitters[i]
			p.particles.drawEmitter(p, &walk, emitter.layer, emitter.clip, emitter.layer.depth, emitter.stencil, emitter.env)
		}
	}
	p.motionFrames = walk.frames.next
	out := walk.draws
	for i := range out {
		d := &out[i]
		d.groups, d.initial, d.final = stencilGroupsFromStack(d.ancestors, out)
		d.ancestors = nil
	}
	// The native Feedback specialized pass runs after Particle, so feedback
	// draws form a separate last pass instead of being z-sorted into the scene.
	normal := out[:0]
	var feedback []stencilComposedDraw
	for _, d := range out {
		if d.feedback {
			feedback = append(feedback, d)
		} else {
			normal = append(normal, d)
		}
	}
	less := func(a, b stencilComposedDraw) int {
		if a.draw.z < b.draw.z {
			return -1
		}
		if a.draw.z > b.draw.z {
			return 1
		}
		return cmp.Compare(a.slot, b.slot)
	}
	slices.SortStableFunc(normal, less)
	slices.SortStableFunc(feedback, less)
	return append(normal, feedback...)
}

func (p *Player) drawMotionStencil(walk *stencilWalk, key motionKey, now float64, ctx poseContext, depth int, path, slot, drawPrefix string, stack []stencilAncestor, env emoteDrawEnv) {
	m := p.model.motions[key]
	if m == nil || depth >= maxSceneDepth || walk.budget <= 0 {
		return
	}
	scope := make(stencilMotionScope)
	pose := p.stepMotionPose(m, now, ctx, depth, &walk.budget, path, slot, walk.frames)
	ranks := m.emissionRanks(m.at(now))
	for i := range pose.layers {
		frame := &pose.layers[i]
		frame.motion = key
		rank := i
		if ranks != nil {
			rank = ranks[frame.layer.rank]
		}
		frame.drawOrder = emoteLayerPath(drawPrefix, motionSlotIndex(uint64(rank)))
	}
	if p.model3d != nil {
		p.model3d.beginScope(m.at(now))
		viewX, viewY := float64(p.w)/2-p.origin[0], float64(p.h)/2-p.origin[1]
		for i := range pose.layers {
			p.model3d.noteLayer(&pose.layers[i], viewX, viewY)
		}
		p.model3d.endScope()
	}
	if p.siglus {
		// State-only passes after the base StepFrame: Camera then Shape.
		p.recordSpecializedScope(&pose)
	}
	pendingStart := len(walk.pending)
	cursor := 0
	for _, l := range m.layers {
		p.drawLayerStencil(walk, l, &pose, &cursor, ctx.clip, depth+1, stack, env, scope)
	}
	// Native sub_10331060 resolves nested MMotionPlayers only after every base
	// layer of this scope has finalized (direction mode 4 may name a sibling).
	pendingEnd := len(walk.pending)
	for i := pendingStart; i < pendingEnd; i++ {
		p.resolveNestedMotion(walk, walk.pending[i], &pose)
	}
	walk.pending = walk.pending[:pendingStart]
}

// drawLayerStencil consumes resolved StepFrame poses and records the stencil
// ancestor stack, type-7 clip, type-12 wipe, and type-10 feedback draws.
func (p *Player) drawLayerStencil(walk *stencilWalk, l *poseLayer, pose *motionPose, cursor *int, clip image.Rectangle, depth int, stack []stencilAncestor, env emoteDrawEnv, scope stencilMotionScope) {
	// An empty clip does not prune the subtree: type-10
	// feedback is not ancestor-clip clipped (final pass), and ordinary
	// sprites on an empty clip simply rasterise to nothing.
	if depth >= maxSceneDepth || *cursor == len(pose.layers) || len(walk.draws) >= maxDrawItems {
		return
	}
	layerIndex := *cursor
	*cursor++
	frame := &pose.layers[layerIndex]
	_, duplicateLabel := scope[l.label]
	registerSource := l.label != "" && !duplicateLabel
	if registerSource {
		// Reserve the first authored match, even if it has no draw this
		// frame. A duplicate label cannot impersonate an invisible source.
		scope[l.label] = stencilDrawRange{}
	}
	f := frame.sample
	s := f.state
	ctx := frame.context
	ctx.clip = clip
	if p.siglus && l.kind == 7 && f.drawable && ctx.alpha > 0 {
		ctx.clip = nativeMotionClip(ctx, s.clipOffset)
	} else if !p.siglus && l.haveClip {
		ctx.clip = ctx.clip.Intersect(quadBounds(ctx.matrix, l.clip[0], l.clip[1], l.clip[2], l.clip[3], ctx.clip))
		env = env.withClip(l.clip)
	}
	if p.siglus && p.model.hasParticleLayers {
		if l.hasFeedbackBounds && !walk.drawingParticles && walk.particleScreen == nil {
			walk.particleScreen = &l.feedbackBounds
		}
		if l.particle != nil {
			walk.emitters = append(walk.emitters, motionParticleEmitter{
				layer: frame, clip: ctx.clip, stencil: stack, env: env,
			})
		}
	}
	// Type-12 stencil wipe applies to this layer and its descendants.
	if p.model.stencilClip && l.kind == 12 && s.hasWipe {
		env.wipe = [3]float64{}
		if s.wipeEnabled {
			env.wipe = [3]float64{s.wipeScale, s.wipeBias, 1}
		}
	}
	// Ready stencil ancestor proxy: valid frame (drawable sample) with a
	// nonzero phase. Container layers push their phase for descendants even
	// when they draw nothing themselves.
	phase := 0
	wipeGate := true
	if p.model.stencilClip && l.stencil&3 != 0 && f.drawable {
		phase = l.stencil & 3
		if l.kind == 12 && s.hasWipe && s.wipeEnabled {
			// sub_103390C0：反向 type-12 wipe 仅交换低两位 stencil phase，
			// bit2（composite owner）不动。
			if s.wipeReverse {
				switch phase {
				case 1:
					phase = 2
				case 2:
					phase = 1
				}
			}
			// drawable_gate：scale<=1-eps 且 bias+scale>=eps 才可绘制。
			wipeGate = s.wipeScale <= 1-1.1920929e-07 && s.wipeBias+s.wipeScale >= 1.1920929e-07
			if !wipeGate {
				phase = 0
			}
		}
	}
	// The ancestor stack carries this layer's phase for descendants. A
	// container that draws nothing still contributes its phase (with no
	// source), matching the reference's layer-state chain.
	childStack := stack
	composite := l.kind == 12 && l.stencil&4 != 0
	// Native +732 exists only for types 0/3/10/12; other ready ancestors
	// terminate the stencil-parent chain below them.
	noDrawFrame := !(l.kind == 0 || l.kind == 3 || l.kind == 10 || l.kind == 12)
	if phase != 0 {
		// index -1: a container with no drawable of its own contributes
		// its phase but no stencil source.
		childStack = append(append([]stencilAncestor(nil), stack...), stencilAncestor{
			phase: phase, index: -1, composite: composite, sources: l.compositeMask,
			scope: scope, noDrawFrame: noDrawFrame,
		})
	}
	if f.drawable && l.kind == 3 && (!p.siglus || ctx.alpha > 0) {
		if nested, ok := nestedMotion(s.source, s.icon); ok {
			// Defer the child MMotionPlayer until this scope's base pass is
			// complete; the label reservation at the top of this function
			// keeps duplicate detection identical to the inline walk.
			walk.pending = append(walk.pending, pendingNestedMotion{
				key: nested, layerPath: frame.path, slot: frame.slot, drawOrder: frame.drawOrder,
				parentTime: frame.time, frame: *frame,
				ctx:   p.nestedContext(pose, layerIndex, ctx.clip),
				stack: childStack, env: env, scope: scope, label: l.label, register: registerSource,
			})
		}
	}
	index := -1
	if f.drawable && (l.kind == 0 || l.kind == 12) && ctx.alpha > 0 && wipeGate {
		page := p.atlases[s.source]
		if icon, ok := page.Icons[s.icon]; ok && page.Pixels != nil && !icon.Rect.Empty() {
			index = len(walk.draws)
			walk.draws = append(walk.draws, stencilComposedDraw{
				draw: spriteDraw{
					tex: page.Pixels, icon: icon, matrix: ctx.matrix, clip: ctx.clip,
					z: ctx.z, opacity: ctx.alpha, colors: s.colors, blend: s.blend,
					meshA: frame.meshA, meshB: frame.meshB, meshT: f.meshT,
					wipe: env.wipe, clipRect: env.clipRect, hasClipRect: env.hasClipRect,
				},
				label:     l.label,
				slot:      frame.drawOrder,
				writer:    phase != 0,
				ancestors: stack,
			})
			if registerSource && l.kind == 0 {
				scope[l.label] = stencilDrawRange{index, index + 1}
			}
		}
	}
	if phase != 0 && index >= 0 {
		childStack = append(append([]stencilAncestor(nil), stack...), stencilAncestor{
			phase: phase, index: index, composite: composite, sources: l.compositeMask,
			scope: scope, noDrawFrame: noDrawFrame,
		})
	}
	if d, ok := p.feedbackDraw(l, s, ctx, f, env); ok {
		d.slot = frame.drawOrder
		walk.draws = append(walk.draws, d)
	}
	for _, child := range l.children {
		p.drawLayerStencil(walk, child, pose, cursor, ctx.clip, depth+1, childStack, env, scope)
	}
}

// drawSpritesStencil draws scoped poses even in Siglus scenes without masks:
// Anchor and the other specialized passes have already adjusted their poses.
func (p *Player) drawSpritesStencil() bool {
	draws := p.buildStencilDraws()
	masked := false
	for i := range draws {
		if len(draws[i].groups) > 0 {
			masked = true
			break
		}
	}
	budget := maxRasterSamples
	if !masked {
		handled := p.siglus
		for i := range draws {
			handled = handled || draws[i].writer || draws[i].feedback
		}
		if !handled {
			return false
		}
		for _, draw := range draws {
			if budget <= 0 {
				break
			}
			if !draw.writer {
				drawSprite(draw.draw, draw.quad, draw.hasQuad, p.canvas, &budget)
			}
		}
		return true
	}
	comp := newSoftwareStencil(p.w, p.h)
	defer comp.release()
	for i := range draws {
		if budget <= 0 {
			break
		}
		comp.composeDraw(draws[i], p.canvas, &budget)
	}
	return true
}
