package runtime

import (
	"math"
	"strconv"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/script"
)

// ChartSlotCapacity validates the configured page/block slot extent.
func ChartSlotCapacity(pages, blockSize script.Value) (int, error) {
	if pages < 1 || pages > 32 || blockSize < 1 ||
		int64(pages)*int64(blockSize) > int64(MaxProgressSlots) {
		return 0, chartError("Invalid chart page or slot count")
	}
	return int(pages) * int(blockSize), nil
}

// ConfiguredSlotCapacity applies the chart list setup defaults.
func ConfiguredSlotCapacity(config *NameListSetup) (int, error) {
	return ChartSlotCapacity(config.Integer("chartListNumber", 1), config.Integer("chartBlockSize", 1000))
}

// ChartPoint is a chart-space coordinate.
type ChartPoint struct{ X, Y script.Value }

// ChartRect is a chart-space rectangle.
type ChartRect struct{ X, Y, W, H script.Value }

// ChartNode is one parsed chart node (a graph vertex).
type ChartNode struct {
	Slot, Page      script.Value
	Center          ChartPoint
	Routes          script.Value
	Next            []script.Value
	Previous        []script.Value
	ConditionVar    string
	Description     []string
	NextDescription []string
}

// ChartPage is one parsed chart page.
type ChartPage struct {
	ID, Extent, BackExtent script.Value
	Slots                  []script.Value
	BackTiles              []string
	CenterAsset            string
	MinimapAsset           string
	MinimapBase            ChartPoint
	MinimapArea            ChartRect
}

// ChartFunction is a script-callable chart function.
type ChartFunction int

const (
	ChartFuncSetRoute ChartFunction = iota
	ChartFuncGetChartPercent
	ChartFuncCheckCompSlot
	ChartFuncOpenChart
	ChartFuncSlotOn
	ChartFuncSlotOpen
)

// ChartCommand is an enabled function and the script name that invokes it.
type ChartCommand struct {
	Function ChartFunction
	Name     string
}

// ChartSetup is the parsed selectchart.xtx/chart.xtx configuration.
type ChartSetup struct {
	BlockSize, BasicCharts, Width, Height    script.Value
	SlotArea                                 ChartRect
	SlotWidth, SlotHeight                    script.Value
	CenterLayer, CenterMultiplier            script.Value
	ScrollSpeed, MainCapture                 script.Value
	CaptureReverse, JumpMinimap              bool
	AllClick, WarnRevisit, AutoNext          bool
	ScriptTiles                              bool
	SelectSound, OverSound                   script.Value
	SlotVar, WorkVar, DisplayPageVar         string
	OpenVar, PercentVar, CompleteVar         string
	NewMarkVar                               string
	UnseenAsset, CurrentAsset, CompleteAsset string
	Commands                                 []ChartCommand
}

// ChartAtlasSlice is one slot sprite inside a chart atlas sheet.
type ChartAtlasSlice struct {
	Asset  string
	Source ChartRect
}

// ChartVariant selects the modern select chart or the legacy chart callback.
type ChartVariant int

const (
	ChartVariantSelect ChartVariant = iota
	ChartVariantLegacy
)

// ChartRunState follows one playthrough and is captured per node slot.
type ChartRunState struct {
	MoveRoad  []byte
	CanSelect []script.Word
}

// ChartReadVariable resolves a script variable. Missing variables are
// unresolved, not equivalent to a resolved zero.
type ChartReadVariable func(name string) (script.Value, bool)

// ChartAccess is the reachability of a node from the current one.
type ChartAccess int

const (
	ChartAccessLocked ChartAccess = iota
	ChartAccessForward
	ChartAccessRevisit
)

// ChartNodeStyle is the visual state of a node.
type ChartNodeStyle script.Value

const (
	ChartNodeStyleUnseen       ChartNodeStyle = -1
	ChartNodeStyleSeen         ChartNodeStyle = 0
	ChartNodeStyleHover        ChartNodeStyle = 1
	ChartNodeStyleForward      ChartNodeStyle = 2
	ChartNodeStyleCurrent      ChartNodeStyle = 3
	ChartNodeStyleCurrentHover ChartNodeStyle = 4
	ChartNodeStyleDisabled     ChartNodeStyle = 5
)

// ChartEdgeStyle is the visual state of a route edge.
type ChartEdgeStyle script.Value

const (
	ChartEdgeStyleCurrentPath ChartEdgeStyle = iota
	ChartEdgeStyleTraversed
	ChartEdgeStyleUnvisited
	ChartEdgeStyleForward
	ChartEdgeStyleHover
)

// ChartVisit is the current node/page/scroll selection.
type ChartVisit struct {
	Current, Page, ScrollY script.Value
}

// ChartHit is the pointer hit-test result.
type ChartHit struct {
	Candidate, Description script.Value
	Access                 ChartAccess
}

// ChartBranch is a confirmed move from one node to another.
type ChartBranch struct {
	From, To    script.Value
	RestoreNode bool
	Confirm     bool
}

// ChartRoad identifies one outgoing edge of a node.
type ChartRoad struct {
	From script.Value
	Edge int
}

// ChartCheckpoint is one staged chart action.
type ChartCheckpoint struct {
	Slot, WorkSlot script.Value
	MarkSeen       *script.Value
	DisplayPage    *script.Value
	Road           *ChartRoad
	Mode           RuntimeMode
}

// ChartSlotOpen is a checkpoint plus the work slot to restore afterwards.
type ChartSlotOpen struct {
	Checkpoint  ChartCheckpoint
	RestoreWork script.Value
}

// ChartVariableWrite is a staged script-variable write.
type ChartVariableWrite struct {
	Name  string
	Value script.Value
}

// ChartFunctionResult reports the effects of one chart function call.
type ChartFunctionResult struct {
	ProgressChanged bool
	RunChanged      bool
	SaveSystem      bool
	Write           *ChartVariableWrite
	OpenSlot        *ChartSlotOpen
}

// ChartSavedVariables is the 1000-variable chart-node save image.
type ChartSavedVariables [1000]script.Value

// RestoresVariable reports whether a chart-node save restores variable index:
// the current 200..299 remain live.
func RestoresVariable(index int) bool {
	return index >= 0 && index < 1000 && (index < 200 || index >= 300)
}

// CaptureVariables reads 1000 variables into a save image.
func CaptureVariables(read func(int) script.Value) ChartSavedVariables {
	var saved ChartSavedVariables
	for i := range saved {
		saved[i] = read(i)
	}
	return saved
}

// RestoreVariables writes back every restorable variable.
func RestoreVariables(saved ChartSavedVariables, write func(int, script.Value)) {
	for i := range saved {
		if RestoresVariable(i) {
			write(i, saved[i])
		}
	}
}

// Graph is a parsed chart graph plus its runtime queries. It is immutable
// after construction; progress and run state are passed in explicitly.
type Graph struct {
	variant     ChartVariant
	setup       ChartSetup
	slotTag     string
	backTag     string
	centerTag   string
	pages       []ChartPage
	nodes       []ChartNode
	slotIndices []script.Value
}

