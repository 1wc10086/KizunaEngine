// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"math"
	"strings"
)

// State-only specialized passes ported from eluna (siglus_rs vendor):
//
//   - StepFrameShape  (sub_10359D20)  -> shapeRuntimeForLayer
//   - StepFrameCamera (sub_10351EF0)  -> cameraRuntimeFromScope
//   - groundCorrection host callback -> applyGroundCorrection
//
// The Rust reference exposes the Shape/Camera output as scene state; its 2-D
// renderer never draws it. Go mirrors that contract: the geometry is published
// for hosts (hit testing, a 3-D camera owner) and does not alter rasterization.

// --- type-1 Shape -----------------------------------------------------------

// ShapeKind is the authored type-1 discriminator (native layerInfo+740).
type ShapeKind int

const (
	ShapePoint ShapeKind = iota
	ShapeCircle
	ShapeRect
	ShapeQuad
)

// ShapeRuntime is the native GetShapeParam payload. Exactly one geometry
// group is meaningful for the selected Kind:
//   - ShapePoint: Center
//   - ShapeCircle: Center, Radius
//   - ShapeRect: Rect (left, top, right, bottom; authored sign retained)
//   - ShapeQuad: Quad (transformed +/-8 corners in the reference order
//     [-8,-8], [8,-8], [-8,8], [8,8])
type ShapeRuntime struct {
	Kind   ShapeKind
	Center [2]float64
	Radius float64
	Rect   [4]float64
	Quad   [4][2]float64
}

// ShapeFrame is one type-1 layer's shape in player-local coordinates.
type ShapeFrame struct {
	Path    string
	Slot    string
	Label   string
	Plane   int
	Z       float64
	Opacity float64
	Shape   ShapeRuntime
}

// shapeLinearTransform applies the 2x2 linear block only (native
// shape_linear_transform): Go affine {a,b,c,d} is [m11,m12,m21,m22].
func shapeLinearTransform(transform affine, point [2]float64) [2]float64 {
	return [2]float64{
		transform.a*point[0] + transform.c*point[1],
		transform.b*point[0] + transform.d*point[1],
	}
}

// shapeRuntimeForLayer ports MMotionPlayer::StepFrameShape. The pass runs
// after type-7 bounds and consumes the post-MeshChain position: center comes
// from +120/+124, scale from the composite linear state (+604), and case 3
// additionally uses the layer 2x2 matrix (+92) and the active frame offset.
func shapeRuntimeForLayer(layer *motionLayerPose) (ShapeRuntime, bool) {
	if layer == nil || layer.layer.kind != 1 || layer.context.alpha <= 0 {
		return ShapeRuntime{}, false
	}
	center := [2]float64{layer.position[0], layer.position[1]}
	scaleX := layer.context.linear.sx
	scaleY := layer.context.linear.sy
	switch layer.layer.shapeKind {
	case 0:
		return ShapeRuntime{Kind: ShapePoint, Center: center}, true
	case 1:
		// sub_10359D20 case 1: (16 * composite zx) / 2.
		return ShapeRuntime{Kind: ShapeCircle, Center: center, Radius: 8 * scaleX}, true
	case 2:
		// case 2 builds center +/- (16*zx,16*zy)/2 without normalizing the
		// rectangle, so the authored sign of each scale is retained.
		halfX, halfY := 8*scaleX, 8*scaleY
		return ShapeRuntime{
			Kind: ShapeRect,
			Rect: [4]float64{center[0] - halfX, center[1] - halfY, center[0] + halfX, center[1] + halfY},
		}, true
	case 3:
		// Native case 3 transforms the four +/-8 local corners, subtracts
		// the transformed active-frame offset, then adds +120/+124.
		origin := shapeLinearTransform(layer.context.matrix, layer.sample.state.frameOffset)
		corners := [4][2]float64{{-8, -8}, {8, -8}, {-8, 8}, {8, 8}}
		var quad [4][2]float64
		for i, corner := range corners {
			point := shapeLinearTransform(layer.context.matrix, corner)
			quad[i] = [2]float64{center[0] + point[0] - origin[0], center[1] + point[1] - origin[1]}
		}
		return ShapeRuntime{Kind: ShapeQuad, Quad: quad}, true
	}
	return ShapeRuntime{}, false
}

// --- type-5 Camera ----------------------------------------------------------

// cameraFrameState is the type-5 frame payload (native frame+208). StepLayer
// interpolates only fov; target is a current-frame step value.
type cameraFrameState struct {
	fov    float64
	target string
}

// CameraRuntime is the per-MMotionPlayer StepFrameCamera output
// (player+0x1d2..+0x1f4 in the DLL). It is state, not a draw mutation.
type CameraRuntime struct {
	// LayerPath is the camera layer that produced this state.
	LayerPath string
	FOV       float64
	// Eye is the camera layer's post-MeshChain position.
	Eye [3]float64
	// Target is the resolved look-at layer position (or Eye when the camera
	// names no target / the target is not in the same player scope).
	Target [3]float64
	// ScreenOffset is the rounded Vec2 translation: the negative of the
	// target-minus-root delta, with Y combining target.y+target.z against
	// root.y+root.z exactly like the native camera step.
	ScreenOffset [2]float64
}

