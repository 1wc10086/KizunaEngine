// PC-98 640x400 16 色图形 VRAM。
//
// 两页、每页四个位平面。平面顺序沿用 UK2.EXE 的段顺序：
// A800（蓝，bit 0）、B000（红，bit 1）、B800（绿，bit 2）、E000（亮度，bit 3）。
// 模拟调色板使用硬件的 0xGRB 半字节顺序（端口 A8h/AAh=G、ACh=R、AEh=B）。
package engine

// RowBytes 是一行扫描线的字节数（640 像素 / 8）。
const RowBytes = 80

// Rows 是扫描线数。
const Rows = 400

// PlaneBytes 是一个位平面的字节数。
const PlaneBytes = RowBytes * Rows

// ScreenW/ScreenH 是逻辑分辨率。
const (
	ScreenW = 640
	ScreenH = 400
)

// Vram 是两页四平面的图形内存。
type Vram struct {
	Pages [2][4][PlaneBytes]byte
	// Access 是端口 A6h 选中的 CPU 访问页。
	Access int
	// Display 是端口 A4h 选中的显示页。
	Display int
	// Palette 是硬件调色板（0xGRB 字）。
	Palette [16]uint16
	// GraphicsOn 为假时整屏按黑色输出（原版关闭图形层的行为）。
	GraphicsOn bool
	Dirty      bool
}

// NewVram 建一块干净的 VRAM。
func NewVram() *Vram {
	return &Vram{GraphicsOn: true, Dirty: true}
}

// Get 读访问页的平面字节。
func (v *Vram) Get(plane, offset int) byte {
	if offset < 0 || offset >= PlaneBytes {
		return 0
	}
	return v.Pages[v.Access][plane][offset]
}

// Set 写访问页的平面字节。
func (v *Vram) Set(plane, offset int, value byte) {
	if v.Access == v.Display {
		v.Dirty = true
	}
	if offset >= 0 && offset < PlaneBytes {
		v.Pages[v.Access][plane][offset] = value
	}
}

// GetPage 读指定页。
func (v *Vram) GetPage(page, plane, offset int) byte {
	if offset < 0 || offset >= PlaneBytes {
		return 0
	}
	return v.Pages[page&1][plane][offset]
}

// SetPage 写指定页。
func (v *Vram) SetPage(page, plane, offset int, value byte) {
	if page&1 == v.Display {
		v.Dirty = true
	}
	if offset >= 0 && offset < PlaneBytes {
		v.Pages[page&1][plane][offset] = value
	}
}

// Pixel 返回一页上一个像素的调色板索引。
func (v *Vram) Pixel(page, x, y int) byte {
	if x < 0 || x >= ScreenW || y < 0 || y >= ScreenH {
		return 0
	}
	offset := y*RowBytes + x/8
	bit := 7 - (x & 7)
	var color byte
	for plane := 0; plane < 4; plane++ {
		color |= ((v.Pages[page&1][plane][offset] >> bit) & 1) << plane
	}
	return color
}

// SetPixel 写一个像素。
func (v *Vram) SetPixel(page, x, y int, color byte) {
	if x < 0 || x >= ScreenW || y < 0 || y >= ScreenH {
		return
	}
	offset := y*RowBytes + x/8
	mask := byte(0x80) >> (x & 7)
	for plane := 0; plane < 4; plane++ {
		if color&(1<<plane) != 0 {
			v.Pages[page&1][plane][offset] |= mask
		} else {
			v.Pages[page&1][plane][offset] &^= mask
		}
	}
	if page&1 == v.Display {
		v.Dirty = true
	}
}

// PaletteRGB 把 0xGRB 字展开成 8 位 RGB。
func PaletteRGB(word uint16) [3]byte {
	g := byte((word >> 8) & 0xf)
	r := byte((word >> 4) & 0xf)
	b := byte(word & 0xf)
	return [3]byte{r * 0x11, g * 0x11, b * 0x11}
}

// RenderRGBA 把显示页渲染成 640x400 RGBA。
func (v *Vram) RenderRGBA(out []byte) []byte {
	if cap(out) < ScreenW*ScreenH*4 {
		out = make([]byte, ScreenW*ScreenH*4)
	}
	out = out[:ScreenW*ScreenH*4]
	var colors [16][3]byte
	for i, word := range v.Palette {
		colors[i] = PaletteRGB(word)
	}
	page := &v.Pages[v.Display]
	for offset := 0; offset < PlaneBytes; offset++ {
		p0, p1, p2, p3 := page[0][offset], page[1][offset], page[2][offset], page[3][offset]
		for bit := 0; bit < 8; bit++ {
			shift := 7 - bit
			index := ((p0 >> shift) & 1) | ((p1>>shift)&1)<<1 | ((p2>>shift)&1)<<2 | ((p3>>shift)&1)<<3
			rgb := [3]byte{}
			if v.GraphicsOn {
				rgb = colors[index]
			}
			at := (offset*8 + bit) * 4
			out[at], out[at+1], out[at+2], out[at+3] = rgb[0], rgb[1], rgb[2], 255
		}
	}
	return out
}

