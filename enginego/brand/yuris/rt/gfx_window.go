package rt

import (
	"kizuna/enginego/brand/yuris/diag"
)

// WINDOW / WINDOWEND / YMV / YMVEND 的状态生产。
//
// 手册 window/window.html：NO=0 是主窗口，1..3 是子窗口；CGID 指定其显示的
// 图层组。gfx 只把**主窗口图层组**合成到屏幕；其余根组仍产出离屏 pass。
//
// 参数名按工程 ysc 表解析（windowParamNames 只是兜底槽序）。

// applyWindowInner 处理窗口命令（NO 0..3 的状态机）。
func (g *GfxState) applyWindowInner(args []ArgValue) { g.applyWindowFull(args) }

// applyWindow 处理 WINDOW 命令的完整 20 参数状态机。
func (g *GfxState) applyWindowFull(args []ArgValue) {
	params, ds := g.resolveArgs("WINDOW", args)
	for _, d := range ds {
		g.pushDiag("WINDOW", d)
	}

	var no *int64
	var cgid []byte
	hasCGID := false
	var e, a, x, y, sx, sy, z *int64
	var maxMode, minMode, wsx, wsy, minimized, closeMode *int64
	var unknown []string

	for i := range params {
		p := &params[i]
		pn := p.Name
		switch pn {
		case "NO":
			if n, ok := p.Value.AsInt(); ok {
				no = &n
			} else {
				g.pushDiag("WINDOW", gfxArgTypeDiag("WINDOW", pn, "整数"))
			}
		case "CGID":
			if b, ok := p.Value.AsBytes(); ok {
				cgid = b
				hasCGID = true
			} else {
				g.pushDiag("WINDOW", gfxArgTypeDiag("WINDOW", pn, "字符串"))
			}
		case "E":
			if n, ok := p.Value.AsInt(); ok {
				e = &n
			} else {
				g.pushDiag("WINDOW", gfxArgTypeDiag("WINDOW", pn, "整数"))
			}
		case "A":
			if n, ok := p.Value.AsInt(); ok {
				a = &n
			} else {
				g.pushDiag("WINDOW", gfxArgTypeDiag("WINDOW", pn, "整数"))
			}
		case "X":
			x = intPtrOf(p.Value)
		case "Y":
			y = intPtrOf(p.Value)
		case "SX":
			sx = intPtrOf(p.Value)
		case "SY":
			sy = intPtrOf(p.Value)
		case "Z":
			z = intPtrOf(p.Value)
		// 窗口宿主字段：已取证的部分记录进 WindowState（供 WINDOWINFO 读回），
		// 其余仍按 DIV-GFX-037 挂 host。CAPTION/FULLSCREEN/FULLSCREENBUTTON/
		// DISPLAYNO 的读回源见 queryWindowInfo；MENUID/REGIONID/DRAGID/
		// CLOSEMODE/RESIZE/MAXIMIZE 语义未取证，维持原状。
		case "CAPTION":
			if v, ok := p.Value.AsInt(); ok {
				// 缺 NO = 主窗口 0（同 WINDOWINFO）。
				wn := int64(0)
				if no != nil {
					wn = *no
				}
				if w := g.windows[uint8(wn)]; w != nil && wn >= 0 && wn <= 3 {
					w.Caption = v
				}
			}
		case "FULLSCREEN":
			if v, ok := p.Value.AsInt(); ok {
				wn := int64(0)
				if no != nil {
					wn = *no
				}
				if w := g.windows[uint8(wn)]; w != nil && wn >= 0 && wn <= 3 {
					w.Fullscreen = v
				}
			}
		case "FULLSCREENBUTTON", "FULLSCREEN2":
			if v, ok := p.Value.AsInt(); ok {
				wn := int64(0)
				if no != nil {
					wn = *no
				}
				if w := g.windows[uint8(wn)]; w != nil && wn >= 0 && wn <= 3 {
					w.FullscreenButton = v
				}
			}
		// MINIMIZE（手册 window/window.html）：最小化(=1)/通常化(=0)的
		// **切换动作**，不是「按钮开关」（那是 MINMODE）。读回 = WINDOWINFO。
		case "MINIMIZE":
			if v, ok := p.Value.AsInt(); ok {
				v2 := v
				minimized = &v2
			}
		// CLOSEMODE（手册）：0..2 = 点关闭按钮时的行为；读回见 WINDOWINFO。
		case "CLOSEMODE":
			if v, ok := p.Value.AsInt(); ok {
				v2 := v
				closeMode = &v2
			}
		// ACTIVE（手册）：1 = 激活；手册明确「ACTIVE=0 也不能取消激活」⇒ 0 是
		// 无副作用值，不是错误。
		case "ACTIVE":
			// 无副作用。
		// MAXMODE/MINMODE = 最大化/最小化按钮开关（WINDOWINFO 同名字段成对）。
		// 内核不持有 Win32 窗口 ⇒ 存值 + 供 INFO 读回（DIV-GFX-037）。
		case "MAXMODE":
			if v, ok := p.Value.AsInt(); ok {
				v2 := v
				maxMode = &v2
			}
		case "MINMODE":
			if v, ok := p.Value.AsInt(); ok {
				v2 := v
				minMode = &v2
			}
		// WSX/WSY = 含边框的窗口整体尺寸，是 WINDOWINFO[WSX/WSY] 的写侧。
		case "WSX":
			if v, ok := p.Value.AsInt(); ok {
				v2 := v
				wsx = &v2
			}
		case "WSY":
			if v, ok := p.Value.AsInt(); ok {
				v2 := v
				wsy = &v2
			}
		case "MAXIMIZE":
			// 最大化动作：内核不持有窗口，只当作已识别的合法参数。
		case "MENUID", "REGIONID", "DRAGID", "RESIZE", "FLASH", "FLASHTIME":
			// 已识别的合法参数，语义交宿主。
		default:
			unknown = append(unknown, pn)
		}
	}

	wn := int64(0) // 缺 NO = 主窗口 0
	if no != nil {
		wn = *no
	}
	if wn < 0 || wn > 3 {
		g.pushDiag("WINDOW", gfxRecoverable(gfxCodeWindowUnsupported,
			"WINDOW[NO=%d] 超出手册 0..3", wn))
		return
	}
	if len(unknown) > 0 {
		detail := "窗口参数未分类: "
		for i, u := range unknown {
			if i > 0 {
				detail += ","
			}
			detail += u
		}
		g.pushDiag("WINDOW", gfxUnimplemented(gfxCodeWindowUnsupported, "%s", detail))
	}

	var pending *diag.Diag
	var alpha *int16
	if a != nil {
		if *a < int16Min || *a > int16Max {
			d := gfxRecoverable(gfxCodeArgType, "WINDOW[A=%d] 超出 s16 存储范围", *a)
			pending = &d
		} else {
			v := int16(*a)
			alpha = &v
		}
	}
	var size *SizeU32
	if sx != nil && sy != nil {
		if *sx >= 0 && *sy >= 0 && *sx <= uint32Max && *sy <= uint32Max {
			size = &SizeU32{Width: uint32(*sx), Height: uint32(*sy)}
		} else {
			d := gfxRecoverable(gfxCodeArgType, "WINDOW[SX=%d SY=%d] 超出 u32 范围", *sx, *sy)
			pending = &d
		}
	} else if (sx != nil) != (sy != nil) {
		d := gfxUnimplemented(gfxCodeWindowUnsupported,
			"WINDOW 只给 SX/SY 之一:窗口尺寸部分更新未取证")
		pending = &d
	}
	// WSX/WSY 与 SX/SY 同族：成对给出才算完整尺寸更新。
	var outer *SizeU32
	if wsx != nil && wsy != nil {
		if *wsx >= 0 && *wsy >= 0 && *wsx <= uint32Max && *wsy <= uint32Max {
			outer = &SizeU32{Width: uint32(*wsx), Height: uint32(*wsy)}
		} else {
			d := gfxRecoverable(gfxCodeArgType, "WINDOW[WSX=%d WSY=%d] 超出 u32 范围", *wsx, *wsy)
			pending = &d
		}
	} else if (wsx != nil) != (wsy != nil) {
		d := gfxUnimplemented(gfxCodeWindowUnsupported,
			"WINDOW 只给 WSX/WSY 之一:窗口整体尺寸部分更新未取证")
		pending = &d
	}

	entry := g.windows[uint8(wn)]
	if entry == nil {
		w := NewWindowState(uint8(wn), nil)
		entry = &w
		g.windows[uint8(wn)] = entry
	}
	if hasCGID {
		// CGID = 显示对象图层组；空串 = 未指定（主窗口回退到配置默认）。
		if len(cgid) == 0 {
			entry.LayerSet = nil
		} else {
			p := NormalizePath(cgid, nil, cgid[len(cgid)-1] == '/').Path
			entry.LayerSet = &p
		}
	}
	if alpha != nil {
		entry.Alpha = *alpha
		// 手册：A 在 β4 只表示显示/非显示。
		entry.Visible = *alpha != 0
	}
	if e != nil {
		entry.Visible = *e != 0
	}
	if x != nil {
		entry.X = *x
	}
	if y != nil {
		entry.Y = *y
	}
	if z != nil {
		entry.Z = *z
	}
	if size != nil {
		entry.Size = size
	}
	if maxMode != nil {
		entry.MaxMode = *maxMode
	}
	if minMode != nil {
		entry.MinMode = *minMode
	}
	if outer != nil {
		entry.OuterSize = outer
	}
	if minimized != nil {
		entry.Minimized = *minimized != 0
	}
	if closeMode != nil {
		entry.CloseMode = *closeMode
	}
	if pending != nil {
		g.pushDiag("WINDOW", *pending)
	}
}

