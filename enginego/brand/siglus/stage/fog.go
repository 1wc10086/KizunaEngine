// SPDX-License-Identifier: MPL-2.0

package stage

import "math"

// DefaultFogColor is FogGlobalState::default().color in the reference
// (RGB, alpha dropped). There is no script setter for the fog color in the
// reference VM, so this is also the only value the session ever passes.
var DefaultFogColor = [3]float32{0.62, 0.62, 0.62}

// fogGlobalState mirrors Rust runtime/globals.rs FogGlobalState on the
// renderer side: enabled/name come from GLOBAL.__FOG_NAME, near/far from
// __FOG_NEAR/__FOG_FAR, scroll_x from the X event's total value, and the
// texture from the shared picture store. The session owns the script-facing
// copy; this one only feeds sprite/mesh rendering.
type fogGlobalState struct {
	enabled bool
	name    string
	near    float32
	far     float32
	scrollX float32
	color   [3]float32
	tex     *picture
	// tried is the last name whose texture load was attempted. __FOG_NAME
	// clears the name on failure, but a save can restore a name whose file
	// is gone; retrying the resolve every frame would stat the disk each
	// tick for no gain.
	tried string
}

// SetFogTexture installs name as the global fog texture through the shared
// picture store (Rust images.load_g00(name, 0)). An empty name disables fog.
// Returns true when the texture is available.
func (r *Runtime) SetFogTexture(name string) bool {
	if r == nil {
		return false
	}
	f := &r.fog
	if name != f.name {
		f.name, f.tex, f.tried = name, nil, ""
	}
	if name != "" && f.tex == nil && f.tried != name && r.store != nil {
		f.tried = name
		if _, p, err := r.store.loadFrom(name, 0, false, true); err == nil {
			f.tex = p
		}
	}
	f.enabled = name != ""
	return f.tex != nil
}

// SetFogParams updates the depth ramp, horizontal scroll and fallback color
// of the global fog state.
func (r *Runtime) SetFogParams(near, far, scrollX float32, color [3]float32) {
	if r == nil {
		return
	}
	r.fog.near, r.fog.far, r.fog.scrollX, r.fog.color = near, far, scrollX, color
}

func (r *Runtime) fogEnabled() bool { return r != nil && r.fog.enabled }

// fogMix is one sprite's resolved fog term: the depth ramp plus either the
// global fog texture (screen-space, scrolled) or the legacy flat color.
type fogMix struct {
	has     bool
	factor  float32
	color   [3]float32
	tex     *picture
	scrollX float32
}

// fogForObject resolves the fog term for a sprite. Rust apply_fog_to_sprite
// copies FogGlobalState onto every sprite with FOG_USE whose camera is
// enabled (a WORLD assignment, or the billboard/mesh default camera); the
// sprite shader then ramps by depth and mixes the screen-space fog texture.
//
// Without global fog the legacy per-WORLD fog (SetWorldFog) still applies,
// preserving the earlier Go-side behavior for callers that use it.
func (r *Runtime) fogForObject(o *object, stage int32) fogMix {
	var out fogMix
	if o == nil || o.fogUse == 0 {
		return out
	}
	w := r.worldAt(stage, o.world)
	hasWorld := o.world >= 0 && w != nil
	// camera_enabled in the reference: a WORLD was applied, or the object
	// is a mesh/billboard (object_type 6/7 or billboard flag). Meshes do not
	// reach this sprite path, so only kind 7 matters here. Global fog wins
	// over the legacy per-world state once enabled, camera or not.
	if r.fogEnabled() {
		if !hasWorld && o.kind != 7 {
			return out
		}
		basis := defaultCameraBasis()
		if hasWorld {
			if cam, _, ok := r.worldCamera(stage, o.world); ok {
				basis = cam
			}
		}
		factor := fogFactorForDepth(fogAnchorDepth(o, basis, hasWorld), r.fog.near, r.fog.far)
		if factor > 0 {
			out.has, out.factor = true, factor
			out.color, out.tex, out.scrollX = r.fog.color, r.fog.tex, r.fog.scrollX
		}
		return out
	}
	if w == nil || !w.fogEnabled {
		return out
	}
	basis, _, _ := r.worldCamera(stage, o.world)
	out.has = true
	out.factor = fogFactorForDepth(fogAnchorDepth(o, basis, true), w.fogNear, w.fogFar)
	out.color = w.fogColor
	return out
}

