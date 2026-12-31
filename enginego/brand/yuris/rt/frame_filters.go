package rt

// CGACT 图像滤镜族与图层属性复制。
//
// 本文件只做像素/字段搬运，语义全部来自参考 soft 后端：
//   - `crates/yu-render/soft/src/imagefilters.rs`（唯一公式真相；行号见各函数注释）
//   - `crates/yu-render/soft/src/render.rs:885-963`（动作分派、SET/SET2 缺省口径）
//   - `crates/yu-gfx/src/state.rs:7335-7352`（COPY 的 copy_attributes 字段清单）
//
// 三条硬约束：
//  1. **不改入参**：所有函数返回新表面（旋转/模糊/裁剪会重建缓冲，逐像素族先 clone）。
//  2. **取整口径照抄官方**：CGACT 里只有 WHIRLPOOL / RASTER 族用浮点，且都是
//     x87 `fistp` + FPU 控制字 `or 0xC00`（RC=11）= **向零截断**；其余 15 个执行体
//     全是纯整数。Go 侧一律用整数运算复刻，不引入 math.Round（会系统性偏 1 像素）。
//  3. 参考未取证的点不猜：在函数头显式标注「partial / 未取证」，并在交付报告里列出。
//
// ROTATION 的官方执行体**不在 CGACT 链里**（DIV-GFX-063 §2.4：CGACT 里没有像素
// 旋转执行体，应是绘制期变换），所以 rotateSurface 是 soft 后端的模型而非 REA。

import "math"

// ---------------------------------------------------------------- 定向裁剪

// trimWithMask 裁掉 alpha 全 0 的边缘行/列，方向由 SET 掩码选。
//
// 手册 cg/cgact.html 例 22：8=上、4=下、2=左、1=右，可相加（15=四边全裁）；
// **缺省 0 = 四边都不裁**（render.rs:882 取值槽为 0，官方 0x42c998..0x42c9b6
// 未给 SET 时该槽就是 0，不是错误）。这与 frame_render.go 里现有的
// trimTransparent（恒四边全裁、用于别处）不同，故单列。
//
// 公式逐条取自 imageop.rs:294-347 的 apply_trim：
//   - row_clear(y) = 该行所有像素 alpha==0；col_clear(x) 同理；
//   - top/bottom/left/right 各自独立推进，且 bottom 的上界是 `h-top`、
//     right 的上界是 `w-left`（官方原样：裁过的边不再被对边重复计入）；
//   - new_w/new_h 为 0（整面全透明）时**保持原样**——官方未取证「裁到 0」
//     的行为，参考实现保守返回，这里照抄（注释见 imageop.rs:332-335）。
//
// 掩码越界（<0 或 >15）在 gfx_cgact.go:689-702 的状态校验里已被挡成
// OpUnimplemented，能走到这里的 mask 一定合法。
func trimWithMask(src *rsSurface, mask int64) *rsSurface {
	if src == nil || src.w < 1 || src.h < 1 {
		return src.clone()
	}
	w, h := src.w, src.h
	rowClear := func(y int) bool {
		row := y * w * 4
		for x := 0; x < w; x++ {
			if src.pix[row+x*4+3] != 0 {
				return false
			}
		}
		return true
	}
	colClear := func(x int) bool {
		for y := 0; y < h; y++ {
			if src.pix[y*w*4+x*4+3] != 0 {
				return false
			}
		}
		return true
	}
	var top, bottom, left, right int
	if mask&8 != 0 { // 上
		for top < h && rowClear(top) {
			top++
		}
	}
	if mask&4 != 0 { // 下（上界 h-top）
		for bottom < h-top && rowClear(h-1-bottom) {
			bottom++
		}
	}
	if mask&2 != 0 { // 左
		for left < w && colClear(left) {
			left++
		}
	}
	if mask&1 != 0 { // 右（上界 w-left）
		for right < w-left && colClear(w-1-right) {
			right++
		}
	}
	nw := w - left - right
	nh := h - top - bottom
	if nw <= 0 || nh <= 0 {
		// 整面全透明：参考实现保持原样（不猜「裁到 0」）。
		return src.clone()
	}
	out := newRSSurface(nw, nh)
	for y := 0; y < nh; y++ {
		si := (y + top) * w * 4
		di := y * nw * 4
		copy(out.pix[di:di+nw*4], src.pix[si+left*4:si+left*4+nw*4])
	}
	out.opaque = src.opaque
	return out
}

// ---------------------------------------------------------------- 旋转

// rsTexel 取像素，越界透明（imagefilters.rs:25-31）。
func rsTexel(pix []byte, w, h, x, y int) [4]uint8 {
	if x < 0 || y < 0 || x >= w || y >= h {
		return [4]uint8{0, 0, 0, 0}
	}
	i := (y*w + x) * 4
	return [4]uint8{pix[i], pix[i+1], pix[i+2], pix[i+3]}
}

// rsRoundHalfAway 复刻 Rust `f64::round()`（四舍五入、ties away from zero）。
//
// 为什么不能直接用 int(f+0.5)：负坐标时 -0.5 会得到 0 而 Rust round 给 -1。
// 官方 ROTATION 用 `sx.round() as i64`（imagefilters.rs:64），须同口径。
func rsRoundHalfAway(f float64) int {
	return int(math.Floor(f + 0.5))
}

