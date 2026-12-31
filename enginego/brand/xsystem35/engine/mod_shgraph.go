// ShGraph 模块：动画播放扩展（modules/ShGraph/ShGraph.c 的忠实移植）。
//
// 上游把动画数据分在多个 static 槽位数组里：
//
//	src[]    每个图案的源矩形、横竖张数与透明色；
//	s0[]     当前绘制目标坐标所在的变量；
//	s1[]     每段动画的起始图案槽、目标槽、剩余帧数与音效；
//	s2[]     目标偏移与总帧数；
//	add_p5[] 当前播放到第几帧的变量。
//
// PlayAnimeData 每一帧先把背景拷回，再逐槽位贴图、推进目标坐标、播放音效，
// 最后等待 interval 毫秒。与 C 的差别只在宿主层：贴图直接操作 gfx.Surface
// 的原始像素（等价于 SDL 的 color-key blit），等待用 VM 的 e.sleep，
// 区域刷新用 e.AGS.UpdateArea，把受影响部分同步到独立窗口纹理。
//
// 变量引用为什么不用 vmvar_t*：上游把指针缓存到 static 数组里，变量页被 DC
// 重建后指针就悬空了。这里存 VarRef + Valid（Valid 对应指针是否为 NULL），
// 每次访问重新解析，既保持 NULL 语义又不会引用失效的切片。
//
// 上游本身就是 TRACE_UNIMPLEMENTED 的函数（Init、GetSurfaceData、
// ChangeEquColor）只按原顺序消费参数，不臆造运算。
package engine

import (
	"kizuna/enginego/brand/xsystem35/gfx"
)

// shGraphSlot 对应上游 #define SLOT 40。
const shGraphSlot = 40

// shGraphAnimeSrc 对应 struct animsrc。
type shGraphAnimeSrc struct {
	x, y, w, h int
	uw, uh     int
	r, g, b    int
}

// shGraphVar 对应上游缓存的 vmvar_t*：Ref 是变量位置，Valid 表示非 NULL。
type shGraphVar struct {
	Ref   VarRef
	Valid bool
}

// shGraphS0 对应 struct _s0。
type shGraphSlot0 struct {
	dstP1, dstP2 shGraphVar
}

// shGraphS1 对应 struct _s1。
type shGraphSlot1 struct {
	addP2, addP3 int
	w            int
	addP4        int
	addP6        int
}

// shGraphS2 对应 struct _s2。
type shGraphSlot2 struct {
	dstP3, dstP4, dstP5, dstP6 int
	w1, w2                     int
}

// ShGraph 的 static 状态（全部带模块前缀，Reset 时清零）。
var (
	shGraphMapRect   gfx.Rect // アニメーション表示領域
	shGraphMapBack   gfx.Rect // 背景セーブ領域
	shGraphMapBackP5 int      // 背景転送先 X
	shGraphMapBackP6 int      // 背景転送先 Y

	shGraphSrc   [shGraphSlot]shGraphAnimeSrc
	shGraphS0    [shGraphSlot]shGraphSlot0
	shGraphS1    [shGraphSlot]shGraphSlot1
	shGraphS2    [shGraphSlot]shGraphSlot2
	shGraphAddP5 [shGraphSlot]shGraphVar
)

// shGraphReadVar 读取一个 getCaliVariable 形式的参数并保留变量位置。
// getCaliArray 消耗的字节与 getCaliVariable 完全相同（变量表达式 + OP_END）。
func (e *Engine) shGraphReadVar() shGraphVar {
	var ref VarRef
	ok := e.getCaliArray(&ref)
	return shGraphVar{Ref: ref, Valid: ok}
}

// shGraphVarAt 解析缓存变量偏移 delta 格后的指针（对应 C 的 *(var+delta)）。
func (e *Engine) shGraphVarAt(v shGraphVar, delta int) *VMVar {
	if !v.Valid {
		return nil
	}
	ref := v.Ref
	ref.Index += delta
	return e.vResolveRef(&ref)
}

// shGraphVarGet 读缓存变量的值；无效引用按 0（上游是空指针解引用）。
func (e *Engine) shGraphVarGet(v shGraphVar) int {
	if p := e.shGraphVarAt(v, 0); p != nil {
		return int(*p)
	}
	return 0
}

// shGraphVarGetAt 读缓存变量偏移 delta 格的值。
func (e *Engine) shGraphVarGetAt(v shGraphVar, delta int) int {
	if p := e.shGraphVarAt(v, delta); p != nil {
		return int(*p)
	}
	return 0
}

