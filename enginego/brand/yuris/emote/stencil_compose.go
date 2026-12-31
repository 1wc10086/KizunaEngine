// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"image"
	"sync"
)

// Software E-mote compositor. This mirrors the per-draw stencil pass sequence
// of crates/siglus_scene_vm/src/render/emote.rs on the CPU:
//
//	for each draw:
//	    clear stencil to initial_reference
//	    for each phase-1 group: rasterise its sources at the running reference
//	                           (IncrementWrap) and advance the reference
//	    for each phase-2 group: rasterise its sources at the final reference
//	                           (DecrementWrap)
//	    draw the colour sprite, keeping only texels whose stencil value equals
//	    the final reference
//
// Unlike a single frame-wide mask, every draw owns an independent stencil
// buffer state, so sibling masked draws and nested stencil chains compose the
// same way the GPU path does.

type stencilOp uint8

const (
	stencilIncrement stencilOp = iota
	stencilDecrement
)

// stencilSourceDraw is one sprite rasterised into the stencil buffer.
type stencilSourceDraw struct {
	draw    spriteDraw
	quad    [4]float64
	hasQuad bool
}

// stencilGroupDraw is one stencil phase group: all sources share a reference.
type stencilGroupDraw struct {
	phase   int
	sources []stencilSourceDraw
}

// stencilComposedDraw is one colour draw plus its independent stencil state.
// writer marks a mask-generation sprite: it feeds other draws' stencil groups
// but is never a colour draw itself.
type stencilComposedDraw struct {
	draw     spriteDraw
	label    string
	slot     string
	writer   bool
	feedback bool
	// hasQuad selects an authored model-space quad (type-10 feedback) instead
	// of the icon rectangle.
	hasQuad bool
	quad    [4]float64
	groups  []stencilGroupDraw
	initial uint32
	final   uint32
	// Resolved after traversal when a composite may reference a later layer.
	ancestors []stencilAncestor
}

// emoteDrawEnv carries per-fragment render state propagated down the layer
// tree: the type-7 model-space clip rect and the type-12 stencil wipe.
type emoteDrawEnv struct {
	clipRect    [4]float64
	hasClipRect bool
	wipe        [3]float64 // scale, bias, enabled
}

// withClip intersects a propagated type-7 clip rect into the environment.
func (e emoteDrawEnv) withClip(clip [4]float64) emoteDrawEnv {
	if !e.hasClipRect {
		e.clipRect, e.hasClipRect = clip, true
		return e
	}
	e.clipRect = [4]float64{
		max(e.clipRect[0], clip[0]), max(e.clipRect[1], clip[1]),
		min(e.clipRect[2], clip[2]), min(e.clipRect[3], clip[3]),
	}
	return e
}

// stencilAncestor is one stencil-ready ancestor on the traversal stack.
type stencilAncestor struct {
	phase     int
	index     int
	composite bool
	sources   []string
	scope     stencilMotionScope
	// noDrawFrame marks a ready ancestor whose layer type has no native
	// DrawFrameInfo (+732 only for types 0/3/10/12): it terminates the
	// stencil-parent chain (eluna apply_ready_to_draw_specialized_pass).
	// Negative form so zero-value entries in older tests keep old behavior.
	noDrawFrame bool
}

// Every invocation of a motion has its own authored-label table. An entry
// names one type-0 draw or the entire emitted span of a type-3 nested motion.
type stencilMotionScope map[string]stencilDrawRange

type stencilDrawRange struct {
	first, end int
}

// softwareStencil owns the CPU stencil buffer and the scratch surface used to
// rasterise sprite coverage. Reused across frames through stencilComposePool.
type softwareStencil struct {
	w, h    int
	buffer  []uint8
	scratch *image.NRGBA
}

var stencilComposePool = sync.Pool{New: func() any { return &softwareStencil{} }}

func newSoftwareStencil(w, h int) *softwareStencil {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	s := stencilComposePool.Get().(*softwareStencil)
	s.reset(w, h)
	return s
}

func (s *softwareStencil) reset(w, h int) {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	if s.w != w || s.h != h {
		s.w, s.h = w, h
		s.buffer = make([]uint8, w*h)
		s.scratch = image.NewNRGBA(image.Rect(0, 0, w, h))
	}
}

func (s *softwareStencil) release() { stencilComposePool.Put(s) }

func (s *softwareStencil) clear(ref uint32) {
	v := uint8(ref)
	for i := range s.buffer {
		s.buffer[i] = v
	}
}

// drawSprite routes a sprite through the quad, flat or mesh rasterizer.
func drawSprite(d spriteDraw, quad [4]float64, hasQuad bool, dst *image.NRGBA, budget *int) {
	switch {
	case hasQuad:
		d.drawQuadFlat(dst, quad, budget)
	case d.meshA == nil:
		d.drawFlat(dst, budget)
	default:
		d.drawMesh(dst, budget)
	}
}

