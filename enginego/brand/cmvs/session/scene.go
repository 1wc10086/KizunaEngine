// 场景状态与 CPU 合成：移植 Rust render/scene.rs 的对象/DrawState 模型。
// 渲染仍是 CPU 合成位图（Compose 路径）：对象队列、层级排序、混合、裁剪在这里完成，
// 不引入 DrawList。3D 相机投影（坐标模式 2/3）按原版的 2D 退化处理，普通 ADV 脚本
// 不用它；相机词表只保存数值，供查询命令使用。
//
// 文件分工：
//   - scene.go：公共状态/类型、对象表、每帧推进入口、绘制队列与位图合成；
//   - scene_motion.go：scale/rotation/opacity/position/world 轨道与帧动画的插值；
//   - scene_mask.go：遮罩过渡（MaskTransition）；
//   - scene_strip.go：条纹擦除（StripWipe）；
//   - scene_quake.go：屏幕地震（Quake）；
//   - scene_change.go：0x22c4 图像替换/差分淡变（ImageChange）。
package session

import (
	"math"
	"sort"

	"kizuna/enginego/brand/cmvs/format"
)

// drawState 与 Rust DrawState.words[22] 逐位对应，索引语义见 render/scene.rs：
//
//	0 坐标模式 1 混合模式 2..6 源矩形(x,y,w,h) 6/7 原点 8/9 位置
//	10 层级 11..14 世界坐标(浮点位) 14 填充色 15/16 投影参数(浮点位)
//	17 不透明度 18/19 XY 缩放(浮点位) 20 旋转(百分之一度) 21 替换淡变因子
type drawState struct {
	Words           [22]uint32
	TextureMode     uint32
	TextureSubtract uint32
	DepthBias       uint32

	scaleTrack   *scalarTrack
	rotTrack     *scalarTrack
	opacityTrack *scalarTrack
	posTrack     *scalarTrack
	worldTrack   *scalarTrack
	frameAnim    *frameAnim
	scaleBase    [2]uint32
	rotBase      uint32
	opacityBase  uint32
	posBase      [2]uint32
	worldBase    [3]uint32
}

func newDrawState() *drawState {
	d := &drawState{}
	d.Words[1] = 1
	d.Words[17] = 255
	d.Words[18] = math.Float32bits(1)
	d.Words[19] = math.Float32bits(1)
	d.Words[21] = 256
	return d
}

// 以下访问器与 Rust DrawState 的 typed accessors 一一对应，保持 words 的原生布局。
func (d *drawState) coordinateMode() uint32 { return d.Words[0] }
func (d *drawState) setCoordinateMode(m uint32) {
	d.Words[0] = m
}
func (d *drawState) blendMode() uint32 { return d.Words[1] }
func (d *drawState) setBlendMode(m uint32) {
	d.Words[1] = m
}
func (d *drawState) sourceRect() [4]uint32 {
	return [4]uint32{d.Words[2], d.Words[3], d.Words[4], d.Words[5]}
}
func (d *drawState) setSourceRect(r [4]uint32) {
	copy(d.Words[2:6], r[:])
}
func (d *drawState) setSourceSize(w, h uint32) {
	d.Words[4], d.Words[5] = w, h
}
func (d *drawState) originRaw() [2]uint32 { return [2]uint32{d.Words[6], d.Words[7]} }
func (d *drawState) setOriginRaw(v [2]uint32) {
	d.Words[6], d.Words[7] = v[0], v[1]
}
func (d *drawState) position() [2]int32 {
	return [2]int32{int32(d.Words[8]), int32(d.Words[9])}
}
func (d *drawState) positionRaw() [2]uint32 { return [2]uint32{d.Words[8], d.Words[9]} }
func (d *drawState) setPosition(p [2]int32) {
	d.Words[8], d.Words[9] = uint32(p[0]), uint32(p[1])
}
func (d *drawState) setPositionRaw(p [2]uint32) {
	d.Words[8], d.Words[9] = p[0], p[1]
}

// screenOffset 对应 Rust DrawState::screen_offset：只有坐标模式 0（整数 2D）与
// 5（浮点 2D，值在 words 11/12）给出屏幕偏移；其余模式要走投影。
func (d *drawState) screenOffset() ([2]int32, bool) {
	switch d.Words[0] {
	case 0, 1:
		return d.position(), true
	case 5:
		v := [2]float32{math.Float32frombits(d.Words[11]), math.Float32frombits(d.Words[12])}
		for _, f := range v {
			if math.IsNaN(float64(f)) || f < -2147483648.0 || f >= 2147483648.0 {
				return [2]int32{}, false
			}
		}
		return [2]int32{int32(v[0]), int32(v[1])}, true
	}
	return [2]int32{}, false
}

func (d *drawState) layer() uint32     { return d.Words[10] }
func (d *drawState) setLayer(v uint32) { d.Words[10] = v }
func (d *drawState) worldPositionBits() [3]uint32 {
	return [3]uint32{d.Words[11], d.Words[12], d.Words[13]}
}
func (d *drawState) setWorldPositionBits(v [3]uint32) {
	copy(d.Words[11:14], v[:])
}
func (d *drawState) color() uint32     { return d.Words[14] }
func (d *drawState) setColor(v uint32) { d.Words[14] = v }
func (d *drawState) projectionBits() [2]uint32 {
	return [2]uint32{d.Words[15], d.Words[16]}
}
func (d *drawState) setProjectionBits(v [2]uint32) {
	d.Words[15], d.Words[16] = v[0], v[1]
}
func (d *drawState) opacity() uint32     { return d.Words[17] }
func (d *drawState) setOpacity(v uint32) { d.Words[17] = uint32(min(int32(v), 255)) }
func (d *drawState) scaleBits() [2]uint32 {
	return [2]uint32{d.Words[18], d.Words[19]}
}
func (d *drawState) scale() [2]float32 {
	return [2]float32{math.Float32frombits(d.Words[18]), math.Float32frombits(d.Words[19])}
}
func (d *drawState) setScale(v [2]float32) {
	d.Words[18] = math.Float32bits(v[0])
	d.Words[19] = math.Float32bits(v[1])
}
func (d *drawState) setScaleBits(v [2]uint32) {
	d.Words[18], d.Words[19] = v[0], v[1]
}
func (d *drawState) rotationHundredths() int32 { return int32(d.Words[20]) }
func (d *drawState) rotationRaw() uint32       { return d.Words[20] }
func (d *drawState) setRotationHundredths(v int32) {
	d.Words[20] = uint32(v)
}
func (d *drawState) setRotationRaw(v uint32) { d.Words[20] = v }
func (d *drawState) fadeFactor() uint32      { return d.Words[21] }
func (d *drawState) setFadeFactor(v uint32)  { d.Words[21] = v }
func (d *drawState) snapshotWords() [22]uint32 {
	return d.Words
}

// drawSetter 对应 Rust DrawSetter：0x2044..0x2048 与窗口对象命令共用的 words 写入器。
type drawSetterKind int

const (
	drawSetSource drawSetterKind = iota
	drawSetOrigin
	drawSetPosition
	drawSetLayer
	drawSetOpacity
)

type drawSetter struct {
	kind   drawSetterKind
	values [4]uint32
}

func sourceSetter(rect [4]uint32) drawSetter { return drawSetter{kind: drawSetSource, values: rect} }
func originSetter(p [2]uint32) drawSetter {
	return drawSetter{kind: drawSetOrigin, values: [4]uint32{p[0], p[1]}}
}
func positionSetter(p [2]uint32) drawSetter {
	return drawSetter{kind: drawSetPosition, values: [4]uint32{p[0], p[1]}}
}
func layerSetter(v uint32) drawSetter { return drawSetter{kind: drawSetLayer, values: [4]uint32{v}} }
func opacitySetter(v uint32) drawSetter {
	return drawSetter{kind: drawSetOpacity, values: [4]uint32{v}}
}

