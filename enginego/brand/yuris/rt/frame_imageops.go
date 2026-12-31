package rt

// CGACT 两图层合成族（MERGE/MERGE2/XOR/AND/mask_alpha）与转场族
// （TRANSITION/TRANSITION2）的像素算法。
//
// 语义全部来自参考实现（Rust 软后端）：
//   crates/yu-render/soft/src/render.rs:475-541   合成族落点求交 / 层 alpha 分派
//   crates/yu-render/soft/src/render.rs:528-537   mask_alpha（宽高相等 + target.a = mask.r）
//   crates/yu-render/soft/src/render.rs:713-829   blend_transition / transition_into / transition2_into
//   crates/yu-render/soft/src/imagefilters.rs:619 apply_bitwise_at
//   crates/yu-render/soft/src/imagefilters.rs:705 MERGE 查找表构造
//   crates/yu-render/soft/src/imagefilters.rs:806 apply_merge_at_layers（两个内核逐字节公式）
//   crates/yu-render/soft/src/imageop.rs:458     blend_transition
//   crates/yu-render/soft/src/imageop.rs:544     transition_into
//   crates/yu-render/soft/src/imageop.rs:596     transition2_into
//   crates/yu-render/soft/src/imageop.rs:689     transition2 权重表
//   crates/yu-gfx/src/op.rs:339                   is_layer_composite
//
// 这些函数都是**纯函数**：入参表面只读，返回新表面。帧回放要求「同一帧内
// 后到的命令看到先到的加工结果」，所以调用方必须把返回值写回 r.surfaces；
// 原地改写入参会污染后续 op 读取的表面。

import (
	"runtime"
	"sync"
)

// ---------------------------------------------------------------------------
// 合并查找表（官方 FUN_0045c04c 运行时构造的两张 256×256 字表）
//
//   t[la<<8 | ua] = la·ua/255        ; imagefilters.rs:708-710
//   u[a<<8 | j]   = j·256/a          ; imagefilters.rs:711-715（a=0 行不写 ⇒ 恒 0）
//
// 为什么缓存成包级单例：官方在启动时铺一次，热循环里只剩乘法（官方内层
// 循环也没有除法）。Go 侧同样惰性构造一次，避免每次 MERGE 重算 64K 项。
// ---------------------------------------------------------------------------

type rsMergeTables struct {
	t [1 << 16]uint16
	u [1 << 16]uint16
}

var (
	rsMergeOnce sync.Once
	rsMergeTbl  *rsMergeTables
)

func rsMergeTablesGet() *rsMergeTables {
	rsMergeOnce.Do(func() {
		tb := &rsMergeTables{}
		for la := 0; la < 256; la++ {
			for ua := 0; ua < 256; ua++ {
				tb.t[(la<<8)|ua] = uint16(la * ua / 255)
			}
		}
		for a := 1; a < 256; a++ {
			for j := 0; j < 256; j++ {
				tb.u[(a<<8)|j] = uint16(j * 256 / a)
			}
		}
		rsMergeTbl = tb
	})
	return rsMergeTbl
}

// clamp256I32 把层不透明度（官方 [层+0x80]，标称 0..256）收进合法区间。
//
// 为什么需要：gfx_cgact.go 记的是原值（0..256，可能带负号/超界），参考实现
// 在应用前 `clamp(0,256)`（imagefilters.rs:816-817）。
func clamp256I32(v int32) int32 {
	if v < 0 {
		return 0
	}
	if v > 256 {
		return 256
	}
	return v
}

// rsSurfaceValid 报告表面非 nil 且尺寸合法、像素缓冲长度与 w*h*4 一致。
//
// 畸形输入（短缓冲）一律按「无可写区域」处理，绝不 panic：参考实现对短缓冲
// 走 `unwrap_or(0)`/`get()`（imageop.rs:485-488、520-529）。
func rsSurfaceValid(s *rsSurface) bool {
	return s != nil && s.w > 0 && s.h > 0 && len(s.pix) >= s.w*s.h*4
}

// ---------------------------------------------------------------------------
// 合成族
// ---------------------------------------------------------------------------