// intPtrOf 把整数参数取成指针（非整数返回 nil，不报错）。
func intPtrOf(v EngineValue) *int64 {
	if n, ok := v.AsInt(); ok {
		return &n
	}
	return nil
}

// applyWindowEndInner 处理 WINDOWEND（NO 1..3）。
func (g *GfxState) applyWindowEndInner(args []ArgValue) {
	var no *int64
	for _, a := range args {
		if g.paramName("WINDOWEND", a.Slot) != "NO" {
			continue
		}
		if n, ok := a.Value.AsInt(); ok {
			nn := n
			no = &nn
		}
	}
	wn := int64(0)
	if no != nil {
		wn = *no
	}
	if wn == 0 {
		g.pushDiag("WINDOWEND", gfxRecoverable(gfxCodeWindowUnsupported,
			"WINDOWEND 不能删除主窗口(手册 window/windowend.html)"))
		return
	}
	if wn < 1 || wn > 3 {
		g.pushDiag("WINDOWEND", gfxRecoverable(gfxCodeWindowUnsupported,
			"WINDOWEND[NO=%d] 超出手册 1..3", wn))
		return
	}
	delete(g.windows, uint8(wn))
}

// movieLayer 解析影片族共用的图层键：ID[.IDNO] → 规范化路径 + 其余参数。
//
// 官方 YMV/YMVEND/YMVINFO 三处用同一段拼接（"." + __ultoa 基数 10）。
// 缺 ID 记可恢复诊断并返回 ok=false；其余参数原样交回，由调用方各自消费。
func (g *GfxState) movieLayer(command string, args []ArgValue) (LayerID, []gfxParam, bool) {
	var id []byte
	var idno *int64
	var rest []gfxParam
	for _, a := range args {
		v := EngineValueFromValue(a.Value)
		switch g.paramName(command, a.Slot) {
		case "ID":
			if b, ok := v.AsBytes(); ok {
				id = b
			} else {
				g.pushDiag(command, gfxArgTypeDiag(command, "ID", "字符串"))
			}
		case "IDNO":
			if n, ok := v.AsInt(); ok {
				nn := n
				idno = &nn
			} else {
				g.pushDiag(command, gfxArgTypeDiag(command, "IDNO", "整数"))
			}
		default:
			rest = append(rest, gfxParam{Name: g.paramName(command, a.Slot), Value: v})
		}
	}
	if len(id) == 0 {
		g.pushDiag(command, gfxRecoverable(gfxCodeArgMissing,
			"%s 缺 ID(无法定位图层)", command))
		return nil, nil, false
	}
	return NormalizePath(id, idno, false).Path, rest, true
}

