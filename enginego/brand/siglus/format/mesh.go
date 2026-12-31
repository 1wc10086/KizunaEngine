// SPDX-License-Identifier: MPL-2.0

package format

import (
	"bytes"
	"compress/flate"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"kizuna/enginego/brand/siglus/resource"
)

// Mesh lighting types (Rust MeshLightingType). Only the values are kept:
// the Go CPU rasterizer does not build GPU effects from them.
const (
	MeshLightingNone                int32 = 0
	MeshLightingLambert             int32 = 1
	MeshLightingBlinnPhong          int32 = 2
	MeshLightingPerPixelBlinnPhong  int32 = 3
	MeshLightingPerPixelHalfLambert int32 = 4
	MeshLightingToon                int32 = 5
	MeshLightingFixedFunction       int32 = 6
	MeshLightingPerPixelFixedFunc   int32 = 7
	MeshLightingBump                int32 = 8
	MeshLightingParallax            int32 = 9
)

// MeshAnimControllerStepSec is the Rust MESH_ANIM_CONTROLLER_STEP_SEC
// (60/4800): one controller frame advances animation time by this much.
const MeshAnimControllerStepSec float32 = 60.0 / 4800.0

// MeshVertex is Rust MeshTriVertex (vertex layout of the sgmesh files).
type MeshVertex struct {
	Pos         [3]float32
	UV          [2]float32
	Normal      [3]float32
	Tangent     [3]float32
	Binormal    [3]float32
	Color       [4]float32
	BoneIndices [4]uint16
	BoneWeights [4]float32
}

// MeshMaterial keeps only the fields the CPU rasterizer shades with.
// sgmesh/effect fields Rust keeps for GPU effect selection (shader
// option, rim/parallax, lights, mrbd/rgb, shadow bias, ...) are read
// and discarded by the parsers: Go has no effect programs.
type MeshMaterial struct {
	Diffuse, Ambient, Specular, Emissive [4]float32
	Power                                float32
	LightingType                         int32
	AlphaTestEnable                      bool
	AlphaRef                             float32
	CullDisable                          bool
	UseMeshTex                           bool
	UseMulVertexColor                    bool
	MulVertexColorRate                   float32
	// Absolute resolved path, or "" when missing/unfiled.
	NormalTexturePath string
	ToonTexturePath   string
}

func defaultMeshMaterial() MeshMaterial {
	return MeshMaterial{
		Diffuse:            [4]float32{1, 1, 1, 1},
		Ambient:            [4]float32{1, 1, 1, 1},
		Specular:           [4]float32{0, 0, 0, 1},
		Emissive:           [4]float32{0, 0, 0, 1},
		Power:              16,
		LightingType:       MeshLightingNone,
		AlphaRef:           0.001,
		UseMeshTex:         true,
		MulVertexColorRate: 1,
	}
}

// MeshPrimitive is one material/texture subset (Rust MeshPrimitive
// minus the GPU runtime description).
type MeshPrimitive struct {
	FrameIndex  int
	TexturePath string
	Material    MeshMaterial
	Vertices    []MeshVertex
	Bones       []BoneBinding
}

// BoneBinding ties a primitive bone lane to a frame (Rust BoneBinding).
type BoneBinding struct {
	FrameName    string
	FrameIndex   int
	OffsetMatrix Mat4
}

// FrameNode is one node of the .x frame hierarchy (Rust FrameNode).
type FrameNode struct {
	Name      string
	BaseLocal Mat4
	Children  []int
}

// AnimationClip is Rust AnimationClip (one AnimationSet).
type AnimationClip struct {
	Name       string
	MaxTime    int64
	OpenClosed bool
	Tracks     map[string]AnimationTrack
}

// AnimationTrack is Rust AnimationTrack.
type AnimationTrack struct {
	RotationKeys []QuatKey
	ScaleKeys    []Vec3Key
	PositionKeys []Vec3Key
	MatrixKeys   []MatKey
}

// Vec3Key is Rust Vec3Key.
type Vec3Key struct {
	Time  int64
	Value [3]float32
}

// QuatKey is Rust QuatKey.
type QuatKey struct {
	Time  int64
	Value Quat
}

// MatKey is Rust MatKey.
type MatKey struct {
	Time  int64
	Value Mat4
}

// MeshAsset is the parsed mesh (Rust MeshAsset). Vertices is the
// flattened triangle soup sampled at time 0, kept for bounds checks;
// Primitives carry the per-material subsets used for rasterizing.
type MeshAsset struct {
	SourcePath     string
	TexturePath    string
	Vertices       []MeshVertex
	BoneCount      int
	TicksPerSecond float32
	Primitives     []MeshPrimitive
	Frames         []FrameNode
	Animations     []AnimationClip
}

// ---------------------------------------------------------------------
// Quat / Mat4 math (Rust Quat/Mat4, row-major, row-vector convention:
// transform_point computes p * M).
// ---------------------------------------------------------------------

// Quat is a rotation quaternion (x,y,z,w), as in Rust.
type Quat struct {
	X, Y, Z, W float32
}

// NormalizeQuat returns the unit quaternion, or identity when degenerate.
func (q Quat) NormalizeQuat() Quat {
	l := math.Sqrt(float64(q.X*q.X + q.Y*q.Y + q.Z*q.Z + q.W*q.W))
	if l <= 1e-8 {
		return Quat{W: 1}
	}
	inv := float32(1.0 / l)
	return Quat{X: q.X * inv, Y: q.Y * inv, Z: q.Z * inv, W: q.W * inv}
}

// NlerpQuat is Rust Quat::nlerp (normalized lerp with shortest path).
func NlerpQuat(a Quat, b Quat, t float32) Quat {
	dot := a.X*b.X + a.Y*b.Y + a.Z*b.Z + a.W*b.W
	if dot < 0 {
		b = Quat{X: -b.X, Y: -b.Y, Z: -b.Z, W: -b.W}
	}
	k := meshClampF(t, 0, 1)
	return Quat{
		X: a.X + (b.X-a.X)*k,
		Y: a.Y + (b.Y-a.Y)*k,
		Z: a.Z + (b.Z-a.Z)*k,
		W: a.W + (b.W-a.W)*k,
	}.NormalizeQuat()
}

// Mat4 is Rust Mat4: row-major m[row][col], row-vector convention.
type Mat4 struct {
	M [4][4]float32
}

// IdentityMat4 is Rust Mat4::identity.
func IdentityMat4() Mat4 {
	return Mat4{M: [4][4]float32{
		{1, 0, 0, 0},
		{0, 1, 0, 0},
		{0, 0, 1, 0},
		{0, 0, 0, 1},
	}}
}

// Mat4FromXValues is Rust Mat4::from_x_values (DirectX .x order).
func Mat4FromXValues(vals [16]float32) Mat4 {
	return Mat4{M: [4][4]float32{
		{vals[0], vals[1], vals[2], vals[3]},
		{vals[4], vals[5], vals[6], vals[7]},
		{vals[8], vals[9], vals[10], vals[11]},
		{vals[12], vals[13], vals[14], vals[15]},
	}}
}

// Mul is Rust Mat4::mul (standard matrix product, self * rhs).
func (m Mat4) Mul(rhs Mat4) Mat4 {
	var out [4][4]float32
	for r := 0; r < 4; r++ {
		for c := 0; c < 4; c++ {
			out[r][c] = m.M[r][0]*rhs.M[0][c] + m.M[r][1]*rhs.M[1][c] +
				m.M[r][2]*rhs.M[2][c] + m.M[r][3]*rhs.M[3][c]
		}
	}
	return Mat4{M: out}
}

// TransformPoint is Rust Mat4::transform_point (affine, with translation).
func (m Mat4) TransformPoint(p [3]float32) [3]float32 {
	return [3]float32{
		p[0]*m.M[0][0] + p[1]*m.M[1][0] + p[2]*m.M[2][0] + m.M[3][0],
		p[0]*m.M[0][1] + p[1]*m.M[1][1] + p[2]*m.M[2][1] + m.M[3][1],
		p[0]*m.M[0][2] + p[1]*m.M[1][2] + p[2]*m.M[2][2] + m.M[3][2],
	}
}

// TransformVector is Rust Mat4::transform_vector (no translation).
func (m Mat4) TransformVector(p [3]float32) [3]float32 {
	return [3]float32{
		p[0]*m.M[0][0] + p[1]*m.M[1][0] + p[2]*m.M[2][0],
		p[0]*m.M[0][1] + p[1]*m.M[1][1] + p[2]*m.M[2][1],
		p[0]*m.M[0][2] + p[1]*m.M[1][2] + p[2]*m.M[2][2],
	}
}

// LerpMat4 is Rust Mat4::lerp.
func LerpMat4(a Mat4, b Mat4, t float32) Mat4 {
	k := meshClampF(t, 0, 1)
	var out [4][4]float32
	for r := 0; r < 4; r++ {
		for c := 0; c < 4; c++ {
			out[r][c] = a.M[r][c] + (b.M[r][c]-a.M[r][c])*k
		}
	}
	return Mat4{M: out}
}

// Mat4FromSRT is Rust Mat4::from_scale_rotation_translation.
func Mat4FromSRT(scale [3]float32, rot Quat, pos [3]float32) Mat4 {
	q := rot.NormalizeQuat()
	xx, yy, zz := q.X*q.X, q.Y*q.Y, q.Z*q.Z
	xy, xz, yz := q.X*q.Y, q.X*q.Z, q.Y*q.Z
	wx, wy, wz := q.W*q.X, q.W*q.Y, q.W*q.Z
	m := IdentityMat4()
	m.M[0][0] = (1.0 - 2.0*(yy+zz)) * scale[0]
	m.M[0][1] = (2.0 * (xy + wz)) * scale[0]
	m.M[0][2] = (2.0 * (xz - wy)) * scale[0]
	m.M[1][0] = (2.0 * (xy - wz)) * scale[1]
	m.M[1][1] = (1.0 - 2.0*(xx+zz)) * scale[1]
	m.M[1][2] = (2.0 * (yz + wx)) * scale[1]
	m.M[2][0] = (2.0 * (xz + wy)) * scale[2]
	m.M[2][1] = (2.0 * (yz - wx)) * scale[2]
	m.M[2][2] = (1.0 - 2.0*(xx+yy)) * scale[2]
	m.M[3][0], m.M[3][1], m.M[3][2] = pos[0], pos[1], pos[2]
	return m
}

// DecomposeSRT is Rust Mat4::decompose_srt.
func (m Mat4) DecomposeSRT() (scale [3]float32, rot Quat, pos [3]float32) {
	pos = [3]float32{m.M[3][0], m.M[3][1], m.M[3][2]}
	sx := meshMaxF(1e-8, float32(math.Sqrt(float64(
		m.M[0][0]*m.M[0][0]+m.M[0][1]*m.M[0][1]+m.M[0][2]*m.M[0][2]))))
	sy := meshMaxF(1e-8, float32(math.Sqrt(float64(
		m.M[1][0]*m.M[1][0]+m.M[1][1]*m.M[1][1]+m.M[1][2]*m.M[1][2]))))
	sz := meshMaxF(1e-8, float32(math.Sqrt(float64(
		m.M[2][0]*m.M[2][0]+m.M[2][1]*m.M[2][1]+m.M[2][2]*m.M[2][2]))))
	scale = [3]float32{sx, sy, sz}
	r00, r01, r02 := m.M[0][0]/sx, m.M[0][1]/sx, m.M[0][2]/sx
	r10, r11, r12 := m.M[1][0]/sy, m.M[1][1]/sy, m.M[1][2]/sy
	r20, r21, r22 := m.M[2][0]/sz, m.M[2][1]/sz, m.M[2][2]/sz
	trace := r00 + r11 + r22
	if trace > 0 {
		s := float32(math.Sqrt(float64(trace+1.0))) * 2.0
		rot = Quat{W: 0.25 * s, X: (r21 - r12) / s, Y: (r02 - r20) / s, Z: (r10 - r01) / s}
	} else if r00 > r11 && r00 > r22 {
		s := float32(math.Sqrt(float64(1.0+r00-r11-r22))) * 2.0
		rot = Quat{W: (r21 - r12) / s, X: 0.25 * s, Y: (r01 + r10) / s, Z: (r02 + r20) / s}
	} else if r11 > r22 {
		s := float32(math.Sqrt(float64(1.0+r11-r00-r22))) * 2.0
		rot = Quat{W: (r02 - r20) / s, X: (r01 + r10) / s, Y: 0.25 * s, Z: (r12 + r21) / s}
	} else {
		s := float32(math.Sqrt(float64(1.0+r22-r00-r11))) * 2.0
		rot = Quat{W: (r10 - r01) / s, X: (r01 + r10) / s, Y: (r12 + r21) / s, Z: 0.25 * s}
	}
	return scale, rot.NormalizeQuat(), pos
}