// set 应用 setter。opacity 按 Rust 的 (v as i32).min(255) 处理：负值保留原样。
func (d *drawState) set(setter drawSetter) {
	switch setter.kind {
	case drawSetSource:
		copy(d.Words[2:6], setter.values[:4])
	case drawSetOrigin:
		d.Words[6], d.Words[7] = setter.values[0], setter.values[1]
	case drawSetPosition:
		d.Words[8], d.Words[9] = setter.values[0], setter.values[1]
	case drawSetLayer:
		d.Words[10] = setter.values[0]
	case drawSetOpacity:
		v := int32(setter.values[0])
		if v > 255 {
			v = 255
		}
		d.Words[17] = uint32(v)
	}
}

// ---------------- 关键帧轨道（统一存储，按挂接字段解释语义） ----------------

// scalarTrack 是 Rust 五类关键帧轨道的统一存储：每个键有下一键、模式/保持字、
// 时长与值数组；播放状态为当前键+已过毫秒数+基准值。插值语义按 kind 在
// scene_motion.go 中分别实现（scale/rotation/opacity/position/world）。
type scalarKey struct {
	Next     int32
	Mode     uint32
	Duration uint32
	Values   []uint32
}

type scalarTrack struct {
	Base      []uint32
	Keys      map[int]scalarKey
	cur       int
	playing   bool
	elapsed   uint32
	startedAt int32 // 起始键下标（-2 播完销毁的约定由外层读 dispose 处理）
	dispose   bool
	// legacy 对应 WorldMotion::legacy_20070119：早期引擎的正弦缓动与 X 摆动。
	// 由引擎 profile 决定，本移植没有 profile 时保持 false。
	legacy bool
}

func newScalarTrack(base []uint32) *scalarTrack {
	t := &scalarTrack{Base: append([]uint32{}, base...), Keys: make(map[int]scalarKey), cur: -1}
	return t
}

// setKey 写一个键；越界键由各语义层在推进时忽略（Rust 在命令层校验 0..N）。
func (t *scalarTrack) setKey(idx int, next int32, mode, duration uint32, values []uint32) {
	if idx < 0 {
		return
	}
	t.Keys[idx] = scalarKey{Next: next, Mode: mode, Duration: duration, Values: append([]uint32{}, values...)}
}

// start 从指定键开始播放（Rust 的 start：current=start, elapsed=0）。
func (t *scalarTrack) start(idx int) {
	t.cur = idx
	t.startedAt = int32(idx)
	t.playing = true
	t.elapsed = 0
}

// key 取当前键。
func (t *scalarTrack) key() (scalarKey, bool) {
	if t == nil || t.cur < 0 {
		return scalarKey{}, false
	}
	k, ok := t.Keys[t.cur]
	return k, ok
}

// currentValues 返回当前应写入的目标值（插值或保持），无键时返回 base。
// 通用整数插值；浮点位轨道由 scene_motion.go 的专用推进函数处理。
func (t *scalarTrack) currentValues() []uint32 {
	if t == nil {
		return nil
	}
	if !t.playing {
		if k, ok := t.Keys[t.cur]; ok && t.cur >= 0 {
			return k.Values
		}
		return t.Base
	}
	k, ok := t.Keys[t.cur]
	if !ok {
		return t.Base
	}
	if k.Duration == 0 || k.Mode == 0 {
		return k.Values
	}
	nk, ok := t.Keys[int(k.Next)]
	if !ok || k.Next < 0 {
		return k.Values
	}
	ratio := float64(t.elapsed) / float64(k.Duration)
	if ratio > 1 {
		ratio = 1
	}
	out := make([]uint32, len(k.Values))
	for i, v := range k.Values {
		var nv uint32
		if i < len(nk.Values) {
			nv = nk.Values[i]
		} else {
			nv = v
		}
		out[i] = uint32(float64(v) + (float64(nv)-float64(v))*ratio)
	}
	return out
}

// advance 推进一个帧长并返回是否到达轨道终点（next=-2 时调用方标记销毁）。
// 兼容旧调用路径；忠实语义见 scene_motion.go 的各 motionAdvance*。
func (t *scalarTrack) advance(delta uint32) bool {
	if t == nil || !t.playing {
		return false
	}
	k, ok := t.Keys[t.cur]
	if !ok {
		t.playing = false
		return false
	}
	t.elapsed += delta
	if k.Duration == 0 || t.elapsed >= k.Duration {
		if k.Next == -2 {
			t.playing = false
			t.dispose = true
			return true
		}
		if k.Next < 0 {
			t.playing = false
			return false
		}
		t.cur = int(k.Next)
		t.elapsed = 0
	}
	return false
}

// ---------------- 帧动画（animation.rs） ----------------

// frameAnimKey 对应 Rust AnimationFrame：next、源矩形+原点、时长。
type frameAnimKey struct {
	Next     int32
	Duration uint32
	Words    [6]int16 // srcX,srcY,w,h,originX,originY
}

// frameAnim 对应 Rust Animation：64 帧表 + 播放头。
type frameAnim struct {
	frames     [64]frameAnimKey
	cur        int
	startFrame uint32
	playing    bool
	elapsed    uint32
	dispose    bool
}

// start 从 idx 帧开始播放；可选 words 参数用于立即把该帧写进 draw（Rust start 的
// 完整语义），调用方只有 dispatch 的旧路径，不带 words 时在下一帧推进时生效。
func (a *frameAnim) start(idx int, words ...*[22]uint32) {
	if idx < 0 || idx >= len(a.frames) {
		return
	}
	a.playing = true
	a.startFrame = uint32(idx)
	a.cur = idx
	a.elapsed = 0
	if len(words) > 0 && words[0] != nil {
		motionAnimationApply(a.frames[idx], words[0])
	}
}

// stop 对应 0x140026110：停止并把当前帧写回 words。
func (a *frameAnim) stop(words *[22]uint32) {
	if a == nil || !a.playing {
		return
	}
	a.playing = false
	motionAnimationApply(a.frames[a.cur], words)
}

// advance 兼容旧签名：推进并返回是否销毁本对象。
func (a *frameAnim) advance(delta uint32, d *drawState) bool {
	if a == nil || d == nil {
		return false
	}
	end, done := motionAnimationAdvance(a, delta, &d.Words)
	if done && end == -2 {
		a.dispose = true
		return true
	}
	return false
}

// ---------------- 场景对象 ----------------

// sceneObject 对应 Rust SceneObject。碰撞网格/特效对象列表等未移植的字段省略；
// SpecialEffect 是 0x2328 的行波/残影独立子对象表（image_effect.rs）。
type sceneObject struct {
	Children          map[uint16]*sceneObject
	Image             *format.Image
	ImageName         []byte
	ImageFilter       *[3]uint32
	Secondary         *format.Image
	SecondaryName     []byte
	Draw              *drawState
	Shown             bool
	Flags             uint32
	LogicalSize       [2]uint32
	MoviePath         string
	MovieSerial       uint32
	Change            *imageChange
	SpecialEffect     *objectEffect
	CollisionVertices *[][3]uint32
	Dispose           bool
}

func newSceneObject() *sceneObject {
	return &sceneObject{Children: make(map[uint16]*sceneObject), Shown: true}
}

// ---------------- 对象特效（image_effect.rs，0x2328） ----------------

