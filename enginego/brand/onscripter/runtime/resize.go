package runtime

// ResizeSurface 对应 ONScripter 的 resizeImage()：先按比例做盒式平滑，
// 再做 8 倍定点精度的双线性重采样。原函数按字节通道处理 32 位像素，
// 这里逐通道拆解 0xAARRGGBB，保持相同的整数运算与边缘处理。
//
// 映射：src_total_width = src.W*4，dst_total_width = dst.W*4，
// tmp_total_width = src.W*4（平滑结果每行正好 src.W 个像素）；
// palette_flag 恒为 false（Surface 是 32 位 ARGB）。
// 原函数返回 void，这里返回 0 表示完成，-1 表示源为空。
func ResizeSurface(src, dst *Surface) int {
	if dst == nil || dst.W <= 0 || dst.H <= 0 {
		return 0 // 原版在目标尺寸为 0 时直接返回
	}
	if src == nil || src.W <= 0 || src.H <= 0 {
		return -1
	}

	sw, sh := src.W, src.H
	dw, dh := dst.W, dst.H

	mx, my := 0, 0
	if sw > 1 {
		mx = 1
	}
	if sh > 1 {
		my = 1
	}

	iw := sw / dw
	if iw == 0 {
		iw = 1
	}
	ih := sh / dh
	if ih == 0 {
		ih = 1
	}

	// 平滑结果，每行 sw 个像素。
	tmp := make([]uint32, sw*sh)

	// 列方向滑动窗口累积，按通道排列：索引 s*sw+x。
	sum := make([]uint64, 4*sw)
	num := make([]uint64, 4*sw)

	yEnd := -ih/2 + ih
	for s := 0; s < 4; s++ {
		base := s * sw
		for i := 0; i < yEnd-1; i++ {
			if i >= sh {
				break
			}
			row := i * sw
			for j := 0; j < sw; j++ {
				sum[base+j] += uint64(resizeChannel(src.Pix[row+j], s))
				num[base+j]++
			}
		}
	}

	for i := 0; i < sh; i++ {
		yStart := i - ih/2
		yStop := i - ih/2 + ih
		for s := 0; s < 4; s++ {
			base := s * sw
			if yStart-1 >= 0 && yStart-1 < sh {
				row := (yStart - 1) * sw
				for j := 0; j < sw; j++ {
					sum[base+j] -= uint64(resizeChannel(src.Pix[row+j], s))
					num[base+j]--
				}
			}
			if yStop-1 >= 0 && yStop-1 < sh {
				row := (yStop - 1) * sw
				for j := 0; j < sw; j++ {
					sum[base+j] += uint64(resizeChannel(src.Pix[row+j], s))
					num[base+j]++
				}
			}
		}

		var acc, accNum [4]uint64
		for s := 0; s < 4; s++ {
			for j := 0; j < -iw/2+iw-1; j++ {
				if j >= sw {
					break
				}
				acc[s] += sum[s*sw+j]
				accNum[s] += num[s*sw+j]
			}
		}

		out := tmp[i*sw:]
		for j := 0; j < sw; j++ {
			xStart := j - iw/2
			xStop := j - iw/2 + iw
			var p uint32
			for s := 0; s < 4; s++ {
				if xStart-1 >= 0 && xStart-1 < sw {
					acc[s] -= sum[s*sw+xStart-1]
					accNum[s] -= num[s*sw+xStart-1]
				}
				if xStop-1 >= 0 && xStop-1 < sw {
					acc[s] += sum[s*sw+xStop-1]
					accNum[s] += num[s*sw+xStop-1]
				}
				var v uint64
				// 原版除数为 0 时是未定义行为，这里取 0。
				if accNum[s] != 0 {
					v = acc[s] / accNum[s]
				}
				p |= uint32(v&0xff) << (8 * s)
			}
			out[j] = p
		}
	}

	// 重采样：8 倍定点双线性插值。
	dh1 := dh - 1
	if dh1 == 0 {
		dh1 = 1
	}
	dw1 := dw - 1
	if dw1 == 0 {
		dw1 = 1
	}
	for i := 0; i < dh; i++ {
		y := (i << 3) * (sh - 1) / dh1
		dy := y & 0x7
		y >>= 3
		for j := 0; j < dw; j++ {
			x := (j << 3) * (sw - 1) / dw1
			dx := x & 0x7
			x >>= 3

			// 系数为 0 时原版仍会读取邻点；这里把索引留在有效范围内，值不变。
			x1, y1 := x, y
			if dx != 0 {
				x1 = x + mx
			}
			if dy != 0 {
				y1 = y + my
			}
			k00 := y*sw + x
			k10 := y*sw + x1
			k01 := y1*sw + x
			k11 := y1*sw + x1

			var p uint32
			for s := 0; s < 4; s++ {
				v := (8 - dx) * (8 - dy) * int(resizeChannel(tmp[k00], s))
				v += dx * (8 - dy) * int(resizeChannel(tmp[k10], s))
				v += (8 - dx) * dy * int(resizeChannel(tmp[k01], s))
				v += dx * dy * int(resizeChannel(tmp[k11], s))
				p |= uint32(v>>6) << (8 * s)
			}
			dst.Pix[i*dw+j] = p
		}
		// 原版会把目标行尾的多余宽度清零；Surface 没有独立的总宽度，故无此步骤。
	}

	// 四角像素保持原样（原版逐字节拷贝，这里等价于整像素拷贝）。
	dst.Pix[0] = src.Pix[0]
	dst.Pix[dw-1] = src.Pix[sw-1]
	dst.Pix[(dh-1)*dw] = src.Pix[(sh-1)*sw]
	dst.Pix[(dh-1)*dw+dw-1] = src.Pix[(sh-1)*sw+sw-1]

	return 0
}

// resizeChannel 取出第 s 个字节通道（s=0 是最低字节，即 ARGB 中的蓝）。
func resizeChannel(p uint32, s int) uint8 {
	return uint8(p >> (8 * s))
}
