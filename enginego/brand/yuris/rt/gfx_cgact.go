package rt

import (
	"math"
	"sort"
)

// CGACT 的状态生产（对应参考 yu-gfx/src/state.rs 的 apply_cgact /
// cgact_copy / cgact_transition / cgact_swap / cgact_text / cgact_image）。
//
// 本层只记录**事实**（复制项/加工项/文本绘制项），像素算法归渲染后端
// （PASS 2 / Flutter）。门禁规则仍照官方取证结果标记 OpStatus.Executable，
// 未取证的组合显式 Unimplemented，不静默近似。

// applyCGAct 处理 CGACT 命令。
func (g *GfxState) applyCGAct(args []ArgValue) {
	var ids [4][]byte
	var idnos [4]*int64
	var params []gfxParam
	for _, a := range args {
		name := g.paramName("CGACT", a.Slot)
		if name == "" {
			g.pushDiag("CGACT", gfxRecoverable(gfxCodeArgMissing,
				"CGACT 槽 %d 不在 ysc 参数表内", a.Slot))
			continue
		}
		idx := -1
		switch name {
		case "ID":
			idx = 0
		case "ID2":
			idx = 1
		case "ID3":
			idx = 2
		case "ID4":
			idx = 3
		}
		if idx >= 0 {
			if b, ok := a.Value.AsStr(); ok {
				ids[idx] = b
			} else {
				g.pushDiag("CGACT", gfxArgTypeDiag("CGACT", name, "字符串"))
			}
			continue
		}
		idx = -1
		switch name {
		case "IDNO":
			idx = 0
		case "IDNO2":
			idx = 1
		case "IDNO3":
			idx = 2
		case "IDNO4":
			idx = 3
		}
		if idx >= 0 {
			if n, ok := a.Value.AsInt(); ok {
				nn := n
				idnos[idx] = &nn
			} else {
				g.pushDiag("CGACT", gfxArgTypeDiag("CGACT", name, "整数"))
			}
			continue
		}
		params = append(params, gfxParam{
			Name: name, Value: EngineValueFromValue(a.Value), Offset: a.Offset != nil,
		})
	}

	var paths [4]*LayerID
	for i := 0; i < 4; i++ {
		if ids[i] == nil {
			continue
		}
		p := NormalizePath(ids[i], idnos[i], len(ids[i]) > 0 && ids[i][len(ids[i])-1] == '/').Path
		paths[i] = &p
	}
	if paths[0] == nil {
		g.pushDiag("CGACT", gfxRecoverable(gfxCodeArgMissing, "CGACT 缺 ID"))
		return
	}
	source := *paths[0]
	dest := source
	if paths[1] != nil {
		dest = *paths[1]
	}

	// ID/ID2/ID3/ID4 是四个并列的图层引用；只有 TRANSITION/TRANSITION2 消费
	// ID3/ID4，其它动作**不读取** ⇒ 合法无副作用参数（DIV-GFX-031）。
	isTransition := paramTruthy(params, "TRANSITION") || paramTruthy(params, "TRANSITION2")
	if !isTransition && (paths[2] != nil || paths[3] != nil) {
		g.pushDiag("CGACT", gfxVerbose(gfxCodeParamNonVisual,
			"ID3/ID4 仅被 TRANSITION/TRANSITION2 消费;该动作之外官方也不读取"))
	}

	actionCount := countImageActions(params)
	if actionCount > 1 {
		g.pushDiag("CGACT", gfxUnimplemented(gfxCodeImageOpUnsupported,
			"CGACT 同时给出 %d 个图像动作;只记录第一个", actionCount))
	}

	var set EngineValue
	hasSet := false
	if p := findParam(params, "SET"); p != nil {
		set = p.Value
		hasSet = true
	}
	var set2 EngineValue
	hasSet2 := false
	if p := findParam(params, "SET2"); p != nil {
		set2 = p.Value
		hasSet2 = true
	}
	var setStr []byte
	if b, ok := findParamStr(params, "SETSTR"); ok {
		setStr = b
	}
	var bno *int64
	if n, ok := findParamInt(params, "BNO"); ok {
		nn := n
		bno = &nn
	}
	// CGACT[BNO] 与 FONT[BNO] 同一个选择器；必须在任何绘制动作之前切槽。
	if bno != nil && g.text != nil && g.text.Slots != nil {
		g.text.Slots.Select(int(*bno))
	}

	// 区域坐标按**像素取整**读；×100 定点回退（FX/FY/FX2/FY2/FSX/FSY）。
	// FX/100 = X1 - LEFT_X 是相对屏幕位置的偏移，保留浮点（亚像素）。
	fixedPx := func(name string) (float64, bool) {
		v, ok := findParamF64(params, name)
		if !ok {
			return 0, false
		}
		return v / 100.0, true
	}
	usesFixedRegion := false
	for _, n := range []string{"FX", "FY", "FX2", "FY2"} {
		if _, ok := findParamF64(params, n); ok {
			usesFixedRegion = true
		}
	}
	px := func(intName, fixedName string) *float64 {
		if v, ok := findParamF64(params, intName); ok {
			x := v
			return &x
		}
		if v, ok := fixedPx(fixedName); ok {
			x := v
			return &x
		}
		return nil
	}
	// 0.290 商业构建在 X/Y/X2/Y2 之外新增 LEFT/RIGHT/TOP/BOTTOM 四个整数槽，
	// 真实脚本只用它们做 RESIZE 的四边扩缩量（DIV-GFX-100）：
	// `CGACT[ID=… RESIZE=1 BOTTOM=n LEFT=n]`。映射 LEFT→X、TOP→Y、
	// RIGHT→X2、BOTTOM→Y2（官方 newW = srcW + X + X2、newH = srcH + Y + Y2）；
	// X/Y/X2/Y2 仍优先。别名**只在 RESIZE 生效**：其它动作的同名键没有取证。
	firstAction, hasFirstAction := firstImageAction(params)
	edgePx := func(name string) *float64 {
		if !hasFirstAction || !firstAction.IsResize() {
			return nil
		}
		if v, ok := findParamF64(params, name); ok {
			x := v
			return &x
		}
		return nil
	}
	// orEdge 返回第一个非 nil 的候选（整数/定点优先，边距别名兜底）。
	orEdge := func(primary *float64, edge string) *float64 {
		if primary != nil {
			return primary
		}
		return edgePx(edge)
	}
	x := orEdge(px("X", "FX"), "LEFT")
	y := orEdge(px("Y", "FY"), "TOP")
	x2 := orEdge(px("X2", "FX2"), "RIGHT")
	y2 := orEdge(px("Y2", "FY2"), "BOTTOM")
	var sx, sy *float64
	if v, ok := findParamF64(params, "SX"); ok {
		v2 := v
		sx = &v2
	} else if v, ok := fixedPx("FSX"); ok {
		v2 := v
		sx = &v2
	}
	if v, ok := findParamF64(params, "SY"); ok {
		v2 := v
		sy = &v2
	} else if v, ok := fixedPx("FSY"); ok {
		v2 := v
		sy = &v2
	}

	hasCopy := paramTruthy(params, "COPY") || paramTruthy(params, "COPY2") ||
		paramTruthy(params, "TEXCOPY") || paramTruthy(params, "TEXSSCOPY")
	hasSwap := paramTruthy(params, "SWAP") || paramTruthy(params, "SWAP2")
	if (hasCopy || hasSwap) && actionCount > 0 {
		g.pushDiag("CGACT", gfxUnimplemented(gfxCodeImageOpUnsupported,
			"COPY/SWAP 与图像动作并存:引擎执行顺序未取证"))
	}

	for _, kind := range []CopyKind{CopyKindCopy, CopyKindCopy2, CopyKindTexCopy, CopyKindTexSSCopy} {
		name := "COPY"
		switch kind {
		case CopyKindCopy2:
			name = "COPY2"
		case CopyKindTexCopy:
			name = "TEXCOPY"
		case CopyKindTexSSCopy:
			name = "TEXSSCOPY"
		}
		if paramTruthy(params, name) {
			g.cgactCopy(kind, source, dest, x, y, x2, y2)
			return
		}
	}
	if paramTruthy(params, "TRANSITION") {
		blend := int64(0)
		if hasSet {
			if n, ok := set.AsInt(); ok {
				blend = n
			}
		}
		g.cgactTransition(source, paths[1], paths[2], nil, blend, nil, x, y, false)
		return
	}
	if paramTruthy(params, "TRANSITION2") {
		blend := int64(0)
		if hasSet {
			if n, ok := set.AsInt(); ok {
				blend = n
			}
		}
		blend2 := int64(0)
		if hasSet2 {
			if n, ok := set2.AsInt(); ok {
				blend2 = n
			}
		}
		b2 := blend2
		g.cgactTransition(source, paths[1], paths[3], paths[2], blend, &b2, x, y, true)
		return
	}
	// SWAP = 模式 1（仅纹理 + X/Y）；SWAP2 = 模式 2（再加 E/A/T/TA/MODE）。
	// 手册文字与引擎相反，以引擎为准（DIV-GFX-032）。
	if paramTruthy(params, "SWAP") {
		g.cgactSwap(source, dest, true)
		return
	}
	if paramTruthy(params, "SWAP2") {
		g.cgactSwap(source, dest, false)
		return
	}
	if paramTruthy(params, "TEXT") {
		g.cgactText(source, set, hasSet, setStr, x, y, bno)
		return
	}
	if action, ok := firstImageAction(params); ok {
		g.cgactImage(action, source, paths[1], set, hasSet, set2, hasSet2, setStr,
			sx, sy, x, y, x2, y2, usesFixedRegion)
		return
	}
	// 没有任何动作参数：CGACT 的属性修改（例如只给 SET）语义未取证。
	if len(params) > 0 {
		g.pushDiag("CGACT", gfxUnimplemented(gfxCodeImageOpUnsupported,
			"CGACT 无动作参数(仅属性/坐标)语义未取证"))
	}
}