func newChartSetup() ChartSetup {
	return ChartSetup{
		BlockSize:        1000,
		SlotWidth:        200,
		SlotHeight:       50,
		CenterLayer:      5,
		CenterMultiplier: 200,
		ScrollSpeed:      20,
		MainCapture:      1,
		JumpMinimap:      true,
		AllClick:         true,
		WarnRevisit:      true,
		SelectSound:      -1,
		OverSound:        -1,
	}
}

// NewChartGraph parses the chart configuration and every chart page file.
// A missing top-level configuration yields an unconfigured graph, matching
// the source constructor's early return.
func NewChartGraph(root string, logicalWidth, logicalHeight script.Value,
	encode FilenameEncoder, variant ChartVariant) (*Graph, error) {
	graph := &Graph{variant: variant, setup: newChartSetup()}
	legacy := variant == ChartVariantLegacy
	name := "selectchart.xtx"
	if legacy {
		name = "chart.xtx"
	}
	path, err := Find(root, "init", name, encode)
	if err != nil {
		return nil, err
	}
	if path == "" {
		return graph, nil
	}
	config, err := ReadText(path)
	if err != nil {
		return nil, err
	}
	list := NewNameListSetup(config)
	if err := list.Err(); err != nil {
		return nil, err
	}
	encrypted := list.Integer("chartAngouFlag", 0) != 0
	directory := resource.FindDirectory(root, "chart", encode)
	var pageCount script.Value
	if legacy {
		pageCount, err = legacyChartPages(list, directory, encrypted, encode)
		if err != nil {
			return nil, err
		}
	} else {
		pageCount = list.Integer("chartListNumber", 1)
	}
	blockSize := script.Value(1000)
	if !legacy {
		blockSize = list.Integer("chartBlockSize", 1000)
	}
	slots := LegacySlotCapacity
	if !legacy {
		slots, err = ChartSlotCapacity(pageCount, blockSize)
		if err != nil {
			return nil, err
		}
	}
	if logicalWidth <= 0 || logicalHeight <= 0 || logicalWidth > chartMaxCoord || logicalHeight > chartMaxCoord {
		return nil, chartError("Invalid chart canvas dimensions")
	}
	graph.setup.BlockSize = blockSize
	basicLimit := pageCount
	if legacy {
		basicLimit = minValue(pageCount, 8)
	}
	graph.setup.BasicCharts = clampValue(list.Integer("basicChartNumber", basicLimit), 0, basicLimit)
	graph.setup.Width = logicalWidth
	graph.setup.Height = logicalHeight
	if err := graph.readSetup(list, pageCount); err != nil {
		return nil, err
	}
	if _, err := graph.atlasName(0, 0); err != nil {
		return nil, err
	}
	descLimit := clampValue(list.Integer("chartDescMax", 3), 0, 128)
	bottomSpace := script.Value(0)
	if !legacy {
		bottomSpace, err = chartBounded(int64(list.Integer("bottomSpace", 60)))
		if err != nil {
			return nil, err
		}
	}
	graph.pages = make([]ChartPage, 0, int(pageCount))
	graph.slotIndices = make([]script.Value, slots)
	for i := range graph.slotIndices {
		graph.slotIndices[i] = -1
	}
	for id := script.Value(0); id < pageCount; id++ {
		page, err := graph.pageSetup(list, id)
		if err != nil {
			return nil, err
		}
		fileName := "chart" + strconv.FormatInt(int64(id)+1, 10)
		if encrypted {
			fileName += ".fxf"
		} else {
			fileName += ".xtx"
		}
		file := resource.FindFile(directory, fileName, encode)
		if file == "" {
			return nil, chartError("Missing chart graph file: " + fileName)
		}
		text, err := ReadText(file)
		if err != nil {
			return nil, err
		}
		if err := graph.parsePage(&page, text, descLimit, bottomSpace); err != nil {
			return nil, err
		}
		graph.pages = append(graph.pages, page)
	}
	for from := range graph.nodes {
		for _, next := range graph.nodes[from].Next {
			if index, ok := graph.nodeIndex(next); ok {
				graph.nodes[index].Previous = append(graph.nodes[index].Previous, graph.nodes[from].Slot)
			}
		}
	}
	return graph, nil
}

// Configured reports whether any chart page was parsed.
func (g *Graph) Configured() bool { return len(g.pages) != 0 }

// Variant returns the chart flavour.
func (g *Graph) Variant() ChartVariant { return g.variant }

// Setup returns a copy of the chart setup. Slices inside are read-only.
func (g *Graph) Setup() ChartSetup { return g.setup }

// Pages returns the parsed pages in page order (read-only).
func (g *Graph) Pages() []ChartPage { return g.pages }

// Page returns a page by zero-based id, or nil.
func (g *Graph) Page(id script.Value) *ChartPage {
	if id < 0 || int(id) >= len(g.pages) {
		return nil
	}
	return &g.pages[id]
}

// Node returns a node by absolute slot, or nil.
func (g *Graph) Node(slot script.Value) *ChartNode {
	index, ok := g.nodeIndex(slot)
	if !ok {
		return nil
	}
	return &g.nodes[index]
}

// SlotCapacity returns the configured absolute slot count.
func (g *Graph) SlotCapacity() int { return len(g.slotIndices) }

// LegacySlotPath returns the original per-slot data path for a node.
func (g *Graph) LegacySlotPath(slot script.Value) string {
	item := g.Node(slot)
	if item == nil {
		return ""
	}
	return "chart" + strconv.FormatInt(int64(item.Page)+1, 10) + "/slot" +
		strconv.FormatInt(int64(slot), 10) + ".dat"
}

// FirstAtlas returns the first sheet name, or "" when unconfigured.
func (g *Graph) FirstAtlas() string {
	if !g.Configured() {
		return ""
	}
	name, err := g.atlasName(0, 0)
	if err != nil {
		return ""
	}
	return name
}

// Atlas resolves the atlas sheet and source rectangle for a node.
func (g *Graph) Atlas(slot, firstWidth, firstHeight script.Value) (ChartAtlasSlice, bool) {
	item := g.Node(slot)
	if item == nil || firstWidth < g.setup.SlotWidth || firstHeight < g.setup.SlotHeight ||
		firstWidth > chartMaxCoord || firstHeight > chartMaxCoord {
		return ChartAtlasSlice{}, false
	}
	columns := firstWidth / g.setup.SlotWidth
	rows := firstHeight / g.setup.SlotHeight
	if columns <= 0 || rows <= 0 || columns*rows == 0 {
		return ChartAtlasSlice{}, false
	}
	pageOffset := item.Page
	if g.variant == ChartVariantLegacy {
		pageOffset++
	}
	cell := slot - pageOffset*g.setup.BlockSize
	sheet := script.Value(int64(cell) / (int64(columns) * int64(rows)))
	name, err := g.atlasName(item.Page, sheet)
	if err != nil {
		return ChartAtlasSlice{}, false
	}
	return ChartAtlasSlice{Asset: name, Source: ChartRect{
		X: (cell % columns) * g.setup.SlotWidth,
		Y: ((cell / columns) % rows) * g.setup.SlotHeight,
		W: g.setup.SlotWidth,
		H: g.setup.SlotHeight,
	}}, true
}

