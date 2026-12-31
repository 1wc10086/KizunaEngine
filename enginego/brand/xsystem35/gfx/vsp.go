// vsp.go 对应上游 src/vsp.c / vsp.h：VSP CG（4 个位平面 RLE 压缩的 8bpp 图像）。
//
// 实现范围：VSP 头、16 色调色板、位平面 RLE 解码与平面→像素打包。
// 与 cg.go 的边界：格式探测由 CheckCGFormat 调用 VspCheckfmt。
//
// VSP 的检查只看尺寸字段，没有魔数，所以它在探测顺序里排在 BMP/JPEG/WEBP 之后。
// 上游对目标缓冲区留了 10 像素边距并允许越界写；Go 版按精确尺寸分配并在写入前
// 判断 y，损坏数据会被截断而不是 panic。
//
// 本文件是 xsystem35（GPL-2.0-or-later）的移植，同样按 GPL-2.0-or-later 分发。

package gfx

// VSP 头里的固定偏移。
const (
	vspPaletteOffset = 0x0a // 调色板（16 色，每色 3 字节）
	vspDataOffset    = 0x3a // 像素数据
)

// vspHeader 对应 vsp.h 的 vsp_header。
type vspHeader struct {
	vspX0 int // 显示位置 x（以 8 像素为单位）
	vspY0 int // 显示位置 y
	vspXW int // 宽（以 8 像素为单位）
	vspYW int // 高
	vspPb int // 默认调色板 bank
	vspPp int // 调色板偏移
	vspDp int // 像素数据偏移
}

// vspExtractHeader 对应 vsp.c 的 extract_header。
// 头里的 (x0,y0) 是左上角，(x1,y1) 是右下角，宽高由两者相减得到。
func vspExtractHeader(b []byte) (*vspHeader, bool) {
	if len(b) < 10 {
		return nil, false
	}
	x0 := cgGetW(b, 0)
	y0 := cgGetW(b, 2)
	return &vspHeader{
		vspX0: x0,
		vspY0: y0,
		vspXW: cgGetW(b, 4) - x0,
		vspYW: cgGetW(b, 6) - y0,
		vspPb: int(b[9]),
		vspPp: vspPaletteOffset,
		vspDp: vspDataOffset,
	}, true
}

// VspCheckfmt 对应 vsp_checkfmt。
// 上限 401 是兼容 dalk 的破损 CG（正常高度上限 400）。
func VspCheckfmt(data []byte) bool {
	if len(data) < 8 {
		return false
	}
	x0 := cgGetW(data, 0)
	y0 := cgGetW(data, 2)
	w := cgGetW(data, 4) - x0
	h := cgGetW(data, 6) - y0
	if x0 < 0 || x0 > 80 || y0 < 0 || y0 > 400 {
		return false
	}
	if w < 0 || w > 80 || h < 0 || h > 401 {
		return false
	}
	return true
}

// VspExtract 对应 vsp_extract。
func VspExtract(data []byte) (*CG, bool) {
	vsp, ok := vspExtractHeader(data)
	if !ok {
		return nil, false
	}
	w := vsp.vspXW * 8
	h := vsp.vspYW
	if !cgCheckSize(w, h, 1) {
		return nil, false
	}
	if vsp.vspPp+16*3 > len(data) || vsp.vspDp > len(data) {
		return nil, false
	}
	cg := cgNew(CGVSP, vsp.vspX0*8, vsp.vspY0, w, h, 8)
	cg.Pal = make([]Color, 256)
	for i := 0; i < 16; i++ {
		p := data[vsp.vspPp+i*3:]
		// 上游顺序是 B,R,G，每个分量乘 17（0..15 扩展到 0..255）。
		// 其余 240 项上游是 malloc 未初始化内存，这里为 0；
		// cg_load 会按 bank 把前 16 色复制到对应位置。
		cg.Pal[i] = Color{B: p[0] * 17, R: p[1] * 17, G: p[2] * 17, A: 255}
	}
	cg.VSPBank = vsp.vspPb
	cg.Pic = make([]byte, w*h)
	if !vspDecode(vsp, cg.Pic, data[vsp.vspDp:]) {
		return nil, false
	}
	return cg, true
}