// cgactCopy 记录一次 COPY/COPY2/纹理复制。
func (g *GfxState) cgactCopy(kind CopyKind, source, dest LayerID, x, y, x2, y2 *float64) {
	sourceNode := g.nodes[string(source)]
	if sourceNode == nil {
		g.pushDiag("CGACT", gfxRecoverable(gfxCodeLayerMissing,
			"复制源 `%s` 不存在", source.Display()))
		return
	}
	sourceIsGroup := sourceNode.layer.IsGroup()
	// 主窗口 :/W0/ = 屏幕表面，不是离屏组：类型在这里定型。
	sourceIsScreen := sourceIsGroup && g.isMainGroup(source)
	if g.nodes[string(dest)] == nil {
		// 手册 cg/cgact.html 例 30：目标层可作为复制结果出现。
		g.createImage(dest, TextureRef{Kind: TextureKindNone}, nil)
	}
	if destNode := g.nodes[string(dest)]; destNode != nil && destNode.layer.IsGroup() {
		g.pushDiag("CGACT", gfxUnimplemented(gfxCodeCopyUnsupported,
			"复制目标为图层组:复制到组合成纹理的语义未取证"))
		return
	}
	textureCopy := kind == CopyKindTexCopy || kind == CopyKindTexSSCopy
	if g.pixelComposer != nil && !textureCopy {
		g.commitCopy(kind, source, dest, sourceNode.layer, sourceIsScreen, x, y, x2, y2)
		return
	}
	// 主窗口截屏：记录命令时刻的屏幕契约。必须在改写目标层纹理之前采集，
	// 也要早于 pruneCopyLog（它按 dest 清理旧复制项）。
	var screenSnapshot *ScreenSnapshot
	if !textureCopy && sourceIsGroup && g.isMainGroup(source) {
		screenSnapshot = g.captureScreenSnapshot()
	}
	seq := g.nextTextureSeq()
	// COPY 是像素切片（整数矩形），在这里显式取整；图像加工的 SIZE 保持浮点。
	ci := func(v *float64) *int64 {
		if v == nil {
			return nil
		}
		n := int64(math.Round(*v))
		return &n
	}
	ciX, ciY, ciX2, ciY2 := ci(x), ci(y), ci(x2), ci(y2)
	var region CopyRegion
	if ciX != nil || ciY != nil || ciX2 != nil || ciY2 != nil {
		region = CopyRegionPartialValue(ciX, ciY, ciX2, ciY2)
	} else {
		region = CopyRegionFullValue()
	}
	// 命令时刻的源基础纹理（DIV-GFX-053）。
	//
	// 官方 COPY 在命令处理器里**立即**执行；源层可能在同一帧稍后被 CGEND
	// 删除。本内核的纹理 pass 在帧末回放，那时源节点已不存在；记录当时的
	// TextureRef 才能按官方语义重放。组源/屏幕源不需要（后端按各自契约取像素）。
	var sourceTexture TextureRef
	if !sourceIsGroup {
		texture := sourceNode.layer.Texture
		if texture.Kind != TextureKindNone {
			sourceTexture = texture
		}
	}
	// 命令时刻的源层已画文本（官方写表面，COPY 天然携带）。
	var texts []TextDraw
	if !sourceIsGroup && g.text != nil {
		texts = append(texts, g.text.Draws[string(source)]...)
	}
	if !textureCopy {
		g.pruneCopyLog(func(c *CopyOp) bool { return string(c.Dest) == string(dest) })
		g.retainImageLog(func(op *ImageOp) bool {
			return len(op.Target) == 0 || string(op.Target) != string(dest)
		})
	}
	// TEXCOPY/TEXSSCOPY 不是纹理 blit（官方 PASTESPRITE/GETSS），像素语义
	// 依赖尚未落地的多部件/表面 provider ⇒ 保留目标层原纹理与可执行状态，
	// 只记录复制审计项并出可恢复诊断。
	status := OpExecutableStatus()
	switch kind {
	case CopyKindTexCopy:
		status = OpUnimplementedStatus("gfx.copy.texcopy.unsupported")
	case CopyKindTexSSCopy:
		status = OpUnimplementedStatus("gfx.copy.texsscopy.unsupported")
	}
	var src CopySource
	switch {
	case sourceIsScreen:
		src = CopySourceScreenRef(append(LayerID(nil), source...))
	case sourceIsGroup:
		src = CopySourceGroupRef(append(LayerID(nil), source...))
	default:
		src = CopySourceLayerRef(append(LayerID(nil), source...))
	}
	op := CopyOp{
		Seq: seq, ID: CopyID(g.nextCopy()), Kind: kind, Source: src,
		SourceTexture: sourceTexture, Texts: texts,
		Dest: append(LayerID(nil), dest...), Region: region,
		Timing: CopyTimingCommandCurrent, Status: status,
	}
	g.pushCopyLog(&op)
	if kind == CopyKindTexCopy || kind == CopyKindTexSSCopy {
		g.pushDiag("CGACT", gfxUnimplemented(gfxCodeCopyUnsupported,
			"%s 的像素语义(PASTESPRITE/GETSS)未实现;只记录复制审计项", kind.String()))
		return
	}
	// 目标层纹理改成快照；显示矩形与尺寸按区域记录（CGINFO[SX/SY] 读它）。
	if destNode := g.nodes[string(dest)]; destNode != nil {
		layer := destNode.layer
		layer.Texture = TextureSnapshotRef(op.ID)
		// 区域显示矩形 = 复制块尺寸；整体复制 = 源整幅。
		g.snapshotRegions[op.ID] = region
		if !sourceIsGroup {
			if texture := sourceNode.layer.Texture; texture.Kind == TextureKindAsset {
				g.snapshotFiles[op.ID] = append([]byte(nil), texture.Asset...)
				if size, ok := g.assetSizes[string(texture.Asset)]; ok {
					if display, origin, ok := snapshotRegionDisplay(size, region); ok {
						g.snapshotSizes[op.ID] = display
						if origin != nil {
							g.snapshotOrigins[op.ID] = *origin
						}
					}
				}
			} else if texture.Kind == TextureKindSnapshot {
				g.snapshotSources[op.ID] = texture.CopyID
			}
		}
		layer.DisplayRect = &op.ID
		layer.ResetStatus()
		// COPY=1 复制**图像 + 属性**，COPY2 只复制图像（手册 cg/cgact.html）。
		//
		// 参考在 `kind == CopyKind::Copy` 时调 `copy_attributes`（state.rs:4508-4513
		// → copy_attributes 定义在 state.rs:7335-7352），把 alpha/blend/visible/z/
		// 变换/parts/mask/transition/clip/extra/纹理状态全部从源层搬过来。
		// 漏掉它会让 COPY 退化成 COPY2：立绘差分切换、按钮状态层用 COPY=1
		// 时位置/透明度/混合模式不更新，画面停在旧属性。
		//
		// 注意必须在 `ResetStatus()` **之后**做：copy_attributes 末尾会按复制来的
		// 属性重新刷新状态，所以顺序反了会把刚搬来的状态冲掉。
		if kind == CopyKindCopy && !sourceIsGroup {
			if sourceNode := g.nodes[string(source)]; sourceNode != nil {
				copyLayerAttributes(layer, sourceNode.layer)
			}
		}
		// 新表面 = 干净像素面：旧文本作废。
		g.clearLayerTexts(dest)
	}
	if screenSnapshot != nil {
		g.screenSnapshots[op.ID] = screenSnapshot
	}
}