// applyMergeOp 执行 MERGE（merge2=false）或 MERGE2（merge2=true）：
// 上层 src 按落点 (dx,dy) 合成进下层 dst 的求交矩形，返回 dst 尺寸的新表面。
//
// 注意：相对任务给的签名多了一个 `merge2 bool`。原因：MERGE 与 MERGE2 在
// **层 alpha 全为 256 时也并非同一公式** —— MERGE 走查表 U'=U.a·256/a'
// （全不透明时逐位等于上层），MERGE2 用 `(a'+1)` 做分母（全不透明时比上层
// 暗 1 LSB，imagefilters.rs:900-908 + 测试 `merge2_opaque_upper_keeps_
// official_one_lsb_darkening`）。只靠 dstLayerAlpha 是否等于 256 无法区分两者
// （真实的 MERGE2 其下层层 alpha 也可能正好是 256）。集成方请按
// op.Action.Kind == ImageActionMerge2 传 merge2。
//
// 落点语义（render.rs:479-494 的取证）：X/Y 是**落点**（上层左上角在下层
// 表面上的坐标），不是源区域；必须先于区域解析处理。求交做法与官方共享
// 落点设置 FUN_0043b518（0x43b518）同义：目标起点 (max(dx,0), max(dy,0))、
// 源起点 (-dx,-dy) 截到 0、跨度 min(upper, lower - X/Y)。矩形外的下层像素
// 原样保留（imagefilters.rs:820-830）。
//
// 层不透明度（手册例 23/24 + render.rs:512-517）：
//
//	MERGE  FUN_0043b33c : blend(dst, src, srcLayerAlpha, span)              ← 不吃下层
//	MERGE2 FUN_0043b8ec : blend(dst, src, dstLayerAlpha, srcLayerAlpha, span) ← 两层都吃
//
// 所以本函数对 MERGE 强制 dstLayerAlpha=256（恒等乘数）。alpha 单位 0..256，
// 256 = 不透明；srcLayerAlpha/dstLayerAlpha 由调用方从 ImageOp.SourceAlpha /
// TargetAlpha 取（int16，0..256）。
//
// bilinear 是 ImageAction.IsBilinearScale（gfx_op.go:446）的透传：合并族本身
// 不做重采样（官方内核只有整数 lerp），该标志仅为让 frame_render.go 的集成
// 签名与 SIZE 族对齐，此处不使用。
func applyMergeOp(dst, src *rsSurface, merge2 bool, dx, dy int, bilinear bool, srcLayerAlpha, dstLayerAlpha int32) *rsSurface {
	_ = bilinear // 见上：合并不重采样
	if !rsSurfaceValid(dst) {
		return nil
	}
	if !rsSurfaceValid(src) {
		return dst.clone()
	}
	return mergeInto(dst.clone(), src, merge2, dx, dy, srcLayerAlpha, dstLayerAlpha)
}

