package rt

import (
	"kizuna/enginego/brand/yuris/diag"
)

// CG / CGEND 的状态生产（对应参考 yu-gfx/src/state.rs 的
// apply_cg / apply_cg_inner / apply_layer_params / apply_cgend / record_mask_op）。
//
// 参数名一律查工程 ysc 表（paramName）；下面的 fallback 槽序表只在会话尚未
// 注入 resolver（纯内核环境）时兜底，槽序取自官方 0.495 ysc.ybn 声明序。

// CG 的官方参数声明序（0.495）。
var cgParamNames = []string{
	"ID", "IDNO", "E", "A", "X", "Y", "Z", "SX", "SY", "TSX", "TSY", "MIPMAP",
	"TEX", "DXBUF", "DXDRAW", "FX", "FY", "FBX", "FBY", "FRX", "FRY", "FRZ",
	"FCX", "FCY", "FEX", "FEY", "FEZ", "FSD", "FMD", "FQU", "FID", "F",
	"REMALLOC", "FILE", "RID", "MID", "MFILE", "T", "TID", "TIDNO", "TA", "MODE",
	"CASH", "LINT", "LINT2",
}

// CGACT 的官方参数声明序（0.495）。
var cgactParamNames = []string{
	"ID", "ID2", "ID3", "ID4", "IDNO", "IDNO2", "IDNO3", "IDNO4", "Z2", "SET",
	"SET2", "SETSTR", "X", "Y", "X2", "Y2", "SX", "SY", "FX", "FY", "FX2", "FY2",
	"FSX", "FSY", "SIZE", "SIZE2", "SIZE3", "SIZE4", "SIZE5", "ROTATION",
	"ROTATION2", "SAIDO", "MEIDO", "SEPIA", "MERGE", "MERGE2", "TRANSITION",
	"TRANSITION2", "XOR", "AND", "TRIM", "RESIZE", "AKARUSA", "MONO", "VERTICAL",
	"HORIZONTAL", "MOSAIC", "BLUR", "BLUR2", "BLUR3", "BLUR4", "BLUR5", "BLUR6",
	"DIFFUSION", "RASTER", "RASTER2", "RASTER3", "REVERSE", "RECTPAINT",
	"RECTPAINT2", "RECTPAINT3", "WHIRLPOOL", "BNO", "TEXT", "COPY", "COPY2",
	"SWAP", "SWAP2", "TEXCOPY", "TEXSSCOPY",
	// 0.290 商业构建在 SIZE 之前多出的 RESIZE 边距别名（DIV-GFX-100）。
	// 只用于无 yscm 表的回退解析；真实工程表的槽序由 SetNameResolver 提供。
	// 追加在末尾不影响 0.495 槽序（旧表用不到这些下标）。
	"LEFT", "RIGHT", "TOP", "BOTTOM",
}

// hasAlphaParam 报告 CG 参数里是否显式给了 A（alpha）。
//
// 官方 REA 0x42a63d..0x42bbef：缺层时无 FILE/RID 一律返回 -1、不建节点，
// **只有显式 A** 是「新建透明缓冲」的信号（DIV-GFX-102）。E/X/Y/MODE 等
// 属性探测不带 A，首屏 483 条 `CG[ID E=0 X Y MODE=0]` 因此不得建鬼层。
func hasAlphaParam(params []gfxParam) bool {
	for i := range params {
		if params[i].Name == "A" {
			return true
		}
	}
	return false
}

// WINDOW 的官方参数声明序（0.495；两个样本工程一致）。
var windowParamNames = []string{
	"NO", "CAPTION", "A", "E", "X", "Y", "Z", "SX", "SY", "WSX", "WSY", "ACTIVE",
	"FULLSCREENBUTTON", "FULLSCREEN", "MINIMIZE", "MAXIMIZE", "MAXMODE", "MINMODE",
	"CLOSEMODE", "FLASH", "FLASHTIME", "CGID", "MENUID", "REGIONID", "DRAGID", "RESIZE",
}

// CGINFO 的官方参数声明序（0.495）。
var cginfoParamNames = []string{
	"ID", "IDNO", "LET", "EXIST", "E", "A", "T", "TID", "TA", "X", "Y", "Z",
	"MODE", "SX", "SY", "FX", "FY", "FBX", "FBY", "FEX", "FEY", "FEZ", "TEX",
	"ONMOUSE", "ONMOUSE2", "ONMOUSE3", "COLOR", "TRIM", "LINT", "LINT2", "MFILE",
}

// CGINFO 字段存在性检查的官方顺序（官方 if/else 链，第一个置位的字段生效）。
//
// 每个字段在官方引擎里是 movzx + test + je next，第一个置位的字段跳到公共
// 写 LET 块后返回 ⇒ **槽号小的先回答**，但不是按声明序（T/TA 在 X/Y 之前）。
// MFILE 未在该链出现，放末尾仅保留既有单字段查询能力。
var cginfoFlagOrder = []string{
	"EXIST", "E", "A", "T", "TID", "TA", "X", "Y", "Z", "MODE", "SX", "SY",
	"FX", "FY", "FBX", "FBY", "FEX", "FEY", "FEZ", "TEX", "ONMOUSE", "ONMOUSE2",
	"ONMOUSE3", "COLOR", "TRIM", "LINT", "LINT2", "MFILE",
}

// cginfoFlagIndex 返回查询字段在官方顺序表里的下标（-1 = 不在表）。
func cginfoFlagIndex(name string) int {
	for i, n := range cginfoFlagOrder {
		if n == name {
			return i
		}
	}
	return -1
}