// ScrollLimit is the maximum vertical scroll for a page.
func (g *Graph) ScrollLimit(pageID script.Value) script.Value {
	item := g.Page(pageID)
	if item == nil {
		return 0
	}
	extent := g.setup.Height
	if g.variant == ChartVariantLegacy {
		extent = 300
	}
	return maxValue(0, item.Extent-extent)
}

// ScrollMin is the minimum vertical scroll (legacy pages allow -300).
func (g *Graph) ScrollMin(pageID script.Value) script.Value {
	if g.Page(pageID) != nil && g.variant == ChartVariantLegacy {
		return -300
	}
	return 0
}

// ScreenPoint converts a node center to screen space.
func (g *Graph) ScreenPoint(center ChartPoint, scrollY script.Value) ChartPoint {
	return ChartPoint{
		X: chartSaturate(int64(center.X) + int64(g.setup.SlotArea.X)),
		Y: chartSaturate(int64(center.Y) + int64(g.setup.SlotArea.Y) - int64(scrollY)),
	}
}

// BackgroundY is the chart background scroll offset.
func (g *Graph) BackgroundY(pageID, scrollY script.Value) script.Value {
	item := g.Page(pageID)
	// The original legacy callback uses literal 300/600/1200 constants, not
	// half of the configured game canvas or a rescaled PC window.
	if g.variant == ChartVariantLegacy {
		if item == nil {
			return 0
		}
		return script.Value(-(int64(scrollY) + 300) * 600 / int64(item.Extent))
	}
	limit := g.ScrollLimit(pageID)
	if item == nil || limit == 0 || item.BackExtent <= g.setup.Height {
		return 0
	}
	return script.Value(-(int64(item.BackExtent-g.setup.Height) *
		int64(clampValue(scrollY, 0, limit)) / int64(limit)))
}

// CenterY is the chart center overlay offset.
func (g *Graph) CenterY(pageID, scrollY, textureHeight script.Value) script.Value {
	item := g.Page(pageID)
	if g.variant == ChartVariantLegacy {
		if item != nil && textureHeight > 0 {
			return script.Value((-(int64(scrollY) + 300) * 1200 / int64(item.Extent)) % 600)
		}
		return 0
	}
	limit := g.ScrollLimit(pageID)
	if item == nil || limit == 0 || textureHeight <= 0 || item.BackExtent <= g.setup.Height {
		return 0
	}
	shift := int64(item.BackExtent-g.setup.Height) * int64(g.setup.CenterMultiplier) *
		int64(clampValue(scrollY, 0, limit)) / (int64(limit) * 100)
	return script.Value((-shift) % int64(textureHeight))
}

// GlobalDefaults is the all-zero global progress for this graph.
func (g *Graph) GlobalDefaults() ChartProgress {
	return ChartProgress{Seen: make([]byte, g.seenSize()), Traversed: make([]byte, g.SlotCapacity())}
}

// RunDefaults is a fresh run state: no roads taken and every slot selectable.
func (g *Graph) RunDefaults() ChartRunState {
	canSelect := make([]script.Word, g.selectionSize())
	for i := range canSelect {
		canSelect[i] = math.MaxUint32
	}
	return ChartRunState{MoveRoad: make([]byte, MoveRoadBytes(g.SlotCapacity())), CanSelect: canSelect}
}

// ValidProgress checks a progress image against this graph.
func (g *Graph) ValidProgress(progress ChartProgress) bool {
	return len(progress.Seen) == g.seenSize() && len(progress.Traversed) == g.SlotCapacity()
}

// ValidRun checks a run-state image against this graph.
func (g *Graph) ValidRun(run ChartRunState) bool {
	return len(run.MoveRoad) == MoveRoadBytes(g.SlotCapacity()) &&
		len(run.CanSelect) == g.selectionSize()
}

// NewGame resets the per-run road table, and legacy selection flags.
func (g *Graph) NewGame(run *ChartRunState) {
	if !g.ValidRun(*run) {
		return
	}
	for i := range run.MoveRoad {
		run.MoveRoad[i] = 0
	}
	if g.variant == ChartVariantLegacy {
		for i := range run.CanSelect {
			run.CanSelect[i] = math.MaxUint32
		}
	}
}

// MarkRoute sets a one-based route flag on a slot. It reports whether the
// stored byte changed.
func (g *Graph) MarkRoute(progress *ChartProgress, slot, oneBasedRoute script.Value) bool {
	item := g.Node(slot)
	if item == nil || slot < 0 || int(slot) >= len(progress.Seen) {
		return false
	}
	if item.Routes == 1 {
		oneBasedRoute = 1
	}
	if oneBasedRoute < 1 || oneBasedRoute > 8 {
		return false
	}
	flags := &progress.Seen[slot]
	updated := *flags | byte(1)<<uint(oneBasedRoute-1)
	if *flags == updated {
		return false
	}
	*flags = updated
	return true
}

// Seen reports whether a node has any recorded route.
func (g *Graph) Seen(progress ChartProgress, slot script.Value) bool {
	return g.Node(slot) != nil && chartFlags(progress, slot) != 0
}

// Complete reports whether every route of a node is recorded.
func (g *Graph) Complete(progress ChartProgress, slot script.Value) bool {
	item := g.Node(slot)
	return item != nil && chartFlags(progress, slot)&byte(chartRouteMask(item)) == byte(chartRouteMask(item))
}

// Percent is the completion percentage for one chart argument: 0 = basic
// pages, -1 = all pages, otherwise a one-based page number.
func (g *Graph) Percent(progress ChartProgress, chartArgument script.Value) script.Value {
	first := script.Value(0)
	last := script.Value(len(g.pages))
	if chartArgument == 0 {
		last = g.setup.BasicCharts
	} else if chartArgument != -1 {
		if chartArgument < 1 || chartArgument > last {
			return 0
		}
		first = chartArgument - 1
		last = chartArgument
	}
	var count, total uint64
	for p := first; p < last; p++ {
		for _, slot := range g.pages[p].Slots {
			item := g.Node(slot)
			if item == nil {
				continue
			}
			flags := chartFlags(progress, slot) & byte(chartRouteMask(item))
			for flags != 0 {
				count += uint64(flags & 1)
				flags >>= 1
			}
			total += uint64(item.Routes)
		}
	}
	if count != 0 && total != 0 {
		return script.Value(maxUint64(1, count*100/total))
	}
	return 0
}