// stamp rasterises d's alpha coverage and applies op to texels whose stencil
// value currently equals ref. Coverage is the shader alpha after the mask
// pipeline's discard (alpha > 0), matching the reference's alpha test.
func (s *softwareStencil) stamp(source stencilSourceDraw, ref uint32, op stencilOp) {
	clear(s.scratch.Pix)
	tmp := source.draw
	tmp.blend = 0
	budget := maxRasterSamples
	drawSprite(tmp, source.quad, source.hasQuad, s.scratch, &budget)
	value := uint8(ref)
	for i := range s.buffer {
		if s.buffer[i] != value {
			continue
		}
		if s.scratch.Pix[i*4+3] == 0 {
			continue
		}
		if op == stencilIncrement {
			s.buffer[i]++
		} else {
			s.buffer[i]--
		}
	}
}

// drawDirect renders a sprite without stencil testing.
func (s *softwareStencil) drawDirect(d spriteDraw, quad [4]float64, hasQuad bool, dst *image.NRGBA, budget *int) {
	drawSprite(d, quad, hasQuad, dst, budget)
}

// keep renders the colour sprite over a copy of dst and copies only texels
// whose stencil value equals ref back into dst. Rendering over the copy keeps
// destination-dependent blend modes (Normal/Mul/Screen) correct.
func (s *softwareStencil) keep(d spriteDraw, quad [4]float64, hasQuad bool, ref uint32, dst *image.NRGBA, budget *int) {
	copy(s.scratch.Pix, dst.Pix)
	drawSprite(d, quad, hasQuad, s.scratch, budget)
	value := uint8(ref)
	for i := range s.buffer {
		if s.buffer[i] == value {
			copy(dst.Pix[i*4:i*4+4], s.scratch.Pix[i*4:i*4+4])
		}
	}
}

// composeDraw executes one planned draw against dst.
func (s *softwareStencil) composeDraw(draw stencilComposedDraw, dst *image.NRGBA, budget *int) {
	if draw.writer {
		return
	}
	// Type-10 feedback (final specialized pass) is never ancestor-stencil clipped.
	if draw.feedback {
		s.drawDirect(draw.draw, draw.quad, draw.hasQuad, dst, budget)
		return
	}
	if len(draw.groups) == 0 {
		s.drawDirect(draw.draw, draw.quad, draw.hasQuad, dst, budget)
		return
	}
	s.clear(draw.initial)
	ref := draw.initial
	for _, group := range draw.groups {
		if group.phase != 1 {
			continue
		}
		for _, source := range group.sources {
			s.stamp(source, ref, stencilIncrement)
		}
		ref = min(ref+1, 255)
	}
	for _, group := range draw.groups {
		if group.phase != 2 {
			continue
		}
		for _, source := range group.sources {
			s.stamp(source, draw.final, stencilDecrement)
		}
	}
	s.keep(draw.draw, draw.quad, draw.hasQuad, draw.final, dst, budget)
}

// stencilGroupsFromStack converts the traversal's ancestor stack into the
// reference's stencil groups. The stack is root-first; the reference walks
// nearest-ancestor-first, so it is traversed in reverse.
func stencilGroupsFromStack(stack []stencilAncestor, out []stencilComposedDraw) ([]stencilGroupDraw, uint32, uint32) {
	if len(stack) == 0 {
		return nil, 0, 0
	}
	// Native chain termination: the nearest ready ancestor without a
	// DrawFrameInfo (noDrawFrame) cuts the chain; it and everything above
	// it are excluded. Only entries nearer than the blocker participate.
	cut := 0
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i].noDrawFrame {
			cut = i + 1
			break
		}
	}
	stack = stack[cut:]
	if len(stack) == 0 {
		return nil, 0, 0
	}
	var initial uint32
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i].phase == 2 {
			initial = 1
			break
		}
	}
	final := initial
	var groups []stencilGroupDraw
	for _, phase := range [...]int{1, 2} {
		for i := len(stack) - 1; i >= 0; i-- {
			ancestor := stack[i]
			if ancestor.phase != phase {
				continue
			}
			sources := ancestor.resolveSources(out)
			groups = append(groups, stencilGroupDraw{phase: phase, sources: sources})
			if phase == 1 {
				final = min(final+1, 255)
			}
		}
	}
	return groups, initial, final
}

func (a stencilAncestor) resolveSources(draws []stencilComposedDraw) []stencilSourceDraw {
	asSource := func(index int) stencilSourceDraw {
		d := &draws[index]
		return stencilSourceDraw{draw: d.draw, quad: d.quad, hasQuad: d.hasQuad}
	}
	if !a.composite || len(a.sources) == 0 {
		if a.index >= 0 && a.index < len(draws) {
			return []stencilSourceDraw{asSource(a.index)}
		}
		return nil
	}
	var sources []stencilSourceDraw
	seen := make(map[int]struct{})
	for _, label := range a.sources {
		span := a.scope[label]
		for i := span.first; i < span.end; i++ {
			if _, duplicate := seen[i]; duplicate {
				continue
			}
			seen[i] = struct{}{}
			sources = append(sources, asSource(i))
		}
	}
	return sources
}
