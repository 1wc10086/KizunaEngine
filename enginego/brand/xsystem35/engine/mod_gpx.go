// mod_gpx.go 是 Gpx 模块（上游 modules/Gpx/Gpx.c）的移植。
//
// 实现范围：
//   - surface 编号表（suf[MAX_SURFACE]）与“最近释放编号优先复用”的策略；
//   - 上游 ModuleFunc 表里的全部 52 个函数：有实际绘制逻辑的调用
//     mod_gpx_graph.go 里的 gpx 图形函数，上游本来就是空实现的函数仍然
//     按原顺序读完全部 cali 参数（否则剧本流会错位）；
//   - 模块注册（名字与 .ain 里的字符串逐字一致）与 Reset。
//
// 与 mod_gpx_graph.go 的边界：本文件只做参数读取、surface 编号解析和状态
// 维护；所有像素运算在 mod_gpx_graph.go。
//
// 表面槽与主画布都隶属于当前 Engine，切换游戏或打开第二个会话时互不影响。
//
// 本文件是 xsystem35（GPL-2.0-or-later）的移植，同样按 GPL-2.0-or-later 分发。

package engine

import "kizuna/enginego/brand/xsystem35/gfx"

// gpxMaxSurface 对应 Gpx.c 的 MAX_SURFACE。
const gpxMaxSurface = 256

// Gpx 的 0 号 surface 始终指向当前主画布，其余槽位随 VM 释放。
type gpxState struct {
	next int
	surfaces [gpxMaxSurface]*gfx.Surface
}

// gpxFindNullSurface 对应 find_null_surface：找一个空槽，没有就致命错误。
func (e *Engine) gpxFindNullSurface() int {
	// 上游直接读 suf[pre_freesurfno]；pre_freesurfno 由代码维护在 0..255，
	// 这里保留同样的“先看上次释放的槽”的顺序。
	if e.gpx.next >= 1 && e.gpx.next < gpxMaxSurface && e.gpx.surfaces[e.gpx.next] == nil {
		return e.gpx.next
	}
	for i := 1; i < gpxMaxSurface; i++ {
		if e.gpx.surfaces[i] == nil {
			return i
		}
	}
	e.fatal("no free surface")
	return 0
}

// gpxSfFreeOne 对应 sf_free_one：释放一个非 0 号 surface。
func (e *Engine) gpxSfFreeOne(no int) {
	if no <= 0 || no >= gpxMaxSurface || e.gpx.surfaces[no] == nil {
		return
	}
	gpxSfFree(e.gpx.surfaces[no])
	e.gpx.surfaces[no] = nil
	e.gpx.next = no
}

// gpxSfFreeAll 对应 sf_free_all：释放全部私有 surface（0 号槽不动）。
func (e *Engine) gpxSfFreeAll() {
	for i := 1; i < gpxMaxSurface; i++ {
		gpxSfFree(e.gpx.surfaces[i])
		e.gpx.surfaces[i] = nil
	}
	e.gpx.next = 1
}

// gpxSfGet 对应 sf_get：0 号是主画布，其余查编号表。
// 上游不检查编号范围（越界是未定义行为），这里给出告警并返回 nil。
func (e *Engine) gpxSfGet(no int) *gfx.Surface {
	if no == 0 {
		return e.AGS.DIB
	}
	if no < 0 || no >= gpxMaxSurface {
		e.logWarning("Gpx: invalid surface number %d", no)
		return nil
	}
	return e.gpx.surfaces[no]
}

// gpxLoadCGMain 对应 load_cg_main：载入 CG 到新 surface，返回编号（失败 0）。
func gpxLoadCGMain(e *Engine, no int) int {
	s := gpxSfLoadCGNo(e, no)
	if s == nil {
		e.logWarning("load fail(cg==NULL,no=%d)", no)
		return 0
	}
	sno := e.gpxFindNullSurface()
	e.gpx.surfaces[sno] = s
	return sno
}

