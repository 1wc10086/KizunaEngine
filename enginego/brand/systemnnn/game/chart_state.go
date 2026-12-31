package game

// 本文件移植 SELECTCHART 的会话状态：图表/运行态/进度的持有、图表配置、
// 变量读取器，以及 save 包的图表接口适配（节点文件、旧版回调、安装识别）。
//
// 参考实现把图表运行态放在 GameSession::Impl 里；这里同样挂在 Session 上，
// 进度与选择表则交给 RuntimeContext 跨会话共享。

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/brand/systemnnn/script"
)

// 旧版图表回调使用的固定变量名（CP932 原始字节）。
const (
	chartLegacyCurrentVar  = "\x8c\xbb\x8d\xdd\x92\x6e"         // 現在地
	chartLegacyReservedVar = "\x8c\xa9\x82\xbd\x97\x5c\x96\xf1" // 見た予約
)

// chartGraphAdapter 把 runtime.Graph 适配成 save 包的图表接口。
//
// save 不 import runtime（下层不能依赖上层），所以转换放在这里；
// 进度/运行态结构字段完全一致，直接做结构转换，切片共享底层数组。
type chartGraphAdapter struct{ graph *nnnruntime.Graph }

var (
	_ save.ChartNodeGraph   = chartGraphAdapter{}
	_ save.LegacyChartGraph = chartGraphAdapter{}
)

func (a chartGraphAdapter) Configured() bool { return a.graph != nil && a.graph.Configured() }

func (a chartGraphAdapter) Variant() save.ChartVariant {
	if a.graph.Variant() == nnnruntime.ChartVariantLegacy {
		return save.ChartVariantLegacy
	}
	return save.ChartVariantSelect
}

func (a chartGraphAdapter) RunDefaults() save.RunState {
	return save.RunState(a.graph.RunDefaults())
}

func (a chartGraphAdapter) ValidRun(run save.RunState) bool {
	return a.graph.ValidRun(nnnruntime.ChartRunState(run))
}

func (a chartGraphAdapter) SlotPath(slot save.Value) string { return a.graph.LegacySlotPath(slot) }

func (a chartGraphAdapter) GlobalDefaults() save.ChartProgress {
	return save.ChartProgress(a.graph.GlobalDefaults())
}

func (a chartGraphAdapter) SlotCapacity() int { return a.graph.SlotCapacity() }

func (a chartGraphAdapter) ValidProgress(progress save.ChartProgress) bool {
	return a.graph.ValidProgress(nnnruntime.ChartProgress(progress))
}

func (a chartGraphAdapter) Node(slot save.Value) (save.ChartNode, bool) {
	node := a.graph.Node(slot)
	if node == nil {
		return save.ChartNode{}, false
	}
	return save.ChartNode{Page: node.Page, Routes: node.Routes}, true
}

func (a chartGraphAdapter) SetEnabled(run *save.RunState, slot save.Value, enabled bool) bool {
	state := nnnruntime.ChartRunState(*run)
	changed := a.graph.SetEnabled(&state, slot, enabled)
	*run = save.RunState(state)
	return changed
}

func (a chartGraphAdapter) Complete(progress *save.ChartProgress, slot save.Value) bool {
	state := nnnruntime.ChartProgress(*progress)
	complete := a.graph.Complete(state, slot)
	*progress = save.ChartProgress(state)
	return complete
}

func (a chartGraphAdapter) MarkRoute(progress *save.ChartProgress, slot, route save.Value) bool {
	state := nnnruntime.ChartProgress(*progress)
	changed := a.graph.MarkRoute(&state, slot, route)
	*progress = save.ChartProgress(state)
	return changed
}

func (a chartGraphAdapter) Percent(progress save.ChartProgress, chartArgument save.Value) save.Value {
	return a.graph.Percent(nnnruntime.ChartProgress(progress), chartArgument)
}

func (a chartGraphAdapter) PageCount() int { return len(a.graph.Pages()) }

func (a chartGraphAdapter) Setup() save.ChartSetup {
	setup := a.graph.Setup()
	return save.ChartSetup{SlotVar: setup.SlotVar, WorkVar: setup.WorkVar, DisplayPageVar: setup.DisplayPageVar}
}

