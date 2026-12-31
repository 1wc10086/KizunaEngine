// SPDX-License-Identifier: MPL-2.0

package stage

import "math"

// Page-turn wipes (types 300/301) are not per-pixel formulas like the other
// shader families: the reference builds two (300) or four (301) rotating 3D
// page quads and draws them over the under scene through the page_wipe.wgsl
// pass (siglus_rs-main render_plan/mod.rs build_page_wipe_draws /
// page_quad_vertices / project_page_wipe_vertex, render/shaders/
// page_wipe.wgsl). This file ports that geometry and rasterizes it on the
// CPU with the same pipeline state the wgpu renderer uses:
//
//   - clip positions from the same perspective projection (fov comes from
//     option[1] in tenths of a degree, focal = h/2 / tan(fov/2),
//     xScale = yScale / aspect, near=1 far=10000);
//   - each quad is two triangles, index order 0,2,1, 2,3,1;
//   - WebGPU front face "ccw" is evaluated in framebuffer coordinates
//     (area > 0 per the WebGPU rasterization formula), cull back;
//   - depth LessEqual with depth writes, one depth buffer per page pass
//     (the Rust renderer clears it once before all page draws);
//   - ALPHA_BLENDING and fragment discard when the sampled alpha is 0.
//
// The page textures are the complete FRONT (current/WipeA) and NEXT
// (old/WipeB) scenes. The destination starts with only the under backdrop,
// so an uncovered pixel sees that backdrop, including at edge-on angles.

const (
	pageWipePi   = math.Pi
	pageWipeTau  = 2 * math.Pi
	pageWipeNear = 1.0
	pageWipeFar  = 10000.0
)

// pageVertex mirrors Rust PageWipeVertex: clip position plus texcoord.
type pageVertex struct {
	x, y, z, w float64
	u, v       float64
}

// pageDraw mirrors Rust PageWipeDraw. useCurrent selects WipeA (FRONT/new)
// over WipeB (NEXT/old).
type pageDraw struct {
	useCurrent bool
	verts      [6]pageVertex
}

// pageRangeAngle is Rust page_range_angle.
func pageRangeAngle(start, end float64, rangeType int, progress float64) float64 {
	half := (start + end) * 0.5
	switch rangeType {
	case 1:
		return half + (end-half)*progress
	case 2:
		return start + (half-start)*progress
	default:
		return start + (end-start)*progress
	}
}

// pageFov is the page fov in radians: option[1] (default 450) tenths of a
// degree clamped to 1..179 degrees.
func (w *wipeState) pageFov() float64 {
	deg := clampF64(float64(w.option(1, 450))/10, 1, 179)
	return deg * math.Pi / 180
}

// pageProjectVertex is Rust project_page_wipe_vertex.
func pageProjectVertex(position [3]float64, uv [2]float64, angle, width, height, fov float64) pageVertex {
	sin, cos := math.Sincos(angle)
	worldX := position[0]*cos + position[2]*sin
	worldZ := -position[0]*sin + position[2]*cos
	tanHalf := math.Max(math.Tan(fov*0.5), 0.000001)
	focal := height * 0.5 / tanHalf
	viewZ := math.Max(worldZ+focal, 0.000001)
	yScale := 1 / tanHalf
	aspect := math.Max(width/math.Max(height, 1), 0.000001)
	xScale := yScale / aspect
	clipZ := pageWipeFar/(pageWipeFar-pageWipeNear)*viewZ - pageWipeNear*pageWipeFar/(pageWipeFar-pageWipeNear)
	return pageVertex{
		x: worldX * xScale,
		y: position[1] * yScale,
		z: clipZ,
		w: viewZ,
		u: uv[0],
		v: uv[1],
	}
}

// pageQuad is Rust page_quad_vertices: project the four corners and emit the
// two triangles in index order 0,2,1, 2,3,1.
func pageQuad(positions [4][3]float64, uvs [4][2]float64, angle, width, height, fov float64) [6]pageVertex {
	var projected [4]pageVertex
	for i := range positions {
		projected[i] = pageProjectVertex(positions[i], uvs[i], angle, width, height, fov)
	}
	order := [6]int{0, 2, 1, 2, 3, 1}
	var out [6]pageVertex
	for i, idx := range order {
		out[i] = projected[idx]
	}
	return out
}

