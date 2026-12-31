// 运动轨道与帧动画的插值：对应 Rust render/scene/ 下的 animation.rs、
// scale_motion.rs、rotation.rs、opacity.rs、position_motion.rs、world_motion.rs。
//
// 所有推进函数都遵守原版的共同规则：
//   - 每次推进的 delta 先钳到 200ms（elapsed 无符号回绕累加）；
//   - 未到键时长时按模式插值，否则跨键循环，至多 64 次（原版零时长环会死循环）；
//   - next 为负表示结束，-2 额外把对象标记为销毁（由调用方处理）。
//
// 浮点位轨道（scale/world）按 f32/f64 本值计算后重新编码，绝不按 bits 做整数插值。
package session

import "math"

// motionScaleSupported 对应 scale_motion.rs 的命令校验：只接受线性/四分正弦。
func motionScaleSupported(mode uint32) bool {
	return byte(mode) == 0 || byte(mode) == 1
}

// motionRotationSupported 对应 RotationTrack::supports：0 线性、1 缓动、0x80 周期正弦。
func motionRotationSupported(mode uint32) bool {
	switch byte(mode) {
	case 0, 1, 0x80:
		return true
	}
	return false
}

// motionPositionSupported 对应 PositionMotion::supported。
func motionPositionSupported(mode uint32) bool {
	switch byte(mode) {
	case 0, 0x20, 0x21:
		return true
	case 1:
		return mode&0x8000 == 0
	}
	return false
}

// motionWorldSupported 对应 WorldMotion::supports_mode。
func motionWorldSupported(mode uint32) bool {
	switch byte(mode) {
	case 0, 0x22, 0x31, 0x38, 0x39, 0x41, 0x48:
		return true
	case 1:
		return mode&0x8000 == 0
	}
	return false
}

// motionDelta 对应原版 `delta.min(200)`。
func motionDelta(delta uint32) uint32 {
	if delta > 200 {
		return 200
	}
	return delta
}

// motionCastI32 对应 Rust `f64 as i32`：饱和转换，NaN 得 0。
func motionCastI32(v float64) int32 {
	if math.IsNaN(v) {
		return 0
	}
	if v >= 2147483648.0 {
		return math.MaxInt32
	}
	if v <= -2147483648.0 {
		return math.MinInt32
	}
	return int32(v)
}

// motionTruncate 对应 vm::evaluate::truncate(cvttss2si)：NaN/越界得 i32::MIN。
func motionTruncate(v float32) int32 {
	if math.IsNaN(float64(v)) || v < -2147483648.0 || v >= 2147483648.0 {
		return math.MinInt32
	}
	return int32(v)
}

// motionTruncCheck 对应显式的 `if NaN || !(-2^31..2^31) { i32::MIN } else { v as i32 }`。
func motionTruncCheck(v float64) int32 {
	if math.IsNaN(v) || v < -2147483648.0 || v >= 2147483648.0 {
		return math.MinInt32
	}
	return int32(v)
}

// motionSine 对应 0x140008a30：厘度 → 弧度，f64 正弦乘幅度后截断为整数。
func motionSine(angle int32, amplitude int32) int32 {
	radians := 0.0
	if angle != 0 {
		radians = float64(angle) / 18000.0 * math.Pi
	}
	return motionCastI32(math.Sin(radians) * float64(amplitude))
}

// motionBaseWord 取轨道基准值数组的第 i 个词（缺省 0）。
func motionBaseWord(t *scalarTrack, i int) uint32 {
	if t == nil || i < 0 || i >= len(t.Base) {
		return 0
	}
	return t.Base[i]
}

// motionKeyValue 取当前键值数组的第 i 个词（缺省 0）。
func motionKeyValue(k scalarKey, i int) uint32 {
	if i < 0 || i >= len(k.Values) {
		return 0
	}
	return k.Values[i]
}