// applyYMV 处理 YMV[ID, IDNO, FILE, FRAME]（官方 0x458ee0）。
//
//   - FILE：解析并挂接影片（元数据由 VM 推入）；换片按 CG[FILE] 同型作废旧快照/加工。
//   - FRAME：帧号 <0 → 0、>= 帧数 → 帧数-1，并置层 alpha_aware = 影片有 alpha。
//
// 图层必须已存在（官方按 ID[.IDNO] 查层表，查不到走错误路径）；本内核记可
// 恢复诊断，不代建图层。
func (g *GfxState) applyYMV(args []ArgValue) {
	path, rest, ok := g.movieLayer("YMV", args)
	if !ok {
		return
	}
	var file []byte
	if p := findParam(rest, "FILE"); p != nil {
		// FILE=""：官方只对 CG 定义过「1×1 黑」；YMV 没有这条语义 ⇒ 按未给处理。
		if b, ok := p.Value.AsBytes(); ok && len(b) > 0 {
			file = b
		}
	}
	var frame *int64
	if p := findParam(rest, "FRAME"); p != nil {
		if n, ok := p.Value.AsInt(); ok {
			frame = &n
		}
	}
	node := g.nodes[string(path)]
	if node == nil {
		g.pushDiag("YMV", gfxRecoverable(gfxCodeLayerMissing,
			"YMV 目标图层 `%s` 不存在", path.Display()))
		return
	}

	if len(file) > 0 {
		info, ok := g.movieMetas[string(file)]
		if !ok {
			// 数据源里没有/不是合法 YSMV：VM 已按资产缺失报过诊断；这里只标注
			// 「挂接未发生」，不改图层现状（官方装载失败同样保留旧结构）。
			g.pushDiag("YMV", gfxRecoverable(gfxCodeTextureMissing,
				"YMV 影片 `%s` 元数据未注入(资产缺失或非 YSMV)", displayKey(file)))
			return
		}
		// 缺 FRAME：官方 YMV[FILE] 不换帧（结构里帧号零初始化）⇒ 第 0 帧。
		frameIdx := int64(0)
		if frame != nil {
			frameIdx = *frame
		}
		idx := clampFrame(frameIdx, info.Frames)
		layer := node.layer
		state := &MovieState{Asset: append([]byte(nil), file...), Info: info, Frame: idx}
		layer.Movie = state
		layer.Texture = TextureMovieRef(append([]byte(nil), file...), idx)
		layer.Fill = nil
		// 影片帧整体重写层表面 ⇒ 旧 COPY 矩形不再描述该层。
		layer.DisplayRect = nil
		layer.AlphaAware = info.HasAlpha
		layer.ResetStatus()
		g.resetMovieSurface(path)
		return
	}

	if frame == nil {
		// 只有 ID：官方按 ID 查层后原样返回（无可见变化）。
		return
	}
	// 官方在影片结构为空时**静默返回**（不报错）：框架只在 YMVINFO[FPS] > 0
	// 时才发 FRAME，这里跟随官方保持安静。
	if node.layer.Movie == nil {
		return
	}
	movie := node.layer.Movie
	idx := clampFrame(*frame, movie.Info.Frames)
	movie.Frame = idx
	layer := node.layer
	layer.Texture = TextureMovieRef(movie.Asset, idx)
	layer.Fill = nil
	layer.DisplayRect = nil
	layer.AlphaAware = movie.Info.HasAlpha
	g.resetMovieSurface(path)
}