// cgactTransition 记录 TRANSITION/TRANSITION2（两/三源插值写目标层）。
func (g *GfxState) cgactTransition(from LayerID, to, dst, mask *LayerID, blend int64, blend2 *int64, x, y *float64, isT2 bool) {
	action := ImageActionOtherOf("transition")
	label := "TRANSITION"
	dstSlot := "ID3"
	if isT2 {
		action = ImageActionOtherOf("transition2")
		label = "TRANSITION2"
		dstSlot = "ID4"
	}
	if to == nil {
		g.pushDiag("CGACT", gfxRecoverable(gfxCodeArgMissing, "%s 缺 ID2(第二源)", label))
		return
	}
	if dst == nil {
		g.pushDiag("CGACT", gfxRecoverable(gfxCodeArgMissing, "%s 缺 %s(输出层)", label, dstSlot))
		return
	}
	if isT2 && mask == nil {
		g.pushDiag("CGACT", gfxRecoverable(gfxCodeArgMissing,
			"TRANSITION2 缺 ID3(遮罩);不会降级成 TRANSITION"))
		return
	}
	sources := []LayerID{from, *to}
	if mask != nil {
		sources = append(sources, *mask)
	}
	for _, id := range sources {
		if g.nodes[string(id)] == nil {
			g.pushDiag("CGACT", gfxRecoverable(gfxCodeLayerMissing,
				"%s 源 `%s` 不存在", label, id.Display()))
			return
		}
	}
	if g.nodes[string(*dst)] == nil {
		g.createImage(*dst, TextureRef{Kind: TextureKindNone}, nil)
	}
	if node := g.nodes[string(*dst)]; node != nil && node.layer.IsGroup() {
		g.pushDiag("CGACT", gfxUnimplemented(gfxCodeImageOpUnsupported,
			"%s 输出为图层组:写入组合成纹理的语义未取证", label))
		return
	}
	// 所有源都必须可解析成像素；否则显式跳过，不把输出层标成可执行。
	for _, id := range sources {
		node := g.nodes[string(id)]
		ok := node != nil && !node.layer.IsGroup() && node.layer.hasPixelSource() &&
			node.layer.TextureStatus.Executable
		if !ok {
			if node != nil {
				node.layer.SetTextureStatus(LayerUnimplementedStatus("gfx.imageop.copy_source.unsupported"))
			}
			g.pushDiag("CGACT", gfxUnimplemented(gfxCodeImageOpUnsupported,
				"%s 源 `%s` 无法解析像素: gfx.imageop.copy_source.unsupported", label, id.Display()))
			return
		}
	}
	seq := g.nextTextureSeq()
	targetBase := g.imageTargetBase(*dst)
	setInt := blend
	if setInt < 0 {
		setInt = 0
	} else if setInt > 256 {
		setInt = 256
	}
	source2 := appendOrNil(*to)
	hasSource2 := true
	var source3 LayerID
	var hasSource3 bool
	if mask != nil {
		source3 = *mask
		hasSource3 = true
	}
	op := &ImageOp{
		Seq: seq, Source: append(LayerID(nil), from...),
		Source2: source2, HasSource2: hasSource2, Source3: source3, HasSource3: hasSource3,
		Target:     append(LayerID(nil), *dst...),
		TargetBase: targetBase, Action: action,
		Set: EngineValue{Kind: ValueInt, Int: setInt}, HasSet: true,
		X: x, Y: y,
		// 过渡族不是合并族，层 alpha 不参与它的 lerp（SET 就是混合比例）；
		// 显式写 256 表示恒等，避免下游误用。
		SourceAlpha: 256, TargetAlpha: 256,
		Status: OpExecutableStatus(),
	}
	if blend2 != nil {
		v := *blend2
		if v < 0 {
			v = 0
		} else if v > 256 {
			v = 256
		}
		op.Set2 = EngineValue{Kind: ValueInt, Int: v}
		op.HasSet2 = true
	}
	if g.pixelComposer != nil {
		if g.pixelComposer.applyCurrentImage(op) {
			layer := g.nodes[string(*dst)].layer
			if x == nil && y == nil && !isT2 {
				layer.Kind.Size = &SizeU32{Width: uint32(layer.surface.w), Height: uint32(layer.surface.h)}
				layer.DisplayRect = nil
			}
			layer.AlphaAware = true
			g.clearLayerTexts(*dst)
		} else {
			g.pushDiag("CGACT", gfxRecoverable(gfxCodeImageOpUnsupported, "%s 缺少可用的输入或输出表面", label))
		}
		return
	}
	g.pushImageLog(op)
}

// appendOrNil 返回复制后的路径（空返回 nil）。
func appendOrNil(id LayerID) LayerID {
	if len(id) == 0 {
		return nil
	}
	return append(LayerID(nil), id...)
}