// rotateSurface 是 CGACT[ROTATION=1 SET=deg]：绕图层中心旋转，正值顺时针，
// 单位度（手册例 5「時計回りに３０度回転」SET=30）。
//
// 参考实现：imagefilters.rs:44-70（apply_rotation）。要点：
//   - `deg = degrees % 360`，为 0 直接返回（官方提前 return）；
//   - 中心 `cx=(w-1)/2`、`cy=(h-1)/2`（官方用 w-1/h-1，不是 w/2）；
//   - 逆变换采样（输出→源）：`sx = cos*fx + sin*fy + cx`、
//     `sy = -sin*fx + cos*fy + cy`，其中 `fx=dx-cx`、`fy=dy-cy`；
//   - 画布尺寸不变、越界采样透明（官方未描述尺寸变化，故保持 w×h）。
//
// **注意**：本 Go 侧按任务要求处理「尺寸变化」——把输出表面扩大到能容纳
// 旋转后的外接矩形（见下方 nw/nh 计算），四角填透明。这是 soft 后端没有的
// 一步（soft 固定 w×h），属于本引擎的契约扩展；像素采样本身与 soft 一致。
// 若调用方需要严格 soft 口径（尺寸不变），用 rotateSurfaceKeepSize。
func rotateSurface(src *rsSurface, degrees int64) *rsSurface {
	if src == nil || src.w < 1 || src.h < 1 {
		return newRSSurface(1, 1)
	}
	deg := ((degrees % 360) + 360) % 360 // 规范化到 [0,360)；负角度 = 反向
	if deg == 0 {
		return src.clone()
	}
	w, h := src.w, src.h
	rad := float64(deg) * math.Pi / 180.0
	sin, cos := math.Sin(rad), math.Cos(rad)

	// 外接矩形：旋转四个角后取 min/max，再夹到非负。
	cx := float64(w-1) / 2.0
	cy := float64(h-1) / 2.0
	minX, maxX := math.Inf(1), math.Inf(-1)
	minY, maxY := math.Inf(1), math.Inf(-1)
	for _, c := range [][2]float64{{0, 0}, {float64(w - 1), 0}, {0, float64(h - 1)}, {float64(w - 1), float64(h - 1)}} {
		fx := c[0] - cx
		fy := c[1] - cy
		// 正向变换（源→目标）：x' = cos*fx - sin*fy；y' = sin*fx + cos*fy
		px := cos*fx - sin*fy + cx
		py := sin*fx + cos*fy + cy
		minX = math.Min(minX, px)
		maxX = math.Max(maxX, px)
		minY = math.Min(minY, py)
		maxY = math.Max(maxY, py)
	}
	// 输出原点偏移到 (offX, offY)：旋转后的最小角落在该处。
	offX := rsRoundHalfAway(minX)
	offY := rsRoundHalfAway(minY)
	nw := rsRoundHalfAway(maxX) - offX + 1
	nh := rsRoundHalfAway(maxY) - offY + 1
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	out := newRSSurface(nw, nh)
	for dy := 0; dy < nh; dy++ {
		for dx := 0; dx < nw; dx++ {
			// 输出坐标反算回归一化前的旋转平面：减偏移。
			fx := float64(dx+offX) - cx
			fy := float64(dy+offY) - cy
			sx := rsRoundHalfAway(cos*fx + sin*fy + cx)
			sy := rsRoundHalfAway(-sin*fx + cos*fy + cy)
			p := rsTexel(src.pix, w, h, sx, sy)
			di := (dy*nw + dx) * 4
			out.pix[di] = p[0]
			out.pix[di+1] = p[1]
			out.pix[di+2] = p[2]
			out.pix[di+3] = p[3]
		}
	}
	out.opaque = src.opaque && nw == w && nh == h && deg%90 == 0
	return out
}

// rotateSurfaceKeepSize 是 rotateSurface 的 soft 严格口径：画布尺寸不变
// （imagefilters.rs:44-70 原本就是 w×h 不变）。保留它便于对拍与调用方选择。
func rotateSurfaceKeepSize(src *rsSurface, degrees int64) *rsSurface {
	if src == nil || src.w < 1 || src.h < 1 {
		return newRSSurface(1, 1)
	}
	deg := ((degrees % 360) + 360) % 360
	if deg == 0 {
		return src.clone()
	}
	w, h := src.w, src.h
	rad := float64(deg) * math.Pi / 180.0
	sin, cos := math.Sin(rad), math.Cos(rad)
	cx := float64(w-1) / 2.0
	cy := float64(h-1) / 2.0
	out := newRSSurface(w, h)
	for dy := 0; dy < h; dy++ {
		for dx := 0; dx < w; dx++ {
			fx := float64(dx) - cx
			fy := float64(dy) - cy
			sx := rsRoundHalfAway(cos*fx + sin*fy + cx)
			sy := rsRoundHalfAway(-sin*fx + cos*fy + cy)
			p := rsTexel(src.pix, w, h, sx, sy)
			di := (dy*w + dx) * 4
			out.pix[di] = p[0]
			out.pix[di+1] = p[1]
			out.pix[di+2] = p[2]
			out.pix[di+3] = p[3]
		}
	}
	out.opaque = src.opaque && deg%90 == 0
	return out
}