// mergeInto 把上层 src 合成进 out 并返回 out；out 必须已持有下层的**旧**像素
// （调用方要么传入副本，要么证明它独占且无别名）。
//
// 公式与逐字节口径和 applyMergeOp 完全相同；拆出来只为让独占表面原地写入
// 省掉整幅克隆（位图字形 COPY2→MERGE、立绘差分小块贴图的热路径）。
// out 与 src 可能指向同一块表面（`source == destination`）：这种形态由
// 调用方在写入前复制，mergeInto 本身只读取 src 的投影交集、写 out 的投影
// 交集，重叠区按逐像素顺序读取的是**尚未被本像素写过的旧值**——与参考的
// 逐像素 in-place 语义一致；但一旦两指针相同，先写 out 会污染后续读取，
// 因此此处不做指针检查，交独占判定（writeTarget 的 alias 形参）负责。
func mergeInto(out, src *rsSurface, merge2 bool, dx, dy int, srcLayerAlpha, dstLayerAlpha int32) *rsSurface {
	if !rsSurfaceValid(out) || !rsSurfaceValid(src) {
		return out
	}
	srcLA := clamp256I32(srcLayerAlpha)
	// MERGE 的执行体 FUN_0043b33c 根本不传下层 alpha（imagefilters.rs:816-817）；
	// MERGE2 才两层都吃。
	dstLA := int32(256)
	if merge2 {
		dstLA = clamp256I32(dstLayerAlpha)
	}
	// 落点矩形与下层表面求交：只有这段目标像素会被写。
	xStart, yStart, xEnd, yEnd, ux0, uy0 := rsCompositeRect(out, src, dx, dy)
	w := xEnd - xStart
	h := yEnd - yStart
	if w <= 0 || h <= 0 {
		return out
	}
	tb := rsMergeTablesGet()
	ustride := src.w * 4
	// 「上层全透明时恒等」只在 MERGE、或 MERGE2 且 dstLA==256 时成立
	// （imagefilters.rs:853-860）。MERGE2 且 dstLA<256 时 a'=a1=L.a·dstA>>8≠L.a，
	// alpha 会被压暗，**不能**按 alpha 跨度跳过透明区 —— 官方按交集矩形整块扫。
	skipTransparentUpper := !merge2 || dstLA == 256
	for y := 0; y < h; y++ {
		uy := uy0 + y
		urow := uy*ustride + ux0*4
		drow := (yStart+y)*out.w*4 + xStart*4
		rowEnd := urow + w*4
		runWidth := w
		if skipTransparentUpper {
			// 行内 alpha 跨度裁剪：整行透明时连目标行都不读不写
			// （imageop.rs:395-407 的 alpha_span 同义）。
			x0, x1 := rsAlphaSpan(src.pix[urow:rowEnd], w)
			if x0 > x1 {
				continue
			}
			// 跨度起点相对行首偏移，两个游标同时前进（与参考实现的
			// `lrow`/`urow` 切片对齐，imagefilters.rs:866-869 同义）。
			drow += x0 * 4
			urow += x0 * 4
			runWidth = x1 - x0 + 1
		}
		for x := 0; x < runWidth; x++ {
			ui := urow + x*4
			li := drow + x*4
			la := int32(out.pix[li+3]) // 下层像素 alpha（读旧值）
			ua := int32(src.pix[ui+3]) // 上层像素 alpha
			if ua == 0 && !merge2 {
				// MERGE：T=0、w=0 ⇒ a'=la、U'=0 ⇒ 四通道恒等
				// （imagefilters.rs:877-880）。
				continue
			}
			if merge2 {
				// MERGE2（0x43b8ec → 内核 0x402654，逐字节手解）：
				//
				//   a1 = L.a · dstA >> 8              ; dstA = 下层的 [层+0x80]
				//   t  = (U.a + 1) · a1 >> 8          ; `+1` 在乘法左操作数上
				//   w  = (U.a − t) · srcA >> 8        ; srcA = 上层的 [层+0x80]
				//   a' = a1 + w
				//   co = L.c + (((U.c − L.c) · srcA) >> 8) · U.a / (a'+1)
				//
				// 除法是 idiv（向零截断），Go 的 `/` 同义；两者在层 alpha≡256
				// 时**也不逐位相同**（差 1 LSB），这是官方自带的量化。
				a1 := (la * dstLA) >> 8
				t := ((ua + 1) * a1) >> 8
				wk := ((ua - t) * srcLA) >> 8
				aOut := a1 + wk
				if aOut < 0 {
					aOut = 0
				} else if aOut > 255 {
					aOut = 255
				}
				out.pix[li+3] = byte(aOut)
				den := aOut + 1
				for c := 0; c < 3; c++ {
					delta := ((int32(src.pix[ui+c]) - int32(out.pix[li+c])) * srcLA) >> 8
					v := int32(out.pix[li+c]) + delta*ua/den
					out.pix[li+c] = byte(clamp255(v))
				}
				continue
			}
			// MERGE（0x43b33c → 内核 0x402828，逐字节手解）：
			//
			//   T   = L.a · U.a / 255           ; 查表 t
			//   w   = (U.a − T) · srcA >> 8
			//   a'  = L.a + w
			//   U'  = U.a · 256 / a'            ; 查表 u
			//   co  = L.c + ((U.c − L.c) · U' · srcA) >> 16
			t := int32(tb.t[(la<<8)|ua])
			wk := ((ua - t) * srcLA) >> 8
			aOut := la + wk
			if aOut < 0 {
				aOut = 0
			} else if aOut > 255 {
				aOut = 255
			}
			out.pix[li+3] = byte(aOut)
			uW := int32(tb.u[(aOut<<8)|ua])
			prod := uW * srcLA // ≤256·256，乘 delta ≤255 ⇒ ≤1.7e7，int32 安全
			for c := 0; c < 3; c++ {
				delta := int32(src.pix[ui+c]) - int32(out.pix[li+c])
				v := int32(out.pix[li+c]) + ((delta * prod) >> 16)
				out.pix[li+c] = byte(clamp255(v))
			}
		}
	}
	return out
}