// gpxStoreSurface 对应 Gpx.Create 系列里的“失败写 0，成功写编号并存表”。
// var 为 nil（变量引用越界）时告警并丢弃新 surface，避免泄漏一个不可达的槽。
func (e *Engine) gpxStoreSurface(s *gfx.Surface, v *VMVar) {
	if s == nil {
		if v != nil {
			*v = 0
		}
		return
	}
	if v == nil {
		e.logWarning("Gpx: invalid variable reference")
		return
	}
	no := e.gpxFindNullSurface()
	*v = VMVar(no)
	e.gpx.surfaces[no] = s
}

// gpxSkipCali 顺序丢弃 n 个 cali 表达式。
// 用于上游未实现的函数：参数仍必须全部读出，否则剧本流的读取位置会错位。
func (e *Engine) gpxSkipCali(n int) {
	for i := 0; i < n; i++ {
		e.getCaliValue()
	}
}

// ---------------------------------------------------------------------------
// 初始化 / surface 管理
// ---------------------------------------------------------------------------

// gpxInit 对应 Gpx.Init。
func (e *Engine) gpxInit() {
	_ = e.getCaliValue() // ISys3x：模块版本号，上游只打 TRACE
	e.gpx.surfaces[0] = nil
	gpxGrInit()
	// surface0 を pre_freesurfno として返さないように。
	e.gpx.next = 1
}

// gpxReset 对应 Gpx_reset：模块 Reset 回调。
func (e *Engine) gpxReset() {
	e.gpxSfFreeAll()
}

// gpxCreate 对应 Gpx.Create：新建“像素 + alpha”的 surface。
func (e *Engine) gpxCreate() {
	v := e.getCaliVariable()
	width := e.getCaliValue()
	height := e.getCaliValue()
	_ = e.getCaliValue() // bpp：上游忽略（只支持 24bpp）
	e.gpxStoreSurface(gpxSfCreateSurface(width, height), v)
}

// gpxCreatePixelOnly 对应 Gpx.CreatePixelOnly：只有像素面。
func (e *Engine) gpxCreatePixelOnly() {
	v := e.getCaliVariable()
	width := e.getCaliValue()
	height := e.getCaliValue()
	_ = e.getCaliValue() // bpp：上游忽略
	e.gpxStoreSurface(gpxSfCreatePixel(width, height), v)
}

// gpxCreateAMapOnly 对应 Gpx.CreateAMapOnly：只有 alpha 平面。
func (e *Engine) gpxCreateAMapOnly() {
	v := e.getCaliVariable()
	width := e.getCaliValue()
	height := e.getCaliValue()
	e.gpxStoreSurface(gpxSfCreateAlpha(width, height), v)
}

// gpxIsSurface 对应 Gpx.IsSurface。
func (e *Engine) gpxIsSurface() {
	p1 := e.getCaliValue()
	v := e.getCaliVariable()
	if v == nil {
		return
	}
	*v = boolVar(e.gpxSfGet(p1) != nil)
}

// gpxIsPixel 对应 Gpx.IsPixel：surface 是否有像素面。
func (e *Engine) gpxIsPixel() {
	p1 := e.getCaliValue()
	v := e.getCaliVariable()
	if v == nil {
		return
	}
	s := e.gpxSfGet(p1)
	*v = boolVar(s != nil && s.Pix != nil)
}

// gpxIsAlpha 对应 Gpx.IsAlpha：surface 是否有 alpha 平面。
func (e *Engine) gpxIsAlpha() {
	p1 := e.getCaliValue()
	v := e.getCaliVariable()
	if v == nil {
		return
	}
	s := e.gpxSfGet(p1)
	*v = boolVar(s != nil && s.Alpha != nil)
}

// gpxGetWidth 对应 Gpx.GetWidth。
func (e *Engine) gpxGetWidth() {
	p1 := e.getCaliValue()
	v := e.getCaliVariable()
	if v == nil {
		return
	}
	s := e.gpxSfGet(p1)
	if s == nil {
		*v = 0
	} else {
		*v = VMVar(s.Width)
	}
}

// gpxGetHeight 对应 Gpx.GetHeight。
func (e *Engine) gpxGetHeight() {
	p1 := e.getCaliValue()
	v := e.getCaliVariable()
	if v == nil {
		return
	}
	s := e.gpxSfGet(p1)
	if s == nil {
		*v = 0
	} else {
		*v = VMVar(s.Height)
	}
}

