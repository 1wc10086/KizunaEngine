// bmp.go 对应上游 src/bmp.c / bmp.h：8 位（调色板）和 24 位（转 RGB565）BMP CG。
//
// 实现范围：BMP 头解析、8bpp 调色板与像素、24bpp 像素。上游把 24bpp BMP
// 统一转成 16bpp RGB565（cg->depth 仍是 16），这里保持一致。
// 与 cg.go 的边界：格式探测由 CheckCGFormat 按上游顺序调用本文件的 Checkfmt。
//
// 上游用 malloc + 裸指针并给目标缓冲区多留 10 像素边距；Go 版按精确尺寸分配，
// 所有偏移先做长度检查，损坏文件返回 (nil,false)。
//
// 本文件是 xsystem35（GPL-2.0-or-later）的移植，同样按 GPL-2.0-or-later 分发。

package gfx

// BMP 头类型（bmp.h 的 BMP_Type）。
const (
	bmpOS2 = 1
	bmpWIN = 2
)

// bmpHeader 对应 bmp.h 的 bmp_header。
type bmpHeader struct {
	bmpSize    int // 头+数据大小
	bmpXW      int // 宽
	bmpYW      int // 高
	bmpBpp     int // 位深
	bmpCp      int // 注释指针
	bmpImgSize int // 图像数据大小
	bmpDp      int // 像素数据偏移
	bmpPp      int // 调色板偏移
	bmpTp      int // BMP_OS2 / BMP_WIN
}

// bmpExtractHeader 对应 bmp.c 的 extract_header。
// 上游按偏移直接读；这里要求至少 38 字节（bmpImgSize 在 34..37）。
func bmpExtractHeader(b []byte) (*bmpHeader, bool) {
	if len(b) < 38 {
		return nil, false
	}
	h := &bmpHeader{
		bmpSize:    cgGetDW(b, 2),
		bmpDp:      cgGetDW(b, 10),
		bmpXW:      cgGetDW(b, 18),
		bmpYW:      cgGetDW(b, 22),
		bmpBpp:     cgGetW(b, 28),
		bmpCp:      cgGetDW(b, 30),
		bmpImgSize: cgGetDW(b, 34),
	}
	// 调色板偏移 = 14 字节文件头 + DIB 头里声明的调色板大小；
	// 24bpp 没有调色板，上游把 bmpPp 置 0。
	if h.bmpBpp == 24 {
		h.bmpPp = 0
	} else {
		h.bmpPp = 14 + cgGetDW(b, 14)
	}
	// DIB 头大小 12 是 OS/2 BITMAPCOREHEADER，其余按 Windows 头处理。
	if cgGetDW(b, 14) == 12 {
		h.bmpTp = bmpOS2
	} else {
		h.bmpTp = bmpWIN
	}
	return h, true
}

// bmpGetPal 对应 bmp.c 的 getpal。
// 注意上游的字节顺序是 B,R,G（不是常见的 B,G,R）：第一个字节进蓝色，
// 第二个进红色，第三个进绿色。这是上游的既定行为，必须保留。
func bmpGetPal(b []byte) []Color {
	pal := make([]Color, 256)
	for i := 0; i < 256; i++ {
		pal[i] = Color{B: b[i*3], R: b[i*3+1], G: b[i*3+2], A: 255}
	}
	return pal
}

// bmpLineNeed 对应上游的 DWORD 整列化：每行字节数补齐到 4 的倍数。
func bmpLineNeed(width, bpp int) int {
	n := width * bpp / 8
	if n%4 != 0 {
		n = (n/4 + 1) * 4
	}
	return n
}

// Bmp256Checkfmt 对应 bmp256_checkfmt。
func Bmp256Checkfmt(data []byte) bool {
	if len(data) < 30 || data[0] != 'B' || data[1] != 'M' {
		return false
	}
	w := cgGetDW(data, 18)
	h := cgGetDW(data, 22)
	bpp := cgGetW(data, 28)
	if bpp != 8 {
		return false
	}
	return w >= 0 && h >= 0
}

// Bmp256Extract 对应 bmp256_extract：调色板 + 自下而上的 8bpp 行。
func Bmp256Extract(data []byte) (*CG, bool) {
	h, ok := bmpExtractHeader(data)
	if !ok || h.bmpBpp != 8 || h.bmpXW < 0 || h.bmpYW < 0 {
		return nil, false
	}
	if !cgCheckSize(h.bmpXW, h.bmpYW, 1) {
		return nil, false
	}
	if h.bmpPp < 0 || h.bmpPp+256*3 > len(data) {
		return nil, false
	}
	lineNeed := bmpLineNeed(h.bmpXW, 8)
	if h.bmpDp < 0 || int64(h.bmpDp)+int64(lineNeed)*int64(h.bmpYW) > int64(len(data)) {
		return nil, false
	}
	cg := cgNew(CGBMP8, 0, 0, h.bmpXW, h.bmpYW, 8)
	cg.Pal = bmpGetPal(data[h.bmpPp:])
	cg.Pic = make([]byte, h.bmpXW*h.bmpYW)
	// BMP 的行自下而上存放：pos 先指向最下一行，再逐行上移。
	pos := lineNeed * h.bmpYW
	for i := 0; i < h.bmpYW; i++ {
		pos -= lineNeed
		copy(cg.Pic[i*h.bmpXW:(i+1)*h.bmpXW], data[h.bmpDp+pos:h.bmpDp+pos+h.bmpXW])
	}
	return cg, true
}

// Bmp16mCheckfmt 对应 bmp16m_checkfmt。
func Bmp16mCheckfmt(data []byte) bool {
	if len(data) < 30 || data[0] != 'B' || data[1] != 'M' {
		return false
	}
	w := cgGetDW(data, 18)
	h := cgGetDW(data, 22)
	bpp := cgGetW(data, 28)
	if bpp != 24 {
		return false
	}
	return w >= 0 && h >= 0
}

// Bmp16mExtract 对应 bmp16m_extract：24bpp BGR 行转成 RGB565。
func Bmp16mExtract(data []byte) (*CG, bool) {
	h, ok := bmpExtractHeader(data)
	if !ok || h.bmpBpp != 24 || h.bmpXW < 0 || h.bmpYW < 0 {
		return nil, false
	}
	if !cgCheckSize(h.bmpXW, h.bmpYW, 2) {
		return nil, false
	}
	lineNeed := bmpLineNeed(h.bmpXW, 24)
	if h.bmpDp < 0 || int64(h.bmpDp)+int64(lineNeed)*int64(h.bmpYW) > int64(len(data)) {
		return nil, false
	}
	cg := cgNew(CGBMP24, 0, 0, h.bmpXW, h.bmpYW, 16)
	cg.Pic = make([]byte, h.bmpXW*h.bmpYW*2)
	pos := lineNeed * h.bmpYW
	for i := 0; i < h.bmpYW; i++ {
		pos -= lineNeed
		p := data[h.bmpDp+pos:]
		for j := 0; j < h.bmpXW; j++ {
			// 上游变量名被同名局部变量遮蔽：这里的 bl 是 BMP 的第一个字节（蓝）。
			bl := int(p[0])
			g := int(p[1])
			r := int(p[2])
			p = p[3:]
			r >>= 3
			g >>= 2
			bl >>= 3
			v := uint16(r<<11 | g<<5 | bl)
			o := (i*h.bmpXW + j) * 2
			cg.Pic[o] = byte(v)
			cg.Pic[o+1] = byte(v >> 8)
		}
	}
	return cg, true
}
