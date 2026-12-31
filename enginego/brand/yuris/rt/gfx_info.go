package rt

import (
	"kizuna/enginego/brand/yuris/diag"
)

// CGINFO / WINDOWINFO 的查询语义（对应参考 yu-gfx 的 query_cginfo /
// query_windowinfo / query_layer_size）。
//
// 关键契约：
//   - CGINFO 官方是**顺序 if/else 链**：第一个置位的字段写 LET 后返回，
//     多个字段同时置位**不是错误**（旧实现一律报 INFO_MULTI，与官方不符）。
//   - 层不存在时按字段给缺省值（TEX 0、SX/SY 0、COLOR/ONMOUSE* -1），其余
//     字段报 INFO_MISSING（不猜 0）。
//   - WINDOWINFO 是**多字段互斥**：多字段写回顺序未取证 ⇒ 显式报错。

// QueryCGInfo 处理 CGINFO[ID? 字段...] 查询。
//
// id 允许为空（此时 EXIST=0）。字段按名字解析 —— 槽号随版本位移。
func (g *GfxState) QueryCGInfo(id []byte, flags []string) (Value, diag.Diag) {
	// 官方 CGINFO 是**顺序 if/else 链**，第一个置位的字段生效。
	flag := ""
	for _, f := range cginfoFlagOrder {
		for _, given := range flags {
			if given == f {
				flag = f
				break
			}
		}
		if flag != "" {
			break
		}
	}
	if len(id) == 0 {
		g.pushDiag("CGINFO", gfxRecoverable(gfxCodeArgMissing, "CGINFO 缺 ID"))
		if flag == "EXIST" {
			return IntValue(0), diag.Diag{}
		}
		return IntValue(0), diag.Diag{}
	}
	parsed := NormalizePath(id, nil, len(id) > 0 && id[len(id)-1] == '/')
	if flag == "EXIST" {
		if g.nodes[string(parsed.Path)] != nil {
			return IntValue(1), diag.Diag{}
		}
		return IntValue(0), diag.Diag{}
	}
	if flag == "" {
		g.pushDiag("CGINFO", gfxUnimplemented(gfxCodeInfoMulti, "CGINFO 未给出查询字段"))
		return IntValue(0), diag.Diag{}
	}
	node := g.nodes[string(parsed.Path)]
	if node == nil {
		// 层不存在时的缺省：TEX 是类型探测（不是 E-mote ⇒ 0）；SX/SY 官方直读
		// 层矩形（层没创建 ⇒ 0×0）；COLOR/ONMOUSE* 是像素/鼠标探测（不存在 =
		// 没有命中点，手册写 -1）。其余字段报 INFO_MISSING（不猜 0）。
		switch flag {
		case "TEX", "SX", "SY":
			return IntValue(0), diag.Diag{}
		case "COLOR", "ONMOUSE", "ONMOUSE2", "ONMOUSE3":
			return IntValue(-1), diag.Diag{}
		}
		g.pushDiag("CGINFO", gfxUnimplemented(gfxCodeInfoMissing,
			"CGINFO[%s] 目标 `%s` 不存在", flag, parsed.Path.Display()))
		return IntValue(0), diag.Diag{}
	}
	layer := node.layer
	switch flag {
	case "E":
		if layer.Visible {
			return IntValue(1), diag.Diag{}
		}
		return IntValue(0), diag.Diag{}
	case "A":
		return IntValue(int64(layer.Alpha)), diag.Diag{}
	case "X":
		// CGINFO[X/Y] 的消费点是整数槽；内部保留浮点，读回时量化。
		return IntValue(int64(roundHalf(layer.Transform.X))), diag.Diag{}
	case "Y":
		return IntValue(int64(roundHalf(layer.Transform.Y))), diag.Diag{}
	case "FX":
		// FX/FY 与 X/Y 是同一物理量的两种单位：查询返回引擎原始字段口径
		//（+0x1b0 = 百分位），不是像素。
		return IntValue(int64(roundHalf(layer.Transform.X * 100.0))), diag.Diag{}
	case "FY":
		return IntValue(int64(roundHalf(layer.Transform.Y * 100.0))), diag.Diag{}
	case "FBX":
		return IntValue(int64(roundHalf(layer.Transform.Affine.BX))), diag.Diag{}
	case "FBY":
		return IntValue(int64(roundHalf(layer.Transform.Affine.BY))), diag.Diag{}
	case "FEX":
		return IntValue(int64(roundHalf(layer.Transform.Affine.EX))), diag.Diag{}
	case "FEY":
		return IntValue(int64(roundHalf(layer.Transform.Affine.EY))), diag.Diag{}
	case "FEZ":
		return IntValue(int64(roundHalf(layer.Transform.Affine.EZ))), diag.Diag{}
	case "Z":
		return IntValue(layer.Z), diag.Diag{}
	case "MODE":
		return IntValue(int64(layer.Blend.Code())), diag.Diag{}
	case "T":
		if layer.Transition != nil {
			return IntValue(int64(layer.Transition.T)), diag.Diag{}
		}
		return IntValue(256), diag.Diag{}
	case "TA":
		if layer.Transition != nil {
			return IntValue(int64(layer.Transition.TA)), diag.Diag{}
		}
		return IntValue(0), diag.Diag{}
	case "TID":
		// 返回脚本原样给的 TID 字符串（引擎 +0x4c 保存原文）。
		if layer.Transition != nil && layer.Transition.TIDRaw != nil {
			return StrValue(append([]byte(nil), layer.Transition.TIDRaw...)), diag.Diag{}
		}
		return StrValue(nil), diag.Diag{}
	case "MFILE":
		return StrValue(g.queryMFILE(layer)), diag.Diag{}
	case "SX", "SY":
		v, ok, d := g.queryLayerSizeStrict(layer, flag == "SX")
		if d.Code != "" {
			// 尺寸尚未由资产元数据注入 ⇒ 交给 VM 解析图像头后回填并重试。
			return IntValue(0), d
		}
		if !ok {
			return IntValue(0), diag.Diag{}
		}
		return IntValue(v), diag.Diag{}
	case "TEX":
		// E-mote textures share the ordinary pixel compositor, but scripts
		// must still see TEX=2 for a live character layer.
		if layer.IsGroup() || g.liveEmote(layer) != nil {
			return IntValue(2), diag.Diag{}
		}
		return IntValue(1), diag.Diag{}
	case "ONMOUSE", "ONMOUSE2", "ONMOUSE3", "COLOR":
		// 像素探测是按钮命中的唯一数据源（ERIS 每帧对每个按钮查一次掩码）。
		// 采样器由会话注入（合成器的资产/快照表面）；未注入时按未命中 -1。
		val, ok, d := g.QueryOnMouse(layer, flag, g.cginfoSet, g.cginfoSet2)
		if d.Code != "" {
			return IntValue(0), d
		}
		if !ok {
			// 尺寸未知（资产头未注入）：交给 VM 回填后重试。
			return IntValue(0), diag.WithDetail(diag.Unimplemented(gfxCodeInfoAssetSize, diag.BoundaryData),
				"CGINFO[%s] 图层尺寸未知(资产头未注入)", flag)
		}
		return val, diag.Diag{}
	case "TRIM", "LINT", "LINT2":
		// 原值留档或未取证。
		g.pushDiag("CGINFO", gfxUnimplemented(gfxCodeInfoUnsupported,
			"CGINFO 字段 `%s` 未取证", flag))
		return IntValue(0), diag.Diag{}
	default:
		g.pushDiag("CGINFO", gfxUnimplemented(gfxCodeInfoUnsupported,
			"CGINFO 字段 `%s` 未取证", flag))
		return IntValue(0), diag.Diag{}
	}
}