func meshClampF(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func meshMaxF(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func meshMinF(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func meshCross3(a, b [3]float32) [3]float32 {
	return [3]float32{
		a[1]*b[2] - a[2]*b[1],
		a[2]*b[0] - a[0]*b[2],
		a[0]*b[1] - a[1]*b[0],
	}
}

// meshNormalize3 is Rust normalize3 (falls back to +Z when degenerate).
func meshNormalize3(v [3]float32) [3]float32 {
	l := float32(math.Sqrt(float64(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])))
	if l <= 1e-8 {
		return [3]float32{0, 0, 1}
	}
	return [3]float32{v[0] / l, v[1] / l, v[2] / l}
}

func meshLerp3(a, b [3]float32, t float32) [3]float32 {
	k := meshClampF(t, 0, 1)
	return [3]float32{
		a[0] + (b[0]-a[0])*k,
		a[1] + (b[1]-a[1])*k,
		a[2] + (b[2]-a[2])*k,
	}
}

// ---------------------------------------------------------------------
// MeshAnimationState (Rust MeshAnimationState, ported 1:1).
// Option<String>/Option<usize> become a value plus a Has* flag.
// ---------------------------------------------------------------------

// MeshAnimationState mirrors the Rust controller state.
type MeshAnimationState struct {
	ClipName       string
	ClipIndex      int
	HasClipName    bool
	HasClipIndex   bool
	BlendClipName  string
	BlendClipIndex int
	HasBlendName   bool
	HasBlendIndex  bool
	BlendWeight    float32
	// TimeSec is the object-local controller time advanced by ticks.
	TimeSec              float32
	Rate                 float32
	TimeOffsetSec        float32
	HoldTimeSec          float32 // frozen sample time used while paused
	Paused               bool
	Looped               bool
	AnimTrackNo          uint32 // toggled 0/1 on clip change (tona3-like)
	AnimShiftTimeSec     float32
	IsAnim               bool
	PrevClipName         string
	PrevClipIndex        int
	HasPrevName          bool
	HasPrevIndex         bool
	PrevTimeSec          float32
	PrevTimeOffsetSec    float32
	PrevRate             float32
	TransitionElapsedSec float32
}

// DefaultMeshAnimationState is Rust MeshAnimationState::default.
func DefaultMeshAnimationState() MeshAnimationState {
	return MeshAnimationState{
		Rate:     1,
		Looped:   true,
		IsAnim:   true,
		PrevRate: 1,
	}
}

// Sanitized is Rust MeshAnimationState::sanitized (returns a copy).
func (s MeshAnimationState) Sanitized() MeshAnimationState {
	out := s
	out.BlendWeight = meshClampF(out.BlendWeight, 0, 1)
	out.TimeSec = meshMaxF(0, out.TimeSec)
	out.Rate = meshMaxF(0, out.Rate)
	out.TimeOffsetSec = meshMaxF(0, out.TimeOffsetSec)
	out.HoldTimeSec = meshMaxF(0, out.HoldTimeSec)
	out.AnimShiftTimeSec = meshMaxF(0, out.AnimShiftTimeSec)
	out.PrevTimeSec = meshMaxF(0, out.PrevTimeSec)
	out.PrevTimeOffsetSec = meshMaxF(0, out.PrevTimeOffsetSec)
	out.PrevRate = meshMaxF(0, out.PrevRate)
	out.TransitionElapsedSec = meshMaxF(0, out.TransitionElapsedSec)
	if out.AnimShiftTimeSec <= 0 {
		out.PrevClipName, out.HasPrevName = "", false
		out.PrevClipIndex, out.HasPrevIndex = 0, false
		out.PrevTimeSec = 0
		out.PrevTimeOffsetSec = 0
		out.PrevRate = 1
		out.TransitionElapsedSec = 0
	}
	return out
}

// CurrentSampleBaseSec is Rust current_sample_base_sec.
func (s MeshAnimationState) CurrentSampleBaseSec() float32 {
	if s.Paused || !s.IsAnim {
		return meshMaxF(0, s.HoldTimeSec)
	}
	return meshMaxF(0, s.TimeSec) * meshMaxF(0, s.Rate)
}

// CurrentSampleTimeSec is Rust current_sample_time_sec.
func (s MeshAnimationState) CurrentSampleTimeSec() float32 {
	return s.CurrentSampleBaseSec() + meshMaxF(0, s.TimeOffsetSec)
}

// PreviousTrackSampleTimeSec is Rust previous_track_sample_time_sec.
func (s MeshAnimationState) PreviousTrackSampleTimeSec() float32 {
	return meshMaxF(0, s.PrevTimeSec)*meshMaxF(0, s.PrevRate) + meshMaxF(0, s.PrevTimeOffsetSec)
}

// PreviousTrackWeight is Rust previous_track_weight.
func (s MeshAnimationState) PreviousTrackWeight() float32 {
	if (!s.HasPrevName && !s.HasPrevIndex) || s.AnimShiftTimeSec <= 0 {
		return 0
	}
	return meshClampF(1.0-(s.TransitionElapsedSec/s.AnimShiftTimeSec), 0, 1)
}

// CurrentTrackWeight is Rust current_track_weight.
func (s MeshAnimationState) CurrentTrackWeight() float32 {
	return meshClampF(1.0-s.PreviousTrackWeight(), 0, 1)
}

// PreviousTrackSpeed is Rust previous_track_speed.
func (s MeshAnimationState) PreviousTrackSpeed() float32 {
	if (!s.HasPrevName && !s.HasPrevIndex) || s.AnimShiftTimeSec <= 0 {
		return 0
	}
	return meshClampF(1.0-(s.TransitionElapsedSec/s.AnimShiftTimeSec), 0, 1)
}

// CurrentTrackSpeed is Rust current_track_speed.
func (s MeshAnimationState) CurrentTrackSpeed() float32 {
	if (!s.HasPrevName && !s.HasPrevIndex) || s.AnimShiftTimeSec <= 0 {
		return 1
	}
	return meshClampF(s.TransitionElapsedSec/s.AnimShiftTimeSec, 0, 1)
}

// SetAnimShiftTimeSec is Rust set_anim_shift_time_sec.
func (s *MeshAnimationState) SetAnimShiftTimeSec(shiftSec float32) {
	s.AnimShiftTimeSec = meshMaxF(0, shiftSec)
	*s = s.Sanitized()
}

// ChangeAnimationClip is Rust change_animation_clip.
func (s *MeshAnimationState) ChangeAnimationClip(name string, hasName bool, index int, hasIndex bool) {
	if s.ClipName == name && s.HasClipName == hasName && s.ClipIndex == index && s.HasClipIndex == hasIndex {
		return
	}
	s.PrevClipName, s.HasPrevName = s.ClipName, s.HasClipName
	s.PrevClipIndex, s.HasPrevIndex = s.ClipIndex, s.HasClipIndex
	s.PrevTimeSec = meshMaxF(0, s.TimeSec)
	s.PrevTimeOffsetSec = meshMaxF(0, s.TimeOffsetSec)
	s.PrevRate = meshMaxF(0, s.Rate)
	s.ClipName, s.HasClipName = name, hasName
	s.ClipIndex, s.HasClipIndex = index, hasIndex
	s.TimeSec = 0
	s.HoldTimeSec = 0
	s.TransitionElapsedSec = 0
	if s.AnimTrackNo == 0 {
		s.AnimTrackNo = 1
	} else {
		s.AnimTrackNo = 0
	}
	if s.AnimShiftTimeSec <= 0 {
		s.PrevClipName, s.HasPrevName = "", false
		s.PrevClipIndex, s.HasPrevIndex = 0, false
		s.PrevTimeSec = 0
		s.PrevTimeOffsetSec = 0
		s.PrevRate = 1
	}
	*s = s.Sanitized()
}

// ChangeAnimationClipByName changes the current clip by name.
func (s *MeshAnimationState) ChangeAnimationClipByName(name string) {
	s.ChangeAnimationClip(name, true, 0, false)
}

// ChangeAnimationClipByIndex changes the current clip by index.
func (s *MeshAnimationState) ChangeAnimationClipByIndex(index int) {
	s.ChangeAnimationClip("", false, index, true)
}

// AdvanceControllerFrames is Rust advance_controller_frames.
func (s *MeshAnimationState) AdvanceControllerFrames(deltaFrames int32) {
	if deltaFrames < 0 {
		deltaFrames = 0
	}
	deltaSec := float32(deltaFrames) * MeshAnimControllerStepSec
	if !s.Paused && s.IsAnim {
		hasPrev := s.HasPrevName || s.HasPrevIndex
		if hasPrev && s.AnimShiftTimeSec > 0 {
			start := meshMaxF(0, s.TransitionElapsedSec)
			end := meshMinF(start+deltaSec, s.AnimShiftTimeSec)
			activeDelta := meshMaxF(0, end-start)
			if activeDelta > 0 {
				shift := meshMaxF(0.000001, s.AnimShiftTimeSec)
				curAdvance := ((end * end) - (start * start)) / (2.0 * shift)
				prevAdvance := activeDelta - curAdvance
				s.TimeSec = meshMaxF(0, meshMaxF(0, s.TimeSec)+meshMaxF(0, curAdvance))
				s.PrevTimeSec = meshMaxF(0, meshMaxF(0, s.PrevTimeSec)+meshMaxF(0, prevAdvance))
				s.TransitionElapsedSec = meshMaxF(0, end)
			}
			if deltaSec > activeDelta {
				s.TimeSec = meshMaxF(0, meshMaxF(0, s.TimeSec)+(deltaSec-activeDelta))
			}
			if s.TransitionElapsedSec >= s.AnimShiftTimeSec {
				s.PrevClipName, s.HasPrevName = "", false
				s.PrevClipIndex, s.HasPrevIndex = 0, false
				s.PrevTimeSec = 0
				s.PrevTimeOffsetSec = 0
				s.PrevRate = 1
				s.TransitionElapsedSec = 0
			}
		} else {
			s.TimeSec = meshMaxF(0, meshMaxF(0, s.TimeSec)+deltaSec)
			if hasPrev {
				s.PrevClipName, s.HasPrevName = "", false
				s.PrevClipIndex, s.HasPrevIndex = 0, false
				s.PrevTimeSec = 0
				s.PrevTimeOffsetSec = 0
				s.PrevRate = 1
				s.TransitionElapsedSec = 0
			}
		}
	}
	*s = s.Sanitized()
}

func meshClipRef(name string, hasName bool, idx int, hasIdx bool) (*string, *int) {
	var np *string
	if hasName {
		n := name
		np = &n
	}
	var ip *int
	if hasIdx {
		i := idx
		ip = &i
	}
	return np, ip
}

// ---------------------------------------------------------------------
// MeshAsset sampling (Rust MeshAsset::sample_vertices_with_clip and
// PoseState::new_with_state). Go samples posed vertices on the CPU;
// the Rust GPU batch split is not needed.
// ---------------------------------------------------------------------

// BoundsSize is Rust MeshAsset::bounds_size.
func (a *MeshAsset) BoundsSize() [3]float32 {
	verts := a.Vertices
	if len(verts) == 0 {
		verts = a.SampleVerticesAt(0)
	}
	if len(verts) == 0 {
		return [3]float32{}
	}
	minP := [3]float32{float32(math.Inf(1)), float32(math.Inf(1)), float32(math.Inf(1))}
	maxP := [3]float32{float32(math.Inf(-1)), float32(math.Inf(-1)), float32(math.Inf(-1))}
	for _, v := range verts {
		for axis := 0; axis < 3; axis++ {
			minP[axis] = meshMinF(minP[axis], v.Pos[axis])
			maxP[axis] = meshMaxF(maxP[axis], v.Pos[axis])
		}
	}
	return [3]float32{
		meshMaxF(0, maxP[0]-minP[0]),
		meshMaxF(0, maxP[1]-minP[1]),
		meshMaxF(0, maxP[2]-minP[2]),
	}
}

// IsSkinned is Rust MeshAsset::is_skinned.
func (a *MeshAsset) IsSkinned() bool {
	if a.BoneCount == 0 {
		return false
	}
	for i := range a.Primitives {
		p := &a.Primitives[i]
		if len(p.Bones) == 0 {
			continue
		}
		for _, v := range p.Vertices {
			sum := float32(0)
			for _, w := range v.BoneWeights {
				sum += w
			}
			if sum > 0 {
				return true
			}
		}
	}
	return false
}

// DurationSeconds is Rust MeshAsset::duration_seconds.
func (a *MeshAsset) DurationSeconds() float32 {
	d := float32(0)
	for _, clip := range a.Animations {
		d = meshMaxF(d, a.secondsFromTicks(clip.MaxTime))
	}
	return d
}

func (a *MeshAsset) secondsFromTicks(ticks int64) float32 {
	return float32(ticks) / meshMaxF(1, a.TicksPerSecond)
}

func (a *MeshAsset) ticksFromSeconds(sec float32) int64 {
	return int64(meshMaxF(0, sec) * meshMaxF(1, a.TicksPerSecond))
}

// AnimationClipNames is Rust MeshAsset::animation_clip_names.
func (a *MeshAsset) AnimationClipNames() []string {
	out := make([]string, len(a.Animations))
	for i, c := range a.Animations {
		out[i] = c.Name
	}
	return out
}

// resolveClipIndex is Rust resolve_clip_index: name wins over index,
// both fall back to clip 0 when any animation exists (kept faithful,
// including the fallback when a blend/prev name fails to match).
func (a *MeshAsset) resolveClipIndex(name *string, idx *int) int {
	if name != nil {
		for i := range a.Animations {
			if strings.EqualFold(a.Animations[i].Name, *name) {
				return i
			}
		}
	}
	if idx != nil && *idx >= 0 && *idx < len(a.Animations) {
		return *idx
	}
	if len(a.Animations) == 0 {
		return -1
	}
	return 0
}

func (a *MeshAsset) clipAt(idx int) *AnimationClip {
	if idx < 0 || idx >= len(a.Animations) {
		return nil
	}
	return &a.Animations[idx]
}

// SampleVerticesAt samples at a time with the default (first) clip.
func (a *MeshAsset) SampleVerticesAt(timeSec float32) []MeshVertex {
	return a.SampleVerticesWithClip(timeSec, "", -1)
}

// SampleVerticesWithClip is Rust sample_vertices_with_clip. An empty
// name / negative index means "not set".
func (a *MeshAsset) SampleVerticesWithClip(timeSec float32, clipName string, clipIndex int) []MeshVertex {
	state := DefaultMeshAnimationState()
	state.TimeSec = timeSec
	if clipName != "" {
		state.ClipName, state.HasClipName = clipName, true
	}
	if clipIndex >= 0 {
		state.ClipIndex, state.HasClipIndex = clipIndex, true
	}
	return a.SampleVertices(&state)
}

// SampleVertices poses the mesh for the given animation state and
// returns a fresh slice (the caller rasterizes immediately; reuse is
// the caller's problem). Primitives keep their order in the output:
// primitive i occupies the next len(Vertices) entries.
func (a *MeshAsset) SampleVertices(state *MeshAnimationState) []MeshVertex {
	if state == nil {
		d := DefaultMeshAnimationState()
		state = &d
	}
	if len(a.Primitives) == 0 {
		out := make([]MeshVertex, len(a.Vertices))
		copy(out, a.Vertices)
		return out
	}
	pose := newMeshPoseState(a, state)
	total := 0
	for i := range a.Primitives {
		total += len(a.Primitives[i].Vertices)
	}
	out := make([]MeshVertex, 0, total)
	for i := range a.Primitives {
		prim := &a.Primitives[i]
		frameWorld := IdentityMat4()
		if prim.FrameIndex >= 0 && prim.FrameIndex < len(pose.combined) {
			frameWorld = pose.combined[prim.FrameIndex]
		}
		for j := range prim.Vertices {
			src := prim.Vertices[j]
			var pos, normal [3]float32
			if len(prim.Bones) == 0 {
				pos = frameWorld.TransformPoint(src.Pos)
				normal = frameWorld.TransformVector(src.Normal)
			} else {
				pos, normal = meshSkinVertex(&src, prim, pose)
			}
			out = append(out, MeshVertex{
				Pos:         pos,
				UV:          src.UV,
				Normal:      meshNormalize3(normal),
				Tangent:     src.Tangent,
				Binormal:    src.Binormal,
				Color:       src.Color,
				BoneIndices: src.BoneIndices,
				BoneWeights: src.BoneWeights,
			})
		}
	}
	return out
}

type meshPoseState struct {
	combined    []Mat4
	frameLookup map[string]int
}

func newMeshPoseState(asset *MeshAsset, state *MeshAnimationState) *meshPoseState {
	lookup := make(map[string]int, len(asset.Frames))
	for i, f := range asset.Frames {
		lookup[f.Name] = i
	}
	clipName, clipIdx := meshClipRef(state.ClipName, state.HasClipName, state.ClipIndex, state.HasClipIndex)
	clip := asset.clipAt(asset.resolveClipIndex(clipName, clipIdx))
	blendName, blendIdx := meshClipRef(state.BlendClipName, state.HasBlendName, state.BlendClipIndex, state.HasBlendIndex)
	blendClip := asset.clipAt(asset.resolveClipIndex(blendName, blendIdx))
	prevName, prevIdx := meshClipRef(state.PrevClipName, state.HasPrevName, state.PrevClipIndex, state.HasPrevIndex)
	prevClip := asset.clipAt(asset.resolveClipIndex(prevName, prevIdx))

	primaryTime := state.CurrentSampleTimeSec()
	prevTime := state.PreviousTrackSampleTimeSec()
	prevWeight := state.PreviousTrackWeight()
	curWeight := state.CurrentTrackWeight()
	blendWeight := meshClampF(state.BlendWeight, 0, 1)

	local := make([]Mat4, len(asset.Frames))
	for fi := range asset.Frames {
		frame := &asset.Frames[fi]
		current := frame.BaseLocal
		if clip != nil {
			if track, ok := clip.Tracks[frame.Name]; ok {
				current = meshSampleTrack(&track, frame.BaseLocal, primaryTime, clip.MaxTime,
					state.Looped && clip.OpenClosed, asset.TicksPerSecond)
			}
		}
		primary := current
		if prevWeight > 0 && prevClip != nil {
			previous := frame.BaseLocal
			if track, ok := prevClip.Tracks[frame.Name]; ok {
				previous = meshSampleTrack(&track, frame.BaseLocal, prevTime, prevClip.MaxTime,
					state.Looped && prevClip.OpenClosed, asset.TicksPerSecond)
			}
			normPrev := float32(0)
			if curWeight+prevWeight > 0 {
				normPrev = prevWeight / (curWeight + prevWeight)
			}
			primary = meshBlendMats(current, previous, normPrev)
		}
		mat := primary
		if blendWeight > 0 && blendClip != nil {
			secondary := frame.BaseLocal
			if track, ok := blendClip.Tracks[frame.Name]; ok {
				secondary = meshSampleTrack(&track, frame.BaseLocal, primaryTime, blendClip.MaxTime,
					state.Looped && blendClip.OpenClosed, asset.TicksPerSecond)
			}
			mat = meshBlendMats(primary, secondary, blendWeight)
		}
		local[fi] = mat
	}

	combined := make([]Mat4, len(asset.Frames))
	for i := range combined {
		combined[i] = IdentityMat4()
	}
	if len(asset.Frames) > 0 {
		hasParent := make([]bool, len(asset.Frames))
		for i := range asset.Frames {
			for _, child := range asset.Frames[i].Children {
				if child >= 0 && child < len(hasParent) {
					hasParent[child] = true
				}
			}
		}
		for fi := range asset.Frames {
			if !hasParent[fi] {
				meshUpdateCombined(asset.Frames, local, combined, fi, IdentityMat4(), false, 0)
			}
		}
	}
	return &meshPoseState{combined: combined, frameLookup: lookup}
}

func meshUpdateCombined(frames []FrameNode, local []Mat4, combined []Mat4, idx int, parent Mat4, hasParent bool, depth int) {
	if idx < 0 || idx >= len(frames) || depth > len(frames)+8 {
		return // depth guard: Rust recurses unboundedly on cyclic frames
	}
	l := IdentityMat4()
	if idx < len(local) {
		l = local[idx]
	}
	c := l
	if hasParent {
		c = l.Mul(parent)
	}
	combined[idx] = c
	for _, child := range frames[idx].Children {
		meshUpdateCombined(frames, local, combined, child, c, true, depth+1)
	}
}

func meshBlendMats(a Mat4, b Mat4, w float32) Mat4 {
	w = meshClampF(w, 0, 1)
	if w <= 0 {
		return a
	}
	if w >= 1 {
		return b
	}
	sa, ra, pa := a.DecomposeSRT()
	sb, rb, pb := b.DecomposeSRT()
	return Mat4FromSRT(meshLerp3(sa, sb, w), NlerpQuat(ra, rb, w).NormalizeQuat(), meshLerp3(pa, pb, w))
}

func meshSampleTrack(track *AnimationTrack, baseLocal Mat4, timeSec float32, clipMaxTime int64, looped bool, ticksPerSecond float32) Mat4 {
	t := int64(meshMaxF(0, timeSec) * meshMaxF(1, ticksPerSecond))
	if clipMaxTime > 0 {
		maxTime := meshMaxI64(1, clipMaxTime)
		if looped {
			t %= maxTime
		} else if t < 0 {
			t = 0
		} else if t > maxTime {
			t = maxTime
		}
	}
	if len(track.MatrixKeys) > 0 {
		return meshSampleMatKeys(track.MatrixKeys, t)
	}
	baseScale, baseRot, basePos := baseLocal.DecomposeSRT()
	scale := baseScale
	if v, ok := meshSampleVec3Keys(track.ScaleKeys, t); ok {
		scale = v
	}
	rot := baseRot
	if v, ok := meshSampleQuatKeys(track.RotationKeys, t); ok {
		rot = v
	}
	pos := basePos
	if v, ok := meshSampleVec3Keys(track.PositionKeys, t); ok {
		pos = v
	}
	return Mat4FromSRT(scale, rot, pos)
}

func meshMaxI64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func meshSampleVec3Keys(keys []Vec3Key, t int64) ([3]float32, bool) {
	if len(keys) == 0 {
		return [3]float32{}, false
	}
	if len(keys) == 1 {
		return keys[0].Value, true
	}
	a, b, k := meshFindVec3Pair(keys, t)
	return meshLerp3(a.Value, b.Value, k), true
}

func meshSampleQuatKeys(keys []QuatKey, t int64) (Quat, bool) {
	if len(keys) == 0 {
		return Quat{}, false
	}
	if len(keys) == 1 {
		return keys[0].Value.NormalizeQuat(), true
	}
	a, b, k := meshFindQuatPair(keys, t)
	return NlerpQuat(a.Value, b.Value, k).NormalizeQuat(), true
}

func meshSampleMatKeys(keys []MatKey, t int64) Mat4 {
	if len(keys) == 0 {
		return IdentityMat4()
	}
	if len(keys) == 1 {
		return keys[0].Value
	}
	a, b, k := meshFindMatPair(keys, t)
	return LerpMat4(a.Value, b.Value, k)
}

func meshFindVec3Pair(keys []Vec3Key, t int64) (Vec3Key, Vec3Key, float32) {
	for i := 0; i+1 < len(keys); i++ {
		a, b := keys[i], keys[i+1]
		if t >= a.Time && t <= b.Time {
			span := float32(meshMaxI64(1, b.Time-a.Time))
			return a, b, float32(t-a.Time) / span
		}
	}
	if t < keys[0].Time {
		return keys[0], keys[0], 0
	}
	last := keys[len(keys)-1]
	return last, last, 0
}

func meshFindQuatPair(keys []QuatKey, t int64) (QuatKey, QuatKey, float32) {
	for i := 0; i+1 < len(keys); i++ {
		a, b := keys[i], keys[i+1]
		if t >= a.Time && t <= b.Time {
			span := float32(meshMaxI64(1, b.Time-a.Time))
			return a, b, float32(t-a.Time) / span
		}
	}
	if t < keys[0].Time {
		return keys[0], keys[0], 0
	}
	last := keys[len(keys)-1]
	return last, last, 0
}

func meshFindMatPair(keys []MatKey, t int64) (MatKey, MatKey, float32) {
	for i := 0; i+1 < len(keys); i++ {
		a, b := keys[i], keys[i+1]
		if t >= a.Time && t <= b.Time {
			span := float32(meshMaxI64(1, b.Time-a.Time))
			return a, b, float32(t-a.Time) / span
		}
	}
	if t < keys[0].Time {
		return keys[0], keys[0], 0
	}
	last := keys[len(keys)-1]
	return last, last, 0
}

func meshSkinMatrixForBone(bone *BoneBinding, pose *meshPoseState) Mat4 {
	combined := IdentityMat4()
	if bone.FrameIndex >= 0 && bone.FrameIndex < len(pose.combined) {
		combined = pose.combined[bone.FrameIndex]
	}
	return bone.OffsetMatrix.Mul(combined)
}

func meshSkinVertex(src *MeshVertex, prim *MeshPrimitive, pose *meshPoseState) ([3]float32, [3]float32) {
	var pos, normal [3]float32
	accum := float32(0)
	for lane := 0; lane < 4; lane++ {
		weight := src.BoneWeights[lane]
		if weight <= 0 {
			continue
		}
		boneIdx := int(src.BoneIndices[lane])
		if boneIdx < 0 || boneIdx >= len(prim.Bones) {
			continue
		}
		skinMat := meshSkinMatrixForBone(&prim.Bones[boneIdx], pose)
		p := skinMat.TransformPoint(src.Pos)
		n := skinMat.TransformVector(src.Normal)
		for i := 0; i < 3; i++ {
			pos[i] += p[i] * weight
			normal[i] += n[i] * weight
		}
		accum += weight
	}
	if accum <= 1e-6 {
		frameWorld := IdentityMat4()
		if prim.FrameIndex >= 0 && prim.FrameIndex < len(pose.combined) {
			frameWorld = pose.combined[prim.FrameIndex]
		}
		return frameWorld.TransformPoint(src.Pos), frameWorld.TransformVector(src.Normal)
	}
	return pos, normal
}

// ---------------------------------------------------------------------
// Path resolution (Rust resolve_mesh_path / resolve_texture_path).
// Case-insensitive lookups go through resource.CaseFile (resource does
// not import format, so there is no cycle); joined paths containing
// ".." fall back to a local casefold walk.
// ---------------------------------------------------------------------

func meshReplaceExtSlash(p, ext string) string {
	if e := path.Ext(p); e != "" {
		return strings.TrimSuffix(p, e) + "." + ext
	}
	return p + "." + ext
}

// meshCaseFile resolves relSlash under root case-insensitively.
func meshCaseFile(root, relSlash string) string {
	clean := path.Clean(relSlash)
	if clean == "." || clean == "" {
		return ""
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return meshFindCasefold(filepath.Join(root, filepath.FromSlash(clean)))
	}
	return resource.CaseFile(root, clean)
}

// meshFindCasefold returns the on-disk spelling of p when it exists as
// a regular file, trying each path component case-insensitively.
func meshFindCasefold(p string) string {
	if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
		return p
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(abs, "/"), "/")
	cur := "/"
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		entries, err := os.ReadDir(cur)
		if err != nil {
			return ""
		}
		found := ""
		for _, e := range entries {
			if strings.EqualFold(e.Name(), part) {
				found = e.Name()
				if found == part {
					break
				}
			}
		}
		if found == "" {
			return ""
		}
		cur = filepath.Join(cur, found)
	}
	if info, err := os.Stat(cur); err == nil && info.Mode().IsRegular() {
		return cur
	}
	return ""
}