// applyYMVEnd 处理 YMVEND[ID, IDNO]（官方 0x459a64）：释放影片结构，保留图层本身。
func (g *GfxState) applyYMVEnd(args []ArgValue) {
	path, _, ok := g.movieLayer("YMVEND", args)
	if !ok {
		return
	}
	node := g.nodes[string(path)]
	if node == nil {
		g.pushDiag("YMVEND", gfxRecoverable(gfxCodeLayerMissing,
			"YMVEND 目标图层 `%s` 不存在", path.Display()))
		return
	}
	if node.layer.Movie == nil {
		// 官方对未挂影片的层同样走释放入口（结构为空 = 无操作）。
		return
	}
	layer := node.layer
	layer.Movie = nil
	layer.Texture = TextureRef{Kind: TextureKindNone}
	layer.Fill = nil
	layer.DisplayRect = nil
	layer.ResetStatus()
	g.resetMovieSurface(path)
}

// resetMovieSurface 影片占用的层表面被整体重写 ⇒ 作废该层上的复制快照/加工/文本。
//
// 官方把整帧 JPEG 解进**同一个** D3D 表面（全图覆写），于是 CGACT[TEXT]/
// RECTPAINT 之类的旧绘制在下一帧就不可见。内核把这类记录留在日志里，必须
// 同步清掉，否则会重放到新帧上。
func (g *GfxState) resetMovieSurface(path LayerID) {
	if node := g.nodes[string(path)]; node != nil {
		g.discardLayerText(node.layer)
		node.layer.surface, node.layer.scaleBase, node.layer.maskTransform = nil, TextureRef{}, 0
	}
	g.pruneCopyLog(func(c *CopyOp) bool { return string(c.Dest) == string(path) })
	g.retainImageLog(func(op *ImageOp) bool {
		return string(op.Source) != string(path) &&
			(len(op.Target) == 0 || string(op.Target) != string(path))
	})
	g.clearLayerTexts(path)
}
