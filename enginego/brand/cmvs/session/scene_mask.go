// 遮罩过渡：对应 Rust render/scene/mask.rs（引擎 +4632/+4648 两个通道的
// MaskTransition）。这里建模 shader 路径：遮罩纹理的绿色通道驱动逐像素 alpha
// 覆盖度，progress 在 0..2 之间；CPU 阈值表路径未移植（记录序列化在 save.go）。
//
// dispatch_scene.go 只维护单通道（sceneState.Mask），并用 remaining/active 两个
// 兼容字段建对象；带完整字段（Mask 图像）的过渡按本文件的模型推进，只有
// remaining 的旧式对象按倒计时退化。
package session

import "kizuna/enginego/brand/cmvs/format"

// maskDuration 返回总时长。旧式对象只有 remaining 时以它为时长。
func maskDuration(m *maskState) uint32 {
	if m == nil {
		return 0
	}
	if m.Mask == nil && m.Ramp == 0 && m.Width == 0 {
		return m.remaining
	}
	return m.Ramp + m.Width
}

// maskProgress 对应 MaskTransition::progress：0..2，put 渐入、cut 渐出。
// elapsed 到达时长后直接返回端点值，避免除零。
func maskProgress(m *maskState) float32 {
	if m == nil {
		return 0
	}
	duration := maskDuration(m)
	if m.Elapsed >= duration {
		if m.Put {
			return 2.0
		}
		return 0.0
	}
	ratio := float32(m.Elapsed) / float32(duration) * 2.0
	if m.Put {
		return ratio
	}
	return 2.0 - ratio
}

// maskCoverageAt 对应 coverage_at：put 用阈值 m，cut 用 1−m；progress 超过阈值
// 后保留 min(超出量, 1)。
func maskCoverageAt(m *maskState, green uint8, progress float32) float32 {
	v := float32(green) / 255.0
	threshold := v
	if !m.Put {
		threshold = 1.0 - v
	}
	if threshold-progress >= 0 {
		return 0
	}
	over := progress - threshold
	if over > 1 {
		return 1
	}
	return over
}

// maskCoverage 取单个绿色值的覆盖度。
func maskCoverage(m *maskState, green uint8) float32 {
	return maskCoverageAt(m, green, maskProgress(m))
}

// maskFillCoverage 一次填满 256 项绿色通道查表。
func maskFillCoverage(m *maskState, out *[256]float32) {
	if m == nil || out == nil {
		return
	}
	progress := maskProgress(m)
	for green := 0; green < 256; green++ {
		out[green] = maskCoverageAt(m, uint8(green), progress)
	}
}

// maskMaskOn 对应 mask_on：某个对象槽上的过渡（单通道模型下直接比较槽位）。
func maskOn(m *maskState, slot uint8) *maskState {
	if m == nil || m.Slot != slot {
		return nil
	}
	return m
}

// maskAdvance 对应 0x140051810：elapsed 回绕累加，到达时长后钳住并返回 true
// （调用方据此结束过渡：put 保留最终状态，cut 销毁目标对象）。
// 只有 remaining 的旧式对象按倒计时退化。
func maskAdvance(m *maskState, delta uint32) bool {
	if m == nil {
		return false
	}
	if m.Mask == nil && m.Ramp == 0 && m.Width == 0 {
		if !m.active {
			return true
		}
		if delta >= m.remaining {
			m.remaining = 0
			m.active = false
			return true
		}
		m.remaining -= delta
		return false
	}
	m.Elapsed += delta
	duration := maskDuration(m)
	if m.Elapsed < duration {
		if duration > m.Elapsed {
			m.remaining = duration - m.Elapsed
		}
		m.active = true
		return false
	}
	m.Elapsed = duration
	m.remaining = 0
	m.active = false
	return true
}

// maskFinish 对应 finish_mask：put 保留对象最终状态，cut 销毁目标对象；
// 目标不存在时只释放过渡。只对带遮罩图的完整过渡执行销毁，避免误删旧式对象。
func maskFinish(sc *sceneState, m *maskState) {
	if sc == nil || m == nil {
		return
	}
	if m.Mask != nil && !m.Put {
		if o, ok := sc.Objects[m.Slot]; ok && o != nil {
			delete(sc.Objects, m.Slot)
		}
	}
}

// maskCoverageImage 生成一帧的逐像素覆盖度表（供未来 shader/CPU 混合路径使用）。
func maskCoverageImage(m *maskState, img *format.Image) []float32 {
	if m == nil || img == nil {
		return nil
	}
	out := make([]float32, img.W*img.H)
	var table [256]float32
	filled := false
	if img.W*img.H > 256 {
		maskFillCoverage(m, &table)
		filled = true
	}
	for i := 0; i < img.W*img.H; i++ {
		green := img.RGBA[i*4+1]
		if filled {
			out[i] = table[green]
		} else {
			out[i] = maskCoverage(m, green)
		}
	}
	return out
}
