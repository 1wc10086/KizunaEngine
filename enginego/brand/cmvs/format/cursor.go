package format

import "fmt"

// 本文件对应 Rust format/cursor.rs：单图 BI_RGB CUR（4/8/24/32 位）解析与编码、
// 位图解包、AND/XOR 或 alpha 合成，以及 CursorVisibility 自动隐藏跟踪。
// CUR 只承载单帧位图，Rust 原文件没有动画或帧序列字段，故这里也不引入；
// 缺失的是 CursorDib::encode、CursorBitmap 的 alpha/and_mask/composite 访问路径，
// 本次一并补齐，并保留原有的 Cursor/DecodeCursor/CursorAutohide 便捷接口。

func cursorU16(b []byte, at int) uint16 { return uint16(b[at]) | uint16(b[at+1])<<8 }
func cursorU32(b []byte, at int) uint32 {
	return uint32(b[at]) | uint32(b[at+1])<<8 | uint32(b[at+2])<<16 | uint32(b[at+3])<<24
}
func cursorPutU16(b []byte, at int, v uint16) {
	b[at] = byte(v)
	b[at+1] = byte(v >> 8)
}
func cursorPutU32(b []byte, at int, v uint32) {
	b[at] = byte(v)
	b[at+1] = byte(v >> 8)
	b[at+2] = byte(v >> 16)
	b[at+3] = byte(v >> 24)
}
func cursorStride(w, bits int) int { return (w*bits + 31) / 32 * 4 }

// CursorDIB 是 CUR 目录项之后的单个 BI_RGB DIB（Rust CursorDib）：
// Palette 为原始 BGRA（每项 4 字节），Xor/And 平面均自下而上、按 DWORD 对齐行。
type CursorDIB struct {
	Width, Height      int
	HotspotX, HotspotY uint16
	Bits               uint16
	Palette            []byte
	Xor                []byte
	And                []byte
}

// ParseCursorDIB 严格按 Rust CursorDib::parse 校验 22 字节 CUR 目录与 40 字节
// BITMAPINFOHEADER，只接受单图、4/8/24/32 位、自下而上的 BI_RGB。
func ParseCursorDIB(raw []byte) (*CursorDIB, error) {
	if len(raw) < 22 || cursorU16(raw, 0) != 0 || cursorU16(raw, 2) != 2 || cursorU16(raw, 4) != 1 {
		return nil, fmt.Errorf("expected single-image CUR directory")
	}
	width := int(raw[6])
	if raw[6] == 0 {
		width = 256
	}
	height := int(raw[7])
	if raw[7] == 0 {
		height = 256
	}
	hotX, hotY := cursorU16(raw, 10), cursorU16(raw, 12)
	if raw[9] != 0 || int(hotX) >= width || int(hotY) >= height {
		return nil, fmt.Errorf("invalid CUR reserved field or hotspot")
	}
	start := uint64(cursorU32(raw, 18))
	size := uint64(cursorU32(raw, 14))
	if start < 22 || size < 40 || start+size != uint64(len(raw)) {
		return nil, fmt.Errorf("CUR image range does not match file")
	}
	b := raw[start:]
	if cursorU32(b, 0) != 40 || cursorU32(b, 4) != uint32(width) || cursorU32(b, 8) != uint32(2*height) ||
		cursorU16(b, 12) != 1 || cursorU32(b, 16) != 0 {
		return nil, fmt.Errorf("unsupported CUR DIB layout; expected bottom-up 4/8/24/32-bit BI_RGB")
	}
	bits := cursorU16(b, 14)
	if bits != 4 && bits != 8 && bits != 24 && bits != 32 {
		return nil, fmt.Errorf("unsupported CUR DIB layout; expected bottom-up 4/8/24/32-bit BI_RGB")
	}
	colors := 0
	switch bits {
	case 4, 8:
		maxColors := 1 << uint(bits)
		used := cursorU32(b, 32)
		if used == 0 {
			used = uint32(maxColors)
		}
		if int(used) > maxColors {
			return nil, fmt.Errorf("CUR palette exceeds bit-depth limit")
		}
		colors = int(used)
	default: // 24/32
		if cursorU32(b, 32) != 0 {
			return nil, fmt.Errorf("24-bit or 32-bit CUR palette is unsupported")
		}
	}
	xorStride := cursorStride(width, int(bits))
	andStride := cursorStride(width, 1)
	pixels := 40 + colors*4
	mask := pixels + xorStride*height
	if mask+andStride*height != len(b) {
		return nil, fmt.Errorf("CUR palette or pixel planes are truncated")
	}
	return &CursorDIB{
		Width: width, Height: height,
		HotspotX: hotX, HotspotY: hotY,
		Bits:    bits,
		Palette: b[40:pixels],
		Xor:     b[pixels:mask],
		And:     b[mask:],
	}, nil
}

