// 本文件移植 cmvs-core 的 render/scene/effects.rs 与 effects/ 下的
// collision.rs、falling.rs、fragments.rs、particles.rs、rain.rs、legacy_flakes.rs、
// snapshot.rs（以及 0x800 效果记录的编解码）。
//
// 实现范围：效果池的四槽状态机、粒子表、随机数消耗顺序、运动公式、寿命、
// 混合与生成/消亡逻辑，以及“绘制条目”的收集（drawItem / 世界四边形 / billboard）。
// 3D 投影与最终光栅化不属于本文件：这里只产出与 Rust scene_render 相同语义的条目。
//
// 与其它 Go 文件的边界：scene.go 负责普通场景对象与 2D 合成；本文件只在包内
// 复用它的 drawState/sceneObject/drawItem/frameAnim 等既有类型，并给所有新符号
// 加 eff 前缀，避免与其它代理扩充 scene.go 时重名。
package session

import (
	"fmt"
	"math"

	"kizuna/enginego/brand/cmvs/format"
)

// ---------------- 随机数（MSVCRT rand，与 Rust CrtRandom 同） ----------------

// effRandom 对应 host/random.rs 的 CrtRandom：LCG 214013/2531011，取 15 位。
type effRandom struct{ State uint32 }

func effNewRandom(seed uint32) *effRandom { return &effRandom{State: seed} }

func (r *effRandom) clone() *effRandom {
	if r == nil {
		return nil
	}
	return &effRandom{State: r.State}
}

func (r *effRandom) nextValue() uint32 {
	r.State = r.State*214013 + 2531011
	return (r.State >> 16) & 0x7fff
}

// ---------------- 图像 ----------------

// effImage 对应渲染层的 ObjectImage：像素之外还保留资源名与 alpha/surface 标记。
// Go 的 format.Image 已是行主序 RGBA，直通 alpha，所以不需要平面/通道转换。
type effImage struct {
	Pixels  *format.Image
	Name    []byte
	Alpha   bool
	Surface bool
}

func (i *effImage) width() int {
	if i == nil || i.Pixels == nil {
		return 0
	}
	return i.Pixels.W
}

func (i *effImage) height() int {
	if i == nil || i.Pixels == nil {
		return 0
	}
	return i.Pixels.H
}

// effImageLoader 由调用方（资源表/存档层）提供；返回 (nil, nil) 表示资源不存在，
// 与 Rust 的 image::load -> Option<ObjectImage> 对应。
type effImageLoader func(name []byte) (*effImage, error)

// effBindImage 把图像挂到一个场景对象上（sceneObject 只持有 *format.Image）。
func effBindImage(o *sceneObject, img *effImage) {
	if o == nil || img == nil {
		return
	}
	o.Image = img.Pixels
	o.ImageName = img.Name
}

func effObjectImage(o *sceneObject) *effImage {
	if o == nil || o.Image == nil {
		return nil
	}
	return &effImage{Pixels: o.Image, Name: o.ImageName}
}

// ---------------- 音频端口 ----------------

// effAudioRequest 是效果层发出的设备请求。真正的声音解码/混音由 Flutter 侧完成，
// 这里只保留 Rust AudioBackend 的语义（预载槽、释放、停止）。
type effAudioRequest struct {
	Kind    uint32 // 0 play_preloaded, 1 stop_preloaded, 2 release_preloaded, 3 stop
	Slot    uint8
	Volume  uint32
	Channel uint32
}

const (
	effAudioPlay uint32 = iota
	effAudioStopPreloaded
	effAudioReleasePreloaded
	effAudioStop
)

// effAudioSink 对应 Rust host::audio::AudioBackend 中效果层用到的子集。
type effAudioSink interface {
	PlayPreloaded(slot uint8, volume uint32) error
	StopPreloaded(slot uint8) error
	ReleasePreloaded(slot uint8) error
	Stop(channel uint32) error
}

// effAudioRecorder 记录请求，供宿主转发或测试断言。
type effAudioRecorder struct{ Requests []effAudioRequest }

func (a *effAudioRecorder) PlayPreloaded(slot uint8, volume uint32) error {
	a.Requests = append(a.Requests, effAudioRequest{Kind: effAudioPlay, Slot: slot, Volume: volume})
	return nil
}

func (a *effAudioRecorder) StopPreloaded(slot uint8) error {
	a.Requests = append(a.Requests, effAudioRequest{Kind: effAudioStopPreloaded, Slot: slot})
	return nil
}

func (a *effAudioRecorder) ReleasePreloaded(slot uint8) error {
	a.Requests = append(a.Requests, effAudioRequest{Kind: effAudioReleasePreloaded, Slot: slot})
	return nil
}

func (a *effAudioRecorder) Stop(channel uint32) error {
	a.Requests = append(a.Requests, effAudioRequest{Kind: effAudioStop, Channel: channel})
	return nil
}

// ---------------- 相机端口 ----------------

// effCamera 是效果层需要的设备视图状态。scene.go 的 cameraState 是数据容器，
// 这里提供同样的 set_view_position / set_view_angle 语义，由会话层同步。
type effCamera struct {
	Position [3]float32
	Angle    [2]float32
}

func (c *effCamera) setViewPosition(p [3]float32) { c.Position = p }
func (c *effCamera) setViewAngle(axis int, degrees float32) {
	if axis >= 0 && axis < len(c.Angle) {
		c.Angle[axis] = degrees
	}
}

// ---------------- 效果上下文 ----------------

// effContext 汇总一帧内效果所需的宿主端口，对应 effects.rs 里传入各 advance 的参数。
type effContext struct {
	Random *effRandom
	View   [3]float32 // 主相机视图位置（f32）
	Camera *effCamera
	Audio  effAudioSink
	Volume uint32 // master * se >> 8，由调用方按设置算好
}

// ---------------- 数值辅助（逐位保持 Rust 的 f32/f64 舍入点） ----------------

func effUnit(r *effRandom) float32 { return float32(r.nextValue()) / 32767.0 }

func effUnitX87(r *effRandom) float64 { return float64(r.nextValue()) / 32767.0 }

func effUnitRaw(raw uint32) float32 { return float32(raw) / 32767.0 }

// effF32ToI32 对应 Rust 的 `value as i32`（cvttss2si）：NaN/越界饱和到边界，
// NaN 为 0。Go 的浮点转整数在越界时是实现相关的，必须显式夹取。
func effF32ToI32(v float32) int32 {
	if math.IsNaN(float64(v)) {
		return 0
	}
	if v <= -2147483648.0 {
		return math.MinInt32
	}
	if v >= 2147483647.0 {
		return math.MaxInt32
	}
	return int32(v)
}

// effF32ToU32 对应 Rust 的 `value as u32`：负数夹到 0，NaN 为 0。
func effF32ToU32(v float32) uint32 {
	if math.IsNaN(float64(v)) || v <= 0 {
		return 0
	}
	if v >= 4294967295.0 {
		return ^uint32(0)
	}
	return uint32(v)
}

// effF64ToI32 对应 Rust 的 `value as i32`（f64 源）：NaN 为 0，越界饱和。
func effF64ToI32(v float64) int32 {
	if math.IsNaN(v) {
		return 0
	}
	if v <= -2147483648.0 {
		return math.MinInt32
	}
	if v >= 2147483647.0 {
		return math.MaxInt32
	}
	return int32(v)
}

// effTruncate 对应 vm/evaluate.rs 的 truncate（cvttss2si，含 x86 不定值）。
func effTruncate(v float32) int32 {
	if math.IsNaN(float64(v)) || !(float64(v) >= -2147483648.0 && float64(v) < 2147483648.0) {
		return math.MinInt32
	}
	return int32(v)
}

// effHundredth 对应 particles.rs 的 hundredth：先做 f32 乘法，再截断成百分位。
func effHundredth(value float32) float32 {
	v := value * 100.0
	var integer int32
	if v >= -2147483648.0 && v < 2147483648.0 {
		integer = int32(v)
	} else {
		integer = math.MinInt32
	}
	return float32(integer) / 100.0
}

// effHundredthX87 对应 collision/particles 的 hundredth_x87：f64 中间量，
// 最终显式存成 f32。
func effHundredthX87(value float64) float32 {
	scaled := value * 100.0
	var integer int32
	if scaled >= -2147483648.0 && scaled < 2147483648.0 {
		integer = int32(scaled)
	} else {
		integer = math.MinInt32
	}
	return float32(float64(integer) / 100.0)
}

// effRange 是粒子/碰撞效果按 mode 高 4 位选择的 Z 扩散范围。
func effRange(mode uint32) float32 {
	switch (mode >> 24) & 15 {
	case 1:
		return 15.0
	case 2:
		return 10.0
	case 3:
		return 5.0
	case 4:
		return 2.5
	case 5:
		return 1.0
	default:
		return 20.0
	}
}

// effUnsignedAbs 对应 i32 的 unsigned_abs：MIN 也返回 0x80000000。
func effUnsignedAbs(v int32) uint32 {
	if v < 0 {
		return uint32(-(v + 1)) + 1
	}
	return uint32(v)
}

// ---------------- 动画/轨道辅助 ----------------