// cginfoFlagIndex / cginfoFlagOrder 由 QueryCGInfo 与 PASS 2 的信息查询动作共用；
// 顺序表本身就是官方 if/else 链的答案序，不能按声明序重排。

// applyCG 处理 CG 命令（创建/更新图层）。
func (g *GfxState) applyCG(args []ArgValue) {
	var id []byte
	var idno *int64
	var params []gfxParam
	var fileDiags []diag.Diag
	for _, a := range args {
		name := g.paramName("CG", a.Slot)
		if name == "" {
			fileDiags = append(fileDiags, gfxRecoverable(gfxCodeArgMissing,
				"CG 槽 %d 不在 ysc 参数表内", a.Slot))
			continue
		}
		v := EngineValueFromValue(a.Value)
		offset := a.Offset != nil
		switch name {
		case "ID":
			if b, ok := v.AsBytes(); ok {
				id = b
			} else {
				fileDiags = append(fileDiags, gfxArgTypeDiag("CG", "ID", "字符串"))
			}
		case "IDNO":
			if n, ok := v.AsInt(); ok {
				nn := n
				idno = &nn
			} else {
				fileDiags = append(fileDiags, gfxArgTypeDiag("CG", "IDNO", "整数"))
			}
		default:
			params = append(params, gfxParam{Name: name, Value: v, Offset: offset})
		}
	}
	if len(id) == 0 {
		g.pushDiag("CG", gfxRecoverable(gfxCodeArgMissing, "CG 缺 ID(无法定位图层)"))
		return
	}

	file, hasFile := takeFile(params, &fileDiags)
	// CG[FILE=<目录形键>]：键以路径分隔符结尾 ⇒ 它指向一个目录，**不可能**
	// 解码成图片。官方把 FILE 装载失败当作「该层没有图片」，层对象与 SX/SY
	// 表面照旧存在（CGACT[TEXT] 仍写进这块面）。
	//
	// 证据：ERIS 正文层 `ES.GAMEMAIN.TIP.MESW.TX` 的键是脚本运行时拼出的
	// `cgsys/../system/window/`；该目录下只有具体 png，没有名为空的东西。
	//
	// 这里只按**纯字符串**判定（不需要 I/O），退化成 SolidBlack1x1 —— 与
	// CG[FILE=""] 同一表示：「这一次给了 FILE，但没有可用的图片像素」，
	// 表面按 SX/SY 铺开。非目录形的键仍走原资产路径，不做任何猜测。
	//
	// 为什么不用 TextureKindNone：那是「没有纹理来源」的抽象，后端 resolve 直接
	// 拒绝；SolidBlack1x1 两端都已实现「按 SX/SY 铺成显式尺寸的表面」。
	//
	// 也不能退化成「没有 FILE」：那会被下方「无 FILE/RID 且层不存在 ⇒ 官方
	// 返回 -1，不建节点」当成「脚本没给 FILE」，于是层根本不建立、后续
	// CGACT[TEXT] 报目标层不存在。
	emptyFile := hasFile && file.Kind == TextureKindSolidBlack1x1
	dirShapedFile := hasFile && file.Kind == TextureKindAsset && len(file.Asset) > 0 &&
		(file.Asset[len(file.Asset)-1] == '/' || file.Asset[len(file.Asset)-1] == 0x5c)
	if dirShapedFile {
		file = TextureRef{Kind: TextureKindSolidBlack1x1}
		hasFile = true
	}
	trailing := len(id) > 0 && id[len(id)-1] == '/'
	parsed := NormalizePath(id, idno, trailing)
	isDir := parsed.IsDir
	for _, d := range fileDiags {
		g.pushDiag("CG", d)
	}

	existing := g.nodes[string(parsed.Path)]
	if isDir {
		if existing != nil && !existing.layer.IsGroup() {
			g.pushDiag("CG", gfxRecoverable(gfxCodeLayerKind,
				"`%s` 已是图像层,不能当图层组使用", parsed.Path.Display()))
			return
		}
		if existing == nil {
			g.createGroup(parsed.Path)
		}
		if hasFile {
			g.pushDiag("CG", gfxUnimplemented(gfxCodeLayerKind,
				"FILE 只对图像层有效;图层组忽略 FILE"))
		}
		if node := g.nodes[string(parsed.Path)]; node != nil {
			g.applyLayerParams(node.layer, params, true, nil)
		}
		g.recordMaskOp(parsed.Path, params)
		return
	}

	if existing != nil && existing.layer.IsGroup() {
		g.pushDiag("CG", gfxRecoverable(gfxCodeLayerKind,
			"`%s` 已是图层组,不能当图像层使用", parsed.Path.Display()))
		return
	}

	if hasFile && file.Kind == TextureKindAsset && g.emote != nil {
		if existing != nil {
			if live := g.liveEmote(existing.layer); live != nil && live.file == string(file.Asset) {
				g.applyLayerParams(existing.layer, params, false, nil)
				g.recordMaskOp(parsed.Path, params)
				return
			}
		}
		if player, im, ok := g.openEmote(file.Asset); ok {
			if !g.emoteCanBind(string(parsed.Path), player.ResidentBytes()+len(im.Pix)) {
				g.emoteDiag("CG", emoteInvalid, "too many live E-mote surface pixels")
				return // Preserve the former layer instead of silently blanking it.
			}
			if existing == nil {
				g.createImage(parsed.Path, TextureRef{Kind: TextureKindNone}, nil)
				existing = g.nodes[string(parsed.Path)]
			}
			if existing != nil && g.bindEmote(existing.layer, file.Asset, player, im) {
				g.discardLayerText(existing.layer)
				g.clearLayerTexts(parsed.Path)
				g.pruneCopyLog(func(c *CopyOp) bool { return string(c.Dest) == string(parsed.Path) })
				g.retainImageLog(func(op *ImageOp) bool {
					return string(op.Source) != string(parsed.Path) && string(op.Target) != string(parsed.Path)
				})
				g.applyLayerParams(existing.layer, params, false, nil)
				g.recordMaskOp(parsed.Path, params)
				return
			}
		}
	}

	// 官方 CG[FILE] 在命令处理体内同步装载纹理；gfx 不做 I/O，这里在**确认
	// 该层会采用 FILE 之后**登记，由引擎在本 tick 末尾预热。
	if hasFile && file.Kind == TextureKindAsset && len(file.Asset) > 0 &&
		!g.preloaded[string(file.Asset)] {
		g.preloaded[string(file.Asset)] = true
		g.preloadPending = append(g.preloadPending, string(file.Asset))
	}

	if existing == nil {
		// REA（CG 处理体）：层表 lookup 失败时无 FILE/RID 走到 -1，**不建节点**。
		// 只有 FILE（含 "" → 1×1 黑图）或 RID 资源取图才建层。旧实现无条件
		// get-or-create 会留下官方没有的鬼层（DIV-GFX-016）。
		hasRID := findParam(params, "RID") != nil
		if !hasFile {
			if hasRID {
				g.pushDiag("CG", gfxUnimplemented(gfxCodeImageRidUnsupported,
					"CG 仅有 RID 且层不存在:资源图取图 provider 未实现,官方会经资源树建层;本内核不建鬼层"))
				// 官方 RID 分支取图失败即返回，不建节点、不应用属性。
				return
			} else if hasAlphaParam(params) {
				// 无 FILE/RID 但带 **A(alpha)** 是「新建透明缓冲并设属性」，
				// 不是存在性探测：2xx 转场脚本用 `CG[ID=SRCCG A=0]` 建转场
				// 缓冲，随后 `CGACT[SWAP]` 需要两层存在（DIV-GFX-102）。
				//
				// 判据必须收窄到 A：0.495 ERIS 首屏有 483 条
				// `CG[ID E=0 X Y MODE=0]` 禁用按钮探测，官方对缺层一律返回 -1、
				// 不建节点；把「任一状态参数」当建层信号会多出鬼层并破坏
				// snapshot 索引（DIV-GFX-016）。它们都不带 A。
				g.createImage(parsed.Path, TextureRef{Kind: TextureKindSolidBlack1x1}, nil)
			} else {
				// 脚本把 CG[ID=…] 当存在性探测逐帧轮询；官方静默返回 -1。
				// 按层只留一条 Verbose，避免把正常轮询变成 WARN 洪峰。
				if !g.missingCGReported[string(parsed.Path)] {
					g.missingCGReported[string(parsed.Path)] = true
					g.pushDiag("CG", gfxVerbose(gfxCodeLayerMissing,
						"CG 无 FILE/RID 且目标层不存在:官方返回 -1,不建节点"))
				}
				return
			}
		} else {
			// 建层时立刻解析资产像素尺寸：官方的图层矩形（+0x78/+0x7c）就是
			// 「装载成功后的纹理尺寸」。不在这里取的话，rect 保持 nil/0，
			// 之后 `CGINFO[SX/SY]` 与 `ONMOUSE*` 都拿到 0 ⇒ 按钮热区退化成点。
			g.createImage(parsed.Path, file, g.assetSizeFor(file))
		}
	} else if hasFile {
		// **立绘差分切换的路径**：CG[FILE=…] 对已存在的层换图。
		// 手册：FILE 替换只换图，不重置 A/位置等属性；尺寸由官方装载分支
		// 重写（空串 1×1；资产按新图头），这里同步。
		var replacementSize *SizeU32
		if emptyFile {
			replacementSize = &SizeU32{Width: 1, Height: 1}
		} else if file.Kind == TextureKindAsset {
			if s, ok := g.sizedAsset(file.Asset); ok {
				replacementSize = &s
			}
		}
		// A directory-shaped FILE is a transparent backing surface, not a
		// loaded texture. Keep its script-defined extent unless CG specifies
		// a new SX/SY; otherwise the name/body can shrink to the 1x1 sentinel.
		resetsSize := emptyFile || file.Kind == TextureKindAsset
		if node := g.nodes[string(parsed.Path)]; node != nil {
			layer := node.layer
			if g.emote != nil {
				delete(g.emote.players, string(parsed.Path))
			}
			delete(g.glyphChains, string(parsed.Path))
			g.discardLayerText(layer)
			layer.Texture = file
			layer.surface, layer.scaleBase, layer.maskTransform = nil, TextureRef{}, 0
			// 换图 = 新表面：此前的 COPY 矩形随旧表面作废。
			layer.DisplayRect = nil
			if resetsSize {
				layer.Kind = LayerKind{Group: false, Size: replacementSize}
			}
			// 目录形 FILE 换图同样是「没有图片像素」：画布必须透明
			// （DIV-GFX-084）；其余情况沿用官方「换图清 fill」语义。
			if dirShapedFile {
				px := [4]uint8{0, 0, 0, 0}
				layer.Fill = &px
			} else {
				layer.Fill = nil
			}
			// 新纹理没有旧快照/图像加工的状态；属性随后重算。
			layer.ResetStatus()
		}
		// 旧快照/图像加工随旧纹理作废。若后续 copy 仍以旧快照为
		// source_texture，保留生产者（见 pruneCopyLog）。
		g.pruneCopyLog(func(c *CopyOp) bool { return string(c.Dest) == string(parsed.Path) })
		g.retainImageLog(func(op *ImageOp) bool {
			return string(op.Source) != string(parsed.Path) &&
				(len(op.Target) == 0 || string(op.Target) != string(parsed.Path))
		})
		// 新纹理 = 干净像素面：之前 CGACT[TEXT] 的绘制项随之作废。
		g.clearLayerTexts(parsed.Path)
	}

	// 单轴 SX/SY 的缺省轴要取 COPY 区域矩形（官方读 +0x78/+0x7c 的当前值），
	// 不能取 COPY 前遗留的 ImageSize。这里把「有矩形但解析不出」也保留成
	// 权威状态（ok=false 时不上报尺寸）。
	var copyRect *SizeU32
	var hasCopyRect bool
	if node := g.nodes[string(parsed.Path)]; node != nil && node.layer.DisplayRect != nil {
		hasCopyRect = true
		if size, ok := g.snapshotDisplaySize(*node.layer.DisplayRect); ok {
			copyRect = &size
		}
	}
	if node := g.nodes[string(parsed.Path)]; node != nil {
		g.applyLayerParams(node.layer, params, false, copyRectWithState(copyRect, hasCopyRect))
	}
	// 目录形 FILE 退化的空白画布必须**透明**（DIV-GFX-084）：它是 CGACT[TEXT]
	// 的写字面，不是黑幕。用 fill = [0,0,0,0] 与 CG[FILE=""] 的不透明黑区分开
	// —— 后者的用途是黑幕/遮挡板，靠 A 淡入淡出，不能透明。
	if dirShapedFile {
		if node := g.nodes[string(parsed.Path)]; node != nil && node.layer.Fill == nil {
			px := [4]uint8{0, 0, 0, 0}
			node.layer.Fill = &px
		}
	}
	g.recordMaskOp(parsed.Path, params)
}

