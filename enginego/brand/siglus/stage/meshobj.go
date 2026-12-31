// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"fmt"
	"math"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// 3D mesh objects (kind=6, CREATE_MESH) and billboards (kind=7).
// Phase 1 renders meshes on the CPU into a local picture with a fixed
// default camera (no WORLD camera, no GPU effect programs); see
// rasterizeMesh. The Rust GPU path (runtime/forms/stage.rs
// object_create_mesh + render_plan mesh sprites) is the reference.

type meshObjectState struct {
	asset     *format.MeshAsset
	path      string // resolved mesh file path
	anim      format.MeshAnimationState
	spare     *picture
	clock     int64 // game clock (ms) of the last tick advance
	lastKey   string
	hasRaster bool
	// stage is the owning stage index threads through TickMeshes (the
	// WORLD camera is per-stage); -1 until the first tick sees it.
	stage int32
}

func (r *Runtime) createMeshObject(o *object, args []vm.Value, overload int64) {
	resetKeepChildren(o)
	o.kind = 6
	file, ok := stringArg(args, 0)
	if !ok || file == "" {
		return
	}
	o.file = file
	if overload >= 1 || len(args) >= 2 {
		o.disp = intArg(args, 1)
	}
	if overload >= 2 || len(args) >= 4 {
		o.x, o.y = intArg(args, 2), intArg(args, 3)
	}
	// Load failure leaves a kind=6 object with no picture (invisible,
	// no crash), matching the Go tolerance elsewhere; Rust instead
	// frees the object, but the script-visible difference is only
	// EXIST_TYPE.
	r.attachMesh(o, file, nil)
}

func (r *Runtime) createBillboard(o *object, args []vm.Value, overload int64) {
	resetKeepChildren(o)
	o.kind = 7
	file, ok := stringArg(args, 0)
	if !ok || file == "" {
		return
	}
	o.file = file
	if overload >= 1 || len(args) >= 2 {
		o.disp = intArg(args, 1)
	}
	if overload >= 2 || len(args) >= 4 {
		o.x, o.y = intArg(args, 2), intArg(args, 3)
	}
	// A billboard is a camera-facing picture in Rust. Phase 1 binds the
	// picture and renders it through the normal affine path (camera
	// facing rotation ignored), so this is the picture bind kind=7.
	if a, p, err := r.store.load(file, 0); err == nil {
		o.album, o.picture = a, p
	} else {
		core.Logf("siglus: BILLBOARD picture %q: %v", file, err)
	}
}

// attachMesh resolves + loads (cached) the mesh file and installs the
// animation state, then rasterizes the first pose. anim=nil means the
// Rust default state (looped, rate 1, playing).
func (r *Runtime) attachMesh(o *object, file string, anim *format.MeshAnimationState) bool {
	resolved := format.ResolveMeshPath(r.store.gameDir, r.store.roots, file)
	if resolved == "" {
		core.Logf("siglus: MESH %q not found", file)
		return false
	}
	asset, err := r.loadMeshAssetCached(resolved)
	if err != nil {
		core.Logf("siglus: MESH %q: %v", file, err)
		return false
	}
	state := format.DefaultMeshAnimationState()
	if anim != nil {
		state = *anim
	}
	o.mesh = &meshObjectState{asset: asset, path: resolved, anim: state, clock: r.ganClock.game, stage: -1}
	r.rasterizeMesh(o)
	return true
}

func (r *Runtime) loadMeshAssetCached(resolved string) (*format.MeshAsset, error) {
	if r.meshCache == nil {
		r.meshCache = make(map[string]*format.MeshAsset)
	}
	if asset, ok := r.meshCache[resolved]; ok && asset != nil {
		return asset, nil
	}
	// Simple bound: drop the whole cache rather than evicting entries
	// recent meshes may still reference.
	if len(r.meshCache) > 8 {
		clear(r.meshCache)
	}
	asset, err := format.LoadMeshAsset(resolved)
	if err != nil {
		return nil, err
	}
	r.meshCache[resolved] = asset
	return asset, nil
}

func (r *Runtime) loadMeshTexture(p string) *picture {
	if p == "" {
		return nil
	}
	if r.meshTexCache == nil {
		r.meshTexCache = make(map[string]*picture)
	}
	if pic, ok := r.meshTexCache[p]; ok {
		return pic // may be nil (cached miss)
	}
	if len(r.meshTexCache) > 16 {
		clear(r.meshTexCache)
	}
	var pic *picture
	if album, err := r.store.read(p); err == nil {
		if frame, err := r.store.frame(album, 0); err == nil {
			pic = frame
		}
	}
	r.meshTexCache[p] = pic
	return pic
}

// TickMeshes advances mesh animation controllers and re-rasterizes
// poses that changed. Called from the session host next to TickWorlds.
func (r *Runtime) TickMeshes() {
	if r == nil {
		return
	}
	r.meshClock = r.ganClock.game
	for _, stage := range [...]int{front, next, back} {
		for _, o := range r.lists[stage].objects {
			r.tickMeshObject(o, int32(stage))
		}
		for _, m := range r.mwnds[stage].items {
			if m == nil {
				continue
			}
			r.tickMeshObject(&m.object, int32(stage))
			for _, o := range m.buttonList {
				r.tickMeshObject(o, int32(stage))
			}
			for _, o := range m.faceList {
				r.tickMeshObject(o, int32(stage))
			}
			for _, o := range m.objectList {
				r.tickMeshObject(o, int32(stage))
			}
		}
		for _, item := range r.btnsels[stage] {
			if item == nil {
				continue
			}
			for _, o := range item.objects {
				r.tickMeshObject(o, int32(stage))
			}
			for _, o := range item.generated {
				r.tickMeshObject(o, int32(stage))
			}
		}
	}
}