// effApplyAnimationFrame 等价于 AnimationFrame::apply：源矩形符号扩展进 words 2..6，
// 原点只在存储值非负时写入 words 6/7。
func effApplyAnimationFrame(frame *frameAnimKey, d *drawState) {
	for i := 0; i < 4; i++ {
		d.Words[2+i] = uint32(int32(frame.Words[i]))
	}
	for i := 4; i < 6; i++ {
		if frame.Words[i] >= 0 {
			d.Words[6+(i-4)] = uint32(int32(frame.Words[i]))
		}
	}
}

// effStartAnimation 等价于 Rust Animation::start：立刻把该帧的 words 写进绘制状态。
func effStartAnimation(a *frameAnim, d *drawState, index int) {
	a.playing = true
	a.cur = index
	a.elapsed = 0
	effApplyAnimationFrame(&a.frames[index], d)
}

// effAdvanceAnimation 对应 Animation::advance（0x1400262b0）：delta 先截到 200ms，
// 循环跨过已到期的帧；零长度帧的循环最多走 effAnimationFrames 次。
// 现有 frameAnim.advance 每次只跨一帧且不截断 delta，因此效果层在这里单独实现。
func effAdvanceAnimation(a *frameAnim, d *drawState, delta uint32) (int32, bool) {
	if a == nil || !a.playing {
		return 0, false
	}
	clamped := delta
	if clamped > 200 {
		clamped = 200
	}
	a.elapsed += clamped
	for i := 0; i < effAnimationFrames; i++ {
		frame := &a.frames[a.cur]
		if frame.Duration > a.elapsed {
			return 0, false
		}
		if frame.Next < 0 {
			return frame.Next, true
		}
		a.elapsed -= frame.Duration
		a.cur = int(frame.Next)
		effApplyAnimationFrame(&a.frames[a.cur], d)
	}
	return 0, false
}

// effAdvanceDrawEffects 对应 SceneObject::advance_effects 中本包已建模的部分：
// 帧动画（粒子/精灵的贴图帧）。旋转与世界运动轨道由具体效果结构另行维护。
func effAdvanceDrawEffects(d *drawState, delta uint32) {
	if d == nil {
		return
	}
	if d.frameAnim != nil {
		if _, done := effAdvanceAnimation(d.frameAnim, d, delta); done {
			d.frameAnim = nil
		}
	}
}

// ---------------- 旋转轨道（rotation.rs 的完整推进逻辑） ----------------

type effRotationKey struct {
	Next     int32
	Value    int32
	Mode     uint32
	Duration uint32
}

type effRotationTrack struct {
	Playing bool
	Base    int32
	Start   uint32
	Current uint32
	Elapsed uint32
	Keys    [8]effRotationKey
}

const effAnimationFrames = 64

func effSine(angle int32, amplitude int32) int32 {
	radians := float64(angle) / 18000.0 * math.Pi
	return int32(math.Sin(radians) * float64(amplitude))
}

// advance 对应 0x1400264a0：有符号百分之一度，模式低字节 0/1/0x80/0xff。
func (t *effRotationTrack) advance(delta uint32, words *[22]uint32) (int32, bool) {
	if !t.Playing {
		return 0, false
	}
	clamped := delta
	if clamped > 200 {
		clamped = 200
	}
	t.Elapsed += clamped
	key := t.Keys[t.Current]
	if uint8(key.Mode) == 0x80 {
		if key.Duration != 0 {
			t.Elapsed %= key.Duration
			phase := t.Elapsed * 36000 / key.Duration
			value := uint32(t.Base + effSine(int32(phase), key.Value) + 36000)
			words[20] = value % 36000
		}
		return 0, false
	}
	if key.Duration > t.Elapsed {
		if uint8(key.Mode) == 0xff {
			return 0, false
		}
		reverse := key.Mode&0x8000 != 0
		var distance int32
		if reverse {
			base := t.Base
			if key.Value >= t.Base {
				base += 36000
			}
			distance = base - key.Value
		} else {
			target := key.Value
			if key.Value <= t.Base {
				target += 36000
			}
			distance = target - t.Base
		}
		var offset int32
		if uint8(key.Mode) == 1 {
			phase := t.Elapsed * 9000
			if key.Duration != 0 {
				phase /= key.Duration
			}
			offset = effSine(int32(phase), distance)
		} else {
			offset = int32(t.Elapsed * uint32(distance))
			if key.Duration != 0 {
				offset = int32(uint32(offset) / key.Duration)
			}
		}
		var value int32
		if reverse {
			value = t.Base - offset + 36000
		} else {
			value = t.Base + offset
		}
		words[20] = uint32(value % 36000)
		return 0, false
	}
	for i := 0; i < effAnimationFrames; i++ {
		key := t.Keys[t.Current]
		if uint8(key.Mode) < 0x80 || uint8(key.Mode) == 0xff {
			t.Base = key.Value
			words[20] = uint32(key.Value)
		}
		if key.Next < 0 {
			return key.Next, true
		}
		t.Elapsed -= key.Duration
		t.Current = uint32(key.Next)
		if t.Keys[t.Current].Duration > t.Elapsed {
			return 0, false
		}
	}
	return 0, false
}

// ---------------- 世界运动轨道（world_motion.rs） ----------------

type effMotionKey struct {
	Next     int32
	XYZ      [3]uint32
	Mode     uint32
	Duration uint32
}

type effMotionPlayback struct {
	Base    [3]uint32
	Start   uint32
	Current uint32
	Elapsed uint32
}

type effWorldMotion struct {
	Legacy20070119 bool
	Playback       *effMotionPlayback
	Keys           [8]effMotionKey
}

func (m *effWorldMotion) start(base [3]uint32, key uint32) {
	m.Playback = &effMotionPlayback{Base: base, Start: key, Current: key, Elapsed: 0}
}

func effLegacySine(degrees float32, distance float32) float32 {
	radians := float64(degrees) / 180.0 * float64(math.Pi)
	value := float32(math.Sin(radians) * float64(distance))
	scaled := float64(value) * 100.0
	var integer int32
	if scaled >= -2147483648.0 && scaled < 2147483648.0 {
		integer = int32(scaled)
	} else {
		integer = math.MinInt32
	}
	return float32(float64(integer) / 100.0)
}

// advance 对应 0x140025570；返回终止键（next<0）表示轨道结束。
func (m *effWorldMotion) advance(delta uint32, words *[22]uint32) (int32, bool) {
	if m.Playback == nil {
		return 0, false
	}
	p := m.Playback
	clamped := delta
	if clamped > 200 {
		clamped = 200
	}
	p.Elapsed += clamped
	key := m.Keys[p.Current]
	if key.Duration > p.Elapsed {
		elapsed := float32(p.Elapsed)
		duration := float32(key.Duration)
		if m.Legacy20070119 {
			mode := uint8(key.Mode)
			relative := key.Mode&0x8000 != 0
			if mode == 0 || mode == 1 || (mode == 0x10 && !relative) {
				for i := 0; i < 3; i++ {
					base := math.Float32frombits(p.Base[i])
					target := math.Float32frombits(key.XYZ[i])
					distance := target - base
					if relative {
						distance = target
					}
					var offset float32
					if mode == 1 {
						degrees := float32(float64(elapsed) * 90.0 / float64(duration))
						offset = effLegacySine(degrees, distance)
					} else {
						value := float64(distance) * float64(elapsed) / float64(duration) * 100.0
						var integer int32
						if value >= -2147483648.0 && value < 2147483648.0 {
							integer = int32(value)
						} else {
							integer = math.MinInt32
						}
						offset = float32(float64(integer) / 100.0)
					}
					words[11+i] = math.Float32bits(base + offset)
				}
			}
			if mode == 0x10 {
				degrees := float32(float64(p.Elapsed%2000) * 360.0 / 2000.0)
				words[11] = math.Float32bits(math.Float32frombits(words[11]) + effLegacySine(degrees, 0.2))
			}
			return 0, false
		}
		// 非 legacy：线性与绝对二次缓出（效果层只用到这两种低位模式）。
		for i := 0; i < 3; i++ {
			base := math.Float32frombits(p.Base[i])
			target := math.Float32frombits(key.XYZ[i])
			if uint8(key.Mode) == 1 {
				remaining := 1.0 - float64(elapsed)/float64(duration)
				value := float64(target-base) * (remaining * remaining) * 100.0
				var integer int32
				if math.IsNaN(value) || !(value >= -2147483648.0 && value < 2147483648.0) {
					integer = math.MinInt32
				} else {
					integer = int32(value)
				}
				words[11+i] = math.Float32bits(target - float32(integer)/100.0)
				continue
			}
			var step float32
			if key.Mode&0x8000 != 0 {
				step = elapsed * target / duration
			} else {
				step = (target - base) * elapsed / duration
			}
			tr := float32(effTruncate(step*100.0)) / 100.0
			words[11+i] = math.Float32bits(tr + base)
		}
		return 0, false
	}
	for i := 0; i < effAnimationFrames; i++ {
		key := m.Keys[p.Current]
		p.Base = key.XYZ
		words[11], words[12], words[13] = key.XYZ[0], key.XYZ[1], key.XYZ[2]
		if key.Next < 0 {
			return key.Next, true
		}
		p.Elapsed -= key.Duration
		p.Current = uint32(key.Next)
		if m.Keys[p.Current].Duration > p.Elapsed {
			return 0, false
		}
	}
	return 0, false
}