// SetCginfoCoords 注入本次 CGINFO 的 SET/SET2（COLOR 的显式坐标）。
func (g *GfxState) SetCginfoCoords(set, set2 *int64) {
	g.cginfoSet = set
	g.cginfoSet2 = set2
}

// roundHalf 复刻 Rust f64::round（.5 远离零）。
func roundHalf(v float64) float64 {
	if v >= 0 {
		return float64(int64(v + 0.5))
	}
	return float64(int64(v - 0.5))
}

// queryMFILE 返回 CGINFO[MFILE] 的源文件名。
//
// 快照没有源文件名（不是资产载入）：回空串，与官方「无文件名 = 零初始化」一致。
func (g *GfxState) queryMFILE(layer *Layer) []byte {
	switch layer.Texture.Kind {
	case TextureKindAsset:
		return append([]byte(nil), layer.Texture.Asset...)
	case TextureKindSnapshot:
		if f, ok := g.snapshotFiles[layer.Texture.CopyID]; ok {
			return append([]byte(nil), f...)
		}
		return nil
	}
	return nil
}

// queryLayerSizeStrict 是 CGINFO[SX/SY] 的严格版本：返回 (值, 是否有效, 诊断)。
//
// 回退顺序（与官方一致，不能乱）：
//
//	组尺寸 → COPY 矩形(DisplayRect 解析) → 显式 ImageSize →
//	SolidBlack(1) → None(0) → Asset(asset_sizes | INFO_ASSET_SIZE) →
//	Snapshot → Movie → Offscreen
func (g *GfxState) queryLayerSizeStrict(layer *Layer, width bool) (int64, bool, diag.Diag) {
	pick := func(s SizeU32) int64 {
		if width {
			return int64(s.Width)
		}
		return int64(s.Height)
	}
	if s := layer.GroupSize(); s != nil {
		return pick(*s), true, diag.Diag{}
	}
	// COPY/COPY2 目标的显示/命中矩形优先于 COPY 前遗留的显式尺寸。
	if layer.DisplayRect != nil {
		if size, ok := g.snapshotDisplaySize(*layer.DisplayRect); ok {
			return pick(size), true, diag.Diag{}
		}
	}
	// 直接源资产尺寸未注入：交给 VM 解析图像头后回填并重试。
	if id := layer.DisplayRect; id != nil {
		if file, ok := g.snapshotFiles[*id]; ok {
			return 0, false, gfxUnimplemented(gfxCodeInfoAssetSize,
				"COPY 目标快照的源资产尺寸尚未注入: %s", LayerID(file).Display())
		}
		// 组源/派生快照没有资产键：官方矩形保持 0。
		return 0, false, diag.Diag{}
	}
	if s := layer.ImageSize(); s != nil {
		return pick(*s), true, diag.Diag{}
	}
	switch layer.Texture.Kind {
	case TextureKindSolidBlack1x1:
		return 1, true, diag.Diag{}
	case TextureKindNone:
		// 官方 CGINFO 的 SX/SY 分支直读图层 +0x78/+0x7c，不检查纹理指针。
		// 刚建的、没有 FILE 的层这两字段为零 ⇒ 官方返回 0。
		return 0, true, diag.Diag{}
	case TextureKindAsset:
		if size, ok := g.assetSizes[string(layer.Texture.Asset)]; ok {
			return pick(size), true, diag.Diag{}
		}
		return 0, false, gfxUnimplemented(gfxCodeInfoAssetSize,
			"资源图尺寸尚未由资产元数据提供者注入: %s", LayerID(layer.Texture.Asset).Display())
	case TextureKindSnapshot:
		if size, ok := g.snapshotDisplaySize(layer.Texture.CopyID); ok {
			return pick(size), true, diag.Diag{}
		}
		// 没有显示矩形的快照 +0x78/+0x7c 就是 0，不是错误。
		return 0, true, diag.Diag{}
	case TextureKindMovie:
		// 影片帧的自然尺寸 = 容器头 width/height。
		if info, ok := g.movieMetas[string(layer.Texture.Asset)]; ok {
			if width {
				return int64(info.Geometry.Width), true, diag.Diag{}
			}
			return int64(info.Geometry.Height), true, diag.Diag{}
		}
		return 0, false, gfxUnimplemented(gfxCodeInfoAssetSize,
			"影片元数据尚未注入(资产缺失或非 YSMV): %s", displayKey(layer.Texture.Asset))
	case TextureKindOffscreen:
		n := g.nodes[string(layer.Texture.ID)]
		if n == nil {
			return 0, false, gfxUnimplemented(gfxCodeInfoMissing,
				"离屏组 `%s` 不存在", layer.Texture.ID.Display())
		}
		if s := n.layer.GroupSize(); s != nil {
			return pick(*s), true, diag.Diag{}
		}
		return 0, false, gfxUnimplemented(gfxCodeInfoUnsupported, "离屏组尺寸未指定")
	}
	return 0, true, diag.Diag{}
}