func (r *Runtime) tickMeshObject(o *object, stage int32) {
	if o == nil {
		return
	}
	if o.mesh != nil {
		o.mesh.stage = stage
	}
	if m := o.mesh; m != nil && m.asset != nil {
		now := r.ganClock.game
		if delta := now - m.clock; delta > 0 {
			m.clock = now
			frames := delta * 60 / 1000
			if frames > 0 {
				if frames > 1_000_000_000 {
					frames = 1_000_000_000
				}
				m.anim.AdvanceControllerFrames(int32(frames))
			}
		} else if delta < 0 {
			m.clock = now
		}
		// Invisible meshes still advance (scripts may seek while
		// hidden); rasterizing is skipped and the key mismatch makes
		// the first visible tick rasterize.
		if o.disp != 0 {
			key := r.meshRasterKey(o, m)
			if !m.hasRaster || key != m.lastKey {
				r.rasterizeMesh(o)
			}
		}
	}
	for _, child := range o.children {
		r.tickMeshObject(child, stage)
	}
}

// meshRasterKey summarises every input that changes the rasterized
// pose/placement: sampled clip time (tick-quantized, only when the
// asset can move), all controller fields, and the object transform
// fields baked into the local picture (scale/rotate/centers/z).
func (r *Runtime) meshRasterKey(o *object, m *meshObjectState) string {
	a := m.anim
	ticks := int64(0)
	if m.asset != nil && len(m.asset.Animations) > 0 {
		tps := float64(m.asset.TicksPerSecond)
		if tps < 1 {
			tps = 1
		}
		ticks = int64(float64(a.CurrentSampleTimeSec()) * tps)
	}
	// Camera + fog + lights also change the rasterized pixels: any move
	// must re-rasterize (checked every TickMeshes tick).
	eye, target, up, viewAngle := [3]float64{}, [3]float64{}, [3]float64{}, int32(0)
	if w := r.worldForObject(o); w != nil {
		eye, target, up, viewAngle = w.cameraValues()
	} else {
		eye, target, up, viewAngle = [3]float64{0, 0, -1000}, [3]float64{}, [3]float64{0, 1, 0}, 450
	}
	fogOn := int32(0)
	fogNear, fogFar := float32(0), float32(0)
	lightSum := 0
	if w := r.worldForObject(o); w != nil {
		if w.fogEnabled && o.fogUse != 0 {
			fogOn = 1
			fogNear, fogFar = w.fogNear, w.fogFar
		}
		for _, l := range w.lights {
			lightSum += int(l.ID)*31 + int(l.Kind)*7 + int((l.Diffuse[0]+l.Diffuse[1]+l.Diffuse[2]+l.Ambient[0])*100)
		}
	}
	return fmt.Sprintf("%s|%d|%s:%d:%t:%t|%s:%d:%t:%t|%g|%g|%g|%g|%t|%t|%d|%g|%t|%s:%t:%d:%t|%g|%g|%g|%g|%d|%d|%d|%d|%d|%d|%d|%d|%d|%d|%g,%g,%g,%g,%g,%g,%g,%g,%g,%d|%d,%g,%g|%d",
		m.path, ticks,
		a.ClipName, a.ClipIndex, a.HasClipName, a.HasClipIndex,
		a.BlendClipName, a.BlendClipIndex, a.HasBlendName, a.HasBlendIndex,
		a.BlendWeight, a.Rate, a.TimeOffsetSec, a.HoldTimeSec, a.Paused, a.Looped,
		a.AnimTrackNo, a.AnimShiftTimeSec, a.IsAnim,
		a.PrevClipName, a.HasPrevName, a.PrevClipIndex, a.HasPrevIndex,
		a.PrevTimeSec, a.PrevTimeOffsetSec, a.PrevRate, a.TransitionElapsedSec,
		o.scaleX, o.scaleY, o.scaleZ, o.rotateX, o.rotateY, o.rotateZ,
		o.centerX+o.centerRepX, o.centerY+o.centerRepY, o.centerZ+o.centerRepZ, o.z+o.zRep,
		eye[0], eye[1], eye[2], target[0], target[1], target[2], up[0], up[1], up[2], viewAngle,
		fogOn, fogNear, fogFar, lightSum)
}

// ---------------------------------------------------------------------
// CPU rasterizer (phase 1).
//
// Camera: render_math.rs project_point through the object's WORLD
// camera when OBJECT.WORLD names one (meshCamera), otherwise the fixed
// default — eye (0,0,-1000), target (0,0,0), up (0,1,0), vertical FOV
// 45° (viewAngle 450 in tenths), near 1 far 10000. Triangles are
// clipped against the near plane in view space instead of dropped.
//
// Texture orientation: Rust uploads G00 pixels to wgpu with
// upload_texture_pixels (row-major, no flip), and the OBJ parser
// flips vt to 1-v, while .x UVs are used as-is. The sampled pictures
// here are top-row-first BGRA, so texels are sampled directly at
// (int(u*(W-1)), int(v*(H-1))) with no flip — matching that pipeline.
//
// Placement: the rasterizer bakes object scale/rotation into the
// projected points, but objectAffine applies scale/rotateZ again when
// drawing the picture. To land each projected point exactly once, the
// pre-bbox picture coordinate q is the desired screen offset from the
// pivot passed through the inverse of the affine's 2x2 (scale +
// rotateZ). For scale=1/rotateZ=0 this reduces to the simple
// CenterX = pivotU-minU construction; the center fields are folded in
// because objectAffine adds o.centerX+centerRepX to pic.CenterX.
// ---------------------------------------------------------------------

type meshPrimView struct {
	start int
	count int
	tex   string
	mat   format.MeshMaterial
}

type meshProjVert struct {
	qx, qy float32 // pre-bbox picture coordinates (pivot at 0,0)
	cz     float32
	valid  bool
	nrm    [3]float32 // normal in view space
	tan    [3]float32 // tangent in view space (zero when absent)
	bin    [3]float32 // binormal in view space (zero when absent)
	view   [3]float32 // view-space position (eye at origin)
}

// meshClipVert is one polygon vertex after near-plane clipping: view
// space attributes carried through clipping, screen q filled by
// projection of the clipped vertex.
type meshClipVert struct {
	qx, qy float32
	cz     float32
	view   [3]float32
	nrm    [3]float32
	tan    [3]float32
	bin    [3]float32
	uv     [2]float32
	color  [4]float32
}