// cgactSwap 交换两层纹理（imageOnly=true 表示 SWAP 的模式 1：不换属性）。
//
// 引擎 FUN_0042f57d 模式 1 只换纹理与 X/Y；模式 2 还换 E/A/T/TA/MODE。
func (g *GfxState) cgactSwap(source, dest LayerID, imageOnly bool) {
	srcNode := g.nodes[string(source)]
	dstNode := g.nodes[string(dest)]
	if srcNode == nil || dstNode == nil {
		g.pushDiag("CGACT", gfxRecoverable(gfxCodeLayerMissing,
			"SWAP 源/目标不存在: `%s` / `%s`", source.Display(), dest.Display()))
		return
	}
	if srcNode.layer.IsGroup() || dstNode.layer.IsGroup() {
		g.pushDiag("CGACT", gfxUnimplemented(gfxCodeCopyUnsupported,
			"图层组 SWAP 语义未取证(仅图像层)"))
		return
	}
	g.flushLayerText(srcNode.layer)
	g.flushLayerText(dstNode.layer)
	src := *srcNode.layer
	dst := *dstNode.layer
	{
		layer := srcNode.layer
		layer.Texture = dst.Texture
		layer.surface, layer.surfaceRev, layer.scaleBase = dst.surface, dst.surfaceRev, dst.scaleBase
		layer.maskTransform = dst.maskTransform
		layer.DisplayRect = dst.DisplayRect
		layer.Kind.Size = dst.Kind.Size
		layer.Fill = dst.Fill
		layer.TextureStatus = dst.TextureStatus
		layer.AlphaAware = dst.AlphaAware
		layer.Transform.X = dst.Transform.X
		layer.Transform.Y = dst.Transform.Y
		layer.RefreshStatus()
	}
	{
		layer := dstNode.layer
		layer.Texture = src.Texture
		layer.surface, layer.surfaceRev, layer.scaleBase = src.surface, src.surfaceRev, src.scaleBase
		layer.maskTransform = src.maskTransform
		layer.DisplayRect = src.DisplayRect
		layer.Kind.Size = src.Kind.Size
		layer.Fill = src.Fill
		layer.TextureStatus = src.TextureStatus
		layer.AlphaAware = src.AlphaAware
		layer.Transform.X = src.Transform.X
		layer.Transform.Y = src.Transform.Y
		layer.RefreshStatus()
	}
	if !imageOnly {
		swapAttrs := func(a *Layer, b *Layer) {
			a.Visible = b.Visible
			a.Alpha = b.Alpha
			a.Blend = b.Blend
			a.Transition = b.Transition
		}
		swapAttrs(srcNode.layer, &dst)
		swapAttrs(dstNode.layer, &src)
	}
	// SWAP/SWAP2 都交换纹理 ⇒ 烘焙文本随表面走。
	srcTexts, srcOK := g.text.Draws[string(source)]
	dstTexts, dstOK := g.text.Draws[string(dest)]
	if srcOK || dstOK {
		delete(g.text.Draws, string(source))
		delete(g.text.Draws, string(dest))
		if srcOK {
			for i := range srcTexts {
				srcTexts[i].Target = append(LayerID(nil), dest...)
			}
			g.textRevisionSeq++
			g.textRevs[string(dest)] = g.textRevisionSeq
			g.text.Draws[string(dest)] = srcTexts
		}
		if dstOK {
			for i := range dstTexts {
				dstTexts[i].Target = append(LayerID(nil), source...)
			}
			g.textRevisionSeq++
			g.textRevs[string(source)] = g.textRevisionSeq
			g.text.Draws[string(source)] = dstTexts
		}
	}
}

// cgactText 记录 CGACT[TEXT=1] 的一次绘制（层表面持久）。
func (g *GfxState) cgactText(target LayerID, set EngineValue, hasSet bool, setStr []byte, x, y *float64, bno *int64) {
	if len(setStr) == 0 {
		// 手册例 25/26 要求 SETSTR；空串 = 无事可画（官方也不写像素）。
		return
	}
	n := g.nodes[string(target)]
	if n == nil {
		g.pushDiag("CGACT", gfxRecoverable(gfxCodeLayerMissing,
			"CGACT[TEXT] 目标层 `%s` 不存在", target.Display()))
		return
	}
	// 组层不能作为文字表面的目标：官方 text 处理器要求目标有可写的像素面
	// （组只有离屏合成结果，没有可追加的字形表面），对此直接拒绝并留诊断
	// （参考 state.rs:4954 的同类守卫）。没有这条，组目标会被当成普通层，
	// 字形挂在组节点上却永远不参与合成 —— 玩家看到的是"这里应该有字但空白"。
	if n.layer.IsGroup() {
		g.pushDiag("CGACT", gfxRecoverable(gfxCodeLayerInvalidID,
			"CGACT[TEXT] 目标层 `%s` 是图层组:官方要求可写像素面,本次绘制跳过", target.Display()))
		return
	}
	style := TextStyle{}
	if g.text != nil && g.text.Slots != nil {
		style = *g.text.Slots.Active()
	}
	draw := TextDraw{
		Target: append(LayerID(nil), target...),
		Bytes:  append([]byte(nil), setStr...),
		Codec:  g.displayCodec,
		Style:  style,
		BNO:    bno,
	}
	if hasSet {
		if n, ok := set.AsInt(); ok {
			draw.Set = n
		}
	}
	if x != nil {
		draw.X = int64(math.Round(*x))
	}
	if y != nil {
		draw.Y = int64(math.Round(*y))
	}
	if g.pixelComposer != nil {
		g.queueLayerText(n.layer, draw)
	} else if g.text.AppendDraw(draw) {
		g.textRevisionSeq++
		g.textRevs[string(target)] = g.textRevisionSeq
	}
	// 往层里画过字，该层就有有效 alpha（官方 mov byte[层+0x86],1）。
	g.nodes[string(target)].layer.AlphaAware = true
}

