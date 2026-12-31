// 对应 Rust: crates/cmvs-core/src/format/snapshot/visual/draw.rs
//   - crates/cmvs-core/src/format/snapshot/visual/collision.rs
//
// 实现范围：
//   - draw.rs：draw 状态块 0x780（写入器 0x14001eef0、读取器 0x14001f080）及其
//     0x793 帧动画与运动轨道。解码保留保存的 +84 淡入因子；装载器把它重置为
//     256 的动作在宿主重建时做（resetDrawTransients）。
//   - collision.rs：0x749 碰撞网格（Aoitori 0x140042cf0/0x140042d50；
//     ROOT 0x14003e5a0/0x14003e600）。
//
// 轨道按写入器字段顺序：0x790 缩放 +112、0x791 旋转 +120、0x792 不透明度 +128、
// 0x793 帧 +136、0x794 XY +144、0x795 XYZ +152。每个体是 u16 版本 1 加轨道对象
// 的内存镜像；读取器不加检查地拷回，这里按 Rust 的做法检查 setter 能保证的范围。
// 从未启动的轨道留下的未初始化头字按零写出。
//
// 边界：DrawState 与各轨道/运动类型是 render::scene 在快照层用到的字段投影，
// 定义在本文件；AnimationFrame 的字是 i16（记录里按 u16 读写）。
package format

import (
	"fmt"
	"math"
)

// 对象大小：0x140024b00、0x1400267a0、0x140024f00、0x1400253e0 的分配大小。
const (
	scaleSize    = 0xb8
	opacitySize  = 0x94
	positionSize = 0x114
	worldSize    = 0xdc
)

// 有符号上界（Rust i16::MAX / i32::MAX），避免依赖各 Go 版本的 math 整型常量。
const (
	snapshotMaxI16 = 1<<15 - 1
	snapshotMaxI32 = 1<<31 - 1
)

// 轨道键数（render/scene 各模块常量）。
const (
	ScaleKeys       = 8
	OpacityKeys     = 8
	PositionKeys    = 16
	RotationKeys    = 8
	WorldMotionKeys = 8
	AnimationFrames = 64
)

// ScaleKey 对应 Rust ScaleKey。
type ScaleKey struct {
	Next     int32
	XY       [2]uint32
	Mode     uint32
	Duration uint32
}

// ScalePlayback 对应 Rust ScalePlayback。
type ScalePlayback struct {
	Start   uint32
	Current uint32
	Elapsed uint32
}

// ScaleMotion 对应 Rust ScaleMotion。
type ScaleMotion struct {
	Base     [2]uint32
	Playback *ScalePlayback
	Keys     [ScaleKeys]ScaleKey
}

// RotationKey 对应 Rust RotationKey。
type RotationKey struct {
	Next     int32
	Value    int32
	Mode     uint32
	Duration uint32
}

// RotationTrack 对应 Rust RotationTrack。
type RotationTrack struct {
	Playing bool
	Base    int32
	Start   uint32
	Current uint32
	Elapsed uint32
	Keys    [RotationKeys]RotationKey
}

// OpacityKey 对应 Rust OpacityKey。
type OpacityKey struct {
	Next     int32
	Value    int32
	Hold     uint32
	Duration uint32
}

// OpacityTrack 对应 Rust OpacityTrack。
type OpacityTrack struct {
	Playing bool
	Base    int32
	Start   uint32
	Current uint32
	Elapsed uint32
	Keys    [OpacityKeys]OpacityKey
}

// PositionKey 对应 Rust PositionKey。
type PositionKey struct {
	Next     int32
	XY       [2]int16
	Mode     uint32
	Duration uint32
}

// PositionPlayback 对应 Rust PositionPlayback。
type PositionPlayback struct {
	Base    [2]int16
	Start   uint32
	Current uint32
	Elapsed uint32
}

// PositionMotion 对应 Rust PositionMotion。
type PositionMotion struct {
	Playback *PositionPlayback
	Keys     [PositionKeys]PositionKey
}

// MotionKey 对应 Rust MotionKey（世界坐标 XYZ）。
type MotionKey struct {
	Next     int32
	XYZ      [3]uint32
	Mode     uint32
	Duration uint32
}