// vspDecode 对应 vsp.c 的 extract。
//
// 位布局：图像按列 x 压缩，每列分 4 个位平面（bit0..bit3）。每个平面的
// 一列高 yw 字节，字节的每一位是 8 个横向像素中对应 bit 的值。
// RLE 命令（第一个字节 c0）：
//
//	c0 >= 0x08      字面量，直接是该平面的字节；
//	c0 == 0x00      n=下一个字节+1，从“上一列”同一平面复制 n 字节；
//	c0 == 0x01      n=下一个字节+1，用再下一个字节填充 n 字节；
//	c0 == 0x02      n=下一个字节+1，用两个字节交替填充 2n 字节；
//	c0 == 0x03/04/05 n=下一个字节+1，与当前列 plane0/1/2 异或 mask，然后 mask=0；
//	c0 == 0x06      令 mask=0xff（不消耗长度、不前进 y）；
//	c0 == 0x07      下一个字节是字面量。
//
// 命令长度可能超过剩余高度，上游会写到相邻缓冲区；这里只写到 y < yw。
func vspDecode(vsp *vspHeader, pic, b []byte) bool {
	yw, xw := vsp.vspYW, vsp.vspXW
	// 每个位平面两份 yw 字节缓冲：bc 是当前列，bp 是上一列。
	// 上游把这 8 块放在一块 malloc 里，命令 0x00 从 bp 复制。
	buf := make([]byte, yw*8)
	var bc, bp [4][]byte
	for i := 0; i < 4; i++ {
		bc[i] = buf[yw*(i*2) : yw*(i*2+1)]
		bp[i] = buf[yw*(i*2+1) : yw*(i*2+2)]
	}

	pos := 0
	read := func() (byte, bool) {
		if pos >= len(b) {
			return 0, false
		}
		v := b[pos]
		pos++
		return v, true
	}
	mask := byte(0)

	for x := 0; x < xw; x++ {
		for pl := 0; pl < 4; pl++ {
			y := 0
			for y < yw {
				c0, ok := read()
				if !ok {
					return false
				}
				switch {
				case c0 >= 0x08:
					bc[pl][y] = c0
					y++
				case c0 == 0x00:
					n, ok := read()
					if !ok {
						return false
					}
					for i := 0; i < int(n)+1; i++ {
						if y < yw {
							bc[pl][y] = bp[pl][y]
						}
						y++
					}
				case c0 == 0x01:
					n, ok := read()
					if !ok {
						return false
					}
					v, ok := read()
					if !ok {
						return false
					}
					for i := 0; i < int(n)+1; i++ {
						if y < yw {
							bc[pl][y] = v
						}
						y++
					}
				case c0 == 0x02:
					n, ok := read()
					if !ok {
						return false
					}
					c1, ok := read()
					if !ok {
						return false
					}
					c2, ok := read()
					if !ok {
						return false
					}
					for i := 0; i < int(n)+1; i++ {
						if y < yw {
							bc[pl][y] = c1
						}
						y++
						if y < yw {
							bc[pl][y] = c2
						}
						y++
					}
				case c0 == 0x03 || c0 == 0x04 || c0 == 0x05:
					n, ok := read()
					if !ok {
						return false
					}
					src := bc[int(c0)-3]
					for i := 0; i < int(n)+1; i++ {
						if y < yw {
							bc[pl][y] = src[y] ^ mask
						}
						y++
					}
					mask = 0
				case c0 == 0x06:
					mask = 0xff
				case c0 == 0x07:
					v, ok := read()
					if !ok {
						return false
					}
					if y < yw {
						bc[pl][y] = v
					}
					y++
				}
			}
		}
		// 位平面 -> 8 个横向像素：每个像素的 4 个 bit 分别来自 4 个平面。
		for y := 0; y < yw; y++ {
			loc := (y*xw + x) * 8
			b0, b1, b2, b3 := bc[0][y], bc[1][y], bc[2][y], bc[3][y]
			pic[loc+0] = ((b0 >> 7) & 0x01) | ((b1 >> 6) & 0x02) | ((b2 >> 5) & 0x04) | ((b3 >> 4) & 0x08)
			pic[loc+1] = ((b0 >> 6) & 0x01) | ((b1 >> 5) & 0x02) | ((b2 >> 4) & 0x04) | ((b3 >> 3) & 0x08)
			pic[loc+2] = ((b0 >> 5) & 0x01) | ((b1 >> 4) & 0x02) | ((b2 >> 3) & 0x04) | ((b3 >> 2) & 0x08)
			pic[loc+3] = ((b0 >> 4) & 0x01) | ((b1 >> 3) & 0x02) | ((b2 >> 2) & 0x04) | ((b3 >> 1) & 0x08)
			pic[loc+4] = ((b0 >> 3) & 0x01) | ((b1 >> 2) & 0x02) | ((b2 >> 1) & 0x04) | ((b3 >> 0) & 0x08)
			pic[loc+5] = ((b0 >> 2) & 0x01) | ((b1 >> 1) & 0x02) | ((b2 >> 0) & 0x04) | ((b3 << 1) & 0x08)
			pic[loc+6] = ((b0 >> 1) & 0x01) | ((b1 >> 0) & 0x02) | ((b2 << 1) & 0x04) | ((b3 << 2) & 0x08)
			pic[loc+7] = ((b0 >> 0) & 0x01) | ((b1 << 1) & 0x02) | ((b2 << 2) & 0x04) | ((b3 << 3) & 0x08)
		}
		// 当前列变成下一列的“上一列”。
		for i := 0; i < 4; i++ {
			bc[i], bp[i] = bp[i], bc[i]
		}
	}
	return true
}