// shGraphMapColor 对应 SDL_MapSurfaceRGB：把 RGB 映射成画布的原始像素值。
//
//   - 8bpp：SDL 在调色板里找最接近的颜色；这里先找精确匹配，否则用平方距离最近项。
//   - 16bpp：RGB565。
//   - 24bpp：gfx 的存储约定是 0x00RRGGBB，与上游 PIX24 宏一致。
func (e *Engine) shGraphMapColor(dib *gfx.Surface, r, g, b int) uint32 {
	// SDL_MapSurfaceRGB 的参数是 Uint8，先截断。
	r &= 0xff
	g &= 0xff
	b &= 0xff
	switch dib.Depth {
	case 8:
		best := 0
		bestDist := 1 << 30
		for i := 0; i < 256; i++ {
			c := e.AGS.Pal[i]
			dr := int(c.R) - r
			dg := int(c.G) - g
			db := int(c.B) - b
			dist := dr*dr + dg*dg + db*db
			if dist == 0 {
				return uint32(i)
			}
			if dist < bestDist {
				bestDist = dist
				best = i
			}
		}
		return uint32(best)
	case 16:
		return uint32((r>>3)<<11 | (g>>2)<<5 | (b >> 3))
	default:
		return uint32(r<<16 | g<<8 | b)
	}
}

// shGraphCopySprite 对应 copy_sprite：同表面、带 color key 的矩形拷贝。
//
// SDL 的 color key blit 跳过等于 key 的像素。源和目标在同一表面且可能重叠，
// 因此按 memmove 的方向处理：先按行（目标在源下方就从最后一行往前），
// 同一行再按水平方向（目标在源右侧就从右往左），避免覆盖还没读取的源像素。
func (e *Engine) shGraphCopySprite(sx, sy, width, height, dx, dy, r, g, b int) {
	dib := e.AGS.DIB
	if dib == nil || width <= 0 || height <= 0 {
		return
	}
	key := e.shGraphMapColor(dib, r, g, b)

	// 裁剪到画布内（SDL blit 的 clip 语义）。
	x0, x1 := 0, width
	if sx < 0 {
		x0 = max(x0, -sx)
	}
	if dx < 0 {
		x0 = max(x0, -dx)
	}
	if sx+width > dib.Width {
		x1 = min(x1, dib.Width-sx)
	}
	if dx+width > dib.Width {
		x1 = min(x1, dib.Width-dx)
	}
	y0, y1 := 0, height
	if sy < 0 {
		y0 = max(y0, -sy)
	}
	if dy < 0 {
		y0 = max(y0, -dy)
	}
	if sy+height > dib.Height {
		y1 = min(y1, dib.Height-sy)
	}
	if dy+height > dib.Height {
		y1 = min(y1, dib.Height-dy)
	}
	if x0 >= x1 || y0 >= y1 {
		return
	}

	yStep := 1
	yStart, yEnd := y0, y1
	if dy > sy {
		// 目标在源下方：从最后一行往前拷。
		yStep = -1
		yStart, yEnd = y1-1, y0-1
	}
	for j := yStart; j != yEnd; j += yStep {
		srcBase := (sy+j)*dib.Width + sx
		dstBase := (dy+j)*dib.Width + dx
		if sy == dy && dx > sx {
			// 同一行且目标在右侧：从右往左拷。
			for i := x1 - 1; i >= x0; i-- {
				p := dib.Pix[srcBase+i]
				if p != key {
					dib.Pix[dstBase+i] = p
				}
			}
		} else {
			for i := x0; i < x1; i++ {
				p := dib.Pix[srcBase+i]
				if p != key {
					dib.Pix[dstBase+i] = p
				}
			}
		}
	}
}

// shGraphInit 对应 Init：只读取 ISurface 参数，上游未实现。
func (e *Engine) shGraphInit() {
	_ = e.getCaliValue()
}

// shGraphGetSurfaceData 对应 GetSurfaceData：上游未实现，只读取参数。
func (e *Engine) shGraphGetSurfaceData() {
	_ = e.getCaliValue()
}

// shGraphChangeEquColor 对应 ChangeEquColor：上游未实现，读完参数即返回。
func (e *Engine) shGraphChangeEquColor() {
	_ = e.getCaliValue()
	_ = e.getCaliValue()
	_ = e.getCaliValue()
	_ = e.getCaliValue()
	_ = e.shGraphReadVar()
	_ = e.shGraphReadVar()
	_ = e.getCaliValue()
}