// ResolveMeshPath mirrors Rust resolve_mesh_path with the Go roots:
// an absolute file tries the .x then .sgmesh spelling first; then the
// .x name is tried across every base (gameDir, then roots, each with
// an "/x" suffix), and only then the .sgmesh name across all bases.
func ResolveMeshPath(gameDir string, roots []string, file string) string {
	if strings.TrimSpace(file) == "" {
		return ""
	}
	norm := strings.ReplaceAll(file, "\\", "/")
	if path.IsAbs(norm) || filepath.IsAbs(file) {
		xRaw := norm
		if path.Ext(norm) == "" {
			xRaw = norm + ".x"
		}
		if found := meshFindCasefold(xRaw); found != "" {
			return found
		}
		if found := meshFindCasefold(meshReplaceExtSlash(norm, "sgmesh")); found != "" {
			return found
		}
		norm = strings.TrimPrefix(norm, "/")
	}
	xName := norm
	if path.Ext(norm) == "" {
		xName = norm + ".x"
	}
	sgName := norm
	if !strings.EqualFold(strings.TrimPrefix(path.Ext(norm), "."), "sgmesh") {
		sgName = meshReplaceExtSlash(norm, "sgmesh")
	}
	bases := make([]string, 0, len(roots)+1)
	if gameDir != "" {
		bases = append(bases, gameDir)
	}
	for _, r := range roots {
		if r != "" {
			bases = append(bases, r)
		}
	}
	for _, base := range bases {
		if found := meshCaseFile(filepath.Join(base, "x"), xName); found != "" {
			return found
		}
	}
	for _, base := range bases {
		if found := meshCaseFile(filepath.Join(base, "x"), sgName); found != "" {
			return found
		}
	}
	return ""
}

// resolveTexturePath mirrors Rust resolve_texture_path: absolute first,
// then beside the mesh file, then extension probing.
func resolveTexturePath(meshPath, texName string) string {
	if texName == "" {
		return ""
	}
	norm := strings.ReplaceAll(texName, "\\", "/")
	if path.IsAbs(norm) {
		if found := meshFindCasefold(norm); found != "" {
			return found
		}
	}
	parent := filepath.Dir(meshPath)
	var candidates []string
	if parent != "" {
		if found := meshCaseFile(parent, norm); found != "" {
			return found
		}
		candidates = append(candidates, filepath.Join(parent, filepath.FromSlash(norm)))
	}
	candidates = append(candidates, filepath.FromSlash(norm))
	if path.Ext(norm) == "" {
		for _, ext := range []string{"png", "bmp", "jpg", "jpeg", "g00"} {
			candidates = append(candidates, filepath.Join(parent, norm+"."+ext))
		}
	}
	for _, c := range candidates {
		if found := meshFindCasefold(c); found != "" {
			return found
		}
	}
	return ""
}

// ---------------------------------------------------------------------
// Loading dispatch (Rust load_mesh_asset_from_path + finalize).
// ---------------------------------------------------------------------

// LoadMeshAsset loads a mesh file by extension: sgmesh (internal),
// obj, x (DirectX, text or binary), and anything else is sniffed like
// Rust (text containing both "Mesh" and "xof" goes to the .x parser).
func LoadMeshAsset(p string) (*MeshAsset, error) {
	bytes, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(p), "."))
	var asset *MeshAsset
	switch ext {
	case "sgmesh":
		asset, err = readInternalMeshAsset(p, bytes)
	case "obj":
		asset, err = parseObj(decodeMeshText(bytes), p)
	case "x":
		asset, err = parseXBytes(bytes, p)
	default:
		text := decodeMeshText(bytes)
		if strings.Contains(text, "Mesh") && strings.Contains(text, "xof") {
			asset, err = parseXBytes(bytes, p)
		} else if hasXHeader(bytes) {
			asset, err = parseXBytes(bytes, p)
		} else {
			asset, err = parseObj(text, p)
		}
	}
	if err != nil {
		return nil, err
	}
	meshFinalizeAsset(asset)
	return asset, nil
}

func meshFinalizeAsset(asset *MeshAsset) {
	if asset.TexturePath == "" {
		for _, prim := range asset.Primitives {
			if prim.TexturePath != "" {
				asset.TexturePath = prim.TexturePath
				break
			}
		}
	}
	if len(asset.Vertices) == 0 {
		asset.Vertices = asset.SampleVerticesAt(0)
	}
	bones := 0
	for _, prim := range asset.Primitives {
		bones = max(bones, len(prim.Bones))
	}
	asset.BoneCount = bones
	if asset.TicksPerSecond <= 0 {
		asset.TicksPerSecond = 1
	}
}

// decodeMeshText is Rust decode_text (UTF-16LE when every other byte is
// zero, lossy UTF-8 otherwise).
func decodeMeshText(bytes []byte) string {
	if len(bytes) >= 2 && bytes[1] == 0 {
		u16s := make([]uint16, 0, len(bytes)/2)
		for i := 0; i+1 < len(bytes); i += 2 {
			u16s = append(u16s, uint16(bytes[i])|uint16(bytes[i+1])<<8)
		}
		return string(utf16.Decode(u16s))
	}
	return string(bytes)
}

// ---------------------------------------------------------------------
// OBJ + MTL (Rust parse_obj / parse_obj_material_libs).
// ---------------------------------------------------------------------

