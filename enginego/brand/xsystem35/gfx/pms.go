// pms.go 对应上游 src/pms.c / pms.h：PMS8（调色板）与 PMS16（RGB565，可带 8 位 alpha）。
//
// 实现范围：PMS 头解析、8 位 RLE 解码、16 位 RLE 解码、alpha（shadow）平面。
// 与 cg.go 的边界：格式探测由 CheckCGFormat 调用 Pms256Checkfmt / Pms64kCheckfmt。
//
// PMS 的 RLE 是按行进行的，游程长度允许超过行宽（上游会跨行写），这里保持
// 同样的平面索引方式，只在缓冲区末尾截断，避免 Go 的切片越界 panic。
// 上游给目标缓冲区多留了 10 像素边距；可见区域是 w*h，Go 版按精确尺寸分配。
//
// 本文件是 xsystem35（GPL-2.0-or-later）的移植，同样按 GPL-2.0-or-later 分发。

package gfx

// pmsHeader 对应 pms.h 的 pms_header。
type pmsHeader struct {
	pmsVer     int
	pmsHdrSize int
	pmsBpp     int // 像素位深 8/16
	pmsBppS    int // shadow 位深
	pmsSf      int // sprite flag（未使用）
	pmsBf      int // 调色板 bank 掩码
	pmsX0      int // 显示位置 x
	pmsY0      int // 显示位置 y
	pmsXW      int // 宽
	pmsYW      int // 高
	pmsDp      int // 像素数据偏移
	pmsPp      int // 调色板（8bpp）或 shadow（16bpp）偏移
	pmsCp      int // 注释偏移
}

// pmsExtractHeader 对应 pms.c 的 extract_header。
// 上游按偏移直接读；这里要求至少 44 字节（pmsCp 在 40..43）。
func pmsExtractHeader(b []byte) (*pmsHeader, bool) {
	if len(b) < 44 {
		return nil, false
	}
	return &pmsHeader{
		pmsVer:     cgGetW(b, 2),
		pmsHdrSize: cgGetW(b, 4),
		pmsBpp:     int(b[6]),
		pmsBppS:    int(b[7]),
		pmsSf:      int(b[8]),
		pmsBf:      cgGetW(b, 10),
		pmsX0:      cgGetDW(b, 16),
		pmsY0:      cgGetDW(b, 20),
		pmsXW:      cgGetDW(b, 24),
		pmsYW:      cgGetDW(b, 28),
		pmsDp:      cgGetDW(b, 32),
		pmsPp:      cgGetDW(b, 36),
		pmsCp:      cgGetDW(b, 40),
	}, true
}

// pmsCheckfmt 是 pms256_checkfmt / pms64k_checkfmt 的公共部分。
// 魔数是 "PM"（0x50 0x4d），偏移 6 是像素位深，尺寸字段必须非负。
func pmsCheckfmt(data []byte, bpp int) bool {
	if len(data) < 32 {
		return false
	}
	if data[0] != 0x50 || data[1] != 0x4d {
		return false
	}
	if int(data[6]) != bpp {
		return false
	}
	x := cgGetDW(data, 16)
	y := cgGetDW(data, 20)
	w := cgGetDW(data, 24)
	h := cgGetDW(data, 28)
	return x >= 0 && y >= 0 && w >= 0 && h >= 0
}

// Pms256Checkfmt 对应 pms256_checkfmt。
func Pms256Checkfmt(data []byte) bool { return pmsCheckfmt(data, 8) }

// Pms64kCheckfmt 对应 pms64k_checkfmt。
func Pms64kCheckfmt(data []byte) bool { return pmsCheckfmt(data, 16) }

// Pms256Extract 对应 pms256_extract：调色板 + 8bpp RLE。
func Pms256Extract(data []byte) (*CG, bool) {
	pms, ok := pmsExtractHeader(data)
	if !ok || pms.pmsXW < 0 || pms.pmsYW < 0 || pms.pmsX0 < 0 || pms.pmsY0 < 0 {
		return nil, false
	}
	if !cgCheckSize(pms.pmsXW, pms.pmsYW, 1) {
		return nil, false
	}
	if pms.pmsPp < 0 || pms.pmsPp+256*3 > len(data) {
		return nil, false
	}
	if pms.pmsDp < 0 || pms.pmsDp > len(data) {
		return nil, false
	}
	cg := cgNew(CGPMS8, pms.pmsX0, pms.pmsY0, pms.pmsXW, pms.pmsYW, 8)
	cg.Pal = make([]Color, 256)
	for i := 0; i < 256; i++ {
		p := data[pms.pmsPp+i*3:]
		cg.Pal[i] = Color{R: p[0], G: p[1], B: p[2], A: 255}
	}
	cg.PMSBank = pms.pmsBf
	cg.Pic = make([]byte, pms.pmsXW*pms.pmsYW)
	if !pmsDecode8(pms.pmsXW, pms.pmsYW, cg.Pic, data[pms.pmsDp:]) {
		return nil, false
	}
	return cg, true
}