// SetEnabled changes a slot's can-select bit.
func (g *Graph) SetEnabled(run *ChartRunState, slot script.Value, enabled bool) bool {
	index := int64(slot)
	if index < 0 || index >= int64(g.SlotCapacity()) || index/32 >= int64(len(run.CanSelect)) {
		return false
	}
	word := &run.CanSelect[index/32]
	bit := script.Word(1) << uint(index%32)
	next := *word &^ bit
	if enabled {
		next = *word | bit
	}
	if next == *word {
		return false
	}
	*word = next
	return true
}

// RecordEdge stores the taken edge of a source node.
func (g *Graph) RecordEdge(run *ChartRunState, road ChartRoad) bool {
	from := g.roadSource(road.From)
	if from == nil || road.Edge < 0 || road.Edge >= len(from.Next) ||
		g.Node(from.Next[road.Edge]) == nil || road.From < 0 || int(road.From) >= len(run.MoveRoad) {
		return false
	}
	saved := &run.MoveRoad[road.From]
	next := byte(road.Edge + 1)
	if next == *saved {
		return false
	}
	*saved = next
	return true
}

// EdgeIndex finds the outgoing edge from one node to another.
func (g *Graph) EdgeIndex(from, to script.Value) (int, bool) {
	item := g.roadSource(from)
	if item == nil || g.Node(to) == nil {
		return 0, false
	}
	for i, candidate := range item.Next {
		if candidate == to {
			return i, true
		}
	}
	return 0, false
}

// PageOpen reports whether a page is open in the current chart state.
func (g *Graph) PageOpen(pageID script.Value, read ChartReadVariable) bool {
	if g.Page(pageID) == nil {
		return false
	}
	if g.variant == ChartVariantLegacy {
		if pageID != 8 {
			return pageID < g.setup.BasicCharts
		}
		value, _ := chartVariable(read, "\x82\x6e\x82\x6f\x82\x64\x82\x6d\x81\x45\x83\x60\x83\x83\x81\x5b\x83\x67\x83\x7d\x83\x62\x83\x76\x82\x58")
		return value != 0
	}
	if pageID < g.setup.BasicCharts {
		return true
	}
	bits, ok := chartVariable(read, g.setup.OpenVar)
	if !ok {
		return true
	}
	// The source shifts a 32-bit word; Go defines shifts >=32 as zero while
	// C++ leaves them undefined. Pages beyond 31 extra bits stay closed.
	return script.Word(bits)&(script.Word(1)<<uint(pageID-g.setup.BasicCharts)) != 0
}

// OpenChart sets the page-open bit for a one-based page.
func (g *Graph) OpenChart(oneBasedPage script.Value, previous script.Word) (script.Word, bool) {
	bit := int64(oneBasedPage) - int64(g.setup.BasicCharts) - 1
	if g.setup.OpenVar == "" || bit < 0 || bit >= 31 || g.Page(oneBasedPage-1) == nil {
		return 0, false
	}
	return previous | script.Word(1)<<uint(bit), true
}

// Access resolves whether a target node can be entered from the current one.
func (g *Graph) Access(progress ChartProgress, run ChartRunState, current, slot script.Value,
	read ChartReadVariable) ChartAccess {
	if !g.gate(run, slot, read) {
		return ChartAccessLocked
	}
	if _, ok := g.EdgeIndex(current, slot); ok {
		return ChartAccessForward
	}
	if g.setup.AllClick && g.Seen(progress, slot) {
		return ChartAccessRevisit
	}
	return ChartAccessLocked
}

// PageAvailable reports whether a page can be shown from the current node.
func (g *Graph) PageAvailable(pageID script.Value, progress ChartProgress, run ChartRunState,
	current script.Value, read ChartReadVariable) bool {
	item := g.Page(pageID)
	if item == nil || !g.PageOpen(pageID, read) {
		return false
	}
	if g.variant == ChartVariantLegacy {
		if pageID == 8 {
			return true
		}
		name := "\x82\x6e\x82\x6d\x81\x45\x83\x60\x83\x83\x81\x5b\x83\x67\x83\x7d\x83\x62\x83\x76\x82"
		name += string(byte(0x50 + pageID))
		value, _ := chartVariable(read, name)
		return value != 0
	}
	for _, slot := range item.Slots {
		if g.gate(run, slot, read) {
			if _, ok := g.EdgeIndex(current, slot); ok || g.Seen(progress, slot) {
				return true
			}
		}
	}
	return false
}

// Branch plans a move to a slot, or returns nil when locked.
func (g *Graph) Branch(progress ChartProgress, run ChartRunState, current, slot script.Value,
	read ChartReadVariable) *ChartBranch {
	if g.Node(current) == nil {
		return nil
	}
	route := g.Access(progress, run, current, slot, read)
	if route == ChartAccessLocked {
		return nil
	}
	revisit := route == ChartAccessRevisit
	return &ChartBranch{From: current, To: slot, RestoreNode: revisit,
		Confirm: revisit && g.setup.WarnRevisit}
}

// BeginVisit starts a visit at a node, restoring a stored display page.
func (g *Graph) BeginVisit(current, retainedScroll script.Value, read ChartReadVariable) ChartVisit {
	item := g.Node(current)
	if item == nil {
		return ChartVisit{}
	}
	stored, ok := chartVariable(read, g.setup.DisplayPageVar)
	storedPage := script.Value(-1)
	if ok && (g.variant != ChartVariantLegacy || stored > 0) {
		storedPage = stored
		if g.variant == ChartVariantLegacy {
			storedPage--
		}
	}
	selected := item.Page
	if g.Page(storedPage) != nil {
		selected = storedPage
	}
	return ChartVisit{Current: current, Page: selected, ScrollY: g.visitScroll(*item, selected, retainedScroll)}
}

// ChangePage switches the visited page when it is available.
func (g *Graph) ChangePage(visit *ChartVisit, target script.Value, progress ChartProgress,
	run ChartRunState, read ChartReadVariable) bool {
	current := g.Node(visit.Current)
	if current == nil || target == visit.Page || !g.PageAvailable(target, progress, run, visit.Current, read) {
		return false
	}
	visit.Page = target
	visit.ScrollY = g.visitScroll(*current, target, visit.ScrollY)
	return true
}

// Hit resolves the pointer position over the visited page.
func (g *Graph) Hit(visit ChartVisit, pointer ChartPoint, progress ChartProgress,
	run ChartRunState, read ChartReadVariable) ChartHit {
	item := g.Page(visit.Page)
	current := g.Node(visit.Current)
	result := ChartHit{Candidate: -1, Description: -1}
	if item == nil || current == nil {
		return result
	}
	for i := len(item.Slots) - 1; i >= 0; i-- {
		slot := item.Slots[i]
		_, outgoing := g.EdgeIndex(current.Slot, slot)
		if result.Candidate < 0 && (outgoing ||
			(g.setup.AllClick && g.Seen(progress, slot) && g.gate(run, slot, read))) &&
			g.slotHit(g.Node(slot), visit.ScrollY, pointer) {
			result.Candidate = slot
			result.Access = g.Access(progress, run, current.Slot, slot, read)
		}
		if result.Description < 0 && g.Seen(progress, slot) &&
			g.slotHit(g.Node(slot), visit.ScrollY, pointer) {
			result.Description = slot
		}
		if result.Candidate >= 0 && result.Description >= 0 {
			break
		}
	}
	if result.Description < 0 && current.Page == visit.Page {
		for _, slot := range current.Next {
			next := g.Node(slot)
			if next != nil && g.gate(run, slot, read) && g.slotHit(next, visit.ScrollY, pointer) {
				result.Description = slot
				break
			}
		}
	}
	return result
}