// rsAlphaSpan 返回一行内 alpha 非零的列跨度 [first,last]（含端点）；
// 整行透明返回 (w, -1)，调用方据此跳过整行（imageop.rs:395-407）。
func rsAlphaSpan(row []byte, width int) (int, int) {
	first, last := width, -1
	for x := 0; x < width; x++ {
		if row[x*4+3] != 0 {
			if first == width {
				first = x
			}
			last = x
		}
	}
	return first, last
}

// applyBitwiseOp 执行 XOR（xorMode=true）或 AND（false）：逐通道位运算，
// **alpha 保留下层**，按落点求交（imagefilters.rs:619-645，render.rs:524-526）。
//
// 上层 = ID、下层 = ID2，与 MERGE 同向（render.rs:479-481）。手册无页
// （键在 yscm 表内）⇒ 保持 partial(no-manual) 标注。
func applyBitwiseOp(dst, src *rsSurface, xorMode bool, dx, dy int) *rsSurface {
	if !rsSurfaceValid(dst) {
		return nil
	}
	if !rsSurfaceValid(src) {
		return dst.clone()
	}
	return bitwiseInto(dst.clone(), src, xorMode, dx, dy)
}

// bitwiseInto 把上层 src 的位运算写进 out（见 applyBitwiseOp 的公式）。
// out 必须已持有下层旧像素，且不得与 src 别名（由调用方的独占判定保证）。
func bitwiseInto(out, src *rsSurface, xorMode bool, dx, dy int) *rsSurface {
	if !rsSurfaceValid(out) || !rsSurfaceValid(src) {
		return out
	}
	xStart, yStart, xEnd, yEnd, ux0, uy0 := rsCompositeRect(out, src, dx, dy)
	w := xEnd - xStart
	h := yEnd - yStart
	if w <= 0 || h <= 0 {
		return out
	}
	ustride := src.w * 4
	for y := 0; y < h; y++ {
		urow := (uy0+y)*ustride + ux0*4
		drow := (yStart+y)*out.w*4 + xStart*4
		for x := 0; x < w; x++ {
			ui := urow + x*4
			li := drow + x*4
			for c := 0; c < 3; c++ {
				if xorMode {
					out.pix[li+c] ^= src.pix[ui+c]
				} else {
					out.pix[li+c] &= src.pix[ui+c]
				}
			}
			// alpha 保留下层：参考实现只写 rgba[0..3]（imagefilters.rs:638-643）。
		}
	}
	return out
}

// applyMaskAlphaOp 执行 CG[MID]/mask_alpha：target.a = mask.r，RGB 不动
// （render.rs:528-537）。两层宽高必须相等，否则官方报错
// `gfx.mask.size.mismatch` —— 这里按契约返回 nil，由调用方记录诊断。
//
// 参考实现同时置 `+0x86=1`（AlphaAware）；那是 gfx 层的状态位，不属像素面，
// 由 frame_render.go 集成时按需设置。
func applyMaskAlphaOp(target, mask *rsSurface) *rsSurface {
	if !rsSurfaceValid(target) || !rsSurfaceValid(mask) {
		return nil
	}
	if target.w != mask.w || target.h != mask.h {
		return nil
	}
	return maskAlphaInto(target.clone(), mask)
}

// maskAlphaInto 写 out.a = mask.r（见 applyMaskAlphaOp）；out 已持有目标旧像素
// 且不得与 mask 别名（独占判定由调用方负责）。
func maskAlphaInto(out, mask *rsSurface) *rsSurface {
	if !rsSurfaceValid(out) || !rsSurfaceValid(mask) {
		return nil
	}
	if out.w != mask.w || out.h != mask.h {
		return nil
	}
	for i := 0; i < len(out.pix); i += 4 {
		out.pix[i+3] = mask.pix[i] // 内存序 RGBA，索引 0 = R 通道
	}
	return out
}