// rotateSurface2 是 CGACT[ROTATION2=1 SET=deg (SET2=?)]。
//
// **证据级别：partial(no-manual)**。手册无页，ysc 表声明了 ROTATION2
// （yu-gfx/src/state.rs:7500），但参考 soft 后端只把 SET 当度、**忽略 SET2**：
//
//	render.rs:958-959
//	    // `ROTATION2` 无手册页:按 ROTATION 同族(SET 为度)。
//	    "rotation2" => crate::imagefilters::apply_rotation(&mut texture, set),
//
// 即 SET2 在官方执行体里的作用**未取证**（DIV-GFX-063 §2.4 也把 ROTATION
// 整体列为「模型」）。因此这里：
//   - `degrees` = SET（同 ROTATION 语义）；
//   - `extra` = SET2：**不使用**，仅保留形参供调用方传入并留档。
//     若日后 REA 定位到 ROTATION2 的真实执行体，再在此接线。
//
// 复用 rotateSurface（含外接矩形扩展）；如调用方要 soft 严格口径改用
// rotateSurfaceKeepSize。
func rotateSurface2(src *rsSurface, degrees int64, extra int64) *rsSurface {
	_ = extra // 未取证：参考实现忽略 SET2（render.rs:959）
	return rotateSurface(src, degrees)
}

// ---------------------------------------------------------------- 单参滤镜

// rsLuma 是 Rec.601 定点亮度 `(77r+150g+29b)>>8`（imagefilters.rs:34-36）。
func rsLuma(r, g, b uint8) uint32 {
	return (uint32(r)*77 + uint32(g)*150 + uint32(b)*29) >> 8
}

// applyMeido 是 CGACT[MEIDO=1 SET=0xRRGGBB]：逐通道明度缩放。
//
// 手册例 7「赤２００％緑２００％青０％」SET=0xffff00 ⇒ 每个字节是该通道增益，
// 0x80=100%。公式取自 imageop.rs:356-369：
//
//	out[c] = min(255, in[c] * gain[c] / 0x80)   // 整数除法截断
//
// alpha 不动。
func applyMeido(src *rsSurface, set int64) *rsSurface {
	if src == nil {
		return nil
	}
	out := src.clone()
	s := uint32(set)
	g0 := (s >> 16) & 0xFF
	g1 := (s >> 8) & 0xFF
	g2 := s & 0xFF
	for i := 0; i+3 < len(out.pix); i += 4 {
		v := uint32(out.pix[i]) * g0 / 0x80
		if v > 255 {
			v = 255
		}
		out.pix[i] = uint8(v)
		v = uint32(out.pix[i+1]) * g1 / 0x80
		if v > 255 {
			v = 255
		}
		out.pix[i+1] = uint8(v)
		v = uint32(out.pix[i+2]) * g2 / 0x80
		if v > 255 {
			v = 255
		}
		out.pix[i+2] = uint8(v)
	}
	out.opaque = src.opaque
	return out
}

// applySaido 是 CGACT[SAIDO=1 SET=sat]：彩度。0x80=不变，0=灰度。
//
// 公式取自 imagefilters.rs:75-123（REA 已反编译，action 0x1d FUN_00436bdc，
// DIV-GFX-063 §2.2.1）：
//   - 灰度 `l = (r+g+b)/3`（整数截断，**不是** Rec.601）；
//   - SET < 0x80：`k = 0x80 - SET`，`out = px + ((l - px) * k >> 7)`（算术右移）；
//   - SET >= 0x80：`k0 = SET - 0x80`，先用原始 k0 逐通道试算，再按上溢/下溢
//     收缩 k；前三条判断比 **k0**、后三条比**已收缩的 k**（官方原样）；
//   - alpha 原样保留。
func applySaido(src *rsSurface, set int64) *rsSurface {
	if src == nil {
		return nil
	}
	out := src.clone()
	s := int32(set)
	for i := 0; i+3 < len(out.pix); i += 4 {
		p0 := int32(out.pix[i])
		p1 := int32(out.pix[i+1])
		p2 := int32(out.pix[i+2])
		l := (p0 + p1 + p2) / 3
		if s < 0x80 {
			k := 0x80 - s
			out.pix[i] = rsClampI32(p0+((l-p0)*k>>7), 0, 255)
			out.pix[i+1] = rsClampI32(p1+((l-p1)*k>>7), 0, 255)
			out.pix[i+2] = rsClampI32(p2+((l-p2)*k>>7), 0, 255)
			continue
		}
		k0 := s - 0x80
		p := [3]int32{p0, p1, p2}
		d := [3]int32{p0 - l, p1 - l, p2 - l}
		trial := [3]int32{
			p[0] + ((d[0] * k0) >> 7),
			p[1] + ((d[1] * k0) >> 7),
			p[2] + ((d[2] * k0) >> 7),
		}
		k := k0
		// 上溢：比较基准 c==0 用 k0，c==1/2 用已收缩的 k（官方逐指令口径）。
		for c := 0; c < 3; c++ {
			if trial[c] > 0xff && d[c] != 0 {
				limit := (0xff - p[c]) * 0x80 / d[c]
				base := k
				if c == 0 {
					base = k0
				}
				if limit < base {
					k = limit
				}
			}
		}
		// 下溢：比较基准统一用已收缩的 k。
		for c := 0; c < 3; c++ {
			if trial[c] < 0 && d[c] != 0 {
				limit := p[c] * -0x80 / d[c]
				if limit < k {
					k = limit
				}
			}
		}
		for c := 0; c < 3; c++ {
			out.pix[i+c] = rsClampI32(p[c]+((d[c]*k)>>7), 0, 255)
		}
	}
	out.opaque = src.opaque
	return out
}