// Description returns the description lines for a node. It selects the
// "next" description when the node is unseen; CChartList::GetDesc bounds the
// alternate rows by the normal count.
func (g *Graph) Description(pageID, slot script.Value, progress ChartProgress) []string {
	item := g.Node(slot)
	if item == nil || item.Page != pageID {
		return nil
	}
	lines := item.Description
	if !g.Seen(progress, slot) && len(item.NextDescription) != 0 {
		lines = item.NextDescription
	}
	count := len(lines)
	if len(item.Description) < count {
		count = len(item.Description)
	}
	return lines[:count]
}

// NodeStyle resolves a node's visual state.
func (g *Graph) NodeStyle(visit ChartVisit, slot, hovered script.Value, progress ChartProgress,
	run ChartRunState, read ChartReadVariable) ChartNodeStyle {
	if g.Node(slot) == nil {
		return ChartNodeStyleUnseen
	}
	if slot == visit.Current {
		if slot == hovered {
			return ChartNodeStyleCurrentHover
		}
		return ChartNodeStyleCurrent
	}
	enabled := g.gate(run, slot, read)
	if enabled {
		if _, ok := g.EdgeIndex(visit.Current, slot); ok {
			if slot == hovered {
				return ChartNodeStyleHover
			}
			return ChartNodeStyleForward
		}
	}
	if !g.Seen(progress, slot) {
		return ChartNodeStyleUnseen
	}
	if !enabled {
		return ChartNodeStyleDisabled
	}
	if slot == hovered {
		return ChartNodeStyleHover
	}
	return ChartNodeStyleSeen
}

// EdgeStyle resolves an edge's visual state, or false when it is off screen.
func (g *Graph) EdgeStyle(visit ChartVisit, road ChartRoad, hovered script.Value,
	progress ChartProgress, run ChartRunState, read ChartReadVariable) (ChartEdgeStyle, bool) {
	from := g.Node(road.From)
	if from == nil || from.Page != visit.Page || road.Edge < 0 || road.Edge >= len(from.Next) {
		return 0, false
	}
	next := g.Node(from.Next[road.Edge])
	if next == nil || next.Page != from.Page {
		return 0, false
	}
	a := g.ScreenPoint(from.Center, visit.ScrollY)
	b := g.ScreenPoint(next.Center, visit.ScrollY)
	onScreen := func(p ChartPoint) bool {
		return p.X >= -2 && p.X < g.setup.Width+2 && p.Y >= -2 && p.Y < g.setup.Height+2
	}
	spansScreen := (a.Y < 0 && b.Y >= g.setup.Height) || (b.Y < 0 && a.Y >= g.setup.Height)
	if !onScreen(a) && !onScreen(b) && !spansScreen {
		return 0, false
	}
	if from.Slot == visit.Current && g.gate(run, next.Slot, read) {
		if next.Slot == hovered {
			return ChartEdgeStyleHover, true
		}
		return ChartEdgeStyleForward, true
	}
	index := int64(road.From)
	if index >= 0 && index < int64(len(run.MoveRoad)) && run.MoveRoad[index] == byte(road.Edge+1) {
		return ChartEdgeStyleCurrentPath, true
	}
	if road.Edge < 8 && index >= 0 && index < int64(len(progress.Traversed)) &&
		progress.Traversed[index]&(1<<uint(road.Edge)) != 0 {
		return ChartEdgeStyleTraversed, true
	}
	return ChartEdgeStyleUnvisited, true
}

// EnterPlan is the ordered checkpoint list for entering a slot.
func (g *Graph) EnterPlan(slot, workSlot script.Value) []ChartCheckpoint {
	current := slot
	if current == 0 {
		current = 1
	}
	if g.Node(current) == nil {
		return nil
	}
	first := g.checkpoint(current, workSlot, ModeSelectChart)
	if slot == 0 {
		first.WorkSlot = 0
		first.Road = nil
	}
	plan := []ChartCheckpoint{first}
	item := g.roadSource(slot)
	if g.setup.AutoNext && item != nil && len(item.Next) == 1 {
		target := g.Node(item.Next[0])
		if target != nil && target.Page != item.Page {
			next := g.checkpoint(target.Slot, slot, ModeSelectChart)
			page := target.Page
			next.DisplayPage = &page
			plan = append(plan, next)
		}
	}
	return plan
}

// ExitPlan is the checkpoint for leaving a slot, or false.
func (g *Graph) ExitPlan(slot, workSlot script.Value) (ChartCheckpoint, bool) {
	if slot == 0 || g.Node(slot) == nil {
		return ChartCheckpoint{}, false
	}
	return g.checkpoint(slot, workSlot, ModeTitle), true
}

// SlotOpenPlan stages opening a slot's detail view.
func (g *Graph) SlotOpenPlan(target, slot, workSlot script.Value) (ChartSlotOpen, bool) {
	if g.Node(target) == nil || g.Node(slot) == nil {
		return ChartSlotOpen{}, false
	}
	mark := target
	return ChartSlotOpen{
		Checkpoint:  ChartCheckpoint{Slot: slot, WorkSlot: target, MarkSeen: &mark, Mode: ModeSelectChart},
		RestoreWork: workSlot,
	}, true
}