func meshLerpClipVert(a, b meshClipVert, t float32) meshClipVert {
	lerp3 := func(x, y [3]float32) [3]float32 {
		return [3]float32{x[0] + (y[0]-x[0])*t, x[1] + (y[1]-x[1])*t, x[2] + (y[2]-x[2])*t}
	}
	return meshClipVert{
		cz:    a.cz + (b.cz-a.cz)*t,
		view:  lerp3(a.view, b.view),
		nrm:   lerp3(a.nrm, b.nrm),
		tan:   lerp3(a.tan, b.tan),
		bin:   lerp3(a.bin, b.bin),
		uv:    [2]float32{a.uv[0] + (b.uv[0]-a.uv[0])*t, a.uv[1] + (b.uv[1]-a.uv[1])*t},
		color: [4]float32{a.color[0] + (b.color[0]-a.color[0])*t, a.color[1] + (b.color[1]-a.color[1])*t, a.color[2] + (b.color[2]-a.color[2])*t, a.color[3] + (b.color[3]-a.color[3])*t},
	}
}

// clipMeshNear clips a triangle (view space) against cz >= near
// (Sutherland–Hodgman, one plane), returning 0 or 3-4 vertices.
func clipMeshNear(in [3]meshClipVert, near float32) []meshClipVert {
	poly := in[:]
	out := make([]meshClipVert, 0, 4)
	for i := range poly {
		cur := poly[i]
		prev := poly[(i+len(poly)-1)%len(poly)]
		curIn := cur.cz >= near
		prevIn := prev.cz >= near
		if curIn != prevIn {
			denom := cur.cz - prev.cz
			t := float32(0)
			if denom != 0 {
				t = (near - prev.cz) / denom
			}
			out = append(out, meshLerpClipVert(prev, cur, t))
		}
		if curIn {
			out = append(out, cur)
		}
	}
	return out
}

func meshDefaultMaterial() format.MeshMaterial {
	return format.MeshMaterial{
		Diffuse:            [4]float32{1, 1, 1, 1},
		Ambient:            [4]float32{1, 1, 1, 1},
		Specular:           [4]float32{0, 0, 0, 1},
		Emissive:           [4]float32{0, 0, 0, 1},
		Power:              16,
		AlphaRef:           0.001,
		UseMeshTex:         true,
		MulVertexColorRate: 1,
	}
}