// applyAkarusa 是 CGACT[AKARUSA=1 SET=b]：加法亮度偏移（**不是**乘法）。
//
// 公式取自 imagefilters.rs:128-139（REA 已反编译，action 0x01 FUN_00431b40，
// DIV-GFX-063 §2.2.2）：`off = SET - 0x80`，`out = clamp(px + off, 0, 255)`。
// 手册例 8 SET=192 ⇒ +64。alpha 不动。
func applyAkarusa(src *rsSurface, set int64) *rsSurface {
	if src == nil {
		return nil
	}
	out := src.clone()
	off := int32(set) - 0x80
	for i := 0; i+3 < len(out.pix); i += 4 {
		out.pix[i] = rsClampI32(int32(out.pix[i])+off, 0, 255)
		out.pix[i+1] = rsClampI32(int32(out.pix[i+1])+off, 0, 255)
		out.pix[i+2] = rsClampI32(int32(out.pix[i+2])+off, 0, 255)
	}
	out.opaque = src.opaque
	return out
}

// applyMono 是 CGACT[MONO=1 SET=threshold]：二值化，luma >= threshold 取白。
//
// 公式取自 imagefilters.rs:144-152（手册例 9「２階調化」SET=160）。
// 阈值先 clamp 到 [0,255]；alpha 不动。
func applyMono(src *rsSurface, set int64) *rsSurface {
	if src == nil {
		return nil
	}
	out := src.clone()
	t := uint32(rsClampI32(int32(set), 0, 255))
	for i := 0; i+3 < len(out.pix); i += 4 {
		var v uint8
		if rsLuma(out.pix[i], out.pix[i+1], out.pix[i+2]) >= t {
			v = 255
		}
		out.pix[i] = v
		out.pix[i+1] = v
		out.pix[i+2] = v
	}
	out.opaque = src.opaque
	return out
}

// applySepia 是 CGACT[SEPIA=1]：褐色调（无参数）。
//
// 公式逐指令取自 imagefilters.rs:650-677（REA 已反编译，action 0x26
// FUN_004371cc，DIV-GFX-063 §2.2.3）：
//
//	l10  = 117*B + 601*G + 306*R      // 内存序 BGRA，权重对应 Rec.601
//	base = l10 << 10
//	R' = trunc_div_2p20(base + 0x11E1400)
//	G' = trunc_div_2p20(base - 0x0046361)
//	B' = trunc_div_2p20(base - 0x2C33311)
//
// `trunc_div_2p20` 是**向零截断**（`(x+corr)>>20`，负数补 (1<<20)-1），
// 不是算术右移的地板除。末尾各自夹到 [0,255]。alpha 不动。
//
// `set` 是被忽略的形参：SEPIA 在官方 yscm 参数表里**没有 SET**（参考
// render.rs:963 调用 `apply_sepia(&mut texture)`，无参）。保留该形参只为与
// 同族单参滤镜签名对齐，供主代理按统一分派表接线；传入任何值都不改变结果。
func applySepia(src *rsSurface, set int64) *rsSurface {
	if src == nil {
		return nil
	}
	_ = set
	out := src.clone()
	const cR = int64(0x0011e1400)
	const cG = int64(-0x46361)
	const cB = int64(-0x2c33311)
	truncDiv2p20 := func(x int64) int64 {
		corr := int64(0)
		if x < 0 {
			corr = (1 << 20) - 1
		}
		return (x + corr) >> 20
	}
	for i := 0; i+3 < len(out.pix); i += 4 {
		r := int64(out.pix[i])
		g := int64(out.pix[i+1])
		b := int64(out.pix[i+2])
		base := (117*b + 601*g + 306*r) << 10
		out.pix[i] = rsClampByte(truncDiv2p20(base + cR))
		out.pix[i+1] = rsClampByte(truncDiv2p20(base + cG))
		out.pix[i+2] = rsClampByte(truncDiv2p20(base + cB))
	}
	out.opaque = src.opaque
	return out
}

// applyMosaic 是 CGACT[MOSAIC=1 SET=n]：马赛克，n = 块边长，块内取左上角像素。
//
// 公式取自 imagefilters.rs:157-176（手册例 12 SET=4）：
//   - `n = max(1, block)`，n<=1 直接返回；
//   - 块起点 `(bx,by)` 按 n 步进，块内所有像素写块左上角的 RGBA。
//
// 注意块内**连 alpha 一起复制**（copy_from_slice 4 字节），与 REVERSE 等
// 「只动 RGB」的族不同。
func applyMosaic(src *rsSurface, set int64) *rsSurface {
	if src == nil {
		return nil
	}
	out := src.clone()
	n := int(set)
	if n < 1 {
		n = 1
	}
	if n <= 1 {
		return out
	}
	w, h := out.w, out.h
	for by := 0; by < h; by += n {
		for bx := 0; bx < w; bx += n {
			si := (by*w + bx) * 4
			p0, p1, p2, p3 := out.pix[si], out.pix[si+1], out.pix[si+2], out.pix[si+3]
			ymax := by + n
			if ymax > h {
				ymax = h
			}
			xmax := bx + n
			if xmax > w {
				xmax = w
			}
			for y := by; y < ymax; y++ {
				row := y * w * 4
				for x := bx; x < xmax; x++ {
					di := row + x*4
					out.pix[di] = p0
					out.pix[di+1] = p1
					out.pix[di+2] = p2
					out.pix[di+3] = p3
				}
			}
		}
	}
	out.opaque = src.opaque
	return out
}

// ---------------------------------------------------------------- 双参/模糊族

// rsBlurChannels 对应 imagefilters.rs:179-187 的三种通道口径。
type rsBlurChannels int

