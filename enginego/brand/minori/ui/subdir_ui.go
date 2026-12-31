package ui

// 本文件移植 crates/engine/src/subdir_ui.rs：子目录界面族（sidemenu\、rclick\、
// dlg\ 等放在子目录里的作品）的游戏内菜单。
//
// 坐标取自原程序数据段的布局表（1280x720 画布）；素材是否存在由调用方按资源名
// 判断，不按作品名区分。导出名加 Subdir 前缀，避免与 saveload.go 及已有 ui 的
// Hit、Stage 等冲突。

import "math"

func subdirInside(r [4]float32, x, y float32) bool {
	return x >= r[0] && x < r[2] && y >= r[1] && y < r[3]
}

// SubdirSidePos、SubdirSideSize 是侧边菜单 sidemenu/base{Auto,Skip}.png（172x500）
// 的位置与大小。
var (
	SubdirSidePos  = [2]float32{1108, 21}
	SubdirSideSize = [2]float32{172, 500}
)

// SubdirSideItems 是侧边菜单 7 个按钮的热区。
var SubdirSideItems = [7][4]float32{
	{1120, 40, 1272, 84},
	{1120, 92, 1272, 136},
	{1120, 144, 1272, 188},
	{1120, 196, 1272, 240},
	{1120, 248, 1272, 292},
	{1120, 300, 1272, 344},
	{1120, 456, 1272, 500},
}

// SubdirSideEdge：指针移到画面右缘这一条时滑出。
const SubdirSideEdge float32 = 1256

const subdirSideSteps uint8 = 8

// SubdirSideCmd 是侧边菜单的命令。
type SubdirSideCmd int

const (
	SubdirSideAutoSkip SubdirSideCmd = iota
	SubdirSideQuickSave
	SubdirSideTextWindow
	SubdirSideSave
	SubdirSideLoad
	SubdirSideSystem
	SubdirSideTitle
)

var subdirSideCmds = [7]SubdirSideCmd{
	SubdirSideAutoSkip,
	SubdirSideQuickSave,
	SubdirSideTextWindow,
	SubdirSideSave,
	SubdirSideLoad,
	SubdirSideSystem,
	SubdirSideTitle,
}

// NeedsSave 表示该命令需要存档目录可用。
func (c SubdirSideCmd) NeedsSave() bool {
	return c == SubdirSideQuickSave || c == SubdirSideSave || c == SubdirSideLoad
}

// SubdirSideMenu 是侧边菜单的滑入滑出状态。
type SubdirSideMenu struct {
	open  bool
	t     uint8
	Hover *int
	press *int
}

// NewSubdirSideMenu 创建默认（收起）的侧边菜单。
func NewSubdirSideMenu() *SubdirSideMenu {
	return &SubdirSideMenu{}
}

// Visible 表示菜单正在显示（哪怕还在滑动）。
func (m *SubdirSideMenu) Visible() bool {
	return m.t > 0
}

func (m *SubdirSideMenu) fullyOpen() bool {
	return m.open && m.t >= subdirSideSteps
}

// HideNow 立即收起并清空状态。
func (m *SubdirSideMenu) HideNow() {
	*m = SubdirSideMenu{}
}

// Tick 推进滑入或滑出一帧；allowed=false 时立即开始收起。
func (m *SubdirSideMenu) Tick(allowed bool) {
	if !allowed {
		m.open = false
		m.Hover = nil
		m.press = nil
	}
	if m.open {
		if m.t < subdirSideSteps {
			m.t++
		}
	} else if m.t > 0 {
		m.t--
	}
}

// Progress 是滑入进度 0..1（右侧滑出，同时淡入）。
func (m *SubdirSideMenu) Progress() float32 {
	return float32(m.t) / float32(subdirSideSteps)
}

// Origin 是菜单左上角：随进度从右侧滑入。
func (m *SubdirSideMenu) Origin() [2]float32 {
	p := m.Progress()
	return [2]float32{SubdirSidePos[0] + (1-p)*(SubdirSideSize[0]*0.5), SubdirSidePos[1]}
}

func subdirSidePanelRect() [4]float32 {
	return [4]float32{
		SubdirSidePos[0], SubdirSidePos[1],
		SubdirSidePos[0] + SubdirSideSize[0], SubdirSidePos[1] + SubdirSideSize[1],
	}
}

func subdirSideItemAt(x, y float32) *int {
	for i, r := range SubdirSideItems {
		if subdirInside(r, x, y) {
			i := i
			return &i
		}
	}
	return nil
}