// objectEffect 对应 Rust ObjectEffect：words[0] 激活标志、words[1..10] 九个参数、
// words[10] 累计毫秒；Children 是独立子对象表。
type objectEffect struct {
	Words       [11]uint32
	Children    []*sceneObject
	activeStart int
}

func objectEffectInactive(words [11]uint32) *objectEffect {
	return &objectEffect{Words: words}
}

// reset 对应 0x14003b6a0：清激活字、参数头与累计时间，销毁独立子表。
func (e *objectEffect) reset() {
	e.Words[0], e.Words[1], e.Words[2] = 0, 0, 0
	e.Words[10] = 0
	e.Children = nil
	e.activeStart = 0
}

// objectEffectGeneratedCount 校验参数并返回要生成的子对象数。
func objectEffectGeneratedCount(draw *drawState, parameters [9]uint32) (int, error) {
	d := draw.Words
	if parameters[0] != 1 && parameters[0] != 16 {
		return 0, sceneErrString("object effect supports only row wave (1) and afterimages (16)")
	}
	var count uint32
	if parameters[0] == 1 {
		count = d[5]
	} else {
		count = parameters[5]
	}
	limit := uint32(1024)
	if parameters[0] == 1 {
		limit = 2048
	}
	if count > limit || d[4] > 0x7fff || d[5] > 0x7fff {
		return 0, sceneErrString("object effect exceeds its native index table or geometry bounds")
	}
	if parameters[0] == 1 && count != 0 && (parameters[4] == 0 || parameters[8] == 0) {
		return 0, sceneErrString("row wave spacing and period must be nonzero")
	}
	if parameters[0] == 1 {
		return int(count), nil
	}
	if count == 0 {
		return 0, nil
	}
	return int(count*2 - 1), nil
}

// objectEffectWave 对应 Rust wave：phase 按行累加，正弦幅度按宽度的一半。
func objectEffectWave(words *[11]uint32, row, width uint32) uint32 {
	phase := words[10] + row*words[8]/words[5]
	angle := (phase % words[9]) * 36000 / words[9]
	radians := float64(int32(angle)) / 18000.0 * math.Pi
	return uint32(motionCastI32(math.Sin(radians) * float64(int32(width/2))))
}

// objectEffectCreate 对应 ObjectEffect::create：按父 draw 生成行波/残影子对象。
func objectEffectCreate(draw *drawState, logicalSize [2]uint32, parameters [9]uint32) (*objectEffect, error) {
	if _, err := objectEffectGeneratedCount(draw, parameters); err != nil {
		return nil, err
	}
	var words [11]uint32
	words[0] = 1
	copy(words[1:10], parameters[:])
	d := draw.Words
	var count uint32
	if words[1] == 1 {
		count = d[5]
	} else {
		count = words[6]
	}
	e := &objectEffect{Words: words}
	for i := uint32(0); i < count; i++ {
		child := func(negative bool) *sceneObject {
			nd := newDrawState()
			w := &nd.Words
			w[4] = d[4]
			if words[1] == 1 {
				w[5] = 1
			} else {
				w[5] = d[5]
			}
			if words[1] == 1 {
				w[3] = i
			} else {
				w[3] = 0
			}
			w[6], w[7] = d[6], d[7]
			w[8], w[9] = d[8], d[9]
			if words[1] == 1 {
				w[10] = d[10]
			} else {
				w[10] = d[10] - i
			}
			if words[1] == 1 {
				w[17] = d[17]
			} else {
				w[17] = 255 / (i + 1)
			}
			if words[1] == 1 {
				w[18] = math.Float32bits(float32(words[4]) / 1000.0)
				offset := objectEffectWave(&words, i, d[4]) + d[4]/2
				w[6] = d[6] + offset
				w[8] = d[8] + offset
				w[9] = d[9] + i
			} else {
				offset := words[5] * i
				if negative {
					w[8] = d[8] - offset
				} else {
					w[8] = d[8] + offset
				}
			}
			return &sceneObject{Children: make(map[uint16]*sceneObject), Shown: true, Draw: nd, LogicalSize: logicalSize}
		}
		e.Children = append(e.Children, child(false))
		if words[1] == 16 && i != 0 {
			e.Children = append(e.Children, child(true))
		}
	}
	return e, nil
}

// advance 对应 ObjectEffect::advance：行波模式下按父 draw 重算每行偏移。
func (e *objectEffect) advance(delta uint32, draw *drawState) {
	if e.Words[1] != 1 || draw == nil {
		return
	}
	e.Words[10] += delta
	d := draw.Words
	n := len(e.Children) - e.activeStart
	if n < 0 || int(d[5]) < n {
		n = int(d[5])
	}
	for row := 0; row < n; row++ {
		offset := objectEffectWave(&e.Words, uint32(row), d[4])
		child := e.Children[e.activeStart+row]
		if child == nil || child.Draw == nil {
			continue
		}
		w := &child.Draw.Words
		w[6] = d[6] + d[4]/2 + offset
		w[8] = d[8] + d[4]/2 + offset
		w[9] = d[9] + uint32(row)
		w[10] = d[10]
		w[17] = d[17]
	}
}

// validateLive 对应 ObjectEffect::validate_live。
func (e *objectEffect) validateLive(draw *drawState) error {
	if e.Words[1] == 1 && draw != nil && int(draw.Words[5]) > len(e.Children)-e.activeStart {
		return sceneErrString("row wave source height exceeds its allocated child table")
	}
	return nil
}

// appendPrevious 对应 ObjectEffect::append_previous：旧特效子表接在新表前面，
// activeStart 指向新表起点（旧子对象只画不更新）。
func (e *objectEffect) appendPrevious(previous *objectEffect) error {
	if previous == nil {
		return nil
	}
	if len(previous.Children)+len(e.Children) > 16384 {
		return sceneErrString("repeated object effects exceed the independent child budget")
	}
	e.activeStart = len(previous.Children)
	children := make([]*sceneObject, 0, len(previous.Children)+len(e.Children))
	children = append(children, previous.Children...)
	e.Children = append(children, e.Children...)
	return nil
}

// sceneErrString 是内部错误构造的小工具（不引入 errors 包的依赖布局）。
type sceneErrString string

func (e sceneErrString) Error() string { return string(e) }

// ---------------- 图像替换（change.rs） ----------------

// imageChange 对应 Rust ImageChange：保留旧对象与"共同不透明区"对象做交叉淡变。
// Rust 还维护不透明公共区的加速，软件合成直接按像素 alpha 判断，效果一致。
type imageChange struct {
	Prev     *sceneObject
	Common   *sceneObject
	Duration uint32
	Elapsed  uint32
}

// ---------------- 全屏淡变（fade.rs） ----------------

type fadeState struct {
	Direction uint32 // 0 渐入覆盖（加深），1 渐出
	Color     uint32 // 0x00RRGGBB
	Duration  uint32
	Order     int32
	Elapsed   uint32
	Finished  bool
	Opacity   int32 // 0..255 覆盖不透明度
}

// finish 对应 Fade::finish：返回是否应释放覆盖对象（方向 1）。
func (f *fadeState) finish() bool {
	if f.Direction == 0 {
		f.Opacity = 255
	} else {
		f.Opacity = 0
	}
	f.Finished = true
	return f.Direction == 1
}

// advance 对应 0x140051010：无符号回绕运算，返回是否应释放。
func (f *fadeState) advance(delta uint32) bool {
	if f.Finished {
		return false
	}
	f.Elapsed += delta
	if f.Elapsed >= f.Duration {
		return f.finish()
	}
	f.setOpacity()
	return false
}

