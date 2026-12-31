package rt

import (
	"sort"

	"kizuna/enginego/brand/yuris/diag"
)

// 帧契约（对应参考 yu-gfx/src/frame.rs 的 CompositorFrame / ScreenSnapshot
// 与 state.rs 的 frame()）。
//
// 设计约束：
//   - 字段顺序固定、无散列表迭代序、无墙钟/线程/绝对路径；
//   - 纹理是资产 key/离屏句柄，不是字节；
//   - alpha/颜色/几何保留引擎单位（A 0..256、X/Y i64、滤镜参数原值）；
//   - Layers 是完整状态快照（含不可见层），Passes 是绘制列表。

// ColorSpace 是混合颜色空间（D3D9 未开 sRGB 写，混合发生在存储值空间）。
type ColorSpace int

const (
	// ColorSpaceGammaEncodedSrgb8 是 8-bit sRGB 编码存储、gamma 空间混合。
	ColorSpaceGammaEncodedSrgb8 ColorSpace = iota
)

// AsStr 返回 JSON 名。
func (c ColorSpace) AsStr() string { return "gamma_encoded_srgb8" }

// TextRun 是一段已布局的文字（交给 Flutter 用平台字体画）。
//
// 这与 GfxTextState 的文字绘制项是不同口径：这里是**扁平化投影**（供宿主
// 一次性画完），TextDraw 是引擎语义的持久绘制项。
type TextRun struct {
	// ID 是文本层 ID（TEXT[ID=...]；空 = 默认层）。
	ID LayerID
	// Bytes 是 CP932 原始字节（引擎文本缓冲原样）。
	Bytes []byte
	// Flags 是 _TEXT_FLAG 控制字节流；nil = 宿主尚未同步引擎状态。
	Flags []byte
	// Style 是当前字体属性（最近一次 FONT 快照；诊断用）。
	Style TextStyle
	// Origin 是文本层原点（nil = 未定位）。
	Origin *[2]int64
	// Frame 是该段来自的事件帧号。
	Frame uint64
	// ---- 宿主协议扁平字段（session 只读这些）----
	// Text 是已解码文本（host 直接画）。
	Text string
	X, Y int32
	Size int32
	// Color 是 0xAARRGGBB。
	Color uint32
	// Color2/HasColor2 and Gradation carry the font-slot snapshot; the inferred
	// gradient direction remains an approximation until compared with the oracle.
	Color2      uint32
	HasColor2   bool
	Gradation   uint32
	// Outline/Shadow are retained for clients using the original frame DTO.
	Outline     uint32
	Shadow      int32
	StrokeColor uint32
	StrokeWidth int32
	ShadowX     int32
	ShadowY     int32
	ShadowColor uint32
	Bold        bool
	// Image 非空表示这一段不是字形文本，而是**外字图像**（CG 素材直接当
	// 字符画）：`lowerGlyphChain` 把 SIZE2→MEIDO→MERGE2 归约成它。宿主应
	// 按 Asset 加载图片、按 Width/Height 尺寸、按 Tint 着色后贴到 X/Y。
	// Text 字段此时为空串。
	Image *TextImage
}

// ScreenSnapshot 是命令时刻的主窗口屏幕快照（COPY2 ID=:/W0/ 用）。
//
// 与 GfxState.Frame() 的最终帧同构：组离屏 pass（命令时刻状态）+ 屏幕 pass；
// 图层表也取命令时刻（含随后被 CGEND 删除的层）。后端用它在复制命令处重放
// 「当时的画面」，同帧两次截屏因此可以不同。
type ScreenSnapshot struct {
	// Layers 是命令时刻的完整图层状态。
	Layers []*Layer
	// Passes 是命令时刻的组离屏 pass + 最后的屏幕 pass。
	Passes []Pass
	// TextDraws 是命令时刻已烘焙的 CGACT[TEXT] 绘制项。
	TextDraws map[string][]TextDraw
	// TextRevisions 是命令时刻的文本修订号。
	TextRevisions map[string]uint64
	// TextLayout 是命令时刻的自动文本层排版。
	TextLayout *TextLayoutFrame
	// SnapshotTextures 是快照 pass 里引用的快照纹理（帧构建保住生产者）。
	SnapshotTextures map[CopyID]bool
	// LayerIDs 是快照里出现过的图层（加工链保活用）。
	LayerIDs map[string]LayerID
	// Frame 是采集时的逻辑帧号。
	Frame uint64
}