// ClearPlanes 是 sub_1FF77/sub_1FF8D：清访问页里 mask 选中的平面。
func (v *Vram) ClearPlanes(mask uint16) {
	for plane := 0; plane < 4; plane++ {
		if mask&(1<<plane) != 0 {
			for i := range v.Pages[v.Access][plane] {
				v.Pages[v.Access][plane][i] = 0
			}
			if v.Access == v.Display {
				v.Dirty = true
			}
		}
	}
}

// CopyRows 是 sub_20536：在一页内按字节偏移复制若干行。
func (v *Vram) CopyRows(page, dst, src, width, rows int) {
	for row := 0; row < rows; row++ {
		for plane := 0; plane < 4; plane++ {
			for x := 0; x < width; x++ {
				s := src + row*RowBytes + x
				d := dst + row*RowBytes + x
				if s >= 0 && s < PlaneBytes && d >= 0 && d < PlaneBytes {
					v.SetPage(page, plane, d, v.Pages[page&1][plane][s])
				}
			}
		}
	}
}

// Invert 是 sub_20B56：在访问页上按字节/扫描线矩形取反指定平面。
func (v *Vram) Invert(x1, y1, x2, y2 int, planes uint16) {
	for y := max(y1, 0); y <= min(y2, Rows-1); y++ {
		for x := max(x1, 0); x <= min(x2, RowBytes-1); x++ {
			offset := y*RowBytes + x
			for plane := 0; plane < 4; plane++ {
				if planes&(1<<plane) != 0 {
					v.Set(plane, offset, ^v.Get(plane, offset))
				}
			}
		}
	}
}

// FrameRect 是 sub_20644：用给定颜色画矩形边框（水平坐标是字节列）。
// 竖边内缩四个像素，与原版边掩码一致。
func (v *Vram) FrameRect(x1, y1, x2, y2 int, color byte) {
	if color > 15 || x2 < x1 || x1 < 0 || x1 > 0x4f || x2 > 0x4f || y2 < y1 || y1 < 0 || y1 > 0x18f || y2 > 0x18f {
		return
	}
	// DS:822 把逻辑 GRB 颜色映射到位平面顺序。
	colorMap := [16]byte{0, 4, 2, 6, 1, 5, 3, 7, 8, 12, 10, 14, 9, 13, 11, 15}
	color = colorMap[color]
	for y := y1; y <= y2; y++ {
		edgeRow := y == y1 || y == y2
		for x := x1; x <= x2; x++ {
			var mask byte
			switch {
			case x == x1:
				if edgeRow && x1 < x2 {
					mask = 0x0f
				} else {
					mask = 0x08
				}
			case x == x2:
				if edgeRow && x1 < x2 {
					mask = 0xf0
				} else {
					mask = 0x10
				}
			case edgeRow && x1 < x2:
				mask = 0xff
			default:
				continue
			}
			offset := y*RowBytes + x
			for plane := 0; plane < 4; plane++ {
				value := v.Get(plane, offset)
				if color&(1<<plane) != 0 {
					value |= mask
				} else {
					value &^= mask
				}
				v.Set(plane, offset, value)
			}
		}
	}
}

// XorOutline 是 sub_20578：GDC 补码模式的矩形轮廓（拖动/缩放反馈）。
// 画两次即可恢复 VRAM。
func (v *Vram) XorOutline(x1, y1, x2, y2 int) {
	clampX := func(value int) int { return min(max(value, 0), ScreenW-1) }
	clampY := func(value int) int { return min(max(value, 0), ScreenH-1) }
	x1, y1, x2, y2 = clampX(x1), clampY(y1), clampX(x2), clampY(y2)
	if x1 == x2 || y1 == y2 {
		return
	}
	page := v.Display
	flip := func(x, y int) {
		offset := y*RowBytes + x/8
		mask := byte(0x80) >> (x & 7)
		for plane := 0; plane < 3; plane++ {
			v.SetPage(page, plane, offset, v.Pages[page][plane][offset]^mask)
		}
	}
	lx, hx := min(x1, x2), max(x1, x2)
	ly, hy := min(y1, y2), max(y1, y2)
	for x := lx; x <= hx; x++ {
		flip(x, ly)
		flip(x, hy)
	}
	for y := ly + 1; y < hy; y++ {
		flip(lx, y)
		flip(hx, y)
	}
}