// setOpacity 对应 Fade::set_opacity：255*wrapping elapsed/duration，方向 1 取反。
func (f *fadeState) setOpacity() {
	if f.Duration == 0 {
		return
	}
	v := 255 * f.Elapsed / f.Duration
	if f.Direction != 0 {
		v = 255 - v
	}
	o := int32(v)
	if o > 255 {
		o = 255
	}
	f.Opacity = o
}

// remaining 对应 Fade::remaining：未完成时饱和减法，完成返回 u32::MAX。
func (f *fadeState) remaining() uint32 {
	if f.Finished {
		return ^uint32(0)
	}
	if f.Elapsed >= f.Duration {
		return 0
	}
	return f.Duration - f.Elapsed
}

// ---------------- 地震/条纹/遮罩状态的公共字段 ----------------

// quakeState 对应 Rust Quake 的可观察字段；推进与偏移算法见 scene_quake.go。
type quakeState struct {
	Mode      uint32
	Amplitude int32
	Period    uint32
	Count     uint32
	Paused    bool
	Elapsed   uint32
	Steps     uint32
	Offset    [2]int32
}

// stripState 对应 Rust StripWipe。remaining/active 是分派层（dispatch_scene.go）
// 建对象的兼容字段：只带这两个字段时按倒计时退化；完整字段由 stripWipeNew 建立。
type stripState struct {
	Mode     uint32
	Color    uint32
	Size     uint32
	Layer    uint32
	Screen   [2]uint32
	Duration uint32
	Elapsed  uint32
	Finished bool
	Object   *sceneObject
	Strips   []*stripEntry

	remaining uint32
	active    bool
}

// stripEntry 对应 Rust Strip：一个纯色矩形及其附加对象。
type stripEntry struct {
	ID     uint32
	Base   [2]uint32
	Full   [2]uint32
	Object *sceneObject
}

// maskState 对应 Rust MaskTransition 的可观察字段；算法见 scene_mask.go。
// remaining/active 是分派层建对象的兼容字段（见 stripState 说明）。
type maskState struct {
	Put     bool
	Slot    uint8
	Ramp    uint32
	Width   uint32
	Elapsed uint32
	Mask    *format.Image
	Name    []byte

	remaining uint32
	active    bool
}

// cameraState 保存相机命令写入的词与浮点量；投影在 2D 路径不使用。
type cameraState struct {
	words [40]uint32
	// 以浮点存放的常用量（几何/位置/角度），键号与 Rust camera words 的 float 槽对应关系见 dispatch_camera。
	floats [20]float32
	moving bool
}

// sceneState 对应 Rust SceneHost 的状态部分（不含宿主设备）。
type sceneState struct {
	Objects    map[uint8]*sceneObject
	ClearColor uint32
	ClearDepth bool
	Fade       *fadeState
	Quake      *quakeState
	Strip      *stripState
	Mask       *maskState
	SecondMask *maskState
	Cameras    [2]cameraState
	// CVNS 幕布（0x4xx backdrop）：填充色与矩形填充（简化为清屏色/全屏填充记录）。
	BackdropColor  uint32
	BackdropDirty  bool
	LayerFadeAlpha int32 // -1 无，0..255 覆盖 alpha
	LayerFadeColor uint32
	CvnsFill       *fillRect
}

type fillRect struct {
	X, Y, W, H int32
	Color      uint32
}

func newSceneState() *sceneState {
	return &sceneState{Objects: make(map[uint8]*sceneObject), LayerFadeAlpha: -1, Cameras: [2]cameraState{camDefaultCamera(), camDefaultCamera()}}
}

// ---------------- 子对象表容量（child_slots.rs） ----------------

// childSlots 对应 Rust ChildSlots：不同引擎构建的子对象表容量。
type childSlots uint16

const (
	childSlots256  childSlots = 256
	childSlots512  childSlots = 512
	childSlots768  childSlots = 768
	childSlots1024 childSlots = 1024
)

func (c childSlots) count() uint16 { return uint16(c) }

// Child slot limits are selected by executable build, independently of the save layout.
func (s *Session) childSlotLimit() int32 {
	if s.profile == nil {
		return 768
	}
	build, _ := s.profile.InspectedBuild()
	switch build {
	case InspectedCmvs20070119, InspectedCmvs20071117, InspectedCmvs20080903,
		InspectedCmvs20090815, InspectedCmvs20100314, InspectedCmvs20101211:
		return 256
	case InspectedCmvs20120309:
		return 512
	case InspectedCmvs20190305, InspectedCmvs20190405, InspectedCmvs20211006, InspectedCmvs20221105:
		return 1024
	}
	return 768
}

// object 按槽取对象（槽位按 u8）。
func (sc *sceneState) object(slot uint32) *sceneObject {
	if slot > 255 {
		return nil
	}
	return sc.Objects[uint8(slot)]
}

// Object 是 object 的导出别名：分派/按钮等跨文件代码按 Rust 的公开名调用。
func (sc *sceneState) Object(slot uint32) *sceneObject { return sc.object(slot) }

// target 取对象或它的子对象：child<0 表示对象自身。
func (o *sceneObject) target(child, limit int32) *sceneObject {
	if child < 0 {
		return o
	}
	if child >= limit {
		return nil
	}
	return o.Children[uint16(child)]
}

// ---------------- 每帧推进（Rust advance_frame 的顺序） ----------------

// advanceFrame 对应 SceneHost::advance_frame：先推进对象（含轨道/动画/替换/特效），
// 删除销毁对象；再推进淡变、条纹、遮罩、地震。顺序与 Rust 一致，因为等待命令
// 依赖这些状态在同一帧内先推进后查询。
func (sc *sceneState) advanceFrame(delta uint32) bool {
	// Finished coverage can stay in the scene until a script clears it.
	// Only advancing transitions, or changed visual parameters, need a new frame.
	changed := sc.Strip != nil && !sc.Strip.Finished || sc.Mask != nil || sc.SecondMask != nil
	for slot, obj := range sc.Objects {
		changed = advanceObject(obj, delta) || changed
		if obj.Dispose {
			delete(sc.Objects, slot)
			changed = true
		}
	}
	if fade := sc.Fade; fade != nil {
		opacity := fade.Opacity
		if fade.advance(delta) {
			sc.Fade = nil
		}
		changed = changed || opacity != fade.Opacity
	}
	if sc.Strip != nil {
		if stripAdvance(sc.Strip, delta) {
			sc.Strip = nil
		}
	}
	if sc.Mask != nil {
		if maskAdvance(sc.Mask, delta) {
			maskFinish(sc, sc.Mask)
			sc.Mask = nil
		}
	}
	if sc.SecondMask != nil && maskAdvance(sc.SecondMask, delta) {
		maskFinish(sc, sc.SecondMask)
		sc.SecondMask = nil
	}
	if quake := sc.Quake; quake != nil {
		offset := quake.Offset
		if quakeAdvance(quake, delta) {
			sc.Quake = nil
			changed = changed || offset != [2]int32{}
		} else {
			changed = changed || offset != quake.Offset
		}
	}
	return changed
}