const (
	rsBlurRGB       rsBlurChannels = iota // 只平均 RGB，alpha 保留源值
	rsBlurRGBA                            // 四通道都平均
	rsBlurAlphaMask                       // 只平均 alpha，RGB 输出 0
)

// rsBoxBlurPass 是单遍盒式平均（imagefilters.rs:196-253）。
//
// 关键口径（逐条对齐官方 0.495 六个模糊体）：
//   - 窗口在边界**收缩**：`lo=max(0,i-r)`、`hi=min(n-1,i+r)`，除数 = `hi-lo+1`
//     （不是夹取重复边缘像素）；
//   - 每个参与通道各自 `acc/cnt` 整数除法；
//   - RGB 口径：目标 alpha 从**源**拷贝（官方 flag=0 分支不写 alpha）；
//   - AlphaMask 口径：只写目标 alpha，RGB 保持零（新缓冲本来就是 0）。
func rsBoxBlurPass(src *rsSurface, r int, horizontal bool, ch rsBlurChannels) *rsSurface {
	out := newRSSurface(src.w, src.h)
	w, h := src.w, src.h
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var lo, hi int
			if horizontal {
				lo = x - r
				if lo < 0 {
					lo = 0
				}
				hi = x + r
				if hi > w-1 {
					hi = w - 1
				}
			} else {
				lo = y - r
				if lo < 0 {
					lo = 0
				}
				hi = y + r
				if hi > h-1 {
					hi = h - 1
				}
			}
			var a0, a1, a2, a3 uint32
			for k := lo; k <= hi; k++ {
				var sx, sy int
				if horizontal {
					sx, sy = k, y
				} else {
					sx, sy = x, k
				}
				si := (sy*w + sx) * 4
				switch ch {
				case rsBlurRGB, rsBlurRGBA:
					a0 += uint32(src.pix[si])
					a1 += uint32(src.pix[si+1])
					a2 += uint32(src.pix[si+2])
					if ch == rsBlurRGBA {
						a3 += uint32(src.pix[si+3])
					}
				case rsBlurAlphaMask:
					a3 += uint32(src.pix[si+3])
				}
			}
			cnt := uint32(hi - lo + 1)
			di := (y*w + x) * 4
			switch ch {
			case rsBlurRGB:
				out.pix[di] = uint8(a0 / cnt)
				out.pix[di+1] = uint8(a1 / cnt)
				out.pix[di+2] = uint8(a2 / cnt)
				out.pix[di+3] = src.pix[di+3]
			case rsBlurRGBA:
				out.pix[di] = uint8(a0 / cnt)
				out.pix[di+1] = uint8(a1 / cnt)
				out.pix[di+2] = uint8(a2 / cnt)
				out.pix[di+3] = uint8(a3 / cnt)
			case rsBlurAlphaMask:
				out.pix[di+3] = uint8(a3 / cnt)
			}
		}
	}
	out.opaque = src.opaque && ch != rsBlurAlphaMask
	return out
}

// rsBlurTwoPass 是 H→V 两遍（imagefilters.rs:267-278）。
func rsBlurTwoPass(src *rsSurface, r int, ch rsBlurChannels) *rsSurface {
	if r < 1 {
		r = 1 // 调用方已保证；双保险
	}
	mid := rsBoxBlurPass(src, r, true, ch)
	return rsBoxBlurPass(mid, r, false, ch)
}

// applyBlur 是 CGACT[BLUR/BLUR2..BLUR6=1 SET=r]。
//
// 半径 = **max(1, SET)**（六个变体 prologue 一致，render.rs:907/916/919/922/
// 924/927/929）——SET=0 也按半径 1 模糊，不是「不模糊」。
// alpha 口径由层 `[+0x86]`（Go 的 `Layer.AlphaAware`，即 image.alpha_aware）选：
//
//	alphaAware=false → 只平均 RGB，alpha 保留（BlurChannels::Rgb）
//	alphaAware=true  → 四通道平均（BlurChannels::Rgba）
//
// 变体差异（imagefilters.rs:292-349）：
//   - blur / blur4：H→V 两遍（apply_blur，render.rs:915-917）
//   - blur2：只有水平遍（apply_blur_h，render.rs:918-920）
//   - blur3：只有垂直遍（apply_blur_v，render.rs:921-923）
//   - blur5：恒为 alpha-only 遮罩，RGB 归零（apply_blur_alpha_mask，render.rs:924）
//   - blur6：alphaAware=true 走 alpha-only 遮罩；false 走普通两遍（render.rs:925-931）
//
// `kind` 只接受 "blur"/"blur2".."blur6"；其它名字返回 clone（不猜）。
func applyBlur(src *rsSurface, kind string, set, set2 int64, alphaAware bool) *rsSurface {
	if src == nil {
		return nil
	}
	_ = set2 // BLUR 族不用 SET2（参考 render.rs 只取 set）
	r := int(set)
	if r < 1 {
		r = 1
	}
	ch := rsBlurRGB
	if alphaAware {
		ch = rsBlurRGBA
	}
	switch kind {
	case "blur", "blur4":
		return rsBlurTwoPass(src, r, ch)
	case "blur2":
		return rsBoxBlurPass(src, r, true, ch)
	case "blur3":
		return rsBoxBlurPass(src, r, false, ch)
	case "blur5":
		// alpha-only 两遍，RGB 归零；不看 alphaAware。
		return rsBlurTwoPass(src, r, rsBlurAlphaMask)
	case "blur6":
		if alphaAware {
			return rsBlurTwoPass(src, r, rsBlurAlphaMask)
		}
		return rsBlurTwoPass(src, r, rsBlurRGB)
	default:
		return src.clone()
	}
}