// ---------------------------------------------------------------------------
// 转场族
// ---------------------------------------------------------------------------

// blendTransitionOp 执行无落点的 TRANSITION：整层 lerp，画布取 `to` 尺寸。
//
// 权重是 `SET+1`（范围 [1,256]，永远不为 0），不是 `clamp(SET,0,256)`：
// 官方执行体 FUN_0043bad0（imageop.rs:458-470）先取 `iVar6 = SET<0x100 ?
// SET : 255`，再传给混合内核 `iVar6 + 1`。
//
// 插值按 **alpha 加权**（预乘语义，imageop.rs:419-450）：
//
//	wf = from.a·(256−k) , wt = to.a·k , den = wf + wt
//	out[c] = round((from[c]·wf + to[c]·wt)/den)   (c<3，四舍五入)
//	out.a  = (den + 128) >> 8
//
// 为什么必须加权：立绘缓冲存在「纯白但全透明」的像素（RECTPAINT2 只写 alpha
// 保留 RGB / 纹理池复用残留）。逐通道直插会让它们参与混合 ⇒ 淡出时越淡越亮。
// 两源都不透明时加权式退化为普通逐通道插值，与官方 SSE 内核 0x402d7c 一致。
//
// `from` 越界（x ≥ from.w 或 y ≥ from.h）按全透明零像素；输出是**新建的零面**
// ——两源在该像素都为零时结果本就是零（imageop.rs:381-386）。
func blendTransitionOp(from, to *rsSurface, blend int64) *rsSurface {
	if !rsSurfaceValid(to) {
		return nil
	}
	k := int32(blend)
	if k < 0 {
		k = 0
	} else if k > 255 {
		k = 255
	}
	k++                             // SET+1
	out := newRSSurface(to.w, to.h) // 零面
	fw, fh := 0, 0
	if rsSurfaceValid(from) {
		fw, fh = from.w, from.h
	}
	// 无落点 TRANSITION 的整层 lerp 是逐像素独立运算（不读输出旧值），
	// 因此可以按**连续行区间**并行：es_Sprite 换表情每帧调用，1280×720
	// 立绘缓冲在单线程下是 compose 前的固定成本。行之间无依赖，结果与
	// 行序无关、逐字节确定。
	//
	// 并行门槛与分块：只有 ≥128k 像素（约 320×400）才值得付调度成本；
	// worker 数取 GOMAXPROCS 的上界 4，每块至少 2 行，避免逐行 channel
	// 往返。单核（GOMAXPROCS<=1）或表面不足时走串行，零额外分配。
	const minParallelPixels = 128 << 10
	workers := runtime.GOMAXPROCS(0)
	if workers > 4 {
		workers = 4
	}
	if workers > 1 && to.h >= 2 && to.w*to.h >= minParallelPixels {
		if workers > to.h {
			workers = to.h
		}
		rowsPer := (to.h + workers - 1) / workers
		if rowsPer < 2 {
			rowsPer = 2
		}
		var wg sync.WaitGroup
		for start := 0; start < to.h; start += rowsPer {
			end := start + rowsPer
			if end > to.h {
				end = to.h
			}
			wg.Add(1)
			go func(y0, y1 int) {
				defer wg.Done()
				for y := y0; y < y1; y++ {
					blendTransitionRow(from, to, out, y, fw, fh, k)
				}
			}(start, end)
		}
		wg.Wait()
		return out
	}
	for y := 0; y < to.h; y++ {
		blendTransitionRow(from, to, out, y, fw, fh, k)
	}
	return out
}