type cameraScopeRuntime struct {
	scope   string
	runtime CameraRuntime
}

// cameraRuntimeFromScope ports camera_runtime_from_scope_states: the first
// visible type-5 layer with a camera payload wins. A named target resolves by
// layer label or exact path inside the SAME player scope; a missing target
// falls back to the camera layer itself.
func cameraRuntimeFromScope(layers []motionLayerPose) (CameraRuntime, bool) {
	if len(layers) == 0 {
		return CameraRuntime{}, false
	}
	rootRaw := layers[0].context.position()
	for i := range layers {
		layer := &layers[i]
		if layer.layer.kind != 5 || layer.context.alpha <= 0 {
			continue
		}
		camera := layer.sample.state.camera
		if camera == nil {
			// The reference uses `?` inside the loop, so a visible type-5
			// layer without a camera payload aborts the whole pass instead
			// of falling through to a later camera. Keep that literal.
			return CameraRuntime{}, false
		}
		target := layer.position
		if camera.target != "" {
			for j := range layers {
				candidate := &layers[j]
				if (candidate.layer.hasLabel && candidate.layer.label == camera.target) || candidate.path == camera.target {
					target = candidate.position
					break
				}
			}
		}
		return CameraRuntime{
			LayerPath: layer.path,
			FOV:       camera.fov,
			Eye:       layer.position,
			Target:    target,
			ScreenOffset: [2]float64{
				math.Round(-(target[0] - rootRaw[0])),
				math.Round(-((target[1] + target[2]) - (rootRaw[1] + rootRaw[2]))),
			},
		}, true
	}
	return CameraRuntime{}, false
}

// --- groundCorrection host callback ----------------------------------------

// GroundCorrectionRequest mirrors eluna EmoteGroundCorrectionRequest. The
// original driver delegates the collision/ground geometry query to its host,
// so the portable runtime uses the same player-local coordinates.
type GroundCorrectionRequest struct {
	ParentPath        string
	HasParentPath     bool
	LayerPath         string
	ParentRawPosition [3]float64
	RawPosition       [3]float64
	PreviousDelta     [3]float64
	Coordinate        int64
	HasCoordinate     bool
}

// GroundCorrectionHook returns the corrected raw position for a layer whose
// authored groundCorrection flag is set. ok=false leaves the layer untouched.
// The hook must be deterministic and side-effect free: pose evaluation can run
// it more than once per host frame (physics anchor sampling plus rendering).
type GroundCorrectionHook func(GroundCorrectionRequest) ([3]float64, bool)

// Pose matrices include the canvas translation. Remove it at state and host
// boundaries so resizing the viewport never moves a model in world space.
func (p *Player) modelPosition(position [3]float64) [3]float64 {
	position[0] -= float64(p.w)/2 - p.origin[0]
	position[1] -= float64(p.h)/2 - p.origin[1]
	return position
}

// applyGroundCorrection ports apply_ground_correction_specialized_pass. It
// runs before Anchor/MeshChain and adjusts the layer plus every descendant
// (preorder path prefix) by the returned delta. Sprites and nested player
// contexts are emitted from these contexts afterwards, so they inherit the
// same translation.
func (p *Player) applyGroundCorrection(layers []motionLayerPose) {
	hook := p.groundHook
	if hook == nil {
		return
	}
	for index := range layers {
		layer := &layers[index]
		if !layer.layer.groundCorrection {
			continue
		}
		path := layer.path
		parentPath, hasParent := "", false
		if cut := strings.LastIndexByte(path, '/'); cut >= 0 {
			parentPath, hasParent = path[:cut], true
		}
		var parentRaw [3]float64
		if hasParent {
			for i := range layers {
				if layers[i].path == parentPath {
					parentRaw = p.modelPosition(layers[i].context.position())
					break
				}
			}
		}
		raw := p.modelPosition(layer.context.position())
		// A missing previous entry is the first/reset frame: native zeroes
		// layer+108, so the reference falls back to the current raw position.
		previous, ok := p.groundPrevious[path]
		if !ok {
			previous = raw
		}
		corrected, ok := hook(GroundCorrectionRequest{
			ParentPath:        parentPath,
			HasParentPath:     hasParent,
			LayerPath:         path,
			ParentRawPosition: parentRaw,
			RawPosition:       raw,
			PreviousDelta:     [3]float64{raw[0] - previous[0], raw[1] - previous[1], raw[2] - previous[2]},
			Coordinate:        int64(layer.layer.plane),
			HasCoordinate:     layer.layer.hasPlane,
		})
		if !ok || !isFinite(corrected[0]) || !isFinite(corrected[1]) || !isFinite(corrected[2]) {
			continue
		}
		delta := [3]float64{corrected[0] - raw[0], corrected[1] - raw[1], corrected[2] - raw[2]}
		if delta == [3]float64{} {
			continue
		}
		prefix := path + "/"
		for i := index; i < len(layers); i++ {
			state := &layers[i]
			if state.path != path && !strings.HasPrefix(state.path, prefix) {
				continue
			}
			state.context.matrix.x += delta[0]
			state.context.matrix.y += delta[1]
			state.context.z += delta[2]
		}
	}
}