// gpxGetCreatedSurface 对应 Gpx.GetCreatedSurface：上游只读变量并打
// TRACE_UNIMPLEMENTED，没有任何行为（注释写着 “not used ?”）。
func (e *Engine) gpxGetCreatedSurface() {
	_ = e.getCaliVariable()
}

// gpxLoadCG 对应 Gpx.LoadCG：p1 是 1 起的 CG 编号。
func (e *Engine) gpxLoadCG() {
	v := e.getCaliVariable()
	p1 := e.getCaliValue()
	no := gpxLoadCGMain(e, p1-1)
	if v != nil {
		*v = VMVar(no)
	}
}

// gpxGetCGPosX 对应 Gpx.GetCGPosX：上游未实现。
func (e *Engine) gpxGetCGPosX() {
	_ = e.getCaliVariable()
	_ = e.getCaliValue()
}

// gpxGetCGPosY 对应 Gpx.GetCGPosY：上游未实现。
func (e *Engine) gpxGetCGPosY() {
	_ = e.getCaliVariable()
	_ = e.getCaliValue()
}

// gpxFree 对应 Gpx.Free：0 号（主画布）不可释放。
func (e *Engine) gpxFree() {
	p1 := e.getCaliValue()
	if p1 != 0 {
		e.gpxSfFreeOne(p1)
	}
}

// gpxFreeAll 对应 Gpx.FreeAll。
func (e *Engine) gpxFreeAll() {
	e.gpxSfFreeAll()
}

// ---------------------------------------------------------------------------
// 拷贝 / 混合
// ---------------------------------------------------------------------------

// gpxCopy 对应 Gpx.Copy：surface 间普通拷贝。
func (e *Engine) gpxCopy() {
	ds := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	ss := e.getCaliValue()
	sx := e.getCaliValue()
	sy := e.getCaliValue()
	sw := e.getCaliValue()
	sh := e.getCaliValue()
	e.gpxGrCopy(e.gpxSfGet(ds), dx, dy, e.gpxSfGet(ss), sx, sy, sw, sh)
}

// gpxCopyBright 对应 Gpx.CopyBright：带亮度的拷贝。
func (e *Engine) gpxCopyBright() {
	ds := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	ss := e.getCaliValue()
	sx := e.getCaliValue()
	sy := e.getCaliValue()
	w := e.getCaliValue()
	h := e.getCaliValue()
	lv := e.getCaliValue()
	e.gpxGrCopyBright(e.gpxSfGet(ds), dx, dy, e.gpxSfGet(ss), sx, sy, w, h, lv)
}

// gpxCopyAMap 对应 Gpx.CopyAMap：alpha 平面区域拷贝。
func (e *Engine) gpxCopyAMap() {
	da := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	sa := e.getCaliValue()
	sx := e.getCaliValue()
	sy := e.getCaliValue()
	sw := e.getCaliValue()
	sh := e.getCaliValue()
	gpxGrCopyAlphaMap(e.gpxSfGet(da), dx, dy, e.gpxSfGet(sa), sx, sy, sw, sh)
}

// gpxBlend 对应 Gpx.Blend：按 lv 混合。
func (e *Engine) gpxBlend() {
	ds := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	ss := e.getCaliValue()
	sx := e.getCaliValue()
	sy := e.getCaliValue()
	w := e.getCaliValue()
	h := e.getCaliValue()
	lv := e.getCaliValue()
	e.gpxGrBlend(e.gpxSfGet(ds), dx, dy, e.gpxSfGet(ss), sx, sy, w, h, lv)
}

// gpxBlendSrcBright 对应 Gpx.BlendSrcBright：上游未实现（graph.c 对应函数为空）。
func (e *Engine) gpxBlendSrcBright() { e.gpxSkipCali(10) }

// gpxBlendAddSatur 对应 Gpx.BlendAddSatur：上游未实现。
func (e *Engine) gpxBlendAddSatur() { e.gpxSkipCali(8) }