// fogAnchorDepth is the camera distance at the object anchor. The reference
// computes it per fragment (world position when the camera path provides
// one); a per-object bake only has one depth for the whole sprite, so the
// anchor is used. Non-world sprites use the 2D shader's |sprite_z - camera_z|.
func fogAnchorDepth(o *object, basis cameraBasis, world bool) float32 {
	anchor := [3]float64{
		float64(o.x + o.xRep),
		float64(o.y + o.yRep),
		float64(o.z + o.zRep + o.centerZ + o.centerRepZ),
	}
	if !world {
		return float32(math.Abs(anchor[2] - basis.eye[2]))
	}
	d := camSub(anchor, basis.eye)
	return float32(math.Sqrt(camDot(d, d)))
}

// fogBake is the per-sprite fog input for the CPU bake. It mirrors the
// sprite.wgsl fog block: depth ramp factor, fallback color, and the
// screen-space fog texture with its horizontal scroll.
type fogBake struct {
	tex     *picture
	scrollX float32
	factor  float32
	color   [3]float32
	aff     affine
	viewW   int
	viewH   int
}

// fogTexel samples the fog texture at normalized (u,v) with the CLAMP +
// LINEAR sampler the reference renderer binds for the fog slot
// (render/mod.rs fog_sampler: ClampToEdge, Linear). Pixels are BGRA.
func fogTexel(p *picture, u, v float32) [4]float32 {
	w, h := p.Width, p.Height
	if w <= 0 || h <= 0 || len(p.Pixels) < w*h*4 {
		return [4]float32{}
	}
	fx := float64(u)*float64(w) - 0.5
	fy := float64(v)*float64(h) - 0.5
	x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
	fx, fy = fx-float64(x0), fy-float64(y0)
	clampX := func(x int) int { return min(max(x, 0), w-1) }
	clampY := func(y int) int { return min(max(y, 0), h-1) }
	read := func(x, y int) [4]float32 {
		i := (clampY(y)*w + clampX(x)) * 4
		return [4]float32{
			float32(p.Pixels[i]), float32(p.Pixels[i+1]),
			float32(p.Pixels[i+2]), float32(p.Pixels[i+3]),
		}
	}
	c00, c10 := read(x0, y0), read(x0+1, y0)
	c01, c11 := read(x0, y0+1), read(x0+1, y0+1)
	var out [4]float32
	for c := 0; c < 4; c++ {
		top := c00[c] + (c10[c]-c00[c])*float32(fx)
		bot := c01[c] + (c11[c]-c01[c])*float32(fx)
		out[c] = top + (bot-top)*float32(fy)
	}
	return out
}

// fogUVAt maps picture pixel (x,y) to the fog texture UV exactly as
// sprite.wgsl does: proj01 = screen/viewport, the fog texture stretched to
// the viewport with aspect correction and scrolled along X.
func (f *fogBake) fogUVAt(x, y int) (float32, float32) {
	vw := float64(max(f.viewW, 1))
	vh := float64(max(f.viewH, 1))
	tw := float64(max(f.tex.Width, 1))
	th := float64(max(f.tex.Height, 1))
	aspect := th / vh
	fogW := vw / tw * aspect
	fogH := vh / th
	fogX := -float64(f.scrollX)/tw*aspect - 0.5/vw
	fogY := 0.5 / vh
	sx := f.aff.ax*(float64(x)+0.5) + f.aff.bx*(float64(y)+0.5) + f.aff.tx
	sy := f.aff.ay*(float64(x)+0.5) + f.aff.by*(float64(y)+0.5) + f.aff.ty
	u := (sx/vw*fogW+fogX)*fogH + fogY
	v := sy/vh*fogH + fogY
	return float32(u), float32(v)
}