// collectGroundPositions records this walk's finalized raw layer positions
// (post-Anchor, pre-MeshChain) for the next frame's groundCorrection and
// nested-motion direction mode 2. The map is swapped in only after a render
// walk, so evaluations within one frame never see their own output.
func (p *Player) collectGroundPositions(layers []motionLayerPose) {
	if p.groundPending == nil {
		p.groundPending = make(map[string][3]float64, len(layers))
	}
	for i := range layers {
		p.groundPending[layers[i].path] = p.modelPosition(layers[i].context.position())
	}
}

// publishGroundPositions swaps the collected positions into the previous
// snapshot consumed by the next frame.
func (p *Player) publishGroundPositions() {
	if !p.siglus || len(p.groundPending) == 0 {
		return
	}
	p.groundPrevious, p.groundPending = p.groundPending, p.groundPrevious
	clear(p.groundPending)
}

// beginSpecializedFrame resets the per-walk specialized output. Ground
// positions are collected fresh by every walk that evaluates poses.
func (p *Player) beginSpecializedFrame() {
	if !p.siglus {
		return
	}
	p.shapeFrames = p.shapeFrames[:0]
	p.cameraScopes = p.cameraScopes[:0]
	p.rootCameraScope = ""
	clear(p.groundPending)
}

// recordSpecializedScope runs the state-only per-scope passes after the base
// StepFrame: StepFrameCamera then StepFrameShape. Every MMotionPlayer scope
// (root, nested type-3, particle child) records independently.
func (p *Player) recordSpecializedScope(pose *motionPose) {
	if len(pose.layers) == 0 {
		return
	}
	scope := pose.layers[0].path
	if p.rootCameraScope == "" {
		p.rootCameraScope = scope
	}
	if camera, ok := cameraRuntimeFromScope(pose.layers); ok {
		camera.Eye = p.modelPosition(camera.Eye)
		camera.Target = p.modelPosition(camera.Target)
		p.cameraScopes = append(p.cameraScopes, cameraScopeRuntime{scope: scope, runtime: camera})
	}
	x := float64(p.w)/2 - p.origin[0]
	y := float64(p.h)/2 - p.origin[1]
	for i := range pose.layers {
		layer := &pose.layers[i]
		if shape, ok := shapeRuntimeForLayer(layer); ok {
			shape.Center[0], shape.Center[1] = shape.Center[0]-x, shape.Center[1]-y
			switch shape.Kind {
			case ShapeRect:
				shape.Rect[0], shape.Rect[2] = shape.Rect[0]-x, shape.Rect[2]-x
				shape.Rect[1], shape.Rect[3] = shape.Rect[1]-y, shape.Rect[3]-y
			case ShapeQuad:
				for j := range shape.Quad {
					shape.Quad[j][0] -= x
					shape.Quad[j][1] -= y
				}
			}
			p.shapeFrames = append(p.shapeFrames, ShapeFrame{
				Path: layer.path, Slot: layer.slot, Label: layer.layer.label,
				Plane: layer.layer.plane, Z: layer.context.z, Opacity: layer.context.alpha,
				Shape: shape,
			})
		}
	}
}

// --- host accessors --------------------------------------------------------

// SetGroundCorrectionHook installs the host geometry callback used by native
// groundCorrection. Forks share the function value but own their position
// snapshots; changing the hook dirties the player.
func (p *Player) SetGroundCorrectionHook(hook GroundCorrectionHook) {
	p.groundHook = hook
	p.dirty = true
}

// ShapeFrames returns the type-1 shape runtimes resolved by the last stencil
// scene walk, in scope/preorder order. It is state only: nothing is drawn.
func (p *Player) ShapeFrames() []ShapeFrame {
	return append([]ShapeFrame(nil), p.shapeFrames...)
}

// CameraRuntime returns the StepFrameCamera state of the root MMotionPlayer
// (the same scope the native stereovision FOV is taken from).
func (p *Player) CameraRuntime() (CameraRuntime, bool) {
	for i := range p.cameraScopes {
		if p.cameraScopes[i].scope == p.rootCameraScope {
			return p.cameraScopes[i].runtime, true
		}
	}
	return CameraRuntime{}, false
}

// CameraRuntimes returns the camera state of every MMotionPlayer scope that
// produced one, keyed by flattened scope-root layer path.
func (p *Player) CameraRuntimes() map[string]CameraRuntime {
	out := make(map[string]CameraRuntime, len(p.cameraScopes))
	for i := range p.cameraScopes {
		out[p.cameraScopes[i].scope] = p.cameraScopes[i].runtime
	}
	return out
}

// CameraRuntimeForScope looks up one scope's camera state.
func (p *Player) CameraRuntimeForScope(scope string) (CameraRuntime, bool) {
	for i := range p.cameraScopes {
		if p.cameraScopes[i].scope == scope {
			return p.cameraScopes[i].runtime, true
		}
	}
	return CameraRuntime{}, false
}