// advanceObject 对应 SceneObject::advance_effects：
// scale、rotation、opacity、帧动画、position、world 依次推进，结束的轨道被释放，
// next=-2 时标记对象销毁；随后（仅当 flags 最高位已置）递归子对象并删除销毁项；
// 最后推进图像替换与对象特效。
func advanceObject(o *sceneObject, delta uint32) bool {
	if o == nil {
		return false
	}
	var changed bool
	if d := o.Draw; d != nil {
		before := d.Words
		if tr := d.scaleTrack; tr != nil {
			if end, done := motionAdvanceScale(tr, delta, &d.Words); done {
				d.scaleTrack = nil
				if end == -2 {
					o.Dispose = true
				}
			}
		}
		if tr := d.rotTrack; tr != nil {
			if end, done := motionAdvanceRotation(tr, delta, &d.Words); done {
				d.rotTrack = nil
				if end == -2 {
					o.Dispose = true
				}
			}
		}
		if tr := d.opacityTrack; tr != nil {
			if end, done := motionAdvanceOpacity(tr, delta, &d.Words); done {
				d.opacityTrack = nil
				if end == -2 {
					o.Dispose = true
				}
			}
		}
		if a := d.frameAnim; a != nil {
			if end, done := motionAnimationAdvance(a, delta, &d.Words); done {
				d.frameAnim = nil
				if end == -2 {
					o.Dispose = true
				}
			}
		}
		if tr := d.posTrack; tr != nil {
			if end, done := motionAdvancePosition(tr, delta, &d.Words); done {
				d.posTrack = nil
				if end == -2 {
					o.Dispose = true
				}
			}
		}
		if tr := d.worldTrack; tr != nil {
			if end, done := motionAdvanceWorld(tr, delta, &d.Words); done {
				d.worldTrack = nil
				if end == -2 {
					o.Dispose = true
				}
			}
		}
		changed = before != d.Words
	}
	if int32(o.Flags) < 0 {
		for id, ch := range o.Children {
			changed = advanceObject(ch, delta) || changed
			if ch.Dispose {
				delete(o.Children, id)
				changed = true
			}
		}
	}
	if o.Change != nil {
		o.advanceChange(delta)
		changed = true
	}
	if o.SpecialEffect != nil && o.SpecialEffect.Words[0] != 0 && o.Draw != nil {
		o.SpecialEffect.advance(delta, o.Draw)
		changed = true
	}
	return changed
}

// applyTrack 兼容旧路径的轨道应用器（新推进入口用 scene_motion.go 的专用函数）。
func applyTrack(t *scalarTrack, delta uint32, apply func([]uint32), floatVals bool) {
	if t == nil {
		return
	}
	t.advance(delta)
	vals := t.currentValues()
	if floatVals {
		vals = floatInterpolate(t, vals)
	}
	apply(vals)
}

// floatInterpolate 对浮点位轨道做真正的浮点线性插值（currentValues 的整数线性对 bits 是错的）。
func floatInterpolate(t *scalarTrack, _ []uint32) []uint32 {
	if t == nil {
		return nil
	}
	k, ok := t.key()
	if !t.playing || !ok {
		if ok {
			return k.Values
		}
		return t.Base
	}
	if k.Duration == 0 || k.Mode == 0 {
		return k.Values
	}
	nk, ok := t.Keys[int(k.Next)]
	if !ok || k.Next < 0 {
		return k.Values
	}
	ratio := float64(t.elapsed) / float64(k.Duration)
	if ratio > 1 {
		ratio = 1
	}
	out := make([]uint32, len(k.Values))
	for i, v := range k.Values {
		var nv uint32
		if i < len(nk.Values) {
			nv = nk.Values[i]
		} else {
			nv = v
		}
		fv := float64(math.Float32frombits(v))
		fn := float64(math.Float32frombits(nv))
		out[i] = math.Float32bits(float32(fv + (fn-fv)*ratio))
	}
	return out
}

// ---------------- 合成 ----------------

// drawItem 是一个待绘制的队列项。children 是 attached 子对象（父对象 flags bit1），
// 紧随父项绘制；独立子对象作为单独条目参与全局排序。
type drawItem struct {
	obj      *sceneObject
	parent   *sceneObject
	layer    int32
	seq      int
	ui       bool
	fade     bool
	children []drawItem
}

// composeFrameLocked 合成一帧 RGBA 位图。顺序对应 Rust prepare_scene + 渲染：
// 清屏、CVNS 幕布/填充、对象队列（按层级降序稳定排序）、全屏层淡变与淡变覆盖。
func (s *Session) composeFrameLocked(dst []byte) {
	w, h := s.screenW, s.screenH
	if w <= 0 || h <= 0 {
		return
	}
	if movie := s.nativeMovie; movie != nil {
		clear(dst[:w*h*4])
		frame := movie.pixels
		blit(dst, w, h, frame, 0, 0, int32(frame.W), int32(frame.H), 0, 0, int32(w), int32(h), 255, 0)
		return
	}
	if s.family == format.SaveFamilyCVNS {
		cv := s.cvnsScene()
		cvnsSceneRenderInto(dst[:w*h*4], cv, cv.BackdropEnabled, cv.ClearColor, cv.LayerFadeAlpha, w, h)
	} else {
		// 清屏色为 0x00RRGGBB，恒不透明（Rust 的 clear 语义，alpha 通道被强制全满）。
		cr := byte((s.scene.ClearColor >> 16) & 0xff)
		cg := byte((s.scene.ClearColor >> 8) & 0xff)
		cb := byte(s.scene.ClearColor & 0xff)
		copy(dst, []byte{cr, cg, cb, 255})
		for filled := 4; filled < w*h*4; filled *= 2 {
			copy(dst[filled:w*h*4], dst[:filled])
		}
		if s.scene.CvnsFill != nil {
			fr := s.scene.CvnsFill
			fillRectRGBA(dst, w, h, fr.X, fr.Y, fr.W, fr.H, fr.Color)
		}
	}
	// 普通对象项与窗口项在 Rust 里同属一个队列一起排序；这里合并后按层级降序
	// 稳定排序（相同层级保持插入顺序：槽位升序、窗口在场景之后）。
	var effects effDrawSink
	items := s.collectDrawItemsLocked(&effects)
	witems := s.message.windowDrawItemsLocked()
	if s.family == format.SaveFamilyCVNS {
		seq := len(items)
		for _, obj := range s.cvnsMessages.visibleObjects() {
			collectObject(obj, 0, &seq, &witems)
		}
	}
	for i := range witems {
		quakeMarkUIItem(&witems[i])
	}
	items = append(items, witems...)
	// 淡变覆盖也作为一个队列项按 order 参与排序（Rust 0x140015da0 把它排在普通槽位之后）。
	if s.scene.Fade != nil && s.scene.Fade.Opacity > 0 {
		items = append(items, drawItem{layer: s.scene.Fade.Order, seq: 1 << 30, fade: true})
	}
	var projected [2][]drawItem
	ordinary := items[:0]
	for _, it := range items {
		if it.obj == nil || it.obj.Draw == nil || (it.obj.Draw.Words[0] != 2 && it.obj.Draw.Words[0] != 3) {
			ordinary = append(ordinary, it)
			continue
		}
		index := it.obj.Draw.Words[0] - 2
		projected[index] = append(projected[index], it)
	}
	for index, queue := range projected {
		cam := &s.scene.Cameras[index]
		depth := func(it drawItem) float32 {
			d := it.obj.Draw
			if it.parent != nil && it.parent.Draw != nil && it.obj.Flags&1 != 0 {
				d = it.parent.Draw
			}
			return camQueueKey(cam, math.Float32frombits(d.Words[13]), math.Float32frombits(d.DepthBias))
		}
		sort.SliceStable(queue, func(i, j int) bool { return depth(queue[i]) > depth(queue[j]) })
		for _, it := range queue {
			qx, qy := quakeItemOffset(s.scene.Quake, it)
			s.drawObjectLocked(dst, w, h, it, qx, qy)
			for _, child := range sceneSortItems(it.children) {
				qx, qy := quakeItemOffset(s.scene.Quake, child)
				s.drawObjectLocked(dst, w, h, child, qx, qy)
			}
		}
	}
	s.drawWorldEffects(dst, w, h, &effects)
	for _, it := range sceneSortItems(ordinary) {
		if it.fade {
			o := clampInt(int(s.scene.Fade.Opacity), 0, 255)
			if o > 0 {
				blendSolid(dst, w, h, s.scene.Fade.Color, o)
			}
			continue
		}
		qx, qy := quakeItemOffset(s.scene.Quake, it)
		s.drawObjectLocked(dst, w, h, it, qx, qy)
		for _, ch := range sceneSortItems(it.children) {
			cqx, cqy := quakeItemOffset(s.scene.Quake, ch)
			s.drawObjectLocked(dst, w, h, ch, cqx, cqy)
		}
	}
	if s.scene.LayerFadeAlpha >= 0 {
		a := clampInt(int(s.scene.LayerFadeAlpha), 0, 255)
		if a > 0 {
			blendSolid(dst, w, h, s.scene.LayerFadeColor, a)
		}
	}
}