// blendTransitionRow 写 blendTransitionOp 的一行（见该函数注释的公式）。
func blendTransitionRow(from, to, out *rsSurface, y, fw, fh int, k int32) {
	var frow []byte
	if y < fh {
		frow = from.pix[y*fw*4 : (y+1)*fw*4]
	}
	trow := y * to.w * 4
	orow := y * out.w * 4
	// 越界行（frow == nil）且目标行 alpha 全 0 ⇒ 输出整行零，跳过逐像素
	// 混合。越界行来自 from 比 to 窄（es_Sprite 差分素材的常见形态）。
	if frow == nil && rsRowAlphaZero(to.pix[trow:trow+to.w*4]) {
		return
	}
	for x := 0; x < to.w; x++ {
		ti := trow + x*4
		var fr, fg, fb, fa byte
		if frow != nil && x < fw {
			fi := x * 4
			fr, fg, fb, fa = frow[fi], frow[fi+1], frow[fi+2], frow[fi+3]
		}
		tr, tg, tb, ta := to.pix[ti], to.pix[ti+1], to.pix[ti+2], to.pix[ti+3]
		wf := int32(fa) * (256 - k)
		wt := int32(ta) * k
		den := wf + wt
		oi := orow + x*4
		if den == 0 {
			out.pix[oi], out.pix[oi+1], out.pix[oi+2], out.pix[oi+3] = 0, 0, 0, 0
			continue
		}
		for c := 0; c < 3; c++ {
			fv := [3]byte{fr, fg, fb}[c]
			tv := [3]byte{tr, tg, tb}[c]
			num := int32(fv)*wf + int32(tv)*wt
			out.pix[oi+c] = byte(min32I32(int32((num+den/2)/den), 255))
		}
		out.pix[oi+3] = byte(min32I32(int32((den+128)>>8), 255))
	}
}

// rsRowAlphaZero 报告一行像素（stride=width*4）是否 alpha 全 0。
func rsRowAlphaZero(row []byte) bool {
	for i := 3; i < len(row); i += 4 {
		if row[i] != 0 {
			return false
		}
	}
	return true
}

// min32I32 取两整数较小者（避免引入 math 依赖，语义与 Go 1.21 builtin 相同）。
func min32I32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

// transitionIntoOp 执行带落点的 TRANSITION：两源 lerp 只写进 base 的求交矩形，
// 矩形外保留 base 旧像素（render.rs:713-728、imageop.rs:544-593）。
//
// 几何与合并族同源（FUN_0043b518）：写入区域由 **`from` 尺寸**决定
// （`transition_rect`，imageop.rs:669-686），`to` 越界按透明。
func transitionIntoOp(base, from, to *rsSurface, dx, dy int, blend int64) *rsSurface {
	dy64 := int64(dy)
	if !rsSurfaceValid(base) {
		return nil
	}
	if !rsSurfaceValid(from) {
		return base.clone()
	}
	out := base.clone()
	xStart, yStart, xEnd, yEnd, ux0, _ := transitionRect(out, from, int64(dx), int64(dy))
	if xStart >= xEnd || yStart >= yEnd {
		return out
	}
	k := int32(blend)
	if k < 0 {
		k = 0
	} else if k > 255 {
		k = 255
	}
	k++ // SET+1
	tw, th := 0, 0
	if rsSurfaceValid(to) {
		tw, th = to.w, to.h
	}
	fstride := from.w * 4
	ostride := out.w * 4
	for ty := yStart; ty < yEnd; ty++ {
		sy := ty - dy64 // 源 A 的行（= 目标行 − 落点）
		if sy < 0 {
			continue
		}
		frow := int(sy)*fstride + ux0*4
		for i := int64(0); i < xEnd-xStart; i++ {
			sx := int64(ux0) + int64(i)
			var tr, tg, tb, ta byte
			if tw > 0 && sx < int64(tw) && sy < int64(th) {
				ti := int(sy)*tw*4 + int(sx)*4
				tr, tg, tb, ta = to.pix[ti], to.pix[ti+1], to.pix[ti+2], to.pix[ti+3]
			}
			fi := frow + int(i)*4
			fr, fg, fb, fa := from.pix[fi], from.pix[fi+1], from.pix[fi+2], from.pix[fi+3]
			wf := int32(fa) * (256 - k)
			wt := int32(ta) * k
			den := wf + wt
			di := int(ty)*ostride + (int(xStart)+int(i))*4
			if den == 0 {
				out.pix[di], out.pix[di+1], out.pix[di+2], out.pix[di+3] = 0, 0, 0, 0
				continue
			}
			for c := 0; c < 3; c++ {
				fv := [3]byte{fr, fg, fb}[c]
				tv := [3]byte{tr, tg, tb}[c]
				num := int32(fv)*wf + int32(tv)*wt
				out.pix[di+c] = byte(min32I32(int32((num+den/2)/den), 255))
			}
			out.pix[di+3] = byte(min32I32(int32((den+128)>>8), 255))
		}
	}
	return out
}