// copyRectState 是 COPY/COPY2 目标矩形的权威当前值。
//
//   - present=true 且 size 非 nil：区域矩形已知（单轴 SX/SY 的缺省轴取它）；
//   - present=true 且 size 为 nil：该层有 COPY 矩形但当前解析不出（源 0×0/
//     资产未注入），缺省轴不得回落到 COPY 前的旧 ImageSize；
//   - present=false：没有 COPY 矩形，按 ImageSize/构造默认。
type copyRectState struct {
	present bool
	size    *SizeU32
}

func copyRectWithState(size *SizeU32, present bool) *copyRectState {
	return &copyRectState{present: present, size: size}
}

// applyLayerParams 应用 CG 属性参数。
//
// copyRect 是 COPY/COPY2 目标矩形的权威当前值（见 copyRectState）。
func (g *GfxState) applyLayerParams(layer *Layer, params []gfxParam, isGroup bool, copyRect *copyRectState) {
	var diags []diag.Diag
	// 每次属性更新都从「本组参数」重新判定；纹理级状态保留（CGACT 之后仍有效）。
	layer.ParamStatus = LayerExecutableStatus()
	var sx, sy *int64
	affineTouched := false
	effectFieldsBefore := layer.Transform.Affine.HasUnimplementedEffectFields()

	for i := range params {
		p := &params[i]
		name := p.Name
		// offset = 「相对当前值」而不是赋值。官方编码：0 = 赋值、1 = +=、
		// 2 = -=；-= 在 VM 里已把值取负，所以消费侧一律按「当前值 + v」处理。
		//
		// 按赋值处理会出错：脚本先用绝对位置写 X，随后用 X+= 补偿旋转画布，
		// 赋值语义会把位置清成补偿值本身；A-=8 若当加法会把 256 一路加到 512
		//（实测读档幕布淡不掉）。
		switch name {
		case "FILE", "ID", "IDNO":
		case "E":
			if n, ok := p.Value.AsInt(); ok {
				layer.Visible = n != 0
			} else {
				diags = append(diags, gfxRecoverable(gfxCodeArgType, "参数 `E` 期望整数"))
			}
		case "A":
			n, ok := p.Value.AsInt()
			if !ok {
				diags = append(diags, gfxRecoverable(gfxCodeArgType, "参数 `A` 期望整数"))
				break
			}
			next := n
			if p.Offset {
				next = int64(layer.Alpha) + n
			}
			if next < int16Min || next > int16Max {
				diags = append(diags, gfxRecoverable(gfxCodeArgType,
					"参数 `A=%d` 超出 s16 存储范围", next))
				break
			}
			layer.Alpha = int16(next)
		case "X":
			// X/Y 读**浮点**（as_f64），Z/SX/SY 取整（as_px）。位置保留亚像素：
			// 取整会把慢速移动量化成「一帧不动、下一帧跳 1px」的阶梯。
			v, ok := p.Value.AsF64()
			if !ok {
				diags = append(diags, gfxRecoverable(gfxCodeArgType, "参数 `X` 期望数值"))
				break
			}
			if p.Offset {
				layer.Transform.X += v
			} else {
				layer.Transform.X = v
			}
		case "Y":
			v, ok := p.Value.AsF64()
			if !ok {
				diags = append(diags, gfxRecoverable(gfxCodeArgType, "参数 `Y` 期望数值"))
				break
			}
			if p.Offset {
				layer.Transform.Y += v
			} else {
				layer.Transform.Y = v
			}
		case "Z":
			n, ok := p.Value.AsPx()
			if !ok {
				diags = append(diags, gfxRecoverable(gfxCodeArgType, "参数 `Z` 期望数值"))
				break
			}
			if p.Offset {
				layer.Z += n
			} else {
				layer.Z = n
			}
		case "SX":
			v, ok := p.Value.AsPx()
			if ok {
				sx = &v
			}
		case "SY":
			v, ok := p.Value.AsPx()
			if ok {
				sy = &v
			}
		case "TEX":
			// TEX：表面类型码。CG 写入、CGINFO[TEX] 读回的是**图层种类**
			//（1=图像，2=组），不是这里的写入值。官方 CG[TEX=1] 是「空层转
			// 图像层」的动作，其它值无副作用；保留原值仅供审计/JSON。
			if n, ok := p.Value.AsInt(); ok {
				layer.Extra["TEX"] = EngineValue{Kind: ValueInt, Int: n}
				layer.Tex = n
			} else {
				diags = append(diags, gfxRecoverable(gfxCodeArgType, "参数 `TEX` 期望整数"))
			}
		case "MODE":
			n, ok := p.Value.AsInt()
			if !ok {
				diags = append(diags, gfxRecoverable(gfxCodeArgType, "参数 `MODE` 期望整数"))
				break
			}
			if m, ok := BlendModeFromCode(n); ok {
				layer.Blend = m
				switch m.Confidence() {
				case BlendConfidenceConfirmed, BlendConfidenceLikely, BlendConfidenceUnsupported:
					// 官方无实现（手册名仅文档）⇒ 内核按通常路径绘制，层仍可执行；
					// 不是「待取证」，所以不挂诊断。
				case BlendConfidenceUnverified:
					layer.MarkParamUnimplemented("gfx.blend.unverified")
					diags = append(diags, gfxUnimplemented(gfxCodeBlendUnverified,
						"MODE=%d(%s) 固定管线状态已取证,语义未对拍", n, m.Name()))
				case BlendConfidenceUnimplemented:
					layer.MarkParamUnimplemented("gfx.blend.unsupported")
					diags = append(diags, gfxUnimplemented(gfxCodeBlendUnsupported,
						"MODE=%d(%s) 着色器路径未取证", n, m.Name()))
				}
			} else {
				layer.Extra["MODE"] = EngineValue{Kind: ValueInt, Int: n}
				layer.MarkParamUnimplemented("gfx.blend.unsupported")
				diags = append(diags, gfxUnimplemented(gfxCodeBlendUnsupported,
					"MODE=%d 超出手册 0..18", n))
			}
		case "T", "TA":
			n, ok := p.Value.AsInt()
			if !ok {
				diags = append(diags, gfxRecoverable(gfxCodeArgType, "参数 `%s` 期望整数", name))
				break
			}
			if n < int16Min || n > int16Max {
				diags = append(diags, gfxRecoverable(gfxCodeArgType,
					"参数 `%s=%d` 超出 s16 存储范围", name, n))
				break
			}
			if layer.Transition == nil {
				t := DefaultTransition()
				layer.Transition = &t
			}
			if name == "T" {
				layer.Transition.T = int16(n)
			} else {
				layer.Transition.TA = int16(n)
			}
		case "TIDNO":
			// TIDNO：TID 拷入缓冲后追加常量 "." 再 __ultoa 基数 10 ⇒ 查表键 =
			// TID + "." + N。与 IDNO 同型（DIV-GFX-030 fixed）。
			if n, ok := p.Value.AsInt(); ok {
				if layer.Transition == nil {
					t := DefaultTransition()
					layer.Transition = &t
				}
				nn := n
				layer.Transition.TIDNo = &nn
			} else {
				diags = append(diags, gfxRecoverable(gfxCodeArgType, "参数 `TIDNO` 期望整数"))
			}
		case "TID":
			b, ok := p.Value.AsBytes()
			if !ok {
				diags = append(diags, gfxRecoverable(gfxCodeArgType, "参数 `TID` 期望字符串"))
				break
			}
			if layer.Transition == nil {
				t := DefaultTransition()
				layer.Transition = &t
			}
			// 空串直接跳过配对查询；脚本 TID="" 的意图是「结束过渡/初始化」。
			if len(b) == 0 {
				t := layer.Transition
				t.TID = nil
				t.TIDRaw = []byte{}
				t.TIDNo = nil
			} else {
				layer.Transition.TIDRaw = append([]byte(nil), b...)
			}
		case "MID":
			b, ok := p.Value.AsBytes()
			if !ok {
				diags = append(diags, gfxRecoverable(gfxCodeArgType, "参数 `MID` 期望字符串"))
				break
			}
			// 与 TID 同法：空串 = 不设置外部掩码。真正的 mask 合成由
			// recordMaskOp 按 REA 记录为 mask_alpha 合成 op（命令序执行）。
			if len(b) == 0 {
				layer.Mask = nil
			} else {
				m := NormalizePath(b, nil, false).Path
				layer.Mask = &m
			}
		case "RID":
			// RID：资源图 ID —— 与 FILE 并列的另一条取图路径。本内核没有资源
			// （PSB/E-mote）provider ⇒ 显式挂号，不当作「非视觉参数」。
			layer.Extra["RID"] = p.Value
			layer.MarkParamUnimplemented("gfx.image.rid.unsupported")
			diags = append(diags, gfxUnimplemented(gfxCodeImageRidUnsupported,
				"`RID` 资源图取图路径未实现(缺资源 provider)"))
		case "LINT", "LINT2":
			// 引擎存成 i64 图层字段，脚本注释是「レイヤにボタン番号格納」——
			// 把按钮号写进图层，供引擎点击命中时回读。本内核没有「图层→按钮号」
			// 命中链，脚本可见行为由按钮层几何 + ONMOUSE 查询承担 ⇒ 原样留档。
			layer.Extra[name] = p.Value
			diags = append(diags, gfxVerbose(gfxCodeParamNonVisual,
				"参数 `%s` 是已识别的非视觉留档(不改像素/几何)", name))
		case "REMALLOC", "TSX", "TSY", "MFILE", "CASH", "DXDRAW", "MIPMAP", "DXBUF":
			// 引擎 CG 处理体**从不读取**这些槽位（全量扫描确认）⇒ 只把它们当
			// 合法参数接受并留档，不报「未分类」。留一条 Verbose 便于审计，
			// 但不升级为 WARN（每帧数万次 CG 会让日志爆炸）。
			layer.Extra[name] = p.Value
			diags = append(diags, gfxVerbose(gfxCodeParamNonVisual,
				"参数 `%s` 是非视觉留档(引擎不读取该槽位)", name))
		case "FX", "FY":
			// FX/FY 与 X/Y 是**同一物理量的两种单位**：CG[X=n] 写 +0x68=n、
			// +0x1b0=n*100；CG[FX=n] 写 +0x1b0=n、+0x68=n/100。内核的
			// Transform.X/Y 是像素口径，所以这里除 100。
			v, ok := p.Value.AsF64()
			if !ok {
				diags = append(diags, gfxRecoverable(gfxCodeArgType, "参数 `%s` 期望数值", name))
				break
			}
			affineTouched = true
			v = v / 100.0
			if name == "FX" {
				if p.Offset {
					layer.Transform.X += v
				} else {
					layer.Transform.X = v
				}
			} else if p.Offset {
				layer.Transform.Y += v
			} else {
				layer.Transform.Y = v
			}
		case "FBX", "FBY", "FCX", "FCY", "FEX", "FEY", "FEZ", "FRX", "FRY", "FRZ":
			v, ok := p.Value.AsF64()
			if !ok {
				diags = append(diags, gfxRecoverable(gfxCodeArgType, "参数 `%s` 期望数值", name))
				break
			}
			slot := affineSlot(&layer.Transform.Affine, name)
			if slot == nil {
				diags = append(diags, gfxRecoverable(gfxCodeParamNonVisual,
					"参数 `%s` 没有对应的仿射字段", name))
				break
			}
			affineTouched = true
			if p.Offset {
				*slot += v
			} else {
				*slot = v
			}
		case "FSD", "FMD", "FQU", "F":
			n, ok := p.Value.AsInt()
			if !ok {
				diags = append(diags, gfxRecoverable(gfxCodeArgType, "参数 `%s` 期望整数", name))
				break
			}
			// 引擎字段宽度：FSD/FMD = i32、FQU = i8、F = i16。超宽按引擎截断。
			affineTouched = true
			a := &layer.Transform.Affine
			switch name {
			case "FSD":
				v := int32(n)
				if p.Offset {
					a.SD += v
				} else {
					a.SD = v
				}
			case "FMD":
				v := int32(n)
				if p.Offset {
					a.MD += v
				} else {
					a.MD = v
				}
			case "FQU":
				// FQU 引擎**不走算子**（直接赋值）。
				a.QU = int8(n)
			default:
				v := int16(n)
				if p.Offset {
					a.Flags += v
				} else {
					a.Flags = v
				}
			}
		case "FID":
			// FID：滤镜图像 ID（字符串），引擎写进图层 +0x210 缓冲区（与 MID
			// 共用同一块缓冲）。本内核的 MID 外部掩码链路本身未取证，这里留档。
			layer.Extra["FID"] = p.Value
		default:
			layer.Extra[name] = p.Value
			diags = append(diags, gfxUnimplemented(gfxCodeParamNonVisual,
				"参数 `%s` 已原样保留,视觉语义未分类", name))
		}
	}

	// TID/TIDNO 可能在同一命令里以任意窗口顺序到达；按官方语义在参数处理
	// 完后统一重建查表键：TID + "." + N（空 TID = 无配对）。
	if layer.Transition != nil && layer.Transition.TIDRaw != nil {
		t := layer.Transition
		if len(t.TIDRaw) == 0 {
			t.TID = nil
		} else {
			p := NormalizePath(t.TIDRaw, t.TIDNo, false).Path
			t.TID = &p
		}
	}

	// 持久字段重算：本命令没重复给 FX/MID/MODE 时，旧值仍可能让本层不可执行。
	// （诊断只在参数出现时发，避免每帧重复计数。）
	if _, ok := layer.Extra["MODE"]; ok {
		layer.MarkParamUnimplemented("gfx.blend.unsupported")
	} else {
		switch layer.Blend.Confidence() {
		case BlendConfidenceUnverified:
			layer.MarkParamUnimplemented("gfx.blend.unverified")
		case BlendConfidenceUnimplemented:
			layer.MarkParamUnimplemented("gfx.blend.unsupported")
		}
	}
	// 普通图层几何已实现：x0=X-0.5、y0=Y-0.5、w=(FBX/10000)*tileW。
	// FRX/FRY 全二进制无绘制读取，FCX/FCY 平移相消 ⇒ 不再整层丢弃。仅当层
	// 带主窗口/滤镜字段（rz/ex/ey/sd/md/flags）时留一条**可恢复**诊断。
	if affineTouched && !effectFieldsBefore && layer.Transform.Affine.HasUnimplementedEffectFields() {
		diags = append(diags, gfxRecoverable(gfxCodeAffineEffect,
			"仿射几何已实现;该层带主窗口/滤镜字段(rz/ex/ey/sd/md/F),普通绘制按 no-op"))
	}

	if isGroup {
		current := layer.GroupSize()
		sxV := sx
		syV := sy
		if sxV == nil && current != nil {
			w := int64(current.Width)
			sxV = &w
		}
		if syV == nil && current != nil {
			h := int64(current.Height)
			syV = &h
		}
		if sxV != nil && syV != nil {
			if *sxV >= 0 && *syV >= 0 {
				size := SizeU32{Width: uint32(*sxV), Height: uint32(*syV)}
				layer.Kind = LayerKind{Group: true, Size: &size}
			} else {
				diags = append(diags, gfxRecoverable(gfxCodeArgType,
					"图层组 SX=%d SY=%d 超出 u32 范围", *sxV, *syV))
			}
		}
	} else {
		if sx != nil {
			layer.Extra["SX"] = EngineValue{Kind: ValueInt, Int: *sx}
		}
		if sy != nil {
			layer.Extra["SY"] = EngineValue{Kind: ValueInt, Int: *sy}
		}
		// 引擎层矩形 +0x78/+0x7c 是**绘制目标尺寸**，绘制体按矩形缩放纹理。
		// 现按官方矩形语义直接保存：缺省轴取当前层矩形（COPY 目标取区域矩形，
		// 其余取 ImageSize）；两轴都没有时才用引擎构造默认 1。
		//
		// **没有 SX/SY 的纯属性 CG 不得改矩形**：current 只在显式尺寸写入时
		// 参与缺省轴计算。否则按钮状态层的属性更新会把 COPY 区域尺寸写进
		// ImageSize，把源尺寸快照压扁（DIV-GFX-077 的回归）。
		var current *SizeU32
		if sx != nil || sy != nil {
			if copyRect != nil && copyRect.present {
				current = copyRect.size // nil = 有矩形但解析不出（权威空）
			} else if layer.ImageSize() != nil {
				current = layer.ImageSize()
			}
		}
		var w, h *int64
		if sx != nil {
			w = sx
		} else if current != nil {
			x := int64(current.Width)
			w = &x
		}
		if sy != nil {
			h = sy
		} else if current != nil {
			x := int64(current.Height)
			h = &x
		}
		if w != nil && h != nil {
			if *w >= 0 && *h >= 0 && *w <= uint32Max && *h <= uint32Max {
				size := SizeU32{Width: uint32(*w), Height: uint32(*h)}
				layer.Kind = LayerKind{Group: false, Size: &size}
				// 显式尺寸覆盖 COPY 矩形（官方 CG[SX/SY] 直接写 +0x78/+0x7c）。
				layer.DisplayRect = nil
			} else {
				diags = append(diags, gfxRecoverable(gfxCodeArgType,
					"图像层 SX=%d SY=%d 超出 u32 范围", *w, *h))
			}
		} else if w != nil || h != nil {
			// 引擎只写给定轴，另一轴保持构造默认 1。不把整层判不可执行，只留诊断。
			ww, hh := int64(1), int64(1)
			if w != nil {
				ww = *w
			}
			if h != nil {
				hh = *h
			}
			if ww >= 0 && hh >= 0 {
				size := SizeU32{Width: uint32(ww), Height: uint32(hh)}
				layer.Kind = LayerKind{Group: false, Size: &size}
				layer.DisplayRect = nil
				diags = append(diags, gfxRecoverable(gfxCodeImageSizeUnsupported,
					"图像层只给 SX/SY 之一:缺省轴按引擎层构造默认 1"))
			} else {
				diags = append(diags, gfxRecoverable(gfxCodeArgType,
					"图像层 SX=%d SY=%d 超出 u32 范围", ww, hh))
			}
		}
	}
	layer.RefreshStatus()
	for _, d := range diags {
		g.pushDiag("CG", d)
	}
}