// motionCrossKeys 是各轨道结束后的共同跨键循环。返回 (end,true) 表示终止，
// (0,false) 表示继续播放（已进入下一键）。
func motionCrossKeys(t *scalarTrack, snap func(k scalarKey)) (int32, bool) {
	for n := 0; n < 64; n++ {
		k, ok := t.Keys[t.cur]
		if !ok {
			t.playing = false
			return 0, false
		}
		if len(k.Values) >= len(t.Base) {
			copy(t.Base, k.Values[:len(t.Base)])
		} else {
			for i := range t.Base {
				t.Base[i] = motionKeyValue(k, i)
			}
		}
		snap(k)
		if k.Next < 0 {
			return k.Next, true
		}
		t.elapsed -= k.Duration
		t.cur = int(k.Next)
		nk, ok := t.Keys[t.cur]
		if !ok {
			t.playing = false
			return 0, false
		}
		if nk.Duration > t.elapsed {
			return 0, false
		}
	}
	return 0, false
}

// motionAdvanceScale 对应 ScaleMotion::advance（0x140024c70）：f32 线性插值或
// 四分之一正弦（mode 1，结果按百分之一量化）。
func motionAdvanceScale(t *scalarTrack, delta uint32, words *[22]uint32) (int32, bool) {
	if t == nil || !t.playing {
		return 0, false
	}
	t.elapsed += motionDelta(delta)
	k, ok := t.key()
	if !ok {
		t.playing = false
		return 0, false
	}
	if k.Duration > t.elapsed {
		elapsed := float32(t.elapsed)
		duration := float32(k.Duration)
		for i := 0; i < 2; i++ {
			base := math.Float32frombits(motionBaseWord(t, i))
			difference := math.Float32frombits(motionKeyValue(k, i)) - base
			var offset float32
			if byte(k.Mode) == 1 {
				degrees := elapsed * 90.0 / duration
				radians := degrees / 180.0 * float32(math.Pi)
				value := float32(math.Sin(float64(radians)) * float64(difference))
				offset = float32(motionTruncate(value*100.0)) / 100.0
			} else {
				offset = difference * elapsed / duration
			}
			words[18+i] = math.Float32bits(offset + base)
		}
		return 0, false
	}
	return motionCrossKeys(t, func(k scalarKey) {
		words[18] = motionKeyValue(k, 0)
		words[19] = motionKeyValue(k, 1)
	})
}

// motionAdvanceRotation 对应 RotationTrack::advance（0x1400264a0）：角度是带符号的
// 百分之一度；mode 低字节 0 线性、1 缓动、0x80 周期正弦、0xff 保持；0x8000 反向。
func motionAdvanceRotation(t *scalarTrack, delta uint32, words *[22]uint32) (int32, bool) {
	if t == nil || !t.playing {
		return 0, false
	}
	t.elapsed += motionDelta(delta)
	k, ok := t.key()
	if !ok {
		t.playing = false
		return 0, false
	}
	base := int32(motionBaseWord(t, 0))
	mode := byte(k.Mode)
	if mode == 0x80 {
		if k.Duration != 0 {
			t.elapsed %= k.Duration
			phase := t.elapsed * 36000 / k.Duration
			words[20] = uint32(base + motionSine(int32(phase), int32(motionKeyValue(k, 0))) + 36000)
			words[20] %= 36000
		}
		return 0, false
	}
	if k.Duration > t.elapsed {
		if mode == 0xff {
			return 0, false
		}
		reverse := k.Mode&0x8000 != 0
		value := int32(motionKeyValue(k, 0))
		var distance int32
		if reverse {
			b := base
			if value >= base {
				b = base + 36000
			}
			distance = b - value
		} else {
			target := value
			if value <= base {
				target = value + 36000
			}
			distance = target - base
		}
		var offset int32
		if mode == 1 {
			phase := t.elapsed * 9000 / k.Duration
			offset = motionSine(int32(phase), distance)
		} else {
			offset = int32(t.elapsed * uint32(distance) / k.Duration)
		}
		value = base + offset
		if reverse {
			value = base - offset + 36000
		}
		words[20] = uint32(value % 36000)
		return 0, false
	}
	// 跨键：只有线性/缓动/保持模式更新 base 与角度；周期正弦模式保留 base。
	for n := 0; n < 64; n++ {
		k, ok := t.Keys[t.cur]
		if !ok {
			t.playing = false
			return 0, false
		}
		mode := byte(k.Mode)
		if mode < 0x80 || mode == 0xff {
			if len(t.Base) > 0 {
				t.Base[0] = motionKeyValue(k, 0)
			}
			words[20] = motionKeyValue(k, 0)
		}
		if k.Next < 0 {
			return k.Next, true
		}
		t.elapsed -= k.Duration
		t.cur = int(k.Next)
		nk, ok := t.Keys[t.cur]
		if !ok {
			t.playing = false
			return 0, false
		}
		if nk.Duration > t.elapsed {
			return 0, false
		}
	}
	return 0, false
}