// transition2IntoOp 执行 TRANSITION2：ID=源 A（from）、ID2=源 B（to）、
// ID3=遮罩（mask）、ID4=目标（base）；SET 进度、SET2 遮罩对比
// （render.rs:755-829、imageop.rs:596-666）。
//
// 端点：SET=0 → 逐字节拷贝源 A；SET>=255 → 逐字节拷贝源 B（imageop.rs:620-621）。
// 中间值：取遮罩的**蓝通道**（RGBA 索引 2，即 BGRA 内存序的 B）查 256 项权重表；
// w<2 直接取源 B，否则 `out[c] = B[c] − ((B[c]−A[c])·w >> 8)`（8 位回绕，
// 官方 FUN_0043c008，imageop.rs:713-725）。
//
// SET2=256 是硬阈值：遮罩 < SET 取源 B，其余取源 A；其余按 FUN_0043c110 的
// 整数式生成渐变表（imageop.rs:689-708）。
//
// 源 B/遮罩比源 A 窄时越界按零，且必须按**源坐标**判断，不能把 ux0 一段直接
// 切进行缓冲（那会读到下一行 —— imageop.rs:638-655 的专门注释）。
func transition2IntoOp(base, from, to, mask *rsSurface, dx, dy int, set, set2 int64) *rsSurface {
	if !rsSurfaceValid(base) {
		return nil
	}
	if !rsSurfaceValid(from) {
		return base.clone()
	}
	out := base.clone()
	xStart, yStart, xEnd, yEnd, ux0, _ := transitionRect(out, from, int64(dx), int64(dy))
	if xStart >= xEnd || yStart >= yEnd {
		return out
	}
	setC := set
	if setC < 0 {
		setC = 0
	} else if setC > 255 {
		setC = 255
	}
	copyFrom := setC == 0
	copyTo := setC >= 255
	table := rsTransition2WeightTable(256-int(setC), set2)
	tw, th := 0, 0
	mw, mh := 0, 0
	if rsSurfaceValid(to) {
		tw, th = to.w, to.h
	}
	if rsSurfaceValid(mask) {
		mw, mh = mask.w, mask.h
	}
	w := int(xEnd - xStart)
	fstride := from.w * 4
	ostride := out.w * 4
	for ty := yStart; ty < yEnd; ty++ {
		sy := ty - int64(dy)
		if sy < 0 {
			continue
		}
		syi := int(sy)
		frow := syi*fstride + ux0*4
		for i := 0; i < w; i++ {
			sx := int64(ux0) + int64(i)
			fi := frow + i*4
			ar, ag, ab, aa := from.pix[fi], from.pix[fi+1], from.pix[fi+2], from.pix[fi+3]
			var br, bg, bb, ba byte
			if tw > 0 && sx < int64(tw) && sy < int64(th) {
				ti := syi*tw*4 + int(sx)*4
				br, bg, bb, ba = to.pix[ti], to.pix[ti+1], to.pix[ti+2], to.pix[ti+3]
			}
			var or, og, ob, oa byte
			switch {
			case copyFrom:
				or, og, ob, oa = ar, ag, ab, aa
			case copyTo:
				or, og, ob, oa = br, bg, bb, ba
			default:
				var mb byte
				if mw > 0 && sx < int64(mw) && sy < int64(mh) {
					mi := syi*mw*4 + int(sx)*4
					mb = mask.pix[mi+2] // RGBA 蓝通道（= BGRA 内存序的 B）
				}
				wv := table[int(mb)]
				if wv < 2 {
					or, og, ob, oa = br, bg, bb, ba
				} else {
					or = byte(int32(br) - ((int32(br) - int32(ar)) * wv >> 8))
					og = byte(int32(bg) - ((int32(bg) - int32(ag)) * wv >> 8))
					ob = byte(int32(bb) - ((int32(bb) - int32(ab)) * wv >> 8))
					oa = byte(int32(ba) - ((int32(ba) - int32(aa)) * wv >> 8))
				}
			}
			di := int(ty)*ostride + (int(xStart)+i)*4
			out.pix[di], out.pix[di+1], out.pix[di+2], out.pix[di+3] = or, og, ob, oa
		}
	}
	return out
}