func parseObj(text, meshPath string) (*MeshAsset, error) {
	type objGroup struct {
		materialName string
		hasMaterial  bool
		vertices     []MeshVertex
	}
	var positions, normals [][3]float32
	var texcoords [][2]float32
	var mtllibs []string
	groups := []objGroup{{}}
	current := 0

	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) == 0 {
			continue
		}
		tag, rest := parts[0], parts[1:]
		switch tag {
		case "v":
			vals := meshParseFloats(rest)
			if len(vals) >= 3 {
				positions = append(positions, [3]float32{vals[0], vals[1], vals[2]})
			}
		case "vt":
			vals := meshParseFloats(rest)
			if len(vals) >= 2 {
				// OBJ vt origin is bottom-left; Rust flips to the
				// top-origin texture space used by the renderer.
				texcoords = append(texcoords, [2]float32{vals[0], 1.0 - vals[1]})
			}
		case "vn":
			vals := meshParseFloats(rest)
			if len(vals) >= 3 {
				normals = append(normals, meshNormalize3([3]float32{vals[0], vals[1], vals[2]}))
			}
		case "mtllib":
			for _, name := range rest {
				mtllibs = append(mtllibs, filepath.Join(filepath.Dir(meshPath), name))
			}
		case "usemtl":
			matName := ""
			hasMat := false
			if len(rest) > 0 {
				matName, hasMat = rest[0], true
			}
			found := -1
			for i := range groups {
				if groups[i].materialName == matName && groups[i].hasMaterial == hasMat {
					found = i
					break
				}
			}
			if found >= 0 {
				current = found
			} else {
				current = len(groups)
				groups = append(groups, objGroup{materialName: matName, hasMaterial: hasMat})
			}
		case "f":
			if len(rest) < 3 {
				continue
			}
			var faceVerts []MeshVertex
			for _, item := range rest {
				comps := strings.Split(item, "/")
				vi := meshAtoiOr(comps, 0)
				ti := meshAtoiOr(comps, 1)
				ni := meshAtoiOr(comps, 2)
				pos := [3]float32{}
				if v, ok := meshObjIndex(positions, vi); ok {
					pos = v
				}
				uv := [2]float32{}
				if v, ok := meshObjIndex(texcoords, ti); ok {
					uv = v
				}
				normal := [3]float32{}
				if v, ok := meshObjIndex(normals, ni); ok {
					normal = v
				}
				faceVerts = append(faceVerts, MeshVertex{
					Pos: pos, UV: uv, Normal: normal,
					Color: [4]float32{1, 1, 1, 1},
				})
			}
			for i := 1; i+1 < len(faceVerts); i++ {
				a, b, c := faceVerts[0], faceVerts[i], faceVerts[i+1]
				n := meshTriangleNormal(a.Pos, b.Pos, c.Pos)
				if !meshHasNormal(a.Normal) {
					a.Normal = n
				}
				if !meshHasNormal(b.Normal) {
					b.Normal = n
				}
				if !meshHasNormal(c.Normal) {
					c.Normal = n
				}
				groups[current].vertices = append(groups[current].vertices, a, b, c)
			}
		}
	}

	materialMap := parseObjMaterialLibs(meshPath, mtllibs)
	var primitives []MeshPrimitive
	var combined []MeshVertex
	fallbackTex := ""
	for _, group := range groups {
		if len(group.vertices) == 0 {
			continue
		}
		material := defaultMeshMaterial()
		texturePath := ""
		if group.hasMaterial {
			if entry, ok := materialMap[group.materialName]; ok {
				material, texturePath = entry.material, entry.texturePath
			}
		}
		if fallbackTex == "" {
			fallbackTex = texturePath
		}
		vertices := group.vertices
		meshApplyTangentSpace(vertices)
		combined = append(combined, vertices...)
		primitives = append(primitives, MeshPrimitive{
			FrameIndex: 0, TexturePath: texturePath, Material: material, Vertices: vertices,
		})
	}
	if len(primitives) == 0 {
		return nil, fmt.Errorf("mesh: no faces in %q", meshPath)
	}
	return &MeshAsset{
		SourcePath: meshPath, TexturePath: fallbackTex, Vertices: combined,
		TicksPerSecond: 4800, Primitives: primitives,
		Frames: []FrameNode{{Name: "__root__", BaseLocal: IdentityMat4()}},
	}, nil
}

func meshParseFloats(parts []string) []float32 {
	out := make([]float32, 0, len(parts))
	for _, s := range parts {
		if v, err := strconv.ParseFloat(s, 32); err == nil {
			out = append(out, float32(v))
		}
	}
	return out
}

func meshAtoiOr(comps []string, i int) int {
	if i >= len(comps) || comps[i] == "" {
		return 0
	}
	v, err := strconv.Atoi(comps[i])
	if err != nil {
		return 0
	}
	return v
}

type objMaterialEntry struct {
	material    MeshMaterial
	texturePath string
}

func parseObjMaterialLibs(meshPath string, libs []string) map[string]objMaterialEntry {
	out := make(map[string]objMaterialEntry)
	for _, lib := range libs {
		resolved := meshFindCasefold(lib)
		if resolved == "" {
			resolved = lib
		}
		raw, err := os.ReadFile(resolved)
		if err != nil {
			continue
		}
		base := filepath.Dir(lib)
		if base == "" {
			base = filepath.Dir(meshPath)
		}
		currentName := ""
		hasName := false
		currentMaterial := defaultMeshMaterial()
		currentTexture := ""
		flush := func() {
			if hasName {
				out[currentName] = objMaterialEntry{material: currentMaterial, texturePath: currentTexture}
			}
		}
		for _, rawLine := range strings.Split(string(raw), "\n") {
			line := strings.TrimSpace(rawLine)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.Fields(line)
			if len(parts) == 0 {
				continue
			}
			tag, rest := parts[0], parts[1:]
			switch tag {
			case "newmtl":
				flush()
				hasName = false
				currentName = ""
				if len(rest) > 0 {
					currentName, hasName = rest[0], true
				}
				currentMaterial = defaultMeshMaterial()
				currentTexture = ""
			case "Ka":
				if vals := meshParseFloats(rest); len(vals) >= 3 {
					currentMaterial.Ambient = [4]float32{vals[0], vals[1], vals[2], 1}
				}
			case "Kd":
				if vals := meshParseFloats(rest); len(vals) >= 3 {
					currentMaterial.Diffuse = [4]float32{vals[0], vals[1], vals[2], 1}
				}
			case "Ks":
				if vals := meshParseFloats(rest); len(vals) >= 3 {
					currentMaterial.Specular = [4]float32{vals[0], vals[1], vals[2], 1}
				}
			case "Ke":
				if vals := meshParseFloats(rest); len(vals) >= 3 {
					currentMaterial.Emissive = [4]float32{vals[0], vals[1], vals[2], 1}
				}
			case "Ns":
				if len(rest) > 0 {
					if v, err := strconv.ParseFloat(rest[0], 32); err == nil {
						currentMaterial.Power = meshMaxF(1, float32(v))
					}
				}
			case "illum":
				if len(rest) > 0 {
					if v, err := strconv.Atoi(rest[0]); err == nil {
						switch {
						case v == 0:
							currentMaterial.LightingType = MeshLightingNone
						case v == 1:
							currentMaterial.LightingType = MeshLightingLambert
						case v >= 2 && v <= 10:
							currentMaterial.LightingType = MeshLightingBlinnPhong
						}
					}
				}
			case "d", "Tr":
				if len(rest) > 0 {
					if v, err := strconv.ParseFloat(rest[0], 32); err == nil {
						if tag == "Tr" {
							currentMaterial.Diffuse[3] = 1 - float32(v)
						} else {
							currentMaterial.Diffuse[3] = float32(v)
						}
					}
				}
			case "map_Kd":
				if len(rest) > 0 {
					tex := filepath.Join(base, rest[0])
					resolvedTex := meshFindCasefold(tex)
					if resolvedTex == "" {
						resolvedTex = resolveTexturePath(meshPath, rest[0])
					}
					currentTexture = resolvedTex
				}
			case "map_Bump", "bump", "norm":
				if len(rest) > 0 {
					tex := filepath.Join(base, rest[0])
					resolvedTex := meshFindCasefold(tex)
					if resolvedTex == "" {
						resolvedTex = resolveTexturePath(meshPath, rest[0])
					}
					currentMaterial.NormalTexturePath = resolvedTex
					if resolvedTex != "" {
						currentMaterial.LightingType = MeshLightingBump
					}
				}
			}
		}
		flush()
	}
	return out
}

func meshHasNormal(n [3]float32) bool {
	return math.Abs(float64(n[0])) > 1e-6 || math.Abs(float64(n[1])) > 1e-6 || math.Abs(float64(n[2])) > 1e-6
}

func meshTriangleNormal(a, b, c [3]float32) [3]float32 {
	ab := [3]float32{b[0] - a[0], b[1] - a[1], b[2] - a[2]}
	ac := [3]float32{c[0] - a[0], c[1] - a[1], c[2] - a[2]}
	return meshNormalize3(meshCross3(ab, ac))
}

// meshObjIndex is Rust obj_index (1-based, negative wraps from the end).
func meshObjIndex[T any](items []T, raw int) (T, bool) {
	var zero T
	if raw == 0 {
		return zero, false
	}
	idx := raw - 1
	if raw < 0 {
		idx = len(items) + raw
	}
	if idx < 0 || idx >= len(items) {
		return zero, false
	}
	return items[idx], true
}

func meshTriangleTangentBinormal(a, b, c *MeshVertex) ([3]float32, [3]float32) {
	e1 := [3]float32{b.Pos[0] - a.Pos[0], b.Pos[1] - a.Pos[1], b.Pos[2] - a.Pos[2]}
	e2 := [3]float32{c.Pos[0] - a.Pos[0], c.Pos[1] - a.Pos[1], c.Pos[2] - a.Pos[2]}
	duv1 := [2]float32{b.UV[0] - a.UV[0], b.UV[1] - a.UV[1]}
	duv2 := [2]float32{c.UV[0] - a.UV[0], c.UV[1] - a.UV[1]}
	denom := duv1[0]*duv2[1] - duv1[1]*duv2[0]
	if math.Abs(float64(denom)) <= 1e-8 {
		n := a.Normal
		if !meshHasNormal(n) {
			n = meshTriangleNormal(a.Pos, b.Pos, c.Pos)
		}
		up := [3]float32{0, 1, 0}
		if math.Abs(float64(n[1])) >= 0.999 {
			up = [3]float32{1, 0, 0}
		}
		t := meshNormalize3(meshCross3(up, n))
		return t, meshNormalize3(meshCross3(n, t))
	}
	inv := 1.0 / denom
	tangent := meshNormalize3([3]float32{
		inv * (duv2[1]*e1[0] - duv1[1]*e2[0]),
		inv * (duv2[1]*e1[1] - duv1[1]*e2[1]),
		inv * (duv2[1]*e1[2] - duv1[1]*e2[2]),
	})
	binormal := meshNormalize3([3]float32{
		inv * (-duv2[0]*e1[0] + duv1[0]*e2[0]),
		inv * (-duv2[0]*e1[1] + duv1[0]*e2[1]),
		inv * (-duv2[0]*e1[2] + duv1[0]*e2[2]),
	})
	return tangent, binormal
}

func meshApplyTangentSpace(vertices []MeshVertex) {
	for i := 0; i+2 < len(vertices); i += 3 {
		t, b := meshTriangleTangentBinormal(&vertices[i], &vertices[i+1], &vertices[i+2])
		for j := i; j < i+3; j++ {
			vertices[j].Tangent = t
			vertices[j].Binormal = b
		}
	}
}

// ---------------------------------------------------------------------
// DirectX .x token path (Rust tokenize_x / tokenize_x_binary /
// import_x_scene_tokens). The shion-xfile semantic importer is not
// ported: binary .x goes through the token stream, like Rust's own
// import_x_scene_binary fallback.
// ---------------------------------------------------------------------

const (
	meshTokIdent = iota
	meshTokNumber
	meshTokStr
	meshTokSym
)

type meshTok struct {
	kind  int
	ident string
	num   float32
	sym   rune
}

type meshCursor struct {
	toks []meshTok
	i    int
}

func (c *meshCursor) peek() (meshTok, bool) {
	if c.i >= len(c.toks) {
		return meshTok{}, false
	}
	return c.toks[c.i], true
}

func (c *meshCursor) next() (meshTok, bool) {
	t, ok := c.peek()
	if ok {
		c.i++
	}
	return t, ok
}

func (c *meshCursor) consumeIdent(name string) bool {
	if t, ok := c.peek(); ok && t.kind == meshTokIdent && t.ident == name {
		c.i++
		return true
	}
	return false
}

func (c *meshCursor) consumeSym(ch rune) bool {
	if t, ok := c.peek(); ok && t.kind == meshTokSym && t.sym == ch {
		c.i++
		return true
	}
	return false
}

func (c *meshCursor) nextNumber() (float32, error) {
	t, ok := c.next()
	if !ok || t.kind != meshTokNumber {
		return 0, fmt.Errorf("mesh .x: expected number, got %v (token %d)", t, c.i)
	}
	return t.num, nil
}

func (c *meshCursor) nextI64() (int64, error) {
	v, err := c.nextNumber()
	if err != nil {
		return 0, err
	}
	return int64(v), nil
}

func (c *meshCursor) nextUSize() (int, error) {
	v, err := c.nextNumber()
	if err != nil {
		return 0, err
	}
	return int(v), nil
}

func (c *meshCursor) nextString() (string, error) {
	t, ok := c.next()
	if !ok {
		return "", fmt.Errorf("mesh .x: expected string, got EOF")
	}
	switch t.kind {
	case meshTokStr:
		return t.ident, nil
	case meshTokIdent:
		return t.ident, nil
	}
	return "", fmt.Errorf("mesh .x: expected string, got token %v", t)
}

func (c *meshCursor) optionalNameBeforeBlock() (string, bool) {
	t, ok := c.peek()
	if !ok || (t.kind != meshTokIdent && t.kind != meshTokStr) {
		return "", false
	}
	if nt, ok2 := c.peekAt(1); ok2 && nt.kind == meshTokSym && nt.sym == '{' {
		c.i++
		return t.ident, true
	}
	return "", false
}

func (c *meshCursor) peekAt(off int) (meshTok, bool) {
	if c.i+off >= len(c.toks) {
		return meshTok{}, false
	}
	return c.toks[c.i+off], true
}

func (c *meshCursor) expectBlockStart() error {
	c.optionalNameBeforeBlock()
	if c.consumeSym('{') {
		return nil
	}
	return fmt.Errorf("mesh .x: expected '{' at token %d", c.i)
}

func (c *meshCursor) skipBlock() {
	c.optionalNameBeforeBlock()
	if !c.consumeSym('{') {
		c.next()
		return
	}
	depth := 1
	for {
		t, ok := c.next()
		if !ok {
			return
		}
		if t.kind == meshTokSym && t.sym == '{' {
			depth++
		} else if t.kind == meshTokSym && t.sym == '}' {
			depth--
			if depth == 0 {
				return
			}
		}
	}
}