// cgactImage 记录一次图像加工并做可执行性门禁。
func (g *GfxState) cgactImage(action ImageAction, source LayerID, target *LayerID,
	set EngineValue, hasSet bool, set2 EngineValue, hasSet2 bool, setStr []byte,
	sx, sy, x, y, x2, y2 *float64, regionFromFixed bool) {
	// The audit-only path needs the reference's gaiji lowering because its
	// glyphs have not been rasterized. A live compositor must keep the real
	// MERGE2: it reads the image and all earlier text at this command's
	// position, including a later COPY of the target.
	if g.pixelComposer == nil && g.lowerGlyphChain(action, source, target, set, hasSet, sx, sy, x, y) {
		return
	}

	// 源层缺失时的两种「规格化」动作：SIZE 族与自翻转族可以建出空表面，
	// 其余动作按缺源跳过。
	if g.nodes[string(source)] == nil {
		var explicitSize *SizeU32
		if validLayerScale(sx, sy) {
			explicitSize = &SizeU32{
				Width:  uint32(math.Max(1, math.Round(*sx))),
				Height: uint32(math.Max(1, math.Round(*sy))),
			}
		}
		selfOnly := action.Kind == ImageActionReverse || action.Kind == ImageActionHorizontal ||
			action.Kind == ImageActionVertical
		sizeFromParams := action.IsScale() && explicitSize != nil
		if sizeFromParams || selfOnly {
			// 必须是 SolidBlack1x1 而非 None：可执行判定白名单只收
			// Asset/Snapshot/SolidBlack1x1/Movie。
			g.createImage(source, TextureRef{Kind: TextureKindSolidBlack1x1}, explicitSize)
		}
		if g.nodes[string(source)] == nil {
			g.pushDiag("CGACT", gfxRecoverable(gfxCodeLayerMissing,
				"图像加工源 `%s` 不存在", source.Display()))
			return
		}
	}
	var targetID LayerID
	if target != nil {
		targetID = *target
	} else {
		targetID = source
	}
	if g.nodes[string(targetID)] == nil {
		g.createImage(targetID, TextureRef{Kind: TextureKindSolidBlack1x1}, nil)
	}
	if node := g.nodes[string(targetID)]; node != nil && node.layer.IsGroup() {
		g.pushDiag("CGACT", gfxUnimplemented(gfxCodeImageOpUnsupported,
			"图像加工目标为图层组:写入组合成纹理的语义未取证"))
		return
	}
	explicitTarget := target != nil

	// 可执行性门禁（RENDER 后端按 action 分派像素算法）。
	var status OpStatus
	switch {
	case action.Kind == ImageActionRectPaint || action.Kind == ImageActionRectPaint2 ||
		action.Kind == ImageActionRectPaint3:
		if explicitTarget && string(targetID) != string(source) {
			status = OpUnimplementedStatus("gfx.imageop.id2.unsupported")
		} else {
			status = rectPaintPrecheck(g.nodes[string(source)], set, hasSet, set2, hasSet2, setStr, sx, sy, x, y, x2, y2)
		}
	case action.Kind == ImageActionReverse || action.Kind == ImageActionHorizontal ||
		action.Kind == ImageActionVertical:
		// 只对可解析的基图放行；ID2 与区域变体未测，保持显式跳过。
		if explicitTarget && string(targetID) != string(source) {
			status = OpUnimplementedStatus("gfx.imageop.id2.unsupported")
		} else if x != nil || y != nil || x2 != nil || y2 != nil {
			status = OpUnimplementedStatus("gfx.imageop.region.unsupported")
		} else if srcNode := g.nodes[string(source)]; srcNode == nil ||
			!srcNode.layer.hasPixelSource() ||
			!srcNode.layer.TextureStatus.Executable {
			status = OpUnimplementedStatus("gfx.imageop.copy_source.unsupported")
		} else {
			status = OpExecutableStatus()
		}
	case action.IsScale():
		if !validLayerScale(sx, sy) {
			status = OpUnimplementedStatus("gfx.imageop.size.invalid")
		} else if srcNode := g.nodes[string(source)]; srcNode == nil ||
			!srcNode.layer.hasPixelSource() || !srcNode.layer.TextureStatus.Executable {
			status = OpUnimplementedStatus("gfx.imageop.copy_source.unsupported")
		} else {
			status = OpExecutableStatus()
		}
	case action.IsLayerComposite():
		upper := g.nodes[string(source)]
		lower := g.nodes[string(targetID)]
		if upper == nil || lower == nil ||
			!upper.layer.hasPixelSource() || !lower.layer.hasPixelSource() ||
			!upper.layer.TextureStatus.Executable || !lower.layer.TextureStatus.Executable {
			status = OpUnimplementedStatus("gfx.imageop.copy_source.unsupported")
		} else {
			status = OpExecutableStatus()
		}
	case action.IsInPlaceFilter():
		trimMask := int64(0)
		trimHasMask := false
		if action.IsTrim() && hasSet {
			if n, ok := set.AsInt(); ok {
				trimMask = n
				trimHasMask = true
			}
		}
		if action.IsTrim() && hasSet && !trimHasMask {
			status = OpUnimplementedStatus("gfx.imageop.set.type")
		} else if action.IsTrim() && trimHasMask && (trimMask < 0 || trimMask > 15) {
			status = OpUnimplementedStatus("gfx.imageop.set.range")
		} else if (x != nil || y != nil || x2 != nil || y2 != nil) && !action.IsResize() {
			status = OpUnimplementedStatus("gfx.imageop.region.unsupported")
		} else if srcNode := g.nodes[string(source)]; srcNode == nil ||
			!srcNode.layer.hasPixelSource() || !srcNode.layer.TextureStatus.Executable {
			status = OpUnimplementedStatus("gfx.imageop.copy_source.unsupported")
		} else {
			status = OpExecutableStatus()
		}
	default:
		status = OpUnimplementedStatus("gfx.imageop.unsupported")
	}
	executable := status.Executable

	seq := g.nextTextureSeq()
	// 命令时刻的源基图（源层可能同帧稍后被 CGEND 删除）。
	var sourceTexture TextureRef
	if srcNode := g.nodes[string(source)]; srcNode != nil &&
		srcNode.layer.Texture.Kind != TextureKindNone {
		sourceTexture = srcNode.layer.Texture
	}
	alphaAware := false
	if srcNode := g.nodes[string(source)]; srcNode != nil {
		alphaAware = srcNode.layer.AlphaAware
	}
	sourceAlpha := int16(256) // 官方 [+0x80] 的「不透明」缺省
	if srcNode := g.nodes[string(source)]; srcNode != nil {
		sourceAlpha = srcNode.layer.Alpha
	}
	targetAlpha := int16(256)
	if node := g.nodes[string(targetID)]; node != nil {
		targetAlpha = node.layer.Alpha
	}
	// RECTPAINT/2/3 值 >=2 或 RESIZE 都让该层像素从此带有效 alpha。
	marksAlpha := false
	if action.Kind == ImageActionRectPaint || action.Kind == ImageActionRectPaint2 ||
		action.Kind == ImageActionRectPaint3 {
		if n, ok := set.AsInt(); hasSet && ok && n >= 2 {
			marksAlpha = true
		}
	}
	if action.IsResize() {
		marksAlpha = true
	}

	if executable && g.pixelComposer != nil {
		op := ImageOp{
			Source: source, Target: targetID, Action: action, Set: set, HasSet: hasSet,
			Set2: set2, HasSet2: hasSet2, SetStr: setStr, SX: sx, SY: sy,
			X: x, Y: y, X2: x2, Y2: y2, RegionFromFixed: regionFromFixed,
			AlphaAware: alphaAware, SourceAlpha: sourceAlpha, TargetAlpha: targetAlpha,
			Status: status,
		}
		if !g.pixelComposer.applyCurrentImage(&op) {
			g.pushDiag("CGACT", gfxRecoverable(gfxCodeImageOpUnsupported,
				"%s 无法处理当前表面,保留原像素", action.Name()))
			return
		}
		layer := g.nodes[string(targetID)].layer
		if action.IsScale() || action.IsResize() || action.IsTrim() {
			layer.Kind.Size = &SizeU32{Width: uint32(layer.surface.w), Height: uint32(layer.surface.h)}
			layer.DisplayRect = nil
		}
		layer.AlphaAware = layer.AlphaAware || marksAlpha
		g.clearLayerTexts(targetID)
		return
	}

	// 整层 RECTPAINT* 把 1×1 符号表面变成**实色表面**（EVID-J-02..04）。
	// 记录成 Layer.Fill，后续绘制/文本基面不再依赖后端表面里的加工结果。
	if executable && string(targetID) == string(source) && x == nil && y == nil &&
		x2 == nil && y2 == nil && !regionFromFixed {
		if node := g.nodes[string(source)]; node != nil &&
			node.layer.Texture.Kind == TextureKindSolidBlack1x1 {
			if px, ok := rectPaintFill(action, set.Int, hasSet, node.layer.Fill); ok {
				node.layer.Fill = px
			}
		}
	}
	// RESIZE 同时改写图层矩形：newW = srcW + X + X2、newH = srcH + Y + Y2。
	var resizeBase *SizeU32
	if executable && action.IsResize() {
		if node := g.nodes[string(targetID)]; node != nil {
			w, okW := g.queryLayerSize(node.layer, true)
			h, okH := g.queryLayerSize(node.layer, false)
			if okW && okH && w > 0 && h > 0 {
				resizeBase = &SizeU32{Width: uint32(w), Height: uint32(h)}
			}
		}
	}
	if resizeBase != nil {
		newW := int64(resizeBase.Width)
		newH := int64(resizeBase.Height)
		if x != nil {
			newW += int64(math.Round(*x))
		}
		if x2 != nil {
			newW += int64(math.Round(*x2))
		}
		if y != nil {
			newH += int64(math.Round(*y))
		}
		if y2 != nil {
			newH += int64(math.Round(*y2))
		}
		// 官方 newW/newH <= 0 报错，宽度 > 0x2000 报错。执行失败的 RESIZE 不改矩形。
		if newW >= 1 && newH >= 1 && newW <= 0x2000 {
			if node := g.nodes[string(targetID)]; node != nil {
				size := SizeU32{Width: uint32(newW), Height: uint32(newH)}
				node.layer.Kind = LayerKind{Group: false, Size: &size}
				node.layer.DisplayRect = nil
			}
		}
	}
	g.pushImageLog(&ImageOp{
		Seq: seq, Source: append(LayerID(nil), source...), Target: appendOrNil(targetID),
		SourceTexture: sourceTexture, TargetBase: g.imageTargetBase(targetID),
		Action: action, Set: set, HasSet: hasSet, Set2: set2, HasSet2: hasSet2,
		SetStr: setStr, SX: sx, SY: sy, X: x, Y: y, X2: x2, Y2: y2,
		RegionFromFixed: regionFromFixed, AlphaAware: alphaAware,
		SourceAlpha: sourceAlpha, TargetAlpha: targetAlpha, ResizeBase: resizeBase,
		Status: status,
	})
	if marksAlpha {
		if node := g.nodes[string(source)]; node != nil {
			node.layer.AlphaAware = true
		}
	}
	// SIZE 族把源区域缩放到目标层 ⇒ 目标层的绘制尺寸变为 SX×SY。
	if executable && action.IsScale() && sx != nil && sy != nil && *sx > 0 && *sy > 0 {
		if node := g.nodes[string(targetID)]; node != nil {
			// 缩放尺寸带小数（实测 SY=825.5）：层尺寸按四舍五入后的整数像素。
			size := SizeU32{Width: uint32(math.Round(*sx)), Height: uint32(math.Round(*sy))}
			node.layer.Kind = LayerKind{Group: false, Size: &size}
			// SIZE 写目标矩形后，COPY 矩形不再代表当前层。
			node.layer.DisplayRect = nil
		}
	}
	if !executable {
		// **不**把源/目标层标 texture_status = Unimplemented：未取证的图像加工
		// 只跳过该 op，层仍按已有基图/先前加工结果绘制。
		g.pushDiag("CGACT", gfxUnimplemented(gfxCodeImageOpUnsupported,
			"图像加工 `%s` 未执行: %s;只记录原始参数,保留层现有基图/加工结果继续绘制",
			action.Name(), status.Reason))
	} else {
		// 已执行的图像加工重写目标层像素（引擎命令处理器立即执行）⇒ 目标层
		// 已画文本作废（BT.CGCLEAR 的 RECTPAINT3 SET=0 清标签面正是这条路径）。
		g.clearLayerTexts(targetID)
	}
}