// motionAdvanceOpacity 对应 OpacityTrack::advance（0x1400268d0）：无符号 elapsed
// 乘带符号距离，hold 低字节非零时保持。
func motionAdvanceOpacity(t *scalarTrack, delta uint32, words *[22]uint32) (int32, bool) {
	if t == nil || !t.playing {
		return 0, false
	}
	t.elapsed += motionDelta(delta)
	k, ok := t.key()
	if !ok {
		t.playing = false
		return 0, false
	}
	base := int32(motionBaseWord(t, 0))
	if k.Duration > t.elapsed {
		if k.Mode&0xff == 0 {
			span := uint32(int32(motionKeyValue(k, 0))-base) * t.elapsed
			step := int32(span) / int32(k.Duration)
			words[17] = uint32(base + step)
		}
		return 0, false
	}
	return motionCrossKeys(t, func(k scalarKey) {
		words[17] = motionKeyValue(k, 0)
	})
}

// motionAdvancePosition 对应 PositionMotion::advance：XY 为带符号 16 位整数，
// mode 低字节 0 线性、1 正弦、0x20/0x21 圆弧。
func motionAdvancePosition(t *scalarTrack, delta uint32, words *[22]uint32) (int32, bool) {
	if t == nil || !t.playing {
		return 0, false
	}
	t.elapsed += motionDelta(delta)
	k, ok := t.key()
	if !ok {
		t.playing = false
		return 0, false
	}
	base := [2]int32{int32(int16(motionBaseWord(t, 0))), int32(int16(motionBaseWord(t, 1)))}
	target := [2]int32{int32(int16(motionKeyValue(k, 0))), int32(int16(motionKeyValue(k, 1)))}
	if k.Duration > t.elapsed {
		duration := int32(k.Duration)
		mode := byte(k.Mode)
		var result [2]int32
		switch mode {
		case 0:
			for i := 0; i < 2; i++ {
				distance := target[i] - base[i]
				if k.Mode&0x8000 != 0 {
					distance = target[i]
				}
				result[i] = base[i] + int32(t.elapsed*uint32(distance))/duration
			}
		case 1:
			angle := int32(t.elapsed*9000) / duration
			for i := 0; i < 2; i++ {
				result[i] = base[i] + motionSine(angle, target[i]-base[i])
			}
		default:
			angle := int32(t.elapsed*18000) / duration
			y := motionSine(angle, int32((k.Mode>>16)&255))
			x := int32(0)
			if mode == 0x21 {
				x = motionSine(angle, int32(k.Mode>>24))
			}
			result = [2]int32{base[0] + x, base[1] + y}
		}
		words[8] = uint32(result[0])
		words[9] = uint32(result[1])
		return 0, false
	}
	return motionCrossKeys(t, func(k scalarKey) {
		words[8] = uint32(int32(int16(motionKeyValue(k, 0))))
		words[9] = uint32(int32(int16(motionKeyValue(k, 1))))
	})
}

