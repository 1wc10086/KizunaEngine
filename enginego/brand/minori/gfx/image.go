// Package gfx 是 Minori 引擎的纯 Go 软件图层合成基础。
//
// 它对应 Rust 参考 crates/engine/src/render/gpu.rs 里由 wgpu 完成的混合公式：
// 像素统一为 RGBA8888、非预乘存储，合成时按 GPU BlendState 的语义处理 alpha，
// Flutter 只负责把最终帧显示出来。所有绘制按行处理，不在内层循环里分配内存、
// 调用闭包或走 interface。
package gfx

// Image 对应 Rust 参考 vfs.rs 的 Image：RGBA8888 非预乘像素，行优先。
//
//   - W/H 是位图像素尺寸，RGBA 长度至少为 W*H*4。
//   - LogicalW/LogicalH 是逻辑尺寸，默认等于 W/H；立绘可能按更高分辨率解码，
//     密度为 W/LogicalW。
//   - Offsets 是 PNG tEXt 里的裁剪边距 [ol, or, ot, ob]（Musica 立绘）。
type Image struct {
	RGBA     []byte
	W, H     int
	LogicalW float32
	LogicalH float32
	Offsets  [4]int32
}

// Rect 是左下开区间（X+W、Y+H 不含）的整数矩形，也是所有绘制的裁剪单位。
type Rect struct {
	X, Y, W, H int
}

// Empty 报告矩形是否没有面积。
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// Right 返回右边界（不含）。
func (r Rect) Right() int { return r.X + r.W }

// Bottom 返回下边界（不含）。
func (r Rect) Bottom() int { return r.Y + r.H }

// Contains 报告点是否在矩形内（右下边界不含）。
func (r Rect) Contains(x, y int) bool {
	return x >= r.X && x < r.Right() && y >= r.Y && y < r.Bottom()
}

// Intersect 返回两个矩形的交集；没有交集时宽或高为 0。
func (r Rect) Intersect(o Rect) Rect {
	x1, y1 := max(r.X, o.X), max(r.Y, o.Y)
	x2, y2 := min(r.Right(), o.Right()), min(r.Bottom(), o.Bottom())
	if x2 <= x1 || y2 <= y1 {
		return Rect{}
	}
	return Rect{X: x1, Y: y1, W: x2 - x1, H: y2 - y1}
}

// NewImage 分配一张透明位图，逻辑尺寸等于像素尺寸。
func NewImage(w, h int) *Image {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return &Image{
		RGBA:     make([]byte, w*h*4),
		W:        w,
		H:        h,
		LogicalW: float32(w),
		LogicalH: float32(h),
	}
}

// NewImageFromRGBA 用已有像素构造位图并接管切片，逻辑尺寸等于像素尺寸。
// 切片太短时不复制，Valid 会返回 false，绘制函数会安全跳过。
func NewImageFromRGBA(w, h int, rgba []byte) *Image {
	return &Image{
		RGBA:     rgba,
		W:        w,
		H:        h,
		LogicalW: float32(w),
		LogicalH: float32(h),
	}
}

// Valid 检查尺寸非负且像素缓冲足够。用 int64 计算避免乘法溢出。
func (im *Image) Valid() bool {
	if im == nil || im.W < 0 || im.H < 0 {
		return false
	}
	need := int64(im.W) * int64(im.H) * 4
	return int64(len(im.RGBA)) >= need
}

// Rect 返回整图区域；无效图像返回空矩形。
func (im *Image) Rect() Rect {
	if !im.Valid() {
		return Rect{}
	}
	return Rect{W: im.W, H: im.H}
}

// At 返回 (x, y) 的像素，越界或缓冲不足时返回零值。
func (im *Image) At(x, y int) [4]uint8 {
	if !im.Valid() || x < 0 || y < 0 || x >= im.W || y >= im.H {
		return [4]uint8{}
	}
	o := (y*im.W + x) * 4
	return [4]uint8{im.RGBA[o], im.RGBA[o+1], im.RGBA[o+2], im.RGBA[o+3]}
}

// LogicalSize 返回逻辑尺寸。
func (im *Image) LogicalSize() (float32, float32) {
	return im.LogicalW, im.LogicalH
}

// Density 返回像素尺寸相对逻辑尺寸的缩放，逻辑尺寸为 0 时按 1 处理。
func (im *Image) Density() (float32, float32) {
	lw, lh := im.LogicalW, im.LogicalH
	if lw <= 0 {
		lw = 1
	}
	if lh <= 0 {
		lh = 1
	}
	return float32(im.W) / lw, float32(im.H) / lh
}