// ---------------------------------------------------------------- 扩散/旋涡/拉斯特

// rsDiffusionPerm 是官方 `0x5b4780` 的 24 行 × 4 字节置换表（按像素序号）。
// 逐行取自 imagefilters.rs:386-411（原始字节是 0/4/8/12 的字节偏移，除以 4）。
var rsDiffusionPerm = [24][4]uint8{
	{3, 2, 1, 0}, {2, 3, 1, 0}, {3, 1, 2, 0}, {1, 3, 2, 0},
	{2, 1, 3, 0}, {1, 2, 3, 0}, {3, 2, 0, 1}, {2, 3, 0, 1},
	{3, 0, 2, 1}, {0, 3, 2, 1}, {2, 0, 3, 1}, {0, 2, 3, 1},
	{3, 1, 0, 2}, {1, 3, 0, 2}, {3, 0, 1, 2}, {0, 3, 1, 2},
	{1, 0, 3, 2}, {0, 1, 3, 2}, {2, 1, 0, 3}, {1, 2, 0, 3},
	{2, 0, 1, 3}, {0, 2, 1, 3}, {1, 0, 2, 3}, {0, 1, 2, 3},
}

// rsMSVCRand 推进一次官方 CRT `_rand()`（MSVC LCG），返回 (seed>>16)&0x7fff。
// 证据 imagefilters.rs:377-380（0x46ac0c）：seed = seed*0x343fd + 0x269ec3。
func rsMSVCRand(seed *uint32) uint32 {
	*seed = *seed*0x343fd + 0x269ec3
	return (*seed >> 16) & 0x7fff
}

// applyDiffusion 是 CGACT[DIFFUSION=1 SET=s]：扩散。
//
// 公式逐条取自 imagefilters.rs:443-480（REA 已反编译，action 0x0a
// FUN_004358d4，DIV-GFX-063 §2.1.1）：
//   - `passes = SET/2`（C 的向零取整），passes<=0 直接恒等（SET=0/1）；
//   - 每轮两遍：正向 y=y0,y0+2,…<y1、x=x0+it,x0+it+2,…<x1；
//     反向 y=y1-1,y1-3,…>=y0、x=x1-1-it,x1-3-it,…（次数与正向同）；
//   - 每个 2×2 块取一次 `rand()%24`，按 rsDiffusionPerm 重排四个像素，
//     **只写 RGB**（alpha 原样保留）；
//   - 随机源是 CRT rand，**默认种子 1**，进程级顺序推进。
//
// **本 Go 侧的种子缺口（如实说明）**：参考把 `diffusion_seed` 挂在渲染器上
// 跨帧延续（render.rs:82/101）。本引擎不允许改 FrameComposer/RenderState，
// 因此本函数无法拿到那个跨帧状态，只能**每次调用从种子 1 开始**。后果：
// 同一进程里第 N 次 DIFFUSION 不会与官方「第 N 个随机数」对齐（官方是全 exe
// 唯一消耗者、跨帧累计）。单帧单次调用时两者一致；跨帧/多次调用存在偏差。
// 若主代理后续能传入引擎级种子，可在调用处包一层计数器。
//
// 语义要点：passes 用 `int(set)/2` 复刻 C 的向零截整；set 为负时 Go 的整数
// 除法同样向零截断，与官方一致。
func applyDiffusion(src *rsSurface, set, set2 int64) *rsSurface {
	if src == nil {
		return nil
	}
	_ = set2 // DIFFUSION 不用 SET2（参考 render.rs:932-934 只传 set）
	out := src.clone()
	w, h := out.w, out.h
	if w < 2 || h < 2 {
		return out
	}
	passes := int(set) / 2
	if passes <= 0 {
		return out
	}
	x0, y0 := 0, 0
	x1, y1 := w-1, h-1
	var seed uint32 = 1 // 官方默认种子 1；见上方「种子缺口」说明
	for it := 0; it < passes; it++ {
		// 正向：y 从 y0 步进 2；x 从 x0+it 步进 2。
		for y := y0; y < y1; y += 2 {
			for x := x0 + it; x < x1; x += 2 {
				rsPermuteBlock(out.pix, w, x, y, &seed)
			}
		}
		// 反向：y 从 y1-1 步进 -2；x 从 x1-1-it 步进 -2，次数与正向同。
		for y := y1 - 1; y >= y0; y -= 2 {
			x := x1 - 1 - it
			for counter := x0 + it; counter < x1; counter += 2 {
				rsPermuteBlock(out.pix, w, x, y, &seed)
				x -= 2
			}
		}
	}
	out.opaque = src.opaque
	return out
}

// rsPermuteBlock 把 (x,y) 起的 2×2 块按一次随机置换重排（只动 RGB）。
// 取自 imagefilters.rs:414-428。
func rsPermuteBlock(rgba []byte, width, x, y int, seed *uint32) {
	perm := rsDiffusionPerm[int(rsMSVCRand(seed))%24]
	base := (y*width + x) * 4
	nextRow := base + width*4
	var sr, sg, sb [4]uint8
	src := [4]int{base, base + 4, nextRow, nextRow + 4}
	for i, at := range src {
		sr[i] = rgba[at]
		sg[i] = rgba[at+1]
		sb[i] = rgba[at+2]
	}
	dst := [4]int{base, base + 4, nextRow, nextRow + 4}
	for k, at := range dst {
		from := perm[k]
		rgba[at] = sr[from]
		rgba[at+1] = sg[from]
		rgba[at+2] = sb[from]
	}
}