// MotionPlayback 对应 Rust MotionPlayback。
type MotionPlayback struct {
	Base    [3]uint32
	Start   uint32
	Current uint32
	Elapsed uint32
}

// WorldMotion 对应 Rust WorldMotion。
type WorldMotion struct {
	// Legacy20070119 标记 cmvs-20070119 的旧正弦语义。
	Legacy20070119 bool
	Playback       *MotionPlayback
	Keys           [WorldMotionKeys]MotionKey
}

// AnimationFrame 对应 Rust AnimationFrame。
type AnimationFrame struct {
	// Next 是下一帧下标；负数结束动画，-2 还标记所属对象待销毁。
	Next int32
	// Words 是源矩形 [x, y, width, height] 与绘制原点 [ox, oy]。
	Words    [6]int16
	Duration uint32
}

// Animation 对应 Rust Animation。
type Animation struct {
	Playing bool
	Start   uint32
	Current uint32
	Elapsed uint32
	Frames  [AnimationFrames]AnimationFrame
}

// DrawState 对应 Rust render::scene::DrawState 的快照相关子集。
type DrawState struct {
	Words           [22]uint32
	TextureMode     uint32
	TextureSubtract uint32
	DepthBias       uint32
	ScaleMotion     *ScaleMotion
	RotationTrack   *RotationTrack
	OpacityTrack    *OpacityTrack
	Animation       *Animation
	PositionMotion  *PositionMotion
	WorldMotion     *WorldMotion
}

// AnimationSnapshotFormat 对应 Rust AnimationSnapshotFormat：0x793 的 v1（32 帧）/v2（64 帧）。
type AnimationSnapshotFormat int

const (
	AnimationFormatV1 AnimationSnapshotFormat = iota
	AnimationFormatV2
)

// AnimationFormatForLayout 对应 Rust for_layout：窄表布局用 v1，其余 v2。
func AnimationFormatForLayout(layout SnapshotLayout) AnimationSnapshotFormat {
	if layout.OldTables() {
		return AnimationFormatV1
	}
	return AnimationFormatV2
}

// Version 返回记录版本（1/2）。
func (f AnimationSnapshotFormat) Version() uint16 {
	if f == AnimationFormatV1 {
		return 1
	}
	return 2
}

// FrameCount 返回帧数（32/64）。
func (f AnimationSnapshotFormat) FrameCount() int {
	if f == AnimationFormatV1 {
		return 32
	}
	return 64
}

// DecodeDraw 对应 Rust draw::decode（默认 TextV3；Rust 里仅 #[cfg(test)]）。
func DecodeDraw(bytes []byte) (*DrawState, error) {
	return decodeDrawWithLayout(bytes, SnapshotTextV3)
}