// gpxBlendAMap 对应 Gpx.BlendAMap：用源 alpha 平面混合。
func (e *Engine) gpxBlendAMap() {
	ds := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	ss := e.getCaliValue()
	sx := e.getCaliValue()
	sy := e.getCaliValue()
	sw := e.getCaliValue()
	sh := e.getCaliValue()
	e.gpxGrBlendAlphaMap(e.gpxSfGet(ds), dx, dy, e.gpxSfGet(ss), sx, sy, sw, sh)
}

// gpxBlendAMapSrcOnly 对应 Gpx.BlendAMapSrcOnly：上游未实现。
func (e *Engine) gpxBlendAMapSrcOnly() { e.gpxSkipCali(8) }

// gpxBlendAMapColor 对应 Gpx.BlendAMapColor：上游未实现。
func (e *Engine) gpxBlendAMapColor() { e.gpxSkipCali(11) }

// gpxBlendAMapColorAlpha 对应 Gpx.BlendAMapColorAlpha：上游未实现。
func (e *Engine) gpxBlendAMapColorAlpha() { e.gpxSkipCali(12) }

// gpxBlendAMapAlpha 对应 Gpx.BlendAMapAlpha：上游未实现。
func (e *Engine) gpxBlendAMapAlpha() { e.gpxSkipCali(9) }

// gpxBlendAMapBright 对应 Gpx.BlendAMapBright：上游未实现。
func (e *Engine) gpxBlendAMapBright() { e.gpxSkipCali(9) }

// gpxBlendAMapAlphaSrcBright 对应 Gpx.BlendAMapAlphaSrcBright：上游未实现。
func (e *Engine) gpxBlendAMapAlphaSrcBright() { e.gpxSkipCali(10) }

// gpxBlendUseAMapColor 对应 Gpx.BlendUseAMapColor：上游未实现。
func (e *Engine) gpxBlendUseAMapColor() { e.gpxSkipCali(12) }

// gpxBlendScreen 对应 Gpx.BlendScreen：上游未实现。
func (e *Engine) gpxBlendScreen() { e.gpxSkipCali(8) }

// gpxBlendMultiply 对应 Gpx.BlendMultiply：上游未实现。
func (e *Engine) gpxBlendMultiply() { e.gpxSkipCali(8) }

// gpxBlendScreenAlpha 对应 Gpx.BlendScreenAlpha：上游未实现。
func (e *Engine) gpxBlendScreenAlpha() { e.gpxSkipCali(9) }

// ---------------------------------------------------------------------------
// 填充
// ---------------------------------------------------------------------------

// gpxFill 对应 Gpx.Fill：RGB 矩形填充。
func (e *Engine) gpxFill() {
	ds := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	dw := e.getCaliValue()
	dh := e.getCaliValue()
	r := e.getCaliValue()
	g := e.getCaliValue()
	b := e.getCaliValue()
	e.gpxGrFill(e.gpxSfGet(ds), dx, dy, dw, dh, r, g, b)
}

// gpxFillAlphaColor 对应 Gpx.FillAlphaColor：带不透明度的颜色填充。
func (e *Engine) gpxFillAlphaColor() {
	ds := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	dw := e.getCaliValue()
	dh := e.getCaliValue()
	r := e.getCaliValue()
	g := e.getCaliValue()
	b := e.getCaliValue()
	lv := e.getCaliValue()
	e.gpxGrFillAlphaColor(e.gpxSfGet(ds), dx, dy, dw, dh, r, g, b, lv)
}

// gpxFillAMap 对应 Gpx.FillAMap：alpha 平面矩形填充。
func (e *Engine) gpxFillAMap() {
	ds := e.getCaliValue()
	x := e.getCaliValue()
	y := e.getCaliValue()
	w := e.getCaliValue()
	h := e.getCaliValue()
	lv := e.getCaliValue()
	gpxGrFillAlphaMap(e.gpxSfGet(ds), x, y, w, h, lv)
}

