// 栅格化：对应 Rust render/raster.rs 与 render/raster/filter.rs。
//
// 实现范围：RGBA 图像校验与查询、0x00RRGGBB 目标面的软件合成、最近邻/双线性/
// Keys/Mitchell/Lanczos 重采样、视口呈现（draw_view/draw_aspect/presentation_canvas）、
// 内部渲染倍率策略、电影画布、PNG 写出与校验和、纹理缓存用的内容散列。
//
// Rust 的 RgbaImage 由 format.Image（直通 alpha、行主序 RGBA8888）替代；
// FramePatch（CMV9 增量帧）与 GPU 纹理缓存身份属于电影/GPU 路径，CPU 合成不需要，
// 未移植。所有新符号以 raster 前缀。
package session

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"

	"kizuna/enginego/brand/cmvs/format"
)

// rasterMaxPayload 与 format 包的 CMVS 负载上限一致（512MiB）。
const rasterMaxPayload = 512 << 20

// ---------------- 图像基础 ----------------

// rasterNewImage 对应 RgbaImage::new：恰好 width*height*4 字节，拒绝零尺寸与超限。
func rasterNewImage(width, height uint32, pixels []byte) (*format.Image, error) {
	size := uint64(width) * uint64(height)
	if size > uint64(rasterMaxPayload)/4 {
		return nil, fmt.Errorf("invalid or oversized RGBA image")
	}
	size *= 4
	if width == 0 || height == 0 || size != uint64(len(pixels)) {
		return nil, fmt.Errorf("invalid or oversized RGBA image")
	}
	return &format.Image{W: int(width), H: int(height), RGBA: pixels}, nil
}

// rasterCloneImage 复制一张图像（对应 RgbaImage 的深拷贝语义）。
func rasterCloneImage(img *format.Image) *format.Image {
	if img == nil {
		return nil
	}
	out := &format.Image{W: img.W, H: img.H, RGBA: make([]byte, len(img.RGBA))}
	copy(out.RGBA, img.RGBA)
	return out
}

// rasterIsOpaque 对应 RgbaImage::is_opaque：所有像素 alpha 都为 255。
func rasterIsOpaque(img *format.Image) bool {
	for i := 3; i < len(img.RGBA); i += 4 {
		if img.RGBA[i] != 255 {
			return false
		}
	}
	return true
}

// rasterPixel 取 (x,y) 的 RGBA 四字节；调用方保证坐标在界内。
func rasterPixel(img *format.Image, x, y int) [4]byte {
	at := (y*img.W + x) * 4
	return [4]byte{img.RGBA[at], img.RGBA[at+1], img.RGBA[at+2], img.RGBA[at+3]}
}

// rasterRGB 把 RGBA 像素压成 0x00RRGGBB。
func rasterRGB(p [4]byte) uint32 {
	return uint32(p[0])<<16 | uint32(p[1])<<8 | uint32(p[2])
}

// rasterComposite 把直通 alpha 的像素合成到 0x00RRGGBB 目标上（精确有理式，+127 舍入）。
func rasterComposite(target *uint32, pixel [4]byte) {
	alpha := uint32(pixel[3])
	channel := func(i int, shift uint) uint32 {
		return ((uint32(pixel[i])*alpha + ((*target>>shift)&255)*(255-alpha) + 127) / 255) << shift
	}
	*target = channel(0, 16) | channel(1, 8) | channel(2, 0)
}

// ---------------- 缩放过滤器（raster/filter.rs） ----------------

// rasterScaleFilter 对应 Rust ScaleFilter；Lanczos3 的抗振铃开关拆成两个常量。
type rasterScaleFilter int

const (
	rasterFilterNearest rasterScaleFilter = iota
	rasterFilterBilinear
	rasterFilterKeys
	rasterFilterMitchell
	rasterFilterLanczos3
	rasterFilterLanczos3AntiRinging
	rasterFilterLanczos4
)

// rasterLinearSampler 返回 (linear, supported)：仅最近邻/双线性可映射到硬件采样器。
func rasterLinearSampler(f rasterScaleFilter) (bool, bool) {
	switch f {
	case rasterFilterNearest:
		return false, true
	case rasterFilterBilinear:
		return true, true
	}
	return false, false
}

// rasterFilterFromLinear 对应 `impl From<bool> for ScaleFilter`。
func rasterFilterFromLinear(linear bool) rasterScaleFilter {
	if linear {
		return rasterFilterBilinear
	}
	return rasterFilterNearest
}