// ---------------- 0x800 效果模板（format/snapshot/effect.rs） ----------------

const (
	effSavedLegacyRain      uint16 = 1
	effSavedFalling         uint16 = 2
	effSavedLegacyFlakes    uint16 = 3
	effSavedRain            uint16 = 4
	effSavedParticles       uint16 = 5
	effSavedCollision       uint16 = 6
	effSavedFadingParticles uint16 = 7
	effSavedFragments       uint16 = 8
)

// effSavedEffect 只保存创建参数与名字，不保存实时粒子状态（与原生写盘一致）。
type effSavedEffect struct {
	Kind  uint16
	Words [6]uint32
	Name  [32]byte
}

func effNameField(name []byte) ([32]byte, error) {
	var field [32]byte
	cut := name
	for i, b := range name {
		if b == 0 {
			cut = name[:i]
			break
		}
	}
	if len(cut) >= 32 {
		return field, fmt.Errorf("saved particle image name exceeds its 32-byte field")
	}
	copy(field[:], cut)
	return field, nil
}

func (e *effSavedEffect) imageName() []byte {
	if e.Kind == effSavedFragments {
		return nil
	}
	n := 0
	for n < len(e.Name) && e.Name[n] != 0 {
		n++
	}
	return e.Name[:n]
}

func (e *effSavedEffect) validate() error {
	var parameters []uint32
	var count uint32
	switch e.Kind {
	case effSavedLegacyFlakes:
		parameters = e.Words[1:3]
		count = e.Words[3]
	case effSavedLegacyRain:
		if e.Words[5] == 0 {
			return fmt.Errorf("legacy rain interval must be positive")
		}
		parameters = e.Words[1:5]
	case effSavedRain:
		mode := e.Words[0] & 0xf0
		if e.Words[5] == 0 || ((e.Words[0]>>8)&0xf) > 6 ||
			!(mode == 0 || mode == 0x10 || mode == 0x20 || mode == 0x30 || mode == 0x40 ||
				mode == 0x50 || mode == 0x60 || mode == 0x70 || mode == 0x80 || mode == 0xa0) {
			return fmt.Errorf("unsupported rain mode or emission interval")
		}
		parameters = e.Words[1:5]
	case effSavedFalling:
		parameters = e.Words[:4]
		count = e.Words[4]
	case effSavedParticles:
		parameters = e.Words[1:5]
		count = e.Words[5]
	case effSavedCollision, effSavedFadingParticles:
		parameters = e.Words[1:3]
		count = e.Words[3]
	case effSavedFragments:
		return nil
	default:
		return fmt.Errorf("unsupported saved particle effect type")
	}
	if count > 16384 || !effContainsZero(e.Name[:]) {
		return fmt.Errorf("saved particle count or image name exceeds its supported bound")
	}
	values := make([]float32, len(parameters))
	for i, v := range parameters {
		values[i] = math.Float32frombits(v)
		if math.IsInf(float64(values[i]), 0) || math.IsNaN(float64(values[i])) {
			return fmt.Errorf("saved particle parameters must be finite")
		}
	}
	var valid bool
	if e.Kind == effSavedFalling {
		valid = values[0] > 0 && values[1] > 0 && values[2] > 0 && values[3] >= 0
	} else {
		valid = values[len(values)-1] > 0
	}
	if !valid {
		return fmt.Errorf("saved particle dimensions or speed are invalid")
	}
	return nil
}

func effContainsZero(b []byte) bool {
	for _, v := range b {
		if v == 0 {
			return true
		}
	}
	return false
}

func effDecodeSavedEffect(bytes []byte) (*effSavedEffect, error) {
	if len(bytes) < 4 || bytes[0] != 1 || bytes[1] != 0 {
		return nil, fmt.Errorf("unsupported saved particle record version")
	}
	kind := uint16(bytes[2]) | uint16(bytes[3])<<8
	var words int
	switch kind {
	case 1, 2, 4, 5:
		words = 6
	case 3, 6, 7:
		words = 4
	case 8:
		if len(bytes) == 4 {
			return &effSavedEffect{Kind: kind}, nil
		}
		return nil, fmt.Errorf("saved particle record has an unexpected length")
	default:
		return nil, fmt.Errorf("unsupported saved particle effect type")
	}
	if len(bytes) != 4+words*4+32 {
		return nil, fmt.Errorf("saved particle record has an unexpected length")
	}
	e := &effSavedEffect{Kind: kind}
	for i := 0; i < words; i++ {
		at := 4 + i*4
		e.Words[i] = uint32(bytes[at]) | uint32(bytes[at+1])<<8 | uint32(bytes[at+2])<<16 | uint32(bytes[at+3])<<24
	}
	copy(e.Name[:], bytes[4+words*4:])
	if err := e.validate(); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *effSavedEffect) encode() ([]byte, error) {
	if err := e.validate(); err != nil {
		return nil, err
	}
	words := 0
	switch e.Kind {
	case effSavedLegacyRain, effSavedFalling, effSavedRain, effSavedParticles:
		words = 6
	case effSavedLegacyFlakes, effSavedCollision, effSavedFadingParticles:
		words = 4
	}
	out := make([]byte, 0, 4+words*4+32)
	out = append(out, 1, 0, byte(e.Kind), byte(e.Kind>>8))
	for i := 0; i < words; i++ {
		v := e.Words[i]
		out = append(out, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
	}
	if e.Kind != effSavedFragments {
		out = append(out, e.Name[:]...)
	}
	return out, nil
}

// ---------------- 粒子池公共表 ----------------

// effParticleFade 对应 MEMORIA type 7 的整池不透明度淡变（collision.rs ParticleFade）。
type effParticleFade struct {
	Phase    uint32 // mode 第 2 字节 % 3
	Delay    uint32 // mode 第 1 字节 * 100
	Duration uint32 // mode 第 0 字节 * 100
	Elapsed  uint32
	Alpha    uint32
}

func effNewParticleFade(mode uint32) *effParticleFade {
	byteAt := func(i uint32) uint32 { return (mode >> (8 * i)) & 0xff }
	phase := byteAt(2) % 3
	f := &effParticleFade{
		Phase:    phase,
		Delay:    100 * byteAt(1),
		Duration: 100 * byteAt(0),
		Alpha:    255,
	}
	if phase == 1 {
		f.Alpha = 0
	}
	return f
}

// advance 保持无符号比较与 32 位乘法回绕：延迟前 fade-in 全透明、fade-out 全不透明，
// duration 为 0 时立刻到终点。
func (f *effParticleFade) advance(delta uint32) {
	f.Elapsed += delta
	var fadeIn bool
	switch f.Phase {
	case 1:
		fadeIn = true
	case 2:
		fadeIn = false
	default:
		return
	}
	before, after := uint32(255), uint32(0)
	if fadeIn {
		before, after = 0, 255
	}
	if f.Elapsed < f.Delay {
		f.Alpha = before
		return
	}
	t := f.Elapsed - f.Delay
	if t >= f.Duration {
		f.Alpha = after
		return
	}
	var ratio uint32
	if f.Duration != 0 {
		ratio = t * 255 / f.Duration
	}
	if fadeIn {
		f.Alpha = ratio
	} else {
		f.Alpha = 255 - ratio
	}
}

// effTriangle 是碰撞网格的一个三角形，三个顶点为世界坐标。
type effTriangle [3][3]float32

// effHeight 对应 0x140051240：线段/三角形求交，第一个命中的平面获胜，
// 三角形边按包含处理。origin 的 Y 固定为 35。
func effHeight(triangle *effTriangle, x, z float32) (float32, bool) {
	a, b, c := triangle[0], triangle[1], triangle[2]
	subtract := func(p, q [3]float32) [3]float32 {
		return [3]float32{p[0] - q[0], p[1] - q[1], p[2] - q[2]}
	}
	cross := func(p, q [3]float32) [3]float32 {
		return [3]float32{
			p[1]*q[2] - p[2]*q[1],
			p[2]*q[0] - p[0]*q[2],
			p[0]*q[1] - p[1]*q[0],
		}
	}
	dot := func(p, q [3]float32) float32 { return p[0]*q[0] + p[1]*q[1] + p[2]*q[2] }
	normal := cross(subtract(c, a), subtract(b, a))
	if normal[1] == 0.0 {
		return 0, false
	}
	length := float32(math.Sqrt(float64(dot(normal, normal))))
	for i := range normal {
		normal[i] /= length
	}
	origin := [3]float32{x, 35.0, z}
	t := (normal[1]*(a[1]-origin[1]) + normal[0]*(a[0]-origin[0]) + normal[2]*(a[2]-origin[2])) / normal[1]
	if math.IsNaN(float64(t)) || math.IsInf(float64(t), 0) {
		return 0, false
	}
	point := [3]float32{x, t + 35.0, z}
	for _, edge := range [3][2][3]float32{{a, b}, {b, c}, {c, a}} {
		side := cross(subtract(point, edge[0]), subtract(edge[1], edge[0]))
		facing := normal[1]*side[1] + normal[0]*side[0] + normal[2]*side[2]
		if math.IsNaN(float64(facing)) || math.IsInf(float64(facing), 0) || facing < 0.0 {
			return 0, false
		}
	}
	return point[1], true
}

// effCollisionTriangles 对应 collision_triangles：只有场景槽 20..27 参与，
// 平移取对象自身绘制状态的 XYZ；顶点总数上限 256，且必须是完整三角形流。
func effCollisionTriangles(get func(slot uint8) *sceneObject) ([]effTriangle, error) {
	var vertices [][3]float32
	for slot := uint8(20); slot < 28; slot++ {
		object := get(slot)
		if object == nil {
			continue
		}
		mesh := object.CollisionVertices
		if mesh == nil || object.Draw == nil {
			continue
		}
		if len(vertices)+len(*mesh) > 256 {
			return nil, fmt.Errorf("collision vertex count exceeds original frame buffer")
		}
		d := object.Draw.Words
		offset := [3]float32{math.Float32frombits(d[11]), math.Float32frombits(d[12]), math.Float32frombits(d[13])}
		for _, point := range *mesh {
			xyz := [3]float32{
				offset[0] + math.Float32frombits(point[0]),
				offset[1] + math.Float32frombits(point[1]),
				offset[2] + math.Float32frombits(point[2]),
			}
			for _, v := range xyz {
				if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
					return nil, fmt.Errorf("non-finite collision vertex")
				}
			}
			vertices = append(vertices, xyz)
		}
	}
	if len(vertices)%3 != 0 {
		return nil, fmt.Errorf("collision vertex stream has an incomplete triangle")
	}
	out := make([]effTriangle, 0, len(vertices)/3)
	for i := 0; i < len(vertices); i += 3 {
		out = append(out, effTriangle{vertices[i], vertices[i+1], vertices[i+2]})
	}
	return out, nil
}

