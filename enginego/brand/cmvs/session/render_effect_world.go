// 旧版设备视图的网格与 billboard 队列，对应 scene_render.rs 的世界空间渲染。
package session

import (
	"math"
	"sort"
)

type worldDrawItem struct {
	distance float32
	quad     *effWorldQuad
	layer    *srLayer
}

func worldDistance(point, eye [3]float32) float32 {
	var square float32
	for i, p := range point {
		diff := p - eye[i]
		square += diff * diff
	}
	return float32(math.Sqrt(float64(square)))
}

func (s *Session) drawWorldEffects(dst []byte, w, h int, sink *effDrawSink) {
	if len(sink.Quads) == 0 && len(sink.Billboards) == 0 {
		return
	}
	size := [2]uint32{uint32(w), uint32(h)}
	projection, err := s.effectView.camProjection(size)
	if err != nil {
		return
	}
	var opaque, late []worldDrawItem
	for i := range sink.Quads {
		q := &sink.Quads[i]
		if q.Image == nil || q.Image.Pixels == nil {
			continue
		}
		entry := worldDrawItem{distance: worldDistance(q.Position, projection.eye), quad: q}
		if q.Late {
			late = append(late, entry)
		} else {
			opaque = append(opaque, entry)
		}
	}
	for _, b := range sink.Billboards {
		if b.Image == nil || b.Image.Pixels == nil || b.Alpha == 0 {
			continue
		}
		quad, visible, err := s.effectView.camBillboard(b.Position, b.HalfSize, size)
		if err != nil || !visible {
			continue
		}
		img := b.Image.Pixels
		layer := &srLayer{Kind: srKindBillboard, Image: img, Quad: quad, Alpha: b.Alpha, Blend: srBlendAlpha}
		if b.Blend == effBlendAdditive {
			layer.Kind = srKindProjected
			layer.Rect = [4]int64{0, 0, int64(img.W), int64(img.H)}
			layer.Blend = srBlendAdditive
		}
		late = append(late, worldDrawItem{distance: worldDistance(b.Position, projection.eye), layer: layer})
	}
	for _, queue := range [][]worldDrawItem{opaque, late} {
		sort.SliceStable(queue, func(i, j int) bool { return queue[i].distance > queue[j].distance })
		for _, entry := range queue {
			if entry.layer != nil {
				srDraw(dst, size[0], size[1], entry.layer)
				continue
			}
			projectWorldEffect(dst, size, &projection, entry.quad)
		}
	}
}

// 透视下直接把整张网格仿射到屏幕会拉伸纹理。沿原版的阈值细分，逐格裁剪近平面。
func projectWorldEffect(dst []byte, size [2]uint32, projection *camViewProjection, q *effWorldQuad) {
	lerp := func(a, b [3]float32, t float32) [3]float32 {
		return [3]float32{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
	}
	world := func(u, v float32) [3]float32 {
		return lerp(lerp(q.Corners[0], q.Corners[1], u), lerp(q.Corners[2], q.Corners[3], u), v)
	}
	img := q.Image.Pixels
	fw, fh := float32(img.W), float32(img.H)
	var cell func(float32, float32, float32, float32, int)
	cell = func(u0, v0, u1, v1 float32, depth int) {
		mut := [4][2]float32{{u0, v0}, {u1, v0}, {u0, v1}, {u1, v1}}
		var view [4][3]float32
		low, high := float32(math.Inf(1)), float32(math.Inf(-1))
		near := 0
		for i, uv := range mut {
			p := projection.camView(world(uv[0], uv[1]))
			view[i] = p
			low = min(low, p[2])
			high = max(high, p[2])
			if p[2] < camNear {
				near++
			}
		}
		if projection.camOutsideSides(&view) || low >= camFar || (near == 4 && depth > 2) {
			return
		}
		var screen [4][2]float32
		finite := true
		for i, p := range view {
			screen[i] = projection.camScreen(p)
			for _, v := range screen[i] {
				finite = finite && !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0)
			}
		}
		extent := float32(0)
		for _, a := range screen {
			for _, b := range screen {
				extent = max(extent, float32(math.Abs(float64(a[0]-b[0]))), float32(math.Abs(float64(a[1]-b[1]))))
			}
		}
		if !(near == 0 && extent <= 48 && high <= low*1.08) && depth < 9 {
			um, vm := (u0+u1)*0.5, (v0+v1)*0.5
			cell(u0, v0, um, vm, depth+1)
			cell(um, v0, u1, vm, depth+1)
			cell(u0, vm, um, v1, depth+1)
			cell(um, vm, u1, v1, depth+1)
			return
		}
		if near != 0 || !finite {
			return
		}
		tx := func(u float32) float32 { return (q.UV[0] + u*(q.UV[2]-q.UV[0])) * fw }
		ty := func(v float32) float32 { return (q.UV[1] + v*(q.UV[3]-q.UV[1])) * fh }
		rect := [4]float32{tx(u0), ty(v0), tx(u1) - tx(u0), ty(v1) - ty(v0)}
		srDrawRotated(dst, size, img, rect, screen, q.Alpha, srBlend(q.Blend), nil)
	}
	cell(0, 0, 1, 1, 0)
}