// PointerMoved 更新悬停；靠近右缘时滑出，离开面板左侧时收起。
func (m *SubdirSideMenu) PointerMoved(x, y float32, allowed bool) {
	if !allowed {
		return
	}
	if !m.open && x >= SubdirSideEdge && y < SubdirSidePos[1]+SubdirSideSize[1] {
		m.open = true
	} else if m.open && !subdirInside(subdirSidePanelRect(), x, y) && x < SubdirSidePos[0]-16 {
		m.open = false
	}
	if m.fullyOpen() {
		m.Hover = subdirSideItemAt(x, y)
	} else {
		m.Hover = nil
	}
}

// Pressed 返回 true 表示事件已被菜单吃掉（不推进正文）。
func (m *SubdirSideMenu) Pressed(x, y float32, allowed bool) bool {
	m.press = nil
	if !allowed {
		return false
	}
	if !m.open {
		if x >= SubdirSideEdge && y < SubdirSidePos[1]+SubdirSideSize[1] {
			m.open = true
			return true
		}
		return false
	}
	if subdirInside(subdirSidePanelRect(), x, y) {
		// 滑入途中按下的不算点按钮，免得触屏点开的同一下误触。
		if m.fullyOpen() {
			m.press = subdirSideItemAt(x, y)
		}
		return true
	}
	m.open = false
	return true
}

// Released 在按下与松开落在同一按钮时返回命令。
func (m *SubdirSideMenu) Released(x, y float32) (SubdirSideCmd, bool) {
	if m.press == nil {
		return 0, false
	}
	pressed := *m.press
	m.press = nil
	item := subdirSideItemAt(x, y)
	if item == nil || *item != pressed {
		return 0, false
	}
	m.open = false
	return subdirSideCmds[pressed], true
}

// SubdirRcSize 是右键菜单 rclick/*.png 的尺寸。
var SubdirRcSize = [2]float32{480, 672}

// SubdirRcRowY 是 17 行的 y（GAME、SCREEN、HELP、EXIT 四组之间留空）。
var SubdirRcRowY = [17]float32{
	32, 64, 96, 128, 160, 192, 224, 256,
	320, 352, 384, 416,
	480, 512, 544,
	608, 640,
}

// SubdirRcRowX 是每行的左右边界。
var SubdirRcRowX = [2]float32{32, 464}

// SubdirRcRowH 是每行高度。
const SubdirRcRowH float32 = 32

// 勾选标记（rclick/checkmark.png 32x32）放在文字左侧；信息栏一行另有 ON/OFF 两处。
const (
	SubdirRcCheckX    float32 = 64
	SubdirRcCheckOnX  float32 = 290
	SubdirRcCheckOffX float32 = 364
)

// SubdirRcItem 是右键菜单的一行。
type SubdirRcItem int

const (
	SubdirRcPanel SubdirRcItem = iota
	SubdirRcBacklog
	SubdirRcAuto
	SubdirRcSkip
	SubdirRcQuickSave
	SubdirRcSave
	SubdirRcLoad
	SubdirRcConfig
	SubdirRcFullscreen
	SubdirRcWindowed
	SubdirRcHiRes
	SubdirRcSmoothing
	SubdirRcHelp
	SubdirRcAboutPatch
	SubdirRcWebsite
	SubdirRcTitle
	SubdirRcExit
)

// SubdirRcItems 是 17 行对应的命令。
var SubdirRcItems = [17]SubdirRcItem{
	SubdirRcPanel,
	SubdirRcBacklog,
	SubdirRcAuto,
	SubdirRcSkip,
	SubdirRcQuickSave,
	SubdirRcSave,
	SubdirRcLoad,
	SubdirRcConfig,
	SubdirRcFullscreen,
	SubdirRcWindowed,
	SubdirRcHiRes,
	SubdirRcSmoothing,
	SubdirRcHelp,
	SubdirRcAboutPatch,
	SubdirRcWebsite,
	SubdirRcTitle,
	SubdirRcExit,
}

// SubdirRClickMenu 是右键菜单状态。
type SubdirRClickMenu struct {
	Origin [2]float32
	Hover  *int
	press  *int
}

// NewSubdirRClickMenu 打开菜单：水平跟随指针、整体不出画面；
// 高度几乎占满画面，所以纵向居中。cursor 为 nil 时水平居中。
func NewSubdirRClickMenu(cursor *[2]float32, lw, lh float32) *SubdirRClickMenu {
	cx := lw * 0.5
	if cursor != nil {
		cx = cursor[0]
	}
	x := clampF32(cx-SubdirRcSize[0]*0.5, 0, maxF32(lw-SubdirRcSize[0], 0))
	y := maxF32((lh-SubdirRcSize[1])*0.5, 0)
	return &SubdirRClickMenu{
		Origin: [2]float32{
			float32(math.Round(float64(x))),
			float32(math.Round(float64(y))),
		},
	}
}

// Rect 是菜单在画面上的矩形。
func (m *SubdirRClickMenu) Rect() [4]float32 {
	return [4]float32{
		m.Origin[0], m.Origin[1],
		m.Origin[0] + SubdirRcSize[0], m.Origin[1] + SubdirRcSize[1],
	}
}