// ---------------- type 6 / type 7 碰撞粒子 ----------------

type effCollisionParticle struct {
	// 11 字记录：0/1 活跃标志与序号，6..8 为 XYZ 的 f32 位型，9 速度，10 缓存的接触 Y。
	Words  [11]uint32
	Object *sceneObject
}

type effCollisionEffect struct {
	Template   *effSavedEffect
	X87        bool
	Fade       *effParticleFade
	Mode       uint32
	Parameters [2]uint32
	Pool       *sceneObject
	Particles  []*effCollisionParticle
}

func effNewCollisionEffect(mode uint32, parameters [2]uint32, count uint32, pool *sceneObject, random *effRandom, x87 bool) *effCollisionEffect {
	baseZ := math.Float32frombits(parameters[0])
	speed := math.Float32frombits(parameters[1])
	particles := make([]*effCollisionParticle, 0, count)
	for index := uint32(0); index < count; index++ {
		rx, rz, ry := random.nextValue(), random.nextValue(), random.nextValue()
		random.nextValue() // 原版在速度随机前丢弃一个值
		rs := random.nextValue()
		var words [11]uint32
		words[0] = 1
		words[1] = index
		variation := speed * 0.25
		if x87 {
			x := float32(effUnitX87Raw(rx)*90.0 - 45.0)
			z := float32(effUnitX87Raw(rz)*float64(effRange(mode)) + float64(baseZ))
			y := float32(effUnitX87Raw(ry) * 75.0)
			words[6] = math.Float32bits(effHundredthX87(float64(x)))
			words[7] = math.Float32bits(effHundredthX87(float64(y)))
			words[8] = math.Float32bits(effHundredthX87(float64(z)))
			offset := float32(effUnitX87Raw(rs)*float64(variation) - float64(variation)*0.5)
			words[9] = math.Float32bits(speed + offset)
		} else {
			x := effUnitRaw(rx)*90.0 - 45.0
			z := effUnitRaw(rz)*effRange(mode) + baseZ
			y := effUnitRaw(ry) * 75.0
			words[6] = math.Float32bits(effHundredth(x))
			words[7] = math.Float32bits(effHundredth(y))
			words[8] = math.Float32bits(effHundredth(z))
			words[9] = math.Float32bits(effUnitRaw(rs)*variation - variation*0.5 + speed)
		}
		draw := newDrawState()
		draw.Words[0] = 2
		copy(draw.Words[2:8], []uint32{0, 0, 32, 32, 16, 16})
		copy(draw.Words[11:14], words[6:9])
		switch mode >> 28 {
		case 4:
			draw.Words[15] = math.Float32bits(60.0)
		case 5:
			draw.Words[15] = math.Float32bits(50.0)
		case 6:
			draw.Words[15] = math.Float32bits(40.0)
		case 7:
			draw.Words[15] = math.Float32bits(30.0)
		case 8:
			draw.Words[15] = math.Float32bits(20.0)
		default:
			draw.Words[15] = math.Float32bits(baseZ + 5.0)
		}
		object := newSceneObject()
		object.Shown = true
		object.Draw = draw
		particles = append(particles, &effCollisionParticle{Words: words, Object: object})
	}
	return &effCollisionEffect{
		X87:        x87,
		Mode:       mode,
		Parameters: parameters,
		Pool:       pool,
		Particles:  particles,
	}
}

func effUnitX87Raw(raw uint32) float64 { return float64(raw) / 32767.0 }

// effRespawnCollision 对应 CollisionEffect::respawn：两条随机数（X、Z），
// Y 加上 75 后重新回落到顶部，接触高度与不透明度清零。
func (e *effCollisionEffect) respawn(words *[11]uint32, draw *drawState, baseZ float32, random *effRandom) {
	var z float32
	if e.X87 {
		words[6] = math.Float32bits(effHundredthX87(effUnitX87(random)*90.0 - 45.0))
		z = effHundredthX87(effUnitX87(random)*float64(effRange(e.Mode)) + float64(baseZ))
	} else {
		words[6] = math.Float32bits(effHundredth(effUnit(random)*90.0 - 45.0))
		z = effHundredth(effUnit(random)*effRange(e.Mode) + baseZ)
	}
	words[7] = math.Float32bits(math.Float32frombits(words[7]) + 75.0)
	words[8] = math.Float32bits(z)
	words[10] = 0
	draw.Words[17] = 255
}

func (e *effCollisionEffect) advance(delta uint32, triangles []effTriangle, random *effRandom) {
	if e.Fade != nil {
		e.advanceFading(delta, random)
		return
	}
	time := float32(delta)
	if delta > 120 {
		time = 120
	}
	time *= 10.0
	baseZ := math.Float32frombits(e.Parameters[0])
	for _, particle := range e.Particles {
		words := &particle.Words
		x := math.Float32frombits(words[6])
		y := math.Float32frombits(words[7]) - time/math.Float32frombits(words[9])
		z := math.Float32frombits(words[8])
		words[7] = math.Float32bits(y)
		contact := math.Float32frombits(words[10])
		draw := particle.Object.Draw
		if len(triangles) != 0 && contact >= 1.0 {
			difference := y - contact
			if difference <= -0.5 {
				e.respawn(words, draw, baseZ, random)
			} else if difference <= 0.5 {
				draw.Words[17] = effF32ToU32((difference + 0.5) * 255.0)
			}
		} else if len(triangles) != 0 {
			for i := range triangles {
				if hit, ok := effHeight(&triangles[i], x, z); ok {
					difference := y - hit
					if difference > -0.5 && difference <= 0.5 {
						draw.Words[17] = effF32ToU32((difference + 0.5) * 255.0)
						words[10] = math.Float32bits(hit)
					}
					break
				}
			}
		}
		if math.Float32frombits(words[7]) < 0.0 {
			e.respawn(words, draw, baseZ, random)
		}
		copy(draw.Words[11:14], words[6:9])
	}
}

// advanceFading 对应 MEMORIA 0x4322c0：先推进整池淡变，再做与 type 6 相同的下落
// 和“两次绘制”的重生，但不做碰撞；每个粒子写入整池不透明度。
func (e *effCollisionEffect) advanceFading(delta uint32, random *effRandom) {
	fade := e.Fade
	fade.advance(delta)
	alpha := fade.Alpha
	time := float32(delta)
	if delta > 120 {
		time = 120
	}
	time *= 10.0
	baseZ := math.Float32frombits(e.Parameters[0])
	for _, particle := range e.Particles {
		words := &particle.Words
		draw := particle.Object.Draw
		y := math.Float32frombits(words[7]) - time/math.Float32frombits(words[9])
		words[7] = math.Float32bits(y)
		if y < 0.0 {
			e.respawn(words, draw, baseZ, random)
		}
		draw.Words[17] = alpha
		copy(draw.Words[11:14], words[6:9])
	}
}

func (e *effCollisionEffect) isFading() bool { return e.Fade != nil }

// ---------------- type 2 下落 billboard ----------------

type effFallingParticle struct {
	// 5 字记录：池序号、X/Y/Z、速度除数。
	Words   [5]uint32
	Opacity uint32
}

func (p *effFallingParticle) position() [3]float32 {
	return [3]float32{
		math.Float32frombits(p.Words[1]),
		math.Float32frombits(p.Words[2]),
		math.Float32frombits(p.Words[3]),
	}
}

type effFallingEffect struct {
	Template   *effSavedEffect
	Parameters [4]uint32 // 宽、高、标称下落时长、完全不透明距离（f32 位型）
	Follow     bool
	Image      *effImage
	Particles  []*effFallingParticle
	X87        bool
}