// decodeDrawWithLayout 对应 Rust draw::decode_with_layout（pub(super)）。
func decodeDrawWithLayout(bytes []byte, layout SnapshotLayout) (*DrawState, error) {
	legacy := layout == SnapshotTextV1SceneLegacy
	textV1SceneV1 := layout == SnapshotTextV1SceneV1
	r := NewReader(bytes)
	version, err := r.U16()
	if err != nil {
		return nil, err
	}
	second, err := r.U16()
	if err != nil {
		return nil, err
	}
	wantVersion := uint16(4)
	if legacy {
		wantVersion = 1
	} else if textV1SceneV1 {
		wantVersion = 3
	}
	if version != wantVersion || second != 0 {
		return nil, fmt.Errorf("unsupported snapshot draw version")
	}
	wordList, err := r.Words(22)
	if err != nil {
		return nil, err
	}
	var extra [6]uint32
	if !legacy {
		if textV1SceneV1 {
			v3, err := r.Words(5)
			if err != nil {
				return nil, err
			}
			copy(extra[:5], v3)
		} else {
			v6, err := r.Words(6)
			if err != nil {
				return nil, err
			}
			copy(extra[:], v6)
		}
	}
	if extra[1] != 0 || extra[2] != 0 || extra[3] != 0 {
		return nil, fmt.Errorf("unsupported snapshot draw extra fields")
	}
	out := &DrawState{
		TextureMode:     extra[0],
		TextureSubtract: extra[4],
		DepthBias:       extra[5],
	}
	copy(out.Words[:], wordList)
	if p, ok := r.Peek(); ok && p == 0x790 {
		if _, err := r.U16(); err != nil {
			return nil, err
		}
		body, err := r.Chunk()
		if err != nil {
			return nil, err
		}
		if out.ScaleMotion, err = decodeScale(body); err != nil {
			return nil, err
		}
	}
	if p, ok := r.Peek(); ok && p == 0x791 {
		if _, err := r.U16(); err != nil {
			return nil, err
		}
		body, err := r.Chunk()
		if err != nil {
			return nil, err
		}
		if out.RotationTrack, err = decodeRotation(body, legacy); err != nil {
			return nil, err
		}
	}
	if p, ok := r.Peek(); ok && p == 0x792 {
		if _, err := r.U16(); err != nil {
			return nil, err
		}
		body, err := r.Chunk()
		if err != nil {
			return nil, err
		}
		if out.OpacityTrack, err = decodeOpacity(body); err != nil {
			return nil, err
		}
	}
	if p, ok := r.Peek(); ok && p == 0x793 {
		if _, err := r.U16(); err != nil {
			return nil, err
		}
		body, err := r.Chunk()
		if err != nil {
			return nil, err
		}
		if out.Animation, err = decodeAnimation(body, AnimationFormatForLayout(layout)); err != nil {
			return nil, err
		}
	}
	if p, ok := r.Peek(); ok && p == 0x794 {
		if _, err := r.U16(); err != nil {
			return nil, err
		}
		body, err := r.Chunk()
		if err != nil {
			return nil, err
		}
		if out.PositionMotion, err = decodePosition(body); err != nil {
			return nil, err
		}
	}
	if p, ok := r.Peek(); ok && p == 0x795 {
		if _, err := r.U16(); err != nil {
			return nil, err
		}
		body, err := r.Chunk()
		if err != nil {
			return nil, err
		}
		if out.WorldMotion, err = decodeWorld(body, layout.OldTables(), legacy); err != nil {
			return nil, err
		}
	}
	if p, ok := r.Peek(); ok && p >= 0x790 && p <= 0x795 {
		return nil, fmt.Errorf("snapshot draw track is out of order or duplicated")
	}
	term, err := r.U16()
	if err != nil {
		return nil, err
	}
	if term != 0x7789 {
		return nil, fmt.Errorf("invalid snapshot draw terminator")
	}
	if err := r.Finish(); err != nil {
		return nil, err
	}
	return out, nil
}

// resetDrawTransients 对应 Rust draw::reset_transients：装载器 0x14001f080
// 丢弃捕获的瞬时淡入因子（+84，即 words[21]）。
func resetDrawTransients(draw *DrawState) {
	draw.Words[21] = 256
}

// CloneDrawState 深拷贝 draw 状态，对应 Rust DrawState: Clone。
// Snapshot 记录在恢复时可被重置（reset_transients），必须与保存记录分离。
func CloneDrawState(d *DrawState) *DrawState {
	if d == nil {
		return nil
	}
	out := *d
	if d.ScaleMotion != nil {
		m := *d.ScaleMotion
		if d.ScaleMotion.Playback != nil {
			p := *d.ScaleMotion.Playback
			m.Playback = &p
		}
		out.ScaleMotion = &m
	}
	if d.RotationTrack != nil {
		t := *d.RotationTrack
		out.RotationTrack = &t
	}
	if d.OpacityTrack != nil {
		t := *d.OpacityTrack
		out.OpacityTrack = &t
	}
	if d.Animation != nil {
		a := *d.Animation
		out.Animation = &a
	}
	if d.PositionMotion != nil {
		m := *d.PositionMotion
		if d.PositionMotion.Playback != nil {
			p := *d.PositionMotion.Playback
			m.Playback = &p
		}
		out.PositionMotion = &m
	}
	if d.WorldMotion != nil {
		m := *d.WorldMotion
		if d.WorldMotion.Playback != nil {
			p := *d.WorldMotion.Playback
			m.Playback = &p
		}
		out.WorldMotion = &m
	}
	return &out
}