// Encode 按 Rust CursorDib::encode 重新拼出完整 CUR 文件：
// 22 字节目录（类型 2、计数 1、宽高、调色板数、热点、大小/偏移）+ 40 字节 DIB 头 +
// 调色板 + XOR/AND 平面，最后用解包器自检一遍。
func (d *CursorDIB) Encode() ([]byte, error) {
	if d.Width < 1 || d.Width > 256 || d.Height < 1 || d.Height > 256 ||
		(d.Bits != 4 && d.Bits != 8 && d.Bits != 24 && d.Bits != 32) ||
		len(d.Palette)%4 != 0 || len(d.Palette) > 1024 ||
		len(d.Xor) != cursorStride(d.Width, int(d.Bits))*d.Height ||
		len(d.And) != cursorStride(d.Width, 1)*d.Height {
		return nil, fmt.Errorf("invalid CUR dimensions, palette or planes")
	}
	colors := len(d.Palette) / 4
	if d.Bits <= 8 {
		if colors < 1 || colors > 1<<uint(d.Bits) {
			return nil, fmt.Errorf("invalid CUR palette for bit depth")
		}
	} else if colors != 0 {
		return nil, fmt.Errorf("invalid CUR palette for bit depth")
	}
	out := make([]byte, 62)
	cursorPutU16(out, 2, 2)
	cursorPutU16(out, 4, 1)
	cursorPutU16(out, 10, d.HotspotX)
	cursorPutU16(out, 12, d.HotspotY)
	cursorPutU16(out, 34, 1)
	cursorPutU16(out, 36, d.Bits)
	out[6] = byte(d.Width)
	out[7] = byte(d.Height)
	out[8] = byte(colors)
	payload := len(d.Xor) + len(d.And)
	cursorPutU32(out, 14, uint32(40+len(d.Palette)+payload))
	cursorPutU32(out, 18, 22)
	cursorPutU32(out, 22, 40)
	cursorPutU32(out, 26, uint32(d.Width))
	cursorPutU32(out, 30, uint32(2*d.Height))
	cursorPutU32(out, 42, uint32(payload))
	cursorPutU32(out, 54, uint32(colors))
	out = append(out, d.Palette...)
	out = append(out, d.Xor...)
	out = append(out, d.And...)
	if _, err := DecodeCursorBitmap(out); err != nil {
		return nil, err
	}
	return out, nil
}

// CursorBitmap 是解包后的单帧光标（Rust CursorBitmap）：
// XorRGB 为自上而下的 RGB，AndMask 为 AND 掩码，Alpha 仅在 32 位且存在非零 alpha 时非 nil。
type CursorBitmap struct {
	Width, Height      int
	HotspotX, HotspotY uint16
	XorRGB             [][3]byte
	AndMask            []bool
	Alpha              []byte
}

// DecodeCursorBitmap 解析并解包一个 CUR。
func DecodeCursorBitmap(raw []byte) (*CursorBitmap, error) {
	dib, err := ParseCursorDIB(raw)
	if err != nil {
		return nil, err
	}
	return decodeCursorDIB(dib)
}

func decodeCursorDIB(dib *CursorDIB) (*CursorBitmap, error) {
	xorStride := cursorStride(dib.Width, int(dib.Bits))
	andStride := cursorStride(dib.Width, 1)
	xorRGB := make([][3]byte, 0, dib.Width*dib.Height)
	andMask := make([]bool, 0, dib.Width*dib.Height)
	var alpha []byte
	if dib.Bits == 32 {
		alpha = make([]byte, 0, dib.Width*dib.Height)
	}
	// DIB 行自下而上，这里翻转为自上而下，与 Rust 的 y in (0..height).rev() 一致。
	for y := dib.Height - 1; y >= 0; y-- {
		for x := 0; x < dib.Width; x++ {
			var color []byte
			switch dib.Bits {
			case 32:
				at := y*xorStride + x*4
				alpha = append(alpha, dib.Xor[at+3])
				color = dib.Xor[at:]
			case 24:
				color = dib.Xor[y*xorStride+x*3:]
			default:
				var index int
				if dib.Bits == 4 {
					byt := dib.Xor[y*xorStride+x/2]
					if x%2 == 0 {
						index = int(byt >> 4)
					} else {
						index = int(byt & 0x0f)
					}
				} else {
					index = int(dib.Xor[y*xorStride+x])
				}
				if index >= len(dib.Palette)/4 {
					return nil, fmt.Errorf("CUR pixel index outside palette")
				}
				color = dib.Palette[index*4:]
			}
			xorRGB = append(xorRGB, [3]byte{color[2], color[1], color[0]})
			andMask = append(andMask, dib.And[y*andStride+x/8]&(128>>uint(x%8)) != 0)
		}
	}
	nonzero := false
	for _, a := range alpha {
		if a != 0 {
			nonzero = true
			break
		}
	}
	if !nonzero {
		alpha = nil
	}
	return &CursorBitmap{
		Width: dib.Width, Height: dib.Height,
		HotspotX: dib.HotspotX, HotspotY: dib.HotspotY,
		XorRGB: xorRGB, AndMask: andMask, Alpha: alpha,
	}, nil
}

