package rt

import (
	"math"
	"sort"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// 图形域状态机（对应参考 yu-gfx/src/state.rs 的核心子集）。
//
// 唯一职责：把脚本的图形命令固化成可序列化的**图层帧**（"画什么"）。本移植
// **不做像素级合成**：帧以图层列表 + 资产 key 交给宿主（Flutter），由宿主按
// z 序绘制。这样既避开两套混合实现的分歧，也让 Flutter 的 GPU 绘制路径成为
// 唯一渲染实现。
//
// 保留引擎单位：A 0..256、坐标 i64、混合模式原值；不在内核里预乘/归一化。
//
// 已实现的命令（ERIS 首屏实测覆盖）：
//
//	CG      ID/IDNO/E/A/X/Y/Z/SX/SY/FILE/MODE + 原始参数留档
//	CGACT   COPY/COPY2/SWAP/SWAP2/TRANSITION/TEXT + 图像加工记录
//	CGEND   删层/删组（递归）
//	WINDOW  NO 0..3 的窗口状态机
//	FONT    样式槽由运行核直接写 GfxTextState（见 op_font.go）
//	CGINFO/WINDOWINFO 只读查询，归 VM；gfx 提供查询实现
//
// 错误容错：引擎绘制失败会中止本帧，但**状态更新失败**在脚本侧是可恢复的
// （手册 cg/cg.html 例 4 只声明"图层不存在 = 错误"）。本状态机对单条命令
// 失败采用 Recoverable 诊断 + 跳过该命令，不终止整帧；依赖未取证语义的图层
// 用 LayerStatus 的 Unimplemented 标记，由后端跳过。

// MAXOpLog 是状态生产日志的硬上限。imageLog 可能因同一层反复加工而增长；
// 超限时丢弃最旧一半并计数，避免内存无界（行为在诊断里显式可见）。
const MAXOpLog = 16384

// gfxNode 是图层树节点。
type gfxNode struct {
	layer *Layer
	// parent 是父节点（根为 nil）。
	parent *LayerID
	// children 是子层集合。只做 membership/遍历；发射前统一走
	// sortedChildren 的 (z, seq, id) 排序。
	children map[string]LayerID
}

// gfxFrameDiag 是本帧诊断项（按 (code, command, detail) 去重并计数）。
type gfxFrameDiag struct {
	d     diag.Diag
	cmd   string
	count uint64
}

// textPending 是自动文本"待显示缓冲"的诊断镜像（引擎 [state+0x38/+0x3c]）。
//
// 只用于帧的 TextRuns 投影；渲染走 textSurface 的已提交字形。
type textPending struct {
	bytes []byte
	flags []byte
	style TextStyle
	frame uint64
}

// textSurfaceState 是当前页已提交字形（官方 FUN_00404914 直接写 TEXT[ID] 层表面）。
//
// 生命周期：'P' 换页清空；行完成/TEXT[CLEAR] **不清**；层删除/重建清。
type textSurfaceState struct {
	layer    LayerID
	hasLayer bool
	pageSeq  uint64
	applied  int
	glyphs   []TextGlyph
	rev      uint64
}

// GfxTextFrame 是运行核提交的文本增量（对应 yu-rt TextFrame）。
//
// TextFrame.steps 是当前页 first_step.. 的已提交步骤。gfx 只按这个增量
// 累积已提交字形；行完成/CLEAR 不清表面，'P' 换页才清。
type GfxTextFrame struct {
	LayerID      []byte
	Bytes        []byte
	Flags        []byte
	FirstStep    int
	PageClearSeq uint64
	Steps        []TextStep
}

// GfxButton 是 BUTTON 命令登记的一个可点击区域。
type GfxButton struct {
	ID    LayerID
	File  []byte
	X, Y  int64
	W, H  int64
	Value int64
}

// GfxState 是图形状态机。
type GfxState struct {
	emote  *emoteBackend
	params ParamTable
	// paramsLoaded 表示 params 来自工程表；false 时"命令不在表内"诊断不成立
	// （会话通过 SetNameResolver 注入名字，缺表不是错误）。
	paramsLoaded bool
	config       GfxConfig
	// nodes 按路径查层（CG/CGACT 每帧数万次查找）。
	nodes map[string]*gfxNode
	seq   uint64
	// copySeq 发快照号；textureSeq 是 COPY + 图像加工的共同命令序。
	copySeq       uint64
	textureSeq    uint64
	frameStartSeq uint64
	frame         uint64
	visualRev     uint64
	// Non-nil in a playing session. State-only probes can still inspect the
	// operation journal without opening a font or decoding an asset.
	pixelComposer     *FrameComposer
	layerTextPainter  LayerTextPainter
	pendingTextLayers map[string]*Layer

	// text 是文字域状态（8 套样式槽 + 每层已提交绘制）。
	text *GfxTextState
	// textPending 是待显示缓冲镜像。
	textPending *textPending
	// currentText 是最近一次 TEXT[ID]（文本事件/帧增量落点）。
	currentText LayerID
	// textSurface 是当前页已提交字形。
	textSurface textSurfaceState
	// textLayoutRev 是布局缓存键（内容修订号 → 投影）。
	textLayoutRev  uint64
	textLayoutProj *TextLayoutFrame
	// textRevisionSeq 是文本修订号发号器（全局单调；不能因层重建而复用旧号）。
	textRevisionSeq uint64
	// texIDsByKey 是 GPU 合成清单的**稳定纹理 ID 注册表**（跨帧、跨清单）。
	//
	// 为什么必须稳定：宿主按 TexID 缓存已解码的 ui.Image。若每帧重新从 1 编号，
	// 同一张背景在相邻两帧会得到不同 ID，缓存永远不命中 —— 表现为每帧重传
	// 全部纹理（比位图路径还慢）。见 drawlist_project.go 的 tex()。
	texIDsByKey map[texKey]uint32
	// texNextID 是注册表的下一个可用号（0 保留给"无纹理"）。
	texNextID uint32
	// textRevs 是每层文本修订号（后端合成缓存键）。
	textRevs map[string]uint64
	// glyphChains 是外字链候选（目标层 → 待合并的字形素材）。
	// 生命周期：SIZE2 重新缩放会重建/作废；MERGE2 消费后保留（同一字可复用）。
	// 见 cgact.go 的 lowerGlyphChain。
	glyphChains map[string]glyphChain

	copyLog         []CopyOp
	imageLog        []ImageOp
	copyLogDropped  uint64
	imageLogDropped uint64

	// diags 是本帧诊断（按 (code, command, detail) 去重；FrameStart 清空）。
	diags map[string]*gfxFrameDiag

	// assetSizes 是资产像素尺寸缓存（键 = CG[FILE] 原始字节）。
	assetSizes map[string]SizeU32
	// cginfoSet/cginfoSet2 是最近一次 CGINFO 的 SET/SET2 显式坐标
	// （COLOR 查询用；ONMOUSE* 缺省取 cursor）。
	cginfoSet  *int64
	cginfoSet2 *int64
	// sampler 是像素采样端口（CGINFO[ONMOUSE*]/COLOR 用；session 注入
	// 合成器，测试可注入内存图）。nil = 不支持像素查询。
	sampler PixelSampler
	// movieMetas 是 YMV[FILE] 影片元数据缓存。
	movieMetas map[string]MovieInfo
	// ymvDecode 是 YMV 图层影片帧的 CPU 物化缓存（容器 + 最近帧表面）。
	// 懒构造：只有真的取 movie 纹理时才读包，普通场景零成本。
	ymvDecode *ymvMovieDecoder
	// movieOverlay 是 MOVIE 全屏影片画面；非 nil = 影片模式。
	movieOverlay *MovieOverlay

	// windows 是窗口状态（按 NO；0 = 主窗口）。
	windows map[uint8]*WindowState

	// screenSnapshots 是 COPY2 ID=:/W0/ 的**命令时刻**屏幕快照。
	screenSnapshots map[CopyID]*ScreenSnapshot
	// snapshotSizes/origins/files/sources/regions 是快照元数据。
	snapshotSizes   map[CopyID]SizeU32
	snapshotOrigins map[CopyID][2]int64
	snapshotFiles   map[CopyID][]byte
	snapshotSources map[CopyID]CopyID
	snapshotRegions map[CopyID]CopyRegion

	// pointer 是当前光标逻辑坐标（ONMOUSE* 的缺省查询点；VM 每帧推入）。
	pointer [2]int64

	// preloadPending/preloaded 是 CG[FILE] 登记的预热资产 key。
	preloadPending []string
	preloaded      map[string]bool
	// missingCGReported 是已报告过「CG 无 FILE/RID 且层不存在」的层。
	missingCGReported map[string]bool

	nameResolver func(cmd string, slot int) string
	displayCodec format.Codec

	// buttons / clipboard 是脚本自绘 UI 与剪贴板投影。
	buttons   map[string]*GfxButton
	clipboard []byte
	// menu 是 MENU 域状态（菜单层 ID → 属性；宿主原生菜单栏消费）。
	menu map[string]*GfxMenuEntry
}

// NewGfxState 建图形状态机（会话入口）。
func NewGfxState(width, height int) *GfxState {
	cfg := NewGfxConfig(Viewport{Width: uint32(maxInt(width, 0)), Height: uint32(maxInt(height, 0))})
	return NewGfxStateWithConfig(nil, cfg)
}

// NewGfxStateFromTables 从工程表构造（命令表 = 参数名唯一来源）。
//
// 视口优先取工程 yscfg 的宽高（0 表示引擎未设置，保留调用方配置）。
// A5：yscfg 未给出探测序、宿主也未显式注入时**拒绝构造**（禁止内置兜底表）。
func NewGfxStateFromTables(tables *TableSet, cfg GfxConfig) (*GfxState, diag.Diag) {
	params := NewParamTable(tables.Boot.Yscm)
	if d := params.Validate(); d.Code != "" {
		return nil, d
	}
	order := ProbeOrderForVersion(tables.Boot.Config.ImageExtOrder, tables.Boot.Yscm.Version)
	if len(order) > 0 {
		cfg.ImageProbeOrder = order
	}
	if len(cfg.ImageProbeOrder) == 0 {
		return nil, diag.WithDetail(diag.Fatal(gfxCodeProbeOrderMissing, diag.BoundaryData),
			"工程 yscfg 的 image_ext_order 为空，且宿主未显式注入探测序；按 A5 拒绝启动（禁止内置兜底表）")
	}
	if tables.Boot.Config.Width != 0 && tables.Boot.Config.Height != 0 {
		cfg.Viewport = NewViewport(tables.Boot.Config.Width, tables.Boot.Config.Height)
	}
	return NewGfxStateWithConfig(&params, cfg), diag.Diag{}
}

// NewGfxStateWithConfig 建状态机（params=nil 时由 SetNameResolver 提供名字）。
func NewGfxStateWithConfig(params *ParamTable, cfg GfxConfig) *GfxState {
	g := &GfxState{
		config:            cfg,
		nodes:             map[string]*gfxNode{},
		text:              NewGfxTextState(),
		textRevs:          map[string]uint64{},
		diags:             map[string]*gfxFrameDiag{},
		assetSizes:        map[string]SizeU32{},
		movieMetas:        map[string]MovieInfo{},
		windows:           map[uint8]*WindowState{},
		screenSnapshots:   map[CopyID]*ScreenSnapshot{},
		snapshotSizes:     map[CopyID]SizeU32{},
		snapshotOrigins:   map[CopyID][2]int64{},
		snapshotFiles:     map[CopyID][]byte{},
		snapshotSources:   map[CopyID]CopyID{},
		snapshotRegions:   map[CopyID]CopyRegion{},
		preloaded:         map[string]bool{},
		missingCGReported: map[string]bool{},
		buttons:           map[string]*GfxButton{},
		menu:              map[string]*GfxMenuEntry{},
		displayCodec:      cfg.Display,
	}
	if params != nil {
		g.params = *params
		g.paramsLoaded = true
	}
	main := cfg.MainLayerSet
	if len(main) == 0 {
		main = LayerID(":/W0")
		g.config.MainLayerSet = main
	}
	w0 := NewWindowState(0, &main)
	g.windows[0] = &w0
	g.ensureW0()
	return g
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Config 返回配置（只读）。
func (g *GfxState) Config() GfxConfig { return g.config }

// SetNameResolver 注入参数名解析器（零硬编码：名字来自工程 ysc 表）。
func (g *GfxState) SetNameResolver(fn func(cmd string, slot int) string) { g.nameResolver = fn }

// PresentationRevision changes on visual writes, not on VM ticks or pointer
// reads. The journal's transient screen snapshots also depend on frame number.
func (g *GfxState) PresentationRevision() (revision, snapshotFrame uint64) {
	if len(g.screenSnapshots) != 0 {
		snapshotFrame = g.frame
	}
	return g.visualRev, snapshotFrame
}

// SetViewport 设置视口（W0 组尺寸随视口更新）。
func (g *GfxState) SetViewport(width, height int) {
	viewport := Viewport{Width: uint32(maxInt(width, 0)), Height: uint32(maxInt(height, 0))}
	if g.config.Viewport == viewport {
		return
	}
	g.visualRev++
	g.config.Viewport = viewport
	if n := g.nodes[string(g.w0())]; n != nil {
		s := &SizeU32{Width: viewport.Width, Height: viewport.Height}
		n.layer.Kind = LayerKind{Group: true, Size: s}
	}
}

// SetFilter 注入全局纹理过滤设置。
func (g *GfxState) SetFilter(filter TextureFilter) {
	if g.config.Filter != filter {
		g.config.Filter = filter
		g.visualRev++
	}
}

// SetDXMode 注入 @_DXMODE（0 = 固定管线；非 0 = 引擎 HLSL 转场路径）。
func (g *GfxState) SetDXMode(mode uint32) {
	if g.config.DXMode != mode {
		g.config.DXMode = mode
		g.visualRev++
	}
}

// SetMovieOverlay 注入/清除 MOVIE 全屏影片画面。
//
// 非 nil 进入**影片模式**：frame() 只投影「清屏 + 影片层」，所有脚本图层都
// 不显示（手册 movie/movie.html 例 3：MOVIE 后其他层一律不可见，
// MOVIE[PLAY=0] 停止也不恢复，直到 MOVIEEND）。
func (g *GfxState) SetMovieOverlay(m *MovieOverlay) {
	if m == nil && g.movieOverlay != nil {
		// 离开影片模式：影片帧只投影清屏 + 影片层，脚本图层的复制项在该帧
		// 都不发射。PASS 2 引入 COPY 冻结标记后，这里要一并清掉标记，让下一帧
		// 按 copyLog 重发一次（否则按钮条会永久只剩黑底）。
		g.bakedCopyResetHook()
	}
	if g.movieOverlay != m || m != nil {
		g.visualRev++
	}
	g.movieOverlay = m
}

// bakedCopyResetHook 是「离开影片模式」的扩展点（PASS 2 的 COPY 冻结标记接这里）。
func (g *GfxState) bakedCopyResetHook() {}

// MovieOverlay 返回当前影片 overlay（诊断/测试用）。
func (g *GfxState) MovieOverlay() *MovieOverlay { return g.movieOverlay }

// SetAssetSize 注入资产尺寸（图像头探测后）。
//
// 同时回填**此前已创建、但 COPY 时资产头尚未注入**的快照显示矩形。
// 0×0（装载失败）不参与回填：否则会把 snapshotSizes 固定成 0，后续真实
// 尺寸到达时被「已有条目」挡住，形成不可逆毒化。
func (g *GfxState) SetAssetSize(key []byte, width, height int) {
	size := SizeU32{Width: uint32(maxInt(width, 0)), Height: uint32(maxInt(height, 0))}
	if previous, ok := g.assetSizes[string(key)]; !ok || previous != size {
		g.assetSizes[string(key)] = size
		g.visualRev++
	}
	if size.Width == 0 || size.Height == 0 {
		return
	}
	// 先收集再改表：遍历 snapshotFiles 的同时要写 snapshotSizes。
	type pendingEntry struct {
		id     CopyID
		region CopyRegion
	}
	var pending []pendingEntry
	for id, file := range g.snapshotFiles {
		if string(file) != string(key) {
			continue
		}
		if _, ok := g.snapshotSizes[id]; ok {
			continue
		}
		region, ok := g.snapshotRegions[id]
		if !ok {
			region = CopyRegionFullValue()
		}
		pending = append(pending, pendingEntry{id: id, region: region})
	}
	for _, e := range pending {
		if display, origin, ok := snapshotRegionDisplay(size, e.region); ok {
			g.snapshotSizes[e.id] = display
			if origin != nil {
				g.snapshotOrigins[e.id] = *origin
			}
		}
	}
}

// AssetSize 返回资产尺寸（未探测到返回 ok=false）。
func (g *GfxState) AssetSize(key []byte) (int, int, bool) {
	if s, ok := g.assetSizes[string(key)]; ok {
		return int(s.Width), int(s.Height), true
	}
	return 0, 0, false
}

// SetMovieMeta 注入 YMV 影片元数据（VM 解析容器头后调用；键为 FILE 原字节）。
func (g *GfxState) SetMovieMeta(key []byte, info MovieInfo) {
	g.movieMetas[string(key)] = info
}

// MovieMeta 返回已注入的影片元数据（诊断/测试用）。
func (g *GfxState) MovieMeta(key []byte) (MovieInfo, bool) {
	info, ok := g.movieMetas[string(key)]
	return info, ok
}

// SetPointer 注入当前光标逻辑坐标（ONMOUSE* 的缺省查询点）。
func (g *GfxState) SetPointer(x, y int64) { g.pointer = [2]int64{x, y} }

// Pointer 返回光标逻辑坐标。
func (g *GfxState) Pointer() (int64, int64) { return g.pointer[0], g.pointer[1] }

// Layer 按 ID 取图层（诊断/审计用）。
func (g *GfxState) Layer(id LayerID) (*Layer, bool) {
	if n := g.nodes[string(id)]; n != nil {
		return n.layer, true
	}
	return nil, false
}

// Copies 返回纹理复制日志。
func (g *GfxState) Copies() []CopyOp { return g.copyLog }

// Images 返回图像加工日志。
func (g *GfxState) Images() []ImageOp { return g.imageLog }

// DroppedOps 返回被硬上限丢弃的最旧复制/图像操作数（审计；正常游戏为 0）。
func (g *GfxState) DroppedOps() (uint64, uint64) { return g.copyLogDropped, g.imageLogDropped }

// SnapshotMetaLen 返回快照元数据表规模（诊断/回归：(尺寸表, 文件名表) 条数）。
func (g *GfxState) SnapshotMetaLen() (int, int) {
	return len(g.snapshotSizes), len(g.snapshotFiles)
}

// TakePreloads 取走本 tick 新登记的 CG[FILE] 资产 key（引擎在 tick 末尾预热）。
func (g *GfxState) TakePreloads() []string {
	out := g.preloadPending
	g.preloadPending = nil
	return out
}

// PushDiagMissingAsset 挂号资产缺失（可恢复：跳过该层继续画）。
func (g *GfxState) PushDiagMissingAsset(path []byte) {
	g.pushDiag("CG", gfxRecoverable(gfxCodeTextureMissing, "资产缺失: %s", LayerID(path).Display()))
}

// Diags 返回本帧诊断。
func (g *GfxState) Diags() []diag.Diag {
	keys := make([]string, 0, len(g.diags))
	for k := range g.diags {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := g.diags[keys[i]], g.diags[keys[j]]
		if a.d.Code != b.d.Code {
			return a.d.Code < b.d.Code
		}
		if a.cmd != b.cmd {
			return a.cmd < b.cmd
		}
		return a.d.Detail < b.d.Detail
	})
	out := make([]diag.Diag, 0, len(keys))
	for _, k := range keys {
		out = append(out, g.diags[k].d)
	}
	return out
}

// ButtonAt 命中测试：返回包含 (x,y) 的按钮（按登记顺序，后登记优先）。
func (g *GfxState) ButtonAt(x, y int64) *GfxButton {
	if len(g.buttons) == 0 {
		return nil
	}
	keys := make([]string, 0, len(g.buttons))
	for k := range g.buttons {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	// 后登记优先：逆序遍历。
	for i := len(keys) - 1; i >= 0; i-- {
		b := g.buttons[keys[i]]
		if x >= b.X && y >= b.Y && x < b.X+b.W && y < b.Y+b.H {
			return b
		}
	}
	return nil
}

// SetClipboard 投影剪贴板（内核侧已写回变量）。
func (g *GfxState) SetClipboard(data []byte) { g.clipboard = append([]byte(nil), data...) }

// Clipboard 返回剪贴板内容。
func (g *GfxState) Clipboard() []byte { return append([]byte(nil), g.clipboard...) }

// paramName 按 resolver 解析参数名（未注入时回退到常见槽序）。
func (g *GfxState) paramName(cmd string, slot int) string {
	if g.nameResolver != nil {
		if name := g.nameResolver(cmd, slot); name != "" {
			return name
		}
	}
	if g.paramsLoaded {
		if name := g.params.ParamName(cmd, slot); name != "" {
			return name
		}
	}
	return paramNameFallback(cmd, slot)
}

// gfxParam 是解析后的事件参数（名字 + 引擎值 + 是否相对当前值）。
type gfxParam struct {
	Name   string
	Value  EngineValue
	Offset bool
}

// resolveArgs 把事件参数解析成 (name, value, offset)。类型不符由调用方诊断。
func (g *GfxState) resolveArgs(command string, args []ArgValue) ([]gfxParam, []diag.Diag) {
	out := make([]gfxParam, 0, len(args))
	var diags []diag.Diag
	for i := range args {
		a := &args[i]
		name := g.paramName(command, a.Slot)
		if name == "" {
			diags = append(diags, gfxRecoverable(gfxCodeArgMissing,
				"%s 槽 %d 不在 ysc 参数表内", command, a.Slot))
			continue
		}
		p := gfxParam{Name: name, Value: EngineValueFromValue(a.Value)}
		if a.Offset != nil {
			p.Offset = true
		}
		out = append(out, p)
	}
	return out, diags
}

// pushDiag 追加一条本帧诊断（按 (code, command, detail) 去重计数）。
func (g *GfxState) pushDiag(command string, d diag.Diag) {
	if d.Code == "" {
		return
	}
	// Loc 是指针：写前必须保证已分配（见 diag.Diag 的注释）。
	if d.Loc == nil {
		d.Loc = &diag.Loc{}
	}
	if d.Loc.ScriptCmd == "" {
		d.Loc.ScriptCmd = command
	}
	key := d.Code + "\x00" + command + "\x00" + d.Detail
	if existing := g.diags[key]; existing != nil {
		existing.count++
		return
	}
	g.diags[key] = &gfxFrameDiag{d: d, cmd: command, count: 1}
}

// --- 树操作 ---

// nextSeq 发创建序号。同 Z 的层必须逐帧按同一顺序输出，否则画面随机闪烁。
func (g *GfxState) nextSeq() uint64 {
	s := g.seq
	g.seq++
	return s
}

// nextCopy 发快照号。
func (g *GfxState) nextCopy() uint64 {
	c := g.copySeq
	g.copySeq++
	return c
}

// nextTextureSeq 发 COPY + 图像加工的共同命令序。
func (g *GfxState) nextTextureSeq() uint64 {
	s := g.textureSeq
	g.textureSeq++
	return s
}

// w0 返回默认根图层组路径。
func (g *GfxState) w0() LayerID { return LayerID(":/W0") }

// isMainGroup 报告是否为主窗口图层组（WINDOW[NO=0] CGID，缺省 :/W0）。
func (g *GfxState) isMainGroup(id LayerID) bool {
	if w := g.windows[0]; w != nil && w.LayerSet != nil {
		return string(*w.LayerSet) == string(id)
	}
	return string(g.config.MainLayerSet) == string(id)
}

// ensureW0 建默认根组（不存在时）。
func (g *GfxState) ensureW0() {
	w0 := g.w0()
	if g.nodes[string(w0)] != nil {
		return
	}
	layer := NewLayer(w0, g.nextSeq())
	size := SizeU32{Width: g.config.Viewport.Width, Height: g.config.Viewport.Height}
	layer.Kind = LayerKind{Group: true, Size: &size}
	g.nodes[string(w0)] = &gfxNode{layer: layer, children: map[string]LayerID{}}
}

// createGroup 建图层组节点（已存在则跳过）并补齐父路径。
func (g *GfxState) createGroup(path LayerID) {
	if g.nodes[string(path)] != nil {
		return
	}
	delete(g.missingCGReported, string(path))
	g.ensureParents(path)
	layer := NewLayer(path, g.nextSeq())
	layer.Kind = LayerKind{Group: true}
	g.insertNode(path, layer)
}

// assetSizeFor 是 CG[FILE] 建层时解析像素尺寸的入口。
//
// 尺寸来源：assetSizes（VM 已回填）→ 采样器实测纹理尺寸。
// 都没有时返回 nil（官方对装载失败保持图层矩形 0）。
func (g *GfxState) assetSizeFor(file TextureRef) *SizeU32 {
	if file.Kind == TextureKindSolidBlack1x1 {
		return &SizeU32{Width: 1, Height: 1}
	}
	if file.Kind != TextureKindAsset || len(file.Asset) == 0 {
		return nil
	}
	if s, ok := g.sizedAsset(file.Asset); ok {
		return &s
	}
	return nil
}

// sizedAsset 查资产像素尺寸（assetSizes 优先，采样器兜底并顺手回填）。
//
// 回填很重要：`CGINFO[SX/SY]` 与 `ONMOUSE*` 都读同一张表，先说一次话后面
// 就全命中，热路径不再触发文件头探测。
func (g *GfxState) sizedAsset(key []byte) (SizeU32, bool) {
	if s, ok := g.assetSizes[string(key)]; ok {
		if s.Width == 0 || s.Height == 0 {
			return SizeU32{}, false
		}
		return s, true
	}
	if g.sampler == nil {
		return SizeU32{}, false
	}
	w, h, ok := g.sampler.TextureSize(TextureAssetRef(key))
	if !ok || w <= 0 || h <= 0 {
		return SizeU32{}, false
	}
	size := SizeU32{Width: uint32(w), Height: uint32(h)}
	g.assetSizes[string(key)] = size
	return size, true
}

// createImage 建图像层节点。
func (g *GfxState) createImage(path LayerID, texture TextureRef, size *SizeU32) {
	if g.nodes[string(path)] != nil {
		return
	}
	delete(g.missingCGReported, string(path))
	// 同名层重建 = 官方新建一个层实例：旧实例的外字链候选一并作废
	// （参考 state.rs::create_image 的 glyph_chains.remove(path)）。
	// 不清的话，脚本复用同一个临时层名（ERIS 每个外字都 CGEND 再重建
	// TX.GAIJI*）时，新链的 MERGE2 会读到上一轮遗留的资产/着色。
	delete(g.glyphChains, string(path))
	// 同名层重建 = 官方新建一个层实例，旧实例的像素与加工链作废。
	// 只丢**上一帧及更早**的旧实例项：同一帧内临时层会被多个命令复用，
	// 前一步的加工链仍可能是后一步的源，必须保留。
	frameStart := g.frameStartSeq
	kept := g.imageLog[:0]
	for _, op := range g.imageLog {
		touches := (len(op.Target) == 0 || string(op.Target) != string(path)) &&
			string(op.Source) != string(path)
		if touches || op.Seq >= frameStart {
			kept = append(kept, op)
		}
	}
	g.imageLog = kept
	g.ensureParents(path)
	layer := NewLayer(path, g.nextSeq())
	layer.Kind = LayerKind{Group: false, Size: size}
	layer.Texture = texture
	g.insertNode(path, layer)
}

// ensureParents 补齐父路径。迭代向上收集缺失祖先后从上往下建，避免深路径递归。
func (g *GfxState) ensureParents(path LayerID) {
	var missing []LayerID
	cur, ok := PathParent(path)
	for ok {
		if PathIsRoot(cur) || g.nodes[string(cur)] != nil {
			break
		}
		missing = append(missing, cur)
		cur, ok = PathParent(cur)
	}
	for i := len(missing) - 1; i >= 0; i-- {
		g.createGroup(missing[i])
	}
}

// insertNode 把一个层挂进树（父路径自动登记子节点）。
func (g *GfxState) insertNode(path LayerID, layer *Layer) {
	var parent *LayerID
	if p, ok := PathParent(path); ok && !PathIsRoot(p) {
		pp := append(LayerID(nil), p...)
		parent = &pp
	}
	g.nodes[string(path)] = &gfxNode{layer: layer, parent: parent, children: map[string]LayerID{}}
	if parent != nil {
		if n := g.nodes[string(*parent)]; n != nil {
			n.children[string(path)] = append(LayerID(nil), path...)
		}
	}
}

// removeSubtree 删除一棵子树并返回被删的层集合。
func (g *GfxState) removeSubtree(path LayerID) map[string]LayerID {
	removed := map[string]LayerID{}
	stack := []LayerID{append(LayerID(nil), path...)}
	for len(stack) > 0 {
		p := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n := g.nodes[string(p)]; n != nil {
			removed[string(p)] = p
			delete(g.nodes, string(p))
			if g.emote != nil {
				delete(g.emote.players, string(p))
			}
			g.discardLayerText(n.layer)
			// 不在这里丢弃烘焙前缀：外字临时层被 CGEND 后，历史加工仍会作为
			// 最终 MERGE2 的源被引用；重新建同名层时 createImage 会清空。
			for _, child := range n.children {
				stack = append(stack, child)
			}
		}
	}
	if parent, ok := PathParent(path); ok && !PathIsRoot(parent) {
		if n := g.nodes[string(parent)]; n != nil {
			delete(n.children, string(path))
		}
	}
	// 子树整体消失：引用这些层的外字链候选全部作废（参考
	// state.rs::remove_subtree 的 glyph_chains.retain）。
	if len(g.glyphChains) != 0 {
		for id := range removed {
			delete(g.glyphChains, id)
		}
	}
	return removed
}

// nextSnapshotDisplaySize 递归解析快照显示尺寸：自身尺寸 → 资产键 → 源快照链。
//
// COPY2 可以复制另一个尚未拿到资产尺寸的快照；派生快照没有资产键，只能沿
// snapshotSources 回到根快照，再按各层 snapshotRegions 从内到外换算。
// 链深上限 64（正常链表远小于此）。
func (g *GfxState) snapshotDisplaySize(id CopyID) (SizeU32, bool) {
	current := id
	var regions []CopyRegion
	for depth := 0; depth < 64; depth++ {
		var base SizeU32
		have := false
		if size, ok := g.snapshotSizes[current]; ok {
			base = size
			have = true
		} else if file, ok := g.snapshotFiles[current]; ok {
			if size, ok := g.assetSizes[string(file)]; ok {
				region, ok := g.snapshotRegions[current]
				if !ok {
					region = CopyRegionFullValue()
				}
				if display, _, ok := snapshotRegionDisplay(size, region); ok {
					base = display
					have = true
				}
			}
		}
		if have {
			size := base
			for i := len(regions) - 1; i >= 0; i-- {
				display, _, ok := snapshotRegionDisplay(size, regions[i])
				if !ok {
					return SizeU32{}, false
				}
				size = display
			}
			return size, true
		}
		source, ok := g.snapshotSources[current]
		if !ok {
			return SizeU32{}, false
		}
		region, ok := g.snapshotRegions[current]
		if !ok {
			region = CopyRegionFullValue()
		}
		regions = append(regions, region)
		current = source
	}
	return SizeU32{}, false
}

// snapshotRegionDisplay 计算快照显示矩形 = COPY/COPY2 区域的尺寸与原点。
//
//   - Full → 源整幅，origin nil；
//   - Partial → resolve 后夹到源表面内，origin = (x0,y0)；0×0 源保持 0×0
//     （官方层矩形不报错），只有无法换算时返回 ok=false。
func snapshotRegionDisplay(size SizeU32, region CopyRegion) (SizeU32, *[2]int64, bool) {
	if region.Kind == CopyRegionFull {
		return size, nil, true
	}
	if size.Width == 0 || size.Height == 0 {
		// 0×0 源（资产装载失败时 VM 回填）：官方层矩形保持 0，不是「无尺寸」。
		return SizeU32{}, nil, true
	}
	maxX := int64(size.Width) - 1
	maxY := int64(size.Height) - 1
	x0, y0, x1, y1 := region.Resolve(size.Width, size.Height)
	x0 = clampI64(x0, 0, maxX)
	y0 = clampI64(y0, 0, maxY)
	x1 = clampI64(x1, x0, maxX)
	y1 = clampI64(y1, y0, maxY)
	w := x1 - x0 + 1
	h := y1 - y0 + 1
	if w <= 0 || h <= 0 {
		return SizeU32{}, nil, false
	}
	display := SizeU32{Width: uint32(w), Height: uint32(h)}
	origin := [2]int64{x0, y0}
	return display, &origin, true
}

// --- 事件入口 ---

// ApplyHostEvent 实现 rt.eventApplier：命令时刻的同步事件入口。
//
// 存在的理由：vm.emit 在 recordEvents=false 时不再把图形事件入队，
// 改为**同步**喂给图形宿主——同一 tick 的 CGINFO 必须读到刚写的图层。
// GfxState 自身就是最直接的宿主实现（headless/测试直接用）。
func (g *GfxState) ApplyHostEvent(ev *VmEvent) {
	if g == nil || ev == nil {
		return
	}
	g.ApplyEvent(ev)
}

// ApplyEvent 消费一条事件，更新图层状态。
func (g *GfxState) ApplyEvent(ev *VmEvent) {
	switch ev.Kind {
	case EventFrameStart:
		g.frame = ev.Frame
		g.frameStartSeq = g.textureSeq
		// Retain the map allocation, not the per-frame diagnostics.
		clear(g.diags)
	case EventFrameEnd:
		g.frame = ev.Frame
	case EventText:
		g.frame = ev.Frame
		g.applyTextEvent(ev)
	case EventDomainCall:
		g.frame = ev.Frame
		g.applyDomain(ev)
	}
}

// applyTextEvent 把运行核的文本事件写进待显示缓冲镜像。
//
// 事件只带字节；_TEXT_FLAG 由帧增量/快照同步。这里不产出字形（字形由运行核
// 的 TextState 承担，宿主直接用 vm.Text().TextRuns()）。
func (g *GfxState) applyTextEvent(ev *VmEvent) {
	id := g.textLayerPath(ev.LayerID)
	g.currentText = id
	if g.textPending == nil {
		g.textPending = &textPending{}
	}
	// 待显示缓冲只是诊断镜像；上限兜底防止长会话无界增长（引擎侧权威文本
	// 状态在运行核的 TextState 里，这里的镜像只给帧投影用）。
	const maxPendingText = 1 << 16
	if len(g.textPending.bytes)+len(ev.Bytes) > maxPendingText {
		g.textPending.bytes = g.textPending.bytes[:0]
	}
	g.textPending.bytes = append(g.textPending.bytes, ev.Bytes...)
	g.textPending.flags = nil
	if g.text != nil && g.text.Slots != nil {
		g.textPending.style = *g.text.Slots.Active()
	}
	g.textPending.frame = ev.Frame
}

// textLayerPath 把 TEXT[ID] 的脚本 ID 规范化为 gfx 图层路径。
//
// 官方 TEXT 处理体先把 ID 过 FUN_004141e4（路径规范化：相对 ID 落在默认根组
// W0 下，`:/` 绝对路径保持），再交 FUN_00414559 按字节哈希 + 逐字节比较查层表。
// 空 ID 保留空键：官方此时 [state+0x00] 不改变/解析不到层。
func (g *GfxState) textLayerPath(raw []byte) LayerID {
	if len(raw) == 0 {
		return LayerID(nil)
	}
	return NormalizePath(raw, nil, false).Path
}

// ApplyTextFrame 应用运行核提交的文本增量（官方 FUN_00404914 的 step 日志）。
//
// 同一 (layer, page_clear_seq) 内按 applied 增量应用；层或换页世代变化时重置。
// TEXT[CLEAR] 不经过这里（它只清 VM 待显示缓冲）。
func (g *GfxState) ApplyTextFrame(frame *GfxTextFrame) {
	if frame == nil {
		return
	}
	id := g.textLayerPath(frame.LayerID)
	changed := !g.textSurface.hasLayer || string(g.textSurface.layer) != string(id) ||
		g.textSurface.pageSeq != frame.PageClearSeq
	if changed {
		// 修订号必须全局单调（层切换/换页也不能回到 0），否则布局投影缓存
		// 会用旧层的同号项命中。
		rev := g.textSurface.rev + 1
		g.textSurface = textSurfaceState{layer: id, hasLayer: true, pageSeq: frame.PageClearSeq, rev: rev}
	}
	g.currentText = id
	// 待显示缓冲只做诊断镜像；内容没变（长 WAIT 的同一行）时不重复克隆。
	pendingChanged := g.textPending == nil ||
		string(g.textPending.bytes) != string(frame.Bytes) ||
		string(g.textPending.flags) != string(frame.Flags)
	if pendingChanged {
		style := TextStyle{}
		if g.text != nil && g.text.Slots != nil {
			style = *g.text.Slots.Active()
		}
		g.textPending = &textPending{
			bytes: append([]byte(nil), frame.Bytes...),
			flags: append([]byte(nil), frame.Flags...),
			style: style, frame: g.frame,
		}
	}
	// 增量应用：正常从 applied 拉取；若 first_step 落后（重放/重置）则跳过
	// 已应用的重叠部分。
	skip := 0
	if frame.FirstStep < g.textSurface.applied {
		skip = g.textSurface.applied - frame.FirstStep
	}
	if len(id) != 0 && skip < len(frame.Steps) {
		if node := g.nodes[string(id)]; node != nil {
			g.commitTextFrame(node.layer, frame.Steps[skip:])
		}
	}
	for i := skip; i < len(frame.Steps); i++ {
		step := &frame.Steps[i]
		switch step.Kind {
		case TextStepGlyph:
			g.textSurface.glyphs = append(g.textSurface.glyphs, textGlyphFromDraw(&step.Glyph))
		case TextStepPageClear:
			// 官方 case 'P' 是 zero_fill 整个层表面：同层上的 CGACT[TEXT] 像素
			// 也必须一起清。
			g.textSurface.glyphs = nil
			if g.textSurface.hasLayer {
				g.clearLayerTexts(g.textSurface.layer)
			}
		}
	}
	g.textSurface.applied = frame.FirstStep + len(frame.Steps)
	if changed || len(frame.Steps) > 0 {
		g.textSurface.rev++
		if len(frame.Steps) > 0 {
			g.visualRev++
		}
	}
	g.textLayoutProj = nil
}

// textGlyphFromDraw 把运行核字形投影成 gfx 字形。
func textGlyphFromDraw(d *TextGlyphDraw) TextGlyph {
	return TextGlyph{
		Bytes: append([]byte(nil), d.Bytes...),
		Codec: d.Codec, Full: d.Full,
		X: d.X, Y: d.Y, Width: d.Width, Height: d.Height,
		Style: TextGlyphStyle{
			FG: d.FG, BG: d.BG, Antialias: d.Antialias,
			Gradation: d.Gradation, Bold: d.Bold,
		},
		DrawMode: d.DrawMode, BNO: d.BNO,
	}
}

// ClearTextPending 只清「待显示缓冲」诊断镜像（不动已提交字形）。
func (g *GfxState) ClearTextPending() {
	g.textPending = nil
}

// ClearText 清空自动文本状态（引擎重置/探针重置；**不是** TEXT[CLEAR] 语义）。
func (g *GfxState) ClearText() {
	g.textPending = nil
	rev := g.textSurface.rev + 1
	g.textSurface = textSurfaceState{rev: rev}
	g.currentText = nil
	g.textLayoutProj = nil
}

// TextLayerSurface 返回 TEXT[ID] 目标层当前表面宽高（未命中/无表面 = false）。
//
// This is deliberately the layer's image rectangle (`LayerKind::Image.size` in
// the reference `GfxState::text_layer_surface`), not the CGINFO view. A COPY2
// region writes only `DisplayRect`; using it here would shrink the wrap width
// to the copied block instead of the target surface the glyphs are drawn on.
func (g *GfxState) TextLayerSurface(rawID []byte) (int64, int64, bool) {
	if len(rawID) == 0 {
		return 0, 0, false
	}
	id := g.textLayerPath(rawID)
	n := g.nodes[string(id)]
	if n == nil || n.layer.IsGroup() {
		return 0, 0, false
	}
	size := n.layer.ImageSize()
	if size == nil || size.Width == 0 || size.Height == 0 {
		return 0, 0, false
	}
	return int64(size.Width), int64(size.Height), true
}

// clearLayerTexts 层像素被重写：清空该层文本内容并发全局新修订号。
func (g *GfxState) clearLayerTexts(id LayerID) {
	// 自动文本的已提交字形也是层表面像素：层被重写时必须一起清。
	if g.textSurface.hasLayer && string(g.textSurface.layer) == string(id) {
		g.textSurface.glyphs = nil
		g.textSurface.rev++
	}
	key := string(id)
	texts, ok := g.text.Draws[key]
	if !ok || len(texts) == 0 {
		return
	}
	images := 0
	for i := range texts {
		if texts[i].Image != nil {
			images++
		}
	}
	if images > 0 {
		g.pushDiag("CGACT", gfxVerbose(gfxCodeParamNonVisual,
			"清文本层 %s: 丢弃 %d 条图像字形(共 %d 条)", id.Display(), images, len(texts)))
	}
	g.textRevisionSeq++
	rev := g.textRevisionSeq
	g.text.Draws[key] = nil
	g.textRevs[key] = rev
}

// textLayoutNow 返回自动文本层的排版（只接受当前层的已提交字形）。
//
// 引擎只有一个全局文本状态和一个当前层（TEXT[ID] 解析）；旧层只保留已画到
// 表面的像素，不参与本帧自动排版。
func (g *GfxState) textLayoutNow() *TextLayoutFrame {
	if !g.textSurface.hasLayer || len(g.textSurface.glyphs) == 0 {
		return nil
	}
	layer := g.textSurface.layer
	if g.nodes[string(layer)] == nil {
		// 层被删除/重建后不再画旧字形。
		return nil
	}
	rev := g.textSurface.rev
	if g.textLayoutProj != nil && g.textLayoutRev == rev {
		return g.textLayoutProj
	}
	style := TextStyle{}
	if g.text != nil && g.text.Slots != nil {
		style = *g.text.Slots.Active()
	}
	proj := &TextLayoutFrame{
		Target: layer, HasTarget: true,
		Style:       style,
		Glyphs:      append([]TextGlyph(nil), g.textSurface.glyphs...),
		LineHeight:  style.LineHeight(),
		Chars:       len(g.textSurface.glyphs),
		FlagsSource: "text_flag",
	}
	g.textLayoutRev = rev
	g.textLayoutProj = proj
	return proj
}

// textRevisionsNow 返回每层文本修订号（后端合成缓存键）。
func (g *GfxState) textRevisionsNow() map[string]uint64 {
	out := make(map[string]uint64, len(g.text.Draws))
	for k := range g.text.Draws {
		out[k] = g.textRevs[k]
	}
	return out
}

// --- 命令分派 ---

// applyDomain 处理域事件（CG/CGACT/WINDOW/…）。
func (g *GfxState) applyDomain(ev *VmEvent) {
	switch ev.Name {
	case "CG", "CGACT", "CGEND", "CLIPEND", "CLEAR", "WINDOW", "WINDOWEND", "YMV", "YMVEND":
		// Conservative for commands that may change visible pixels, including
		// same-tick reordering and transforms. Read-only CGINFO is not dirty.
		g.visualRev++
	}
	switch ev.Name {
	case "CG":
		g.applyCG(ev.Args)
	case "CGACT":
		g.applyCGAct(ev.Args)
	case "CGEND", "CLIPEND":
		g.applyCGEnd(ev.Args)
	case "FONT":
		// 样式槽由运行核直接写 GfxTextState（op_font.go）；事件只作事实记录。
	case "CLEAR":
		g.applyClear(ev)
	case "WINDOW":
		g.applyWindow(ev.Args)
	case "WINDOWEND":
		g.applyWindowEnd(ev.Args)
	case "BUTTON":
		g.applyButton(ev)
	case "MENU":
		g.applyMenu(ev.Args)
	case "MENUEND":
		g.applyMenuEnd(ev.Args)
	case "YMV":
		g.applyYMV(ev.Args)
	case "YMVEND":
		g.applyYMVEnd(ev.Args)
	case "TEXT":
		// TEXT 状态归运行核；gfx 只记录当前文本层（供文本表面投影命中层）。
		g.currentText = g.textLayerPath(strArgByName(g, ev.Name, ev.Args, "ID"))
	case "CGINFO", "FONTINFO", "WINDOWINFO", "YMVINFO", "MOVIEINFO",
		"CLIPACT", "CLIPINFO", "CAPTION", "CODEC":
		// INFO 查询由 VM 同步读 gfx；事件只是事实记录，不挂未实现诊断。
	case "MOVIE", "MOVIEEND":
		// MOVIE 族是全屏宿主影片：状态与解码归运行核/宿主。
	case "COPY":
		g.pushDiag("COPY", gfxUnimplemented(gfxCodeCommandUnimplemented,
			"独立 COPY 命令未接线；请用 CGACT[COPY/COPY2]"))
	// PASS 2 的动作族：这里先给显式分派入口与未实装诊断，避免它们落进
	// 「命令不在表内」的泛化分支（那会把已知命令误标成未知命令）。
	case "IMAGE", "IMAGEEND", "TRANSITION", "TRANSITIONEND", "MASK", "MASKEND", "GROUP":
		g.pushDiag(ev.Name, gfxUnimplemented(gfxCodeCommandUnimplemented,
			"`%s` 是 PASS 2 的图形动作族;当前只记录事件,不改变图层状态", ev.Name))
	default:
		if g.paramsLoaded && !g.params.Known(ev.Name) {
			g.pushDiag(ev.Name, gfxUnimplemented(gfxCodeCommandUnknown,
				"命令 `%s` 不在工程 ysc 表中,无法解析参数名", ev.Name))
			return
		}
		g.pushDiag(ev.Name, gfxUnimplemented(gfxCodeCommandUnimplemented,
			"图形域命令未接线(首屏未使用)"))
	}
}

// strArgByName 按参数名取字符串原字节（找不到返回 nil）。
func strArgByName(g *GfxState, command string, args []ArgValue, name string) []byte {
	for i := range args {
		if g.paramName(command, args[i].Slot) != name {
			continue
		}
		if args[i].Value.Kind == ValueStr {
			return args[i].Value.Str
		}
		return nil
	}
	return nil
}

// applyButton 处理 BUTTON（登记可点击区域；ID 命中即改，带 FILE 即建）。
func (g *GfxState) applyButton(ev *VmEvent) {
	var id LayerID
	var file []byte
	var x, y, w, h, value int64
	hasFile := false
	for _, a := range ev.Args {
		switch g.paramName(ev.Name, a.Slot) {
		case "ID", "RID", "MID":
			if a.Value.Kind == ValueStr {
				id = LayerID(a.Value.Str)
			}
		case "FILE":
			if a.Value.Kind == ValueStr {
				file = a.Value.Str
				hasFile = true
			}
		case "X":
			if n, ok := a.Value.AsInt(); ok {
				x = n
			}
		case "Y":
			if n, ok := a.Value.AsInt(); ok {
				y = n
			}
		case "SX", "W":
			if n, ok := a.Value.AsInt(); ok {
				w = n
			}
		case "SY", "H":
			if n, ok := a.Value.AsInt(); ok {
				h = n
			}
		case "VALUE", "NO":
			if n, ok := a.Value.AsInt(); ok {
				value = n
			}
		}
	}
	if len(id) == 0 {
		return
	}
	key := string(id)
	if !hasFile {
		delete(g.buttons, key)
		return
	}
	g.buttons[key] = &GfxButton{ID: id, File: append([]byte(nil), file...), X: x, Y: y, W: w, H: h, Value: value}
}

// GfxMenuEntry 是一个菜单层（MENU[ID=…]；手册 menu/menu.html）。
//
// MENU 只建立/修改菜单层，本身不显示；WINDOW[MENUID=:/M0] 才把菜单层集绑定
// 为窗口菜单栏（宿主原生菜单，内核无窗口系统）。这里保存完整状态供宿主消费。
type GfxMenuEntry struct {
	// HasName 区分「未给 NAME」与「NAME=""（分隔线）」。
	HasName bool
	Name    []byte
	// HasE / E：0 = 暂时不存在。
	HasE bool
	E    int64
	// HasA / A：0 = 灰色不可选，否则 0..256。
	HasA bool
	A    int64
	// HasZ / Z：优先级。
	HasZ bool
	Z    int64
	// HasCheck / Check：复选标记。
	HasCheck bool
	Check    int64
	// HasCode / Code：被选中时写入 @_MENUCODE 的值（宿主消费）。
	HasCode bool
	Code    int64
}

// applyMenu 处理 MENU（菜单层属性增量更新；本体不显示）。
//
// 内核没有原生窗口菜单栏；这里保留官方语义要求的菜单层状态，供宿主消费。
func (g *GfxState) applyMenu(args []ArgValue) {
	var id []byte
	var entry GfxMenuEntry
	for _, a := range args {
		name := g.paramName("MENU", a.Slot)
		switch name {
		case "ID":
			if a.Value.Kind == ValueStr {
				id = a.Value.Str
			}
		case "NAME":
			if a.Value.Kind == ValueStr {
				entry.HasName = true
				entry.Name = append([]byte(nil), a.Value.Str...)
			}
		case "E", "A", "Z", "CHECK", "CODE":
			n, ok := a.Value.AsInt()
			if !ok {
				continue
			}
			switch name {
			case "E":
				entry.HasE, entry.E = true, n
			case "A":
				entry.HasA, entry.A = true, n
			case "Z":
				entry.HasZ, entry.Z = true, n
			case "CHECK":
				entry.HasCheck, entry.Check = true, n
			case "CODE":
				entry.HasCode, entry.Code = true, n
			}
		default:
			g.pushDiag("MENU", gfxUnimplemented(gfxCodeParamNonVisual,
				"MENU 参数 `%s` 未分类", name))
		}
	}
	if len(id) == 0 {
		g.pushDiag("MENU", gfxRecoverable(gfxCodeArgMissing, "MENU 缺 ID"))
		return
	}
	// 逐项覆盖：只写本次给出的属性（手册示例就是增量更新）。
	slot := g.menu[string(id)]
	if slot == nil {
		slot = &GfxMenuEntry{}
		g.menu[string(id)] = slot
	}
	if entry.HasName {
		slot.HasName, slot.Name = true, entry.Name
	}
	if entry.HasE {
		slot.HasE, slot.E = true, entry.E
	}
	if entry.HasA {
		slot.HasA, slot.A = true, entry.A
	}
	if entry.HasZ {
		slot.HasZ, slot.Z = true, entry.Z
	}
	if entry.HasCheck {
		slot.HasCheck, slot.Check = true, entry.Check
	}
	if entry.HasCode {
		slot.HasCode, slot.Code = true, entry.Code
	}
}

// applyMenuEnd 处理 MENUEND（删除菜单层条目）。
func (g *GfxState) applyMenuEnd(args []ArgValue) {
	for _, a := range args {
		if g.paramName("MENUEND", a.Slot) != "ID" {
			continue
		}
		if a.Value.Kind == ValueStr {
			delete(g.menu, string(a.Value.Str))
		}
	}
}

// MenuEntries 返回菜单层状态（按键名稳定排序；诊断/宿主消费用）。
func (g *GfxState) MenuEntries() map[string]*GfxMenuEntry {
	out := make(map[string]*GfxMenuEntry, len(g.menu))
	for k, v := range g.menu {
		out[k] = v
	}
	return out
}

// applyClear 清屏（引擎默认黑）。
//
// 清屏由帧的 Clear 承担；CLEAR 命令把视口重置为默认黑。官方帧入口无
// 显式 Clear 证据（DIV-GFX-010），这里保留引擎缺省黑。
func (g *GfxState) applyClear(ev *VmEvent) {
	g.config.Clear = DefaultClearBlack()
}

// applyWindow 处理窗口命令（NO 0..3 的状态机）。
func (g *GfxState) applyWindow(args []ArgValue) { g.applyWindowInner(args) }

// applyWindowEnd 删除子窗口（NO 1..3）。
func (g *GfxState) applyWindowEnd(args []ArgValue) { g.applyWindowEndInner(args) }

// --- 参数应用 ---

// findParam 取某命名参数（找不到返回 nil）。
func findParam(params []gfxParam, name string) *gfxParam {
	for i := range params {
		if params[i].Name == name {
			return &params[i]
		}
	}
	return nil
}

// findParamStr 取字符串参数原字节。
func findParamStr(params []gfxParam, name string) ([]byte, bool) {
	p := findParam(params, name)
	if p == nil {
		return nil, false
	}
	return p.Value.AsBytes()
}

// findParamInt 取整数参数（浮点仅整值）。
func findParamInt(params []gfxParam, name string) (int64, bool) {
	p := findParam(params, name)
	if p == nil {
		return 0, false
	}
	return p.Value.AsInt()
}

// findParamF64 取浮点参数（整数也接受）。
func findParamF64(params []gfxParam, name string) (float64, bool) {
	p := findParam(params, name)
	if p == nil {
		return 0, false
	}
	return p.Value.AsF64()
}

// paramTruthy 报告某参数被置位（非零/非空）。
func paramTruthy(params []gfxParam, name string) bool {
	p := findParam(params, name)
	return p != nil && p.Value.Truthy()
}

// takeFile 从参数里取 FILE（空串 → 1×1 黑图；类型不符 → 诊断）。
func takeFile(params []gfxParam, diags *[]diag.Diag) (TextureRef, bool) {
	for i := range params {
		if params[i].Name != "FILE" {
			continue
		}
		switch params[i].Value.Kind {
		case ValueStr:
			b := params[i].Value.Str
			if len(b) == 0 {
				return TextureRef{Kind: TextureKindSolidBlack1x1}, true
			}
			return TextureAssetRef(b), true
		default:
			*diags = append(*diags, gfxRecoverable(gfxCodeArgType, "参数 `FILE` 期望字符串"))
			return TextureRef{}, false
		}
	}
	return TextureRef{}, false
}

// affineSlot 仿射/滤镜参数名 → 引擎字段（见 Affine 的绑定表）。
//
// 返回 nil 表示该名字没有对应字段 —— 调用方据此报诊断，而不是悄悄写进别的槽位。
func affineSlot(a *Affine, name string) *float64 {
	switch name {
	case "FBX":
		return &a.BX
	case "FBY":
		return &a.BY
	case "FCX":
		return &a.CX
	case "FCY":
		return &a.CY
	case "FEX":
		return &a.EX
	case "FEY":
		return &a.EY
	case "FEZ":
		return &a.EZ
	case "FRX":
		return &a.RX
	case "FRY":
		return &a.RY
	case "FRZ":
		return &a.RZ
	}
	return nil
}

// rectPaintFill 整层 RECTPAINT/2/3 之后的均匀表面颜色（RGBA）。
//
// EVID-J-02..04：RECTPAINT 写 RGB 并强制 alpha=255；RECTPAINT2 只写 alpha；
// RECTPAINT3 写整个 0xAARRGGBB。current 是原表面色，供 RECTPAINT2 保留 RGB。
func rectPaintFill(action ImageAction, set int64, hasSet bool, current *[4]uint8) (*[4]uint8, bool) {
	if !hasSet {
		return nil, false
	}
	v := uint32(set)
	switch action.Kind {
	case ImageActionRectPaint:
		px := [4]uint8{uint8((v >> 16) & 0xFF), uint8((v >> 8) & 0xFF), uint8(v & 0xFF), 255}
		return &px, true
	case ImageActionRectPaint2:
		base := [4]uint8{0, 0, 0, 255}
		if current != nil {
			base = *current
		}
		px := [4]uint8{base[0], base[1], base[2], uint8(v & 0xFF)}
		return &px, true
	case ImageActionRectPaint3:
		px := [4]uint8{uint8((v >> 16) & 0xFF), uint8((v >> 8) & 0xFF), uint8(v & 0xFF), uint8((v >> 24) & 0xFF)}
		return &px, true
	}
	return nil, false
}

// countImageActions 统计被置位的图像动作个数。
func countImageActions(params []gfxParam) int {
	n := 0
	for _, name := range imageActionOrder {
		if paramTruthy(params, name) {
			n++
		}
	}
	return n
}

// firstImageAction 取第一个出现的图像动作（参数顺序即编译器窗口顺序）。
func firstImageAction(params []gfxParam) (ImageAction, bool) {
	for i := range params {
		if !params[i].Value.Truthy() {
			continue
		}
		if a, ok := imageActionByName[params[i].Name]; ok {
			return a, true
		}
	}
	return ImageAction{}, false
}

// argInt 是事件 Value 的整数读取（浮点仅整值）。
func argInt(v Value) (int64, bool) {
	if v.Kind == ValueInt {
		return v.Int, true
	}
	if v.Kind == ValueFloat && v.Float == math.Trunc(v.Float) && isFinite(v.Float) {
		return int64(v.Float), true
	}
	return 0, false
}

// clampFrame 是 YMV 帧号钳位（官方 <0 → 0、>= 帧数 → 帧数-1）。
func clampFrame(frame int64, frames uint32) uint32 {
	if frames == 0 {
		return 0
	}
	max := int64(frames) - 1
	if frame < 0 {
		return 0
	}
	if frame > max {
		return uint32(max)
	}
	return uint32(frame)
}

// displayKey 是资产 key 的稳定显示形式。
func displayKey(key []byte) string { return LayerID(key).Display() }

// paramNameFallback 返回命令的参数名（来自工程 ysc 表投影的常见槽位）。
//
// 该表只用于域事件的参数识别兜底；真正零硬编码的解析由会话注入的
// nameResolver（vm.ParamName）提供。这里按官方 0.495 的常见槽序给出。
func paramNameFallback(cmd string, slot int) string {
	var names []string
	switch cmd {
	case "CG":
		names = cgParamNames
	case "CGACT":
		names = cgactParamNames
	case "CGEND", "CLIPEND":
		names = []string{"ID", "IDNO"}
	case "WINDOW":
		names = windowParamNames
	case "WINDOWEND":
		names = []string{"NO"}
	case "MENU", "MENUEND":
		names = []string{"ID", "NAME", "E", "A", "Z", "CHECK", "CODE"}
	case "YMV", "YMVEND":
		names = []string{"ID", "IDNO", "FILE", "FRAME"}
	case "BUTTON":
		names = []string{"ID", "FILE", "X", "Y", "SX", "SY", "VALUE"}
	case "CGINFO":
		names = cginfoParamNames
	default:
		return ""
	}
	if slot < 0 || slot >= len(names) {
		return ""
	}
	return names[slot]
}

// formatCodecAlive 防止 format 包在当前文件被误删且无引用（保持编译稳定）。
var _ = format.CodecCp932
