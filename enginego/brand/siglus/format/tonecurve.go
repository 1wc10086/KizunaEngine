// SPDX-License-Identifier: MPL-2.0

package format

import (
	"encoding/binary"
	"errors"
)

// ToneCurve 是 Siglus 的 TONECURVE_FILE 色调曲线表（Rust runtime/tonecurve.rs
// 的 load_tonecurve_rows 移植）。
//
// 文件布局（小端）：
//   i32 头(未用) | i32 行数(0..256) | i32 × 行数 行偏移表
//   每行数据：i32 类型 | 15×i32 预留 | R(256) G(256) B(256) | [type==1 时 i32 饱和度]
//
// 类型 1 的饱和度为负数幅值（-100..0）：着色时先按三通道 LUT 改色，再把
// 每个通道向亮度 lerp |sat|/100——原版 shader（siglus_cfx_decompiler 的
// tonecurve 技术）就是这个顺序，Go 在烘焙纹理时复刻同一顺序。
type ToneRow struct {
	R, G, B [256]byte
	Sat     int32
}

// SatRate 返回去饱和混合率（0..255）：原版 satF = clamp(-Sat/100, 0, 1)，
// 取整到字节刻度后与既有 mixByte 的 0..255 口径一致。
func (r *ToneRow) SatRate() int32 {
	if r == nil || r.Sat >= 0 {
		return 0
	}
	return min(255, -r.Sat*255/100)
}

// ApplyBGRA 就地改色一组 BGRA 像素（本仓库图片一律 B=0,G=1,R=2,A=3）。
// 顺序与 Rust sprite.wgsl 的 apply_tonecurve_from_mono 一致：先用**原图**亮度
// 把每通道向亮度混 sat，再逐通道走 LUT（shader.cfx 也是先算 mono_y 再采样
// LUT 纹理——不能先 LUT 再混，两者结果不同）。亮度系数与 mono 共用一份
// （2989/5886/1145，万分比），保证 sat 与 mono 盯着同一个 mono_y。
func (r *ToneRow) ApplyBGRA(px []byte) {
	if r == nil {
		return
	}
	sat := r.SatRate()
	for i := 0; i+3 < len(px); i += 4 {
		bb, gg, rr := int32(px[i]), int32(px[i+1]), int32(px[i+2])
		if sat != 0 {
			lum := (rr*2989 + gg*5886 + bb*1145) / 10000
			rr = (rr*(255-sat) + lum*sat + 127) / 255
			gg = (gg*(255-sat) + lum*sat + 127) / 255
			bb = (bb*(255-sat) + lum*sat + 127) / 255
		}
		px[i], px[i+1], px[i+2] = r.B[byte(bb)], r.G[byte(gg)], r.R[byte(rr)]
	}
}

type ToneCurve struct {
	rows [256]*ToneRow
}

// Row 返回 no 号曲线行；负号（对象默认 -1）与缺行都返回 nil，即不着色。
// Rust shader_binding 对 no<0 也会 clamp 到 0 行，但 apply_object_tonecurves
// 只在 no>=0 时绑定，所以收集层必须先判 no>=0 再调这里。
func (t *ToneCurve) Row(no int32) *ToneRow {
	if t == nil || no < 0 || no > 255 {
		return nil
	}
	return t.rows[no]
}

var errToneCurve = errors.New("siglus: invalid tonecurve file")

func toneI32(data []byte, off int) int32 {
	if off < 0 || off+4 > len(data) {
		return 0
	}
	return int32(binary.LittleEndian.Uint32(data[off:]))
}

// ParseToneCurve 解析整表。行偏移越界/行数据不完整的行跳过（Rust 同语义），
// 全跳过时返回空表（不报错）：只有表头都读不了才算坏文件。
func ParseToneCurve(data []byte) (*ToneCurve, error) {
	if len(data) < 8 {
		return nil, errToneCurve
	}
	cnt := int(toneI32(data, 4))
	if cnt < 0 {
		cnt = 0
	}
	if cnt > 256 {
		cnt = 256
	}
	out := &ToneCurve{}
	for i := 0; i < cnt; i++ {
		off := int(toneI32(data, 8+i*4))
		if off <= 0 || off+16*4+768 > len(data) {
			continue
		}
		base := off + 16*4
		row := &ToneRow{}
		copy(row.R[:], data[base:base+256])
		copy(row.G[:], data[base+256:base+512])
		copy(row.B[:], data[base+512:base+768])
		if toneI32(data, off) == 1 {
			row.Sat = toneI32(data, base+768)
		}
		out.rows[i] = row
	}
	return out, nil
}