// gpxFillAMapOverBorder 对应 Gpx.FillAMapOverBorder：
// alpha >= 阈值的像素改成指定值。
func (e *Engine) gpxFillAMapOverBorder() {
	ds := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	dw := e.getCaliValue()
	dh := e.getCaliValue()
	s := e.getCaliValue()
	d := e.getCaliValue()
	gpxGrFillAlphaOverBorder(e.gpxSfGet(ds), dx, dy, dw, dh, s, d)
}

// gpxFillAMapUnderBorder 对应 Gpx.FillAMapUnderBorder：上游未实现。
func (e *Engine) gpxFillAMapUnderBorder() { e.gpxSkipCali(7) }

// ---------------------------------------------------------------------------
// 其它
// ---------------------------------------------------------------------------

// gpxSaturDP_DPxSA 对应 Gpx.SaturDP_DPxSA：上游未实现。
func (e *Engine) gpxSaturDP_DPxSA() { e.gpxSkipCali(8) }

// gpxScreenDA_DAxSA 对应 Gpx.ScreenDA_DAxSA：上游未实现。
func (e *Engine) gpxScreenDA_DAxSA() { e.gpxSkipCali(8) }

// gpxAddDA_DAxSA 对应 Gpx.AddDA_DAxSA：上游未实现。
func (e *Engine) gpxAddDA_DAxSA() { e.gpxSkipCali(8) }

// gpxSpriteCopyAMap 对应 Gpx.SpriteCopyAMap：跳过等于 cl 的 alpha 值。
func (e *Engine) gpxSpriteCopyAMap() {
	da := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	sa := e.getCaliValue()
	sx := e.getCaliValue()
	sy := e.getCaliValue()
	sw := e.getCaliValue()
	sh := e.getCaliValue()
	cl := e.getCaliValue()
	gpxGrCopyAlphaMapSprite(e.gpxSfGet(da), dx, dy, e.gpxSfGet(sa), sx, sy, sw, sh, cl)
}

// gpxBrightDestOnly 对应 Gpx.BrightDestOnly：
// 宏 gr_bright_dst_only(dst,dx,dy,w,h,lv) = gr_copy_bright(dst,dx,dy,dst,dx,dy,w,h,lv)。
func (e *Engine) gpxBrightDestOnly() {
	ds := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	dw := e.getCaliValue()
	dh := e.getCaliValue()
	r := e.getCaliValue()
	dst := e.gpxSfGet(ds)
	e.gpxGrCopyBright(dst, dx, dy, dst, dx, dy, dw, dh, r)
}

// gpxCopyTextureWrap 对应 Gpx.CopyTextureWrap：上游未实现。
func (e *Engine) gpxCopyTextureWrap() { e.gpxSkipCali(12) }

// gpxCopyTextureWrapAlpha 对应 Gpx.CopyTextureWrapAlpha：上游未实现。
func (e *Engine) gpxCopyTextureWrapAlpha() { e.gpxSkipCali(13) }

// gpxCopyStretch 对应 Gpx.CopyStretch：缩放拷贝。
func (e *Engine) gpxCopyStretch() {
	ds := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	dw := e.getCaliValue()
	dh := e.getCaliValue()
	ss := e.getCaliValue()
	sx := e.getCaliValue()
	sy := e.getCaliValue()
	sw := e.getCaliValue()
	sh := e.getCaliValue()
	e.gpxGrCopyStretch(e.gpxSfGet(ds), dx, dy, dw, dh, e.gpxSfGet(ss), sx, sy, sw, sh)
}

// gpxCopyStretchBlend 对应 Gpx.CopyStretchBlend：上游未实现。
func (e *Engine) gpxCopyStretchBlend() { e.gpxSkipCali(11) }

// gpxCopyStretchBlendAMap 对应 Gpx.CopyStretchBlendAMap：缩放 + alpha 混合。
func (e *Engine) gpxCopyStretchBlendAMap() {
	ds := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	dw := e.getCaliValue()
	dh := e.getCaliValue()
	ss := e.getCaliValue()
	sx := e.getCaliValue()
	sy := e.getCaliValue()
	sw := e.getCaliValue()
	sh := e.getCaliValue()
	e.gpxGrCopyStretchBlendAlphaMap(e.gpxSfGet(ds), dx, dy, dw, dh, e.gpxSfGet(ss), sx, sy, sw, sh)
}