func (a chartGraphAdapter) EdgeIndex(from, to save.Value) (uint32, bool) {
	edge, ok := a.graph.EdgeIndex(from, to)
	return uint32(edge), ok
}

func (a chartGraphAdapter) RecordEdge(run *save.RunState, edge save.ChartEdge) bool {
	state := nnnruntime.ChartRunState(*run)
	changed := a.graph.RecordEdge(&state, nnnruntime.ChartRoad{From: edge.From, Edge: int(edge.Edge)})
	*run = save.RunState(state)
	return changed
}

// chartHost 提供 save.LegacyRecognizes 需要的安装视图。
type chartHost struct {
	root   string
	encode resource.FilenameEncoder
}

var _ save.LegacyChartHost = chartHost{}

func (h chartHost) FindConfig(folder, name string) string {
	path, err := nnnruntime.Find(h.root, folder, name, h.encode)
	if err != nil {
		return ""
	}
	return path
}

func (h chartHost) ReadText(path string) string {
	text, err := nnnruntime.ReadText(path)
	if err != nil {
		return ""
	}
	return text
}

func (h chartHost) GameInteger(key string) int {
	path := h.FindConfig("init", "game.xtx")
	if path == "" {
		return 0
	}
	return configInt(h.ReadText(path), key, 0)
}

func (h chartHost) NewLegacyGraph(root string, logicalWidth, logicalHeight int) save.LegacyChartGraph {
	graph, err := nnnruntime.NewChartGraph(root, script.Value(logicalWidth), script.Value(logicalHeight),
		h.encode, nnnruntime.ChartVariantLegacy)
	if err != nil || graph == nil {
		return nil
	}
	return chartGraphAdapter{graph: graph}
}

// chartAdapter 返回当前图表的 save 适配器。
func (s *Session) chartAdapter() chartGraphAdapter { return chartGraphAdapter{graph: s.chartGraph} }

// configureChart 惰性构造图表。
//
// 与参考一致：配置损坏只把 chart 标成不可用（chartFailed），
// 不影响剧情继续；返回 false 的调用方必须安静降级。
func (s *Session) configureChart() bool {
	if !s.chartAvailable || s.chartFailed {
		return false
	}
	if s.chartGraph != nil {
		return true
	}
	variant := nnnruntime.ChartVariantSelect
	if s.legacyChartActive {
		variant = nnnruntime.ChartVariantLegacy
	}
	graph, err := nnnruntime.NewChartGraph(s.root, script.Value(s.layoutWidth), script.Value(s.layoutHeight),
		s.filenameEncoder, variant)
	if err == nil && !graph.Configured() {
		err = &configError{detail: "Missing chart setup"}
	}
	if err != nil {
		s.warn("SELECTCHART: " + err.Error())
		s.chartFailed = true
		return false
	}
	name := "selectChart.xtx"
	if s.legacyChartActive {
		name = "chart.xtx"
	}
	s.chartMusic = modalMusic(s.readOptionalSetup(name))
	private := s.chartPrivateRoot
	if private == "" {
		private = s.slotDirectory()
	}
	s.chartStore = &save.ChartNodeStore{
		OriginalRoot: resource.FindDirectory(s.root, "sav", s.filenameEncoder),
		PrivateRoot:  private,
	}
	s.chartFunctions = make(map[script.Word]nnnruntime.ChartFunction)
	registered := make(map[string]bool)
	commands := graph.Setup().Commands
	for id := 0; id < s.registry.Size(); id++ {
		raw, ok := s.registry.GetName(id)
		if !ok {
			continue
		}
		folded := resource.FoldCP932(raw)
		for _, command := range commands {
			if registered[folded] || resource.FoldCP932(command.Name) != folded {
				continue
			}
			registered[folded] = true
			s.chartFunctions[script.Word(id)] = command.Function
		}
	}
	s.chartGraph = graph
	return true
}

// SetChartStorage 指定 chart 节点文件的私有目录（对应参考 set_chart_storage）。
func (s *Session) SetChartStorage(privateRoot string) {
	s.chartPrivateRoot = privateRoot
	if s.chartStore != nil {
		s.chartStore.PrivateRoot = privateRoot
	}
}