// quakeItemOffset 取某一队列项的地震偏移。Rust 只对 flags bit 0x100 的对象应用；
// 顶层对象的子对象继承父 flags。窗口/文本项走 UI 通道（ui=true）。
func quakeItemOffset(q *quakeState, it drawItem) (int32, int32) {
	if q == nil {
		return 0, 0
	}
	flags := uint32(0)
	if it.obj != nil {
		flags = it.obj.Flags
	}
	if it.parent != nil {
		flags = it.parent.Flags
	}
	if flags&0x100 == 0 {
		return 0, 0
	}
	off := quakeOffset(q, it.ui)
	return off[0], off[1]
}

// quakeMarkUIItem 把窗口/文字队列项及其子项标为 UI 通道（地震 mode 低 4 位 2）。
func quakeMarkUIItem(it *drawItem) {
	it.ui = true
	for i := range it.children {
		quakeMarkUIItem(&it.children[i])
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func fillRectRGBA(dst []byte, w, h int, x, y, rw, rh int32, color uint32) {
	r := byte((color >> 16) & 0xff)
	g := byte((color >> 8) & 0xff)
	b := byte(color & 0xff)
	for yy := y; yy < y+rh; yy++ {
		if yy < 0 || yy >= int32(h) {
			continue
		}
		for xx := x; xx < x+rw; xx++ {
			if xx < 0 || xx >= int32(w) {
				continue
			}
			i := (int(yy)*w + int(xx)) * 4
			dst[i], dst[i+1], dst[i+2], dst[i+3] = r, g, b, 255
		}
	}
}

func blendSolid(dst []byte, w, h int, color uint32, alpha int) {
	pixels := dst[:w*h*4]
	if alpha <= 0 || len(pixels) == 0 {
		return
	}
	r, g, b := byte(color>>16), byte(color>>8), byte(color)
	if alpha >= 255 {
		copy(pixels, []byte{r, g, b, 255})
		for filled := 4; filled < len(pixels); filled *= 2 {
			copy(pixels[filled:], pixels[:filled])
		}
		return
	}
	// The same rounded RGB blend applies to every pixel of a fade layer.
	// A table per channel avoids three multiplies and divisions per pixel.
	var red, green, blue [256]byte
	inverse := 255 - alpha
	for i := range red {
		base := i*inverse + 127
		red[i] = byte((base + int(r)*alpha) / 255)
		green[i] = byte((base + int(g)*alpha) / 255)
		blue[i] = byte((base + int(b)*alpha) / 255)
	}
	for len(pixels) >= 4 {
		pixels[0], pixels[1], pixels[2] = red[pixels[0]], green[pixels[1]], blue[pixels[2]]
		pixels = pixels[4:]
	}
}

// quakeOffsetLocked 兼容旧入口：场景对象通道的当前地震偏移。
func (s *Session) quakeOffsetLocked() (int32, int32) {
	off := quakeOffset(s.scene.Quake, false)
	return off[0], off[1]
}

// collectDrawItemsLocked 收集场景对象队列（槽位升序，对应 Rust BTreeMap 遍历）。
// 每个条目内部已按 Rust 的 collect 规则展开：特效激活时只画独立子表；
// 有图像替换时先 common 再 previous；attached 子对象挂到父条目，独立子对象单列。
func (s *Session) collectDrawItemsLocked(effects *effDrawSink) []drawItem {
	var items []drawItem
	seq := 0
	for slot := 0; slot < 256; slot++ {
		o, ok := s.scene.Objects[uint8(slot)]
		if !ok {
			continue
		}
		collectObject(o, slot, &seq, &items)
	}
	// 附加条纹排在普通槽位之后（0x140015da0）。
	items = append(items, stripQueue(s.scene.Strip, &seq)...)
	if s.effects != nil {
		effects.seq = seq
		s.effects.appendDraw(effects)
		items = append(items, effects.Objects...)
	}
	return items
}

// collectObject 递归收集一个对象及其队列项。签名保持被 message.go 引用。
func collectObject(o *sceneObject, slot int, seq *int, items *[]drawItem) {
	sceneCollectObject(o, slot, nil, seq, items)
}

func sceneCollectObject(o *sceneObject, slot int, parent *sceneObject, seq *int, items *[]drawItem) {
	if o == nil || !o.Shown {
		return
	}
	*seq++
	if o.SpecialEffect != nil && o.SpecialEffect.Words[0] != 0 {
		// 激活的特效只排队它的独立子表（0x14003de80），父对象本身不画。
		for _, child := range o.SpecialEffect.Children {
			sceneCollectObject(child, slot, o, seq, items)
		}
		return
	}
	if o.Change != nil {
		if o.Change.Common != nil {
			sceneCollectObject(o.Change.Common, slot, nil, seq, items)
		}
		if o.Change.Prev != nil {
			sceneCollectObject(o.Change.Prev, slot, nil, seq, items)
		}
	}
	entry := drawItem{obj: o, parent: parent, seq: *seq}
	if o.Draw != nil {
		entry.layer = int32(o.Draw.Words[10])
	}
	var independent []drawItem
	if o.Draw != nil {
		// Rust 只在这条队列项的 flags bit31（0x2022 建过子对象）时遍历子槽。
		// 窗口对象的 Go 创建路径（dispatch_text）没有置该位，为保证窗口子对象
		// 仍可见，收集时只要有 draw state 就遍历；场景对象建子时都会置位，
		// 因此对场景行为与原版一致。子对象按编号升序（BTreeMap）。
		ids := make([]int, 0, len(o.Children))
		for id := range o.Children {
			ids = append(ids, int(id))
		}
		sort.Ints(ids)
		for _, id := range ids {
			child := o.Children[uint16(id)]
			if child == nil || !child.Shown || child.Draw == nil {
				continue
			}
			// 子对象坐标模式必须与父一致；层级为负的条目被丢弃。
			if child.Draw.Words[0] != o.Draw.Words[0] {
				continue
			}
			if sceneOrder(child.Draw.Words) < 0 {
				continue
			}
			ci := drawItem{obj: child, parent: o, layer: int32(child.Draw.Words[10]), seq: *seq}
			if child.Flags&2 != 0 {
				entry.children = append(entry.children, ci)
			} else {
				independent = append(independent, ci)
			}
		}
	}
	// Rust 先压入父条目，再追加独立子条目：相同层级时父在前。
	*items = append(*items, entry)
	*items = append(*items, independent...)
}

// sceneOrder 对应 Rust order()：层级词按 i32 转 f32，作为队列键。
func sceneOrder(words [22]uint32) float32 {
	return float32(int32(words[10]))
}

// sceneSortItems 按 Rust 0x14003ddd0 的语义稳定排序：order 大的先入队（画在下面），
// 相同 order 保持插入顺序。
func sceneSortItems(items []drawItem) []drawItem {
	if len(items) > 1 {
		sort.SliceStable(items, func(i, j int) bool {
			return sceneOrderWord(items[i]) > sceneOrderWord(items[j])
		})
	}
	return items
}

func sceneOrderWord(it drawItem) float32 {
	if it.obj != nil && it.obj.Draw != nil {
		return sceneOrder(it.obj.Draw.Words)
	}
	return float32(it.layer)
}

// drawObjectLocked 把一个对象画进帧。坐标轴与原版一致：位置是枢轴落点，原点
// 是枢轴在源图上的位置。坐标模式 2/3（投影）在 2D 路径按屏幕坐标退化。
func (s *Session) drawObjectLocked(dst []byte, w, h int, it drawItem, qx, qy int32) {
	o := it.obj
	if o == nil || !o.Shown || o.Draw == nil {
		return
	}
	d := o.Draw
	if d.Words[0] == 2 || d.Words[0] == 3 {
		layer, err := srProjectedLayer(s.scene, &s.scene.Cameras, o, d, it.parent)
		if err == nil && layer != nil {
			shifted := srShifted(*layer, [2]int64{int64(qx), int64(qy)})
			srDraw(dst, uint32(w), uint32(h), &shifted)
		}
		return
	}
	if s.family == format.SaveFamilyCMVS && s.drawCMVSLayer(dst, w, h, it, qx, qy) {
		return
	}
	pos, ok := d.screenOffset()
	if !ok {
		return
	}
	posX, posY := pos[0]+qx, pos[1]+qy

	// 不透明度与替换淡变因子按 Rust 的 (words[17] * words[21]) as i32 >> 8 组合。
	alpha := int32(d.Words[17]*d.Words[21]) >> 8
	scaleX := math.Float32frombits(d.Words[18])
	scaleY := math.Float32frombits(d.Words[19])
	if it.parent == nil && o.Image != nil {
		for _, m := range [2]*maskState{s.scene.Mask, s.scene.SecondMask} {
			if m == nil || m.Mask == nil || s.scene.Objects[m.Slot] != o {
				continue
			}
			mask := &srMaskTransition{Put: m.Put, Slot: m.Slot, Ramp: m.Ramp, Width: m.Width, Elapsed: m.Elapsed, Mask: m.Mask}
			if layer, err := srImageLayer(o.Image, &d.Words, [2]int64{int64(posX), int64(posY)}, int64(alpha), mask, nil, 1); err == nil {
				if layer != nil {
					srDraw(dst, uint32(w), uint32(h), layer)
				}
				return
			}
		}
	}
	parent := it.parent
	if parent != nil && parent.Draw != nil && o.Flags&1 != 0 {
		pw := &parent.Draw.Words
		po, co := int32(pw[17]), int32(d.Words[17])
		if po >= 0 && co >= 0 {
			mixed := int32(uint32(co*po/255) * pw[21] * d.Words[21] >> 16)
			alpha = mixed
		}
		posX = int32(float32(d.Words[8])*math.Float32frombits(pw[18])+float32(int32(pw[8]))) + qx
		posY = int32(float32(d.Words[9])*math.Float32frombits(pw[18])+float32(int32(pw[9]))) + qy
		scaleX *= math.Float32frombits(pw[18])
		scaleY *= math.Float32frombits(pw[19])
	}
	if alpha <= 0 {
		return
	}
	if !(scaleX > 0) || !(scaleY > 0) ||
		math.IsInf(float64(scaleX), 0) || math.IsInf(float64(scaleY), 0) ||
		math.IsNaN(float64(scaleX)) || math.IsNaN(float64(scaleY)) {
		return
	}

	// 源矩形/原点是带符号 16 位（Rust 用 words[i] as i16）。
	srcX := int32(int16(d.Words[2]))
	srcY := int32(int16(d.Words[3]))
	srcW := int32(int16(d.Words[4]))
	srcH := int32(int16(d.Words[5]))
	originX := int32(int16(d.Words[6]))
	originY := int32(int16(d.Words[7]))
	if srcW <= 0 || srcH <= 0 {
		return
	}

	img := o.Image
	if img == nil && parent != nil && d.Words[14]&0xff000000 == 0 {
		img = parent.Image
	}
	blend := d.Words[1]
	rotHundredths := int32(d.Words[20])

	if img != nil {
		if rotHundredths != 0 {
			blitRotated(dst, w, h, img, srcX, srcY, srcW, srcH, posX, posY, originX, originY,
				float64(scaleX), float64(scaleY), rotHundredths, int(alpha), blend)
			return
		}
		dstX := posX - int32(float64(originX)*float64(scaleX))
		dstY := posY - int32(float64(originY)*float64(scaleY))
		destW := int32(float64(srcW) * float64(scaleX))
		destH := int32(float64(srcH) * float64(scaleY))
		blit(dst, w, h, img, srcX, srcY, srcW, srcH, dstX, dstY, destW, destH, int(alpha), blend)
		return
	}
	// 无图的填充矩形：颜色在 words[14] 的低 24 位。Rust 只验证了未缩放/未旋转的实心矩形。
	if scaleX != 1 || scaleY != 1 || rotHundredths != 0 {
		return
	}
	dstX := posX - originX
	dstY := posY - originY
	a := int(alpha)
	if a > 255 {
		a = 255
	}
	fillRectAlpha(dst, w, h, dstX, dstY, srcW, srcH, d.Words[14]&0x00ffffff, a)
}

// Reuse the reference renderer's layer rules inside the live queue, which also
// carries movie, effect, replacement and window objects.
func (s *Session) drawCMVSLayer(dst []byte, w, h int, it drawItem, qx, qy int32) bool {
	o, parent := it.obj, it.parent
	d := o.Draw
	offset, ok := d.screenOffset()
	if !ok {
		return true
	}
	width, height := uint32(w), uint32(h)
	var layer *srLayer
	var err error
	if parent != nil && parent.Draw != nil {
		parentScale, _ := srLogicalScreenScale(width, parent, 1, false)
		scale, _ := srLogicalScreenScale(width, o, parentScale, true)
		layer, err = srChildLayer(parent, &parent.Draw.Words, o, &d.Words, scale)
	} else {
		scale, _ := srLogicalScreenScale(width, o, 1, false)
		position := [2]int64{int64(offset[0]), int64(offset[1])}
		alpha := int64(int32(d.Words[17]*d.Words[21]) >> 8)
		if o.Image != nil {
			var mask *srMaskTransition
			for _, active := range [2]*maskState{s.scene.Mask, s.scene.SecondMask} {
				if active != nil && active.Mask != nil && s.scene.Objects[active.Slot] == o {
					mask = &srMaskTransition{Put: active.Put, Slot: active.Slot, Ramp: active.Ramp,
						Width: active.Width, Elapsed: active.Elapsed, Mask: active.Mask}
					break
				}
			}
			layer, err = srImageLayer(o.Image, &d.Words, position, alpha, mask, nil, scale)
		} else {
			layer, err = srSolidLayer(&d.Words, position, alpha, scale)
		}
	}
	if err != nil {
		// Preserve the existing behavior for layer combinations the reference
		// rasterizer rejects, such as a rotated transition mask.
		return false
	}
	if layer == nil {
		return true
	}
	render := srTextureOperation(*layer, d.TextureSubtract != 0)
	render, _ = srScreenMask(render, o, parent)
	render = srShifted(render, [2]int64{int64(qx), int64(qy)})
	srDraw(dst, width, height, &render)
	return true
}

func fillRectAlpha(dst []byte, w, h int, x, y, rw, rh int32, color uint32, alpha int) {
	if alpha <= 0 {
		return
	}
	r := int((color >> 16) & 0xff)
	g := int((color >> 8) & 0xff)
	b := int(color & 0xff)
	for yy := y; yy < y+rh; yy++ {
		if yy < 0 || yy >= int32(h) {
			continue
		}
		for xx := x; xx < x+rw; xx++ {
			if xx < 0 || xx >= int32(w) {
				continue
			}
			i := (int(yy)*w + int(xx)) * 4
			if alpha >= 255 {
				dst[i], dst[i+1], dst[i+2], dst[i+3] = byte(r), byte(g), byte(b), 255
			} else {
				inv := 255 - alpha
				dst[i+0] = byte((int(dst[i+0])*inv + r*alpha) / 255)
				dst[i+1] = byte((int(dst[i+1])*inv + g*alpha) / 255)
				dst[i+2] = byte((int(dst[i+2])*inv + b*alpha) / 255)
			}
		}
	}
}

// blit 轴对齐缩放贴图（最近邻足够：游戏图基本为整数倍，GPU 端有线性过滤）。
// blend：0 不透明覆盖、1 alpha、2 加性。alphaScale 为 0..255。
func blit(dst []byte, w, h int, img *format.Image, srcX, srcY, srcW, srcH, dstX, dstY, destW, destH int32, alphaScale int, blend uint32) {
	if img == nil || srcW <= 0 || srcH <= 0 || destW <= 0 || destH <= 0 {
		return
	}
	x0 := max32(dstX, 0)
	y0 := max32(dstY, 0)
	x1 := min32(dstX+destW, int32(w))
	y1 := min32(dstY+destH, int32(h))
	if x0 >= x1 || y0 >= y1 {
		return
	}
	for yy := y0; yy < y1; yy++ {
		sy := srcY + (yy-dstY)*srcH/destH
		if sy < 0 || sy >= int32(img.H) {
			continue
		}
		for xx := x0; xx < x1; xx++ {
			sx := srcX + (xx-dstX)*srcW/destW
			if sx < 0 || sx >= int32(img.W) {
				continue
			}
			si := (int(sy)*img.W + int(sx)) * 4
			di := (int(yy)*w + int(xx)) * 4
			sa := int(img.RGBA[si+3]) * alphaScale / 255
			if blend == 0 {
				sa = alphaScale
			}
			if sa <= 0 {
				continue
			}
			if blend == 2 {
				// 加性混合：源色按 alpha 缩放后加到目标上并饱和。
				dst[di+0] = sat8(int(dst[di+0]) + int(img.RGBA[si+0])*sa/255)
				dst[di+1] = sat8(int(dst[di+1]) + int(img.RGBA[si+1])*sa/255)
				dst[di+2] = sat8(int(dst[di+2]) + int(img.RGBA[si+2])*sa/255)
				continue
			}
			if sa >= 255 {
				dst[di+0], dst[di+1], dst[di+2], dst[di+3] = img.RGBA[si+0], img.RGBA[si+1], img.RGBA[si+2], 255
			} else {
				inv := 255 - sa
				dst[di+0] = byte((int(img.RGBA[si+0])*sa + int(dst[di+0])*inv) / 255)
				dst[di+1] = byte((int(img.RGBA[si+1])*sa + int(dst[di+1])*inv) / 255)
				dst[di+2] = byte((int(img.RGBA[si+2])*sa + int(dst[di+2])*inv) / 255)
			}
		}
	}
}

func sat8(v int) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}

func max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func min32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

// blitRotated 逆映射旋转贴图。旋转公式照 Rust 0x140022500：
// θ = (360 − degrees)·π/180，正向 x' = sin·y + cos·x，y' = cos·y − x·sin；
// 采样用其转置逆变换。局部角点先按百分之一像素截断，再取包围盒。
func blitRotated(dst []byte, w, h int, img *format.Image, srcX, srcY, srcW, srcH, posX, posY, originX, originY int32, scaleX, scaleY float64, rotCenti int32, alphaScale int, blend uint32) {
	if img == nil || srcW <= 0 || srcH <= 0 || scaleX == 0 || scaleY == 0 {
		return
	}
	degrees := float64(rotCenti) / 100.0
	theta := (360.0 - degrees) * 0.017453292
	sinT, cosT := math.Sin(theta), math.Cos(theta)
	hundredths := func(v float64) float64 {
		t := int32(0)
		x := v * 100
		if math.IsNaN(x) || x < -2147483648.0 || x >= 2147483648.0 {
			t = math.MinInt32
		} else {
			t = int32(x)
		}
		return float64(t) / 100
	}
	left := -float64(originX) * scaleX
	right := float64(srcW-originX) * scaleX
	top := -float64(originY) * scaleY
	bottom := float64(srcH-originY) * scaleY
	corners := [4][2]float64{{left, top}, {right, top}, {left, bottom}, {right, bottom}}
	minX, minY := math.MaxFloat64, math.MaxFloat64
	maxX, maxY := -math.MaxFloat64, -math.MaxFloat64
	for _, c := range corners {
		rx := float64(posX) + hundredths(sinT*c[1]+cosT*c[0])
		ry := float64(posY) + hundredths(cosT*c[1]-c[0]*sinT)
		minX, minY = math.Min(minX, rx), math.Min(minY, ry)
		maxX, maxY = math.Max(maxX, rx), math.Max(maxY, ry)
	}
	x0 := clampInt(int(math.Floor(minX)), 0, w)
	x1 := clampInt(int(math.Ceil(maxX)), 0, w)
	y0 := clampInt(int(math.Floor(minY)), 0, h)
	y1 := clampInt(int(math.Ceil(maxY)), 0, h)
	for yy := y0; yy < y1; yy++ {
		for xx := x0; xx < x1; xx++ {
			// 目标点相对枢轴落点，做逆旋转（M^T），再除缩放得到源像素。
			dx := float64(xx) - float64(posX)
			dy := float64(yy) - float64(posY)
			ux := (cosT*dx - sinT*dy) / scaleX
			uy := (sinT*dx + cosT*dy) / scaleY
			sx := int32(math.Floor(float64(srcX) + float64(originX) + ux))
			sy := int32(math.Floor(float64(srcY) + float64(originY) + uy))
			if sx < srcX || sx >= srcX+srcW || sy < srcY || sy >= srcY+srcH {
				continue
			}
			if sx < 0 || sx >= int32(img.W) || sy < 0 || sy >= int32(img.H) {
				continue
			}
			si := (int(sy)*img.W + int(sx)) * 4
			di := (int(yy)*w + int(xx)) * 4
			sa := int(img.RGBA[si+3]) * alphaScale / 255
			if blend == 0 {
				sa = alphaScale
			}
			if sa <= 0 {
				continue
			}
			if sa >= 255 {
				dst[di+0], dst[di+1], dst[di+2], dst[di+3] = img.RGBA[si+0], img.RGBA[si+1], img.RGBA[si+2], 255
			} else if blend == 2 {
				dst[di+0] = sat8(int(dst[di+0]) + int(img.RGBA[si+0])*sa/255)
				dst[di+1] = sat8(int(dst[di+1]) + int(img.RGBA[si+1])*sa/255)
				dst[di+2] = sat8(int(dst[di+2]) + int(img.RGBA[si+2])*sa/255)
			} else {
				inv := 255 - sa
				dst[di+0] = byte((int(img.RGBA[si+0])*sa + int(dst[di+0])*inv) / 255)
				dst[di+1] = byte((int(img.RGBA[si+1])*sa + int(dst[di+1])*inv) / 255)
				dst[di+2] = byte((int(img.RGBA[si+2])*sa + int(dst[di+2])*inv) / 255)
			}
		}
	}
}