// shGraphChangeNotColor 对应 ChangeNotColor：把区域内不等于 src 色的像素
// 全部改成 dst 色。src/dst 各占连续三个变量（r, g, b）。
func (e *Engine) shGraphChangeNotColor() {
	x0 := e.getCaliValue()
	y0 := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	src := e.shGraphReadVar()
	dst := e.shGraphReadVar()
	_ = e.getCaliValue() // ISurface，上游未使用

	e.AGS.CheckParam(&x0, &y0, &width, &height)

	dib := e.AGS.DIB
	if dib == nil || width <= 0 || height <= 0 {
		daiakujiCxHack = true
		return
	}
	// CheckParam 失败时上游会越界写；这里把范围再钳到画布内。
	if x0 < 0 || y0 < 0 || x0 >= dib.Width || y0 >= dib.Height {
		daiakujiCxHack = true
		return
	}
	if x0+width > dib.Width {
		width = dib.Width - x0
	}
	if y0+height > dib.Height {
		height = dib.Height - y0
	}

	pic24s := uint32(e.shGraphVarGetAt(src, 0)<<16 | e.shGraphVarGetAt(src, 1)<<8 | e.shGraphVarGetAt(src, 2))
	pic24d := uint32(e.shGraphVarGetAt(dst, 0)<<16 | e.shGraphVarGetAt(dst, 1)<<8 | e.shGraphVarGetAt(dst, 2))

	for y := 0; y < height; y++ {
		base := (y0+y)*dib.Width + x0
		row := dib.Pix[base : base+width]
		for x := range row {
			if row[x] != pic24s {
				row[x] = pic24d
			}
		}
	}
	// 后续的 CX 命令（FIGHT.ADV）需要精确计算。
	daiakujiCxHack = true
}

// shGraphResetAnimeData 对应 ResetAnimeData：no=0 清全部槽位，否则只清 no。
func (e *Engine) shGraphResetAnimeData() {
	no := e.getCaliValue()
	if no > 0 && no <= shGraphSlot {
		shGraphSrc[no-1] = shGraphAnimeSrc{}
		shGraphS0[no-1] = shGraphSlot0{}
		shGraphS2[no-1] = shGraphSlot2{}
	} else {
		shGraphSrc = [shGraphSlot]shGraphAnimeSrc{}
		shGraphS0 = [shGraphSlot]shGraphSlot0{}
		shGraphS2 = [shGraphSlot]shGraphSlot2{}
	}
	// 上游无论 no 是多少都清 s1 与 add_p5。
	shGraphS1 = [shGraphSlot]shGraphSlot1{}
	shGraphAddP5 = [shGraphSlot]shGraphVar{}
}

// shGraphSetAnimeSrc 对应 SetAnimeSrc：设定图案源区域、张数与透明色。
func (e *Engine) shGraphSetAnimeSrc() {
	no := e.getCaliValue()
	x0 := e.getCaliValue()
	y0 := e.getCaliValue()
	w := e.getCaliValue()
	h := e.getCaliValue()
	uw := e.getCaliValue()
	uh := e.getCaliValue()
	pal := e.shGraphReadVar()

	if no <= 0 || no > shGraphSlot {
		return
	}
	no--
	shGraphSrc[no] = shGraphAnimeSrc{
		x: x0, y: y0, w: w, h: h, uw: uw, uh: uh,
		r: e.shGraphVarGetAt(pal, 0),
		g: e.shGraphVarGetAt(pal, 1),
		b: e.shGraphVarGetAt(pal, 2),
	}
}

// shGraphSetAnimeDst 对应 SetAnimeDst：设定绘制目标变量与偏移。
func (e *Engine) shGraphSetAnimeDst() {
	no := e.getCaliValue()
	p1 := e.shGraphReadVar()
	p2 := e.shGraphReadVar()
	p3 := e.getCaliValue()
	p4 := e.getCaliValue()
	p5 := e.getCaliValue()
	p6 := e.getCaliValue()

	if no <= 0 || no > shGraphSlot {
		return
	}
	no--
	shGraphS0[no].dstP1 = p1
	shGraphS0[no].dstP2 = p2
	shGraphS2[no].dstP3 = p3
	shGraphS2[no].dstP4 = p4
	shGraphS2[no].dstP5 = p5
	shGraphS2[no].dstP6 = p6
	shGraphS2[no].w1 = 0
	shGraphS2[no].w2 = 0
}