// EncodeDraw 对应 Rust draw::encode（默认 TextV3；Rust 里仅 #[cfg(test)]）。
func EncodeDraw(draw *DrawState) ([]byte, error) {
	return encodeDrawWithLayout(draw, SnapshotTextV3)
}

// encodeDrawWithLayout 对应 Rust draw::encode_with_layout（decode 的逆）。
func encodeDrawWithLayout(draw *DrawState, layout SnapshotLayout) ([]byte, error) {
	legacy := layout == SnapshotTextV1SceneLegacy
	textV1SceneV1 := layout == SnapshotTextV1SceneV1
	if legacy && (draw.TextureMode != 0 || draw.TextureSubtract != 0 || draw.DepthBias != 0) {
		return nil, fmt.Errorf("draw v1 has no extra texture fields")
	}
	if textV1SceneV1 && draw.DepthBias != 0 {
		return nil, fmt.Errorf("draw v3 has no depth bias field")
	}
	out := make([]byte, 0, 128)
	version := uint16(4)
	if legacy {
		version = 1
	} else if textV1SceneV1 {
		version = 3
	}
	out = append(out, byte(version), byte(version>>8), 0, 0)
	for _, word := range draw.Words {
		out = append(out, byte(word), byte(word>>8), byte(word>>16), byte(word>>24))
	}
	extra := []uint32{draw.TextureMode, 0, 0, 0, draw.TextureSubtract, draw.DepthBias}
	count := 6
	if legacy {
		count = 0
	} else if textV1SceneV1 {
		count = 5
	}
	for _, word := range extra[:count] {
		out = append(out, byte(word), byte(word>>8), byte(word>>16), byte(word>>24))
	}
	if scale := draw.ScaleMotion; scale != nil {
		p := scale.Playback
		present, start, current, elapsed := uint32(0), uint32(0), uint32(0), uint32(0)
		if p != nil {
			present, start, current, elapsed = 1, p.Start, p.Current, p.Elapsed
		}
		wordList := []uint32{present, scale.Base[0], scale.Base[1], start, current, elapsed}
		for _, k := range scale.Keys {
			wordList = append(wordList, uint32(k.Next), k.XY[0], k.XY[1], k.Mode, k.Duration)
		}
		putTrack(&out, 0x790, wordList)
	}
	if rotation := draw.RotationTrack; rotation != nil {
		wordList := []uint32{
			boolWord(rotation.Playing),
			uint32(rotation.Base),
			rotation.Start,
			rotation.Current,
			rotation.Elapsed,
		}
		for _, k := range rotation.Keys {
			wordList = append(wordList, uint32(k.Next), uint32(k.Value), k.Mode, k.Duration)
		}
		putTrack(&out, 0x791, wordList)
	}
	if opacity := draw.OpacityTrack; opacity != nil {
		wordList := []uint32{
			boolWord(opacity.Playing),
			uint32(opacity.Base),
			opacity.Start,
			opacity.Current,
			opacity.Elapsed,
		}
		for _, k := range opacity.Keys {
			wordList = append(wordList, uint32(k.Next), uint32(k.Value), k.Hold, k.Duration)
		}
		putTrack(&out, 0x792, wordList)
	}
	if animation := draw.Animation; animation != nil {
		format := AnimationFormatForLayout(layout)
		count := format.FrameCount()
		if format == AnimationFormatV1 {
			for _, f := range animation.Frames[32:] {
				if f != (AnimationFrame{}) {
					return nil, fmt.Errorf("animation v1 supports only 32 frames")
				}
			}
			if animation.Playing && (animation.Start >= 32 || animation.Current >= 32) {
				return nil, fmt.Errorf("animation v1 supports only 32 frames")
			}
			for _, f := range animation.Frames[:32] {
				if f.Next >= 32 {
					return nil, fmt.Errorf("animation v1 supports only 32 frames")
				}
			}
		}
		body := []byte{byte(format.Version()), byte(format.Version() >> 8)}
		for _, word := range []uint32{
			boolWord(animation.Playing),
			animation.Start,
			animation.Current,
			animation.Elapsed,
		} {
			body = append(body, byte(word), byte(word>>8), byte(word>>16), byte(word>>24))
		}
		for _, frame := range animation.Frames[:count] {
			v := uint32(frame.Next)
			body = append(body, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
			for _, word := range frame.Words {
				u := uint16(word)
				body = append(body, byte(u), byte(u>>8))
			}
			v = frame.Duration
			body = append(body, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
		}
		out = append(out, 0x93, 0x07)
		n := uint32(len(body))
		out = append(out, byte(n), byte(n>>8), byte(n>>16), byte(n>>24))
		out = append(out, body...)
	}
	packed := func(xy [2]int16) uint32 {
		return uint32(uint16(xy[0])) | uint32(uint16(xy[1]))<<16
	}
	if position := draw.PositionMotion; position != nil {
		p := position.Playback
		present, base, start, current, elapsed := uint32(0), uint32(0), uint32(0), uint32(0), uint32(0)
		if p != nil {
			present, base, start, current, elapsed = 1, packed(p.Base), p.Start, p.Current, p.Elapsed
		}
		wordList := []uint32{present, base, start, current, elapsed}
		for _, k := range position.Keys {
			wordList = append(wordList, uint32(k.Next), packed(k.XY), k.Mode, k.Duration)
		}
		putTrack(&out, 0x794, wordList)
	}
	if world := draw.WorldMotion; world != nil {
		if world.Legacy20070119 != legacy {
			return nil, fmt.Errorf("world motion semantics disagree with snapshot layout")
		}
		p := world.Playback
		base := [3]uint32{}
		present, start, current, elapsed := uint32(0), uint32(0), uint32(0), uint32(0)
		if p != nil {
			base = p.Base
			present, start, current, elapsed = 1, p.Start, p.Current, p.Elapsed
		}
		wordList := []uint32{present, base[0], base[1], base[2], start, current, elapsed}
		for _, k := range world.Keys {
			wordList = append(wordList, uint32(k.Next), k.XYZ[0], k.XYZ[1], k.XYZ[2], k.Mode, k.Duration)
		}
		putTrack(&out, 0x795, wordList)
	}
	out = append(out, 0x89, 0x77)
	return out, nil
}

// putTrack 对应 Rust put_track：tag、u32 长度（2 + 4*词数）、u16 版本 1、词表。
func putTrack(out *[]byte, tag uint16, words []uint32) {
	*out = append(*out, byte(tag), byte(tag>>8))
	n := uint32(2 + 4*len(words))
	*out = append(*out, byte(n), byte(n>>8), byte(n>>16), byte(n>>24))
	*out = append(*out, 1, 0)
	for _, word := range words {
		*out = append(*out, byte(word), byte(word>>8), byte(word>>16), byte(word>>24))
	}
}

// track 对应 Rust track：体长必须是 2+size 且版本为 1。
func track(bytes []byte, size int) (*Reader, error) {
	if len(bytes) != 2+size {
		return nil, fmt.Errorf("snapshot draw track length differs from its object")
	}
	r := NewReader(bytes)
	version, err := r.U16()
	if err != nil {
		return nil, err
	}
	if version != 1 {
		return nil, fmt.Errorf("unsupported snapshot draw track version")
	}
	return r, nil
}

func playingWord(word uint32) (bool, error) {
	switch word {
	case 0:
		return false, nil
	case 1:
		return true, nil
	}
	return false, fmt.Errorf("snapshot draw track play flag is not 0 or 1")
}

// keysInRange 对应 Rust keys_in_range：负数 next 结束轨道。
func keysInRange(next int32, keys int) bool { return next < int32(keys) }

// activeRange 对应 Rust active：播放中的 start/current 必须落在键表内。
func activeRange(start, current uint32, keys int) error {
	if start >= uint32(keys) || current >= uint32(keys) {
		return fmt.Errorf("snapshot draw track key exceeds bounds")
	}
	return nil
}

func unpacked(word uint32) [2]int16 {
	return [2]int16{int16(uint16(word)), int16(uint16(word >> 16))}
}

func decodeScale(bytes []byte) (*ScaleMotion, error) {
	r, err := track(bytes, scaleSize)
	if err != nil {
		return nil, err
	}
	head, err := r.Words(6)
	if err != nil {
		return nil, err
	}
	play, x, y, start, current, elapsed := head[0], head[1], head[2], head[3], head[4], head[5]
	var keys [ScaleKeys]ScaleKey
	for i := range keys {
		w, err := r.Words(5)
		if err != nil {
			return nil, err
		}
		next, kx, ky, mode, duration := w[0], w[1], w[2], w[3], w[4]
		// 0x21e1 只接受插值模式 0 和 1。
		if !keysInRange(int32(next), ScaleKeys) || (uint8(mode) != 0 && uint8(mode) != 1) {
			return nil, fmt.Errorf("snapshot scale key is not supported")
		}
		keys[i] = ScaleKey{Next: int32(next), XY: [2]uint32{kx, ky}, Mode: mode, Duration: duration}
	}
	if err := r.Finish(); err != nil {
		return nil, err
	}
	var playback *ScalePlayback
	isPlaying, err := playingWord(play)
	if err != nil {
		return nil, err
	}
	if isPlaying {
		if err := activeRange(start, current, ScaleKeys); err != nil {
			return nil, err
		}
		playback = &ScalePlayback{Start: start, Current: current, Elapsed: elapsed}
	}
	return &ScaleMotion{Base: [2]uint32{x, y}, Playback: playback, Keys: keys}, nil
}

// rotationSupports 对应 Rust RotationTrack::supports（0x1400264a0 的键模式门）。
func rotationSupports(mode uint32) bool {
	return uint8(mode) == 0 || uint8(mode) == 1 || uint8(mode) == 0x80
}

func decodeRotation(bytes []byte, allowHold bool) (*RotationTrack, error) {
	r, err := track(bytes, opacitySize)
	if err != nil {
		return nil, err
	}
	head, err := r.Words(5)
	if err != nil {
		return nil, err
	}
	play, base, start, current, elapsed := head[0], head[1], head[2], head[3], head[4]
	angle := func(v uint32) bool {
		return int32(v) >= -35900 && int32(v) <= 35900 && int32(v)%100 == 0
	}
	if !angle(base) {
		return nil, fmt.Errorf("unsupported snapshot rotation base")
	}
	var keys [RotationKeys]RotationKey
	for i := range keys {
		w, err := r.Words(4)
		if err != nil {
			return nil, err
		}
		next, value, mode, duration := w[0], w[1], w[2], w[3]
		if !keysInRange(int32(next), RotationKeys) ||
			!angle(value) ||
			!(rotationSupports(mode) || allowHold && uint8(mode) == 0xff) ||
			(uint8(mode) == 0x80 && duration == 0) {
			return nil, fmt.Errorf("unsupported snapshot rotation key")
		}
		keys[i] = RotationKey{Next: int32(next), Value: int32(value), Mode: mode, Duration: duration}
	}
	if err := r.Finish(); err != nil {
		return nil, err
	}
	isPlaying, err := playingWord(play)
	if err != nil {
		return nil, err
	}
	if isPlaying {
		if err := activeRange(start, current, RotationKeys); err != nil {
			return nil, err
		}
	}
	return &RotationTrack{
		Playing: isPlaying,
		Base:    int32(base),
		Start:   start,
		Current: current,
		Elapsed: elapsed,
		Keys:    keys,
	}, nil
}

func decodeOpacity(bytes []byte) (*OpacityTrack, error) {
	r, err := track(bytes, opacitySize)
	if err != nil {
		return nil, err
	}
	head, err := r.Words(5)
	if err != nil {
		return nil, err
	}
	play, base, start, current, elapsed := head[0], head[1], head[2], head[3], head[4]
	// 0x21ea / 0x21eb 存 |value| % 256。
	magnitude := func(value uint32) bool {
		v := int32(value)
		if v < 0 {
			v = 0
		} else if v > 255 {
			v = 255
		}
		return uint32(v) == value
	}
	var keys [OpacityKeys]OpacityKey
	for i := range keys {
		w, err := r.Words(4)
		if err != nil {
			return nil, err
		}
		next, value, hold, duration := w[0], w[1], w[2], w[3]
		if !keysInRange(int32(next), OpacityKeys) || !magnitude(value) {
			return nil, fmt.Errorf("snapshot opacity key is not supported")
		}
		keys[i] = OpacityKey{Next: int32(next), Value: int32(value), Hold: hold, Duration: duration}
	}
	if err := r.Finish(); err != nil {
		return nil, err
	}
	isPlaying, err := playingWord(play)
	if err != nil {
		return nil, err
	}
	if isPlaying {
		if err := activeRange(start, current, OpacityKeys); err != nil {
			return nil, err
		}
	}
	if !magnitude(base) {
		return nil, fmt.Errorf("snapshot opacity base exceeds 255")
	}
	// 从未播放的轨道保留头字：只有播放时才读它们。
	return &OpacityTrack{
		Playing: isPlaying,
		Base:    int32(base),
		Start:   start,
		Current: current,
		Elapsed: elapsed,
		Keys:    keys,
	}, nil
}

// positionSupported 对应 Rust PositionMotion::supported。
func positionSupported(mode uint32) bool {
	return uint8(mode) == 0 || uint8(mode) == 0x20 || uint8(mode) == 0x21 ||
		(uint8(mode) == 1 && mode&0x8000 == 0)
}

func decodePosition(bytes []byte) (*PositionMotion, error) {
	r, err := track(bytes, positionSize)
	if err != nil {
		return nil, err
	}
	head, err := r.Words(5)
	if err != nil {
		return nil, err
	}
	play, base, start, current, elapsed := head[0], head[1], head[2], head[3], head[4]
	var keys [PositionKeys]PositionKey
	for i := range keys {
		w, err := r.Words(4)
		if err != nil {
			return nil, err
		}
		next, xy, mode, duration := w[0], w[1], w[2], w[3]
		// 0x21f5 检查已实现模式与有符号除法可接受的时长。
		if !keysInRange(int32(next), PositionKeys) ||
			!positionSupported(mode) ||
			duration > snapshotMaxI32 {
			return nil, fmt.Errorf("snapshot position key is not supported")
		}
		keys[i] = PositionKey{Next: int32(next), XY: unpacked(xy), Mode: mode, Duration: duration}
	}
	if err := r.Finish(); err != nil {
		return nil, err
	}
	var playback *PositionPlayback
	isPlaying, err := playingWord(play)
	if err != nil {
		return nil, err
	}
	if isPlaying {
		if err := activeRange(start, current, PositionKeys); err != nil {
			return nil, err
		}
		playback = &PositionPlayback{Base: unpacked(base), Start: start, Current: current, Elapsed: elapsed}
	}
	return &PositionMotion{Playback: playback, Keys: keys}, nil
}

// worldSupportsMode 对应 Rust WorldMotion::supports_mode。
func worldSupportsMode(mode uint32) bool {
	switch uint8(mode) {
	case 0, 0x22, 0x31, 0x38, 0x39, 0x41, 0x48:
		return true
	case 1:
		return mode&0x8000 == 0
	}
	return false
}

func decodeWorld(bytes []byte, allowLegacySineModes, legacy bool) (*WorldMotion, error) {
	r, err := track(bytes, worldSize)
	if err != nil {
		return nil, err
	}
	head, err := r.Words(7)
	if err != nil {
		return nil, err
	}
	play, x, y, z, start, current, elapsed := head[0], head[1], head[2], head[3], head[4], head[5], head[6]
	var keys [WorldMotionKeys]MotionKey
	for i := range keys {
		w, err := r.Words(6)
		if err != nil {
			return nil, err
		}
		next, kx, ky, kz, mode, duration := w[0], w[1], w[2], w[3], w[4], w[5]
		valid := false
		if legacy {
			valid = uint8(mode) == 0 || uint8(mode) == 1 || uint8(mode) == 0x10
		} else {
			valid = worldSupportsMode(mode) ||
				(allowLegacySineModes && (uint8(mode) == 0x20 || uint8(mode) == 0x21 || uint8(mode) == 0x30 || uint8(mode) == 0x40))
		}
		if !keysInRange(int32(next), WorldMotionKeys) || !valid {
			return nil, fmt.Errorf("snapshot world motion key is not supported")
		}
		keys[i] = MotionKey{Next: int32(next), XYZ: [3]uint32{kx, ky, kz}, Mode: mode, Duration: duration}
	}
	if err := r.Finish(); err != nil {
		return nil, err
	}
	var playback *MotionPlayback
	isPlaying, err := playingWord(play)
	if err != nil {
		return nil, err
	}
	if isPlaying {
		if err := activeRange(start, current, WorldMotionKeys); err != nil {
			return nil, err
		}
		playback = &MotionPlayback{Base: [3]uint32{x, y, z}, Start: start, Current: current, Elapsed: elapsed}
	}
	return &WorldMotion{Legacy20070119: legacy, Playback: playback, Keys: keys}, nil
}

func decodeAnimation(bytes []byte, format AnimationSnapshotFormat) (*Animation, error) {
	r := NewReader(bytes)
	version, err := r.U16()
	if err != nil {
		return nil, err
	}
	if version != format.Version() {
		return nil, fmt.Errorf("unsupported snapshot animation version")
	}
	h, err := r.Words(4)
	if err != nil {
		return nil, err
	}
	if h[0] > 1 {
		return nil, fmt.Errorf("unsupported snapshot animation play flag")
	}
	var frames [AnimationFrames]AnimationFrame
	count := format.FrameCount()
	for i := 0; i < count; i++ {
		next, err := r.U32()
		if err != nil {
			return nil, err
		}
		frames[i].Next = int32(next)
		for w := range frames[i].Words {
			v, err := r.U16()
			if err != nil {
				return nil, err
			}
			frames[i].Words[w] = int16(v)
		}
		duration, err := r.U32()
		if err != nil {
			return nil, err
		}
		frames[i].Duration = duration
		if frames[i].Next >= int32(count) {
			return nil, fmt.Errorf("snapshot animation next frame exceeds bounds")
		}
	}
	if h[0] != 0 && (h[1] >= uint32(count) || h[2] >= uint32(count)) {
		return nil, fmt.Errorf("snapshot active animation frame exceeds bounds")
	}
	if err := r.Finish(); err != nil {
		return nil, err
	}
	return &Animation{Playing: h[0] != 0, Start: h[1], Current: h[2], Elapsed: h[3], Frames: frames}, nil
}

// ---------- collision.rs ----------

// ValidateCollision 对应 Rust collision::validate：最多 128 个顶点且全部有限。
func ValidateCollision(vertices [][3]uint32) error {
	if len(vertices) > 128 {
		return fmt.Errorf("saved collision vertex count exceeds 128")
	}
	for _, vertex := range vertices {
		for _, bits := range vertex {
			f := math.Float32frombits(bits)
			if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
				return fmt.Errorf("saved collision vertex must be finite")
			}
		}
	}
	return nil
}

func validateCollision(vertices [][3]uint32) error { return ValidateCollision(vertices) }

// decodeCollision 对应 Rust collision::decode。
func decodeCollision(bytes []byte) ([][3]uint32, error) {
	r := NewReader(bytes)
	// 两个构造器都把第一个字初始化为零；其它值未建模。
	header, err := r.U32()
	if err != nil {
		return nil, err
	}
	if header != 0 {
		return nil, fmt.Errorf("unsupported saved collision header")
	}
	countWord, err := r.U32()
	if err != nil {
		return nil, err
	}
	count := int(countWord)
	if count > 128 || len(bytes) != 8+count*12 {
		return nil, fmt.Errorf("invalid saved collision vertex count or length")
	}
	vertices := make([][3]uint32, 0, count)
	for i := 0; i < count; i++ {
		w, err := r.Words(3)
		if err != nil {
			return nil, err
		}
		vertices = append(vertices, [3]uint32{w[0], w[1], w[2]})
	}
	if err := r.Finish(); err != nil {
		return nil, err
	}
	if err := validateCollision(vertices); err != nil {
		return nil, err
	}
	return vertices, nil
}

// encodeCollision 对应 Rust collision::encode。
func encodeCollision(vertices [][3]uint32) ([]byte, error) {
	if err := validateCollision(vertices); err != nil {
		return nil, err
	}
	out := make([]byte, 0, 8+len(vertices)*12)
	appendWords(&out, []uint32{0, uint32(len(vertices))})
	for _, vertex := range vertices {
		appendWords(&out, vertex[:])
	}
	return out, nil
}