// gpxStretchBlendScreen2x2 对应 Gpx.StretchBlendScreen2x2：上游未实现。
func (e *Engine) gpxStretchBlendScreen2x2() { e.gpxSkipCali(8) }

// gpxStretchBlendScreen2x2WDS 对应 Gpx.StretchBlendScreen2x2WDS。
func (e *Engine) gpxStretchBlendScreen2x2WDS() {
	ds := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	ss1 := e.getCaliValue()
	sx1 := e.getCaliValue()
	sy1 := e.getCaliValue()
	ss2 := e.getCaliValue()
	sx2 := e.getCaliValue()
	sy2 := e.getCaliValue()
	sw := e.getCaliValue()
	sh := e.getCaliValue()
	e.gpxGrBlendAlphaWDSStretch2x2(
		e.gpxSfGet(ss1), sx1, sy1,
		e.gpxSfGet(ss2), sx2, sy2,
		sw, sh, e.gpxSfGet(ds), dx, dy)
}

// gpxBlendScreenWDS 对应 Gpx.BlendScreenWDS。
func (e *Engine) gpxBlendScreenWDS() {
	ds := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	ss1 := e.getCaliValue()
	sx1 := e.getCaliValue()
	sy1 := e.getCaliValue()
	ss2 := e.getCaliValue()
	sx2 := e.getCaliValue()
	sy2 := e.getCaliValue()
	sw := e.getCaliValue()
	sh := e.getCaliValue()
	e.gpxGrBlendAlphaWDS(
		e.gpxSfGet(ss1), sx1, sy1,
		e.gpxSfGet(ss2), sx2, sy2,
		sw, sh, e.gpxSfGet(ds), dx, dy)
}

// gpxEffectCopy 对应 Gpx.EffectCopy：带时间推进的效果切换。
func (e *Engine) gpxEffectCopy() {
	no := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	ss1 := e.getCaliValue()
	sx1 := e.getCaliValue()
	sy1 := e.getCaliValue()
	ss2 := e.getCaliValue()
	sx2 := e.getCaliValue()
	sy2 := e.getCaliValue()
	sw := e.getCaliValue()
	sh := e.getCaliValue()
	tm := e.getCaliValue()
	v := e.getCaliVariable()
	e.gpxEffect(no, dx, dy,
		e.gpxSfGet(ss1), sx1, sy1,
		e.gpxSfGet(ss2), sx2, sy2,
		sw, sh, tm, v)
}

// gpxSetClickCancelFlag 对应 Gpx.SetClickCancelFlag：上游未实现。
func (e *Engine) gpxSetClickCancelFlag() { e.gpxSkipCali(1) }

// ---------------------------------------------------------------------------
// 模块注册
// ---------------------------------------------------------------------------