// ApplyFunction executes an enabled chart function and reports its staged
// effects. The caller applies writes and captures snapshots in order.
func (g *Graph) ApplyFunction(function ChartFunction, args []script.Value, progress *ChartProgress,
	run *ChartRunState, read ChartReadVariable) ChartFunctionResult {
	var result ChartFunctionResult
	enabled := false
	for _, command := range g.setup.Commands {
		if command.Function == function {
			enabled = true
			break
		}
	}
	if !enabled {
		return result
	}
	arg := script.Value(0)
	if len(args) != 0 {
		arg = args[0]
	}
	current := func() script.Value {
		value, _ := chartVariable(read, g.setup.SlotVar)
		return value
	}
	write := func(name string, value script.Value) {
		if _, ok := chartVariable(read, name); ok {
			result.Write = &ChartVariableWrite{Name: name, Value: value}
		}
	}
	switch function {
	case ChartFuncSetRoute:
		result.ProgressChanged = g.MarkRoute(progress, current(), arg)
	case ChartFuncGetChartPercent:
		write(g.setup.PercentVar, g.Percent(*progress, arg))
	case ChartFuncCheckCompSlot:
		value := script.Value(0)
		if g.Complete(*progress, current()) {
			value = 1
		}
		write(g.setup.CompleteVar, value)
	case ChartFuncOpenChart:
		if bits, ok := chartVariable(read, g.setup.OpenVar); ok {
			if updated, ok := g.OpenChart(arg, script.Word(bits)); ok {
				signed := int64(updated)
				if updated > math.MaxInt32 {
					signed -= 0x100000000
				}
				result.Write = &ChartVariableWrite{Name: g.setup.OpenVar, Value: script.Value(signed)}
				result.SaveSystem = true
			}
		}
	case ChartFuncSlotOn:
		on := len(args) < 2 || args[1] != 0
		result.RunChanged = g.SetEnabled(run, arg, on)
	case ChartFuncSlotOpen:
		work, _ := chartVariable(read, g.setup.WorkVar)
		if opened, ok := g.SlotOpenPlan(arg, current(), work); ok {
			result.OpenSlot = &opened
		}
	}
	return result
}

const chartMaxCoord = 16 * 1024 * 1024
const chartMaxTiles = 1024

func legacyChartPages(list *NameListSetup, directory string, encrypted bool, encode FilenameEncoder) (script.Value, error) {
	found := script.Value(0)
	for page := script.Value(1); page <= 9; page++ {
		name := "chart" + strconv.FormatInt(int64(page), 10)
		if encrypted {
			name += ".fxf"
		} else {
			name += ".xtx"
		}
		if resource.FindFile(directory, name, encode) != "" {
			found = page
		}
	}
	count := list.Integer("chartListNumber", found)
	if count < 1 || count > 9 {
		return 0, chartError("Legacy chart pages exceed the verified slot storage")
	}
	return count, nil
}

func chartAligned(n, alignment int) int { return (n + alignment - 1) &^ (alignment - 1) }

func chartBounded(n int64) (script.Value, error) {
	if n < -chartMaxCoord || n > chartMaxCoord {
		return 0, chartError("Chart coordinate exceeds limit")
	}
	return script.Value(n), nil
}

func chartSaturate(n int64) script.Value {
	if n < math.MinInt32 {
		return math.MinInt32
	}
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	return script.Value(n)
}

func chartNumeric(token string) (script.Value, error) {
	if token == "" {
		return 0, chartError("Empty chart number")
	}
	if token[0] == '+' {
		token = token[1:]
		if token == "" || token[0] < '0' || token[0] > '9' {
			return 0, chartError("Invalid chart number")
		}
	}
	value, err := strconv.ParseInt(token, 10, 32)
	if err != nil {
		return 0, chartError("Invalid chart number")
	}
	return script.Value(value), nil
}

func (g *Graph) chartAsset(name string) (string, error) {
	path := normalizeCP932Path("sys/" + name)
	if path == "" {
		return "", chartError("Invalid chart asset path")
	}
	return path, nil
}

func (g *Graph) atlasName(pageID, sheet script.Value) (string, error) {
	return g.chartAsset(g.slotTag + strconv.FormatInt(int64(pageID)+1, 10) + "_" +
		strconv.FormatInt(int64(sheet)+1, 10))
}

func (g *Graph) readSetup(list *NameListSetup, pageCount script.Value) error {
	setup := &g.setup
	legacy := g.variant == ChartVariantLegacy
	slotStartX := script.Value(200)
	if legacy {
		slotStartX = 0
	}
	var err error
	if setup.SlotArea.X, err = chartBounded(int64(list.Integer("slotAreaStartX", slotStartX))); err != nil {
		return err
	}
	if setup.SlotArea.Y, err = chartBounded(int64(list.Integer("slotAreaStartY", 0))); err != nil {
		return err
	}
	if setup.SlotArea.W, err = chartBounded(int64(list.Integer("slotAreaSizeX", setup.Width-setup.SlotArea.X))); err != nil {
		return err
	}
	if setup.SlotArea.H, err = chartBounded(int64(list.Integer("slotAreaSizeY", setup.Height-setup.SlotArea.Y))); err != nil {
		return err
	}
	if setup.SlotWidth, err = chartBounded(int64(list.Integer("slotSizeX", 200))); err != nil {
		return err
	}
	if setup.SlotHeight, err = chartBounded(int64(list.Integer("slotSizeY", 50))); err != nil {
		return err
	}
	if setup.SlotWidth <= 0 || setup.SlotHeight <= 0 {
		return chartError("Invalid chart slot sprite dimensions")
	}
	setup.CenterLayer = clampValue(list.Integer("centerPicLayer", 5), 0, 31)
	setup.CenterMultiplier = clampValue(list.Integer("centerMulti", 200), -10000, 10000)
	if setup.ScrollSpeed, err = chartBounded(int64(list.Integer("scrollSpeed", 20))); err != nil {
		return err
	}
	setup.MainCapture = list.Integer("mainCaptureOk", 1)
	setup.CaptureReverse = list.Integer("captureReverse", 0) != 0
	setup.JumpMinimap = list.Integer("autoJumpMiniWindow", 1) != 0
	setup.AllClick = list.Integer("allClickOk", 1) != 0
	setup.WarnRevisit = list.Integer("warningPrintFlag", 1) != 0
	setup.AutoNext = list.Integer("autoNextOn", 0) != 0
	setup.ScriptTiles = list.Integer("backScriptFlag", 0) != 0 && list.Integer("picLoadBackScript", 0) != 0
	setup.SelectSound = list.Integer("selectSound", -1)
	setup.OverSound = list.Integer("overSound", -1)
	g.slotTag, _ = list.Field("tagNameChartSlot")
	if g.slotTag == "" {
		g.slotTag = "ta_chart_button"
	}
	g.backTag, _ = list.Field("tagNameBack")
	if g.backTag == "" {
		g.backTag = "chart_back"
	}
	g.centerTag, _ = list.Field("tagNameCenter")
	if g.centerTag == "" {
		g.centerTag = "ta_chart_center"
	}
	unseen, _ := list.Field("filenameNotLook")
	if unseen == "" {
		unseen = "ta_chart_button0"
	}
	if setup.UnseenAsset, err = g.chartAsset(unseen); err != nil {
		return err
	}
	cursorName, _ := list.Field("filenameButtonCursor")
	if cursorName == "" {
		cursorName = "ta_chart_buttoncur"
	}
	if setup.CurrentAsset, err = g.chartAsset(cursorName); err != nil {
		return err
	}
	completeName, _ := list.Field("filenameComp")
	if completeName == "" {
		completeName = "ta_compmark"
	}
	if setup.CompleteAsset, err = g.chartAsset(completeName); err != nil {
		return err
	}
	setup.SlotVar, _ = list.Field("slotVarName")
	if setup.SlotVar == "" {
		setup.SlotVar = "\x83\x60\x83\x83\x81\x5b\x83\x67\x83\x58\x83\x8d\x83\x62\x83\x67\x94\xd4\x8d\x86"
	}
	setup.WorkVar, _ = list.Field("workVarName")
	if setup.WorkVar == "" {
		setup.WorkVar = "\x83\x8f\x81\x5b\x83\x4e\x83\x58\x83\x8d\x83\x62\x83\x67\x94\xd4\x8d\x86"
	}
	if list.Integer("savePrintChartFlag", 0) != 0 {
		setup.DisplayPageVar, _ = list.Field("workVarName2")
		if setup.DisplayPageVar == "" {
			setup.DisplayPageVar = "\x83\x8f\x81\x5b\x83\x4e\x83\x58\x83\x8d\x83\x62\x83\x67\x94\xd4\x8d\x86\x82\x51"
		}
	}
	if pageCount > setup.BasicCharts {
		setup.OpenVar, _ = list.Field("chartOpenVar")
		if setup.OpenVar == "" {
			setup.OpenVar = "\x83\x60\x83\x83\x81\x5b\x83\x67\x83\x49\x81\x5b\x83\x76\x83\x93\x8f\xee\x95\xf1"
		}
	}
	setup.PercentVar, _ = list.Field("chartPercentVarName")
	if setup.PercentVar == "" {
		setup.PercentVar = "answer"
	}
	setup.CompleteVar, _ = list.Field("checkCompVarName")
	if setup.CompleteVar == "" {
		setup.CompleteVar = "answer"
	}
	if list.Integer("newMarkPrintFlag", 0) != 0 {
		setup.NewMarkVar, _ = list.Field("newMarkVarName")
		if setup.NewMarkVar == "" {
			setup.NewMarkVar = "newchartflag"
		}
	}
	if legacy {
		setup.SlotVar = "\x83\x58\x83\x8d\x83\x62\x83\x67\x94\xd4\x8d\x86"
		setup.WorkVar = "\x8d\xc5\x8f\x49\x91\x49\x91\xf0\x92\x6e"
		setup.DisplayPageVar = "\x8d\xa1\x95\x5c\x8e\xa6\x82\xb5\x82\xc4\x82\xa2\x82\xe9\x83\x7d\x83\x62\x83\x76"
		setup.OpenVar = ""
		setup.NewMarkVar = ""
		return nil // Legacy callbacks have their own function/checkpoint contract.
	}
	type commandKey struct {
		function ChartFunction
		enable   string
		alias    string
		name     string
		standard script.Value
	}
	keys := []commandKey{
		{ChartFuncSetRoute, "useSetRouteFunction", "setRouteFunctionName", "setroute", 1},
		{ChartFuncGetChartPercent, "useGetChartPercentFunction", "getChartPercentFunctionName", "getchartpercent", 1},
		{ChartFuncCheckCompSlot, "useCheckCompSlotFunction", "checkCompSlotFunctionName", "checkcompslot", 1},
		{ChartFuncOpenChart, "useOpenChartFunction", "openChartFunctionName", "openchart", 1},
		{ChartFuncSlotOn, "useSlotOnFunction", "slotOnFunctionName", "sloton", 0},
		{ChartFuncSlotOpen, "useSlotOpenFunction", "slotOpenFunctionName", "slotopen", 0},
	}
	for _, key := range keys {
		name, ok := list.Field(key.alias)
		if !ok {
			name = key.name
		}
		if list.Integer(key.enable, key.standard) != 0 && name != "" {
			setup.Commands = append(setup.Commands, ChartCommand{Function: key.function, Name: name})
		}
	}
	return nil
}

