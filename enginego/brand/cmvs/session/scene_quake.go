// 屏幕地震：对应 Rust render/scene/quake.rs（引擎 +4624 的 Quake，0x2225..0x2229）。
//
// mode 位布局：低 4 位作用目标（0 全部、1 仅槽对象、2 仅窗口/文字），
// bits 4..7 方向（0 水平、0x10 垂直、0x30 四角旋转），bits 8..11 波形
// （0 阶梯、0x100 三角、0x200 阻尼余弦）。偏移单位是视口像素。
package session

import "math"

// quakeAdvance 对应 0x140052380：返回是否结束。暂停的地震不消耗时间。
func quakeAdvance(q *quakeState, delta uint32) bool {
	if q == nil {
		return true
	}
	if q.Paused {
		return false
	}
	q.Elapsed += delta
	if q.Mode&0xf00 == 0x200 {
		return quakeDamped(q)
	}
	if q.Period == 0 {
		return true
	}
	periods := q.Elapsed / q.Period
	q.Elapsed %= q.Period
	first := q.Steps
	q.Steps = first + periods
	// 完成判定比较的是步进前的下标：first + (periods-1) > count。
	done := false
	if periods != 0 {
		if quakeSatAdd(first, periods-1) > q.Count {
			done = true
		}
	}
	if q.Mode&0xf00 == 0x100 {
		quakeTriangle(q)
	} else if periods != 0 {
		a := q.Amplitude
		toggle := func(value int32) int32 {
			base := value
			if value == 0 {
				base = -a
			}
			if periods&1 != 0 {
				return -base
			}
			return base
		}
		switch q.Mode & 0xf0 {
		case 0x00:
			q.Offset[0] = toggle(q.Offset[0])
		case 0x10:
			q.Offset[1] = toggle(q.Offset[1])
		case 0x30:
			neg := -a
			switch (q.Steps - 1) & 3 {
			case 0:
				q.Offset = [2]int32{neg, neg}
			case 1:
				q.Offset = [2]int32{a, a}
			case 2:
				q.Offset = [2]int32{a, neg}
			default:
				q.Offset = [2]int32{neg, a}
			}
		}
	}
	return done
}

// quakeSatAdd 对应 Rust u32::saturating_add。
func quakeSatAdd(a, b uint32) uint32 {
	c := a + b
	if c < a {
		return ^uint32(0)
	}
	return c
}

// quakeTriangle 对应三角波形（HAROUSE 0x43b1a3 / MEMORIA 0x43e3e3）：
// steps 的奇偶决定相位，值在 ±amplitude 之间按 elapsed/period 线性移动。
func quakeTriangle(q *quakeState) {
	value := int32(q.Elapsed) * q.Amplitude * 2 / int32(q.Period)
	twice := q.Amplitude * 2
	switch {
	case q.Steps&1 == 0 && value < q.Amplitude:
		value = -value
	case q.Steps&1 == 0:
		value -= twice
	case value < q.Amplitude:
		// 保持原值
	default:
		value = twice - value
	}
	switch q.Mode & 0xf0 {
	case 0:
		q.Offset = [2]int32{value, 0}
	case 0x10:
		q.Offset = [2]int32{0, value}
	}
}

// quakeDamped 对应 0x200 阻尼余弦：相位角 = count × elapsed × 360 / duration，
// cos(angle + 90) 乘幅度截断，再按剩余时间带符号缩放。
func quakeDamped(q *quakeState) bool {
	var value int32
	var done bool
	if q.Period <= q.Elapsed {
		q.Steps = q.Count
		value, done = 0, true
	} else {
		angle := q.Count * q.Elapsed * 360 / q.Period
		q.Steps = angle / 360
		degrees := (angle + 90) % 360
		radians := 0.0
		if degrees != 0 {
			radians = float64(degrees) / 180.0 * math.Pi
		}
		cosine := motionCastI32(math.Cos(radians) * float64(q.Amplitude))
		remaining := int32(q.Period - q.Elapsed)
		value = remaining * cosine / int32(q.Period)
	}
	switch q.Mode & 0xf0 {
	case 0x00:
		q.Offset = [2]int32{value, 0}
	case 0x10:
		q.Offset = [2]int32{0, value}
	}
	return done
}

// quakeOffset 对应 0x1400526b0：ui=true 是窗口/文字队列，false 是场景槽对象；
// 暂停或 mode 排除该层时为零。
func quakeOffset(q *quakeState, ui bool) [2]int32 {
	if q == nil || q.Paused {
		return [2]int32{}
	}
	excluded := int32(2)
	if ui {
		excluded = 1
	}
	if int32(q.Mode&0xf) == excluded {
		return [2]int32{}
	}
	return q.Offset
}

// quakeRemaining 对应 0x2226 的结果：无地震或无限次返回 u32::MAX，
// 否则 count − steps（回绕）。
func quakeRemaining(q *quakeState) uint32 {
	if q == nil || q.Count == ^uint32(0) {
		return ^uint32(0)
	}
	return q.Count - q.Steps
}

// quakeSavedWords 对应记录 0x600 的对象词（+0..+36），写盘布局在 save.go。
func quakeSavedWords(q *quakeState) [10]uint32 {
	phase := uint32(0)
	if q.Mode&0xf00 == 0x100 {
		phase = q.Steps & 1
	}
	return [10]uint32{
		q.Mode,
		uint32(q.Amplitude),
		q.Period,
		q.Count,
		phase,
		boolU32(q.Paused),
		q.Elapsed,
		q.Steps,
		uint32(q.Offset[0]),
		uint32(q.Offset[1]),
	}
}