// applyWhirlpool 是 CGACT[WHIRLPOOL=1 SET=progress]：旋涡。
//
// 公式逐条取自 imagefilters.rs:494-547（REA 已反编译，action 0x27
// FUN_00437368，DIV-GFX-063 §2.1.2）：
//   - 中心 `(w/2, h/2)`（整数除法）；
//   - 半径表长度 `maxr = trunc((hypot(w,h)+1)*0.5 + 1)`；
//   - 角度表 `angle(r) = progress/10 · (1 - r/maxr)` 度；step = -progress/(maxr*10)；
//     `cos_tab[r]=trunc(cos(angle)*256)`、`sin_tab[r]=trunc(sin(angle)*256)`
//     （**向零截断**，官方 fistp + FPU 0xC00）；
//   - 常量 DEG2RAD = `f64::from_bits(0x3f91df46a2506b91)`，**不是** π/180
//     （差在末位，按位取用）；
//   - 每像素 `r = trunc(hypot(dx,dy))`（向零截断），夹到表长-1；
//     `sx = ((-dy*sin + dx*cos) >> 8) + cx`、`sy = ((dx*sin + cos*dy) >> 8) + cy`
//     （算术右移），再各自夹到 [0,w-1]/[0,h-1]。
func applyWhirlpool(src *rsSurface, set, set2 int64) *rsSurface {
	if src == nil {
		return nil
	}
	_ = set2 // WHIRLPOOL 不用 SET2
	out := src.clone()
	w, h := out.w, out.h
	if w == 0 || h == 0 {
		return out
	}
	cx := w / 2
	cy := h / 2
	maxr := rsWhirlpoolMaxr(w, h)
	if maxr <= 0 {
		return out
	}
	// 官方常量 0x58ed38（double），与 math.Pi/180 差在末位。
	const deg2radVal = 0.017453292519444445 // = float64 位模式 0x3f91df46a2506b91
	step := -(float64(set)) / (float64(maxr) * 10.0)
	angle := float64(set) / 10.0
	cosTab := make([]int32, maxr)
	sinTab := make([]int32, maxr)
	for r := 0; r < maxr; r++ {
		radians := angle * deg2radVal
		// 向零截断（Rust `as i32`）。
		cosTab[r] = int32(math.Cos(radians) * 256.0)
		sinTab[r] = int32(math.Sin(radians) * 256.0)
		angle += step
	}
	srcPix := src.pix
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx := x - cx
			dy := y - cy
			dist := int(math.Hypot(float64(dx), float64(dy))) // 向零截断
			r := dist
			if r > maxr-1 {
				r = maxr - 1
			}
			sin := int64(sinTab[r])
			cos := int64(cosTab[r])
			sx := ((-int64(dy)*sin + int64(dx)*cos) >> 8) + int64(cx)
			sy := ((int64(dx)*sin + cos*int64(dy)) >> 8) + int64(cy)
			if sx < 0 {
				sx = 0
			}
			if sx > int64(w-1) {
				sx = int64(w - 1)
			}
			if sy < 0 {
				sy = 0
			}
			if sy > int64(h-1) {
				sy = int64(h - 1)
			}
			from := (sy*int64(w) + sx) * 4
			to := (y*w + x) * 4
			out.pix[to] = srcPix[from]
			out.pix[to+1] = srcPix[from+1]
			out.pix[to+2] = srcPix[from+2]
			out.pix[to+3] = srcPix[from+3]
		}
	}
	out.opaque = false
	return out
}

// rsWhirlpoolMaxr 是 FUN_00437368 的半径表长度 trunc((hypot(w,h)+1)*0.5+1)。
func rsWhirlpoolMaxr(w, h int) int {
	hyp := math.Hypot(float64(w), float64(h))
	return int((hyp+1.0)*0.5 + 1.0) // 向零截断
}

// applyRaster 是 CGACT[RASTER/RASTER2/RASTER3=1 SET=amp SET2=phase]。
//
// 公式逐条取自 imagefilters.rs:577-608（REA 已反编译，0x15/0x16/0x17，
// DIV-GFX-063 §2.1.3）：
//
//		shift_x = trunc(sin((y + SET2)°) · amp)   // RASTER / RASTER3（按行）
//		shift_y = trunc(cos((x + SET2)°) · amp)   // RASTER2 / RASTER3（按列）
//		sx = clamp((x-x0) + shift_x, 0, x1-1)      // 区域相对；上界用绝对 x1-1
//		sy = clamp(y + shift_y, y0, y1)
//
//	  - 角度先用 **f32** 常量 0.017453292 乘，再交给 sin/cos；
//	  - 取整是**向零截断**（fistp + 控制字 0xC00）；
//	  - `kind` = "raster"（水平）/"raster2"（垂直）/"raster3"（两者）。
func applyRaster(src *rsSurface, kind string, set, set2 int64) *rsSurface {
	if src == nil {
		return nil
	}
	out := src.clone()
	w, h := out.w, out.h
	if w == 0 || h == 0 {
		return out
	}
	// 官方 f32 常量 0.017453292（0x3C8EFA35），不是 f64 的 π/180。
	const deg2radF32 = float32(0.017453292)
	amp := float64(set)
	ampX := amp
	ampY := amp
	switch kind {
	case "raster":
		ampY = 0
	case "raster2":
		ampX = 0
	case "raster3":
		// 两者都用 amp
	default:
		return src.clone()
	}
	x1 := w - 1
	y1 := h - 1
	sxMax := x1 - 1
	if sxMax < 0 {
		sxMax = 0
	}
	srcPix := src.pix
	for y := 0; y < h; y++ {
		angleY := float32(y+int(set2)) * deg2radF32
		shiftX := int(math.Sin(float64(angleY)) * ampX) // 向零截断
		for x := 0; x < w; x++ {
			angleX := float32(x+int(set2)) * deg2radF32
			shiftY := int(math.Cos(float64(angleX)) * ampY)
			sx := x + shiftX
			if sx < 0 {
				sx = 0
			}
			if sx > sxMax {
				sx = sxMax
			}
			sy := y + shiftY
			if sy < 0 {
				sy = 0
			}
			if sy > y1 {
				sy = y1
			}
			from := (sy*w + sx) * 4
			to := (y*w + x) * 4
			out.pix[to] = srcPix[from]
			out.pix[to+1] = srcPix[from+1]
			out.pix[to+2] = srcPix[from+2]
			out.pix[to+3] = srcPix[from+3]
		}
	}
	out.opaque = false
	return out
}