func (g *Graph) pageSetup(list *NameListSetup, id script.Value) (ChartPage, error) {
	var page ChartPage
	page.ID = id
	suffix := strconv.FormatInt(int64(id)+1, 10)
	tiles := list.Integer("backPicNumberCommon", 2)
	var err error
	if field, ok := list.Field("backPicNumber" + suffix); ok {
		tiles = maxValue(1, NameNumber(field))
		if page.BackExtent, err = chartBounded(int64(tiles) * int64(g.setup.Height)); err != nil {
			return page, err
		}
	} else if extent, ok := list.Field("backPicSizeY" + suffix); ok {
		if page.BackExtent, err = chartBounded(int64(NameNumber(extent))); err != nil {
			return page, err
		}
		tiles = script.Value((int64(page.BackExtent) + int64(g.setup.Height) - 1) / int64(g.setup.Height))
	} else {
		common, ok := list.Field("backPicSizeY")
		value := int64(tiles) * int64(g.setup.Height)
		if ok {
			value = int64(NameNumber(common))
		}
		if page.BackExtent, err = chartBounded(value); err != nil {
			return page, err
		}
	}
	tiles = maxValue(1, tiles)
	if tiles > chartMaxTiles {
		return page, chartError("Chart background tile count exceeds limit")
	}
	for tile := script.Value(1); tile <= tiles; tile++ {
		name, err := g.chartAsset(g.backTag + suffix + "_" + strconv.FormatInt(int64(tile), 10))
		if err != nil {
			return page, err
		}
		page.BackTiles = append(page.BackTiles, name)
	}
	if page.CenterAsset, err = g.chartAsset(g.centerTag + suffix); err != nil {
		return page, err
	}
	mini, ok := list.Field("filenameMiniMapBase" + suffix)
	if !ok {
		mini, ok = list.Field("filenameMiniMapBase")
	}
	if !ok {
		mini = "ta_chart_minimap02"
	}
	if page.MinimapAsset, err = g.chartAsset(mini); err != nil {
		return page, err
	}
	value := func(key string, fallback script.Value) script.Value {
		inner := list.Integer(key, fallback)
		return list.Integer(key+suffix, inner)
	}
	baseX := value("miniMapBasePrintX", 10)
	baseY := value("miniMapBasePrintY", 300)
	page.MinimapBase = ChartPoint{X: baseX, Y: baseY}
	printX := value("miniMapPrintX", 0)
	printY := value("miniMapPrintY", 30)
	x, err := chartBounded(int64(baseX) + int64(printX))
	if err != nil {
		return page, err
	}
	y, err := chartBounded(int64(baseY) + int64(printY))
	if err != nil {
		return page, err
	}
	page.MinimapArea = ChartRect{X: x, Y: y, W: value("miniMapSizeX", 120), H: value("miniMapSizeY", 180)}
	if g.variant == ChartVariantLegacy {
		// Legacy DrawMiniMap uses base(18,369), x/10 and y*180/extent.
		page.MinimapBase = ChartPoint{X: 18, Y: 369}
		page.MinimapArea = ChartRect{X: 19, Y: 370, W: g.setup.Width / 10, H: 180}
	}
	return page, nil
}