// rasterKeys：原版 mode 2 的 Keys 三次卷积，参数 a = -1。
func rasterKeys(distance float32) float32 {
	x := float32(math.Abs(float64(distance)))
	if x < 1.0 {
		return 1.0 + x*x*(x-2.0)
	}
	return (1.0 - x) * (x - 2.0) * (x - 2.0)
}

// rasterMitchell：Mitchell–Netravali 三次卷积，B = C = 1/3。
func rasterMitchell(distance float32) float32 {
	x := float32(math.Abs(float64(distance)))
	if x < 1.0 {
		return (16.0 + x*x*(21.0*x-36.0)) / 18.0
	}
	return (8.0 - 7.0*x) * (2.0 - x) * (2.0 - x) / 18.0
}

// rasterLanczos：半径 radius 的 Lanczos 窗。
func rasterLanczos(distance float32, radius uint32) float32 {
	if distance == 0.0 {
		return 1.0
	}
	angle := float64(camPi) * float64(distance)
	window := angle / float64(radius)
	return float32((math.Sin(angle) / angle) * (math.Sin(window) / window))
}

// rasterKernel 对应 Rust Kernel：权重函数与两个布尔特性。
type rasterKernel struct {
	weight        func(float32) float32
	interpolating bool
	antiRinging   bool
}

// rasterKernelFor 按过滤器选择核与采样抽头数。
func rasterKernelFor(f rasterScaleFilter) (rasterKernel, int) {
	switch f {
	case rasterFilterNearest:
		return rasterKernel{weight: func(float32) float32 { return 1.0 }, interpolating: true}, 1
	case rasterFilterBilinear:
		return rasterKernel{weight: func(d float32) float32 { return 1.0 - float32(math.Abs(float64(d))) }, interpolating: true}, 2
	case rasterFilterKeys:
		return rasterKernel{weight: rasterKeys, interpolating: true}, 4
	case rasterFilterMitchell:
		return rasterKernel{weight: rasterMitchell}, 4
	case rasterFilterLanczos3:
		return rasterKernel{weight: func(d float32) float32 { return rasterLanczos(d, 3) }, interpolating: true}, 6
	case rasterFilterLanczos3AntiRinging:
		return rasterKernel{weight: func(d float32) float32 { return rasterLanczos(d, 3) }, interpolating: true, antiRinging: true}, 6
	default:
		return rasterKernel{weight: func(d float32) float32 { return rasterLanczos(d, 4) }, interpolating: true}, 8
	}
}

// rasterAxis 对应 Rust Axis：目标轴上的一维采样几何。
type rasterAxis struct {
	Origin int64
	Span   int64
	Size   int64
}

// rasterTap 是一个源抽头（下标 + 权重）。
type rasterTap struct {
	Index  int
	Weight float32
}