// page300Draw is Rust build_page_300_draw.
func (w *wipeState) page300Draw(width, height float64, useCurrent, isFront, reverse bool, progress float64) pageDraw {
	var start, end float64
	switch {
	case isFront && reverse:
		start, end = pageWipePi, 0
	case isFront:
		start, end = pageWipePi, pageWipeTau
	case reverse:
		start, end = 0, -pageWipePi
	default:
		start, end = 0, pageWipePi
	}
	angle := pageRangeAngle(start, end, w.option(2, 0), progress)
	halfW, halfH := width*0.5, height*0.5
	positions := [4][3]float64{
		{-halfW - 0.5, halfH + 0.5, 0},
		{halfW - 0.5, halfH + 0.5, 0},
		{-halfW - 0.5, -halfH + 0.5, 0},
		{halfW - 0.5, -halfH + 0.5, 0},
	}
	uvs := [4][2]float64{{0, 0}, {1, 0}, {0, 1}, {1, 1}}
	return pageDraw{useCurrent: useCurrent, verts: pageQuad(positions, uvs, angle, width, height, w.pageFov())}
}

// page301DrawsForStage is Rust build_page_301_draws_for_stage: one half-screen
// quad per call, with the (half, isFront, reverse) angle/z table.
func (w *wipeState) page301DrawsForStage(width, height float64, useCurrent, isFront bool, progress float64) []pageDraw {
	reverse := w.option(0, 0) != 0
	fov := w.pageFov()
	halfW, halfH := width*0.5, height*0.5
	out := make([]pageDraw, 0, 2)
	for half := 0; half < 2; half++ {
		var start, end, z float64
		switch {
		case half == 0 && isFront && reverse:
			start, end, z = 0, 0, 0
		case half == 0 && isFront:
			start, end, z = pageWipePi, pageWipeTau, -1
		case half == 0 && reverse:
			start, end, z = pageWipeTau, pageWipePi, -1
		case half == 0:
			start, end, z = 0, 0, 0
		case isFront && reverse:
			start, end, z = pageWipePi, 0, -1
		case isFront:
			start, end, z = 0, 0, 0
		case reverse:
			start, end, z = 0, 0, 0
		default:
			start, end, z = 0, pageWipePi, -1
		}
		angle := pageRangeAngle(start, end, w.option(2, 0), progress)
		var x0, x1, u0, u1 float64
		if half == 0 {
			x0, x1, u0, u1 = -halfW-0.5, -0.5, 0, 0.5
		} else {
			x0, x1, u0, u1 = -0.5, halfW-0.5, 0.5, 1
		}
		positions := [4][3]float64{
			{x0, halfH + 0.5, z},
			{x1, halfH + 0.5, z},
			{x0, -halfH + 0.5, z},
			{x1, -halfH + 0.5, z},
		}
		uvs := [4][2]float64{{u0, 0}, {u1, 0}, {u0, 1}, {u1, 1}}
		out = append(out, pageDraw{useCurrent: useCurrent, verts: pageQuad(positions, uvs, angle, width, height, fov)})
	}
	return out
}

// pageDraws is Rust build_page_wipe_draws for the current wipe state.
func (w *wipeState) pageDraws(width, height float64) []pageDraw {
	progress := clampF64(float64(w.progress), 0, 1)
	switch w.Type {
	case 300:
		reverse := w.option(0, 0) != 0
		return []pageDraw{
			w.page300Draw(width, height, false, true, reverse, progress),
			w.page300Draw(width, height, true, false, reverse, progress),
		}
	case 301:
		firstCurrent := progress < 0.5
		draws := w.page301DrawsForStage(width, height, firstCurrent, true, progress)
		return append(draws, w.page301DrawsForStage(width, height, !firstCurrent, false, progress)...)
	}
	return nil
}

// pageWipeComposite renders both page sources over the under backdrop in dst.
func (w *wipeState) pageWipeComposite(dst, current, old []byte, depth []float32, width, height int) {
	draws := w.pageDraws(float64(width), float64(height))
	// One depth buffer for the whole page pass, cleared to 1 like the Rust
	// render pass depth attachment.
	for i := range depth {
		depth[i] = 1
	}
	for _, draw := range draws {
		source := old
		if draw.useCurrent {
			source = current
		}
		pageRasterDraw(dst, depth, wipeScene{buf: source, w: width, h: height}, draw, width, height)
	}
}

// pageRasterDraw rasterizes the two triangles of one page draw.
func pageRasterDraw(dst []byte, depth []float32, tex wipeScene, draw pageDraw, width, height int) {
	for t := 0; t+2 < len(draw.verts); t += 3 {
		pageRasterTri(dst, depth, tex, draw.verts[t], draw.verts[t+1], draw.verts[t+2], width, height)
	}
}

// pageScreenVertex maps a clip-space vertex to framebuffer coordinates
// (top-left origin, y down) and keeps the perspective divisor.
type pageScreenVertex struct {
	x, y float64
	z    float64 // NDC depth in [0,1]
	invW float64
	u, v float64
}