// Pms64kExtract 对应 pms64k_extract：16bpp RLE + 可选 8bpp shadow。
func Pms64kExtract(data []byte) (*CG, bool) {
	pms, ok := pmsExtractHeader(data)
	if !ok || pms.pmsXW < 0 || pms.pmsYW < 0 || pms.pmsX0 < 0 || pms.pmsY0 < 0 {
		return nil, false
	}
	if !cgCheckSize(pms.pmsXW, pms.pmsYW, 2) {
		return nil, false
	}
	if pms.pmsDp < 0 || pms.pmsDp > len(data) {
		return nil, false
	}
	w, h := pms.pmsXW, pms.pmsYW
	pix := make([]uint16, w*h)
	if !pmsDecode16(w, h, pix, data[pms.pmsDp:]) {
		return nil, false
	}
	cg := cgNew(CGPMS16, pms.pmsX0, pms.pmsY0, w, h, 16)
	// Depth 16 的 Pic 是小端 RGB565 字节流（与 Surface 的 uint32 RGB565 值对应）。
	cg.Pic = make([]byte, w*h*2)
	for i, v := range pix {
		cg.Pic[i*2] = byte(v)
		cg.Pic[i*2+1] = byte(v >> 8)
	}
	// pmsPp 非 0 时是 8 位 shadow（alpha）平面的压缩数据。
	if pms.pmsPp != 0 {
		if pms.pmsPp < 0 || pms.pmsPp > len(data) {
			return nil, false
		}
		alpha := make([]byte, w*h)
		if !pmsDecode8(w, h, alpha, data[pms.pmsPp:]) {
			return nil, false
		}
		cg.Alpha = alpha
	}
	return cg, true
}

// pmsDecode8 对应 pms.c 的 extract_8bit。
//
// 行内游程命令（c0）：
//
//	c0 <= 0xf7      字面量像素；
//	c0 == 0xff      n=下一字节+3，从上一行复制 n 像素；
//	c0 == 0xfe      n=下一字节+3，从上两行复制 n 像素；
//	c0 == 0xfd      n=下一字节+4，用再下一个字节填充 n 像素；
//	c0 == 0xfc      n=(下一字节+3)*2，用两个字节交替填充；
//	c0 == 0xf8..0xfb 落到 else：下一个字节是字面量像素。
func pmsDecode8(w, h int, pic, b []byte) bool {
	pos := 0
	read := func() (int, bool) {
		if pos >= len(b) {
			return 0, false
		}
		v := int(b[pos])
		pos++
		return v, true
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; {
			loc := y*w + x
			c0, ok := read()
			if !ok {
				return false
			}
			switch {
			case c0 <= 0xf7:
				pic[loc] = byte(c0)
				x++
			case c0 == 0xff:
				n, ok := read()
				if !ok {
					return false
				}
				l := n + 3
				x += l
				pmsCopyPrev(pic, loc, w, l)
			case c0 == 0xfe:
				n, ok := read()
				if !ok {
					return false
				}
				l := n + 3
				x += l
				pmsCopyPrev(pic, loc, w*2, l)
			case c0 == 0xfd:
				n, ok := read()
				if !ok {
					return false
				}
				l := n + 4
				x += l
				v, ok := read()
				if !ok {
					return false
				}
				pmsFill(pic, loc, l, byte(v))
			case c0 == 0xfc:
				n, ok := read()
				if !ok {
					return false
				}
				l := (n + 3) * 2
				x += l
				c1, ok := read()
				if !ok {
					return false
				}
				c2, ok := read()
				if !ok {
					return false
				}
				pmsFill2(pic, loc, l, byte(c1), byte(c2))
			default: // 0xf8..0xfb
				v, ok := read()
				if !ok {
					return false
				}
				pic[loc] = byte(v)
				x++
			}
		}
	}
	return true
}