// motionLegacySine 对应 world_motion.rs 的 legacy_sine：f32 角度，f64 正弦，
// 结果按百分之一量化。
func motionLegacySine(degrees, distance float32) float32 {
	radians := float64(degrees) / 180.0 * float64(float32(math.Pi))
	value := float32(math.Sin(radians) * float64(distance))
	scaled := float64(value) * 100.0
	return float32(float64(motionTruncCheck(scaled)) / 100.0)
}

// motionAdvanceWorld 对应 WorldMotion::advance（0x140025570）：3D 世界坐标轨道，
// 含线性/二次缓出、正弦 Y/X 模式与早期版本的 legacy 模式。
func motionAdvanceWorld(t *scalarTrack, delta uint32, words *[22]uint32) (int32, bool) {
	if t == nil || !t.playing {
		return 0, false
	}
	t.elapsed += motionDelta(delta)
	k, ok := t.key()
	if !ok {
		t.playing = false
		return 0, false
	}
	if k.Duration > t.elapsed {
		elapsed := float32(t.elapsed)
		duration := float32(k.Duration)
		mode := byte(k.Mode)
		if t.legacy {
			relative := k.Mode&0x8000 != 0
			if mode == 0 || mode == 1 || (mode == 0x10 && !relative) {
				for i := 0; i < 3; i++ {
					base := math.Float32frombits(motionBaseWord(t, i))
					target := math.Float32frombits(motionKeyValue(k, i))
					distance := target - base
					if relative {
						distance = target
					}
					var offset float32
					if mode == 1 {
						degrees := float32(float64(elapsed) * 90.0 / float64(duration))
						offset = motionLegacySine(degrees, distance)
					} else {
						value := float64(distance) * float64(elapsed) / float64(duration) * 100.0
						offset = float32(float64(motionTruncCheck(value)) / 100.0)
					}
					words[11+i] = math.Float32bits(base + offset)
				}
			}
			if mode == 0x10 {
				degrees := float32(float64(t.elapsed%2000) * 360.0 / 2000.0)
				words[11] = math.Float32bits(math.Float32frombits(words[11]) + motionLegacySine(degrees, 0.2))
			}
			return 0, false
		}
		switch mode {
		case 0x20, 0x21, 0x30, 0x40:
			// Y 半圈拱形或 X 整圈振荡；高 16 位是幅度（百分之一）。
			var amplitude float32
			switch mode {
			case 0x20:
				amplitude = 1.0
			case 0x21:
				amplitude = 0.25
			default:
				amplitude = float32(float64(k.Mode>>16) / 100.0)
			}
			turn := 180.0
			if mode == 0x40 {
				turn = 360.0
			}
			degrees := float32(float64(t.elapsed%k.Duration) * turn / float64(duration))
			radians := float64(degrees) / 180.0 * math.Pi
			sine := float32(math.Sin(radians) * float64(amplitude))
			offset := float32(float64(motionCastI32(float64(sine)*100.0)) / 100.0)
			words[11] = motionBaseWord(t, 0)
			if mode == 0x40 {
				words[11] = math.Float32bits(math.Float32frombits(motionBaseWord(t, 0)) + offset)
				words[12] = motionBaseWord(t, 1)
				words[13] = motionBaseWord(t, 2)
				return 0, false
			}
			baseY := math.Float32frombits(motionBaseWord(t, 1))
			if mode != 0x30 {
				words[12] = math.Float32bits(baseY + offset)
			} else {
				words[12] = math.Float32bits(baseY - offset)
			}
			words[13] = motionBaseWord(t, 2)
			return 0, false
		case 0x22, 0x31, 0x38, 0x39, 0x41, 0x48:
			// 周期正弦：无符号回绕乘积取余，f32 角度/幅度，f64 正弦后按百分之一截断。
			single := mode == 0x22 || mode == 0x31 || mode == 0x41
			var phase uint32
			if single {
				phase = t.elapsed % k.Duration
			} else {
				phase = t.elapsed * (k.Mode >> 28) % k.Duration
			}
			turn := float32(180.0)
			if mode == 0x41 || mode == 0x48 {
				turn = 360.0
			}
			degrees := float32(phase) * turn / duration
			radians := (degrees / 180.0) * float32(math.Pi)
			var amplitude float32
			if single {
				amplitude = float32(k.Mode>>16) / 100.0
			} else {
				amplitude = float32((k.Mode>>16)&0xfff) / 100.0
			}
			value := float32(math.Sin(float64(radians)) * float64(amplitude))
			offset := float32(motionTruncate(value*100.0)) / 100.0
			if mode == 0x48 {
				words[11] = math.Float32bits(offset + math.Float32frombits(motionBaseWord(t, 0)))
				words[12] = motionBaseWord(t, 1)
				words[13] = motionBaseWord(t, 2)
				return 0, false
			}
			words[11] = motionBaseWord(t, 0)
			baseY := math.Float32frombits(motionBaseWord(t, 1))
			if mode == 0x38 {
				words[12] = math.Float32bits(baseY - offset)
			} else {
				words[12] = math.Float32bits(offset + baseY)
			}
			words[13] = motionBaseWord(t, 2)
			return 0, false
		}
		for i := 0; i < 3; i++ {
			base := math.Float32frombits(motionBaseWord(t, i))
			target := math.Float32frombits(motionKeyValue(k, i))
			if byte(k.Mode) == 1 {
				// 二次缓出：f32 差值 → f64 缓动乘 100 → cvttsd2si → f32 百分之一。
				remaining := 1.0 - float64(elapsed)/float64(duration)
				value := float64(target-base) * (remaining * remaining) * 100.0
				words[11+i] = math.Float32bits(target - float32(motionTruncCheck(value))/100.0)
				continue
			}
			var step float32
			if k.Mode&0x8000 != 0 {
				step = elapsed * target / duration
			} else {
				step = (target - base) * elapsed / duration
			}
			words[11+i] = math.Float32bits(float32(motionTruncate(step*100.0))/100.0 + base)
		}
		return 0, false
	}
	return motionCrossKeys(t, func(k scalarKey) {
		words[11] = motionKeyValue(k, 0)
		words[12] = motionKeyValue(k, 1)
		words[13] = motionKeyValue(k, 2)
	})
}