// GfxFrame 是一帧的完整投影（对应参考的 CompositorFrame）。
//
// 设计要点：**layers 含不可见层**（内核状态完整），passes 只含需要执行的 op
// （Flutter 的绘制清单）。两者分离让「整帧快照」与「实际画什么」各自独立
// 演化 —— 混在一起会让后端拿到一堆可见性待判的层。
type GfxFrame struct {
	// Frame 是逻辑帧号（来自 VmEvent.frame）；确定性对拍依赖它。
	Frame uint64
	// Width/Height 是视口。
	Width  int
	Height int
	// DXMode 是脚本 @_DXMODE 的映射值（只改脚本分支，不改渲染路径）。
	DXMode uint32
	// Clear 是清屏色（RGBA8，按存储值）。
	Clear [4]uint8
	// ColorSpace/Filter 传给宿主的渲染参数。
	ColorSpace ColorSpace
	Filter     TextureFilter
	// ImageProbeOrder 是图像扩展名探测顺序（来自 yscfg）。
	ImageProbeOrder []ImageFormat
	// Windows 按 NO 升序。
	Windows []WindowState
	// Layers 是完整图层状态，按 (Z, Seq, ID) 稳定排序。
	Layers []Layer
	// Passes 是本帧要执行的操作序列（顺序即命令序）。
	Passes []Pass
	// Movie 非空表示影片模式（其他层一律不显示）。
	Movie *MovieOverlay
	// Text 是本帧待显示文本（跨帧文本缓冲的快照）。
	Text []TextRun
	// ProjectionSig 是位图与烘焙的视觉输入指纹，独立于文字覆盖层和逻辑帧号。
	ProjectionSig uint64
	// TextRuns 是本帧所有文本层的文字覆盖层（扁平化，供宿主一次画完）。
	TextRuns []TextRun
	// TextLayout 是自动文本层的排版结果（nil = 无 _TEXT_FLAG）。
	TextLayout *TextLayoutFrame
	// TextDraws 是 CGACT[TEXT] 的绘制项（按目标层分组）。
	TextDraws map[string][]TextDraw
	// TextRevisions 是每层文本修订号（后端合成缓存键）。
	TextRevisions map[string]uint64
	// ScreenSnapshots 是主窗口 COPY 的命令时刻快照（按 CopyID）。
	ScreenSnapshots map[CopyID]*ScreenSnapshot
	// Diagnostics 是本帧诊断（按 (code, command, detail) 稳定排序）。
	Diagnostics []diag.Diag
}

// Frame 投影完整状态，供诊断、对拍和快照检查。
func (g *GfxState) Frame() GfxFrame {
	g.flushFrameText()
	return g.buildFrame(true)
}

// RenderFrame 只投影合成需要的图层、像素操作和文字覆盖层。调用者在当前
// 逻辑步内消费，不能跨游戏状态变更持有其中引用的图形状态。
func (g *GfxState) RenderFrame() GfxFrame {
	g.flushFrameText()
	return g.buildFrame(false)
}