// rectPaintPrecheck 报告 RECTPAINT/2/3 的可执行前置条件（EVID-J-02..05）。
//
// 只放行已取证的组合：原地加工、SET 为整数、无 SET2/SETSTR/SX/SY、区域要么
// 全省略（整张纹理）要么四个坐标齐全、基图为 Asset / 1×1 黑图 / 可执行 COPY
// 产生的快照。ID2、部分区域、组目标等没有像素级证据的组合返回具体 reason。
func rectPaintPrecheck(node *gfxNode, set EngineValue, hasSet bool, set2 EngineValue, hasSet2 bool,
	setStr []byte, sx, sy, x, y, x2, y2 *float64) OpStatus {

	if !hasSet {
		return OpUnimplementedStatus("gfx.imageop.set.missing")
	}
	if _, ok := set.AsInt(); !ok {
		return OpUnimplementedStatus("gfx.imageop.set.type")
	}
	if hasSet2 {
		return OpUnimplementedStatus("gfx.imageop.set2.unsupported")
	}
	if len(setStr) > 0 {
		return OpUnimplementedStatus("gfx.imageop.setstr.unsupported")
	}
	if sx != nil || sy != nil {
		return OpUnimplementedStatus("gfx.imageop.sx.unsupported")
	}
	regionFields := 0
	for _, present := range []bool{x != nil, y != nil, x2 != nil, y2 != nil} {
		if present {
			regionFields++
		}
	}
	if regionFields != 0 && regionFields != 4 {
		return OpUnimplementedStatus("gfx.imageop.region.partial")
	}
	if x != nil && y != nil && x2 != nil && y2 != nil {
		if *x2 < *x || *y2 < *y {
			return OpUnimplementedStatus("gfx.imageop.region.invalid")
		}
	}
	if node == nil {
		return OpUnimplementedStatus("gfx.imageop.target.unsupported")
	}
	if node.layer.IsGroup() {
		return OpUnimplementedStatus("gfx.imageop.target.group")
	}
	if !node.layer.hasPixelSource() {
		return OpUnimplementedStatus("gfx.imageop.texture.none")
	}
	// 先前的未实现加工/复制已经让基图不可信；不在其上叠加填充。
	if !node.layer.TextureStatus.Executable {
		return OpUnimplementedStatus("gfx.imageop.target.unsupported")
	}
	return OpExecutableStatus()
}

// pushCopyLog 追加复制项（超限丢最旧一半并计数）。
func (g *GfxState) pushCopyLog(op *CopyOp) {
	if len(g.copyLog) >= MAXOpLog {
		drop := len(g.copyLog) / 2
		if drop < 1 {
			drop = 1
		}
		g.copyLog = g.copyLog[drop:]
		g.copyLogDropped += uint64(drop)
		g.pushDiag("CGACT", gfxUnimplemented(gfxCodeLogTruncated,
			"复制日志达到上限 %d,最旧项被丢弃", MAXOpLog))
	}
	g.copyLog = append(g.copyLog, *op)
}

// pushImageLog 追加图像加工项，并折叠可被「纯写」动作覆盖的旧项。
func (g *GfxState) pushImageLog(op *ImageOp) {
	// 先打帧号：supersedeImageOp 的「同帧去重」要靠它区分本帧与历史项。
	op.Frame = g.frame
	g.supersedeImageOp(op)
	if len(g.imageLog) >= MAXOpLog {
		drop := len(g.imageLog) / 2
		if drop < 1 {
			drop = 1
		}
		g.imageLog = g.imageLog[drop:]
		g.imageLogDropped += uint64(drop)
		g.pushDiag("CGACT", gfxUnimplemented(gfxCodeLogTruncated,
			"图像日志达到上限 %d,最旧项被丢弃", MAXOpLog))
	}
	g.imageLog = append(g.imageLog, *op)
}

// supersedeImageOp 丢弃被新缩放项完全覆盖的旧缩放项（同源同目标）。
//
// 引擎 CGACT 图像加工是**破坏性立即执行**；本内核不能在命令时刻做像素工作，
// 只能把加工项逐帧重放；若不折叠，立绘缩放/移动每帧追加一条 SIZE ⇒ imageLog
// 线性增长 ⇒ frame() 为每条产出一个 pass ⇒ 渲染耗时随游玩时长线性上升。
//
// 只折叠 SIZE 族与 TRANSITION（纯写：结果只由源与参数决定，不读目标旧像素）；
// RECTPAINT/REVERSE 等以目标旧像素为输入，折叠会改变结果，故一律不折叠。
func (g *GfxState) supersedeImageOp(op *ImageOp) {
	// 幂等改写族（REVERSE/HORIZONTAL/VERTICAL：像素变换只由**当前表面**决定，
	// 不依赖参数变化）在**同一逻辑帧内**同层只该执行一次。
	//
	// 为什么不能沿用「不折叠」的老规则：脚本每帧重发同一条 REVERSE 时，
	// imageLog 跨帧累积 ⇒ 一帧内按累积条数重放 ⇒ `x→255-x` 被执行 N 次。
	// 实测启动期 SPLTRBUF101 累积两条 ⇒ 遮罩像素 `0x00→0xFF→0x01` ⇒
	// 转场覆盖度全错 ⇒ 黑场过渡变成整屏纯黑（原本应是淡入淡出）。
	//
	// 只折叠**同帧**内的重复：跨帧的历史项仍需保留（脚本可能只发一次，
	// 后续帧靠重放维持效果）。
	if op.Action.Kind == ImageActionReverse || op.Action.Kind == ImageActionHorizontal ||
		op.Action.Kind == ImageActionVertical {
		target := op.Target
		if len(target) == 0 {
			target = op.Source
		}
		kept := g.imageLog[:0]
		for i := range g.imageLog {
			old := &g.imageLog[i]
			if old.Frame == op.Frame && old.Action.Kind == op.Action.Kind &&
				string(old.Source) == string(op.Source) {
				oldTarget := old.Target
				if len(oldTarget) == 0 {
					oldTarget = old.Source
				}
				if string(oldTarget) == string(target) {
					continue
				}
			}
			kept = append(kept, *old)
		}
		g.imageLog = kept
		return
	}
	if !op.Action.IsScale() && !(op.Action.Kind == ImageActionOther &&
		(op.Action.OtherName == "transition" || op.Action.OtherName == "transition2")) {
		return
	}
	target := op.Target
	if len(target) == 0 {
		target = op.Source
	}
	// 原地缩放会叠加，不能折叠。
	if string(target) == string(op.Source) {
		return
	}
	kept := g.imageLog[:0]
	for i := range g.imageLog {
		old := &g.imageLog[i]
		oldTarget := old.Target
		if len(oldTarget) == 0 {
			oldTarget = old.Source
		}
		if string(oldTarget) == string(target) && string(old.Source) == string(op.Source) &&
			(old.Action.IsScale() || old.Action.Kind == ImageActionOther) {
			continue
		}
		kept = append(kept, *old)
	}
	g.imageLog = kept
}