// SubdirRClickRowLocal 是第 i 行相对菜单左上角的矩形；越界返回零矩形。
func SubdirRClickRowLocal(i int) [4]float32 {
	if i < 0 || i >= len(SubdirRcRowY) {
		return [4]float32{}
	}
	return [4]float32{SubdirRcRowX[0], SubdirRcRowY[i], SubdirRcRowX[1], SubdirRcRowY[i] + SubdirRcRowH}
}

// RowAt 返回 (x, y) 落在的行。
func (m *SubdirRClickMenu) RowAt(x, y float32) *int {
	lx, ly := x-m.Origin[0], y-m.Origin[1]
	for i := range SubdirRcItems {
		if subdirInside(SubdirRClickRowLocal(i), lx, ly) {
			i := i
			return &i
		}
	}
	return nil
}

// PointerMoved 更新悬停；禁用行不悬停。
func (m *SubdirRClickMenu) PointerMoved(x, y float32, enabled *[17]bool) {
	row := m.RowAt(x, y)
	if row != nil && enabled[*row] {
		m.Hover = row
	} else {
		m.Hover = nil
	}
}

// Pressed 记录按下。返回 false 表示按在菜单外，调用方应关闭菜单
// （对应 Rust 的 Err(())）。
func (m *SubdirRClickMenu) Pressed(x, y float32, enabled *[17]bool) bool {
	if !subdirInside(m.Rect(), x, y) {
		return false
	}
	row := m.RowAt(x, y)
	if row != nil && enabled[*row] {
		m.press = row
	} else {
		m.press = nil
	}
	return true
}

// Released 在按下与松开落在同一启用行时返回命令。
func (m *SubdirRClickMenu) Released(x, y float32, enabled *[17]bool) (SubdirRcItem, bool) {
	if m.press == nil {
		return 0, false
	}
	pressed := *m.press
	m.press = nil
	row := m.RowAt(x, y)
	if row == nil || *row != pressed || !enabled[pressed] {
		return 0, false
	}
	return SubdirRcItems[pressed], true
}

// SubdirButtons 是整屏按钮组：按下、松开在同一按钮上才算点中。
type SubdirButtons struct {
	Rects [][4]float32
	Hover *int
	press *int
}

// NewSubdirButtons 创建按钮组。
func NewSubdirButtons(rects [][4]float32) *SubdirButtons {
	return &SubdirButtons{Rects: rects}
}

// At 返回 (x, y) 命中的按钮下标。
func (b *SubdirButtons) At(x, y float32) *int {
	for i, r := range b.Rects {
		if subdirInside(r, x, y) {
			i := i
			return &i
		}
	}
	return nil
}

// PointerMoved 更新悬停。
func (b *SubdirButtons) PointerMoved(x, y float32) {
	b.Hover = b.At(x, y)
}

// Pressed 记录按下；返回是否落在某个按钮上。
func (b *SubdirButtons) Pressed(x, y float32) bool {
	b.press = b.At(x, y)
	return b.press != nil
}

// Released 在按下与松开落在同一按钮时返回下标。
func (b *SubdirButtons) Released(x, y float32) (int, bool) {
	if b.press == nil {
		return 0, false
	}
	pressed := *b.press
	b.press = nil
	at := b.At(x, y)
	if at == nil || *at != pressed {
		return 0, false
	}
	return pressed, true
}

// SubdirAskTag 是 ask\ 确认页的用途分类。
type SubdirAskTag int

const (
	// SubdirAskRecall：进场景回想前的剧透提示（第一个按钮进入，另一个返回）。
	SubdirAskRecall SubdirAskTag = iota
	// SubdirAskRoute：选定路线后的确认（第一个按钮从头开始，另一个返回）。
	SubdirAskRoute
	// SubdirAskContinue：有体验版内容可跳过的路线（第一个按钮从头开始，另一个跳过）。
	SubdirAskContinue
)

// SubdirAskKind 是确认页用途与路线下标。
type SubdirAskKind struct {
	Tag   SubdirAskTag
	Index int
}

// Name 返回底图名主干。
func (k SubdirAskKind) Name() string {
	switch k.Tag {
	case SubdirAskRoute:
		return "askRoute"
	case SubdirAskContinue:
		return "askContinue"
	default:
		return "askRecall"
	}
}

// SubdirAsk 是 ask\ 确认页。
type SubdirAsk struct {
	Kind    SubdirAskKind
	Buttons SubdirButtons
	// Base 是底图 ask\<名字>.png，没有时用 ask\<名字>Base.png。
	Base string
	Over string
}

// SubdirRoutePanelX 是路线选择面板的左边界。
const SubdirRoutePanelX float32 = 360