func (g *GfxState) buildFrame(audit bool) GfxFrame {
	// 影片模式：MOVIE 画面盖住所有层（手册 movie/movie.html 例 3）。
	if g.movieOverlay != nil {
		return g.movieOnlyFrame(g.movieOverlay)
	}
	w, h := int(g.config.Viewport.Width), int(g.config.Viewport.Height)
	f := GfxFrame{
		Frame:           g.frame,
		Width:           w,
		Height:          h,
		DXMode:          g.config.DXMode,
		Clear:           g.config.Clear.RGBA,
		ColorSpace:      ColorSpaceGammaEncodedSrgb8,
		Filter:          g.config.Filter,
		ImageProbeOrder: g.config.ImageProbeOrder,
		ScreenSnapshots: g.screenSnapshots,
	}
	if audit {
		f.ImageProbeOrder = append([]ImageFormat(nil), f.ImageProbeOrder...)
		f.Windows = g.windowProjection()
		f.TextDraws = make(map[string][]TextDraw)
		f.TextRevisions = g.textRevisionsNow()
		f.ScreenSnapshots = make(map[CopyID]*ScreenSnapshot, len(g.screenSnapshots))
		for id, snapshot := range g.screenSnapshots {
			f.ScreenSnapshots[id] = snapshot
		}
	}

	var passes []Pass

	// 1. 纹理复制/图像加工：按**命令执行序**交错输出。官方处理器在命令到达时
	// 立即执行，COPY 看到的是此前加工后的纹理。
	textureOps := g.texturePassOps()
	// textureSeq 全局唯一 ⇒ 键全序，不稳定排序结果相同。
	sort.SliceStable(textureOps, func(i, j int) bool { return textureOps[i].seq < textureOps[j].seq })
	for _, item := range textureOps {
		var target LayerID
		switch item.op.Kind {
		case OpCopy:
			target = item.op.Copy.Dest
		case OpImage:
			target = item.op.Image.Target
			if len(target) == 0 {
				target = item.op.Image.Source
			}
		}
		passes = append(passes, Pass{
			Target: PassTargetTextureValue(append(LayerID(nil), target...)),
			Ops:    []Op{item.op},
		})
	}

	// 2. 组离屏 pass（后序；子组先于父组）。
	produced := g.surfaceProducers()
	cache := newProbeCache()
	var emittedGroups map[string]bool
	passes, emittedGroups = g.buildGroupPasses(passes, produced, cache)

	// 3. 屏幕 pass（最后）。
	var screenOps []Op
	visible := true
	if w := g.windows[0]; w != nil {
		visible = w.Visible
	}
	if visible {
		main := g.config.MainLayerSet
		if w := g.windows[0]; w != nil && w.LayerSet != nil {
			main = *w.LayerSet
		}
		if n := g.nodes[string(main)]; n != nil && n.layer.IsGroup() {
			// 主组**直绘**（DIV-GFX-008/041，Confirmed）：引擎主窗口没有离屏
			// RT，组的合成结果直接写后缓冲；组的 A 不会作为整幅 alpha 再乘
			// 一次。若先合成到 RT 再按 RT alpha 贴回，淡入淡出会被额外压暗。
			screenOps = g.emitChildrenOps(main, emittedGroups, produced, cache)
		} else {
			screenOps = g.emitNodeOps(main, emittedGroups, produced, cache)
		}
	}
	passes = append(passes, Pass{
		Target: PassTargetScreenValue(),
		Ops:    screenOps,
		Clear:  &g.config.Clear,
	})
	f.Passes = passes

	// 图层快照（含不可见层），按 (z, seq, id) 排序。
	f.Layers = g.layerSnapshot()

	if audit {
		if g.textPending != nil && len(g.textPending.bytes) > 0 {
			f.Text = []TextRun{{
				ID: append(LayerID(nil), g.currentText...), Bytes: append([]byte(nil), g.textPending.bytes...),
				Flags: append([]byte(nil), g.textPending.flags...), Style: g.textPending.style,
				Origin: &[2]int64{0, 0}, Frame: g.textPending.frame,
			}}
		}
		f.TextLayout = g.textLayoutNow()
		f.Diagnostics = g.Diags()
	}
	if g.text != nil && (audit || g.pixelComposer == nil) {
		// 不同文字层可能重叠。按稳定的层序输出，而不是让 map 的随机顺序
		// 每帧改写文字叠放与宿主的文字判重。
		ids := make([]string, 0, len(g.text.Draws))
		for id, draws := range g.text.Draws {
			if len(draws) != 0 {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		for _, id := range ids {
			draws := g.text.Draws[id]
			for _, d := range draws {
				f.TextRuns = append(f.TextRuns, g.textDrawRuns(d)...)
			}
			if audit {
				f.TextDraws[id] = append([]TextDraw(nil), draws...)
			}
		}
	}
	f.ProjectionSig = frameProjectionSig(&f)
	return f
}

// textDrawRuns 把一条 TextDraw 投影成宿主可画的 TextRun。
func (g *GfxState) textDrawRuns(d TextDraw) []TextRun {
	size := d.Style.SizeY
	if size <= 0 {
		size = DefaultFontSize
	}
	base := TextRun{
		ID: d.Target, Text: d.Codec.Decode(d.Bytes), Image: d.Image,
		X: int32(d.X), Y: int32(d.Y), Size: int32(size),
		Color: d.Style.Color<<8 | 0xFF, Bold: d.Style.Bold,
	}
	if d.Style.Color2 != nil {
		base.Color2 = *d.Style.Color2
		base.HasColor2 = true
	}
	if d.Style.Stroke != nil && d.Style.Stroke.Width > 0 {
		base.StrokeColor = d.Style.Stroke.Color&0x00FFFFFF | 0xFF000000
		base.StrokeWidth = int32(d.Style.Stroke.Width)
		base.Outline = base.StrokeColor
	}
	base.Gradation = uint32(clampI64(d.Style.Gradation, 0, 8))
	if d.Style.Shadow != nil {
		base.ShadowX = int32(d.Style.Shadow.OffsetX)
		base.ShadowY = int32(d.Style.Shadow.OffsetY)
		base.ShadowColor = d.Style.Shadow.Color&0x00FFFFFF | 0xFF000000
		if d.Style.Shadow.OffsetX == d.Style.Shadow.OffsetY && d.Style.Shadow.Color == 0 {
			base.Shadow = int32(d.Style.Shadow.OffsetX)
		}
	}
	// `CGACT[TEXT]` 的 SET 是**描边宽度**（REA FUN_004056b8），官方不是
	// 在原地叠画 N 次，而是每次用不同的 X/Y 偏移画，得到外扩的字形轮廓。
	// 之前这里只发一个 run、把 CompositeOffsets 算出来却不用，SET>0 的
	// 描边文字于是退化成普通单次绘制（字细、无描边）。
	offsets, n := d.CompositeOffsets()
	if n <= 1 {
		return []TextRun{base}
	}
	out := make([]TextRun, 0, n)
	for i := 0; i < n; i++ {
		run := base
		run.X += offsets[i][0]
		run.Y += offsets[i][1]
		out = append(out, run)
	}
	return out
}

// movieOnlyFrame 是影片模式的整帧契约：清屏 + 一张全屏纹理，不投影任何脚本图层。
//
// 语义来自手册 movie/movie.html：MOVIE 的画面盖在所有层之上，不能当图层操作；
// MOVIE[PLAY=0] 只停止播放，画面仍在，直到 MOVIEEND 才恢复图层显示。
func (g *GfxState) movieOnlyFrame(overlay *MovieOverlay) GfxFrame {
	w, h := int(g.config.Viewport.Width), int(g.config.Viewport.Height)
	f := GfxFrame{
		Frame: g.frame, Width: w, Height: h,
		DXMode: g.config.DXMode, Clear: g.config.Clear.RGBA,
		ColorSpace: ColorSpaceGammaEncodedSrgb8, Filter: g.config.Filter,
		ImageProbeOrder: append([]ImageFormat(nil), g.config.ImageProbeOrder...),
		Movie:           overlay,
		TextDraws:       map[string][]TextDraw{},
		ScreenSnapshots: map[CopyID]*ScreenSnapshot{},
	}
	f.Diagnostics = append(f.Diagnostics, g.Diags()...)
	mw := overlay.Rect.Width
	mh := overlay.Rect.Height
	if mw < 1 {
		mw = 1
	}
	if mh < 1 {
		mh = 1
	}
	layer := NewLayer(LayerID(":/MOVIE"), 0)
	layer.Kind = LayerKind{Group: false, Size: &SizeU32{Width: uint32(mw), Height: uint32(mh)}}
	layer.Texture = TextureAssetRef(overlay.Asset)
	layer.Transform.X = float64(overlay.Rect.X)
	layer.Transform.Y = float64(overlay.Rect.Y)
	f.Layers = []Layer{*layer}
	f.Passes = []Pass{{
		Target: PassTargetScreenValue(),
		Ops:    []Op{OpOfLayer(layer)},
		Clear:  &g.config.Clear,
	}}
	// 平台影片可在同一资源键上替换像素，不可按资产名冻结画面。
	return f
}

// windowProjection 返回按 NO 升序的窗口状态（含缺省主窗口）。
func (g *GfxState) windowProjection() []WindowState {
	out := make([]WindowState, 0, len(g.windows))
	for no, w := range g.windows {
		if w == nil || no > 3 {
			continue
		}
		var ls *LayerID
		if w.LayerSet != nil {
			cp := append(LayerID(nil), *w.LayerSet...)
			ls = &cp
		}
		state := WindowState{
			Number: w.Number, LayerSet: ls, Visible: w.Visible, Alpha: w.Alpha,
			X: w.X, Y: w.Y, Size: w.Size, Z: w.Z, OuterSize: w.OuterSize,
			DisplayNo: w.DisplayNo, Fullscreen: w.Fullscreen,
			FullscreenButton: w.FullscreenButton, Minimized: w.Minimized,
			CloseMode: w.CloseMode, MaxMode: w.MaxMode, MinMode: w.MinMode,
			Caption: w.Caption,
		}
		out = append(out, state)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out
}

// layerSnapshot 返回完整图层快照（含不可见层），按 (Z, Seq, ID) 排序。
func (g *GfxState) layerSnapshot() []Layer {
	out := make([]Layer, 0, len(g.nodes))
	for _, n := range g.nodes {
		out = append(out, *n.layer)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Z != out[j].Z {
			return out[i].Z < out[j].Z
		}
		if out[i].Seq != out[j].Seq {
			return out[i].Seq < out[j].Seq
		}
		return string(out[i].ID) < string(out[j].ID)
	})
	return out
}

// captureScreenSnapshot 采集命令时刻的主窗口屏幕契约。
func (g *GfxState) captureScreenSnapshot() *ScreenSnapshot {
	produced := g.surfaceProducers()
	cache := newProbeCache()
	var passes []Pass
	passes, emittedGroups := g.buildGroupPasses(passes, produced, cache)
	var screenOps []Op
	visible := true
	if w := g.windows[0]; w != nil {
		visible = w.Visible
	}
	if visible {
		main := g.config.MainLayerSet
		if w := g.windows[0]; w != nil && w.LayerSet != nil {
			main = *w.LayerSet
		}
		if n := g.nodes[string(main)]; n != nil && n.layer.IsGroup() {
			screenOps = g.emitChildrenOps(main, emittedGroups, produced, cache)
		} else {
			screenOps = g.emitNodeOps(main, emittedGroups, produced, cache)
		}
	}
	passes = append(passes, Pass{Target: PassTargetScreenValue(), Ops: screenOps, Clear: &g.config.Clear})

	textDraws := map[string][]TextDraw{}
	for id, draws := range g.text.Draws {
		textDraws[id] = append([]TextDraw(nil), draws...)
	}
	textRevisions := g.textRevisionsNow()
	textLayout := g.textLayoutNow()

	layers := g.layerSnapshot()
	snapshotTextures := map[CopyID]bool{}
	add := func(t TextureRef) {
		if t.Kind == TextureKindSnapshot {
			snapshotTextures[t.CopyID] = true
		}
	}
	layerIDs := map[string]LayerID{}
	for i := range layers {
		layerIDs[string(layers[i].ID)] = layers[i].ID
	}
	for _, pass := range passes {
		for _, op := range pass.Ops {
			switch op.Kind {
			case OpLayer, OpMask:
				if op.Layer != nil {
					add(op.Layer.Texture)
				}
			case OpGroup:
				if op.Group != nil {
					add(op.Group.Layer.Texture)
				}
			case OpTransition:
				if op.Transition != nil {
					add(op.Transition.From)
					add(op.Transition.To)
				}
			}
		}
	}
	return &ScreenSnapshot{
		Layers:           ptrLayers(layers),
		Passes:           passes,
		TextDraws:        textDraws,
		TextRevisions:    textRevisions,
		TextLayout:       textLayout,
		SnapshotTextures: snapshotTextures,
		LayerIDs:         layerIDs,
		Frame:            g.frame,
	}
}

// ptrLayers 把值切片转成指针切片（快照持有独立副本）。
func ptrLayers(in []Layer) []*Layer {
	out := make([]*Layer, len(in))
	for i := range in {
		l := in[i]
		out[i] = &l
	}
	return out
}

// texturePassOps 收集本帧仍会被消费的复制/图像加工项。
//
// 可达性：
//   - 复制目标必须仍引用该快照；
//   - 或该快照被后续复制/图像加工的 source_texture 引用（中间层在 CGEND
//     删除后，其快照仍是下一跳的源）；
//   - 源层仍存在 → 按层自合成；源层已被删除 → 用命令时刻记录的
//     source_texture 重放。
func (g *GfxState) texturePassOps() []textureOp {
	pinSnapTex := g.snapshotTextureIDs()
	var out []textureOp
	for i := range g.copyLog {
		c := &g.copyLog[i]
		// TEXCOPY/TEXSSCOPY 不是本后端能执行的纹理 blit；只保留审计记录。
		if c.Kind == CopyKindTexCopy || c.Kind == CopyKindTexSSCopy {
			continue
		}
		destLive := false
		if n := g.nodes[string(c.Dest)]; n != nil {
			if n.layer.Texture.Kind == TextureKindSnapshot && n.layer.Texture.CopyID == c.ID {
				destLive = true
			}
		} else if pinSnapTex[c.ID] {
			destLive = true
		}
		if !destLive {
			continue
		}
		sourceLive := c.Source.IsScreen()
		if !sourceLive {
			if n := g.nodes[string(c.Source.ID)]; n != nil {
				sourceLive = true
			}
		}
		if c.Status.Executable && !sourceLive && c.SourceTexture.Kind == TextureKindNone {
			continue
		}
		copyOp := c
		out = append(out, textureOp{seq: c.Seq, op: OpOfCopy(copyOp)})
	}
	for i := range g.imageLog {
		img := &g.imageLog[i]
		if !img.Status.Executable {
			continue
		}
		target := img.Target
		if len(target) == 0 {
			target = img.Source
		}
		// 目标层仍存活或源可重放才输出；死目标的历史项不重放。
		if g.nodes[string(target)] == nil && img.TargetBase == nil &&
			!(string(target) == string(img.Source) && img.SourceTexture.Kind != TextureKindNone) {
			continue
		}
		op := *img
		if op.RegionFromFixed {
			// FX/FY/FX2/FY2 是「源坐标 − 位置小数部分」；本内核目标位置保留
			// 亚像素，直接采样已正确，只需把补偿还原成绝对源坐标。
			if node := g.nodes[string(target)]; node != nil {
				fx := node.layer.Transform.X - float64(int64(node.layer.Transform.X))
				fy := node.layer.Transform.Y - float64(int64(node.layer.Transform.Y))
				if node.layer.Transform.X < 0 {
					fx = node.layer.Transform.X - float64(int64(node.layer.Transform.X-1))
				}
				if node.layer.Transform.Y < 0 {
					fy = node.layer.Transform.Y - float64(int64(node.layer.Transform.Y-1))
				}
				op.X = addF64Ptr(op.X, fx)
				op.X2 = addF64Ptr(op.X2, fx)
				op.Y = addF64Ptr(op.Y, fy)
				op.Y2 = addF64Ptr(op.Y2, fy)
			}
		}
		out = append(out, textureOp{seq: op.Seq, op: OpOfImage(&op)})
	}
	return out
}

func addF64Ptr(v *float64, delta float64) *float64 {
	if v == nil {
		return nil
	}
	x := *v + delta
	return &x
}

// textureOp 是待排序的纹理操作。
type textureOp struct {
	seq uint64
	op  Op
}

// snapshotTextureIDs 返回屏幕快照里引用到的快照纹理（生产者复制项必须保留）。
//
// 只钉**采集当帧 + 1 帧**的快照：后端在采集帧按命令序把屏幕快照冻成最终纹理。
func (g *GfxState) snapshotTextureIDs() map[CopyID]bool {
	out := map[CopyID]bool{}
	for _, snap := range g.screenSnapshots {
		if snap.Frame+1 >= g.frame {
			for id := range snap.SnapshotTextures {
				out[id] = true
			}
		}
	}
	return out
}

// surfaceProducers 返回本帧有可执行加工/复制把像素写进表面的层。
func (g *GfxState) surfaceProducers() map[string]bool {
	produced := map[string]bool{}
	for i := range g.imageLog {
		if g.imageLog[i].Status.Executable {
			target := g.imageLog[i].Target
			if len(target) == 0 {
				target = g.imageLog[i].Source
			}
			produced[string(target)] = true
		}
	}
	for i := range g.copyLog {
		if g.copyLog[i].Status.Executable {
			produced[string(g.copyLog[i].Dest)] = true
		}
	}
	return produced
}

// probeCache 是单次帧投影的遍历缓存（排序子表/组可见性/过渡基图）。
type probeCache struct {
	sorted         map[string][]LayerID
	hasSorted      map[string]bool
	visible        map[string]bool
	maskBase       map[string]TextureRef
	hasMask        map[string]bool
	maskTransforms map[string]TransitionMaskTransform
}

func newProbeCache() *probeCache {
	return &probeCache{
		sorted: map[string][]LayerID{}, hasSorted: map[string]bool{},
		visible: map[string]bool{}, maskBase: map[string]TextureRef{}, hasMask: map[string]bool{},
	}
}

// sortedChildren 返回父节点的子层（按 (z, seq, id) 升序）。parent=nil 返回根层。
func (g *GfxState) sortedChildren(parent *LayerID, cache *probeCache) []LayerID {
	key := "\x00root"
	if parent != nil {
		key = string(*parent)
	}
	if cache.hasSorted[key] {
		return cache.sorted[key]
	}
	var ids []LayerID
	if parent != nil {
		if n := g.nodes[key]; n != nil {
			for _, id := range n.children {
				ids = append(ids, append(LayerID(nil), id...))
			}
		}
	} else {
		for _, n := range g.nodes {
			if n.parent == nil {
				ids = append(ids, append(LayerID(nil), n.layer.ID...))
			}
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		a := g.nodes[string(ids[i])]
		b := g.nodes[string(ids[j])]
		if a == nil || b == nil {
			return string(ids[i]) < string(ids[j])
		}
		if a.layer.Z != b.layer.Z {
			return a.layer.Z < b.layer.Z
		}
		if a.layer.Seq != b.layer.Seq {
			return a.layer.Seq < b.layer.Seq
		}
		return string(ids[i]) < string(ids[j])
	})
	cache.sorted[key] = ids
	cache.hasSorted[key] = true
	return ids
}

// groupHasVisibleContent 报告组是否有可见内容（显式栈；深树不递归）。
func (g *GfxState) groupHasVisibleContent(id LayerID, cache *probeCache) bool {
	key := string(id)
	if v, ok := cache.visible[key]; ok {
		return v
	}
	node := g.nodes[key]
	result := false
	if node != nil {
		stack := make([]LayerID, 0, len(node.children))
		for _, c := range node.children {
			stack = append(stack, c)
		}
		seen := map[string]bool{}
		for len(stack) > 0 {
			c := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if seen[string(c)] {
				continue
			}
			seen[string(c)] = true
			n := g.nodes[string(c)]
			if n == nil {
				continue
			}
			if n.layer.IsGroup() {
				// 组内容不直接进父目标；E=0 的组不合成，跳过其子树。
				if n.layer.Visible {
					for _, cc := range n.children {
						stack = append(stack, cc)
					}
				}
			} else {
				if n.layer.Visible && (n.layer.Texture.Kind != TextureKindNone || n.layer.surface != nil) {
					result = true
					break
				}
				// 引擎先递归子层再判本层 E：隐藏图像层的子层仍可能可见。
				for _, cc := range n.children {
					stack = append(stack, cc)
				}
			}
		}
	}
	cache.visible[key] = result
	return result
}

// buildGroupPasses 生成所有组离屏 pass（后序：子组先于父组）。
//
// 显式栈遍历全树，包括挂在图像层下面的组。
func (g *GfxState) buildGroupPasses(out []Pass, produced map[string]bool, cache *probeCache) ([]Pass, map[string]bool) {
	emitted := map[string]bool{}
	type frame struct {
		id       LayerID
		expanded bool
	}
	var order []LayerID
	roots := g.sortedChildren(nil, cache)
	stack := make([]frame, 0, len(roots))
	for i := len(roots) - 1; i >= 0; i-- {
		stack = append(stack, frame{id: roots[i]})
	}
	for len(stack) > 0 {
		fr := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		node := g.nodes[string(fr.id)]
		if node == nil {
			continue
		}
		if fr.expanded {
			if node.layer.IsGroup() {
				order = append(order, fr.id)
			}
			continue
		}
		if node.layer.IsGroup() {
			stack = append(stack, frame{id: fr.id, expanded: true})
		}
		children := g.sortedChildren(&fr.id, cache)
		for i := len(children) - 1; i >= 0; i-- {
			stack = append(stack, frame{id: children[i]})
		}
	}
	// 主窗口组**直绘**到后缓冲，不再产出离屏 pass：否则子层会被画两遍。
	main := g.mainGroupID()
	for _, id := range order {
		if string(id) == string(main) {
			continue
		}
		ops := g.emitChildrenOps(id, emitted, produced, cache)
		if len(ops) == 0 {
			continue
		}
		// 引擎非调试路径的组 RT 清屏/尺寸未取证；当前按透明黑 + 视口由后端收紧。
		clear := Clear{RGBA: [4]uint8{0, 0, 0, 0}, Source: ClearExplicit}
		out = append(out, Pass{
			Target: PassTargetOffscreenValue(append(LayerID(nil), id...)),
			Ops:    ops,
			Clear:  &clear,
		})
		emitted[string(id)] = true
	}
	return out, emitted
}

// mainGroupID 返回主窗口图层组（WINDOW[NO=0] CGID，缺省配置默认）。
func (g *GfxState) mainGroupID() LayerID {
	if w := g.windows[0]; w != nil && w.LayerSet != nil {
		return *w.LayerSet
	}
	return g.config.MainLayerSet
}

// emitNodeOps 把一个子节点写进当前目标：组 → 已生成的离屏纹理；
// 图像 → 自身子树（引擎先递归子层，再画本层）。
func (g *GfxState) emitNodeOps(id LayerID, emitted map[string]bool, produced map[string]bool, cache *probeCache) []Op {
	node := g.nodes[string(id)]
	if node == nil {
		return nil
	}
	if node.layer.IsGroup() {
		if node.layer.Visible && emitted[string(id)] && g.groupHasVisibleContent(id, cache) {
			if op, ok := g.groupTransitionOp(id, node.layer, cache); ok {
				return []Op{op}
			}
			return []Op{OpOfGroup(&GroupDraw{Layer: node.layer, Offscreen: id})}
		}
		return nil
	}
	return g.emitImageSubtree(id, emitted, produced, cache)
}

// groupTransitionOp 组（layer set）上的 T/TA/TID：引擎按层表统一解析配对，
// 把组离屏纹理当作 YS_Texture1；配对可以是图像层或组。
func (g *GfxState) groupTransitionOp(id LayerID, layer *Layer, cache *probeCache) (Op, bool) {
	t := layer.Transition
	if t == nil {
		return Op{}, false
	}
	fade, ok := t.FadeValue()
	if !ok || t.TID == nil {
		return Op{}, false
	}
	to, ok := g.transitionPair(*t.TID, cache)
	if !ok {
		return Op{}, false
	}
	l := *layer
	l.SetTextureStatus(LayerExecutableStatus())
	tid := append(LayerID(nil), *t.TID...)
	fromID := append(LayerID(nil), id...)
	return OpOfTransition(&TransitionDraw{
		Layer: &l, From: TextureOffscreenRef(id), To: to, ToBase: TextureRef{Kind: TextureKindNone},
		Fade: fade, T: t.T, TA: t.TA, TID: &tid, FromLayer: &fromID, ToLayer: &tid,
	}), true
}

// emitChildrenOps 按排序发射父节点的全部子层 op。
func (g *GfxState) emitChildrenOps(parent LayerID, emitted map[string]bool, produced map[string]bool, cache *probeCache) []Op {
	var out []Op
	for _, child := range g.sortedChildren(&parent, cache) {
		out = append(out, g.emitNodeOps(child, emitted, produced, cache)...)
	}
	return out
}

// emitImageSubtree 图像节点及其非组后代的绘制顺序 = 引擎后序：子层全部先于本层。
// 组子节点只输出 OpGroup（其内部在本组的 Offscreen pass）。
func (g *GfxState) emitImageSubtree(id LayerID, emitted map[string]bool, produced map[string]bool, cache *probeCache) []Op {
	var out []Op
	type frame struct {
		kind int // 0=Enter 1=Group 2=Emit
		id   LayerID
	}
	stack := []frame{{kind: 0, id: id}}
	for len(stack) > 0 {
		fr := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch fr.kind {
		case 0:
			node := g.nodes[string(fr.id)]
			if node == nil {
				continue
			}
			stack = append(stack, frame{kind: 2, id: fr.id})
			children := g.sortedChildren(&fr.id, cache)
			for i := len(children) - 1; i >= 0; i-- {
				c := children[i]
				if n := g.nodes[string(c)]; n != nil && n.layer.IsGroup() {
					stack = append(stack, frame{kind: 1, id: c})
				} else {
					stack = append(stack, frame{kind: 0, id: c})
				}
			}
		case 1:
			node := g.nodes[string(fr.id)]
			if node == nil {
				continue
			}
			if node.layer.Visible && emitted[string(fr.id)] && g.groupHasVisibleContent(fr.id, cache) {
				if op, ok := g.groupTransitionOp(fr.id, node.layer, cache); ok {
					out = append(out, op)
				} else {
					out = append(out, OpOfGroup(&GroupDraw{Layer: node.layer, Offscreen: fr.id}))
				}
			}
		case 2:
			node := g.nodes[string(fr.id)]
			if node == nil {
				continue
			}
			// 层的**表面**可以没有基图：官方 CGACT 在命令时刻 malloc 一块表面
			// 写进 *(层+0x90)，之后绘制读的就是它。所以「无基图」不等于
			// 「画不出像素」—— 只要本帧有可执行加工/复制把像素产出到该层，
			// 它就是可绘制的。
			hasSurface := node.layer.Texture.Kind != TextureKindNone || node.layer.surface != nil || produced[string(fr.id)]
			if node.layer.Visible && hasSurface {
				out = append(out, g.opForLayer(node.layer, cache))
			}
		}
	}
	return out
}

// opForLayer 生成一个图层的绘制 op（按纹理/过渡/部件状态）。
func (g *GfxState) opForLayer(layer *Layer, cache *probeCache) Op {
	if len(layer.Parts) > 0 {
		l := *layer
		l.SetTextureStatus(LayerUnimplementedStatus("gfx.parts.unsupported"))
		return OpOfLayer(&l)
	}
	// 空 TID = 引擎不查配对；脚本把它当「结束过渡/初始化」，按普通层输出。
	// 配对层存在且纹理可绘制 + TA>=1 才走双纹理；任一不满足都回退单纹理。
	if t := layer.Transition; t != nil {
		if fade, ok := t.FadeValue(); ok && t.TID != nil {
			from := layer.Texture
			if to, ok := g.transitionPair(*t.TID, cache); ok {
				l := *layer
				l.SetTextureStatus(LayerExecutableStatus())
				tid := append(LayerID(nil), *t.TID...)
				fromID := append(LayerID(nil), layer.ID...)
				var toBase TextureRef
				var maskTransform TransitionMaskTransform
				if tb, ok := g.transitionMaskBase(tid, cache); ok {
					toBase = tb
					maskTransform = g.transitionMaskTransform(tid, cache)
				}
				return OpOfTransition(&TransitionDraw{
					Layer: &l, From: from, To: to, ToBase: toBase, Fade: fade,
					T: t.T, TA: t.TA, TID: &tid, FromLayer: &fromID, ToLayer: &tid,
					MaskTransform: maskTransform,
				})
			}
		}
	}
	// MID 外部掩码：官方解析出配对层后由绘制体合成，但取值通道/尺寸/采样未
	// 取证。内核按普通层绘制基图，Layer.Mask 保留在帧 JSON 中；不再产出后端
	// 必然跳过的 OpMask（旧行为会让整层消失，违反「未取证字段不得丢整层」）。
	l := *layer
	return OpOfLayer(&l)
}

// transitionPair 把 TID 配对层映射成可取样纹理（引擎 YS_Texture2）。
//
// 组 → 离屏纹理；图像层 → 该层当前纹理。无可见内容的组视为「配对不可用」。
func (g *GfxState) transitionPair(tid LayerID, cache *probeCache) (TextureRef, bool) {
	node := g.nodes[string(tid)]
	if node == nil {
		return TextureRef{}, false
	}
	if node.layer.IsGroup() {
		if g.groupHasVisibleContent(tid, cache) {
			return TextureOffscreenRef(tid), true
		}
		return TextureRef{}, false
	}
	// **配对层存在就成立**，哪怕它没有基图：像素由后端的 to_base（基图）/
	// to_layer（加工表面）解析。
	return node.layer.Texture, true
}

// transitionMaskBase 返回配对层的**基图**（引擎 YS_Texture2 = 层+0x21c）。
//
// 官方转场取样的是基图，不是加工表面（+0x90）。配对层自己是 FILE="" 空壳、
// 图案由 CGACT[ID=$TRBUF ID2=$TR1 SIZE=1] 做进表面时，基图取自该 SIZE 命令
// 的 source_texture；没有基图时返回 false，由后端回退加工表面。
func (g *GfxState) transitionMaskBase(tid LayerID, cache *probeCache) (TextureRef, bool) {
	key := string(tid)
	if cache.hasMask[key] {
		return cache.maskBase[key], cache.maskBase[key].Kind != TextureKindNone
	}
	var result TextureRef
	if node := g.nodes[key]; node != nil {
		switch node.layer.Texture.Kind {
		case TextureKindNone, TextureKindSolidBlack1x1:
			if node.layer.scaleBase.Kind == TextureKindAsset || node.layer.scaleBase.Kind == TextureKindMovie {
				result = node.layer.scaleBase
				break
			}
			// 反查最近一条可执行 SIZE 项的 source_texture。
			for i := len(g.imageLog) - 1; i >= 0; i-- {
				op := &g.imageLog[i]
				if len(op.Target) == 0 || string(op.Target) != key || !op.Status.Executable {
					continue
				}
				if op.Action.Kind != ImageActionSizeNearest && op.Action.Kind != ImageActionSizeBilinear {
					continue
				}
				if op.SourceTexture.Kind != TextureKindNone &&
					op.SourceTexture.Kind != TextureKindSolidBlack1x1 {
					result = op.SourceTexture
					break
				}
			}
		default:
			result = node.layer.Texture
		}
	}
	cache.maskBase[key] = result
	cache.hasMask[key] = true
	return result, result.Kind != TextureKindNone
}