// pmsDecode16 对应 pms.c 的 extract_16bit。
//
// 行内游程命令（c0），像素单位是 uint16：
//
//	c0 <= 0xf7      两个字面量字节组成一个像素；
//	c0 == 0xff      n=下一字节+2，从上一行复制；
//	c0 == 0xfe      n=下一字节+2，从上两行复制；
//	c0 == 0xfd      n=下一字节+3，用两个字节组成的像素填充；
//	c0 == 0xfc      n=(下一字节+2)*2，用两个像素交替填充；
//	c0 == 0xfb      从左上角复制一个像素；
//	c0 == 0xfa      从右上角复制一个像素；
//	c0 == 0xf9      n=下一字节+1，先读 2 字节组成基色 pc0，再逐字节展开
//	                低位的 pc1：每像素 = pc0 | pc1；
//	其它(0xf8)      两个字节的字面量像素。
func pmsDecode16(w, h int, pic []uint16, b []byte) bool {
	pos := 0
	read := func() (int, bool) {
		if pos >= len(b) {
			return 0, false
		}
		v := int(b[pos])
		pos++
		return v, true
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; {
			loc := y*w + x
			c0, ok := read()
			if !ok {
				return false
			}
			switch {
			case c0 <= 0xf7:
				c1, ok := read()
				if !ok {
					return false
				}
				pic[loc] = uint16(c0 | c1<<8)
				x++
			case c0 == 0xff:
				n, ok := read()
				if !ok {
					return false
				}
				l := n + 2
				x += l
				pmsCopyPrev16(pic, loc, w, l)
			case c0 == 0xfe:
				n, ok := read()
				if !ok {
					return false
				}
				l := n + 2
				x += l
				pmsCopyPrev16(pic, loc, w*2, l)
			case c0 == 0xfd:
				n, ok := read()
				if !ok {
					return false
				}
				l := n + 3
				x += l
				c1, ok := read()
				if !ok {
					return false
				}
				c2, ok := read()
				if !ok {
					return false
				}
				pmsFill16(pic, loc, l, uint16(c1|c2<<8))
			case c0 == 0xfc:
				n, ok := read()
				if !ok {
					return false
				}
				l := (n + 2) * 2
				x += l
				a, ok := read()
				if !ok {
					return false
				}
				b1, ok := read()
				if !ok {
					return false
				}
				pc0 := uint16(a | b1<<8)
				a, ok = read()
				if !ok {
					return false
				}
				b1, ok = read()
				if !ok {
					return false
				}
				pc1 := uint16(a | b1<<8)
				pmsFill2_16(pic, loc, l, pc0, pc1)
			case c0 == 0xfb:
				x++
				if loc < len(pic) {
					if s := loc - w - 1; s >= 0 {
						pic[loc] = pic[s]
					}
				}
			case c0 == 0xfa:
				x++
				if loc < len(pic) {
					if s := loc - w + 1; s >= 0 && s < len(pic) {
						pic[loc] = pic[s]
					}
				}
			case c0 == 0xf9:
				n, ok := read()
				if !ok {
					return false
				}
				l := n + 1
				x += l
				c1, ok := read()
				if !ok {
					return false
				}
				c2, ok := read()
				if !ok {
					return false
				}
				pc0 := ((c1 & 0xe0) << 8) + ((c1 & 0x18) << 6) + ((c1 & 0x07) << 2)
				pc1 := ((c2 & 0xc0) << 5) + ((c2 & 0x3c) << 3) + (c2 & 0x03)
				if loc < len(pic) {
					// 第一个像素上游用的是加法（不是 |），保留。
					pic[loc] = uint16(pc0 + pc1)
				}
				for i := 1; i < l; i++ {
					v, ok := read()
					if !ok {
						return false
					}
					pc1 = ((v & 0xc0) << 5) + ((v & 0x3c) << 3) + (v & 0x03)
					if loc+i < len(pic) {
						pic[loc+i] = uint16(pc0 | pc1)
					}
				}
			default: // 0xf8
				c1, ok := read()
				if !ok {
					return false
				}
				c2, ok := read()
				if !ok {
					return false
				}
				x++
				if loc < len(pic) {
					pic[loc] = uint16(c1 | c2<<8)
				}
			}
		}
	}
	return true
}

// pmsCopyPrev 是 8bpp 的跨行复制。源比缓冲区短（第一行就引用上一行）时补 0，
// 目标越界时截断；上游这两种情况都是越界访问。
func pmsCopyPrev(pic []byte, loc, scanline, l int) {
	src := loc - scanline
	for i := 0; i < l; i++ {
		d := loc + i
		if d >= len(pic) {
			break
		}
		s := src + i
		if s < 0 {
			pic[d] = 0
		} else {
			pic[d] = pic[s]
		}
	}
}

// pmsFill 对应 memset(pic+loc, v, l)，越界截断。
func pmsFill(pic []byte, loc, l int, v byte) {
	for i := 0; i < l; i++ {
		d := loc + i
		if d >= len(pic) {
			break
		}
		pic[d] = v
	}
}

// pmsFill2 对应两字节交替填充，越界截断。
func pmsFill2(pic []byte, loc, l int, c0, c1 byte) {
	for i := 0; i < l; i += 2 {
		d := loc + i
		if d >= len(pic) {
			break
		}
		pic[d] = c0
		if d+1 < len(pic) {
			pic[d+1] = c1
		}
	}
}

// pmsCopyPrev16 是 16bpp 的跨行复制，语义同 pmsCopyPrev。
func pmsCopyPrev16(pic []uint16, loc, scanline, l int) {
	src := loc - scanline
	for i := 0; i < l; i++ {
		d := loc + i
		if d >= len(pic) {
			break
		}
		s := src + i
		if s < 0 {
			pic[d] = 0
		} else {
			pic[d] = pic[s]
		}
	}
}

// pmsFill16 对应 16bpp 的定值填充，越界截断。
func pmsFill16(pic []uint16, loc, l int, v uint16) {
	for i := 0; i < l; i++ {
		d := loc + i
		if d >= len(pic) {
			break
		}
		pic[d] = v
	}
}

// pmsFill2_16 对应 16bpp 的两像素交替填充，越界截断。
func pmsFill2_16(pic []uint16, loc, l int, c0, c1 uint16) {
	for i := 0; i < l; i += 2 {
		d := loc + i
		if d >= len(pic) {
			break
		}
		pic[d] = c0
		if d+1 < len(pic) {
			pic[d+1] = c1
		}
	}
}