// QueryWindowInfo 处理 WINDOWINFO[NO? 字段...] 查询（完整字段集）。
func (g *GfxState) QueryWindowInfo(flags []string) (Value, diag.Diag) {
	return g.QueryWindowInfoFor(0, flags)
}

// QueryWindowInfoFor 是带 NO 的 WINDOWINFO 查询。
//
// 多字段同时置位是**错误**（写回顺序未取证）；EXIST 先短路；缺 NO = 主窗口 0。
func (g *GfxState) QueryWindowInfoFor(no int64, flags []string) (Value, diag.Diag) {
	if len(flags) > 1 {
		g.pushDiag("WINDOWINFO", gfxUnimplemented(gfxCodeInfoMulti,
			"WINDOWINFO 同时置位 %d 个查询字段;多字段 LET 写回顺序未取证", len(flags)))
		return IntValue(0), diag.Diag{}
	}
	if no < 0 || no > 3 {
		g.pushDiag("WINDOWINFO", gfxUnimplemented(gfxCodeWindowUnsupported,
			"WINDOWINFO[NO=%d] 超出手册 0..3", no))
		return IntValue(0), diag.Diag{}
	}
	flag := ""
	if len(flags) == 1 {
		flag = flags[0]
	}
	if flag == "EXIST" {
		if g.windows[uint8(no)] != nil {
			return IntValue(1), diag.Diag{}
		}
		// 主窗口由构造函数建立，EXIST 恒 1；子窗口按表。
		if no == 0 {
			return IntValue(1), diag.Diag{}
		}
		return IntValue(0), diag.Diag{}
	}
	window := g.windows[uint8(no)]
	if window == nil {
		g.pushDiag("WINDOWINFO", gfxUnimplemented(gfxCodeInfoMissing,
			"WINDOWINFO[NO=%d] 窗口不存在", no))
		return IntValue(0), diag.Diag{}
	}
	vw := g.config.Viewport.Width
	vh := g.config.Viewport.Height
	winW := vw
	winH := vh
	if window.Size != nil {
		winW = window.Size.Width
		winH = window.Size.Height
	}
	switch flag {
	case "E":
		if window.Visible {
			return IntValue(1), diag.Diag{}
		}
		return IntValue(0), diag.Diag{}
	case "X":
		return IntValue(window.X), diag.Diag{}
	case "Y":
		return IntValue(window.Y), diag.Diag{}
	case "Z":
		return IntValue(window.Z), diag.Diag{}
	case "A":
		return IntValue(int64(window.Alpha)), diag.Diag{}
	case "SX":
		return IntValue(int64(winW)), diag.Diag{}
	case "SY":
		return IntValue(int64(winH)), diag.Diag{}
	// WSX/WSY = GetWindowRect 的宽/高（含边框）。未注入时按客户区同值应答。
	case "WSX":
		if window.OuterSize != nil {
			return IntValue(int64(window.OuterSize.Width)), diag.Diag{}
		}
		return IntValue(int64(winW)), diag.Diag{}
	case "WSY":
		if window.OuterSize != nil {
			return IntValue(int64(window.OuterSize.Height)), diag.Diag{}
		}
		return IntValue(int64(winH)), diag.Diag{}
	case "DISPLAYNO":
		return IntValue(window.DisplayNo), diag.Diag{}
	case "FULLSCREEN":
		return IntValue(window.Fullscreen), diag.Diag{}
	// 手册字段名是 FULLSCREENBUTTON，工程 ysc.ybn（0.495）叫 FULLSCREEN2 ⇒ 两个都认。
	case "FULLSCREEN2", "FULLSCREENBUTTON":
		return IntValue(window.FullscreenButton), diag.Diag{}
	case "MINIMIZE":
		if window.Minimized {
			return IntValue(1), diag.Diag{}
		}
		return IntValue(0), diag.Diag{}
	case "CLOSEMODE":
		return IntValue(window.CloseMode), diag.Diag{}
	case "MAXMODE":
		return IntValue(window.MaxMode), diag.Diag{}
	case "MINMODE":
		return IntValue(window.MinMode), diag.Diag{}
	case "CAPTION":
		return IntValue(window.Caption), diag.Diag{}
	// ACTIVE = 最近有输入的时间戳比现在新；headless 单窗口恒 1。
	case "ACTIVE":
		return IntValue(1), diag.Diag{}
	case "COLOR":
		g.pushDiag("WINDOWINFO", gfxUnimplemented(gfxCodeInfoUnsupported,
			"WINDOWINFO[COLOR] 需要像素合成,归 Flutter 宿主"))
		return IntValue(0), diag.Diag{}
	case "":
		g.pushDiag("WINDOWINFO", gfxUnimplemented(gfxCodeInfoMulti, "WINDOWINFO 未给出查询字段"))
		return IntValue(0), diag.Diag{}
	default:
		g.pushDiag("WINDOWINFO", gfxUnimplemented(gfxCodeInfoUnsupported,
			"WINDOWINFO[%s] 未取证语义(宿主窗口状态外)", flag))
		return IntValue(0), diag.Diag{}
	}
}