// chartStorageLayout 返回进度/选择表的存储布局。
func (s *Session) chartStorageLayout() nnnruntime.ChartStorageLayout {
	if s.legacyChartActive {
		return nnnruntime.ChartStorageLegacy
	}
	return nnnruntime.ChartStorageStandard
}

// chartPCMode 是节点文件状态里记录的游戏模式（旧图表用 51）。
func (s *Session) chartPCMode() nnnruntime.RuntimeMode {
	if s.legacyChartActive {
		return nnnruntime.RuntimeMode(51)
	}
	return nnnruntime.ModeSelectChart
}

// internalPCMode 把存档里的模式号映射成内部模式：旧图表的 51 就是 SELECTCHART。
func (s *Session) internalPCMode(mode int) nnnruntime.RuntimeMode {
	if s.legacyChartActive && mode == 51 {
		return nnnruntime.ModeSelectChart
	}
	return nnnruntime.RuntimeMode(mode)
}

// scriptMode 把内部模式写回脚本可见的模式号（旧图表 SELECTCHART 显示为 51）。
func (s *Session) scriptMode(mode script.Value) script.Value {
	if s.legacyChartActive && mode == script.Value(nnnruntime.ModeSelectChart) {
		return 51
	}
	return mode
}

// chartProgress 返回当前进度：优先 RuntimeContext 的共享进度；
// 没有时读一次旧版 mita/tsuka 表并缓存。
func (s *Session) chartProgress() (nnnruntime.ChartProgress, bool) {
	if live := s.runtime.ChartProgress(); live != nil {
		if s.chartGraph.ValidProgress(*live) {
			return *live, true
		}
		s.warn("SELECTCHART progress does not match the configured chart size")
		return nnnruntime.ChartProgress{}, false
	}
	if s.chartLegacyProgress == nil {
		progress := s.chartGraph.GlobalDefaults()
		if loaded, err := s.chartStore.LegacyProgress(s.chartAdapter()); err == nil {
			progress = nnnruntime.ChartProgress(loaded)
		} else {
			s.warn("SELECTCHART legacy progress: " + err.Error())
		}
		s.chartLegacyProgress = &progress
	}
	return *s.chartLegacyProgress, true
}

// writeChartProgress 提交进度；成功时请求系统存档。
func (s *Session) writeChartProgress(progress nnnruntime.ChartProgress) {
	if s.runtime.SetChartProgress(progress, s.chartStorageLayout()) {
		s.systemSaveRequested = true
	}
}

// currentChartRun 返回本次游玩的运行态，首次访问时初始化。
func (s *Session) currentChartRun() *nnnruntime.ChartRunState {
	if s.chartRun == nil {
		run := s.chartGraph.RunDefaults()
		if inherited := s.runtime.ChartSelection(); !s.legacyChartActive && inherited != nil &&
			inherited.Slots == s.chartGraph.SlotCapacity() && len(inherited.Enabled) == len(run.CanSelect) {
			run.CanSelect = append([]script.Word(nil), inherited.Enabled...)
		}
		s.chartRun = &run
		if s.legacyChartActive {
			s.runtime.SetChartSelection(s.chartGraph.SlotCapacity(), s.chartRun.CanSelect, s.chartStorageLayout())
		}
	}
	return s.chartRun
}

// chartVariables 构造图表变量读取器。
//
// saved 是存档/快照里的完整变量表；title 是标题画面的预览故事。
// 系统变量段永远读 RuntimeContext 的实时值。
func (s *Session) chartVariables(saved *[VariableCount]script.Value) nnnruntime.ChartReadVariable {
	title := s.chartTitleStory
	return func(name string) (script.Value, bool) {
		id := s.variableID(name)
		if id >= script.Word(VariableCount) {
			return 0, false
		}
		var local *[VariableCount]script.Value
		if saved != nil {
			local = saved
		} else if title != nil {
			local = &title.Vars
		}
		if local != nil && !s.systemVariable(id) {
			return local[id], true
		}
		return s.GetVarData(id), true
	}
}

// seedChartTitleStory 准备标题画面打开图表时使用的预览故事。
func (s *Session) seedChartTitleStory() bool {
	s.chartTitleStory = s.runtime.PreviewStory()
	if s.chartTitleStory != nil {
		return true
	}
	story := &nnnruntime.PreviewStoryState{}
	s.loadVariableDefaults(&story.Vars, nil)
	names := s.runtime.RuntimeText()
	story.Surname = names.Surname
	story.GivenName = names.GivenName
	s.chartTitleStory = story
	return true
}