// shGraphAddAnimeData 对应 AddAnimeData：把一段图案序列登记到空槽位。
func (e *Engine) shGraphAddAnimeData() {
	no := e.getCaliValue()
	p2 := e.getCaliValue()
	p3 := e.getCaliValue()
	p4 := e.getCaliValue()
	p5 := e.shGraphReadVar()
	p6 := e.getCaliValue()

	if no <= 0 || no > shGraphSlot {
		return
	}
	no--
	i := 0
	for ; i < shGraphSlot; i++ {
		if shGraphS1[i].addP4 == 0 && shGraphS1[i].addP6 == 0 {
			break
		}
	}
	if i == shGraphSlot {
		return
	}
	shGraphS1[i].w = shGraphS2[no].w1
	shGraphS2[no].w1 += p4
	if p4 != 0 {
		shGraphS2[no].w2 = i
	}
	shGraphS1[i].addP2 = p2 - 1
	shGraphS1[i].addP3 = p3 - 1
	shGraphS1[i].addP4 = p4
	shGraphS1[i].addP6 = p6
	shGraphAddP5[i] = p5
}

// shGraphAddAnimeRemain 对应 AddAnimeRemain：把较短动画的帧数补齐到最长者。
func (e *Engine) shGraphAddAnimeRemain() {
	no := e.getCaliValue()
	_max := 0
	for i := 0; i < shGraphSlot; i++ {
		_max = max(_max, shGraphS2[i].w1)
	}
	if no <= 0 || no > shGraphSlot {
		return
	}
	no--
	if shGraphS2[no].w1 < _max {
		i := shGraphS2[no].w2
		if i >= 0 && i < shGraphSlot {
			shGraphS1[i].addP4 += _max - shGraphS2[no].w1
		}
		shGraphS2[no].w1 = _max
	}
}

// shGraphSetAnimeRect 对应 SetAnimeRect：设定动画显示区域。
func (e *Engine) shGraphSetAnimeRect() {
	x := e.getCaliValue()
	y := e.getCaliValue()
	w := e.getCaliValue()
	h := e.getCaliValue()
	shGraphMapRect = gfx.Rect{X: x, Y: y, W: w, H: h}
}

// shGraphSetAnimeBack 对应 SetAnimeBack：设定背景保存区域与转送目标。
func (e *Engine) shGraphSetAnimeBack() {
	sx := e.getCaliValue()
	sy := e.getCaliValue()
	w := e.getCaliValue()
	h := e.getCaliValue()
	p5 := e.getCaliValue()
	p6 := e.getCaliValue()
	shGraphMapBack = gfx.Rect{X: sx, Y: sy, W: w, H: h}
	shGraphMapBackP5 = p5
	shGraphMapBackP6 = p6
}

// shGraphDstStep 对应目标坐标推进：
// dst += delta; if (dst >= 10000) dst = 0（uint16 截断后比较）。
func (e *Engine) shGraphDstStep(v shGraphVar, delta int) {
	p := e.shGraphVarAt(v, 0)
	if p == nil {
		return
	}
	*p = VMVar(int(*p) + delta)
	if *p >= 10000 {
		*p = 0
	}
}

// shGraphAddP5Step 对应帧计数推进与回绕：(*add_p5)++；
// 达到 uw*uh 时归零。
func (e *Engine) shGraphAddP5Step(i, total int) {
	p := e.shGraphVarAt(shGraphAddP5[i], 0)
	if p == nil {
		return
	}
	*p = VMVar(int(*p) + 1)
	if total > 0 && int(*p) >= total {
		*p = 0
	}
}