func meshVSub(a, b [3]float32) [3]float32 { return [3]float32{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func meshVDot(a, b [3]float32) float32    { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func meshVCross(a, b [3]float32) [3]float32 {
	return [3]float32{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func meshVNorm(v [3]float32) [3]float32 {
	l := float32(math.Sqrt(float64(meshVDot(v, v))))
	if l <= 1e-8 {
		return [3]float32{}
	}
	return [3]float32{v[0] / l, v[1] / l, v[2] / l}
}

// meshTangentBasis returns a usable (T,B) pair, building an orthonormal
// basis from N when the vertex tangents are absent (Rust
// apply_normal_map fallback).
func meshTangentBasis(tanI, binI, nrm [3]float32) ([3]float32, [3]float32) {
	if meshVDot(tanI, tanI) <= 1e-10 || meshVDot(binI, binI) <= 1e-10 {
		up := [3]float32{0, 1, 0}
		if math.Abs(float64(nrm[2])) > 0.9 {
			up = [3]float32{0, 0, 1}
		}
		t := meshVNorm(meshVCross(up, nrm))
		return t, meshVNorm(meshVCross(nrm, t))
	}
	return meshVNorm(tanI), meshVNorm(binI)
}
func meshClampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func f32v3(v [3]float64) [3]float32 { return [3]float32{float32(v[0]), float32(v[1]), float32(v[2])} }

// meshCamera resolves the rasterizer camera: the object's WORLD camera
// when OBJECT.WORLD names a configured world, else the legacy default.
// worldForObject prefers the stage threaded by TickMeshes and falls
// back to a configured-world search (attach-time first raster).
func (r *Runtime) meshCamera(o *object) (cameraBasis, float64, bool) {
	if o.world < 0 {
		return defaultCameraBasis(), 45, false
	}
	if o.mesh != nil && o.mesh.stage >= 0 {
		if b, a, ok := r.worldCamera(o.mesh.stage, o.world); ok {
			return b, a, true
		}
	}
	w := r.worldForObject(o)
	if w == nil {
		return defaultCameraBasis(), 45, false
	}
	eye, target, up, viewAngle := w.cameraValues()
	return cameraBasisFrom(eye, target, up), float64(viewAngle) / 10, true
}

// meshLight is the rasterizer's resolved light (world space). Kind 3 is
// the headlamp sentinel for the default directional (L = toward eye).
type meshLight struct {
	kind     int32 // 0 dir, 1 point, 2 spot, 3 headlamp (default)
	diffuse  [4]float32
	ambient  [4]float32
	specular [4]float32
	pos      [3]float32
	dir      [3]float32
	atten    [4]float32
	cone     [4]float32
}

func meshLightLuminance(l WorldLight) float32 {
	return l.Diffuse[0] + l.Diffuse[1] + l.Diffuse[2] + l.Ambient[0] + l.Ambient[1] + l.Ambient[2]
}

// meshLights resolves the shading lights for an object: the strongest
// WORLD directional (material directional_light_ids are discarded by
// the format parser, so no per-material filtering is possible) plus all
// WORLD point/spot lights; with no world lights, a single default
// directional treated as a headlamp (L toward the eye), which preserves
// the pre-existing mesh brightness (ambient term = material ambient).
// Rust's LightState::default direction (0,0,-1) is a placeholder that
// lights nothing from the default camera, so it is not used literally.
func (r *Runtime) meshLights(o *object) []meshLight {
	w := r.worldForObject(o)
	if w == nil || len(w.lights) == 0 {
		return []meshLight{{
			kind:     3,
			diffuse:  [4]float32{1, 1, 1, 1},
			ambient:  [4]float32{1, 1, 1, 1},
			specular: [4]float32{1, 1, 1, 1},
		}}
	}
	var out []meshLight
	bestDir := -1
	bestLum := float32(-1)
	for i := range w.lights {
		l := &w.lights[i]
		if l.Kind == 0 {
			if lum := meshLightLuminance(*l); lum > bestLum {
				bestLum, bestDir = lum, i
			}
		}
	}
	appendLight := func(l *WorldLight) {
		out = append(out, meshLight{
			kind: l.Kind, diffuse: l.Diffuse, ambient: l.Ambient, specular: l.Specular,
			pos: l.Pos, dir: l.Dir, atten: l.Atten, cone: l.Cone,
		})
	}
	if bestDir >= 0 {
		appendLight(&w.lights[bestDir])
	}
	for i := range w.lights {
		if w.lights[i].Kind == 1 || w.lights[i].Kind == 2 || w.lights[i].Kind == 3 {
			appendLight(&w.lights[i])
		}
	}
	if len(out) == 0 {
		return []meshLight{{
			kind: 3, diffuse: [4]float32{1, 1, 1, 1},
			ambient: [4]float32{1, 1, 1, 1}, specular: [4]float32{1, 1, 1, 1},
		}}
	}
	return out
}

// meshFog resolves flat fog for mesh pixels: object FOG_USE opt-in, then
// the global fog state (Rust FogGlobalState; mesh sprites are always
// camera-enabled) or the legacy per-world fog. Returns ok=false otherwise
// (zero cost). The global fog texture is not sampled here yet: the mesh
// rasterizer still mixes the flat fallback color.
func (r *Runtime) meshFog(o *object) (near, far float32, color [3]float32, ok bool) {
	if o == nil || o.fogUse == 0 {
		return 0, 0, [3]float32{}, false
	}
	if r.fogEnabled() {
		return r.fog.near, r.fog.far, r.fog.color, true
	}
	w := r.worldForObject(o)
	if w == nil || !w.fogEnabled {
		return 0, 0, [3]float32{}, false
	}
	return w.fogNear, w.fogFar, w.fogColor, true
}

func (r *Runtime) rasterizeMesh(o *object) {
	m := o.mesh
	if m == nil || m.asset == nil {
		return
	}
	asset := m.asset
	if o.scaleX == 0 || o.scaleY == 0 {
		return
	}
	sampled := asset.SampleVertices(&m.anim)
	if len(sampled) == 0 {
		return
	}
	var prims []meshPrimView
	if len(asset.Primitives) > 0 {
		start := 0
		for i := range asset.Primitives {
			p := &asset.Primitives[i]
			count := len(p.Vertices)
			if start+count > len(sampled) {
				count = max(0, len(sampled)-start)
			}
			prims = append(prims, meshPrimView{start: start, count: count, tex: p.TexturePath, mat: p.Material})
			start += len(p.Vertices)
		}
	} else {
		prims = append(prims, meshPrimView{count: len(sampled), tex: asset.TexturePath, mat: meshDefaultMaterial()})
	}

	winW, winH := r.bounds.Dx(), r.bounds.Dy()
	if winW <= 0 || winH <= 0 {
		winW, winH = 1280, 720
	}
	// Camera basis: the object's WORLD camera when OBJECT.WORLD names
	// one, else the legacy fixed default (identical values, so meshes
	// without a world keep their previous framing exactly).
	basis64, angDeg, _ := r.meshCamera(o)
	eye := f32v3(basis64.eye)
	forward := f32v3(basis64.forward)
	right := f32v3(basis64.right)
	up2 := f32v3(basis64.up)
	vfov := angDeg * math.Pi / 180
	tanHalfV := math.Tan(vfov * 0.5)
	tanHalfH := tanHalfV * float64(winW) / float64(winH)
	project := func(p [3]float32) (sx, sy, cz float32, view [3]float32, ok bool) {
		rel := meshVSub(p, eye)
		view = [3]float32{meshVDot(rel, right), meshVDot(rel, up2), meshVDot(rel, forward)}
		cz = view[2]
		if cz <= 1e-3 {
			return 0, 0, cz, view, false
		}
		xNdc := float64(view[0]) / (float64(cz) * tanHalfH)
		yNdc := float64(view[1]) / (float64(cz) * tanHalfV)
		sx = float32((xNdc + 1) * 0.5 * float64(winW))
		sy = float32((1 - yNdc) * 0.5 * float64(winH))
		return sx, sy, cz, view, true
	}

	pivot := [3]float32{
		float32(o.centerX + o.centerRepX),
		float32(o.centerY + o.centerRepY),
		float32(o.centerZ + o.centerRepZ),
	}
	zOff := float32(o.z + o.zRep)
	scale := [3]float32{float32(o.scaleX) / 1000, float32(o.scaleY) / 1000, float32(o.scaleZ) / 1000}
	rotZ := float64(o.rotateZ) * math.Pi / 1800
	rotX := float64(o.rotateX) * math.Pi / 1800
	rotY := float64(o.rotateY) * math.Pi / 1800
	applyRot := func(v [3]float32) [3]float32 {
		// render_math order: roll (Z), then pitch (X), then yaw (Y).
		s, c := math.Sincos(rotZ)
		v = [3]float32{float32(float64(v[0])*c - float64(v[1])*s), float32(float64(v[0])*s + float64(v[1])*c), v[2]}
		s, c = math.Sincos(rotX)
		v = [3]float32{v[0], float32(float64(v[1])*c - float64(v[2])*s), float32(float64(v[1])*s + float64(v[2])*c)}
		s, c = math.Sincos(rotY)
		v = [3]float32{float32(float64(v[0])*c + float64(v[2])*s), v[1], float32(-float64(v[0])*s + float64(v[2])*c)}
		return v
	}
	// 2x2 of objectAffine (scale + rotateZ), inverted to undo its
	// second application when the picture is drawn.
	sinA, cosA := math.Sincos(float64(int64(o.rotateZ)%3600) * math.Pi / 1800)
	ax := cosA * float64(scale[0])
	ay := sinA * float64(scale[0])
	bx := -sinA * float64(scale[1])
	by := cosA * float64(scale[1])
	det := ax*by - bx*ay
	if det == 0 {
		return
	}
	pivotWorld := [3]float32{pivot[0], pivot[1], pivot[2] + zOff}
	pivotSx, pivotSy, _, _, pivotOk := project(pivotWorld)
	if !pivotOk {
		return
	}

	proj := make([]meshProjVert, len(sampled))
	minX, minY := float32(math.Inf(1)), float32(math.Inf(1))
	maxX, maxY := float32(math.Inf(-1)), float32(math.Inf(-1))
	anyValid := false
	for i := range sampled {
		src := sampled[i]
		local := meshVSub(src.Pos, pivot)
		scaled := [3]float32{local[0] * scale[0], local[1] * scale[1], local[2] * scale[2]}
		rotated := applyRot(scaled)
		world := [3]float32{rotated[0] + pivot[0], rotated[1] + pivot[1], rotated[2] + pivot[2] + zOff}
		sx, sy, cz, view, ok := project(world)
		// View-space attributes are kept for every vertex (even behind
		// the near plane) so triangles can be near-clipped instead of
		// dropped; only the bbox uses successfully projected verts.
		nrmW := applyRot(src.Normal)
		nrmV := [3]float32{meshVDot(nrmW, right), meshVDot(nrmW, up2), meshVDot(nrmW, forward)}
		tanW := applyRot(src.Tangent)
		tanV := [3]float32{meshVDot(tanW, right), meshVDot(tanW, up2), meshVDot(tanW, forward)}
		binW := applyRot(src.Binormal)
		binV := [3]float32{meshVDot(binW, right), meshVDot(binW, up2), meshVDot(binW, forward)}
		proj[i] = meshProjVert{cz: cz, nrm: nrmV, tan: tanV, bin: binV, view: view}
		if !ok {
			continue
		}
		dx := float64(sx - pivotSx)
		dy := float64(sy - pivotSy)
		qx := float32((by*dx - bx*dy) / det)
		qy := float32((-ay*dx + ax*dy) / det)
		proj[i].qx, proj[i].qy, proj[i].valid = qx, qy, true
		anyValid = true
		minX = min(minX, qx)
		minY = min(minY, qy)
		maxX = max(maxX, qx)
		maxY = max(maxY, qy)
	}
	if !anyValid {
		return
	}
	// Cap the local picture at 2048px by shrinking toward the pivot.
	const margin = float32(1)
	const maxPic = float32(2048)
	picWf := (maxX - minX) + 2*margin
	picHf := (maxY - minY) + 2*margin
	k := float32(1)
	if picWf > maxPic || picHf > maxPic {
		k = min(maxPic/picWf, maxPic/picHf)
		for i := range proj {
			if proj[i].valid {
				proj[i].qx *= k
				proj[i].qy *= k
			}
		}
		minX, minY, maxX, maxY = minX*k, minY*k, maxX*k, maxY*k
	}
	picW := max(1, int(math.Ceil(float64(maxX-minX)))+2)
	picH := max(1, int(math.Ceil(float64(maxY-minY)))+2)

	// Spare-swap picture reuse, same discipline as refreshEmote: the
	// picture a published list may still reference stays immutable.
	old := o.picture
	next := m.spare
	if next == nil || r.textures[next.id] == next || len(next.Pixels) != picW*picH*4 {
		next = &picture{G00Frame: format.G00Frame{Pixels: make([]byte, picW*picH*4)}}
	}
	if old != nil {
		next.id, next.rev = old.id, max(old.rev, 1)+1
	} else {
		r.store.nextID++
		next.id, next.rev = r.store.nextID, 1
	}
	clear(next.Pixels)
	next.Width, next.Height = picW, picH
	next.OriginalWidth, next.OriginalHeight = picW, picH
	next.CenterX = int(math.Round(float64(margin-minX))) - int(o.centerX+o.centerRepX)
	next.CenterY = int(math.Round(float64(margin-minY))) - int(o.centerY+o.centerRepY)

	depthNeed := picW * picH
	if len(r.meshDepth) < depthNeed {
		r.meshDepth = make([]float32, depthNeed)
	}
	depth := r.meshDepth[:depthNeed]
	for i := range depth {
		depth[i] = float32(math.Inf(1))
	}

	// Bilinear texel sampling (was nearest): u/v map to texel-center
	// space (u*(W-1)) with edge clamping, matching textureSample.
	texSample := func(pic *picture, u, v float32) (float32, float32, float32, float32) {
		if pic == nil || pic.Width <= 0 || pic.Height <= 0 || len(pic.Pixels) < 4 {
			return 1, 1, 1, 1
		}
		fx := meshClampF32(u, 0, 1) * float32(pic.Width-1)
		fy := meshClampF32(v, 0, 1) * float32(pic.Height-1)
		x0, y0 := int(fx), int(fy)
		x1, y1 := min(x0+1, pic.Width-1), min(y0+1, pic.Height-1)
		tx, ty := fx-float32(x0), fy-float32(y0)
		texel := func(x, y int) [4]float32 {
			i := (y*pic.Width + x) * 4
			if i+3 >= len(pic.Pixels) {
				return [4]float32{1, 1, 1, 1}
			}
			// BGRA storage: R is byte 2.
			return [4]float32{
				float32(pic.Pixels[i+2]) / 255,
				float32(pic.Pixels[i+1]) / 255,
				float32(pic.Pixels[i]) / 255,
				float32(pic.Pixels[i+3]) / 255,
			}
		}
		c00, c10 := texel(x0, y0), texel(x1, y0)
		c01, c11 := texel(x0, y1), texel(x1, y1)
		var out [4]float32
		for c := 0; c < 4; c++ {
			top := c00[c] + (c10[c]-c00[c])*tx
			bot := c01[c] + (c11[c]-c01[c])*tx
			out[c] = top + (bot-top)*ty
		}
		return out[0], out[1], out[2], out[3]
	}

	lights := r.meshLights(o)
	fogNear, fogFar, fogColor, fogOn := r.meshFog(o)

	for _, pv := range prims {
		mat := pv.mat
		var texPic *picture
		if mat.UseMeshTex && pv.tex != "" {
			texPic = r.loadMeshTexture(pv.tex)
		}
		var normalPic, toonPic *picture
		if mat.NormalTexturePath != "" {
			normalPic = r.loadMeshTexture(mat.NormalTexturePath)
		}
		if mat.ToonTexturePath != "" {
			toonPic = r.loadMeshTexture(mat.ToonTexturePath)
		}
		// drawTri rasterizes one (sub-)triangle in picture space.
		// Shadow maps: the Go stage has no shadow pass (Rust casts into
		// a shadow texture and samples visibility in the fragment
		// shader), so shadow-receiving materials render lit — visibility
		// is always 1 in the lighting loop below.
		drawTri := func(a, b, c meshClipVert) {
			axp := a.qx - minX + margin
			ayp := a.qy - minY + margin
			bxp := b.qx - minX + margin
			byp := b.qy - minY + margin
			cxp := c.qx - minX + margin
			cyp := c.qy - minY + margin
			area2 := (bxp-axp)*(cyp-ayp) - (byp-ayp)*(cxp-axp)
			if area2 == 0 {
				return
			}
			if !mat.CullDisable && area2 < 0 {
				return
			}
			x0 := max(0, int(math.Floor(float64(min(min(axp, bxp), cxp)))))
			x1 := min(picW-1, int(math.Ceil(float64(max(max(axp, bxp), cxp)))))
			y0 := max(0, int(math.Floor(float64(min(min(ayp, byp), cyp)))))
			y1 := min(picH-1, int(math.Ceil(float64(max(max(ayp, byp), cyp)))))
			for py := y0; py <= y1; py++ {
				for px := x0; px <= x1; px++ {
					// Barycentric coordinates at the pixel centre.
					v2x := float64(px) + 0.5 - float64(axp)
					v2y := float64(py) + 0.5 - float64(ayp)
					v0x, v0y := float64(bxp-axp), float64(byp-ayp)
					v1x, v1y := float64(cxp-axp), float64(cyp-ayp)
					detT := v0x*v1y - v1x*v0y
					if detT == 0 {
						continue
					}
					lb := (v2x*v1y - v2y*v1x) / detT
					lc := (-v2x*v0y + v2y*v0x) / detT
					la := 1 - lb - lc
					if la < -1e-4 || lb < -1e-4 || lc < -1e-4 {
						continue
					}
					fa, fb, fc := float32(la), float32(lb), float32(lc)
					// Perspective-correct interpolation (1/cz).
					iw := fa/a.cz + fb/b.cz + fc/c.cz
					if iw <= 0 {
						continue
					}
					cz := 1 / iw
					interp2 := func(va, vb, vc float32) float32 {
						return (fa*va/a.cz + fb*vb/b.cz + fc*vc/c.cz) / iw
					}
					interp3 := func(pa, pb, pc [3]float32) [3]float32 {
						return [3]float32{
							interp2(pa[0], pb[0], pc[0]),
							interp2(pa[1], pb[1], pc[1]),
							interp2(pa[2], pb[2], pc[2]),
						}
					}
					u := interp2(a.uv[0], b.uv[0], c.uv[0])
					v := interp2(a.uv[1], b.uv[1], c.uv[1])
					nrm := meshVNorm(interp3(a.nrm, b.nrm, c.nrm))
					tanI := interp3(a.tan, b.tan, c.tan)
					binI := interp3(a.bin, b.bin, c.bin)
					viewPos := interp3(a.view, b.view, c.view)
					vcol := [4]float32{
						interp2(a.color[0], b.color[0], c.color[0]),
						interp2(a.color[1], b.color[1], c.color[1]),
						interp2(a.color[2], b.color[2], c.color[2]),
						interp2(a.color[3], b.color[3], c.color[3]),
					}
					viewDir := meshVNorm([3]float32{-viewPos[0], -viewPos[1], -viewPos[2]})
					su, sv := u, v
					// Parallax (type 9): height from the normal map's
					// alpha shifts uv in tangent space (Rust
					// apply_parallax_uv; 0.016 is the Rust material
					// default — Go MeshMaterial has no parallax field).
					if mat.LightingType == format.MeshLightingParallax && normalPic != nil {
						_, _, _, heightA := texSample(normalPic, su, sv)
						tan0, bin0 := meshTangentBasis(tanI, binI, nrm)
						denom := meshVDot(viewDir, nrm)
						if math.Abs(float64(denom)) <= 1e-4 {
							denom = -1e-4
						}
						shift := (heightA - 0.5) * 0.016
						su += (meshVDot(viewDir, tan0) / denom) * shift
						sv += (meshVDot(viewDir, bin0) / denom) * shift
					}

					var baseR, baseG, baseB, texA float32
					if texPic != nil {
						baseR, baseG, baseB, texA = texSample(texPic, su, sv)
						// Rust multiplies the sampled color by mtrl_diffuse.
						baseR *= mat.Diffuse[0]
						baseG *= mat.Diffuse[1]
						baseB *= mat.Diffuse[2]
						texA *= mat.Diffuse[3]
					} else {
						baseR, baseG, baseB = mat.Diffuse[0], mat.Diffuse[1], mat.Diffuse[2]
						texA = mat.Diffuse[3]
					}
					if mat.AlphaTestEnable && texA <= mat.AlphaRef {
						continue
					}
					alpha := texA
					if mat.UseMulVertexColor {
						kk := meshClampF32(mat.MulVertexColorRate, 0, 1)
						alpha *= (1 - kk) + kk*vcol[3]
						// Vertex-color mix folds into the base before
						// lighting (Rust fs_common order).
						baseR *= (1 - kk) + kk*vcol[0]
						baseG *= (1 - kk) + kk*vcol[1]
						baseB *= (1 - kk) + kk*vcol[2]
					}
					if alpha <= 0.003 {
						continue
					}
					di := py*picW + px
					if cz >= depth[di] {
						continue
					}
					// Normal-map perturbation (bump/parallax types):
					// tangent-space normal from the sampled texel.
					if (mat.LightingType == format.MeshLightingBump || mat.LightingType == format.MeshLightingParallax) && normalPic != nil {
						nr, ng, nb, _ := texSample(normalPic, su, sv)
						tn := [3]float32{nr*2 - 1, ng*2 - 1, nb*2 - 1}
						tan0, bin0 := meshTangentBasis(tanI, binI, nrm)
						nrm = meshVNorm([3]float32{
							tan0[0]*tn[0] + bin0[0]*tn[1] + nrm[0]*tn[2],
							tan0[1]*tn[0] + bin0[1]*tn[1] + nrm[1]*tn[2],
							tan0[2]*tn[0] + bin0[2]*tn[1] + nrm[2]*tn[2],
						})
					}
					// Lighting (Rust mesh_light_contrib summed over the
					// resolved lights; visibility=1 — no shadow pass).
					// MRBD/RGB rate+add and rim light are not applied:
					// format.MeshMaterial carries no such fields (the
					// parser discards them), so those Rust blocks have
					// no inputs here yet.
					accR, accG, accB := mat.Emissive[0], mat.Emissive[1], mat.Emissive[2]
					worldPos := [3]float32{
						eye[0] + right[0]*viewPos[0] + up2[0]*viewPos[1] + forward[0]*viewPos[2],
						eye[1] + right[1]*viewPos[0] + up2[1]*viewPos[1] + forward[1]*viewPos[2],
						eye[2] + right[2]*viewPos[0] + up2[2]*viewPos[1] + forward[2]*viewPos[2],
					}
					for li := range lights {
						L := &lights[li]
						var lView [3]float32
						atten := float32(1)
						spot := float32(1)
						switch L.kind {
						case 3: // default headlamp directional
							lView = viewDir
						case 0: // directional: L = -dir (Rust kind 0)
							lw := meshVNorm([3]float32{-L.dir[0], -L.dir[1], -L.dir[2]})
							lView = [3]float32{meshVDot(lw, right), meshVDot(lw, up2), meshVDot(lw, forward)}
						default: // point/spot with distance attenuation
							dw := meshVSub(L.pos, worldPos)
							dist := float32(math.Sqrt(float64(meshVDot(dw, dw))))
							if dist < 1e-5 {
								dist = 1e-5
							}
							lw := [3]float32{dw[0] / dist, dw[1] / dist, dw[2] / dist}
							lView = [3]float32{meshVDot(lw, right), meshVDot(lw, up2), meshVDot(lw, forward)}
							denom := L.atten[0] + L.atten[1]*dist + L.atten[2]*dist*dist
							if denom < 1e-5 {
								denom = 1e-5
							}
							atten = 1 / denom
							if L.atten[3] > 0 {
								atten *= meshClampF32(1-dist/L.atten[3], 0, 1)
							}
							if L.kind >= 2 {
								negDir := meshVNorm([3]float32{-L.dir[0], -L.dir[1], -L.dir[2]})
								rho := meshVDot(lw, negDir)
								switch {
								case rho >= L.cone[0]:
									spot = 1
								case rho <= L.cone[1]:
									spot = 0
								default:
									spot = float32(math.Pow(float64((rho-L.cone[1])/max(L.cone[0]-L.cone[1], 1e-5)), float64(max(L.cone[2], 0.01))))
								}
							}
						}
						ndotlRaw := meshVDot(nrm, lView)
						strength := max(ndotlRaw, 0)
						if mat.LightingType == format.MeshLightingPerPixelHalfLambert {
							h := meshClampF32(ndotlRaw*0.5+0.5, 0, 1)
							strength = h * h
						}
						ambR := baseR * mat.Ambient[0] * L.ambient[0]
						ambG := baseG * mat.Ambient[1] * L.ambient[1]
						ambB := baseB * mat.Ambient[2] * L.ambient[2]
						diffR := baseR * L.diffuse[0] * strength * atten * spot
						diffG := baseG * L.diffuse[1] * strength * atten * spot
						diffB := baseB * L.diffuse[2] * strength * atten * spot
						if mat.LightingType == format.MeshLightingToon {
							lumR := L.ambient[0] + L.diffuse[0]*strength*atten*spot
							lumG := L.ambient[1] + L.diffuse[1]*strength*atten*spot
							lumB := L.ambient[2] + L.diffuse[2]*strength*atten*spot
							coord := meshClampF32(0.0001+(lumR+lumG+lumB)/3, 0, 1)
							var rampR, rampG, rampB float32
							if toonPic != nil {
								rampR, rampG, rampB, _ = texSample(toonPic, coord, 0.5)
							} else {
								// Rust no-toon-texture fallback: 4-step grey ramp.
								q := float32(math.Floor(float64(coord)*4)) / 3
								rampR, rampG, rampB = q, q, q
							}
							diffR, diffG, diffB = baseR*rampR, baseG*rampG, baseB*rampB
						}
						var specR, specG, specB float32
						if mat.LightingType != format.MeshLightingNone {
							var specStrength float32
							power := max(mat.Power, 1)
							switch mat.LightingType {
							case format.MeshLightingBlinnPhong, format.MeshLightingPerPixelBlinnPhong,
								format.MeshLightingBump, format.MeshLightingParallax:
								hv := meshVNorm([3]float32{lView[0] + viewDir[0], lView[1] + viewDir[1], lView[2] + viewDir[2]})
								specStrength = float32(math.Pow(float64(max(meshVDot(nrm, hv), 0)), float64(power)))
							case format.MeshLightingFixedFunction, format.MeshLightingPerPixelFixedFunc:
								ndl := meshVDot(nrm, lView)
								refl := [3]float32{-lView[0] + 2*ndl*nrm[0], -lView[1] + 2*ndl*nrm[1], -lView[2] + 2*ndl*nrm[2]}
								specStrength = float32(math.Pow(float64(max(meshVDot(refl, viewDir), 0)), float64(power)))
							}
							specSpot := spot
							if mat.LightingType == format.MeshLightingPerPixelFixedFunc {
								specSpot = 1
							}
							specR = mat.Specular[0] * L.specular[0] * specStrength * atten * specSpot
							specG = mat.Specular[1] * L.specular[1] * specStrength * atten * specSpot
							specB = mat.Specular[2] * L.specular[2] * specStrength * atten * specSpot
						}
						if mat.LightingType == format.MeshLightingNone {
							diffR, diffG, diffB = 0, 0, 0 // legacy unlit: ambient+emissive only
						}
						accR += ambR + diffR + specR
						accG += ambG + diffG + specG
						accB += ambB + diffB + specB
					}
					rOut, gOut, bOut := accR, accG, accB
					if fogOn {
						// Eye is the view-space origin, so |viewPos| is
						// the camera distance (Rust fog depth).
						d := float32(math.Sqrt(float64(meshVDot(viewPos, viewPos))))
						ft := fogFactorForDepth(d, fogNear, fogFar)
						if ft > 0 {
							rOut += (fogColor[0] - rOut) * ft
							gOut += (fogColor[1] - gOut) * ft
							bOut += (fogColor[2] - bOut) * ft
						}
					}
					depth[di] = cz
					o4 := di * 4
					next.Pixels[o4] = byte(math.Round(float64(meshClampF32(bOut, 0, 1)) * 255))
					next.Pixels[o4+1] = byte(math.Round(float64(meshClampF32(gOut, 0, 1)) * 255))
					next.Pixels[o4+2] = byte(math.Round(float64(meshClampF32(rOut, 0, 1)) * 255))
					next.Pixels[o4+3] = byte(math.Round(float64(meshClampF32(alpha, 0, 1)) * 255))
				}
			}
		}
		for t := 0; t+2 < pv.count; t += 3 {
			ia, ib, ic := pv.start+t, pv.start+t+1, pv.start+t+2
			if ic >= len(proj) {
				break
			}
			clipOf := func(i int) meshClipVert {
				p := &proj[i]
				s := &sampled[i]
				return meshClipVert{cz: p.cz, view: p.view, nrm: p.nrm, tan: p.tan, bin: p.bin, uv: s.UV, color: s.Color}
			}
			// Near-plane clip in view space (cz >= 1) instead of
			// dropping triangles that touch the plane.
			poly := clipMeshNear([3]meshClipVert{clipOf(ia), clipOf(ib), clipOf(ic)}, 1)
			for i := range poly {
				v := &poly[i]
				sx := float32((float64(v.view[0])/(float64(v.cz)*tanHalfH) + 1) * 0.5 * float64(winW))
				sy := float32((1 - float64(v.view[1])/(float64(v.cz)*tanHalfV)) * 0.5 * float64(winH))
				dx := float64(sx - pivotSx)
				dy := float64(sy - pivotSy)
				v.qx = float32((by*dx-bx*dy)/det) * k
				v.qy = float32((-ay*dx+ax*dy)/det) * k
			}
			for i := 1; i+1 < len(poly); i++ {
				drawTri(poly[0], poly[i], poly[i+1])
			}
		}
	}

	m.spare, o.picture = old, next
	m.lastKey = r.meshRasterKey(o, m)
	m.hasRaster = true
}

// --- snapshot conversion (snapshot.go) ---

func meshSnapshotOf(m *meshObjectState) *MeshObjectSnapshot {
	if m == nil {
		return nil
	}
	a := m.anim
	return &MeshObjectSnapshot{
		Path:     m.path,
		ClipName: a.ClipName, HasClipName: a.HasClipName,
		ClipIndex: int32(a.ClipIndex), HasClipIndex: a.HasClipIndex,
		BlendClipName: a.BlendClipName, HasBlendClipName: a.HasBlendName,
		BlendClipIndex: int32(a.BlendClipIndex), HasBlendClipIndex: a.HasBlendIndex,
		BlendWeight: a.BlendWeight, TimeSec: a.TimeSec, Rate: a.Rate,
		TimeOffsetSec: a.TimeOffsetSec, HoldTimeSec: a.HoldTimeSec,
		Paused: a.Paused, Looped: a.Looped, AnimTrackNo: a.AnimTrackNo,
		AnimShiftTimeSec: a.AnimShiftTimeSec, IsAnim: a.IsAnim,
		PrevClipName: a.PrevClipName, HasPrevClipName: a.HasPrevName,
		PrevClipIndex: int32(a.PrevClipIndex), HasPrevClipIndex: a.HasPrevIndex,
		PrevTimeSec: a.PrevTimeSec, PrevTimeOffsetSec: a.PrevTimeOffsetSec,
		PrevRate: a.PrevRate, TransitionElapsedSec: a.TransitionElapsedSec,
	}
}

func meshAnimStateFromSnapshot(s *MeshObjectSnapshot) format.MeshAnimationState {
	if s == nil {
		return format.DefaultMeshAnimationState()
	}
	return format.MeshAnimationState{
		ClipName: s.ClipName, HasClipName: s.HasClipName,
		ClipIndex: int(s.ClipIndex), HasClipIndex: s.HasClipIndex,
		BlendClipName: s.BlendClipName, HasBlendName: s.HasBlendClipName,
		BlendClipIndex: int(s.BlendClipIndex), HasBlendIndex: s.HasBlendClipIndex,
		BlendWeight: s.BlendWeight, TimeSec: s.TimeSec, Rate: s.Rate,
		TimeOffsetSec: s.TimeOffsetSec, HoldTimeSec: s.HoldTimeSec,
		Paused: s.Paused, Looped: s.Looped, AnimTrackNo: s.AnimTrackNo,
		AnimShiftTimeSec: s.AnimShiftTimeSec, IsAnim: s.IsAnim,
		PrevClipName: s.PrevClipName, HasPrevName: s.HasPrevClipName,
		PrevClipIndex: int(s.PrevClipIndex), HasPrevIndex: s.HasPrevClipIndex,
		PrevTimeSec: s.PrevTimeSec, PrevTimeOffsetSec: s.PrevTimeOffsetSec,
		PrevRate: s.PrevRate, TransitionElapsedSec: s.TransitionElapsedSec,
	}.Sanitized()
}