// QueryYMVInfo 处理 YMVINFO[ID, IDNO, NUM|SX|SY|FPS]（官方 0x459b98）。
//
// 官方语义：按 ID[.IDNO] 取层 → 取 [层+0xa0] 的影片结构 → 把
// NUM=[+0]/SX=[+8]/SY=[+0xc]/FPS=[+0x10] 写到 LET；**层或影片不存在时写 0**。
// 精灵脚本用 IF[@L.YMFPS(@No)==0] 判「不是 YMV 层」，因此不能改成「不写 LET」。
func (g *GfxState) QueryYMVInfo(id []byte, flags []string) (Value, diag.Diag) {
	// 官方对 NUM/SX/SY/FPS 是**顺序 if + 各自 ret**：多个字段同时置位时
	// **槽号最小的那个生效**（不是报错，也不是全写）。
	flag := ""
	for _, f := range []string{"NUM", "SX", "SY", "FPS"} {
		for _, given := range flags {
			if given == f {
				flag = f
				break
			}
		}
		if flag != "" {
			break
		}
	}
	if flag == "" {
		g.pushDiag("YMVINFO", gfxUnimplemented(gfxCodeInfoMulti, "YMVINFO 未给出查询字段"))
		return IntValue(0), diag.Diag{}
	}
	if len(id) == 0 {
		g.pushDiag("YMVINFO", gfxRecoverable(gfxCodeArgMissing, "YMVINFO 缺 ID"))
		return IntValue(0), diag.Diag{}
	}
	path := NormalizePath(id, nil, false).Path
	node := g.nodes[string(path)]
	if node == nil || node.layer.Movie == nil {
		// 官方：层查不到 → 写 0；层存在但没挂影片 → 也写 0。
		return IntValue(0), diag.Diag{}
	}
	m := node.layer.Movie
	switch flag {
	case "NUM":
		return IntValue(int64(m.Info.Frames)), diag.Diag{}
	case "SX":
		return IntValue(m.Info.Geometry.Width), diag.Diag{}
	case "SY":
		return IntValue(m.Info.Geometry.Height), diag.Diag{}
	default: // FPS
		return IntValue(int64(m.Info.FPS)), diag.Diag{}
	}
}