const subdirRouteSteps uint8 = 12

// SubdirRouteSelect 是路线选择叠层（topmenu\SelectRoute.png 叠在标题画面上，
// 右侧面板从画面右边滑入）。
type SubdirRouteSelect struct {
	Buttons SubdirButtons
	t       uint8
}

// NewSubdirRouteSelect 创建路线选择叠层。
func NewSubdirRouteSelect(rects [][4]float32) *SubdirRouteSelect {
	return &SubdirRouteSelect{Buttons: SubdirButtons{Rects: rects}}
}

// Tick 推进滑入一帧。
func (r *SubdirRouteSelect) Tick() {
	if r.t < subdirRouteSteps {
		r.t++
	}
}

// Progress 是缓出后的滑入进度 0..1。
func (r *SubdirRouteSelect) Progress() float32 {
	p := float32(r.t) / float32(subdirRouteSteps)
	return 1 - (1-p)*(1-p)
}

// Settled 表示面板已完全滑入，可以接受点选。
func (r *SubdirRouteSelect) Settled() bool {
	return r.t >= subdirRouteSteps
}

// Outside 表示点在面板以外（左侧标题区域），应收起。
func (r *SubdirRouteSelect) Outside(x float32) bool {
	return x < SubdirRoutePanelX
}

// SubdirBacklogButton 是列表式回看的按钮。
type SubdirBacklogButton int

const (
	SubdirBacklogBack SubdirBacklogButton = iota
	SubdirBacklogUpLine
	SubdirBacklogUpPage
	SubdirBacklogDownLine
	SubdirBacklogDownPage
)

// SubdirBacklogAll 是全部回看按钮。
var SubdirBacklogAll = [5]SubdirBacklogButton{
	SubdirBacklogBack,
	SubdirBacklogUpLine,
	SubdirBacklogUpPage,
	SubdirBacklogDownLine,
	SubdirBacklogDownPage,
}

// Name 是素材名（原程序按 backlog\ + 名字 + 0.png/1.png 取常态和悬停图）。
func (b SubdirBacklogButton) Name() string {
	switch b {
	case SubdirBacklogUpLine:
		return "upline"
	case SubdirBacklogUpPage:
		return "uppage"
	case SubdirBacklogDownLine:
		return "downline"
	case SubdirBacklogDownPage:
		return "downpage"
	default:
		return "back"
	}
}

// SubdirBacklogEntry 是一个回看按钮及其矩形。
type SubdirBacklogEntry struct {
	Button SubdirBacklogButton
	Rect   [4]float32
}

// SubdirBacklogLayout 是从底图推导出的列表式回看版面：
// 文字区与各按钮位置（找不到的按钮不列出）。
type SubdirBacklogLayout struct {
	Text    [4]float32
	Buttons []SubdirBacklogEntry
}

// ButtonAt 返回 (x, y) 命中的按钮下标。
func (l *SubdirBacklogLayout) ButtonAt(x, y float32) *int {
	for i, b := range l.Buttons {
		if subdirInside(b.Rect, x, y) {
			i := i
			return &i
		}
	}
	return nil
}

// SubdirConfirmAction 是确认框之后要做的事。
type SubdirConfirmAction int

const (
	SubdirConfirmTitle SubdirConfirmAction = iota
	SubdirConfirmExit
)

// SubdirConfirm 是标题/退出确认框。
type SubdirConfirm struct {
	Kind   DlgKind
	Action SubdirConfirmAction
	Hover  uint8
	press  *bool
}

// NewSubdirConfirm 创建确认框。
func NewSubdirConfirm(action SubdirConfirmAction) *SubdirConfirm {
	kind := DlgTitle
	if action == SubdirConfirmExit {
		kind = DlgExit
	}
	return &SubdirConfirm{Kind: kind, Action: action}
}

func subdirConfirmCode(x, y float32) uint8 {
	yes, ok := DlgHit(x, y)
	switch {
	case !ok:
		return 0
	case yes:
		return 200
	default:
		return 201
	}
}

// PointerMoved 更新悬停按钮命令。
func (c *SubdirConfirm) PointerMoved(x, y float32) {
	c.Hover = subdirConfirmCode(x, y)
}

// Pressed 记录按下的按钮。
func (c *SubdirConfirm) Pressed(x, y float32) {
	yes, ok := DlgHit(x, y)
	if !ok {
		c.press = nil
		return
	}
	c.press = &yes
}

// Released 返回 (结果, 是否点中)：true 确定、false 取消。
func (c *SubdirConfirm) Released(x, y float32) (bool, bool) {
	if c.press == nil {
		return false, false
	}
	pressed := *c.press
	c.press = nil
	yes, ok := DlgHit(x, y)
	if !ok || yes != pressed {
		return false, false
	}
	return pressed, true
}