// retainImageLog 原地过滤图像日志。
func (g *GfxState) retainImageLog(keep func(*ImageOp) bool) {
	kept := g.imageLog[:0]
	for i := range g.imageLog {
		if keep(&g.imageLog[i]) {
			kept = append(kept, g.imageLog[i])
		}
	}
	g.imageLog = kept
}

// pruneCopyLog 删除满足 remove 的复制项，但保留仍被后续复制/图像加工
// source_texture 引用的快照生产者；屏幕快照的纹理依赖只对**仍存活**的复制项生效。
func (g *GfxState) pruneCopyLog(remove func(*CopyOp) bool) {
	anyHit := false
	for i := range g.copyLog {
		if remove(&g.copyLog[i]) {
			anyHit = true
			break
		}
	}
	if !anyHit {
		return
	}
	// 采集当帧的屏幕快照必须活到 frame() 发射合成 copy。
	keep := make([]bool, len(g.copyLog))
	for i := range g.copyLog {
		c := &g.copyLog[i]
		snapshot := g.screenSnapshots[c.ID]
		keep[i] = !remove(c) || (snapshot != nil && snapshot.Frame == g.frame)
	}
	// 不动点：keep → 存活快照 → 纹理依赖 → 生产者 keep。
	for {
		live := map[CopyID]bool{}
		for i := range g.copyLog {
			if keep[i] {
				live[g.copyLog[i].ID] = true
			}
		}
		needed := map[CopyID]bool{}
		for i := range g.imageLog {
			if g.imageLog[i].SourceTexture.Kind == TextureKindSnapshot {
				needed[g.imageLog[i].SourceTexture.CopyID] = true
			}
		}
		for i := range g.copyLog {
			if !keep[i] {
				continue
			}
			if g.copyLog[i].SourceTexture.Kind == TextureKindSnapshot {
				needed[g.copyLog[i].SourceTexture.CopyID] = true
			}
		}
		for id, snapshot := range g.screenSnapshots {
			if live[id] {
				for tex := range snapshot.SnapshotTextures {
					needed[tex] = true
				}
			}
		}
		changed := false
		for i := range g.copyLog {
			if !keep[i] && needed[g.copyLog[i].ID] {
				keep[i] = true
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	kept := g.copyLog[:0]
	for i := range g.copyLog {
		if keep[i] {
			kept = append(kept, g.copyLog[i])
		}
	}
	g.copyLog = kept
	live := map[CopyID]bool{}
	for i := range g.copyLog {
		live[g.copyLog[i].ID] = true
	}
	// 命令时刻像素提交（BindLayerPixels）不写 copyLog：目标层的快照 ID 只由
	// layer.Texture/DisplayRect 引用。这些快照的元数据（显示矩形/尺寸）必须
	// 与活层同生命周期，否则 CGINFO/ONMOUSE 会在该层存活期间读不到尺寸。
	for _, n := range g.nodes {
		if n == nil || n.layer == nil {
			continue
		}
		if n.layer.Texture.Kind == TextureKindSnapshot {
			live[n.layer.Texture.CopyID] = true
		}
		if n.layer.DisplayRect != nil {
			live[*n.layer.DisplayRect] = true
		}
	}
	for id, snapshot := range g.screenSnapshots {
		if !live[id] && snapshot.Frame != g.frame {
			delete(g.screenSnapshots, id)
		}
	}
	// 快照元数据必须同一生命周期（否则反复开关菜单会让内存随轮次线性增长）。
	for id := range g.snapshotSizes {
		if !live[id] {
			delete(g.snapshotSizes, id)
		}
	}
	for id := range g.snapshotOrigins {
		if !live[id] {
			delete(g.snapshotOrigins, id)
		}
	}
	for id := range g.snapshotFiles {
		if !live[id] {
			delete(g.snapshotFiles, id)
		}
	}
	for id := range g.snapshotSources {
		if !live[id] {
			delete(g.snapshotSources, id)
		}
	}
	for id := range g.snapshotRegions {
		if !live[id] {
			delete(g.snapshotRegions, id)
		}
	}
}

// dropOpsFor 删除被删子树相关的复制/图像项。
//
// 快照是独立纹理：源图层被删后，已完成的复制仍需留给后端物化。目标层被删
// 时不能无条件丢掉复制项 —— 后续 copy 可能以它的快照为 source_texture。
func (g *GfxState) dropOpsFor(removed map[string]LayerID) {
	g.pruneCopyLog(func(c *CopyOp) bool {
		_, ok := removed[string(c.Dest)]
		return ok
	})
	if len(removed) == 0 {
		return
	}
	needed := map[string]bool{}
	// 命令时刻屏幕快照里出现过的层：其加工链决定快照像素，删除不撤销。
	for i := range g.copyLog {
		if g.copyLog[i].Source.Kind == CopySourceLayer {
			if _, ok := removed[string(g.copyLog[i].Source.ID)]; ok {
				needed[string(g.copyLog[i].Source.ID)] = true
			}
		}
	}
	keep := make([]bool, len(g.imageLog))
	for i := range g.imageLog {
		keep[i] = true
	}
	for i := len(g.imageLog) - 1; i >= 0; i-- {
		op := &g.imageLog[i]
		target := op.Target
		if len(target) == 0 {
			target = op.Source
		}
		if _, ok := removed[string(target)]; ok && !needed[string(target)] {
			// 快照成员集合：被删目标若在快照里，它的加工链仍是快照像素来源。
			inSnapshot := false
			for _, snap := range g.screenSnapshots {
				if _, ok := snap.LayerIDs[string(target)]; ok {
					inSnapshot = true
					break
				}
			}
			if inSnapshot {
				needed[string(target)] = true
			} else {
				keep[i] = false
				continue
			}
		}
		if _, ok := removed[string(op.Source)]; ok {
			needed[string(op.Source)] = true
		}
	}
	kept := g.imageLog[:0]
	for i := range g.imageLog {
		if keep[i] {
			kept = append(kept, g.imageLog[i])
		}
	}
	g.imageLog = kept
	g.pruneCopyLog(func(c *CopyOp) bool {
		_, ok := removed[string(c.Dest)]
		return ok
	})
}

// queryLayerSize 返回图层当前表面宽/高（与 CGINFO[SX/SY] 同口径）。
//
// 宽松版本：优先组尺寸 → COPY 矩形 → 显式尺寸 → 纹理自然尺寸；无法确定时
// 返回 ok=false。RESIZE 的基数用它（两轴都要 >0 才继续）。
func (g *GfxState) queryLayerSize(layer *Layer, width bool) (int64, bool) {
	if s := layer.GroupSize(); s != nil {
		if width {
			return int64(s.Width), true
		}
		return int64(s.Height), true
	}
	if layer.DisplayRect != nil {
		if size, ok := g.snapshotDisplaySize(*layer.DisplayRect); ok {
			if width {
				return int64(size.Width), true
			}
			return int64(size.Height), true
		}
	}
	if s := layer.ImageSize(); s != nil {
		if width {
			return int64(s.Width), true
		}
		return int64(s.Height), true
	}
	switch layer.Texture.Kind {
	case TextureKindSolidBlack1x1:
		return 1, true
	case TextureKindNone:
		return 0, true
	case TextureKindAsset:
		if s, ok := g.assetSizes[string(layer.Texture.Asset)]; ok {
			if width {
				return int64(s.Width), true
			}
			return int64(s.Height), true
		}
	case TextureKindSnapshot:
		if s, ok := g.snapshotDisplaySize(layer.Texture.CopyID); ok {
			if width {
				return int64(s.Width), true
			}
			return int64(s.Height), true
		}
	case TextureKindMovie:
		if info, ok := g.movieMetas[string(layer.Texture.Asset)]; ok {
			if width {
				return int64(info.Geometry.Width), true
			}
			return int64(info.Geometry.Height), true
		}
	case TextureKindOffscreen:
		if n := g.nodes[string(layer.Texture.ID)]; n != nil {
			if s := n.layer.GroupSize(); s != nil {
				if width {
					return int64(s.Width), true
				}
				return int64(s.Height), true
			}
		}
	}
	return 0, false
}

// sortedImageOps 返回按 seq 升序的图像/复制混合列表（frame 交错输出用）。
func (g *GfxState) sortedImageOps() []ImageOp {
	out := append([]ImageOp(nil), g.imageLog...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

// glyphChain 是一条外字候选（SIZE2 → MEIDO → MERGE2 数据流）。
type glyphChain struct {
	asset  []byte
	width  uint32
	height uint32
	tint   *uint32
}

// lowerGlyphChain 尝试把一条 CGACT 归约为文本图像字形。
//
// 数据流规则（与参考实现一致，**不看层名**，只看命令形态）：
//  1. `SIZE2/SIZE*` 的源是单个资产、目标是空层（`FILE=""` 的 1×1 黑或未物化），
//     且目标尺寸 ≤256 → 记为字形候选；
//  2. 候选层上的 `MEIDO` → 记 tint（0xRRGGBB）；
//  3. `MERGE2` 的源是候选层、目标存在 → 向目标文本列表追加 `TextDraw.Image`；
//     候选层自身状态不改（可见性仍由脚本 `E` 控制）。
//
// 返回 true 只在第 3 步成立时：此时这条 MERGE2 不应再落进像素管线。
// 第 1/2 步必须返回 false —— 它们仍然要写目标层像素（官方语义如此），
// 只是顺带把候选记下来。
func (g *GfxState) lowerGlyphChain(action ImageAction, source LayerID, target *LayerID,
	set EngineValue, hasSet bool, sx, sy, x, y *float64) bool {
	if action.IsScale() {
		if target == nil {
			return false
		}
		t := string(*target)
		// 重新缩放 = 新数据流：旧候选一律作废（避免保留过期资产）。
		if g.glyphChains != nil {
			delete(g.glyphChains, t)
		}
		if sx == nil || sy == nil {
			return false
		}
		if !(*sx > 0 && *sy > 0 && *sx <= 256 && *sy <= 256) {
			return false
		}
		sn := g.nodes[string(source)]
		if sn == nil || sn.layer.Texture.Kind != TextureKindAsset {
			return false
		}
		tn := g.nodes[t]
		if tn == nil {
			return false
		}
		// 目标必须是"空层"：1×1 符号面或完全没有纹理。
		if tn.layer.Texture.Kind != TextureKindSolidBlack1x1 && tn.layer.Texture.Kind != TextureKindNone {
			return false
		}
		if g.glyphChains == nil {
			g.glyphChains = map[string]glyphChain{}
		}
		g.glyphChains[t] = glyphChain{
			asset:  append([]byte(nil), sn.layer.Texture.Asset...),
			width:  uint32(math.Round(*sx)),
			height: uint32(math.Round(*sy)),
		}
		// 仍记录这条缩放：目标层像素按官方语义参与后续层绘制。
		return false
	}
	if action.IsMeido() {
		// 缺省：未指定 target 时作用源（源=目标）。
		t := string(source)
		if target != nil {
			t = string(*target)
		}
		if chain, ok := g.glyphChains[t]; ok {
			if hasSet {
				if v, ok2 := set.AsInt(); ok2 {
					tint := uint32(v) & 0x00FFFFFF
					chain.tint = &tint
				}
			}
			g.glyphChains[t] = chain
		}
		return false
	}
	if action.Kind == ImageActionMerge2 {
		chain, ok := g.glyphChains[string(source)]
		if !ok {
			return false
		}
		if target == nil {
			return false
		}
		t := string(*target)
		// 目标层不存在时 MERGE2 本身无可见结果：不消费这条链，
		// 交回普通图像加工路径去报 `gfx.layer.missing`。
		if t == string(source) || g.nodes[t] == nil {
			return false
		}
		draw := TextDraw{
			Target: append(LayerID(nil), (*target)...),
			Codec:  g.displayCodec,
			Style:  g.styleSnapshot(),
			Image: &TextImage{
				Asset:  append([]byte(nil), chain.asset...),
				Width:  chain.width,
				Height: chain.height,
				Tint:   chain.tint,
			},
		}
		if x != nil {
			draw.X = int64(math.Round(*x))
		}
		if y != nil {
			draw.Y = int64(math.Round(*y))
		}
		// 与 CGACT[TEXT] 同一落点：候选链产出的字形也是"往目标层画过字"。
		//
		// 官方在这里是**真的把字形像素写进目标层表面**（REA FUN_0042f809 直接在
		// `[层+0x34]+0x90` surface 上执行 MERGE2）。因此除了登记 TextDraw（供
		// 宿主按图像字符画一次），还要把同一条 ImageOp 留在指令日志里，让合成
		// 器按普通图层像素把它画进层表面 —— 两条路径的结果一致，而只登记
		// TextDraw 会让外字在"层被 COPY/快照"时消失（快照取自层像素）。
		if g.text.AppendDraw(draw) {
			g.textRevisionSeq++
			g.textRevs[t] = g.textRevisionSeq
		}
		g.nodes[t].layer.AlphaAware = true
		return true
	}
	// 候选层被**链外**图像加工改写后不能再按"纯资产字形"降级：去掉候选，
	// 后续 MERGE2 照常记录为普通图像加工，不猜被改写后的像素（参考
	// state.rs::lower_glyph_chain 末尾的 glyph_chains.remove）。
	// 链自身的 SIZE2/MEIDO 走上面的分支，不会命中这里。
	if action.IsInPlaceFilter() || action.IsLayerComposite() ||
		action.Kind == ImageActionRectPaint || action.Kind == ImageActionRectPaint2 ||
		action.Kind == ImageActionRectPaint3 {
		if target != nil {
			delete(g.glyphChains, string(*target))
		} else {
			delete(g.glyphChains, string(source))
		}
	}
	return false
}

// styleSnapshot 返回当前激活的文字样式（无文字域时给零值）。
func (g *GfxState) styleSnapshot() TextStyle {
	if g.text != nil && g.text.Slots != nil {
		return *g.text.Slots.Active()
	}
	return TextStyle{}
}