func pageScreenVert(v pageVertex, width, height int) pageScreenVertex {
	invW := 1 / v.w
	ndcX := v.x * invW
	ndcY := v.y * invW
	return pageScreenVertex{
		x:    (ndcX + 1) * 0.5 * float64(width),
		y:    (1 - ndcY) * 0.5 * float64(height),
		z:    v.z * invW,
		invW: invW,
		u:    v.u,
		v:    v.v,
	}
}

// pageRasterTri rasterizes one triangle with the WebGPU rule: front face is
// "ccw", i.e. positive area under the spec's framebuffer-space formula.
func pageRasterTri(dst []byte, depth []float32, tex wipeScene, va, vb, vc pageVertex, width, height int) {
	a := pageScreenVert(va, width, height)
	b := pageScreenVert(vb, width, height)
	c := pageScreenVert(vc, width, height)
	area := 0.5 * ((a.x*c.y - c.x*a.y) + (b.x*a.y - a.x*b.y) + (c.x*b.y - b.x*c.y))
	// The 1e-9 floor rejects edge-on slivers (cos(theta) ~ 1e-16 at the
	// halfway angle) whose barycentrics would otherwise be numerical noise.
	if area <= 1e-9 {
		return // back facing (or degenerate)
	}
	minX := max(0, int(math.Floor(math.Min(a.x, math.Min(b.x, c.x)))))
	maxX := min(width-1, int(math.Ceil(math.Max(a.x, math.Max(b.x, c.x)))))
	minY := max(0, int(math.Floor(math.Min(a.y, math.Min(b.y, c.y)))))
	maxY := min(height-1, int(math.Ceil(math.Max(a.y, math.Max(b.y, c.y)))))
	if minX > maxX || minY > maxY {
		return
	}
	v0x, v0y := b.x-a.x, b.y-a.y
	v1x, v1y := c.x-a.x, c.y-a.y
	den := v0x*v1y - v1x*v0y
	if den == 0 {
		return
	}
	// Barycentrics are affine in screen space: walk them incrementally per
	// row instead of doing two divisions per pixel.
	dLb, dLc := v1y/den, -v0y/den
	for y := minY; y <= maxY; y++ {
		py := float64(y) + 0.5
		px := float64(minX) + 0.5
		lb := (px*v1y - py*v1x - (a.x*v1y - a.y*v1x)) / den
		lc := (v0x*py - v0y*px - (v0x*a.y - v0y*a.x)) / den
		row := y * width
		for x := minX; x <= maxX; x++ {
			la := 1 - lb - lc
			// Shared triangle edges belong to both primitives; the tiny
			// tolerance keeps the diagonal seam free of holes. Page
			// textures are opaque, so a double-shaded edge pixel is
			// overwritten with the same value.
			if la >= -1e-6 && lb >= -1e-6 && lc >= -1e-6 {
				iw := la*a.invW + lb*b.invW + lc*c.invW
				di := row + x
				z := la*a.z + lb*b.z + lc*c.z
				// Hardware clips outside the [0,1] depth range; skipping
				// those fragments matches near/far clipping for this quad.
				if iw > 0 && z >= 0 && z <= 1 && z <= float64(depth[di]) {
					u := (la*a.u*a.invW + lb*b.u*b.invW + lc*c.u*c.invW) / iw
					v := (la*a.v*a.invW + lb*b.v*b.invW + lc*c.v*c.invW) / iw
					col := tex.sampleUVLinear(u, v)
					if col.a > 0 { // else discard: no color, no depth write
						depth[di] = float32(z)
						i := di * 4
						// wgpu BlendState::ALPHA_BLENDING stores
						//   rgb = src.rgb*src.a + dst.rgb*(1-src.a)
						//   a   = src.a       + dst.a  *(1-src.a)
						// on the straight-alpha target, exactly as below.
						sa := col.a
						keep := 1 - sa
						d0 := float64(dst[i]) / 255
						d1 := float64(dst[i+1]) / 255
						d2 := float64(dst[i+2]) / 255
						d3 := float64(dst[i+3]) / 255
						dst[i] = byte(math.Round(clampF64(col.b*sa+d0*keep, 0, 1) * 255))
						dst[i+1] = byte(math.Round(clampF64(col.g*sa+d1*keep, 0, 1) * 255))
						dst[i+2] = byte(math.Round(clampF64(col.r*sa+d2*keep, 0, 1) * 255))
						dst[i+3] = byte(math.Round(clampF64(sa+d3*keep, 0, 1) * 255))
					}
				}
			}
			lb += dLb
			lc += dLc
		}
	}
}