// RGBA 产出直通 RGBA（Rust CursorBitmap::rgba）。无 alpha 平面时 AND 置位为透明；
// AND 置位且 XOR 颜色非黑的“反色”像素无法用 RGBA 表示，按 Rust 返回错误，
// 调用方应改用 Composite。
func (c *CursorBitmap) RGBA() ([]byte, error) {
	out := make([]byte, 0, c.Width*c.Height*4)
	for i, rgb := range c.XorRGB {
		var a byte
		if c.Alpha != nil {
			a = c.Alpha[i]
		} else {
			if c.AndMask[i] && rgb != [3]byte{} {
				return nil, fmt.Errorf("native RGBA cursor cannot represent AND/XOR inversion")
			}
			if c.AndMask[i] {
				a = 0
			} else {
				a = 255
			}
		}
		out = append(out, rgb[0], rgb[1], rgb[2], a)
	}
	return out, nil
}

// Composite 把光标合成到同尺寸、自上而下的 RGB 背景上（Rust CursorBitmap::composite）：
// 有 alpha 时按 (src*a + dst*(255-a) + 127)/255 混合，否则按 AND/XOR 规则。
func (c *CursorBitmap) Composite(background [][3]byte) ([][3]byte, error) {
	if len(background) != len(c.XorRGB) {
		return nil, fmt.Errorf("cursor background dimensions differ")
	}
	out := make([][3]byte, len(background))
	if c.Alpha != nil {
		for i := range background {
			a := uint32(c.Alpha[i])
			for ch := 0; ch < 3; ch++ {
				out[i][ch] = byte((uint32(c.XorRGB[i][ch])*a + uint32(background[i][ch])*(255-a) + 127) / 255)
			}
		}
		return out, nil
	}
	for i := range background {
		for ch := 0; ch < 3; ch++ {
			old := background[i][ch]
			if !c.AndMask[i] {
				old = 0
			}
			out[i][ch] = old ^ c.XorRGB[i][ch]
		}
	}
	return out, nil
}

// Cursor 为单图 BI_RGB CUR 解码结果，Pixels 为自上而下 RGBA（Rust CursorBitmap::rgba 语义）。
// 保留此结构是为了既有调用方；需要 AND/XOR 合成时改用 CursorBitmap.Composite。
type Cursor struct {
	W, H   int
	HotX   int
	HotY   int
	Bits   int
	Pixels []byte // RGBA，W*H*4
}

// DecodeCursor 是 CursorBitmap 解包 + RGBA 的便捷封装。
func DecodeCursor(data []byte) (*Cursor, error) {
	dib, err := ParseCursorDIB(data)
	if err != nil {
		return nil, err
	}
	bitmap, err := decodeCursorDIB(dib)
	if err != nil {
		return nil, err
	}
	pixels, err := bitmap.RGBA()
	if err != nil {
		return nil, err
	}
	return &Cursor{
		W: dib.Width, H: dib.Height,
		HotX: int(dib.HotspotX), HotY: int(dib.HotspotY),
		Bits: int(dib.Bits), Pixels: pixels,
	}, nil
}

// CursorAutohide 对应 Rust CursorVisibility：逻辑指针移动驱动、u32 毫秒时钟的自动隐藏跟踪。
// mode=0 时挂起自动显隐但保留当前可见性；截止比较按 Rust 原始无符号回绕语义，不改用 elapsed。
type CursorAutohide struct {
	posX, posY int
	movedAt    uint32
	visible    bool
	Init       bool
}

// CursorVisibility 是 Rust 类型名的别名，便于对照移植。
type CursorVisibility = CursorAutohide

// Update 传入当前时钟/模式/是否活跃/逻辑坐标，返回当前可见性。
func (c *CursorAutohide) Update(now, mode uint32, active bool, x, y int) bool {
	if !c.Init {
		c.visible = true
		c.Init = true
	}
	if active {
		if x != c.posX || y != c.posY {
			c.posX, c.posY = x, y
			c.movedAt = now
		}
		if mode != 0 {
			c.visible = now < c.movedAt+mode*5000
		}
	}
	return c.visible
}