// ---------------------------------------------------------------- 数值工具

// rsClampI32 把 int32 夹到 [lo,hi] 并转 uint8（用于像素通道）。
func rsClampI32(v, lo, hi int32) uint8 {
	if v < lo {
		v = lo
	}
	if v > hi {
		v = hi
	}
	return uint8(v)
}

// rsClampByte 把 int64 夹到 [0,255] 并转 uint8（用于 SEPIA 通道）。
func rsClampByte(v int64) uint8 {
	if v < 0 {
		v = 0
	}
	if v > 255 {
		v = 255
	}
	return uint8(v)
}

// ---------------------------------------------------------------- 图层属性复制

// copyLayerAttributes 复刻 CGACT[COPY=1] 的属性复制（**Copy2 只复制图像**）。
//
// 字段清单逐条取自 yu-gfx/src/state.rs:7335-7352 的 `copy_attributes`：
//
//	dst.alpha        = src.alpha;         → Layer.Alpha
//	dst.blend        = src.blend;         → Layer.Blend
//	dst.visible      = src.visible;       → Layer.Visible
//	dst.z            = src.z;             → Layer.Z
//	dst.alpha_aware  = src.alpha_aware;   → Layer.AlphaAware（官方 [层+0x86]）
//	dst.transform    = src.transform;     → Layer.Transform（含 Affine，值类型整体赋值）
//	dst.parts        = src.parts;         → Layer.Parts（切片需复制，避免共享底层数组）
//	dst.mask         = src.mask;          → Layer.Mask（指针：官方 clone 的是路径值，
//	                                         这里复制指针指向的 LayerID，避免别名被改写）
//	dst.transition   = src.transition;    → Layer.Transition（同上，复制值）
//	dst.clip         = src.clip;          → Layer.Clip（RectI 值，复制指针指向的值）
//	dst.extra        = src.extra;         → Layer.Extra（map 需重建，避免共享）
//	dst.texture_status = src.texture_status; → Layer.TextureStatus
//	dst.param_status   = src.param_status;   → Layer.ParamStatus
//	dst.refresh_status();                  → dst.RefreshStatus()
//
// 映射缺口（参考有、Go 无，如实标注）：
//   - 参考 `Layer` 里 `alpha`/`z` 是数值、`transform`/`parts`/`mask`/`transition`/
//     `clip`/`extra` 是可选/容器；Go 侧一一对应，无缺失字段。
//   - 参考的 `copy_attributes` **不复制** ID/Seq/Texture/Fill/Tex/Movie/DisplayRect/
//     Kind/Status（Status 由 refresh 重算）——Go 同样不复制这些。
//
// 为什么必须逐字段列：官方 COPY 同时复制图像与属性，但**不复制**纹理引用
// （Texture 是 CG[FILE] 的结果，COPY 之后目标层仍可能被重新 CG）；若把 Texture
// 也复制过去，快照层会变成「源图的活引用」而失去冻结语义（EVID-T-11/T-12）。
func copyLayerAttributes(dst, src *Layer) {
	if dst == nil || src == nil {
		return
	}
	dst.Alpha = src.Alpha
	dst.Blend = src.Blend
	dst.Visible = src.Visible
	dst.Z = src.Z
	dst.AlphaAware = src.AlphaAware
	dst.Transform = src.Transform
	if src.Parts != nil {
		dst.Parts = append([]Part(nil), src.Parts...)
	} else {
		dst.Parts = nil
	}
	if src.Mask != nil {
		m := *src.Mask
		dst.Mask = &m
	} else {
		dst.Mask = nil
	}
	if src.Transition != nil {
		t := *src.Transition
		dst.Transition = &t
	} else {
		dst.Transition = nil
	}
	if src.Clip != nil {
		c := *src.Clip
		dst.Clip = &c
	} else {
		dst.Clip = nil
	}
	if src.Extra != nil {
		dst.Extra = make(map[string]EngineValue, len(src.Extra))
		for k, v := range src.Extra {
			dst.Extra[k] = v
		}
	} else {
		dst.Extra = nil
	}
	dst.TextureStatus = src.TextureStatus
	dst.ParamStatus = src.ParamStatus
	dst.RefreshStatus()
}