// 引擎字段宽度边界（s16 / u32）。
const (
	int16Min  = -1 << 15
	int16Max  = 1<<15 - 1
	uint32Max = 1<<32 - 1
)

// recordMaskOp 记录 CG[MID] 的官方语义（REA 0x42a801..0x42a8a4）：
// 解析 mask 层 → 宽高必须相等 → 逐像素 target[+0x90].a = mask[+0x90].r →
// 置 target +0x86=1。这里记录成 mask_alpha 合成 op，由后端在命令序位置执行。
func (g *GfxState) recordMaskOp(target LayerID, params []gfxParam) {
	maskRaw, ok := findParamStr(params, "MID")
	if !ok || len(maskRaw) == 0 {
		return
	}
	maskPath := NormalizePath(maskRaw, nil, false).Path
	targetNode := g.nodes[string(target)]
	if targetNode == nil {
		return
	}
	targetIsGroup := targetNode.layer.IsGroup()
	targetSize := targetNode.layer.ImageSize()
	targetAlpha := targetNode.layer.Alpha
	if targetIsGroup {
		g.pushDiag("CG", gfxRecoverable(gfxCodeMaskUnsupported,
			"组图层 MID:组合成表面的 alpha 写入路径未实现;基图继续绘制"))
		return
	}
	var maskTexture TextureRef
	if n := g.nodes[string(maskPath)]; n != nil && n.layer.Texture.IsAssetLike() {
		maskTexture = n.layer.Texture
	}
	status := OpExecutableStatus()
	if maskTexture.Kind == TextureKindNone {
		status = OpUnimplementedStatus("gfx.mask.source.unsupported")
	} else if targetSize != nil {
		if maskNode := g.nodes[string(maskPath)]; maskNode != nil {
			if maskSize := maskNode.layer.ImageSize(); maskSize != nil && *targetSize != *maskSize {
				status = OpUnimplementedStatus("gfx.mask.size.mismatch")
			}
		}
	}
	seq := g.nextTextureSeq()
	sourceAlpha := int16(256)
	if n := g.nodes[string(maskPath)]; n != nil {
		sourceAlpha = n.layer.Alpha
	}
	targetBase := g.imageTargetBase(target)
	targetCopy := append(LayerID(nil), target...)
	op := &ImageOp{
		Seq:           seq,
		Source:        maskPath,
		SourceTexture: maskTexture,
		TargetBase:    targetBase,
		Target:        targetCopy,
		Action:        ImageActionOtherOf("mask_alpha"),
		SourceAlpha:   sourceAlpha,
		TargetAlpha:   targetAlpha,
		Status:        status,
	}
	if status.Executable && g.pixelComposer != nil {
		if !g.pixelComposer.applyCurrentImage(op) {
			g.pushDiag("CG", gfxRecoverable(gfxCodeMaskUnsupported, "MID 缺少同尺寸像素面;基图继续绘制"))
			return
		}
	} else {
		g.pushImageLog(op)
	}
	if status.Executable {
		if node := g.nodes[string(target)]; node != nil {
			// 官方 0x42a8a4: mov byte[层+0x86],1。
			node.layer.AlphaAware = true
		}
	} else {
		g.pushDiag("CG", gfxRecoverable(gfxCodeMaskUnsupported,
			"MID 未合成(%s);基图继续绘制", status.Reason))
	}
}