func effNewFallingEffect(parameters [4]uint32, count uint32, follow bool, image *effImage, random *effRandom, x87 bool) *effFallingEffect {
	width := math.Float32frombits(parameters[0])
	height := math.Float32frombits(parameters[1])
	duration := math.Float32frombits(parameters[2])
	particles := make([]*effFallingParticle, 0, count)
	for id := uint32(0); id < count; id++ {
		var x, y, z, speed float32
		if x87 {
			half := float64(width * 0.5)
			x = float32(effUnitX87(random)*float64(width) - half)
			z = float32(effUnitX87(random)*float64(width) - half)
			y = float32(effUnitX87(random) * float64(height))
			spread := float64(float32(float64(duration) / 5.0))
			offset := float32(effUnitX87(random)*spread - spread*0.5)
			speed = offset + duration
		} else {
			x = effUnit(random)*width - width*0.5
			z = effUnit(random)*width - width*0.5
			y = effUnit(random) * height
			spread := duration / 5.0
			speed = effUnit(random)*spread - spread*0.5 + duration
		}
		particles = append(particles, &effFallingParticle{
			Words:   [5]uint32{id, math.Float32bits(x), math.Float32bits(y), math.Float32bits(z), math.Float32bits(speed)},
			Opacity: 255,
		})
	}
	return &effFallingEffect{Parameters: parameters, Follow: follow, Image: image, Particles: particles, X87: x87}
}

func (e *effFallingEffect) advance(delta uint32, view [3]float32) {
	width := math.Float32frombits(e.Parameters[0])
	height := math.Float32frombits(e.Parameters[1])
	distance := math.Float32frombits(e.Parameters[3])
	d := float32(delta)
	if delta > 500 {
		d = 500
	}
	for _, particle := range e.Particles {
		p := particle.position()
		x, y, z := p[0], p[1], p[2]
		speed := math.Float32frombits(particle.Words[4])
		if e.X87 {
			y -= float32(float64(width) * float64(d) / float64(speed))
		} else {
			y -= d * width / speed
		}
		if y <= 0.0 {
			y += height
		}
		if e.Follow {
			for _, pair := range [2]struct {
				value  *float32
				camera float32
			}{{&x, view[0]}, {&z, view[2]}} {
				difference := *pair.value - pair.camera
				if math.Abs(float64(difference)) > float64(width*0.5) {
					if difference < 0.0 {
						*pair.value = width + *pair.value
					} else {
						*pair.value = *pair.value - width
					}
				}
			}
		}
		var dist float32
		if e.X87 {
			dx := float64(x) - float64(view[0])
			dy := float64(y) - float64(view[1])
			dz := float64(z) - float64(view[2])
			dist = float32(math.Sqrt(dx*dx + dy*dy + dz*dz))
		} else {
			dist = float32(math.Sqrt(float64((y-view[1])*(y-view[1]) + (x-view[0])*(x-view[0]) + (z-view[2])*(z-view[2]))))
		}
		scale := func(value, factor float32) int32 {
			if e.X87 {
				return effF64ToI32(float64(value) * float64(factor))
			}
			return effF32ToI32(value * factor)
		}
		if dist > distance {
			excess := dist - distance
			if excess <= 1.0 {
				particle.Opacity = uint32(scale(1.0-excess, 255.0))
			} else {
				particle.Opacity = 0
			}
		} else if y < 0.5 {
			v := scale(y, 510.0)
			if v < 0 {
				v = 0
			}
			if v > 255 {
				v = 255
			}
			particle.Opacity = uint32(v)
		} else {
			particle.Opacity = 255
		}
		particle.Words[1] = math.Float32bits(x)
		particle.Words[2] = math.Float32bits(y)
		particle.Words[3] = math.Float32bits(z)
	}
}

// ---------------- type 8 图像碎片 ----------------

type effFragment struct {
	// 9 字记录：活跃、序号、延迟、XY（0..4），方向/速度/漂移/漂移步长（5..8）。
	Words  [9]uint32
	Object *sceneObject
}

type effFragmentEffect struct {
	Parameters [2]uint32
	Elapsed    uint32
	Complete   bool
	Pool       *sceneObject
	Fragments  []*effFragment
}

func effNewFragmentEffect(size [2]uint32, parameters [2]uint32, random *effRandom) *effFragmentEffect {
	columns := (size[0] + 19) / 20
	rows := (size[1] + 19) / 20
	edge := parameters[0]
	fragments := make([]*effFragment, 0, int(columns*rows))
	for row := uint32(0); row < rows; row++ {
		for column := uint32(0); column < columns; column++ {
			x := column * edge
			y := row * edge
			direction := float32(random.nextValue()%100)/10.0 - 5.0 + 180.0 + 270.0
			if direction >= 360.0 {
				direction -= 360.0
			}
			delay := 70*(rows-row) + random.nextValue()%60
			speed := float32(random.nextValue()%100)/100.0 - 0.5 + 4.0
			driftStep := float32(random.nextValue()%100)/50.0 - 1.0
			center := edge >> 1
			draw := newDrawState()
			copy(draw.Words[2:11], []uint32{x, y, edge, edge, center, center, x + center, y + center, 16})
			object := newSceneObject()
			object.Draw = draw
			object.LogicalSize = size
			fragments = append(fragments, &effFragment{
				Words: [9]uint32{
					1,
					uint32(len(fragments)),
					delay,
					x + center,
					y + center,
					math.Float32bits(direction),
					math.Float32bits(speed),
					0,
					math.Float32bits(driftStep),
				},
				Object: object,
			})
		}
	}
	return &effFragmentEffect{Parameters: parameters, Pool: newSceneObject(), Fragments: fragments}
}

func (e *effFragmentEffect) advance(delta uint32) {
	e.Elapsed += delta
	running := false
	for _, fragment := range e.Fragments {
		words := &fragment.Words
		if e.Elapsed < words[2] {
			running = true
			continue
		}
		time := e.Elapsed - words[2]
		drift := math.Float32frombits(words[7]) + math.Float32frombits(words[8])
		words[7] = math.Float32bits(drift)
		distance := float32(time) / math.Float32frombits(words[6])
		y := int32(words[4]) + effF32ToI32(distance)
		draw := fragment.Object.Draw
		draw.Words[8] = words[3] + uint32(int32(drift))
		draw.Words[9] = uint32(y)
		draw.Words[20] = (360 * time / 10000 % 360) * 100
		scale := float32(1.0)
		t := float32(time) / 7500.0
		if t < 0 {
			t = 0
		}
		if t > 1 {
			t = 1
		}
		scale -= t
		draw.Words[18] = math.Float32bits(scale)
		draw.Words[19] = math.Float32bits(scale)
		if y <= int32(e.Pool.LogicalSize[1])+32 {
			running = true
		}
	}
	if !running {
		e.Complete = true
	}
}

// ---------------- type 5 粒子池 ----------------

type effParticle struct {
	// 原生 48 字节记录按字保存，以保留浮点位型。
	Words  [12]uint32
	Object *sceneObject
}

type effParticleEffect struct {
	Template   *effSavedEffect
	X87        bool
	Mode       uint32
	Parameters [4]uint32
	Pool       *sceneObject
	Particles  []*effParticle
}

func effInitialParticleX87(id uint32, mode uint32, parameters [4]uint32, random *effRandom) [12]uint32 {
	baseX := float64(math.Float32frombits(parameters[0]))
	baseZ := float64(math.Float32frombits(parameters[1]))
	angle := float64(math.Float32frombits(parameters[2]))
	speed := float64(math.Float32frombits(parameters[3]))
	var words [12]uint32
	words[0] = 1
	words[1] = id
	words[3] = math.Float32bits(float32(effUnitX87(random)*120.0 + baseX - 60.0))
	words[4] = math.Float32bits(100.0)
	words[5] = math.Float32bits(float32(effUnitX87(random)*15.0 + baseZ))
	x := float32(effUnitX87(random)*120.0 + baseX - 60.0)
	z := float32(effUnitX87(random)*float64(effRange(mode)) + baseZ)
	y := float32(effUnitX87(random) * 100.0)
	direction := float32(float64(random.nextValue()%100)/10.0 - 5.0)
	dir := float32(angle + float64(direction) + 270.0)
	if dir >= 360.0 {
		dir = float32(float64(dir) - 360.0)
	}
	words[6] = math.Float32bits(dir)
	words[7] = math.Float32bits(effHundredthX87(float64(x)))
	words[8] = math.Float32bits(effHundredthX87(float64(y)))
	words[9] = math.Float32bits(effHundredthX87(float64(z)))
	words[10] = math.Float32bits(dir)
	spread := float32(speed / 5.0)
	offset := float32(effUnitX87(random)*float64(spread) - float64(spread)*0.5)
	words[11] = math.Float32bits(float32(speed + float64(offset)))
	return words
}

