package imagefx

// ApplyHSV 按原程序 0x51f430 的 16.16 定点公式调整饱和度和明度（rgba 为
// RGBA8888 非预乘像素）。原程序只接收 S、V：H 无论多少都不起作用。
//
// 系数用 32 位整数乘法计算，与原程序一样在 S 很低时会回绕；alpha 为 0 的
// 像素跳过，alpha 本身不变。末尾不足 4 字节的残余数据按 chunks_exact 语义忽略。
func ApplyHSV(rgba []byte, sat, val int32) {
	if sat == 0 && val == 0 {
		return
	}
	s := clampI32(sat, -100, 100) + 100
	k := (s << 16) / 100
	a := int32(0x10000) - k
	vv := clampI32(val, -100, 100) << 8
	wr := (a * 0x4c8b) >> 16
	wg := (a * 0x9646) >> 16
	wb := (a * 0x1d2f) >> 16
	cr, cg, cb := wr+vv, wg+vv, wb+vv
	for i := 0; i+3 < len(rgba); i += 4 {
		if rgba[i+3] == 0 {
			continue
		}
		r := int32(rgba[i])
		g := int32(rgba[i+1])
		b := int32(rgba[i+2])
		base := r*cr + g*cg + b*cb
		rgba[i] = clampByte((base + r*k) >> 16)
		rgba[i+1] = clampByte((base + g*k) >> 16)
		rgba[i+2] = clampByte((base + b*k) >> 16)
	}
}

func clampI32(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampByte(v int32) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}