// shGraphPlayAnimeData 对应 PlayAnimeData：按帧播放动画。
// p1 是最大播放帧数（0 表示按已登记的最长动画），p2 是 10ms 单位的间隔。
func (e *Engine) shGraphPlayAnimeData() {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue()
	_ = e.getCaliValue() // ISurface
	_ = e.getCaliValue() // ISys3xDIB
	_ = e.getCaliValue() // ITimer
	_ = e.getCaliValue() // IWinMsg

	interval := p2 * 10

	if p1 == 0 {
		for i := 0; i < shGraphSlot; i++ {
			p1 = max(p1, shGraphS2[i].w1)
		}
	}
	if p1 == 0 {
		return
	}

	for loop := 0; loop < p1; loop++ {
		cnt := e.nowMS
		isBackcopied := false

		for i := 0; i < shGraphSlot; i++ {
			srcno := shGraphS1[i].addP2
			dstno := shGraphS1[i].addP3
			wavno := shGraphS1[i].addP6

			if loop < shGraphS1[i].w {
				continue
			}

			if shGraphS1[i].addP4 != 0 {
				if !isBackcopied {
					isBackcopied = true
					e.AGS.CopyArea(shGraphMapBack.X, shGraphMapBack.Y, shGraphMapBack.W, shGraphMapBack.H,
						shGraphMapBackP5, shGraphMapBackP6)
				}

				if wavno != 0 {
					if e.Music != nil {
						if wavno > 255 {
							// mus_pcm_stop(msec)：主 PCM 通道淡出。
							e.Music.PCMStop(wavno % 255)
						}
						e.Music.WavPlay(wavno%256, 1)
					}
					shGraphS1[i].addP6 = 0
				}

				if srcno < 0 || srcno >= shGraphSlot || dstno < 0 || dstno >= shGraphSlot {
					continue
				}
				sa := &shGraphSrc[srcno]
				if sa.uw <= 0 || sa.uh <= 0 {
					// 上游此处会做 % 0；跳过这张无效图案。
					continue
				}
				pos := e.shGraphVarGet(shGraphAddP5[i])
				sx := sa.x + (pos%sa.uw)*sa.w
				sy := sa.y + (pos/sa.uw)*sa.h

				dx := e.shGraphVarGet(shGraphS0[dstno].dstP1) + shGraphS2[dstno].dstP3 - 10000
				dy := e.shGraphVarGet(shGraphS0[dstno].dstP2) + shGraphS2[dstno].dstP4 - 10000
				if dx > 10000 {
					dx = 0
				}
				if dy > 10000 {
					dy = 0
				}

				e.shGraphCopySprite(sx, sy, sa.w, sa.h,
					shGraphMapRect.X+dx, shGraphMapRect.Y+dy, sa.r, sa.g, sa.b)

				e.shGraphDstStep(shGraphS0[dstno].dstP1, shGraphS2[dstno].dstP5-10000)
				e.shGraphDstStep(shGraphS0[dstno].dstP2, shGraphS2[dstno].dstP6-10000)

				e.shGraphAddP5Step(i, sa.uw*sa.uh)
				shGraphS1[i].addP4--
			} else {
				if wavno == 0 {
					continue
				}
				shGraphS1[i].addP6 = 0
				if e.Music != nil {
					if wavno > 255 {
						e.Music.WavStop(wavno % 256)
					}
					e.Music.WavPlay(wavno%256, 1)
				}
			}
		}

		if isBackcopied && !shGraphMapRect.Empty() {
			e.AGS.UpdateArea(shGraphMapRect.X, shGraphMapRect.Y, shGraphMapRect.W, shGraphMapRect.H)
		}

		now := e.nowMS
		if now-cnt < int64(interval) {
			e.sleep(interval - int(now-cnt))
		}
	}
}

// shGraphModuleReset 清空模块 static 状态（引擎重启时由 s39ainReset 调用）。
func (e *Engine) shGraphModuleReset() {
	shGraphMapRect = gfx.Rect{}
	shGraphMapBack = gfx.Rect{}
	shGraphMapBackP5 = 0
	shGraphMapBackP6 = 0
	shGraphSrc = [shGraphSlot]shGraphAnimeSrc{}
	shGraphS0 = [shGraphSlot]shGraphSlot0{}
	shGraphS1 = [shGraphSlot]shGraphSlot1{}
	shGraphS2 = [shGraphSlot]shGraphSlot2{}
	shGraphAddP5 = [shGraphSlot]shGraphVar{}
}

func init() {
	registerModule(Module{
		Name: "ShGraph",
		Funcs: []ModuleFunc{
			{Name: "AddAnimeData", Entry: (*Engine).shGraphAddAnimeData},
			{Name: "AddAnimeRemain", Entry: (*Engine).shGraphAddAnimeRemain},
			{Name: "ChangeEquColor", Entry: (*Engine).shGraphChangeEquColor},
			{Name: "ChangeNotColor", Entry: (*Engine).shGraphChangeNotColor},
			{Name: "GetSurfaceData", Entry: (*Engine).shGraphGetSurfaceData},
			{Name: "Init", Entry: (*Engine).shGraphInit},
			{Name: "PlayAnimeData", Entry: (*Engine).shGraphPlayAnimeData},
			{Name: "ResetAnimeData", Entry: (*Engine).shGraphResetAnimeData},
			{Name: "SetAnimeBack", Entry: (*Engine).shGraphSetAnimeBack},
			{Name: "SetAnimeDst", Entry: (*Engine).shGraphSetAnimeDst},
			{Name: "SetAnimeRect", Entry: (*Engine).shGraphSetAnimeRect},
			{Name: "SetAnimeSrc", Entry: (*Engine).shGraphSetAnimeSrc},
		},
		Reset: (*Engine).shGraphModuleReset,
	})
}