func tokenizeXText(text string) []meshTok {
	chars := []rune(text)
	var out []meshTok
	i := 0
	for i < len(chars) {
		ch := chars[i]
		if ch == '/' && i+1 < len(chars) && chars[i+1] == '/' {
			for i < len(chars) && chars[i] != '\n' {
				i++
			}
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == ';' || ch == ',' {
			i++
			continue
		}
		if ch == '{' || ch == '}' {
			out = append(out, meshTok{kind: meshTokSym, sym: ch})
			i++
			continue
		}
		if ch == '"' {
			i++
			start := i
			for i < len(chars) && chars[i] != '"' {
				i++
			}
			out = append(out, meshTok{kind: meshTokStr, ident: string(chars[start:i])})
			if i < len(chars) {
				i++
			}
			continue
		}
		if (ch >= '0' && ch <= '9') || ch == '-' || ch == '+' || ch == '.' {
			start := i
			i++
			for i < len(chars) {
				c := chars[i]
				if (c >= '0' && c <= '9') || c == '.' || c == '-' || c == '+' || c == 'e' || c == 'E' {
					i++
				} else {
					break
				}
			}
			if v, err := strconv.ParseFloat(string(chars[start:i]), 32); err == nil {
				out = append(out, meshTok{kind: meshTokNumber, num: float32(v)})
			}
			continue
		}
		if isMeshIdentRune(ch) {
			start := i
			i++
			for i < len(chars) && isMeshIdentRune(chars[i]) {
				i++
			}
			out = append(out, meshTok{kind: meshTokIdent, ident: string(chars[start:i])})
			continue
		}
		i++
	}
	return out
}

func isMeshIdentRune(ch rune) bool {
	return ch == '_' || ch == '.' ||
		(ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch >= 0x80
}

func meshReadBytes(b []byte, i *int, n int) ([]byte, error) {
	if n < 0 || len(b)-*i < n {
		return nil, fmt.Errorf("mesh .x binary: unexpected EOF")
	}
	out := b[*i : *i+n]
	*i += n
	return out, nil
}

func meshReadU32LE(b []byte, i *int) (uint32, error) {
	raw, err := meshReadBytes(b, i, 4)
	if err != nil {
		return 0, err
	}
	return uint32(raw[0]) | uint32(raw[1])<<8 | uint32(raw[2])<<16 | uint32(raw[3])<<24, nil
}

func meshReadF32LE(b []byte, i *int) (float32, error) {
	raw, err := meshReadBytes(b, i, 4)
	if err != nil {
		return 0, err
	}
	return math.Float32frombits(uint32(raw[0]) | uint32(raw[1])<<8 | uint32(raw[2])<<16 | uint32(raw[3])<<24), nil
}

func meshReadF64LE(b []byte, i *int) (float64, error) {
	raw, err := meshReadBytes(b, i, 8)
	if err != nil {
		return 0, err
	}
	var bits uint64
	for j := 0; j < 8; j++ {
		bits |= uint64(raw[j]) << (8 * j)
	}
	return math.Float64frombits(bits), nil
}

func meshTrimXString(raw []byte) string {
	return strings.TrimRight(string(raw), "\x00")
}

// tokenizeXBinary is Rust tokenize_x_binary (finite-state tokenization
// of the binary .x token stream; body only, header already stripped).
func tokenizeXBinary(b []byte, floatBits int) ([]meshTok, error) {
	var out []meshTok
	i := 0
	for i+2 <= len(b) {
		token := int(b[i]) | int(b[i+1])<<8
		i += 2
		switch token {
		case 1: // TOKEN_NAME
			count, err := meshReadU32LE(b, &i)
			if err != nil {
				return nil, err
			}
			raw, err := meshReadBytes(b, &i, int(count))
			if err != nil {
				return nil, err
			}
			out = append(out, meshTok{kind: meshTokIdent, ident: meshTrimXString(raw)})
		case 2: // TOKEN_STRING (+ DWORD separator terminator)
			count, err := meshReadU32LE(b, &i)
			if err != nil {
				return nil, err
			}
			raw, err := meshReadBytes(b, &i, int(count))
			if err != nil {
				return nil, err
			}
			out = append(out, meshTok{kind: meshTokStr, ident: meshTrimXString(raw)})
			term, err := meshReadU32LE(b, &i)
			if err != nil {
				return nil, err
			}
			if term != 19 && term != 20 {
				return nil, fmt.Errorf("mesh .x binary: invalid string terminator %d at offset %d", term, i-4)
			}
		case 3: // TOKEN_INTEGER
			v, err := meshReadU32LE(b, &i)
			if err != nil {
				return nil, err
			}
			out = append(out, meshTok{kind: meshTokNumber, num: float32(int32(v))})
		case 5: // TOKEN_GUID (16 bytes, skipped)
			if _, err := meshReadBytes(b, &i, 16); err != nil {
				return nil, err
			}
		case 6: // TOKEN_INTEGER_LIST
			count, err := meshReadU32LE(b, &i)
			if err != nil {
				return nil, err
			}
			for k := 0; k < int(count); k++ {
				v, err := meshReadU32LE(b, &i)
				if err != nil {
					return nil, err
				}
				out = append(out, meshTok{kind: meshTokNumber, num: float32(int32(v))})
			}
		case 7: // TOKEN_FLOAT_LIST
			count, err := meshReadU32LE(b, &i)
			if err != nil {
				return nil, err
			}
			for k := 0; k < int(count); k++ {
				if floatBits >= 64 {
					v, err := meshReadF64LE(b, &i)
					if err != nil {
						return nil, err
					}
					out = append(out, meshTok{kind: meshTokNumber, num: float32(v)})
				} else {
					v, err := meshReadF32LE(b, &i)
					if err != nil {
						return nil, err
					}
					out = append(out, meshTok{kind: meshTokNumber, num: v})
				}
			}
		case 10:
			out = append(out, meshTok{kind: meshTokSym, sym: '{'})
		case 11:
			out = append(out, meshTok{kind: meshTokSym, sym: '}'})
		case 12:
			out = append(out, meshTok{kind: meshTokSym, sym: '('})
		case 13:
			out = append(out, meshTok{kind: meshTokSym, sym: ')'})
		case 14:
			out = append(out, meshTok{kind: meshTokSym, sym: '['})
		case 15:
			out = append(out, meshTok{kind: meshTokSym, sym: ']'})
		case 16:
			out = append(out, meshTok{kind: meshTokSym, sym: '<'})
		case 17:
			out = append(out, meshTok{kind: meshTokSym, sym: '>'})
		case 18:
			out = append(out, meshTok{kind: meshTokSym, sym: '.'})
		case 19, 20: // separators: syntax-only, discarded like text mode
		case 31:
			out = append(out, meshTok{kind: meshTokIdent, ident: "template"})
		case 40:
			out = append(out, meshTok{kind: meshTokIdent, ident: "WORD"})
		case 41:
			out = append(out, meshTok{kind: meshTokIdent, ident: "DWORD"})
		case 42:
			out = append(out, meshTok{kind: meshTokIdent, ident: "FLOAT"})
		case 43:
			out = append(out, meshTok{kind: meshTokIdent, ident: "DOUBLE"})
		case 44:
			out = append(out, meshTok{kind: meshTokIdent, ident: "CHAR"})
		case 45:
			out = append(out, meshTok{kind: meshTokIdent, ident: "UCHAR"})
		case 46:
			out = append(out, meshTok{kind: meshTokIdent, ident: "SWORD"})
		case 47:
			out = append(out, meshTok{kind: meshTokIdent, ident: "SDWORD"})
		case 48:
			out = append(out, meshTok{kind: meshTokIdent, ident: "VOID"})
		case 49:
			out = append(out, meshTok{kind: meshTokIdent, ident: "LPSTR"})
		case 50:
			out = append(out, meshTok{kind: meshTokIdent, ident: "UNICODE"})
		case 51:
			out = append(out, meshTok{kind: meshTokIdent, ident: "CSTRING"})
		case 52:
			out = append(out, meshTok{kind: meshTokIdent, ident: "ARRAY"})
		default:
			return nil, fmt.Errorf("mesh .x binary: unsupported token %d at offset %d", token, i-2)
		}
	}
	return out, nil
}

func hasXHeader(b []byte) bool {
	base := 0
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		base = 3
	}
	return len(b) >= base+4 && strings.EqualFold(string(b[base:base+4]), "xof ")
}

// MSZIP constants (shion-xfile compression.rs).
const (
	mszipMagic       = 0x4B43 // "CK"
	mszipBlockMax    = 32786
	mszipMasterLen   = 6
)

// decompressMSZIPPayload 解 MSZIP 载荷（shion-xfile decompress_mszip_payload 的移植）：
// 6 字节主头后是若干块，每块 u16 压缩长 + "CK" 魔数 + deflate 片段。
// 各块是同一条 deflate 流的 sync-flush 切片（解码器状态跨块延续），
// Go 的 flate.Reader 没有逐块状态接口，故把片拼回整流一次解压；
// 逐块产出上限改由总产出上限（块数 × 单块上限）近似封顶。
func decompressMSZIPPayload(body []byte) ([]byte, error) {
	if len(body) < mszipMasterLen {
		return nil, fmt.Errorf("mesh .x: MSZIP payload too short")
	}
	var joined bytes.Buffer
	blocks := 0
	for cursor := mszipMasterLen; cursor < len(body); {
		if cursor+4 > len(body) {
			if bytes.IndexByte(body[cursor:], 0) >= 0 && meshAllZero(body[cursor:]) {
				break // 尾部零填充（Rust 同语义）
			}
			return nil, fmt.Errorf("mesh .x: truncated MSZIP block header at byte %d", cursor)
		}
		ofs := int(uint16(body[cursor]) | uint16(body[cursor+1])<<8)
		cursor += 2
		magic := uint16(body[cursor]) | uint16(body[cursor+1])<<8
		cursor += 2
		if magic != mszipMagic {
			return nil, fmt.Errorf("mesh .x: MSZIP block %d bad magic 0x%04X", blocks, magic)
		}
		if ofs == 0 || ofs >= mszipBlockMax {
			return nil, fmt.Errorf("mesh .x: MSZIP block %d bad compressed size %d", blocks, ofs)
		}
		if cursor+ofs > len(body) {
			return nil, fmt.Errorf("mesh .x: MSZIP block %d overruns payload", blocks)
		}
		joined.Write(body[cursor : cursor+ofs])
		cursor += ofs
		blocks++
	}
	if blocks == 0 {
		return nil, fmt.Errorf("mesh .x: MSZIP payload has no blocks")
	}
	maxOut := int64(blocks) * mszipBlockMax
	fr := flate.NewReader(bytes.NewReader(joined.Bytes()))
	out, err := io.ReadAll(io.LimitReader(fr, maxOut+1))
	fr.Close()
	if err != nil {
		return nil, fmt.Errorf("mesh .x: MSZIP inflate: %w", err)
	}
	if int64(len(out)) > maxOut {
		return nil, fmt.Errorf("mesh .x: MSZIP output exceeds block maximum")
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("mesh .x: MSZIP payload produced no output")
	}
	return out, nil
}

func meshAllZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

// parseXBytes handles the "xof" header (txt/bin), then tokenizes.
// Compressed (tzip/bzip) payloads are MSZIP containers (see above).
func parseXBytes(bytes []byte, meshPath string) (*MeshAsset, error) {
	base := 0
	if len(bytes) >= 3 && bytes[0] == 0xEF && bytes[1] == 0xBB && bytes[2] == 0xBF {
		base = 3
	}
	var toks []meshTok
	if hasXHeader(bytes) {
		if len(bytes) < base+16 {
			return nil, fmt.Errorf("mesh .x: truncated header in %q", meshPath)
		}
		formatTag := strings.ToLower(string(bytes[base+8 : base+12]))
		floatBits := 32
		if string(bytes[base+12:base+16]) == "0064" {
			floatBits = 64
		}
		body := bytes[base+16:]
		switch formatTag {
		case "txt ":
			toks = tokenizeXText(decodeMeshText(body))
		case "bin ":
			var err error
			toks, err = tokenizeXBinary(body, floatBits)
			if err != nil {
				return nil, err
			}
		case "tzip":
			inflated, err := decompressMSZIPPayload(body)
			if err != nil {
				return nil, err
			}
			toks = tokenizeXText(decodeMeshText(inflated))
		case "bzip":
			inflated, err := decompressMSZIPPayload(body)
			if err != nil {
				return nil, err
			}
			var err2 error
			toks, err2 = tokenizeXBinary(inflated, floatBits)
			if err2 != nil {
				return nil, err2
			}
		default:
			return nil, fmt.Errorf("mesh .x: unsupported format tag %q in %q", formatTag, meshPath)
		}
	} else if meshLooksBinary(bytes) {
		var err error
		toks, err = tokenizeXBinary(bytes, 32)
		if err != nil {
			return nil, err
		}
	} else {
		toks = tokenizeXText(decodeMeshText(bytes))
	}
	scene, err := importXSceneTokens(toks, meshPath)
	if err != nil {
		return nil, err
	}
	return scene.intoMeshAsset(meshPath)
}

func meshLooksBinary(b []byte) bool {
	n := min(len(b), 4096)
	if n == 0 {
		return false
	}
	bad := 0
	for _, c := range b[:n] {
		if c < 0x09 || (c > 0x0D && c < 0x20) {
			bad++
		}
	}
	return bad*10 > n
}

// --- .x scene lifting (Rust ImportedXScene + into_mesh_asset) ---

type importedXFrame struct {
	name      string
	parent    int
	hasParent bool
	baseLocal Mat4
}

type importedXPrim struct {
	frameNode   int
	texturePath string
	material    MeshMaterial
	vertices    []MeshVertex
	bones       []BoneBinding
}

type importedXScene struct {
	frames         []importedXFrame
	prims          []importedXPrim
	animations     []AnimationClip
	ticksPerSecond float32
}

func (s *importedXScene) intoMeshAsset(meshPath string) (*MeshAsset, error) {
	n := max(1, len(s.frames))
	childrenMap := make([][]int, n)
	for idx, fr := range s.frames {
		if fr.hasParent && fr.parent >= 0 && fr.parent < len(childrenMap) {
			childrenMap[fr.parent] = append(childrenMap[fr.parent], idx)
		}
	}
	frames := make([]FrameNode, len(s.frames))
	lookup := make(map[string]int, len(s.frames))
	for idx, fr := range s.frames {
		frames[idx] = FrameNode{Name: fr.name, BaseLocal: fr.baseLocal, Children: childrenMap[idx]}
		lookup[fr.name] = idx
	}
	primitives := make([]MeshPrimitive, 0, len(s.prims))
	texturePath := ""
	boneCount := 0
	for _, prim := range s.prims {
		bones := make([]BoneBinding, len(prim.bones))
		for i, b := range prim.bones {
			fi := 0
			if v, ok := lookup[b.FrameName]; ok {
				fi = v
			}
			bones[i] = BoneBinding{FrameName: b.FrameName, FrameIndex: fi, OffsetMatrix: b.OffsetMatrix}
		}
		if texturePath == "" {
			texturePath = prim.texturePath
		}
		boneCount = max(boneCount, len(bones))
		primitives = append(primitives, MeshPrimitive{
			FrameIndex: prim.frameNode, TexturePath: prim.texturePath,
			Material: prim.material, Vertices: prim.vertices, Bones: bones,
		})
	}
	asset := &MeshAsset{
		SourcePath: meshPath, TexturePath: texturePath, BoneCount: boneCount,
		TicksPerSecond: meshMaxF(1, s.ticksPerSecond),
		Primitives:     primitives, Frames: frames, Animations: s.animations,
	}
	asset.Vertices = asset.SampleVerticesAt(0)
	if len(asset.Vertices) == 0 {
		return nil, fmt.Errorf("mesh: no usable Mesh block in %q", meshPath)
	}
	return asset, nil
}

func importXSceneTokens(toks []meshTok, meshPath string) (*importedXScene, error) {
	cur := &meshCursor{toks: toks}
	scene := &importedXScene{
		frames:         []importedXFrame{{name: "__root__", baseLocal: IdentityMat4()}},
		ticksPerSecond: 4800,
	}
	for {
		t, ok := cur.peek()
		if !ok {
			break
		}
		switch {
		case t.kind == meshTokIdent && t.ident == "Frame":
			cur.next()
			if _, err := importXFrameBlock(cur, meshPath, scene, 0); err != nil {
				return nil, err
			}
		case t.kind == meshTokIdent && t.ident == "Mesh":
			cur.next()
			prims, err := parseXMeshBlock(cur, meshPath, 0)
			if err != nil {
				return nil, err
			}
			for _, p := range prims {
				scene.prims = append(scene.prims, importedPrimFromMesh(p))
			}
		case t.kind == meshTokIdent && t.ident == "AnimationSet":
			cur.next()
			if err := parseXAnimationSet(cur, &scene.animations); err != nil {
				return nil, err
			}
		case t.kind == meshTokIdent && t.ident == "AnimTicksPerSecond":
			cur.next()
			if v, err := parseXAnimTicksPerSecond(cur); err == nil {
				scene.ticksPerSecond = meshMaxF(1, v)
			}
		case t.kind == meshTokIdent && (t.ident == "CompressedAnimationSet" || t.ident == "PatchMesh"):
			// 压缩动画集/补丁网格没有 CPU 侧等价展开：整块跳过（与未知块同一路径），
			// 保证含这两类块的 .x 仍能载入静态网格/普通动画。
			cur.next()
			cur.skipBlock()
		case t.kind == meshTokIdent:
			cur.next()
			cur.skipBlock()
		default:
			cur.next()
		}
	}
	return scene, nil
}

func importedPrimFromMesh(p MeshPrimitive) importedXPrim {
	return importedXPrim{
		frameNode: p.FrameIndex, texturePath: p.TexturePath, material: p.Material,
		vertices: p.Vertices, bones: p.Bones,
	}
}

func importXFrameBlock(cur *meshCursor, meshPath string, scene *importedXScene, parent int) (int, error) {
	name, hasName := cur.optionalNameBeforeBlock()
	if !hasName {
		name = fmt.Sprintf("frame_%d", len(scene.frames))
	}
	if err := cur.expectBlockStart(); err != nil {
		return 0, err
	}
	frameIdx := len(scene.frames)
	scene.frames = append(scene.frames, importedXFrame{
		name: name, parent: parent, hasParent: true, baseLocal: IdentityMat4(),
	})
	for {
		t, ok := cur.peek()
		if !ok {
			break
		}
		switch {
		case t.kind == meshTokSym && t.sym == '}':
			cur.next()
			return frameIdx, nil
		case t.kind == meshTokIdent && t.ident == "FrameTransformMatrix":
			cur.next()
			m, err := parseXMatrixBlock(cur)
			if err != nil {
				return 0, err
			}
			scene.frames[frameIdx].baseLocal = m
		case t.kind == meshTokIdent && t.ident == "Frame":
			cur.next()
			if _, err := importXFrameBlock(cur, meshPath, scene, frameIdx); err != nil {
				return 0, err
			}
		case t.kind == meshTokIdent && t.ident == "Mesh":
			cur.next()
			prims, err := parseXMeshBlock(cur, meshPath, frameIdx)
			if err != nil {
				return 0, err
			}
			for _, p := range prims {
				scene.prims = append(scene.prims, importedPrimFromMesh(p))
			}
		case t.kind == meshTokIdent && t.ident == "AnimationSet":
			cur.next()
			cur.skipBlock()
		case t.kind == meshTokIdent:
			cur.next()
			cur.skipBlock()
		default:
			cur.next()
		}
	}
	return frameIdx, nil
}

type xFace struct {
	indices       []int
	materialIndex int
}

type parsedXMaterial struct {
	name        string
	hasName     bool
	material    MeshMaterial
	texturePath string
}

func parseXMeshBlock(cur *meshCursor, meshPath string, frameIndex int) ([]MeshPrimitive, error) {
	if err := cur.expectBlockStart(); err != nil {
		return nil, err
	}
	vertexCount, err := cur.nextUSize()
	if err != nil {
		return nil, err
	}
	positions := make([][3]float32, 0, max(0, vertexCount))
	for i := 0; i < vertexCount; i++ {
		x, err := cur.nextNumber()
		if err != nil {
			return nil, err
		}
		y, err := cur.nextNumber()
		if err != nil {
			return nil, err
		}
		z, err := cur.nextNumber()
		if err != nil {
			return nil, err
		}
		positions = append(positions, [3]float32{x, y, z})
	}
	faceCount, err := cur.nextUSize()
	if err != nil {
		return nil, err
	}
	faces := make([]xFace, 0, max(0, faceCount))
	for i := 0; i < faceCount; i++ {
		n, err := cur.nextUSize()
		if err != nil {
			return nil, err
		}
		idxs := make([]int, 0, max(0, n))
		for j := 0; j < n; j++ {
			v, err := cur.nextUSize()
			if err != nil {
				return nil, err
			}
			idxs = append(idxs, v)
		}
		faces = append(faces, xFace{indices: idxs})
	}

	var texcoords [][2]float32
	var normals [][3]float32
	vertexColors := make(map[int][4]float32)
	influences := make(map[int][]meshInfluence)
	var bones []BoneBinding
	boneMap := make(map[string]int)
	texturePath := ""
	materials := []parsedXMaterial{{material: defaultMeshMaterial()}}

meshLoop:
	for {
		t, ok := cur.peek()
		if !ok {
			break
		}
		ident := ""
		if t.kind == meshTokIdent {
			ident = t.ident
		}
		switch {
		case t.kind == meshTokSym && t.sym == '}':
			cur.next()
			break meshLoop
		case ident == "MeshTextureCoords":
			cur.next()
			texcoords, err = parseXTexcoords(cur)
			if err != nil {
				return nil, err
			}
		case ident == "MeshNormals":
			cur.next()
			normals, err = parseXNormals(cur)
			if err != nil {
				return nil, err
			}
		case ident == "MeshVertexColors":
			cur.next()
			vertexColors, err = parseXVertexColors(cur)
			if err != nil {
				return nil, err
			}
		case ident == "SkinWeights":
			cur.next()
			if err := parseXSkinWeights(cur, influences, &bones, boneMap); err != nil {
				return nil, err
			}
		case ident == "TextureFilename":
			cur.next()
			texturePath = parseXTextureFilename(cur, meshPath)
		case ident == "MeshMaterialList":
			cur.next()
			faceMtls, parsed, err := parseXMaterialList(cur, meshPath)
			if err != nil {
				return nil, err
			}
			for i := range faces {
				if i < len(faceMtls) {
					faces[i].materialIndex = faceMtls[i]
				}
			}
			if len(parsed) > 0 {
				materials = parsed
			}
		case t.kind == meshTokIdent:
			cur.next()
			cur.skipBlock()
		default:
			cur.next()
		}
	}

	// Rust groups by a HashMap (random order); keep first-seen order.
	var groupOrder []int
	groups := make(map[int][]MeshVertex)
	for _, face := range faces {
		if len(face.indices) < 3 {
			continue
		}
		for tri := 1; tri+1 < len(face.indices); tri++ {
			idxs := [3]int{face.indices[0], face.indices[tri], face.indices[tri+1]}
			triN := meshTriangleNormal(
				meshVecAt(positions, idxs[0]), meshVecAt(positions, idxs[1]), meshVecAt(positions, idxs[2]))
			group, seen := groups[face.materialIndex]
			if !seen {
				groupOrder = append(groupOrder, face.materialIndex)
			}
			for _, idx := range idxs {
				uv := [2]float32{}
				if idx >= 0 && idx < len(texcoords) {
					uv = texcoords[idx]
				}
				normal := triN
				if idx >= 0 && idx < len(normals) {
					normal = normals[idx]
				}
				boneIndices, boneWeights := meshPackedInfluences(influences[idx])
				color := [4]float32{1, 1, 1, 1}
				if c, ok := vertexColors[idx]; ok {
					color = c
				}
				group = append(group, MeshVertex{
					Pos: meshVecAt(positions, idx), UV: uv, Normal: normal, Color: color,
					BoneIndices: boneIndices, BoneWeights: boneWeights,
				})
			}
			groups[face.materialIndex] = group
		}
	}

	var out []MeshPrimitive
	for _, midx := range groupOrder {
		vertices := groups[midx]
		if len(vertices) == 0 {
			continue
		}
		parsed := parsedXMaterial{material: defaultMeshMaterial()}
		if midx >= 0 && midx < len(materials) {
			parsed = materials[midx]
		}
		meshApplyTangentSpace(vertices)
		tex := parsed.texturePath
		if tex == "" {
			tex = texturePath
		}
		out = append(out, MeshPrimitive{
			FrameIndex: frameIndex, TexturePath: tex, Material: parsed.material,
			Vertices: vertices, Bones: bones,
		})
	}
	return out, nil
}

func meshVecAt(items [][3]float32, i int) [3]float32 {
	if i >= 0 && i < len(items) {
		return items[i]
	}
	return [3]float32{}
}

type meshInfluence struct {
	bone   int
	weight float32
}

func meshPackedInfluences(src []meshInfluence) ([4]uint16, [4]float32) {
	var indices [4]uint16
	var weights [4]float32
	if len(src) == 0 {
		return indices, weights
	}
	vals := append([]meshInfluence(nil), src...)
	sort.SliceStable(vals, func(i, j int) bool { return vals[i].weight > vals[j].weight })
	sum := float32(0)
	for dst, inf := range vals {
		if dst >= 4 {
			break
		}
		indices[dst] = uint16(inf.bone)
		weights[dst] = meshMaxF(0, inf.weight)
		sum += weights[dst]
	}
	if sum > 0 {
		for i := range weights {
			weights[i] /= sum
		}
	}
	return indices, weights
}

func parseXMaterialList(cur *meshCursor, meshPath string) ([]int, []parsedXMaterial, error) {
	if err := cur.expectBlockStart(); err != nil {
		return nil, nil, err
	}
	materialCount, err := cur.nextUSize()
	if err != nil {
		return nil, nil, err
	}
	faceCount, err := cur.nextUSize()
	if err != nil {
		return nil, nil, err
	}
	faceMtls := make([]int, 0, max(0, faceCount))
	for i := 0; i < faceCount; i++ {
		v, err := cur.nextUSize()
		if err != nil {
			return nil, nil, err
		}
		faceMtls = append(faceMtls, v)
	}
	var materials []parsedXMaterial
	named := make(map[string]parsedXMaterial)
listLoop:
	for {
		t, ok := cur.peek()
		if !ok {
			break
		}
		switch {
		case t.kind == meshTokSym && t.sym == '}':
			cur.next()
			break listLoop
		case t.kind == meshTokIdent && t.ident == "Material":
			cur.next()
			parsed, err := parseXMaterial(cur, meshPath)
			if err != nil {
				return nil, nil, err
			}
			if parsed.hasName {
				named[parsed.name] = parsed
			}
			materials = append(materials, parsed)
		case t.kind == meshTokSym && t.sym == '{':
			cur.next()
			refName := ""
			hasRef := false
			if nt, ok := cur.peek(); ok && (nt.kind == meshTokIdent || nt.kind == meshTokStr) {
				refName, hasRef = nt.ident, true
			}
			if hasRef {
				cur.next()
			}
			for !cur.consumeSym('}') {
				if _, ok := cur.next(); !ok {
					break
				}
			}
			parsed := parsedXMaterial{material: defaultMeshMaterial()}
			if hasRef {
				if v, ok := named[refName]; ok {
					parsed = v
				}
			}
			materials = append(materials, parsed)
		default:
			cur.next()
		}
	}
	for len(materials) < materialCount {
		materials = append(materials, parsedXMaterial{material: defaultMeshMaterial()})
	}
	return faceMtls, materials, nil
}

func parseXMaterial(cur *meshCursor, meshPath string) (parsedXMaterial, error) {
	name, hasName := cur.optionalNameBeforeBlock()
	if err := cur.expectBlockStart(); err != nil {
		return parsedXMaterial{}, err
	}
	read4 := func() ([4]float32, error) {
		var v [4]float32
		for i := range v {
			n, err := cur.nextNumber()
			if err != nil {
				return v, err
			}
			v[i] = n
		}
		return v, nil
	}
	diffuse, err := read4()
	if err != nil {
		return parsedXMaterial{}, err
	}
	power, err := cur.nextNumber()
	if err != nil {
		return parsedXMaterial{}, err
	}
	// Rust reads specular/emissive as three values each (alpha forced 1).
	read3 := func() ([3]float32, error) {
		var v [3]float32
		for i := range v {
			n, err := cur.nextNumber()
			if err != nil {
				return v, err
			}
			v[i] = n
		}
		return v, nil
	}
	specular3, err := read3()
	if err != nil {
		return parsedXMaterial{}, err
	}
	emissive3, err := read3()
	if err != nil {
		return parsedXMaterial{}, err
	}
	material := defaultMeshMaterial()
	material.Diffuse = diffuse
	material.Ambient = diffuse
	material.Specular = [4]float32{specular3[0], specular3[1], specular3[2], 1}
	material.Emissive = [4]float32{emissive3[0], emissive3[1], emissive3[2], 1}
	material.Power = meshMaxF(1, power)
	texturePath := ""
	for {
		t, ok := cur.peek()
		if !ok {
			break
		}
		switch {
		case t.kind == meshTokSym && t.sym == '}':
			cur.next()
			return parsedXMaterial{name: name, hasName: hasName, material: material, texturePath: texturePath}, nil
		case t.kind == meshTokIdent && t.ident == "TextureFilename":
			cur.next()
			texturePath = parseXTextureFilename(cur, meshPath)
		case t.kind == meshTokIdent && t.ident == "EffectInstance":
			cur.next()
			if err := parseXEffectInstance(cur, meshPath, &material); err != nil {
				return parsedXMaterial{}, err
			}
		case t.kind == meshTokIdent:
			cur.next()
			cur.skipBlock()
		default:
			cur.next()
		}
	}
	return parsedXMaterial{name: name, hasName: hasName, material: material, texturePath: texturePath}, nil
}

func parseXMatrixBlock(cur *meshCursor) (Mat4, error) {
	if err := cur.expectBlockStart(); err != nil {
		return Mat4{}, err
	}
	var vals [16]float32
	for i := range vals {
		v, err := cur.nextNumber()
		if err != nil {
			return Mat4{}, err
		}
		vals[i] = v
	}
	cur.consumeSym('}')
	return Mat4FromXValues(vals), nil
}

func parseXTexcoords(cur *meshCursor) ([][2]float32, error) {
	if err := cur.expectBlockStart(); err != nil {
		return nil, err
	}
	count, err := cur.nextUSize()
	if err != nil {
		return nil, err
	}
	out := make([][2]float32, 0, max(0, count))
	for i := 0; i < count; i++ {
		u, err := cur.nextNumber()
		if err != nil {
			return nil, err
		}
		v, err := cur.nextNumber()
		if err != nil {
			return nil, err
		}
		out = append(out, [2]float32{u, v})
	}
	cur.consumeSym('}')
	return out, nil
}

func parseXNormals(cur *meshCursor) ([][3]float32, error) {
	if err := cur.expectBlockStart(); err != nil {
		return nil, err
	}
	count, err := cur.nextUSize()
	if err != nil {
		return nil, err
	}
	out := make([][3]float32, 0, max(0, count))
	for i := 0; i < count; i++ {
		var n [3]float32
		for j := range n {
			v, err := cur.nextNumber()
			if err != nil {
				return nil, err
			}
			n[j] = v
		}
		out = append(out, meshNormalize3(n))
	}
	faceCount, err := cur.nextUSize()
	if err != nil {
		return nil, err
	}
	for i := 0; i < faceCount; i++ {
		n, err := cur.nextUSize()
		if err != nil {
			return nil, err
		}
		for j := 0; j < n; j++ {
			if _, err := cur.nextUSize(); err != nil {
				return nil, err
			}
		}
	}
	cur.consumeSym('}')
	return out, nil
}

func parseXVertexColors(cur *meshCursor) (map[int][4]float32, error) {
	if err := cur.expectBlockStart(); err != nil {
		return nil, err
	}
	count, err := cur.nextUSize()
	if err != nil {
		return nil, err
	}
	out := make(map[int][4]float32, max(0, count))
	for i := 0; i < count; i++ {
		vidx, err := cur.nextUSize()
		if err != nil {
			return nil, err
		}
		var rgba [4]float32
		for j := range rgba {
			v, err := cur.nextNumber()
			if err != nil {
				return nil, err
			}
			rgba[j] = v
		}
		out[vidx] = rgba
	}
	cur.consumeSym('}')
	return out, nil
}

func parseXSkinWeights(cur *meshCursor, influences map[int][]meshInfluence, bones *[]BoneBinding, boneMap map[string]int) error {
	if err := cur.expectBlockStart(); err != nil {
		return err
	}
	boneName, err := cur.nextString()
	if err != nil {
		return err
	}
	boneIdx, ok := boneMap[boneName]
	if !ok {
		boneIdx = len(*bones)
		*bones = append(*bones, BoneBinding{FrameName: boneName, FrameIndex: 0, OffsetMatrix: IdentityMat4()})
		boneMap[boneName] = boneIdx
	}
	count, err := cur.nextUSize()
	if err != nil {
		return err
	}
	verts := make([]int, 0, max(0, count))
	for i := 0; i < count; i++ {
		v, err := cur.nextUSize()
		if err != nil {
			return err
		}
		verts = append(verts, v)
	}
	weights := make([]float32, 0, max(0, count))
	for i := 0; i < count; i++ {
		w, err := cur.nextNumber()
		if err != nil {
			return err
		}
		weights = append(weights, w)
	}
	var vals [16]float32
	for i := range vals {
		v, err := cur.nextNumber()
		if err != nil {
			return err
		}
		vals[i] = v
	}
	(*bones)[boneIdx].OffsetMatrix = Mat4FromXValues(vals)
	cur.consumeSym('}')
	for i, vidx := range verts {
		if i < len(weights) {
			influences[vidx] = append(influences[vidx], meshInfluence{bone: boneIdx, weight: weights[i]})
		}
	}
	return nil
}

func parseXTextureFilename(cur *meshCursor, meshPath string) string {
	if err := cur.expectBlockStart(); err != nil {
		return ""
	}
	name, err := cur.nextString()
	if err != nil {
		return ""
	}
	cur.consumeSym('}')
	return resolveTexturePath(meshPath, name)
}

func parseXAnimTicksPerSecond(cur *meshCursor) (float32, error) {
	if err := cur.expectBlockStart(); err != nil {
		return 0, err
	}
	v, err := cur.nextNumber()
	if err != nil {
		return 0, err
	}
	cur.consumeSym('}')
	return meshMaxF(1, v), nil
}

func parseXAnimationOptions(cur *meshCursor, clip *AnimationClip) error {
	if err := cur.expectBlockStart(); err != nil {
		return err
	}
	v, err := cur.nextI64()
	if err == nil {
		clip.OpenClosed = v != 0
	}
	cur.nextI64()
	cur.consumeSym('}')
	return nil
}

func parseXAnimationSet(cur *meshCursor, out *[]AnimationClip) error {
	name, hasName := cur.optionalNameBeforeBlock()
	if !hasName {
		name = fmt.Sprintf("anim_%d", len(*out))
	}
	if err := cur.expectBlockStart(); err != nil {
		return err
	}
	clip := AnimationClip{Name: name, OpenClosed: true, Tracks: make(map[string]AnimationTrack)}
setLoop:
	for {
		t, ok := cur.peek()
		if !ok {
			break
		}
		switch {
		case t.kind == meshTokSym && t.sym == '}':
			cur.next()
			break setLoop
		case t.kind == meshTokIdent && t.ident == "Animation":
			cur.next()
			if err := parseXAnimation(cur, &clip); err != nil {
				return err
			}
		case t.kind == meshTokIdent && t.ident == "AnimationOptions":
			cur.next()
			if err := parseXAnimationOptions(cur, &clip); err != nil {
				return err
			}
		case t.kind == meshTokIdent:
			cur.next()
			cur.skipBlock()
		default:
			cur.next()
		}
	}
	if len(clip.Tracks) > 0 {
		*out = append(*out, clip)
	}
	return nil
}

func parseXAnimation(cur *meshCursor, clip *AnimationClip) error {
	cur.optionalNameBeforeBlock()
	if err := cur.expectBlockStart(); err != nil {
		return err
	}
	targetName := ""
	hasTarget := false
	for {
		t, ok := cur.peek()
		if !ok {
			break
		}
		switch {
		case t.kind == meshTokSym && t.sym == '}':
			cur.next()
			return nil
		case t.kind == meshTokSym && t.sym == '{':
			cur.next()
			if !hasTarget {
				name, err := cur.nextString()
				if err != nil {
					return err
				}
				targetName, hasTarget = name, true
			}
			for !cur.consumeSym('}') {
				if _, ok := cur.next(); !ok {
					break
				}
			}
		case t.kind == meshTokIdent && t.ident == "AnimationKey":
			cur.next()
			if hasTarget {
				if err := parseXAnimationKey(cur, clip, targetName); err != nil {
					return err
				}
			} else {
				cur.skipBlock()
			}
		case t.kind == meshTokIdent:
			cur.next()
			cur.skipBlock()
		default:
			cur.next()
		}
	}
	return nil
}

func parseXAnimationKey(cur *meshCursor, clip *AnimationClip, targetName string) error {
	if err := cur.expectBlockStart(); err != nil {
		return err
	}
	keyType, err := cur.nextI64()
	if err != nil {
		return err
	}
	count, err := cur.nextUSize()
	if err != nil {
		return err
	}
	track := clip.Tracks[targetName] // copy; write back below
	if clip.Tracks == nil {
		clip.Tracks = make(map[string]AnimationTrack)
	}
	for i := 0; i < count; i++ {
		time, err := cur.nextI64()
		if err != nil {
			return err
		}
		nvals, err := cur.nextUSize()
		if err != nil {
			return err
		}
		clip.MaxTime = meshMaxI64(clip.MaxTime, time)
		switch keyType {
		case 0: // rotation: w,x,y,z
			vals, err := meshReadNNumbers(cur, nvals)
			if err != nil {
				return err
			}
			q := Quat{W: 1}
			if len(vals) >= 4 {
				q = Quat{X: vals[1], Y: vals[2], Z: vals[3], W: vals[0]}.NormalizeQuat()
			}
			track.RotationKeys = append(track.RotationKeys, QuatKey{Time: time, Value: q})
		case 1: // scale
			vals, err := meshReadNNumbers(cur, nvals)
			if err != nil {
				return err
			}
			track.ScaleKeys = append(track.ScaleKeys, Vec3Key{Time: time, Value: meshValsVec3(vals, 1)})
		case 2: // position
			vals, err := meshReadNNumbers(cur, nvals)
			if err != nil {
				return err
			}
			track.PositionKeys = append(track.PositionKeys, Vec3Key{Time: time, Value: meshValsVec3(vals, 0)})
		case 3, 4: // matrix (4 accepted for compatibility, as in Rust)
			vals, err := meshReadNNumbers(cur, nvals)
			if err != nil {
				return err
			}
			var m [16]float32
			copy(m[:], vals)
			track.MatrixKeys = append(track.MatrixKeys, MatKey{Time: time, Value: Mat4FromXValues(m)})
		default:
			if _, err := meshReadNNumbers(cur, nvals); err != nil {
				return err
			}
		}
	}
	clip.Tracks[targetName] = track
	cur.consumeSym('}')
	return nil
}

func meshValsVec3(vals []float32, fill float32) [3]float32 {
	v := [3]float32{fill, fill, fill}
	for i := 0; i < 3 && i < len(vals); i++ {
		v[i] = vals[i]
	}
	return v
}

func meshReadNNumbers(cur *meshCursor, n int) ([]float32, error) {
	out := make([]float32, 0, max(0, n))
	for i := 0; i < n; i++ {
		v, err := cur.nextNumber()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// --- EffectInstance material parameters (Rust apply_effect_filename /
// assign_effect_param / parse_x_effect_instance, kept-field subset) ---

func applyEffectFilename(material *MeshMaterial, effectName string) {
	lower := strings.ToLower(effectName)
	switch {
	case strings.Contains(lower, "_lmbt"):
		material.LightingType = MeshLightingLambert
	case strings.Contains(lower, "_blph"):
		material.LightingType = MeshLightingBlinnPhong
	case strings.Contains(lower, "_ppbp"):
		material.LightingType = MeshLightingPerPixelBlinnPhong
	case strings.Contains(lower, "_pphl"):
		material.LightingType = MeshLightingPerPixelHalfLambert
	case strings.Contains(lower, "_toon"):
		material.LightingType = MeshLightingToon
	case strings.Contains(lower, "_ppfp"):
		material.LightingType = MeshLightingPerPixelFixedFunc
	case strings.Contains(lower, "_ffp"):
		material.LightingType = MeshLightingFixedFunction
	case strings.Contains(lower, "_bump"):
		material.LightingType = MeshLightingBump
	case strings.Contains(lower, "_para"):
		material.LightingType = MeshLightingParallax
	case strings.Contains(lower, "_nolt"):
		material.LightingType = MeshLightingNone
	}
	// _dpbs/_nost shading and _rmlt rim options are GPU-only: dropped.
}

func parseEffectBool(valueStr string, hasValueStr bool, values []float32) (bool, bool) {
	if len(values) > 0 {
		return values[0] != 0, true
	}
	if !hasValueStr {
		return false, false
	}
	switch strings.ToLower(valueStr) {
	case "0", "false", "off", "none":
		return false, true
	}
	return true, true
}

func assignEffectParam(material *MeshMaterial, meshPath, key, valueStr string, hasValueStr bool, values []float32) {
	key = strings.ToLower(key)
	switch key {
	case "lighting_type", "mp__lighting_type":
		if len(values) > 0 {
			switch int32(values[0]) {
			case 1:
				material.LightingType = MeshLightingLambert
			case 2:
				material.LightingType = MeshLightingBlinnPhong
			case 3:
				material.LightingType = MeshLightingPerPixelBlinnPhong
			case 4:
				material.LightingType = MeshLightingPerPixelHalfLambert
			case 5:
				material.LightingType = MeshLightingToon
			case 6:
				material.LightingType = MeshLightingFixedFunction
			case 7:
				material.LightingType = MeshLightingPerPixelFixedFunc
			case 8:
				material.LightingType = MeshLightingBump
			case 9:
				material.LightingType = MeshLightingParallax
			default:
				material.LightingType = MeshLightingNone
			}
		}
	case "use_mesh_tex", "g_usemeshtex":
		if v, ok := parseEffectBool(valueStr, hasValueStr, values); ok {
			material.UseMeshTex = v
		}
	case "use_mul_vertex_color", "g_usemulvertexcolor":
		if v, ok := parseEffectBool(valueStr, hasValueStr, values); ok {
			material.UseMulVertexColor = v
		}
	case "mul_vertex_color_rate", "g_mulvertexcolorrate", "g_vertexcolorrate":
		if len(values) > 0 {
			material.MulVertexColorRate = meshClampF(values[0], 0, 8)
			if math.Abs(float64(values[0]-1.0)) > 1e-6 {
				material.UseMulVertexColor = true
			}
		}
	case "g_materialdiffuse", "material_diffuse":
		if len(values) >= 3 {
			material.Diffuse = [4]float32{values[0], values[1], values[2], meshValOr(values, 3, material.Diffuse[3])}
		}
	case "g_materialambient", "material_ambient":
		if len(values) >= 3 {
			material.Ambient = [4]float32{values[0], values[1], values[2], meshValOr(values, 3, material.Ambient[3])}
		}
	case "g_materialspecular", "material_specular":
		if len(values) >= 3 {
			material.Specular = [4]float32{values[0], values[1], values[2], meshValOr(values, 3, material.Specular[3])}
		}
	case "g_materialemissive", "material_emissive":
		if len(values) >= 3 {
			material.Emissive = [4]float32{values[0], values[1], values[2], meshValOr(values, 3, material.Emissive[3])}
		}
	case "g_materialspecularpower", "material_specular_power", "material_power":
		if len(values) > 0 {
			material.Power = meshMaxF(1, values[0])
		}
	case "alphatestenable", "alpha_test_enable", "g_alphatestenable":
		if v, ok := parseEffectBool(valueStr, hasValueStr, values); ok {
			material.AlphaTestEnable = v
		}
	case "alpharef", "alpha_ref", "g_alpharef":
		if len(values) > 0 {
			material.AlphaRef = meshClampF(values[0], 0, 1)
			if material.AlphaRef > 0 {
				material.AlphaTestEnable = true
			}
		}
	case "cullmode", "cull_mode", "twosided", "double_sided":
		if len(values) > 0 {
			vi := int32(values[0])
			material.CullDisable = vi == 0 || vi == 1
		} else if hasValueStr {
			switch strings.ToLower(valueStr) {
			case "none", "off", "0", "1", "two", "twosided", "double", "double_sided":
				material.CullDisable = true
			default:
				material.CullDisable = false
			}
		}
	case "normaltexture", "normal_tex", "g_normaltexture", "g_normaltex", "normalmap", "normal_map":
		if hasValueStr {
			material.NormalTexturePath = resolveTexturePath(meshPath, valueStr)
			if material.NormalTexturePath != "" && material.LightingType == MeshLightingNone {
				material.LightingType = MeshLightingBump
			}
		}
	case "toontexture", "toon_tex", "g_toontexture", "g_toontex", "toonmap", "toon_map":
		if hasValueStr {
			material.ToonTexturePath = resolveTexturePath(meshPath, valueStr)
			if material.ToonTexturePath != "" && material.LightingType == MeshLightingNone {
				material.LightingType = MeshLightingToon
			}
		}
	default:
		// shading_type/shader_option/mrbd/rgb/rim/parallax/light ids/
		// shadow/depth bias: GPU effect state, dropped in phase 1.
	}
}

func meshValOr(values []float32, i int, def float32) float32 {
	if i < len(values) {
		return values[i]
	}
	return def
}

func parseXEffectInstance(cur *meshCursor, meshPath string, material *MeshMaterial) error {
	if err := cur.expectBlockStart(); err != nil {
		return err
	}
	if name, err := cur.nextString(); err == nil {
		applyEffectFilename(material, name)
	}
	for {
		t, ok := cur.peek()
		if !ok {
			return nil
		}
		if t.kind == meshTokSym && t.sym == '}' {
			cur.next()
			return nil
		}
		if t.kind != meshTokIdent {
			cur.next()
			continue
		}
		blockName, err := cur.nextString()
		if err != nil {
			return err
		}
		if !cur.consumeSym('{') {
			continue
		}
		var stringsList []string
		var values []float32
		depth := 1
	blockLoop:
		for {
			t2, ok := cur.next()
			if !ok {
				break
			}
			switch {
			case t2.kind == meshTokSym && t2.sym == '{':
				depth++
			case t2.kind == meshTokSym && t2.sym == '}':
				depth--
				if depth == 0 {
					break blockLoop
				}
			case t2.kind == meshTokStr || t2.kind == meshTokIdent:
				stringsList = append(stringsList, t2.ident)
			case t2.kind == meshTokNumber:
				values = append(values, t2.num)
			}
		}
		valueStr := ""
		hasValueStr := false
		for _, s := range stringsList {
			if strings.ContainsAny(s, "./\\") {
				valueStr, hasValueStr = s, true
				break
			}
		}
		if !hasValueStr && len(stringsList) > 1 {
			valueStr, hasValueStr = stringsList[1], true
		}
		assignEffectParam(material, meshPath, blockName, valueStr, hasValueStr, values)
		if len(stringsList) > 0 {
			v2, has2 := "", false
			if len(stringsList) > 1 {
				v2, has2 = stringsList[1], true
			}
			assignEffectParam(material, meshPath, stringsList[0], v2, has2, values)
		}
	}
}

// ---------------------------------------------------------------------
// sgmesh internal format (Rust read_internal_mesh_asset + AssetReader).
// write_internal_mesh_asset is not ported. The version>=2 runtime
// description is read and discarded to stay in sync.
// ---------------------------------------------------------------------

const (
	meshInternalMagic   = "SGMESH10"
	meshInternalVersion = 3
)

type meshAssetReader struct {
	b   []byte
	off int
}

func (r *meshAssetReader) take(n int) ([]byte, error) {
	if n < 0 || len(r.b)-r.off < n {
		return nil, fmt.Errorf("mesh sgmesh: unexpected EOF")
	}
	out := r.b[r.off : r.off+n]
	r.off += n
	return out, nil
}

func (r *meshAssetReader) u8() (uint8, error) {
	raw, err := r.take(1)
	if err != nil {
		return 0, err
	}
	return raw[0], nil
}

func (r *meshAssetReader) boolean() (bool, error) {
	v, err := r.u8()
	return v != 0, err
}

func (r *meshAssetReader) u16() (uint16, error) {
	raw, err := r.take(2)
	if err != nil {
		return 0, err
	}
	return uint16(raw[0]) | uint16(raw[1])<<8, nil
}

func (r *meshAssetReader) u32() (uint32, error) {
	raw, err := r.take(4)
	if err != nil {
		return 0, err
	}
	return uint32(raw[0]) | uint32(raw[1])<<8 | uint32(raw[2])<<16 | uint32(raw[3])<<24, nil
}

func (r *meshAssetReader) i32() (int32, error) {
	v, err := r.u32()
	return int32(v), err
}

func (r *meshAssetReader) i64() (int64, error) {
	raw, err := r.take(8)
	if err != nil {
		return 0, err
	}
	var v uint64
	for i := 0; i < 8; i++ {
		v |= uint64(raw[i]) << (8 * i)
	}
	return int64(v), nil
}

func (r *meshAssetReader) f32() (float32, error) {
	v, err := r.u32()
	if err != nil {
		return 0, err
	}
	return math.Float32frombits(v), nil
}

func (r *meshAssetReader) str() (string, error) {
	n, err := r.u32()
	if err != nil {
		return "", err
	}
	raw, err := r.take(int(n))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func (r *meshAssetReader) optString() (string, bool, error) {
	present, err := r.boolean()
	if err != nil || !present {
		return "", false, err
	}
	s, err := r.str()
	return s, err == nil, err
}

func resolveRuntimeAssetPath(baseDir, raw string) string {
	if filepath.IsAbs(raw) || path.IsAbs(raw) {
		if found := meshFindCasefold(raw); found != "" {
			return found
		}
		return raw
	}
	joined := filepath.Join(baseDir, filepath.FromSlash(raw))
	if found := meshFindCasefold(joined); found != "" {
		return found
	}
	return joined
}

func (r *meshAssetReader) optPath(baseDir string) (string, error) {
	s, present, err := r.optString()
	if err != nil || !present {
		return "", err
	}
	return resolveRuntimeAssetPath(baseDir, s), nil
}

func (r *meshAssetReader) vec3() ([3]float32, error) {
	var v [3]float32
	for i := range v {
		f, err := r.f32()
		if err != nil {
			return v, err
		}
		v[i] = f
	}
	return v, nil
}

func (r *meshAssetReader) vec4() ([4]float32, error) {
	var v [4]float32
	for i := range v {
		f, err := r.f32()
		if err != nil {
			return v, err
		}
		v[i] = f
	}
	return v, nil
}

func (r *meshAssetReader) mat4() (Mat4, error) {
	var m Mat4
	for row := 0; row < 4; row++ {
		v, err := r.vec4()
		if err != nil {
			return m, err
		}
		m.M[row] = v
	}
	return m, nil
}

func (r *meshAssetReader) quat() (Quat, error) {
	var q Quat
	ptrs := []*float32{&q.X, &q.Y, &q.Z, &q.W}
	for _, p := range ptrs {
		v, err := r.f32()
		if err != nil {
			return q, err
		}
		*p = v
	}
	return q, nil
}

func (r *meshAssetReader) vertex() (MeshVertex, error) {
	var v MeshVertex
	var err error
	if v.Pos, err = r.vec3(); err != nil {
		return v, err
	}
	for i := range v.UV {
		if v.UV[i], err = r.f32(); err != nil {
			return v, err
		}
	}
	if v.Normal, err = r.vec3(); err != nil {
		return v, err
	}
	if v.Tangent, err = r.vec3(); err != nil {
		return v, err
	}
	if v.Binormal, err = r.vec3(); err != nil {
		return v, err
	}
	if v.Color, err = r.vec4(); err != nil {
		return v, err
	}
	for i := range v.BoneIndices {
		if v.BoneIndices[i], err = r.u16(); err != nil {
			return v, err
		}
	}
	for i := range v.BoneWeights {
		if v.BoneWeights[i], err = r.f32(); err != nil {
			return v, err
		}
	}
	return v, nil
}

func (r *meshAssetReader) discardRuntimeMaterialKey() error {
	for i := 0; i < 7; i++ {
		if _, err := r.boolean(); err != nil {
			return err
		}
	}
	for i := 0; i < 3; i++ {
		if _, err := r.u32(); err != nil {
			return err
		}
	}
	for i := 0; i < 4; i++ {
		if _, err := r.boolean(); err != nil {
			return err
		}
	}
	return nil
}

// discardRuntimeDesc consumes a MeshPrimitiveRuntimeDesc (fields mirror
// Rust write_mesh_runtime_desc) without keeping any of it. The two
// shadow strings exist only in version>=3.
func (r *meshAssetReader) discardRuntimeDesc(version uint32) error {
	if _, err := r.u32(); err != nil { // effect_profile
		return err
	}
	for i := 0; i < 4; i++ { // effect_key, technique, + shadow pair (v>=3)
		if i >= 2 && version < 3 {
			break
		}
		if _, err := r.str(); err != nil {
			return err
		}
	}
	for i := 0; i < 4; i++ { // texture slot bools
		if _, err := r.boolean(); err != nil {
			return err
		}
	}
	if err := r.discardRuntimeMaterialKey(); err != nil {
		return err
	}
	for i := 0; i < 3; i++ { // stride, vertex count, bone palette len
		if _, err := r.u32(); err != nil {
			return err
		}
	}
	return nil
}

func (r *meshAssetReader) material(baseDir string) (MeshMaterial, error) {
	var m MeshMaterial
	var err error
	if m.Diffuse, err = r.vec4(); err != nil {
		return m, err
	}
	if m.Ambient, err = r.vec4(); err != nil {
		return m, err
	}
	if m.Specular, err = r.vec4(); err != nil {
		return m, err
	}
	if m.Emissive, err = r.vec4(); err != nil {
		return m, err
	}
	if m.Power, err = r.f32(); err != nil {
		return m, err
	}
	lighting, err := r.u32()
	if err != nil {
		return m, err
	}
	if lighting <= 9 {
		m.LightingType = int32(lighting)
	}
	// shading_type, shader_option, rim color/power, parallax: dropped.
	for i := 0; i < 2; i++ {
		if _, err := r.u32(); err != nil {
			return m, err
		}
	}
	if _, err := r.vec4(); err != nil {
		return m, err
	}
	for i := 0; i < 2; i++ {
		if _, err := r.f32(); err != nil {
			return m, err
		}
	}
	if m.AlphaTestEnable, err = r.boolean(); err != nil {
		return m, err
	}
	if m.AlphaRef, err = r.f32(); err != nil {
		return m, err
	}
	if m.CullDisable, err = r.boolean(); err != nil {
		return m, err
	}
	if _, err := r.boolean(); err != nil { // shadow_map_enable
		return m, err
	}
	if m.UseMeshTex, err = r.boolean(); err != nil {
		return m, err
	}
	if _, err := r.boolean(); err != nil { // use_mrbd
		return m, err
	}
	if _, err := r.vec4(); err != nil { // mrbd
		return m, err
	}
	if _, err := r.boolean(); err != nil { // use_rgb
		return m, err
	}
	for i := 0; i < 2; i++ { // rgb_rate, add_rgb
		if _, err := r.vec4(); err != nil {
			return m, err
		}
	}
	if m.UseMulVertexColor, err = r.boolean(); err != nil {
		return m, err
	}
	if m.MulVertexColorRate, err = r.f32(); err != nil {
		return m, err
	}
	if _, err := r.f32(); err != nil { // depth_buffer_shadow_bias
		return m, err
	}
	for list := 0; list < 3; list++ { // directional/point/spot light ids
		count, err := r.u32()
		if err != nil {
			return m, err
		}
		for i := uint32(0); i < count; i++ {
			if _, err := r.i32(); err != nil {
				return m, err
			}
		}
	}
	if m.NormalTexturePath, err = r.optPath(baseDir); err != nil {
		return m, err
	}
	if m.ToonTexturePath, err = r.optPath(baseDir); err != nil {
		return m, err
	}
	if _, _, err := r.optString(); err != nil { // effect_filename
		return m, err
	}
	return m, nil
}

func readInternalMeshAsset(p string, bytes []byte) (*MeshAsset, error) {
	r := &meshAssetReader{b: bytes}
	magic, err := r.take(8)
	if err != nil {
		return nil, err
	}
	if string(magic) != meshInternalMagic {
		return nil, fmt.Errorf("mesh sgmesh: invalid magic in %q", p)
	}
	version, err := r.u32()
	if err != nil {
		return nil, err
	}
	if version == 0 || version > meshInternalVersion {
		return nil, fmt.Errorf("mesh sgmesh: unsupported version %d in %q", version, p)
	}
	baseDir := filepath.Dir(p)
	sourceRaw, err := r.str()
	if err != nil {
		return nil, err
	}
	sourcePath := resolveRuntimeAssetPath(baseDir, sourceRaw)
	texturePath, err := r.optPath(baseDir)
	if err != nil {
		return nil, err
	}
	boneCount, err := r.u32()
	if err != nil {
		return nil, err
	}
	ticks, err := r.f32()
	if err != nil {
		return nil, err
	}

	frameCount, err := r.u32()
	if err != nil {
		return nil, err
	}
	frames := make([]FrameNode, 0, frameCount)
	for i := uint32(0); i < frameCount; i++ {
		name, err := r.str()
		if err != nil {
			return nil, err
		}
		baseLocal, err := r.mat4()
		if err != nil {
			return nil, err
		}
		childCount, err := r.u32()
		if err != nil {
			return nil, err
		}
		children := make([]int, 0, childCount)
		for j := uint32(0); j < childCount; j++ {
			c, err := r.u32()
			if err != nil {
				return nil, err
			}
			children = append(children, int(c))
		}
		frames = append(frames, FrameNode{Name: name, BaseLocal: baseLocal, Children: children})
	}

	primCount, err := r.u32()
	if err != nil {
		return nil, err
	}
	primitives := make([]MeshPrimitive, 0, primCount)
	for i := uint32(0); i < primCount; i++ {
		frameIndex, err := r.u32()
		if err != nil {
			return nil, err
		}
		primTex, err := r.optPath(baseDir)
		if err != nil {
			return nil, err
		}
		material, err := r.material(baseDir)
		if err != nil {
			return nil, err
		}
		vertexCount, err := r.u32()
		if err != nil {
			return nil, err
		}
		vertices := make([]MeshVertex, 0, vertexCount)
		for j := uint32(0); j < vertexCount; j++ {
			v, err := r.vertex()
			if err != nil {
				return nil, err
			}
			vertices = append(vertices, v)
		}
		boneBindingCount, err := r.u32()
		if err != nil {
			return nil, err
		}
		bones := make([]BoneBinding, 0, boneBindingCount)
		for j := uint32(0); j < boneBindingCount; j++ {
			name, err := r.str()
			if err != nil {
				return nil, err
			}
			fi, err := r.u32()
			if err != nil {
				return nil, err
			}
			offset, err := r.mat4()
			if err != nil {
				return nil, err
			}
			bones = append(bones, BoneBinding{FrameName: name, FrameIndex: int(fi), OffsetMatrix: offset})
		}
		if version >= 2 {
			if err := r.discardRuntimeDesc(version); err != nil {
				return nil, err
			}
		}
		primitives = append(primitives, MeshPrimitive{
			FrameIndex: int(frameIndex), TexturePath: primTex, Material: material,
			Vertices: vertices, Bones: bones,
		})
	}

	animCount, err := r.u32()
	if err != nil {
		return nil, err
	}
	animations := make([]AnimationClip, 0, animCount)
	for i := uint32(0); i < animCount; i++ {
		name, err := r.str()
		if err != nil {
			return nil, err
		}
		maxTime, err := r.i64()
		if err != nil {
			return nil, err
		}
		openClosed, err := r.boolean()
		if err != nil {
			return nil, err
		}
		trackCount, err := r.u32()
		if err != nil {
			return nil, err
		}
		tracks := make(map[string]AnimationTrack, trackCount)
		for j := uint32(0); j < trackCount; j++ {
			trackName, err := r.str()
			if err != nil {
				return nil, err
			}
			var track AnimationTrack
			rotCount, err := r.u32()
			if err != nil {
				return nil, err
			}
			for k := uint32(0); k < rotCount; k++ {
				t, err := r.i64()
				if err != nil {
					return nil, err
				}
				q, err := r.quat()
				if err != nil {
					return nil, err
				}
				track.RotationKeys = append(track.RotationKeys, QuatKey{Time: t, Value: q})
			}
			scaleCount, err := r.u32()
			if err != nil {
				return nil, err
			}
			for k := uint32(0); k < scaleCount; k++ {
				t, err := r.i64()
				if err != nil {
					return nil, err
				}
				v, err := r.vec3()
				if err != nil {
					return nil, err
				}
				track.ScaleKeys = append(track.ScaleKeys, Vec3Key{Time: t, Value: v})
			}
			posCount, err := r.u32()
			if err != nil {
				return nil, err
			}
			for k := uint32(0); k < posCount; k++ {
				t, err := r.i64()
				if err != nil {
					return nil, err
				}
				v, err := r.vec3()
				if err != nil {
					return nil, err
				}
				track.PositionKeys = append(track.PositionKeys, Vec3Key{Time: t, Value: v})
			}
			matCount, err := r.u32()
			if err != nil {
				return nil, err
			}
			for k := uint32(0); k < matCount; k++ {
				t, err := r.i64()
				if err != nil {
					return nil, err
				}
				m, err := r.mat4()
				if err != nil {
					return nil, err
				}
				track.MatrixKeys = append(track.MatrixKeys, MatKey{Time: t, Value: m})
			}
			tracks[trackName] = track
		}
		animations = append(animations, AnimationClip{
			Name: name, MaxTime: maxTime, OpenClosed: openClosed, Tracks: tracks,
		})
	}

	// LoadMeshAsset finalizes (texture fallback, bone count, ticks).
	return &MeshAsset{
		SourcePath: sourcePath, TexturePath: texturePath, BoneCount: int(boneCount),
		TicksPerSecond: ticks, Primitives: primitives, Frames: frames, Animations: animations,
	}, nil
}