// imageTargetBase 冻结命令时刻目标层的基面状态（见 ImageTargetBase）。
func (g *GfxState) imageTargetBase(target LayerID) *ImageTargetBase {
	n := g.nodes[string(target)]
	if n == nil {
		return nil
	}
	return &ImageTargetBase{
		Texture: n.layer.Texture,
		Fill:    n.layer.Fill,
		Size:    n.layer.ImageSize(),
	}
}

// applyCGEnd 删除图层（递归子树）。
func (g *GfxState) applyCGEnd(args []ArgValue) {
	var id []byte
	var idno *int64
	for _, a := range args {
		name := g.paramName("CGEND", a.Slot)
		switch name {
		case "ID":
			if b, ok := a.Value.AsStr(); ok {
				id = b
			}
		case "IDNO":
			if n, ok := a.Value.AsInt(); ok {
				nn := n
				idno = &nn
			}
		}
	}
	if len(id) == 0 {
		g.pushDiag("CGEND", gfxRecoverable(gfxCodeArgMissing, "CGEND 缺 ID"))
		return
	}
	parsed := NormalizePath(id, idno, len(id) > 0 && id[len(id)-1] == '/')
	if PathIsRoot(parsed.Path) {
		g.pushDiag("CGEND", gfxRecoverable(gfxCodeLayerInvalidID, "不能删除根 `:/`"))
		return
	}
	if g.nodes[string(parsed.Path)] == nil {
		// 幂等删除：后置条件「该层不存在」已成立，与成功等价。脚本侧是无条件
		// 清理；按 Recoverable 报会在演出期刷出上千条无意义 WARN。
		g.pushDiag("CGEND", gfxVerbose(gfxCodeLayerAlreadyAbsent,
			"删除本就不存在的图层 `%s`(幂等空操作)", parsed.Path.Display()))
		return
	}
	removed := g.removeSubtree(parsed.Path)
	g.dropOpsFor(removed)
	// 文本层被删除 ⇒ 已提交字形 / CGACT[TEXT] 绘制项一并清（层表面消失）。
	anyText := false
	for k := range g.text.Draws {
		if _, ok := removed[k]; ok {
			anyText = true
			break
		}
	}
	if anyText {
		for k := range removed {
			delete(g.text.Draws, k)
			delete(g.textRevs, k)
		}
	}
	if g.textSurface.hasLayer {
		if _, ok := removed[string(g.textSurface.layer)]; ok {
			// 修订号必须继续单调，否则层重建后布局投影缓存会命中旧层同号项。
			rev := g.textSurface.rev + 1
			g.textSurface = textSurfaceState{rev: rev}
			g.textPending = nil
			g.textLayoutProj = nil
		}
	}
	if string(parsed.Path) == string(g.w0()) && g.nodes[string(g.w0())] == nil {
		// W0 是相对路径的默认基目录；删掉后立刻重建，保证后续相对 ID 可用。
		g.ensureW0()
	}
}

// Value.AsStr 是取字符串的便捷方法（原字节）。
func (v Value) AsStr() ([]byte, bool) {
	if v.Kind == ValueStr {
		return v.Str, true
	}
	return nil, false
}