// init 注册 Gpx 模块。函数名必须与 .ain 里的字符串逐字一致（大小写敏感），
// 顺序与上游 functions[] 表相同，方便与 Gpx.c 对照。
func init() {
	registerModule(Module{
		Name: "Gpx",
		Funcs: []ModuleFunc{
			{Name: "AddDA_DAxSA", Entry: (*Engine).gpxAddDA_DAxSA},
			{Name: "Blend", Entry: (*Engine).gpxBlend},
			{Name: "BlendAMap", Entry: (*Engine).gpxBlendAMap},
			{Name: "BlendAMapAlpha", Entry: (*Engine).gpxBlendAMapAlpha},
			{Name: "BlendAMapAlphaSrcBright", Entry: (*Engine).gpxBlendAMapAlphaSrcBright},
			{Name: "BlendAMapBright", Entry: (*Engine).gpxBlendAMapBright},
			{Name: "BlendAMapColor", Entry: (*Engine).gpxBlendAMapColor},
			{Name: "BlendAMapColorAlpha", Entry: (*Engine).gpxBlendAMapColorAlpha},
			{Name: "BlendAMapSrcOnly", Entry: (*Engine).gpxBlendAMapSrcOnly},
			{Name: "BlendAddSatur", Entry: (*Engine).gpxBlendAddSatur},
			{Name: "BlendMultiply", Entry: (*Engine).gpxBlendMultiply},
			{Name: "BlendScreen", Entry: (*Engine).gpxBlendScreen},
			{Name: "BlendScreenAlpha", Entry: (*Engine).gpxBlendScreenAlpha},
			{Name: "BlendScreenWDS", Entry: (*Engine).gpxBlendScreenWDS},
			{Name: "BlendSrcBright", Entry: (*Engine).gpxBlendSrcBright},
			{Name: "BlendUseAMapColor", Entry: (*Engine).gpxBlendUseAMapColor},
			{Name: "BrightDestOnly", Entry: (*Engine).gpxBrightDestOnly},
			{Name: "Copy", Entry: (*Engine).gpxCopy},
			{Name: "CopyAMap", Entry: (*Engine).gpxCopyAMap},
			{Name: "CopyBright", Entry: (*Engine).gpxCopyBright},
			{Name: "CopyStretch", Entry: (*Engine).gpxCopyStretch},
			{Name: "CopyStretchBlend", Entry: (*Engine).gpxCopyStretchBlend},
			{Name: "CopyStretchBlendAMap", Entry: (*Engine).gpxCopyStretchBlendAMap},
			{Name: "CopyTextureWrap", Entry: (*Engine).gpxCopyTextureWrap},
			{Name: "CopyTextureWrapAlpha", Entry: (*Engine).gpxCopyTextureWrapAlpha},
			{Name: "Create", Entry: (*Engine).gpxCreate},
			{Name: "CreateAMapOnly", Entry: (*Engine).gpxCreateAMapOnly},
			{Name: "CreatePixelOnly", Entry: (*Engine).gpxCreatePixelOnly},
			{Name: "EffectCopy", Entry: (*Engine).gpxEffectCopy},
			{Name: "Fill", Entry: (*Engine).gpxFill},
			{Name: "FillAMap", Entry: (*Engine).gpxFillAMap},
			{Name: "FillAMapOverBorder", Entry: (*Engine).gpxFillAMapOverBorder},
			{Name: "FillAMapUnderBorder", Entry: (*Engine).gpxFillAMapUnderBorder},
			{Name: "FillAlphaColor", Entry: (*Engine).gpxFillAlphaColor},
			{Name: "Free", Entry: (*Engine).gpxFree},
			{Name: "FreeAll", Entry: (*Engine).gpxFreeAll},
			{Name: "GetCGPosX", Entry: (*Engine).gpxGetCGPosX},
			{Name: "GetCGPosY", Entry: (*Engine).gpxGetCGPosY},
			{Name: "GetCreatedSurface", Entry: (*Engine).gpxGetCreatedSurface},
			{Name: "GetHeight", Entry: (*Engine).gpxGetHeight},
			{Name: "GetWidth", Entry: (*Engine).gpxGetWidth},
			{Name: "Init", Entry: (*Engine).gpxInit},
			{Name: "IsAlpha", Entry: (*Engine).gpxIsAlpha},
			{Name: "IsPixel", Entry: (*Engine).gpxIsPixel},
			{Name: "IsSurface", Entry: (*Engine).gpxIsSurface},
			{Name: "LoadCG", Entry: (*Engine).gpxLoadCG},
			{Name: "SaturDP_DPxSA", Entry: (*Engine).gpxSaturDP_DPxSA},
			{Name: "ScreenDA_DAxSA", Entry: (*Engine).gpxScreenDA_DAxSA},
			{Name: "SetClickCancelFlag", Entry: (*Engine).gpxSetClickCancelFlag},
			{Name: "SpriteCopyAMap", Entry: (*Engine).gpxSpriteCopyAMap},
			{Name: "StretchBlendScreen2x2", Entry: (*Engine).gpxStretchBlendScreen2x2},
			{Name: "StretchBlendScreen2x2WDS", Entry: (*Engine).gpxStretchBlendScreen2x2WDS},
		},
		Reset: (*Engine).gpxReset,
	})
}
