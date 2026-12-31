// cg.go 对应上游 src/cg.h 的 cgdata 与 src/cg.c 的 check_cgformat / extract 分派。
//
// 实现范围：
//   - CG 结构与 CG_TYPE 常量（cgdata / CG_TYPE）；
//   - CG.Free（cgdata_free）；
//   - CheckCGFormat（check_cgformat）与 ExtractCG（按类型调用各 extract 函数）。
//
// 与其它文件的边界：cg.c 里的缓存、显示位置策略、cg_load / cg_load_with_alpha、
// cg_load_as_sdlsurface* 与绘制由调用方（engine 包）负责，本文件不接触 AGS。
//
// 像素布局（与 surface.go 的 Surface 原始像素值一致）：
//   - Depth 8：Pic 每字节一个调色板下标；
//   - Depth 16：Pic 是 RGB565 的小端字节流（每像素 2 字节）；
//   - Depth 24：Pic 是 B,G,R 字节序，按小端读成 24 位整数就是 0xRRGGBB，
//     与 Surface.Pix 的 0x00RRGGBB 相同。WebP 解码器原生输出 BGRA；
//     QNT/JPEG 解码器输出 RGB，后两者在解码时交换 R/B，保证布局统一。
//
// 本文件是 xsystem35（GPL-2.0-or-later）的移植，同样按 GPL-2.0-or-later 分发。

package gfx

// CG_TYPE 与上游 cg.h 的枚举数值一致（从 1 开始）。
const (
	CGUnknown = iota + 1 // ALCG_UNKNOWN
	CGVSP                // ALCG_VSP
	CGPMS8               // ALCG_PMS8
	CGPMS16              // ALCG_PMS16
	CGBMP8               // ALCG_BMP8
	CGBMP24              // ALCG_BMP24
	CGQNT                // ALCG_QNT
	CGJPEG               // ALCG_JPEG
	CGWEBP               // ALCG_WEBP
)

// CG 对应上游 cg.h 的 cgdata：解码后的图像与元数据。
// Pic/Alpha/Pal 的所有权在本结构；RefCnt/Cached 由调用方的 CG 缓存维护。
type CG struct {
	Type int // CG_TYPE

	X, Y                 int // 默认显示位置
	Width, Height, Depth int

	// Pic 是解码后的像素：
	//   Depth 8  -> 调色板下标；
	//   Depth 16 -> RGB565 小端（每像素 2 字节）；
	//   Depth 24 -> B,G,R 字节序（小端 24 位整数 = 0xRRGGBB）。
	Pic []byte
	// Alpha 是可选的 alpha 平面，每像素 1 字节（PMS16 的 shadow、带透明的 WebP）。
	Alpha []byte
	// Pal 是 256 色调色板，仅 8bpp 格式非 nil。
	Pal []Color

	VSPBank int  // VSP 默认调色板 bank（vsp_bank）
	PMSBank int  // PMS 调色板 bank 掩码（pms_bank）
	RefCnt  int  // 缓存用户的引用计数（refcnt）
	Cached  bool // 是否由 CG 缓存持有（cached）
}

// Free 对应 cgdata_free：释放像素、调色板和 alpha 缓冲。
// Go 的对象本身由 GC 回收，这里只断开大块内存的引用；重复调用是安全的。
func (cg *CG) Free() {
	if cg == nil {
		return
	}
	cg.Pic = nil
	cg.Alpha = nil
	cg.Pal = nil
}

// CG 尺寸上限。上游直接 malloc（失败就崩溃或返回 NULL 并继续用野指针），
// Go 必须在分配前挡住损坏头里的天文数字，否则 make 会 panic 或把进程 OOM 掉。
const (
	cgMaxDim    = 1 << 14 // 单边最大 16384
	cgMaxPixels = 1 << 24 // 总像素数最大 16M（约 4096x4096）
	cgMaxBytes  = 256 << 20
)

// cgCheckSize 检查头里声明的尺寸是否可信，并保证后续 w*h 的 int 乘法不溢出。
func cgCheckSize(w, h, bytesPerPixel int) bool {
	if w < 0 || h < 0 || w > cgMaxDim || h > cgMaxDim {
		return false
	}
	n := int64(w) * int64(h)
	if n > cgMaxPixels {
		return false
	}
	return n*int64(bytesPerPixel) <= cgMaxBytes
}

// cgNew 建立 CG 的公共字段；具体像素由各 extract 函数填充。
func cgNew(typ, x, y, w, h, depth int) *CG {
	return &CG{Type: typ, X: x, Y: y, Width: w, Height: h, Depth: depth}
}

// cgGetW 对应 LittleEndian_getW。越界返回 0：上游此时是越界读（未定义行为），
// 各 Checkfmt/Extract 都会先检查长度，这里只是让取值代码保持简单。
func cgGetW(b []byte, off int) int {
	if off < 0 || off+2 > len(b) {
		return 0
	}
	return int(b[off]) | int(b[off+1])<<8
}

// cgGetDW 对应 LittleEndian_getDW。上游返回 int，所以 uint32 会按有符号
// 32 位解释（>= 0x80000000 时为负数）；用 int32 转换保留同样的判断语义。
func cgGetDW(b []byte, off int) int {
	if off < 0 || off+4 > len(b) {
		return 0
	}
	v := uint32(b[off]) | uint32(b[off+1])<<8 | uint32(b[off+2])<<16 | uint32(b[off+3])<<24
	return int(int32(v))
}

// CheckCGFormat 对应 cg.c 的 check_cgformat，返回 CG_TYPE。
//
// 探测顺序与上游完全一致，顺序本身就是协议：例如 VSP 的检查非常宽松
// （只看头几个尺寸字段，没有魔数），必须排在 BMP/JPEG/WEBP 之后。
//
// 上游对 PMS16/BMP24/JPEG 还要求 nact->ags.world_depth >= 15；Kizuna 宿主
// 始终以 24bpp 合成，这个条件恒为真，因此签名里不需要深度参数。
func CheckCGFormat(data []byte) int {
	switch {
	case QntCheckfmt(data):
		return CGQNT
	case Pms256Checkfmt(data):
		return CGPMS8
	case Pms64kCheckfmt(data):
		return CGPMS16
	case Bmp16mCheckfmt(data):
		return CGBMP24
	case Bmp256Checkfmt(data):
		return CGBMP8
	case VspCheckfmt(data):
		return CGVSP
	case JpegCheckfmt(data):
		return CGJPEG
	case WebpCheckfmt(data):
		return CGWEBP
	}
	return CGUnknown
}

// ExtractCG 对应 cg.c 里按 check_cgformat 结果调用各 extract 函数的分派
// （loader 与 cg_load_as_sdlsurface_from_data 共用同一张表，后者还多一条 WEBP）。
// 解码失败或格式未知时返回 (nil,false)，对应上游返回 NULL。
func ExtractCG(data []byte) (*CG, bool) {
	switch CheckCGFormat(data) {
	case CGVSP:
		return VspExtract(data)
	case CGPMS8:
		return Pms256Extract(data)
	case CGPMS16:
		return Pms64kExtract(data)
	case CGBMP8:
		return Bmp256Extract(data)
	case CGBMP24:
		return Bmp16mExtract(data)
	case CGQNT:
		return QntExtract(data)
	case CGJPEG:
		return JpegExtract(data)
	case CGWEBP:
		return WebpExtract(data)
	}
	return nil, false
}