// rasterDivEuclid / rasterRemEuclid 对应 Rust 的 div_euclid / rem_euclid。
func rasterDivEuclid(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

func rasterRemEuclid(a, b int64) int64 {
	return a - rasterDivEuclid(a, b)*b
}

// rasterAxisTaps 对应 Axis::taps：把目标像素中心映射到源纹素中心并生成 N 个抽头。
// 结果写进调用方的定长数组，避免每像素分配。
func rasterAxisTaps(a rasterAxis, pixel int64, n int, kernel rasterKernel, out *[8]rasterTap) int {
	if n == 1 {
		// 与点采样器的整数映射一致。
		index := (pixel - a.Origin) * a.Size / a.Span
		out[0] = rasterTap{Index: int(index), Weight: 1.0}
		return 1
	}
	numerator := (2*(pixel-a.Origin)+1)*a.Size - a.Span
	denominator := 2 * a.Span
	center := rasterDivEuclid(numerator, denominator)
	remainder := rasterRemEuclid(numerator, denominator)
	if a.Size == a.Span || (remainder == 0 && kernel.interpolating) {
		index := center
		if index < 0 {
			index = 0
		}
		if index > a.Size-1 {
			index = a.Size - 1
		}
		for i := 0; i < n; i++ {
			out[i] = rasterTap{Index: int(index)}
		}
		out[0].Weight = 1.0
		return n
	}
	fraction := float32(float64(remainder) / float64(denominator))
	var sum float32
	for i := 0; i < n; i++ {
		offset := int64(i + 1 - n/2)
		index := center + offset
		if index < 0 {
			index = 0
		}
		if index > a.Size-1 {
			index = a.Size - 1
		}
		weight := kernel.weight(fraction - float32(offset))
		out[i] = rasterTap{Index: int(index), Weight: weight}
		sum += weight
	}
	for i := 0; i < n; i++ {
		out[i].Weight /= sum
	}
	return n
}

// rasterSampleAt 采样纹素并做预乘：opaque 时 RGB 原样、alpha 视为 1；
// 否则 RGB 乘 alpha/255、alpha 保持 0..255 浮点。
func rasterSampleAt(img *format.Image, x, y int, opaque bool) [4]float32 {
	at := (y*img.W + x) * 4
	r := float32(img.RGBA[at])
	g := float32(img.RGBA[at+1])
	b := float32(img.RGBA[at+2])
	a := float32(img.RGBA[at+3])
	if opaque {
		return [4]float32{r, g, b, a}
	}
	f := a / 255.0
	return [4]float32{r * f, g * f, b * f, a}
}

// rasterStripWidth 限制重采样的临时空间（对应 Rust STRIP_WIDTH）。
const rasterStripWidth = 4096

// rasterResampleImage 对应 resample：按行过滤，列抽头与行缓存复用，逐条带处理。
func rasterResampleImage(image *format.Image, view camViewport, filter rasterScaleFilter, emit func(x, y int, sums [][4]float32)) {
	kernel, n := rasterKernelFor(filter)
	ranges := camVisibleRanges(view)
	xs, ys := ranges[0], ranges[1]
	horizontal := rasterAxis{Origin: view.Left, Span: int64(view.Width), Size: int64(image.W)}
	vertical := rasterAxis{Origin: view.Top, Span: int64(view.Height), Size: int64(image.H)}
	opaque := rasterIsOpaque(image)
	for start := xs[0]; start < xs[1]; start += rasterStripWidth {
		end := start + rasterStripWidth
		if end > xs[1] {
			end = xs[1]
		}
		cols := int(end - start)
		if cols <= 0 {
			continue
		}
		columnTaps := make([][8]rasterTap, cols)
		columnCount := make([]int, cols)
		for i := 0; i < cols; i++ {
			columnCount[i] = rasterAxisTaps(horizontal, start+int64(i), n, kernel, &columnTaps[i])
		}
		cacheRows := make([]int64, n)
		for i := range cacheRows {
			cacheRows[i] = -1
		}
		cache := make([][][4]float32, n)
		for i := range cache {
			cache[i] = make([][4]float32, cols)
		}
		sums := make([][4]float32, cols)
		for y := ys[0]; y < ys[1]; y++ {
			for i := range sums {
				sums[i] = [4]float32{}
			}
			var rowTaps [8]rasterTap
			rowCount := rasterAxisTaps(vertical, y, n, kernel, &rowTaps)
			for ri := 0; ri < rowCount; ri++ {
				row := int64(rowTaps[ri].Index)
				rowWeight := rowTaps[ri].Weight
				if rowWeight == 0.0 {
					continue
				}
				slot := int(row) % n
				if cacheRows[slot] != row {
					filtered := cache[slot]
					for ci := 0; ci < cols; ci++ {
						var sum [4]float32
						for ti := 0; ti < columnCount[ci]; ti++ {
							tap := columnTaps[ci][ti]
							sample := rasterSampleAt(image, tap.Index, int(row), opaque)
							for ch := 0; ch < 4; ch++ {
								sum[ch] += sample[ch] * tap.Weight
							}
						}
						filtered[ci] = sum
					}
					cacheRows[slot] = row
				}
				filtered := cache[slot]
				for ci := 0; ci < cols; ci++ {
					for ch := 0; ch < 4; ch++ {
						sums[ci][ch] += filtered[ci][ch] * rowWeight
					}
				}
			}
			if kernel.antiRinging {
				// 两遍过滤后只钳一次，参考相邻 2x2 源纹素。
				low := (n - 1) / 2
				high := n / 2
				top := int(rowTaps[low].Index)
				bottom := int(rowTaps[high].Index)
				for ci := 0; ci < cols; ci++ {
					left := columnTaps[ci][low].Index
					right := columnTaps[ci][high].Index
					a := rasterSampleAt(image, left, top, opaque)
					b := rasterSampleAt(image, right, top, opaque)
					c := rasterSampleAt(image, left, bottom, opaque)
					d := rasterSampleAt(image, right, bottom, opaque)
					for ch := 0; ch < 4; ch++ {
						lo := rasterMinF32(rasterMinF32(a[ch], b[ch]), rasterMinF32(c[ch], d[ch]))
						hi := rasterMaxF32(rasterMaxF32(a[ch], b[ch]), rasterMaxF32(c[ch], d[ch]))
						if sums[ci][ch] < lo {
							sums[ci][ch] = lo
						}
						if sums[ci][ch] > hi {
							sums[ci][ch] = hi
						}
					}
				}
			}
			emit(int(start), int(y), sums)
		}
	}
}

func rasterMinF32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func rasterMaxF32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func rasterClampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// rasterDraw 对应 filter::draw：把重采样结果合成到 0x00RRGGBB 目标。
func rasterDraw(image *format.Image, target []uint32, width int, view camViewport, filter rasterScaleFilter) {
	opaque := rasterIsOpaque(image)
	rasterResampleImage(image, view, filter, func(x, y int, sums [][4]float32) {
		for k := range sums {
			at := y*width + x + k
			if at < 0 || at >= len(target) {
				continue
			}
			alpha := float32(255)
			if !opaque {
				alpha = rasterClampF32(sums[k][3], 0, 255)
			}
			var pixel uint32
			for c := 0; c < 3; c++ {
				shift := uint(16 - 8*c)
				under := float32(0)
				if !opaque {
					under = float32((target[at] >> shift) & 255)
				}
				value := rasterClampF32(sums[k][c], 0, alpha) + under*(1.0-alpha/255.0) + 0.5
				pixel |= uint32(value) << shift
			}
			target[at] = pixel
		}
	})
}

// ---------------- 呈现与缩放（raster.rs 的 draw_*） ----------------

// rasterDrawView 对应 RgbaImage::draw_view：把图像画进视口可见区。
func rasterDrawView(image *format.Image, target []uint32, width int, view camViewport, filter rasterScaleFilter) {
	ranges := camVisibleRanges(view)
	xs, ys := ranges[0], ranges[1]
	opaque := rasterIsOpaque(image)
	if int(view.Width) == image.W && int(view.Height) == image.H {
		// 原尺寸时所有过滤器都采样到精确纹素，即使视口居中。
		columns := int(xs[1] - xs[0])
		sourceX := int(xs[0] - view.Left)
		for y := ys[0]; y < ys[1]; y++ {
			source := ((int(y-view.Top))*image.W + sourceX) * 4
			targetAt := int(y)*width + int(xs[0])
			if targetAt < 0 || targetAt+columns > len(target) {
				continue
			}
			if opaque {
				for j := 0; j < columns; j++ {
					at := source + j*4
					target[targetAt+j] = uint32(image.RGBA[at])<<16 |
						uint32(image.RGBA[at+1])<<8 | uint32(image.RGBA[at+2])
				}
			} else {
				for j := 0; j < columns; j++ {
					at := source + j*4
					rasterComposite(&target[targetAt+j], [4]byte{
						image.RGBA[at], image.RGBA[at+1], image.RGBA[at+2], image.RGBA[at+3],
					})
				}
			}
		}
		return
	}
	if filter != rasterFilterNearest && filter != rasterFilterBilinear {
		rasterDraw(image, target, width, view, filter)
		return
	}
	if filter == rasterFilterBilinear {
		rasterDrawViewBilinear(image, target, width, view, xs, ys, opaque)
		return
	}
	if opaque {
		columns := make([]int, 0, xs[1]-xs[0])
		for x := xs[0]; x < xs[1]; x++ {
			columns = append(columns, int(uint64(x-view.Left)*uint64(image.W)/uint64(view.Width)))
		}
		for y := ys[0]; y < ys[1]; y++ {
			sourceY := uint64(y-view.Top) * uint64(image.H) / uint64(view.Height)
			sourceAt := int(sourceY) * image.W * 4
			targetAt := int(y)*width + int(xs[0])
			for j, sx := range columns {
				at := sourceAt + sx*4
				target[targetAt+j] = uint32(image.RGBA[at])<<16 |
					uint32(image.RGBA[at+1])<<8 | uint32(image.RGBA[at+2])
			}
		}
		return
	}
	for y := ys[0]; y < ys[1]; y++ {
		for x := xs[0]; x < xs[1]; x++ {
			sx := uint64(x-view.Left) * uint64(image.W) / uint64(view.Width)
			sy := uint64(y-view.Top) * uint64(image.H) / uint64(view.Height)
			at := int((sy*uint64(image.W) + sx) * 4)
			dst := int(y)*width + int(x)
			rasterComposite(&target[dst], [4]byte{
				image.RGBA[at], image.RGBA[at+1], image.RGBA[at+2], image.RGBA[at+3],
			})
		}
	}
}

// rasterBTap 是双线性的一维源对与 8 位小数权重。
type rasterBTap struct {
	Low  int
	High int
	Frac uint32
}

// rasterBilinearTaps 逐目标列/行求源纹素对与权重（纹素中心在整数上）。
func rasterBilinearTaps(start, end, origin int64, span uint32, source uint32) []rasterBTap {
	out := make([]rasterBTap, 0, end-start)
	for d := start; d < end; d++ {
		center := (2*(d-origin)+1)*int64(source)*256/(2*int64(span)) - 128
		at := center
		if at < 0 {
			at = 0
		}
		if limit := (int64(source) - 1) * 256; at > limit {
			at = limit
		}
		low := int(at >> 8)
		high := low + 1
		if high > int(source)-1 {
			high = int(source) - 1
		}
		out = append(out, rasterBTap{Low: low, High: high, Frac: uint32(at & 255)})
	}
	return out
}

// rasterDrawViewBilinear 对应 draw_view 的双线性分支：
// 不透明源用 8 位小数精度的行缓存，半透明源用精确有理式逐像素合成。
func rasterDrawViewBilinear(image *format.Image, target []uint32, width int, view camViewport, xs, ys [2]int64, opaque bool) {
	columns := rasterBilinearTaps(xs[0], xs[1], view.Left, view.Width, uint32(image.W))
	rows := rasterBilinearTaps(ys[0], ys[1], view.Top, view.Height, uint32(image.H))
	stride := image.W
	if opaque {
		first := make([][3]uint32, len(columns))
		second := make([][3]uint32, len(columns))
		firstY := -1
		secondY := -1
		sampleRow := func(y int, row [][3]uint32) {
			base := y * stride * 4
			for i, tap := range columns {
				p0 := base + tap.Low*4
				p1 := base + tap.High*4
				fx := tap.Frac
				for c := 0; c < 3; c++ {
					row[i][c] = uint32(image.RGBA[p0+c])*(256-fx) + uint32(image.RGBA[p1+c])*fx
				}
			}
		}
		for yi, tap := range rows {
			y := int(ys[0]) + yi
			y0, y1, fy := tap.Low, tap.High, tap.Frac
			if secondY == y0 {
				first, second = second, first
				firstY, secondY = secondY, firstY
			}
			if firstY != y0 {
				sampleRow(y0, first)
				firstY = y0
			}
			if y1 != y0 && secondY != y1 {
				sampleRow(y1, second)
				secondY = y1
			}
			below := first
			if y0 != y1 {
				below = second
			}
			targetAt := y*width + int(xs[0])
			for j := range columns {
				a := first[j]
				b := below[j]
				channel := func(c int) uint32 {
					return (a[c]*(256-fy) + b[c]*fy + 32768) >> 16
				}
				target[targetAt+j] = channel(0)<<16 | channel(1)<<8 | channel(2)
			}
		}
		return
	}
	for yi, tap := range rows {
		y := int(ys[0]) + yi
		y0, y1, fy := tap.Low, tap.High, tap.Frac
		for xi, xt := range columns {
			x := int(xs[0]) + xi
			x0, x1, fx := xt.Low, xt.High, xt.Frac
			type weight struct {
				at int
				w  uint64
			}
			weights := [4]weight{
				{y0*stride + x0, uint64(256-fx) * uint64(256-fy)},
				{y0*stride + x1, uint64(fx) * uint64(256-fy)},
				{y1*stride + x0, uint64(256-fx) * uint64(fy)},
				{y1*stride + x1, uint64(fx) * uint64(fy)},
			}
			var sums [4]uint64
			for _, wt := range weights {
				p := wt.at * 4
				alpha := uint64(image.RGBA[p+3])
				for c := 0; c < 3; c++ {
					sums[c] += wt.w * uint64(image.RGBA[p+c]) * alpha
				}
				sums[3] += wt.w * alpha
			}
			dst := &target[y*width+x]
			// 精确有理合成：(premul + dst * (1 - alpha)) / 255。
			scale := uint64(255 * 65536)
			channel := func(i int, shift uint) uint32 {
				under := uint64((*dst >> shift) & 255)
				return uint32((sums[i]+under*(scale-sums[3])+scale/2)/scale) << shift
			}
			*dst = channel(0, 16) | channel(1, 8) | channel(2, 0)
		}
	}
}

// rasterDrawAspect 对应 draw_aspect：与指针输入共用同一映射。
func rasterDrawAspect(image *format.Image, target []uint32, width, height uint32, mode uint32) error {
	return rasterDrawScaled(image, target, width, height, mode, false)
}

// rasterDrawScaled 对应 draw_scaled：linear 为真时用带纹素中心、边界钳制、
// 预乘 8 位权重的软件双线性（近似 GPU 线性拉伸）。
func rasterDrawScaled(image *format.Image, target []uint32, width, height uint32, mode uint32, linear bool) error {
	return rasterDrawFiltered(image, target, width, height, mode, rasterFilterFromLinear(linear))
}

// rasterDrawFiltered 对应 draw_filtered：在视口可见部分合成。
func rasterDrawFiltered(image *format.Image, target []uint32, width, height uint32, mode uint32, filter rasterScaleFilter) error {
	view, err := camNewViewport([2]uint32{uint32(image.W), uint32(image.H)}, [2]uint32{width, height}, mode)
	if err != nil {
		return err
	}
	if uint64(len(target)) != uint64(width)*uint64(height) {
		return fmt.Errorf("invalid preview surface dimensions")
	}
	rasterDrawView(image, target, int(width), view, filter)
	return nil
}

// rasterDrawFit 对应 draw_fit：0x00RRGGBB 面上的居中最近邻适配（非场景混合）。
func rasterDrawFit(image *format.Image, target []uint32, width, height uint32) error {
	if width == 0 || height == 0 || uint64(len(target)) != uint64(width)*uint64(height) {
		return fmt.Errorf("invalid preview surface dimensions")
	}
	w := uint64(width)
	h := (uint64(image.H) * w / uint64(image.W))
	if h < 1 {
		h = 1
	}
	if h > uint64(height) {
		h = uint64(height)
		w = (uint64(image.W) * h / uint64(image.H))
		if w < 1 {
			w = 1
		}
	}
	left := (uint64(width) - w) / 2
	top := (uint64(height) - h) / 2
	for y := uint64(0); y < h; y++ {
		for x := uint64(0); x < w; x++ {
			sx := x * uint64(image.W) / w
			sy := y * uint64(image.H) / h
			at := int((sy*uint64(image.W) + sx) * 4)
			p := image.RGBA[at : at+4]
			dst := &target[(top+y)*uint64(width)+left+x]
			alpha := uint32(p[3])
			channel := func(i int, shift uint) uint32 {
				return ((uint32(p[i])*alpha + ((*dst>>shift)&255)*(255-alpha) + 127) / 255) << shift
			}
			*dst = channel(0, 16) | channel(1, 8) | channel(2, 0)
		}
	}
	return nil
}

// rasterPresentationCanvas 对应 presentation_canvas：把逻辑帧呈到黑色边距的不透明画布。
func rasterPresentationCanvas(image *format.Image, width, height uint32, aspectMode uint32, filter rasterScaleFilter) (*format.Image, error) {
	view, err := camNewViewport([2]uint32{uint32(image.W), uint32(image.H)}, [2]uint32{width, height}, aspectMode)
	if err != nil {
		return nil, err
	}
	if uint32(image.W) == width && uint32(image.H) == height && rasterIsOpaque(image) {
		return rasterCloneImage(image), nil
	}
	target := make([]uint32, int(width)*int(height))
	rasterDrawView(image, target, int(width), view, filter)
	pixels := make([]byte, 0, len(target)*4)
	for _, word := range target {
		pixels = append(pixels, byte(word>>16), byte(word>>8), byte(word), 255)
	}
	return rasterNewImage(width, height, pixels)
}

// rasterMovieCanvas 对应 movie_canvas：把电影帧适配到逻辑画布，尺寸相同则保留原帧。
func rasterMovieCanvas(image *format.Image, size [2]uint32, filter rasterScaleFilter) (*format.Image, error) {
	if uint32(image.W) == size[0] && uint32(image.H) == size[1] {
		return rasterCloneImage(image), nil
	}
	return rasterPresentationCanvas(image, size[0], size[1], 1, filter)
}

// ---------------- 内部渲染倍率（RenderScale） ----------------

// rasterRenderScale 对应 Rust RenderScale。
type rasterRenderScale int

const (
	rasterScaleOriginal rasterRenderScale = iota
	rasterScaleAuto
	rasterScaleX15
	rasterScaleX2
	rasterScaleX3
)

// rasterMaxFactor 是自动/内部缩放相对逻辑尺寸的上限。
const rasterMaxFactor = 3.0

// rasterResolveScale 对应 RenderScale::resolve：钳制内部渲染目标尺寸。
func rasterResolveScale(scale rasterRenderScale, logical [2]uint32, viewport [2]uint32, hasViewport bool, maxDim uint32) [2]uint32 {
	lw, lh := logical[0], logical[1]
	maxPixels := uint64(rasterMaxPayload / 4)
	if lw == 0 || lh == 0 || maxDim == 0 || lw > maxDim || lh > maxDim ||
		uint64(lw)*uint64(lh) > maxPixels {
		return logical
	}
	lw64, lh64 := uint64(lw), uint64(lh)
	var requested [2]uint64
	switch scale {
	case rasterScaleOriginal:
		return logical
	case rasterScaleAuto:
		if !hasViewport || (viewport[0] <= lw && viewport[1] <= lh) {
			return logical
		}
		requested = [2]uint64{uint64(rasterMaxU32(viewport[0], lw)), uint64(rasterMaxU32(viewport[1], lh))}
	case rasterScaleX15:
		requested = [2]uint64{(lw64*3 + 1) / 2, (lh64*3 + 1) / 2}
	case rasterScaleX2:
		requested = [2]uint64{lw64 * 2, lh64 * 2}
	default:
		requested = [2]uint64{lw64 * 3, lh64 * 3}
	}
	rw, rh := float64(requested[0]), float64(requested[1])
	factorCap := rasterMaxFactor / math.Max(rw/float64(lw64), rh/float64(lh64))
	dimCap := float64(maxDim) / math.Max(rw, rh)
	pixelCap := math.Sqrt(float64(maxPixels) / (rw * rh))
	clamp := math.Min(math.Min(factorCap, dimCap), math.Min(pixelCap, 1.0))
	maxW := rasterMinU64(lw64*3, uint64(maxDim))
	maxH := rasterMinU64(lh64*3, uint64(maxDim))
	var w, h uint64
	if clamp >= 1.0 {
		w, h = requested[0], requested[1]
	} else {
		w, h = uint64(math.Floor(rw*clamp)), uint64(math.Floor(rh*clamp))
	}
	w = rasterClampU64(w, lw64, maxW)
	h = rasterClampU64(h, lh64, maxH)
	// 把一轴抬回逻辑下限（或浮点舍入）可能让 w*h 超预算，对最终尺寸再核一次。
	if w*h > maxPixels {
		switch {
		case w == lw64:
			h = rasterClampU64(maxPixels/w, lh64, maxH)
		case h == lh64:
			w = rasterClampU64(maxPixels/h, lw64, maxW)
		default:
			h = rasterClampU64(maxPixels/w, lh64, maxH)
			if w*h > maxPixels {
				w = rasterClampU64(maxPixels/h, lw64, maxW)
			}
		}
	}
	return [2]uint32{uint32(w), uint32(h)}
}

// rasterFontScale 对应 font_scale：矢量字形的栅格化倍率。
func rasterFontScale(logical, render [2]uint32) float32 {
	if logical[0] == 0 || logical[1] == 0 || render == logical {
		return 1.0
	}
	scale := math.Max(float64(render[0])/float64(logical[0]), float64(render[1])/float64(logical[1]))
	scale = math.Max(1.0, math.Min(4.0, scale))
	return float32(scale)
}

func rasterMaxU32(a, b uint32) uint32 {
	if a > b {
		return a
	}
	return b
}

func rasterMinU64(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}

func rasterClampU64(v, lo, hi uint64) uint64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ---------------- PNG、校验和与内容散列 ----------------

// rasterCRC32Table 是反射多项式 0xEDB88320 的查表。
var rasterCRC32Table = func() [256]uint32 {
	var table [256]uint32
	for n := 0; n < 256; n++ {
		c := uint32(n)
		for bit := 0; bit < 8; bit++ {
			if c&1 != 0 {
				c = 0xedb88320 ^ (c >> 1)
			} else {
				c >>= 1
			}
		}
		table[n] = c
	}
	return table
}()

// rasterCRC32 对应 CRC-32（ISO-HDLC，PNG 块要求）。
func rasterCRC32(bytes []byte) uint32 {
	c := ^uint32(0)
	for _, b := range bytes {
		c = rasterCRC32Table[(c^uint32(b))&0xff] ^ (c >> 8)
	}
	return ^c
}

// rasterAdler32 对应结束 zlib 流的 Adler-32。
func rasterAdler32(bytes []byte) uint32 {
	a, b := uint32(1), uint32(0)
	for start := 0; start < len(bytes); start += 5552 {
		end := start + 5552
		if end > len(bytes) {
			end = len(bytes)
		}
		for _, v := range bytes[start:end] {
			a += uint32(v)
			b += a
		}
		a %= 65521
		b %= 65521
	}
	return b<<16 | a
}

// rasterAppendU32BE 追加大端 u32。
func rasterAppendU32BE(dst []byte, v uint32) []byte {
	return append(dst, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
}

// rasterToPNG 对应 to_png：无压缩 RGBA8 PNG（过滤 0 行、存储式 DEFLATE 块）。
func rasterToPNG(img *format.Image) []byte {
	row := img.W * 4
	raw := make([]byte, 0, (row+1)*img.H)
	for y := 0; y < img.H; y++ {
		raw = append(raw, 0)
		raw = append(raw, img.RGBA[y*row:(y+1)*row]...)
	}
	zlib := []byte{0x78, 0x01}
	for start := 0; start < len(raw); start += 65535 {
		end := start + 65535
		if end > len(raw) {
			end = len(raw)
		}
		block := raw[start:end]
		length := uint16(len(block))
		final := byte(0)
		if end == len(raw) {
			final = 1
		}
		zlib = append(zlib, final, byte(length), byte(length>>8), byte(^length), byte(^length>>8))
		zlib = append(zlib, block...)
	}
	zlib = rasterAppendU32BE(zlib, rasterAdler32(raw))
	header := make([]byte, 0, 13)
	header = rasterAppendU32BE(header, uint32(img.W))
	header = rasterAppendU32BE(header, uint32(img.H))
	header = append(header, 8, 6, 0, 0, 0)
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	for _, chunk := range []struct {
		kind string
		data []byte
	}{{"IHDR", header}, {"IDAT", zlib}, {"IEND", nil}} {
		png = rasterAppendU32BE(png, uint32(len(chunk.data)))
		start := len(png)
		png = append(png, chunk.kind...)
		png = append(png, chunk.data...)
		png = rasterAppendU32BE(png, rasterCRC32(png[start:]))
	}
	return png
}

// rasterHash 替代 Rust 的 u128 内容摘要。
type rasterHash struct {
	Low  uint64
	High uint64
}

// rasterMulFold 是 64x64 位乘法的折叠（低 64 位 ^ 高 64 位）。
func rasterMulFold(a, b uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	return lo ^ hi
}

// rasterContentHash 对应 content_hash：四条 64 位折叠乘法车道（wyhash 构造），
// 最后混入长度。软件 SHA-256 在主机 CPU 上比解码本身还贵。
func rasterContentHash(bytes []byte) rasterHash {
	k := [6]uint64{
		0xa0761d6478bd642f,
		0xe7037ed1a0b428db,
		0x8ebc6af09c88c6e3,
		0x589965cc75374cc3,
		0x1d8e4e27c47d124f,
		0x9e3779b97f4a7c15,
	}
	stripe := func(lanes *[4]uint64, block []byte) {
		for i := 0; i < 4; i++ {
			a := binary.LittleEndian.Uint64(block[i*16:])
			b := binary.LittleEndian.Uint64(block[i*16+8:])
			lanes[i] = rasterMulFold(a^lanes[i], b^k[i])
		}
	}
	length := uint64(len(bytes))
	lanes := [4]uint64{k[0] ^ length, k[1], k[2], k[3]}
	full := len(bytes) / 64
	for i := 0; i < full; i++ {
		stripe(&lanes, bytes[i*64:(i+1)*64])
	}
	var last [64]byte
	copy(last[:], bytes[full*64:])
	stripe(&lanes, last[:])
	low := rasterMulFold(lanes[0]^k[4], lanes[1]^length)
	high := rasterMulFold(lanes[2]^k[5], lanes[3]^bits.RotateLeft64(length, 32))
	low = rasterMulFold(low^k[0], high^k[1]) ^ low
	high = rasterMulFold(high^k[2], low^k[3]) ^ high
	return rasterHash{Low: low, High: high}
}