func effNewParticleEffect(mode uint32, parameters [4]uint32, count uint32, pool *sceneObject, random *effRandom, x87 bool) *effParticleEffect {
	baseX := math.Float32frombits(parameters[0])
	baseZ := math.Float32frombits(parameters[1])
	angle := math.Float32frombits(parameters[2])
	speed := math.Float32frombits(parameters[3])
	particles := make([]*effParticle, 0, count)
	for id := uint32(0); id < count; id++ {
		var words [12]uint32
		if x87 {
			words = effInitialParticleX87(id, mode, parameters, random)
		} else {
			words[0] = 1
			words[1] = id
			words[3] = math.Float32bits(effUnit(random)*120.0 + baseX - 60.0)
			words[4] = math.Float32bits(100.0)
			words[5] = math.Float32bits(effUnit(random)*15.0 + baseZ)
			x := effUnit(random)*120.0 + baseX - 60.0
			z := effUnit(random)*effRange(mode) + baseZ
			y := effUnit(random) * 100.0
			direction := int32(random.nextValue()) % 100
			directionFloat := float32(direction)/10.0 - 5.0 + angle + 270.0
			if directionFloat >= 360.0 {
				directionFloat -= 360.0
			}
			words[6] = math.Float32bits(directionFloat)
			words[7] = math.Float32bits(effHundredth(x))
			words[8] = math.Float32bits(effHundredth(y))
			words[9] = math.Float32bits(effHundredth(z))
			words[10] = math.Float32bits(directionFloat)
			spread := speed / 5.0
			words[11] = math.Float32bits(effUnit(random)*spread - spread*0.5 + speed)
		}
		column := int16(random.nextValue()%3) * 40
		draw := newDrawState()
		draw.Words[0] = 2
		switch mode >> 28 {
		case 4:
			draw.Words[15] = math.Float32bits(60.0)
		case 5:
			draw.Words[15] = math.Float32bits(50.0)
		case 6:
			draw.Words[15] = math.Float32bits(40.0)
		case 7:
			draw.Words[15] = math.Float32bits(30.0)
		case 8:
			draw.Words[15] = math.Float32bits(20.0)
		default:
			draw.Words[15] = math.Float32bits(baseZ + 5.0)
		}
		copy(draw.Words[11:14], words[7:10])
		animation := &frameAnim{}
		for i := 0; i < 10; i++ {
			srcY := int16(i)
			if i >= 6 {
				srcY = int16(i - 6)
			}
			srcX := column
			if i >= 6 {
				srcX += 20
			}
			animation.frames[i] = frameAnimKey{
				Next:     int32((i + 1) % 10),
				Duration: 100,
				Words:    [6]int16{srcX, srcY * 20, 20, 20, 10, 10},
			}
		}
		effStartAnimation(animation, draw, 0)
		draw.frameAnim = animation
		object := newSceneObject()
		object.Draw = draw
		if pool != nil {
			object.Image = pool.Image
			object.ImageName = pool.ImageName
		}
		particles = append(particles, &effParticle{Words: words, Object: object})
	}
	return &effParticleEffect{Mode: mode, Parameters: parameters, Pool: pool, Particles: particles, X87: x87}
}

func (e *effParticleEffect) advanceX87(words *[12]uint32, delta uint32, random *effRandom) {
	radians := float64(math.Float32frombits(words[10])) / 180.0 * math.Pi
	d := float32(delta)
	if delta > 500 {
		d = 500
	}
	distance := float32(float64(d) * 10.0 / float64(math.Float32frombits(words[11])))
	for _, pair := range [2]struct {
		index int
		trig  float64
	}{{7, math.Cos(radians)}, {8, math.Sin(radians)}} {
		step := float32(pair.trig * float64(distance))
		words[pair.index] = math.Float32bits(math.Float32frombits(words[pair.index]) + effHundredthX87(float64(step)))
	}
	if math.Float32frombits(words[8]) < 0.0 {
		words[7] = math.Float32bits(effHundredthX87(effUnitX87(random)*120.0 + float64(math.Float32frombits(e.Parameters[0])) - 60.0))
		words[9] = math.Float32bits(effHundredthX87(effUnitX87(random)*float64(effRange(e.Mode)) + float64(math.Float32frombits(e.Parameters[1]))))
		words[8] = math.Float32bits(100.0)
	}
}

func (e *effParticleEffect) advance(delta uint32, random *effRandom) {
	baseX := math.Float32frombits(e.Parameters[0])
	baseZ := math.Float32frombits(e.Parameters[1])
	d := float32(delta)
	if delta > 500 {
		d = 500
	}
	time := d * 10.0
	for _, particle := range e.Particles {
		words := &particle.Words
		if e.X87 {
			e.advanceX87(words, delta, random)
		} else {
			// 原版把弧度先舍入成 f32，再调用双精度 CRT 三角函数。
			radians := float64(math.Float32frombits(words[10]) / 180.0 * math.Pi)
			distance := time / math.Float32frombits(words[11])
			words[7] = math.Float32bits(math.Float32frombits(words[7]) + effHundredth(float32(math.Cos(radians)*float64(distance))))
			words[8] = math.Float32bits(math.Float32frombits(words[8]) + effHundredth(float32(math.Sin(radians)*float64(distance))))
			if math.Float32frombits(words[8]) < 0.0 {
				words[7] = math.Float32bits(effHundredth(effUnit(random)*120.0 + baseX - 60.0))
				words[9] = math.Float32bits(effHundredth(effUnit(random)*effRange(e.Mode) + baseZ))
				words[8] = math.Float32bits(100.0)
			}
		}
		copy(particle.Object.Draw.Words[11:14], words[7:10])
		effAdvanceDrawEffects(particle.Object.Draw, delta)
	}
}

// ---------------- type 4 雨丝 ----------------

type effRainParticle struct {
	Object   *sceneObject
	LastTick uint32
}

type effRainEffect struct {
	Legacy    bool
	Pool      *sceneObject
	Particles []*effRainParticle
	Template  *effSavedEffect
	Words     [6]uint32
	Clock     uint32
	Remainder uint32
}

func effNewRainEffect(words [6]uint32, pool *sceneObject, name [32]byte) *effRainEffect {
	return &effRainEffect{
		Pool:     pool,
		Template: &effSavedEffect{Kind: effSavedRain, Words: words, Name: name},
		Words:    words,
	}
}

func effNewLegacyRainEffect(words [6]uint32, pool *sceneObject, name [32]byte) *effRainEffect {
	e := effNewRainEffect(words, pool, name)
	e.Legacy = true
	e.Template.Kind = effSavedLegacyRain
	return e
}

func (e *effRainEffect) spawn(tick uint32, random *effRandom) {
	limit := 2048
	if e.Legacy {
		limit = 1024
	}
	if len(e.Particles) >= limit || e.Pool.Image == nil {
		return
	}
	mode := e.Words[0]
	var xOffset float64
	if e.Legacy {
		xOffset = -5.0
	} else {
		switch mode & 0xf0 {
		case 0:
			xOffset = -50.0
		case 0x10:
			xOffset = 0.0
		case 0x20:
			xOffset = -100.0
		case 0x30:
			xOffset = 50.0
		case 0x40:
			xOffset = -150.0
		case 0x50:
			xOffset = -15.0
		case 0x60:
			xOffset = -85.0
		case 0x70:
			xOffset = -25.0
		case 0x80:
			xOffset = -75.0
		case 0xa0:
			xOffset = -78.0
		default:
			xOffset = -50.0
		}
	}
	span := 100.0
	if e.Legacy {
		span = 10.0
	}
	x := float32(effUnitX87(random)*span + xOffset)
	depthMode := (mode >> 8) & 0xf
	depthSpan := 50.0
	if e.Legacy {
		depthSpan = 10.0
	} else if depthMode == 0 {
		depthSpan = 100.0
	}
	depthOffset := 0.0
	if !e.Legacy && depthMode != 0 {
		depthOffset = float64(depthMode-1) * 10.0
	}
	z := float32(effUnitX87(random)*depthSpan + depthOffset)
	angle := math.Float32frombits(e.Words[3])
	draw := newDrawState()
	draw.Words[0] = 2
	copy(draw.Words[2:8], []uint32{0, 0, 6, 112, 3, 112})
	height := float32(150.0)
	if e.Legacy {
		height = 6.0
	}
	copy(draw.Words[11:14], []uint32{math.Float32bits(x), math.Float32bits(height), math.Float32bits(z)})
	if e.Legacy {
		draw.Words[15] = math.Float32bits(3.0 + float32(mode&3))
		draw.Words[16] = math.Float32bits(3.0)
	} else {
		draw.Words[15] = math.Float32bits(20.5 + float32(mode&3)*10.0)
		draw.Words[16] = math.Float32bits(20.0)
	}
	draw.Words[20] = effUnsignedAbs((effTruncate(angle)+360)%360) * 100
	object := newSceneObject()
	object.Draw = draw
	object.Image = e.Pool.Image
	object.ImageName = e.Pool.ImageName
	e.Particles = append(e.Particles, &effRainParticle{Object: object, LastTick: tick})
}