// rsTransition2WeightTable 复刻 FUN_0043c110（imageop.rs:689-708）：
// k = 256 − SET，值域 1..=256。SET2=256 走硬阈值分支。
func rsTransition2WeightTable(k int, set2 int64) [256]int32 {
	s2 := set2
	if s2 < 0 {
		s2 = 0
	} else if s2 > 256 {
		s2 = 256
	}
	var table [256]int32
	if s2 == 256 {
		set := 256 - k
		for j := 0; j < 256; j++ {
			if j < set {
				table[j] = 0
			} else {
				table[j] = 256
			}
		}
		return table
	}
	acc := int32(0)
	for j := 0; j < 256; j++ {
		// (acc>>1) + ((s2>>1)·k) + (s2·−128) + k，夹到 255 后再 +1。
		v := (acc >> 1) + ((int32(s2) >> 1) * int32(k)) + (int32(s2) * -128) + int32(k)
		if v > 255 {
			v = 255
		}
		table[j] = v + 1
		// Go 的 + 在 int32 上按模 2^32 回绕，与 Rust 的 wrapping_add 同义；
		// 这里数值量级很小，两种口径结果一致。
		acc += int32(s2)
	}
	return table
}

// ---------------------------------------------------------------------------
// 落点求交
// ---------------------------------------------------------------------------

// rsCompositeRect 是 MERGE/MERGE2/XOR/AND 的落点求交（imagefilters.rs:820-830）：
// 返回目标矩形 [xStart,xEnd)×[yStart,yEnd) 与上层起点 (ux0,uy0)。
func rsCompositeRect(lower, upper *rsSurface, dx, dy int) (xStart, yStart, xEnd, yEnd, ux0, uy0 int) {
	dxi, dyi := int64(dx), int64(dy)
	xStart = int(maxI64(dxi, 0))
	yStart = int(maxI64(dyi, 0))
	xEnd = int(minI64(dxi+int64(upper.w), int64(lower.w)))
	yEnd = int(minI64(dyi+int64(upper.h), int64(lower.h)))
	if xEnd < xStart {
		xEnd = xStart
	}
	if yEnd < yStart {
		yEnd = yStart
	}
	ux0 = int(xStart) - dx
	uy0 = int(yStart) - dy
	return
}

// transitionRect 复刻 imageop.rs:669-686 的 `transition_rect`：
// 求交矩形由 **`from` 尺寸**决定，返回 (xStart,yStart,xEnd,yEnd,ux0,uy0)。
func transitionRect(base, from *rsSurface, dx, dy int64) (int64, int64, int64, int64, int, int) {
	xStart := maxI64(dx, 0)
	yStart := maxI64(dy, 0)
	// saturating_add：落点可能接近 int32 边界，避免溢出翻负。
	xEnd := minI64(rsSaturatingAdd(dx, int64(from.w)), int64(base.w))
	yEnd := minI64(rsSaturatingAdd(dy, int64(from.h)), int64(base.h))
	if xEnd < xStart {
		xEnd = xStart
	}
	if yEnd < yStart {
		yEnd = yStart
	}
	return xStart, yStart, xEnd, yEnd, int(xStart - dx), int(yStart - dy)
}

func rsSaturatingAdd(a, b int64) int64 {
	s := a + b
	if s < a { // 溢出
		return int64(^uint64(0) >> 1) // MaxInt64
	}
	return s
}

func maxI64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func minI64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// OtherNameOr 返回 `ImageActionOther` 的动作名；非 Other 返回空串。
//
// 集成层需要按官方动作名分派（xor/and/mask_alpha/transition/transition2 与
// 全部氛围滤镜），而 `ImageAction.Name()` 对 Other 只返回固定前缀。
func (a ImageAction) OtherNameOr() string {
	if a.Kind == ImageActionOther {
		return a.OtherName
	}
	return ""
}

// OtherNameOr 是 ImageOp 上的同名便捷访问器（集成层手里是 ImageOp）。
func (op *ImageOp) OtherNameOr() string { return op.Action.OtherNameOr() }