// setChartDisplayPage 写回当前显示页（旧图表从 1 开始）。
func (s *Session) setChartDisplayPage(page script.Value) {
	if s.legacyChartActive {
		page++
	}
	id := s.variableID(s.chartGraph.Setup().DisplayPageVar)
	if id >= script.Word(VariableCount) {
		return
	}
	if s.chartTitleStory == nil || s.systemVariable(id) {
		s.SetVarData(id, page)
		return
	}
	if s.chartTitleStory.Vars[id] == page {
		return
	}
	story := *s.chartTitleStory
	story.Vars[id] = page
	s.chartTitleStory = &story
	s.runtime.SetPreviewStory(&story)
}

// RestoreChartProgress 用外部进度覆盖共享 chart 进度（对应参考 API）。
func (s *Session) RestoreChartProgress(progress nnnruntime.ChartProgress) bool {
	if !s.configureChart() || !s.chartGraph.ValidProgress(progress) {
		return false
	}
	s.runtime.SetChartProgress(progress, s.chartStorageLayout())
	return true
}

// ValidateChartFile 判断一个相对 sav/ 路径与内容是否属于本作的 chart 数据。
//
// 这是参考 GameSession::validate_chart_file 的移植，用于宿主导入外部存档
// 前做白名单校验：只接受 mita/tsuka 表和图表节点文件。
func ValidateChartFile(root, relativeSavPath string, data []byte, encode resource.FilenameEncoder) bool {
	if relativeSavPath == "" || strings.HasPrefix(relativeSavPath, "/") ||
		len(data) > save.ChartNodeMaxBytes {
		return false
	}
	if strings.ContainsAny(relativeSavPath, "\\:") {
		return false
	}
	for _, component := range strings.Split(relativeSavPath, "/") {
		if component == "" || component == "." || component == ".." {
			return false
		}
	}
	path := resource.FoldCP932(relativeSavPath)
	host := chartHost{root: root, encode: encode}
	old := save.LegacyRecognizes(root, host)
	variant := nnnruntime.ChartVariantSelect
	if old {
		variant = nnnruntime.ChartVariantLegacy
	}
	graph, err := nnnruntime.NewChartGraph(root, 800, 600, encode, variant)
	if err != nil || !graph.Configured() {
		return false
	}
	adapter := chartGraphAdapter{graph: graph}
	progress := graph.GlobalDefaults()
	prefix := ""
	if old {
		prefix = "mushiex/"
	}
	if path == prefix+"mita.dat" {
		return len(data) == len(progress.Seen)
	}
	if path == prefix+"tsuka.dat" {
		return len(data) == len(progress.Traversed)
	}
	slash := strings.LastIndexByte(path, '/')
	if slash < 0 {
		return false
	}
	file := path[slash+1:]
	if len(file) < 9 || file[:4] != "slot" || file[len(file)-4:] != ".dat" {
		return false
	}
	number := file[4 : len(file)-4]
	if number == "" || (len(number) > 1 && number[0] == '0') || number[0] < '0' || number[0] > '9' {
		return false
	}
	parsed, err := strconv.ParseInt(number, 10, 32)
	if err != nil {
		return false
	}
	slot := script.Value(parsed)
	if graph.Node(slot) == nil {
		return false
	}
	expected := prefix + graph.LegacySlotPath(slot)
	// 参考的私有根下面有 emberfall.chart/ 子目录；本移植的私有根就是
	// sav/ 本身，因此两种前缀都接受。
	if path != expected && !(prefix == "" && path == "emberfall.chart/"+expected) {
		return false
	}
	var node *save.ChartNodeSave
	if old {
		node, err = save.LegacyParseNode(data, adapter)
	} else {
		node, err = save.ParseChartNode(data, adapter)
	}
	if err != nil || node == nil {
		return false
	}
	if old {
		return node.Status.GameMode == 51
	}
	return node.Status.GameMode == int(nnnruntime.ModeSelectChart) ||
		node.Status.GameMode == int(nnnruntime.ModeTitle)
}