func (e *effRainEffect) advance(delta uint32, random *effRandom) {
	e.Clock += delta
	remainder := e.Remainder + delta
	if remainder > 1000 {
		remainder = 1000
	}
	e.Remainder = remainder
	interval := e.Words[5]
	for e.Remainder > interval {
		if interval == 0 {
			// 原版会死循环；参数校验保证 interval>0，这里只是防御。
			break
		}
		tick := e.Clock + interval - e.Remainder
		e.spawn(tick, random)
		if !e.Legacy && e.Words[0]&0x1000 != 0 {
			e.spawn(tick, random)
		}
		e.Remainder -= interval
	}
	angle := math.Float32frombits(e.Words[3])
	speed := float64(math.Float32frombits(e.Words[4]))
	divisor := 250.0
	if e.Legacy {
		divisor = 1000.0
	}
	for _, particle := range e.Particles {
		draw := particle.Object.Draw
		distance := float32(float64(e.Clock-particle.LastTick) * speed / divisor)
		var dx, dy float32
		if angle == 0.0 {
			dy = distance
		} else {
			radians := float64(angle+90.0) / 180.0 * math.Pi
			dx = float32(math.Cos(radians) * float64(distance))
			dy = float32(math.Sin(radians) * float64(distance))
		}
		draw.Words[11] = math.Float32bits(math.Float32frombits(draw.Words[11]) + dx)
		draw.Words[12] = math.Float32bits(math.Float32frombits(draw.Words[12]) - dy)
		particle.LastTick = e.Clock
	}
	floor := float32(-50.0)
	if e.Legacy {
		floor = 0.0
	}
	kept := e.Particles[:0]
	for _, p := range e.Particles {
		if math.Float32frombits(p.Object.Draw.Words[12]) > floor {
			kept = append(kept, p)
		}
	}
	e.Particles = kept
}

// ---------------- cmvs-20070119 type 3 雪花 ----------------

type effLegacyFlake struct {
	Object   *sceneObject
	Duration float32
}

type effLegacyFlakes struct {
	Pool      *sceneObject
	Particles []*effLegacyFlake
	Template  *effSavedEffect
}

func effNewLegacyFlakes(words [4]uint32, pool *sceneObject, name [32]byte, random *effRandom) *effLegacyFlakes {
	baseZ := math.Float32frombits(words[1])
	duration := math.Float32frombits(words[2])
	particles := make([]*effLegacyFlake, 0, words[3])
	for i := uint32(0); i < words[3]; i++ {
		x := float32(effUnitX87(random)*10.0 - 5.0)
		z := float32(effUnitX87(random)*10.0 + float64(baseZ))
		y := float32(effUnitX87(random) * 10.0)
		// 保留 x87 写手的显式 float 存储点。
		spread := float32(float64(duration) / 5.0)
		offset := float32(effUnitX87(random)*float64(spread) - float64(spread)*0.5)
		flakeDuration := float32(float64(duration) + float64(offset))
		draw := newDrawState()
		draw.Words[0] = 2
		copy(draw.Words[2:8], []uint32{0, 0, 32, 32, 16, 16})
		copy(draw.Words[11:14], []uint32{math.Float32bits(x), math.Float32bits(y), math.Float32bits(z)})
		draw.Words[15] = math.Float32bits(3.0 + float32(words[0]&3))
		draw.Words[16] = math.Float32bits(3.0)
		object := newSceneObject()
		object.Draw = draw
		object.Image = pool.Image
		object.ImageName = pool.ImageName
		particles = append(particles, &effLegacyFlake{Object: object, Duration: flakeDuration})
	}
	return &effLegacyFlakes{
		Pool:      pool,
		Particles: particles,
		Template: &effSavedEffect{
			Kind:  effSavedLegacyFlakes,
			Words: [6]uint32{words[0], words[1], words[2], words[3]},
			Name:  name,
		},
	}
}

func (e *effLegacyFlakes) advance(delta uint32) {
	d := delta
	if d > 500 {
		d = 500
	}
	for _, p := range e.Particles {
		draw := p.Object.Draw
		step := float32(float64(d) * 10.0 / float64(p.Duration))
		y := float32(float64(math.Float32frombits(draw.Words[12])) - float64(step))
		// 严格小于 0 才回绕，且即使一次跨两圈也只回绕一次。
		if y < 0.0 {
			y = float32(float64(y) + 10.0)
		}
		draw.Words[12] = math.Float32bits(y)
	}
}

// ---------------- 绘制条目收集 ----------------

// effDrawSink 汇总一帧内效果产生的绘制条目，对应 Rust scene_render 里
// 普通对象队列、世界四边形队列与 billboard 队列的分流。
type effDrawSink struct {
	Objects    []drawItem
	Quads      []effWorldQuad
	Billboards []effBillboard
	seq        int
}

// addObject 只收集已显示、带绘制状态且确有可见内容的对象，与 collect 的过滤一致。
func (s *effDrawSink) addObject(o *sceneObject) {
	if o == nil || !o.Shown || o.Draw == nil {
		return
	}
	d := o.Draw
	if o.Image == nil && d.Words[14] == 0 && o.MoviePath == "" {
		return
	}
	s.seq++
	s.Objects = append(s.Objects, drawItem{obj: o, layer: int32(d.Words[10]), seq: s.seq})
}

func (e *effParticleEffect) appendDraw(s *effDrawSink) {
	for _, p := range e.Particles {
		s.addObject(p.Object)
	}
}

func (e *effCollisionEffect) appendDraw(s *effDrawSink) {
	for _, p := range e.Particles {
		s.addObject(p.Object)
	}
}

func (e *effFallingEffect) appendDraw(s *effDrawSink) {
	if e.Image == nil {
		return
	}
	for _, p := range e.Particles {
		if p.Opacity == 0 {
			continue
		}
		s.Billboards = append(s.Billboards, effBillboard{
			Image:    e.Image,
			Position: p.position(),
			HalfSize: [2]float32{0.1, 0.1},
			Alpha:    p.Opacity,
		})
	}
}

func (e *effFragmentEffect) appendDraw(s *effDrawSink) {
	if e.Pool == nil || !e.Pool.Shown {
		return
	}
	s.addObject(e.Pool)
	for _, f := range e.Fragments {
		if f.Object.Image == nil {
			effBindImage(f.Object, effObjectImage(e.Pool))
		}
		s.addObject(f.Object)
	}
}

func (e *effRainEffect) appendDraw(s *effDrawSink) {
	for _, p := range e.Particles {
		s.addObject(p.Object)
	}
}

func (e *effLegacyFlakes) appendDraw(s *effDrawSink) {
	for _, p := range e.Particles {
		s.addObject(p.Object)
	}
}

// ---------------- 效果池（四个独立于 256 场景槽的效果槽） ----------------

type effPool struct {
	LegacyFlakes map[uint8]*effLegacyFlakes
	Rain         map[uint8]*effRainEffect
	Particles    map[uint8]*effParticleEffect
	Falling      map[uint8]*effFallingEffect
	Collision    map[uint8]*effCollisionEffect
	Fragments    map[uint8]*effFragmentEffect
	Legacy       map[uint8]effLegacyEffect
}

func effNewPool() *effPool {
	return &effPool{
		LegacyFlakes: make(map[uint8]*effLegacyFlakes),
		Rain:         make(map[uint8]*effRainEffect),
		Particles:    make(map[uint8]*effParticleEffect),
		Falling:      make(map[uint8]*effFallingEffect),
		Collision:    make(map[uint8]*effCollisionEffect),
		Fragments:    make(map[uint8]*effFragmentEffect),
		Legacy:       make(map[uint8]effLegacyEffect),
	}
}

// allCollisionFading 对应 effects.rs 里的短路：全部淡变池时不必收集碰撞平面。
func (p *effPool) allCollisionFading() bool {
	for _, e := range p.Collision {
		if !e.isFading() {
			return false
		}
	}
	return true
}

// advance 按四个原始槽位顺序推进混合类型池，保证共享 CRT 随机数的消耗顺序一致。
func (p *effPool) advance(delta uint32, ctx *effContext, triangles []effTriangle) {
	for slot := uint8(0); slot < 4; slot++ {
		if e := p.LegacyFlakes[slot]; e != nil {
			e.advance(delta)
		}
		if e := p.Rain[slot]; e != nil {
			e.advance(delta, ctx.Random)
		}
		if e := p.Particles[slot]; e != nil {
			e.advance(delta, ctx.Random)
		}
		if e := p.Falling[slot]; e != nil {
			e.advance(delta, ctx.View)
		}
		if e := p.Collision[slot]; e != nil {
			e.advance(delta, triangles, ctx.Random)
		}
		if e := p.Fragments[slot]; e != nil {
			e.advance(delta)
		}
	}
}

// advanceLegacy 对应 legacy.rs 的 advance_legacy_effects：先相机视图运动，再逐槽推进。
func (p *effPool) advanceLegacy(delta uint32, ctx *effContext) error {
	for slot := uint8(0); slot < 4; slot++ {
		effect := p.Legacy[slot]
		if effect == nil {
			continue
		}
		if err := effect.effAdvance(delta, ctx); err != nil {
			return err
		}
	}
	return nil
}

// hasSlot 对应 has_effect_slot：各类型的映射共享四个引擎槽位。
func (p *effPool) hasSlot(slot uint8) bool {
	if _, ok := p.LegacyFlakes[slot]; ok {
		return true
	}
	if _, ok := p.Rain[slot]; ok {
		return true
	}
	if _, ok := p.Particles[slot]; ok {
		return true
	}
	if _, ok := p.Falling[slot]; ok {
		return true
	}
	if _, ok := p.Collision[slot]; ok {
		return true
	}
	if _, ok := p.Fragments[slot]; ok {
		return true
	}
	_, ok := p.Legacy[slot]
	return ok
}

func (p *effPool) hasEffectPools() bool {
	for slot := uint8(0); slot < 4; slot++ {
		if p.hasSlot(slot) {
			return true
		}
	}
	return false
}