// motionAnimationApply 对应 AnimationFrame::apply：源矩形按符号扩展写 words 2..6，
// 原点只在存储值非负时写 words 6/7。
func motionAnimationApply(f frameAnimKey, words *[22]uint32) {
	for i := 0; i < 4; i++ {
		words[2+i] = uint32(int32(f.Words[i]))
	}
	for i := 4; i < 6; i++ {
		if f.Words[i] >= 0 {
			words[2+i] = uint32(int32(f.Words[i]))
		}
	}
}

// motionAnimationAdvance 对应 Animation::advance（0x1400262b0）：delta 钳 200ms，
// 循环跨帧并把帧写进 draw words。
func motionAnimationAdvance(a *frameAnim, delta uint32, words *[22]uint32) (int32, bool) {
	if a == nil || !a.playing {
		return 0, false
	}
	a.elapsed += motionDelta(delta)
	for n := 0; n < 64; n++ {
		if a.cur < 0 || a.cur >= len(a.frames) {
			a.playing = false
			return 0, false
		}
		f := a.frames[a.cur]
		if f.Duration > a.elapsed {
			return 0, false
		}
		if f.Next < 0 {
			return f.Next, true
		}
		a.elapsed -= f.Duration
		a.cur = int(f.Next)
		if a.cur < 0 || a.cur >= len(a.frames) {
			a.playing = false
			return 0, false
		}
		motionAnimationApply(a.frames[a.cur], words)
	}
	return 0, false
}