func (g *Graph) parsePage(page *ChartPage, text string, descLimit, bottomSpace script.Value) error {
	cursor := 0
	token := func() (string, bool, error) {
		value, ok := NameToken(text, &cursor)
		if ok && len(value) > MaxNameTokenBytes {
			return "", false, chartError("Name list token exceeds CNameList limit")
		}
		return value, ok, nil
	}
	integer := func() (script.Value, error) {
		value, _, err := token()
		if err != nil {
			return 0, err
		}
		return chartNumeric(value)
	}
	extent, err := integer()
	if err != nil {
		return err
	}
	if extent < 1800 {
		extent = 1800
	}
	if page.Extent, err = chartBounded(int64(extent) + int64(bottomSpace)); err != nil {
		return err
	}
	if page.Extent <= 0 {
		return chartError("Invalid chart page extent")
	}
	field, ok, err := token()
	if err != nil {
		return err
	}
	for ok {
		if field == "" || field[0] != '@' {
			return chartError("Missing chart node marker")
		}
		var item ChartNode
		if item.Slot, err = chartNumeric(field[1:]); err != nil {
			return err
		}
		item.Page = page.ID
		pageOffset := page.ID
		if g.variant == ChartVariantLegacy {
			pageOffset++
		}
		if item.Slot < 0 || item.Slot/g.setup.BlockSize != pageOffset || g.Node(item.Slot) != nil {
			return chartError("Invalid or duplicate chart slot")
		}
		routes, err := integer()
		if err != nil {
			return err
		}
		if routes < 1 {
			routes = 1
		}
		item.Routes = routes
		if item.Routes > 8 {
			return chartError("Chart internal route count exceeds flag byte")
		}
		centerX, err := integer()
		if err != nil {
			return err
		}
		centerY, err := integer()
		if err != nil {
			return err
		}
		if item.Center.X, err = chartBounded(int64(centerX)); err != nil {
			return err
		}
		if item.Center.Y, err = chartBounded(int64(centerY)); err != nil {
			return err
		}
		for {
			var err error
			field, ok, err = token()
			if err != nil {
				return err
			}
			if !ok || (field != "" && field[0] == '@') {
				break
			}
			first := byte(0)
			if field != "" {
				first = field[0]
			}
			switch {
			case (first >= '0' && first <= '9') || first == '-':
				if len(item.Next) >= 32 {
					return chartError("Chart outgoing route count exceeds limit")
				}
				next, err := chartNumeric(field)
				if err != nil {
					return err
				}
				item.Next = append(item.Next, next)
			case first == '$':
				item.ConditionVar = field[1:]
			default:
				lines := &item.Description
				if first == '!' {
					lines = &item.NextDescription
				}
				if len(*lines) >= int(descLimit) {
					return chartError("Chart description exceeds configured line count")
				}
				if first == '!' {
					*lines = append(*lines, field[1:])
				} else {
					*lines = append(*lines, field)
				}
			}
		}
		if int(item.Slot) >= len(g.slotIndices) {
			return chartError("Invalid or duplicate chart slot")
		}
		g.slotIndices[item.Slot] = script.Value(len(g.nodes))
		page.Slots = append(page.Slots, item.Slot)
		g.nodes = append(g.nodes, item)
	}
	if len(page.Slots) == 0 {
		return chartError("Chart page has no nodes")
	}
	return nil
}

func (g *Graph) nodeIndex(slot script.Value) (int, bool) {
	if slot < 0 || int(slot) >= len(g.slotIndices) {
		return 0, false
	}
	index := g.slotIndices[slot]
	if index < 0 {
		return 0, false
	}
	return int(index), true
}

func chartVariable(read ChartReadVariable, name string) (script.Value, bool) {
	if read == nil || name == "" {
		return 0, false
	}
	return read(name)
}

func (g *Graph) roadSource(slot script.Value) *ChartNode {
	item := g.Node(slot)
	if item != nil || slot != 0 || len(g.pages) == 0 || len(g.pages[0].Slots) == 0 {
		return item
	}
	// CChartList's initial slot-zero entry resolves to the first row.
	return g.Node(g.pages[0].Slots[0])
}

func (g *Graph) gate(run ChartRunState, slot script.Value, read ChartReadVariable) bool {
	item := g.Node(slot)
	if item == nil || slot < 0 || int(slot)/32 >= len(run.CanSelect) ||
		run.CanSelect[int(slot)/32]&(script.Word(1)<<uint(int(slot)%32)) == 0 {
		return false
	}
	value, ok := chartVariable(read, item.ConditionVar)
	if !ok {
		return true
	}
	return value != 0
}

func chartFlags(progress ChartProgress, slot script.Value) byte {
	if slot < 0 || int(slot) >= len(progress.Seen) {
		return 0
	}
	return progress.Seen[slot]
}

func chartRouteMask(node *ChartNode) uint {
	if node == nil {
		return 0
	}
	return (1 << uint(node.Routes)) - 1
}

func (g *Graph) slotHit(node *ChartNode, scrollY script.Value, pointer ChartPoint) bool {
	if node == nil {
		return false
	}
	center := g.ScreenPoint(node.Center, scrollY)
	w, h := g.setup.SlotWidth, g.setup.SlotHeight
	if center.X < -w || center.X >= g.setup.Width || center.Y < -2*h || center.Y >= g.setup.Height+h {
		return false
	}
	dx := int64(pointer.X) - int64(center.X) + int64(w)/2
	dy := int64(pointer.Y) - int64(center.Y) + int64(h)/2
	return dx >= 0 && dx < int64(w) && dy >= 0 && dy < int64(h)
}

func (g *Graph) visitScroll(current ChartNode, pageID, retainedScroll script.Value) script.Value {
	y := retainedScroll
	if current.Page == pageID {
		y = current.Center.Y - g.setup.Height/2
		if g.variant == ChartVariantLegacy {
			y = current.Center.Y - 300
		}
	}
	return clampValue(y, g.ScrollMin(pageID), g.ScrollLimit(pageID))
}

func (g *Graph) checkpoint(slot, previous script.Value, mode RuntimeMode) ChartCheckpoint {
	edge, ok := g.EdgeIndex(previous, slot)
	mark := slot
	checkpoint := ChartCheckpoint{Slot: slot, WorkSlot: slot, MarkSeen: &mark, Mode: mode}
	if ok {
		checkpoint.Road = &ChartRoad{From: previous, Edge: edge}
	}
	return checkpoint
}

func (g *Graph) seenSize() int {
	if g.variant == ChartVariantLegacy {
		return LegacySeenBytes
	}
	return chartAligned(g.SlotCapacity(), 4)
}

func (g *Graph) selectionSize() int {
	if g.variant == ChartVariantLegacy {
		return LegacySelectionWords
	}
	return SelectionWords(g.SlotCapacity())
}

func minValue(a, b script.Value) script.Value {
	if a < b {
		return a
	}
	return b
}

func maxValue(a, b script.Value) script.Value {
	if a > b {
		return a
	}
	return b
}

func clampValue(value, low, high script.Value) script.Value {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func maxUint64(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}

type chartError string

func (e chartError) Error() string { return string(e) }