// releaseLegacy 复刻 0x418aa0 析构器对设备资源的副作用：释放预载声音，
// 走路效果还要停止通道 1。
func (p *effPool) releaseLegacy(slot uint8, audio effAudioSink) error {
	var sounds []uint8
	stop := false
	switch p.Legacy[slot].(type) {
	case *effWalk:
		sounds = []uint8{16, 17, 18, 19, 20}
		stop = true
	case *effMagic:
		sounds = []uint8{16}
	case *effSprites:
		sounds = []uint8{16, 17}
	case *effCircle:
		sounds = []uint8{16, 17}
	default:
		return nil
	}
	if audio == nil {
		return fmt.Errorf("destroying an effect with prepared sounds needs audio")
	}
	for _, sound := range sounds {
		if err := audio.ReleasePreloaded(sound); err != nil {
			return err
		}
	}
	if stop {
		return audio.Stop(1)
	}
	return nil
}

// replaceSlot 对应 replace_effect_slot（0x418aa0）：先跑旧对象析构器，再清空所有映射。
func (p *effPool) replaceSlot(slot uint8, audio effAudioSink) error {
	if err := p.releaseLegacy(slot, audio); err != nil {
		return err
	}
	delete(p.LegacyFlakes, slot)
	delete(p.Rain, slot)
	delete(p.Particles, slot)
	delete(p.Falling, slot)
	delete(p.Collision, slot)
	delete(p.Fragments, slot)
	delete(p.Legacy, slot)
	return nil
}

// releaseLegacyAudio 在安装存档前释放旧场景的设备资源，失败时保留槽位以便重试。
func (p *effPool) releaseLegacyAudio(audio effAudioSink) error {
	for slot := uint8(0); slot < 4; slot++ {
		if _, ok := p.Legacy[slot]; !ok {
			continue
		}
		if err := p.releaseLegacy(slot, audio); err != nil {
			return err
		}
	}
	return nil
}

// releaseLegacyEffects 用于 RESET 或丢弃旧场景的读档。
func (p *effPool) releaseLegacyEffects(audio effAudioSink) error {
	if err := p.releaseLegacyAudio(audio); err != nil {
		return err
	}
	p.Legacy = make(map[uint8]effLegacyEffect)
	return nil
}

// ---------------- 效果池存档/读档（snapshot.rs） ----------------

type effEffectRecord struct {
	Slot  uint16
	Bytes []byte
}

func effSortedSlots(m map[uint8]bool) []int {
	slots := make([]int, 0, len(m))
	for slot := range m {
		slots = append(slots, int(slot))
	}
	for i := 1; i < len(slots); i++ {
		for j := i; j > 0 && slots[j] < slots[j-1]; j-- {
			slots[j], slots[j-1] = slots[j-1], slots[j]
		}
	}
	return slots
}

func (p *effPool) savedEffectPools(legacy bool) ([]effEffectRecord, error) {
	if !legacy && len(p.Legacy) != 0 {
		return nil, fmt.Errorf("snapshots of cmvs-20070119 legacy effect slots are not implemented")
	}
	records := make(map[uint16][]byte)
	for slot, effect := range p.Legacy {
		if slot >= 4 {
			return nil, fmt.Errorf("legacy effect slot exceeds 3")
		}
		kind := effect.effKind()
		records[uint16(slot)] = []byte{1, 0, byte(kind), byte(kind >> 8)}
	}
	insert := func(slot uint8, template *effSavedEffect) error {
		if template == nil {
			return fmt.Errorf("particle creation template is unavailable")
		}
		if slot >= 4 {
			return fmt.Errorf("saved particle slots overlap or exceed 0..3")
		}
		if _, ok := records[uint16(slot)]; ok {
			return fmt.Errorf("saved particle slots overlap or exceed 0..3")
		}
		bytes, err := template.encode()
		if err != nil {
			return err
		}
		records[uint16(slot)] = bytes
		return nil
	}
	seen := map[uint8]bool{}
	for slot := range p.LegacyFlakes {
		seen[slot] = true
	}
	for _, slot := range effSortedSlots(seen) {
		if err := insert(uint8(slot), p.LegacyFlakes[uint8(slot)].Template); err != nil {
			return nil, err
		}
	}
	seen = map[uint8]bool{}
	for slot := range p.Rain {
		seen[slot] = true
	}
	for _, slot := range effSortedSlots(seen) {
		if err := insert(uint8(slot), p.Rain[uint8(slot)].Template); err != nil {
			return nil, err
		}
	}
	seen = map[uint8]bool{}
	for slot := range p.Falling {
		seen[slot] = true
	}
	for _, slot := range effSortedSlots(seen) {
		if err := insert(uint8(slot), p.Falling[uint8(slot)].Template); err != nil {
			return nil, err
		}
	}
	seen = map[uint8]bool{}
	for slot := range p.Particles {
		seen[slot] = true
	}
	for _, slot := range effSortedSlots(seen) {
		if err := insert(uint8(slot), p.Particles[uint8(slot)].Template); err != nil {
			return nil, err
		}
	}
	seen = map[uint8]bool{}
	for slot := range p.Collision {
		seen[slot] = true
	}
	for _, slot := range effSortedSlots(seen) {
		if err := insert(uint8(slot), p.Collision[uint8(slot)].Template); err != nil {
			return nil, err
		}
	}
	seen = map[uint8]bool{}
	for slot := range p.Fragments {
		seen[slot] = true
	}
	for _, slot := range effSortedSlots(seen) {
		if err := insert(uint8(slot), &effSavedEffect{Kind: effSavedFragments}); err != nil {
			return nil, err
		}
	}
	out := make([]effEffectRecord, 0, len(records))
	for slot := uint16(0); slot < 4; slot++ {
		if b, ok := records[slot]; ok {
			out = append(out, effEffectRecord{Slot: slot, Bytes: b})
		}
	}
	return out, nil
}

// effLoadEffectPools 只构造候选池；调用方在整份存档校验通过后才提交随机数与场景。
func effLoadEffectPools(records []effEffectRecord, load effImageLoader, random *effRandom, budget *int, x87 bool) (*effPool, error) {
	templates := make(map[uint16]*effSavedEffect)
	for _, record := range records {
		if record.Slot >= 4 {
			return nil, fmt.Errorf("saved particle slots overlap or exceed 0..3")
		}
		if _, ok := templates[record.Slot]; ok {
			return nil, fmt.Errorf("saved particle slots overlap or exceed 0..3")
		}
		template, err := effDecodeSavedEffect(record.Bytes)
		if err != nil {
			return nil, err
		}
		templates[record.Slot] = template
	}
	pool := effNewPool()
	seen := map[uint8]bool{}
	for slot := range templates {
		seen[uint8(slot)] = true
	}
	for _, rawSlot := range effSortedSlots(seen) {
		slot := uint8(rawSlot)
		template := templates[uint16(slot)]
		if template.Kind == effSavedFragments {
			// 0x140043120 没有 type-8 分支：类型被重置为零。
			continue
		}
		var image *effImage
		if load != nil {
			var err error
			image, err = load(template.imageName())
			if err != nil {
				return nil, err
			}
		}
		if image != nil && image.Pixels != nil {
			size := len(image.Pixels.RGBA)
			if budget != nil {
				if *budget < size {
					return nil, fmt.Errorf("saved particle images exceed the restore budget")
				}
				*budget -= size
			}
		}
		poolObject := newSceneObject()
		effBindImage(poolObject, image)
		switch template.Kind {
		case effSavedLegacyFlakes:
			legacyWords := [4]uint32{template.Words[0], template.Words[1], template.Words[2], template.Words[3]}
			effect := effNewLegacyFlakes(legacyWords, poolObject, template.Name, random)
			effect.Template = template
			pool.LegacyFlakes[slot] = effect
		case effSavedRain, effSavedLegacyRain:
			var effect *effRainEffect
			if template.Kind == effSavedLegacyRain {
				effect = effNewLegacyRainEffect(template.Words, poolObject, template.Name)
			} else {
				effect = effNewRainEffect(template.Words, poolObject, template.Name)
			}
			effect.Template = template
			pool.Rain[slot] = effect
		case effSavedFalling:
			effect := effNewFallingEffect([4]uint32{template.Words[0], template.Words[1], template.Words[2], template.Words[3]}, template.Words[4], template.Words[5] != 0, image, random, x87)
			effect.Template = template
			pool.Falling[slot] = effect
		case effSavedParticles:
			effect := effNewParticleEffect(template.Words[0], [4]uint32{template.Words[1], template.Words[2], template.Words[3], template.Words[4]}, template.Words[5], poolObject, random, x87)
			effect.Template = template
			pool.Particles[slot] = effect
		case effSavedCollision, effSavedFadingParticles:
			effect := effNewCollisionEffect(template.Words[0], [2]uint32{template.Words[1], template.Words[2]}, template.Words[3], poolObject, random, x87)
			if template.Kind == effSavedFadingParticles {
				// 0x425850 经 0x432500 重建 type 7，淡变时钟重新开始。
				effect.Fade = effNewParticleFade(template.Words[0])
			}
			effect.Template = template
			pool.Collision[slot] = effect
		}
	}
	return pool, nil
}
