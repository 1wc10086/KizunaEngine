package ui

// 本文件移植 crates/engine/src/saveload.rs（含其 subdir、dlg 两个子模块）。
//
// 与 Rust 版的差异只在宿主接入处：原版从 Engine::save_dir() 取存档目录，
// 这里由调用方在构造 SaveLoadMenu 时传入 saveDir；原版 platform::timestamp_string
// 用本地时间格式，这里用 time 包实现同样的显示口径。
// 导出名统一加 Save / Dlg / SaveSubdir 前缀，避免与已有 ui 的 Hit、Stage 等冲突。

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/brand/minori/state"
)

// SaveSlotRects 是标准版式（1024x640）的 10 个存档格。
var SaveSlotRects = [10][4]float32{
	{144, 48, 488, 147},
	{144, 154, 488, 252},
	{144, 260, 488, 358},
	{144, 366, 488, 464},
	{144, 472, 488, 570},
	{538, 48, 882, 147},
	{538, 154, 882, 252},
	{538, 260, 882, 358},
	{538, 366, 882, 464},
	{538, 472, 882, 570},
}

// SaveSlotRectsHD 是 1280x720 的 10 个存档格。
var SaveSlotRectsHD = [10][4]float32{
	{65, 81, 409, 176},
	{65, 189, 409, 284},
	{65, 297, 409, 392},
	{65, 405, 409, 500},
	{65, 513, 409, 608},
	{457, 81, 801, 176},
	{457, 189, 801, 284},
	{457, 297, 801, 392},
	{457, 405, 801, 500},
	{457, 513, 801, 608},
}

// SaveDeleteBtnRect 是标准版式的删除按钮。
var SaveDeleteBtnRect = [4]float32{20, 584, 140, 626}

// SaveDeleteBtnRectHD 是 1280x720 的删除按钮。
var SaveDeleteBtnRectHD = [4]float32{290, 638, 420, 682}

// SaveSlotRectsClassic 是 800x600 的 10 个存档格。
var SaveSlotRectsClassic = [10][4]float32{
	{32, 29, 376, 126},
	{32, 135, 376, 232},
	{32, 241, 376, 338},
	{32, 347, 376, 444},
	{32, 453, 376, 550},
	{426, 29, 770, 126},
	{426, 135, 770, 232},
	{426, 241, 770, 338},
	{426, 347, 770, 444},
	{426, 453, 770, 550},
}

// SaveSheetGeometry 是整页底图式界面（HD、800x600）的几何。
type SaveSheetGeometry struct {
	// Controls 是上一页、下一页、返回的热区。
	Controls [3][4]float32
	// Title、Page、Buttons 是 [x, y, w, h]。
	Title   [4]float32
	Page    [4]float32
	Buttons [4]float32
}

// SaveSheetGeometryFor 返回版式的整页几何；标准版式沿用 HD 的一组，
// 与 Rust 版 `_` 分支一致。
func SaveSheetGeometryFor(family UiFamily) SaveSheetGeometry {
	if family == UiFamilyClassic {
		return SaveSheetGeometry{
			Controls: [3][4]float32{
				{428, 556, 546, 595},
				{546, 556, 666, 595},
				{666, 556, 768, 595},
			},
			Title:   [4]float32{32, 553, 216, 42},
			Page:    [4]float32{250, 565, 60, 20},
			Buttons: [4]float32{428, 562, 340, 27},
		}
	}
	return SaveSheetGeometry{
		Controls: [3][4]float32{
			{440, 628, 562, 692},
			{562, 628, 682, 692},
			{682, 628, 810, 692},
		},
		Title:   [4]float32{65, 20, 352, 48},
		Page:    [4]float32{65, 636, 208, 48},
		Buttons: [4]float32{444, 636, 356, 48},
	}
}

// SaveDeleteBtnRectClassic 是 800x600 的删除按钮。
var SaveDeleteBtnRectClassic = [4]float32{350, 558, 422, 594}

// SaveSubdir* 是子目录界面族（saveload/loadScreen.png 等，1280x720）的布局。
// 每页 8 格，第 1–19 页是普通存档，第 20 页（页码条上的放大镜）是快速存档；
// 读档页底部另有 5 格最近的菜单快存。前缀 SaveSubdir 区分于 subdir_ui.go 的
// 游戏内菜单。
const (
	SaveSubdirPerPage   = 8
	SaveSubdirUserPages = 19
	SaveSubdirQuickPage = 19
	// SaveSubdirUserBase：普通存档从 10 号起编（0–9 留给 F5 快存等系统槽）。
	SaveSubdirUserBase = 10
	SaveSubdirMaxAbs   = SaveSubdirUserBase + SaveSubdirUserPages*SaveSubdirPerPage
)

var (
	SaveSubdirSlotX        = [4]float32{44, 344, 648, 948}
	SaveSubdirSlotY        = [2]float32{120, 228}
	SaveSubdirAutoX        = [5]float32{44, 288, 528, 772, 1016}
	SaveSubdirPrev         = [4]float32{296, 664, 544, 704}
	SaveSubdirReturn       = [4]float32{584, 664, 696, 712}
	SaveSubdirNext         = [4]float32{744, 664, 928, 704}
	SaveSubdirLabelPos     = [2]float32{32, 32}
	SaveSubdirLabelHit     = [4]float32{32, 32, 640, 112}
	SaveSubdirAutoLabelPos = [2]float32{32, 497}
	SaveSubdirPageImagePos = [2]float32{704, 352}
)

const (
	SaveSubdirThumbAreaY float32 = 120
	SaveSubdirSlotW      float32 = 292
	SaveSubdirSlotH      float32 = 90
	SaveSubdirThumbW     float32 = 134
	SaveSubdirThumbH     float32 = 76
	SaveSubdirAutoY      float32 = 576
	SaveSubdirAutoW      float32 = 224
	SaveSubdirAutoH      float32 = 72
	SaveSubdirAutoThumbW float32 = 100
	SaveSubdirAutoThumbH float32 = 57
)

var (
	// SaveSubdirThumbOff 是缩略图相对格子的偏移。
	SaveSubdirThumbOff = [2]float32{7, 8}
	// SaveSubdirTextOff 是文字相对格子的偏移。
	SaveSubdirTextOff = [2]float32{152, 12}
	// SaveSubdirAutoThumbOff 是底部快存缩略图的偏移。
	SaveSubdirAutoThumbOff = [2]float32{7, 7}
	// SaveSubdirAutoTextOff 是底部快存文字的偏移。
	SaveSubdirAutoTextOff = [2]float32{116, 12}
)

// SaveSubdirPageRect 返回页码 1–10、11–19 与放大镜（快速存档页）的矩形。
func SaveSubdirPageRect(page int) [4]float32 {
	if page < 0 {
		return [4]float32{}
	}
	var cx, y0, y1 float32
	if page < 10 {
		cx, y0, y1 = 887+38.5*float32(page), 400, 440
	} else {
		cx, y0, y1 = 879.5+38.8*float32(page-10), 449, 494
	}
	return [4]float32{cx - 19, y0, cx + 19, y1}
}

// SaveSubdirSlotRect 返回第 i 个普通格的矩形；越界返回零矩形。
func SaveSubdirSlotRect(i int) [4]float32 {
	if i < 0 || i >= SaveSubdirPerPage {
		return [4]float32{}
	}
	x := SaveSubdirSlotX[i%4]
	y := SaveSubdirSlotY[i/4]
	return [4]float32{x, y, x + SaveSubdirSlotW, y + SaveSubdirSlotH}
}

// SaveSubdirAutoRect 返回底部第 i 个快存格的矩形；越界返回零矩形。
func SaveSubdirAutoRect(i int) [4]float32 {
	if i < 0 || i >= len(SaveSubdirAutoX) {
		return [4]float32{}
	}
	return [4]float32{SaveSubdirAutoX[i], SaveSubdirAutoY, SaveSubdirAutoX[i] + SaveSubdirAutoW, SaveSubdirAutoY + SaveSubdirAutoH}
}

// SaveSubdirHit 是子目录存读档页的命中：100+i 普通格，120+i 底部快存格，
// 40+n 页码，60 标签，2/3/4 翻页与返回，确认框 200 是、201 否。
func SaveSubdirHit(load, confirm bool, x, y float32) uint8 {
	inside := func(r [4]float32) bool {
		return x >= r[0] && x < r[2] && y >= r[1] && y < r[3]
	}
	if confirm {
		if inside(DlgYes) {
			return 200
		}
		if inside(DlgNo) {
			return 201
		}
		return 0
	}
	for i := 0; i < SaveSubdirPerPage; i++ {
		if inside(SaveSubdirSlotRect(i)) {
			return uint8(100 + i)
		}
	}
	if load {
		for i := 0; i < len(SaveSubdirAutoX); i++ {
			if inside(SaveSubdirAutoRect(i)) {
				return uint8(120 + i)
			}
		}
		if inside(SaveSubdirLabelHit) {
			return 60
		}
	}
	pages := SaveSubdirUserPages
	if load {
		pages++
	}
	for p := 0; p < pages; p++ {
		if inside(SaveSubdirPageRect(p)) {
			return uint8(40 + p)
		}
	}
	switch {
	case inside(SaveSubdirPrev):
		return 2
	case inside(SaveSubdirReturn):
		return 4
	case inside(SaveSubdirNext):
		return 3
	}
	return 0
}

// SaveSubdirAbs 把页内下标换算成存档编号；快速存档页用 0..7。
func SaveSubdirAbs(page, i int) int {
	if page < 0 || i < 0 {
		return -1
	}
	if page == SaveSubdirQuickPage {
		return i
	}
	return SaveSubdirUserBase + page*SaveSubdirPerPage + i
}

// DlgBox、DlgYes、DlgNo 是子目录界面族的确认框 dlg/dyn*.png（258x120）
// 与是/否按钮（59x59），取自原程序数据段。
var (
	DlgBox = [4]float32{511, 300, 769, 420}
	DlgYes = [4]float32{551, 352, 610, 411}
	DlgNo  = [4]float32{675, 352, 734, 411}
)

// DlgKind 是确认框的用途。
type DlgKind int

const (
	DlgSave DlgKind = iota
	DlgOverwrite
	DlgLoad
	DlgTitle
	DlgExit
)

// DlgKindImage 返回确认框底图名。
func DlgKindImage(kind DlgKind) string {
	switch kind {
	case DlgSave:
		return "dlg/dynSave.png"
	case DlgOverwrite:
		return "dlg/dynOverwrite.png"
	case DlgLoad:
		return "dlg/dynLoad.png"
	case DlgTitle:
		return "dlg/dynTitle.png"
	case DlgExit:
		return "dlg/dynExit.png"
	}
	return ""
}

// DlgHit 判断确认框里的按钮：yes 表示“是”；ok=false 表示都不在。
func DlgHit(x, y float32) (yes, ok bool) {
	inside := func(r [4]float32) bool {
		return x >= r[0] && x < r[2] && y >= r[1] && y < r[3]
	}
	if inside(DlgYes) {
		return true, true
	}
	if inside(DlgNo) {
		return false, true
	}
	return false, false
}

// SaveSlotRectsFor 返回版式的 10 个存档格。
func SaveSlotRectsFor(family UiFamily) [10][4]float32 {
	switch family {
	case UiFamilyHd:
		return SaveSlotRectsHD
	case UiFamilyClassic:
		return SaveSlotRectsClassic
	default:
		return SaveSlotRects
	}
}

// SaveDeleteBtnRectFor 返回版式的删除按钮。
func SaveDeleteBtnRectFor(family UiFamily) [4]float32 {
	switch family {
	case UiFamilyHd:
		return SaveDeleteBtnRectHD
	case UiFamilyClassic:
		return SaveDeleteBtnRectClassic
	default:
		return SaveDeleteBtnRect
	}
}

var (
	saveNavRight = [10]int{5, 6, 7, 8, 9, 1, 2, 3, 4, 0}
	saveNavLeft  = [10]int{9, 5, 6, 7, 8, 0, 1, 2, 3, 4}
)

// SaveTabX 是存读档页签的 x：mode 0（存档）与读档不同。
func SaveTabX(mode uint8) float32 {
	if mode == 0 {
		return 422
	}
	return 380
}

// saveNavHit 是标准版式底部翻页/删除区的命中。
func saveNavHit(x, y float32) uint8 {
	if x >= SaveDeleteBtnRect[0] && x < SaveDeleteBtnRect[2] && y >= SaveDeleteBtnRect[1] && y < SaveDeleteBtnRect[3] {
		return 5
	}
	if y >= 580 && y < 612 && x >= 532 {
		switch {
		case x < 662:
			return 2
		case x < 800:
			return 3
		case x < 894:
			return 4
		}
		return 0
	}
	if x >= 112 && x < 342 && y >= 555 && y < 600 {
		return 2
	}
	return 0
}

// SaveHitCmd 是标准版式的存读档命令命中。
func SaveHitCmd(x, y float32) uint8 {
	return SaveHitCmdFor(UiFamilyStandard, x, y)
}

// SaveHitCmdFor 是版式对应的存读档命令命中。
func SaveHitCmdFor(family UiFamily, x, y float32) uint8 {
	inside := func(r [4]float32) bool {
		return x >= r[0] && x < r[2] && y >= r[1] && y < r[3]
	}
	if family != UiFamilyStandard {
		rects := SaveSlotRectsFor(family)
		for i, r := range rects {
			if inside(r) {
				return uint8(100 + i)
			}
		}
		if inside(SaveDeleteBtnRectFor(family)) {
			return 5
		}
		controls := SaveSheetGeometryFor(family).Controls
		for i, r := range controls {
			if inside(r) {
				return uint8(2 + i)
			}
		}
		return 0
	}
	var col int
	switch {
	case x >= 143 && x < 487:
		col = 0
	case x >= 537 && x < 881:
		col = 5
	default:
		return saveNavHit(x, y)
	}
	rows := [5]float32{27, 133, 239, 345, 451}
	for r, ry := range rows {
		if y >= ry && y < ry+99 {
			return uint8(100 + col + r)
		}
	}
	return saveNavHit(x, y)
}

// SaveSlotFile 拼出存档文件路径。abs 为负不是合法槽位，返回空串。
func SaveSlotFile(saveDir string, abs int, ext string) string {
	if abs < 0 {
		return ""
	}
	return filepath.Join(saveDir, fmt.Sprintf("eden%04d.%s", abs, ext))
}

// ValidSaveStem 判断存档主干名能否作为 StorageBackend 的键的一部分。
// 绝对路径、路径分隔符与 .. 都不是合法键。
func ValidSaveStem(stem string) bool {
	if stem == "" || stem == "." || stem == ".." || filepath.IsAbs(stem) {
		return false
	}
	if strings.ContainsAny(stem, `/\`) || strings.IndexByte(stem, 0) >= 0 {
		return false
	}
	return true
}

// SaveSlot 是一个存档槽的摘要。
type SaveSlot struct {
	Exists    bool
	Timestamp string
	Comment   string
	// MTime 为 nil 对应 Rust 的 Option::None（StorageBackend 不提供时间）。
	MTime *time.Time
	Thumb string
}

// TimestampString 按原版显示口径格式化本地时间：YYYY/MM/DD HH:MM。
func TimestampString(t time.Time) string {
	return t.Local().Format("2006/01/02 15:04")
}

func saveReplaceExt(path, ext string) string {
	if path == "" {
		return ""
	}
	return strings.TrimSuffix(path, filepath.Ext(path)) + "." + ext
}

// ProbeSaveSlot 读取编号 abs 的存档摘要。
func ProbeSaveSlot(saveDir string, abs int, storage state.StorageBackend) SaveSlot {
	if abs < 0 {
		return SaveSlot{}
	}
	return ProbeSavePath(saveDir, SaveSlotFile(saveDir, abs, "sav"), storage, fmt.Sprintf("eden%04d", abs))
}

// ProbeSavePath 读取一个存档摘要。storage 非 nil 时用 saves/<stem>.sav 与
// saves/<stem>.png 两个键；否则读本地 sav 与同名 png。
func ProbeSavePath(saveDir, sav string, storage state.StorageBackend, stem string) SaveSlot {
	s := SaveSlot{Thumb: saveReplaceExt(sav, "png")}
	if !ValidSaveStem(stem) {
		return s
	}
	if storage != nil {
		savKey := "saves/" + stem + ".sav"
		thumbKey := "saves/" + stem + ".png"
		bytes, found, err := storage.Read(savKey)
		if err != nil || !found {
			return s
		}
		if _, found, err = storage.Read(thumbKey); err != nil || !found {
			return s
		}
		file, err := format.ReadSaveFile(bytes)
		if err != nil {
			return s
		}
		s.Exists = true
		s.Comment = file.Header.Comment
		s.Thumb = "~save/" + stem + ".png"
		return s
	}
	if sav == "" {
		return s
	}
	if info, err := os.Stat(sav); err != nil || !info.Mode().IsRegular() {
		return s
	}
	if info, err := os.Stat(s.Thumb); err != nil || !info.Mode().IsRegular() {
		return s
	}
	meta, err := os.Stat(sav)
	if err != nil {
		return s
	}
	bytes, err := os.ReadFile(sav)
	if err != nil {
		return s
	}
	file, err := format.ReadSaveFile(bytes)
	if err != nil {
		return s
	}
	s.Exists = true
	s.Comment = file.Header.Comment
	m := meta.ModTime()
	s.MTime = &m
	s.Timestamp = TimestampString(m)
	return s
}

// SaveAuto 是底部快存格：文件名主干与摘要。
type SaveAuto struct {
	Stem string
	Slot SaveSlot
}

// SaveConfirm 是子目录界面的确认框请求：(种类, 命令号)。
type SaveConfirm struct {
	Kind DlgKind
	Cmd  uint8
}

// SaveLoadMenu 是存读档菜单的状态机。
type SaveLoadMenu struct {
	Mode      uint8
	FromGame  bool
	Page      int
	Slots     []SaveSlot
	Oldest    int
	Newest    int
	Selection int
	// Pending 是已确认要写入的存档编号；PendingDelete 是待删除的编号。
	Pending       *int
	PendingDelete *int
	Family        UiFamily
	// Subdir 表示使用子目录界面族（saveload/ 下的整屏素材）。
	Subdir bool
	// Autos 是读档页底部最近的菜单快存。
	Autos []SaveAuto
	// PendingFile 是读档目标为底部快存时的文件名主干。
	PendingFile *string
	// Confirm 是待显示的确认框；Go 不允许字段与方法同名，
	// 原版的 confirm() 在这里叫 ConfirmSelection。
	Confirm *SaveConfirm
	// PendingComment 是保存时输入的注释。
	PendingComment *string
	Dead           bool

	saveDir             string
	storage             state.StorageBackend
	pressedCmd          uint8
	doubleCmd           uint8
	state               uint8
	fade                uint8
	saveCommentRequest  *int
	awaitingSaveComment bool
}

// saveLoadSummary 扫描 0..99 号槽，返回最早、最新的槽位编号。
func saveLoadSummary(saveDir string, storage state.StorageBackend) (oldest, newest int) {
	oldest, newest = -1, -1
	var tOld, tNew *time.Time
	for abs := 0; abs < 100; abs++ {
		s := ProbeSaveSlot(saveDir, abs, storage)
		if !s.Exists {
			continue
		}
		mt := s.MTime
		if storage != nil && mt == nil {
			if oldest < 0 {
				oldest = abs
			}
			newest = abs
			continue
		}
		if mt != nil && (tOld == nil || mt.Before(*tOld)) {
			tOld = mt
			oldest = abs
		}
		if mt != nil && (tNew == nil || !mt.Before(*tNew)) {
			tNew = mt
			newest = abs
		}
	}
	return oldest, newest
}

// OpenSaveLoadMenu 打开菜单（本地存档目录）。
func OpenSaveLoadMenu(saveDir string, mode uint8, rememberedPage int, fromGame bool) *SaveLoadMenu {
	return openSaveLoadMenu(saveDir, mode, rememberedPage, fromGame, nil)
}

// OpenSaveLoadMenuWithStorage 打开菜单并用 StorageBackend 读写存档。
func OpenSaveLoadMenuWithStorage(saveDir string, mode uint8, rememberedPage int, fromGame bool, storage state.StorageBackend) *SaveLoadMenu {
	return openSaveLoadMenu(saveDir, mode, rememberedPage, fromGame, storage)
}

func openSaveLoadMenu(saveDir string, mode uint8, rememberedPage int, fromGame bool, storage state.StorageBackend) *SaveLoadMenu {
	oldest, newest := saveLoadSummary(saveDir, storage)
	var page int
	if mode == 0 {
		page = rememberedPage
		if page < 1 {
			page = 1
		}
		if page > 9 {
			page = 9
		}
	} else {
		if newest < 0 {
			newest = 0
		}
		page = newest / 10
		if page > 9 {
			page = 9
		}
	}
	m := &SaveLoadMenu{
		Mode:      mode,
		FromGame:  fromGame,
		Page:      page,
		Oldest:    oldest,
		Newest:    newest,
		Selection: -1,
		Family:    UiFamilyStandard,
		saveDir:   saveDir,
		storage:   storage,
	}
	m.Rebuild()
	return m
}

// Rebuild 重新读取当前页的槽位。
func (m *SaveLoadMenu) Rebuild() {
	if m.Subdir {
		slots := make([]SaveSlot, SaveSubdirPerPage)
		for i := range slots {
			slots[i] = ProbeSaveSlot(m.saveDir, SaveSubdirAbs(m.Page, i), m.storage)
		}
		m.Slots = slots
		return
	}
	slots := make([]SaveSlot, 10)
	for i := range slots {
		slots[i] = ProbeSaveSlot(m.saveDir, m.Page*10+i, m.storage)
	}
	m.Slots = slots
}

// UseSubdir 切到子目录界面族：每页 8 格，读档页先翻到最新存档所在页，
// 并列出底部快存。
func (m *SaveLoadMenu) UseSubdir() {
	m.Subdir = true
	newestAbs := -1
	var newestT *time.Time
	has := false
	for abs := 0; abs < SaveSubdirMaxAbs; abs++ {
		s := ProbeSaveSlot(m.saveDir, abs, m.storage)
		if !s.Exists {
			continue
		}
		// 对应 Rust 的 max_by_key(Option<SystemTime>)：相等时取最后一个。
		if !has || compareSaveMTime(s.MTime, newestT) >= 0 {
			has = true
			newestAbs = abs
			newestT = s.MTime
		}
	}
	switch {
	case m.Mode == 0:
		page := m.Page - 1
		if page < 0 {
			page = 0
		}
		if page > SaveSubdirUserPages-1 {
			page = SaveSubdirUserPages - 1
		}
		m.Page = page
	case newestAbs >= 0 && newestAbs < SaveSubdirUserBase:
		m.Page = SaveSubdirQuickPage
	case newestAbs >= 0:
		m.Page = (newestAbs - SaveSubdirUserBase) / SaveSubdirPerPage
	default:
		m.Page = 0
	}
	m.Newest = newestAbs
	m.Oldest = -1
	m.Selection = -1
	if m.Mode != 0 {
		m.Autos = m.recentQuickSaves(5)
	}
	m.Rebuild()
}

func compareSaveMTime(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	case a.Before(*b):
		return -1
	case b.Before(*a):
		return 1
	default:
		return 0
	}
}

// recentQuickSaves 列出菜单快存 edenPM####.sav，按修改时间从新到旧。
func (m *SaveLoadMenu) recentQuickSaves(limit int) []SaveAuto {
	type found struct {
		t    *time.Time
		stem string
		slot SaveSlot
	}
	var list []found
	for n := 1; n <= 100; n++ {
		stem := fmt.Sprintf("edenPM%04d", n)
		path := filepath.Join(m.saveDir, stem+".sav")
		slot := ProbeSavePath(m.saveDir, path, m.storage, stem)
		if slot.Exists {
			list = append(list, found{slot.MTime, stem, slot})
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		return compareSaveMTime(list[i].t, list[j].t) > 0
	})
	if limit < 0 {
		limit = 0
	}
	if limit > len(list) {
		limit = len(list)
	}
	out := make([]SaveAuto, limit)
	for i := 0; i < limit; i++ {
		out[i] = SaveAuto{Stem: list[i].stem, Slot: list[i].slot}
	}
	return out
}

func (m *SaveLoadMenu) pageBounds() (min, max int) {
	if m.Subdir {
		if m.Mode == 0 {
			return 0, SaveSubdirUserPages - 1
		}
		return 0, SaveSubdirQuickPage
	}
	if m.Mode == 0 {
		return 1, 9
	}
	return 0, 9
}

// LastPage 是当前模式允许的最后一页。
func (m *SaveLoadMenu) LastPage() int {
	_, max := m.pageBounds()
	return max
}

// FirstPage 是当前模式允许的第一页。
func (m *SaveLoadMenu) FirstPage() int {
	min, _ := m.pageBounds()
	return min
}

// AbsOf 返回当前页第 i 格对应的存档编号。
func (m *SaveLoadMenu) AbsOf(i int) int {
	if i < 0 {
		return -1
	}
	if m.Subdir {
		return SaveSubdirAbs(m.Page, i)
	}
	return m.Page*10 + i
}

// TurnPage 翻页；超出范围不动。
func (m *SaveLoadMenu) TurnPage(dir int) {
	min, max := m.pageBounds()
	target := m.Page + dir
	if target >= min && target <= max {
		m.Page = target
		m.Selection = -1
		m.Rebuild()
	}
}

// JumpPage 跳到指定页；与 Rust 版一样只检查是否变化，范围由调用方保证。
func (m *SaveLoadMenu) JumpPage(page int) {
	if page < 0 {
		return
	}
	if m.Page != page {
		m.Page = page
		m.Selection = -1
		m.Rebuild()
	}
}

// KeyLeft 是左方向键。
func (m *SaveLoadMenu) KeyLeft() {
	if m.Subdir {
		if m.Selection < 0 {
			m.Selection = 0
		} else {
			m.Selection = (m.Selection + 7) % 8
		}
		return
	}
	if m.Selection < 0 {
		m.Selection = 9
	} else {
		m.Selection = saveNavLeft[m.Selection]
	}
}

// KeyRight 是右方向键。
func (m *SaveLoadMenu) KeyRight() {
	if m.Subdir {
		if m.Selection < 0 {
			m.Selection = 0
		} else {
			m.Selection = (m.Selection + 1) % 8
		}
		return
	}
	if m.Selection < 0 {
		m.Selection = 0
	} else {
		m.Selection = saveNavRight[m.Selection]
	}
}

// KeyUp 是上方向键。
func (m *SaveLoadMenu) KeyUp() {
	if m.Subdir {
		if m.Selection < 0 {
			m.Selection = 0
		} else {
			m.Selection = (m.Selection + 4) % 8
		}
		return
	}
	if m.Selection < 0 {
		m.Selection = 9
	} else if m.Selection >= 5 {
		if m.Selection == 5 {
			m.Selection = 9
		} else {
			m.Selection--
		}
	} else if m.Selection == 0 {
		m.Selection = 4
	} else {
		m.Selection--
	}
}

// KeyDown 是下方向键。
func (m *SaveLoadMenu) KeyDown() {
	if m.Subdir {
		if m.Selection < 0 {
			m.Selection = 0
		} else {
			m.Selection = (m.Selection + 4) % 8
		}
		return
	}
	if m.Selection < 0 {
		m.Selection = 0
	} else if m.Selection >= 5 {
		if m.Selection == 9 {
			m.Selection = 5
		} else {
			m.Selection++
		}
	} else if m.Selection == 4 {
		m.Selection = 0
	} else {
		m.Selection++
	}
}

// PerPage 是每页槽位数。
func (m *SaveLoadMenu) PerPage() int {
	if m.Subdir {
		return SaveSubdirPerPage
	}
	return 10
}

// PointerPress 记录按下的命令；clickCount >= 2 视为双击。
func (m *SaveLoadMenu) PointerPress(cmd, clickCount uint8) {
	m.pressedCmd = cmd
	if clickCount >= 2 {
		m.doubleCmd = cmd
	}
}

// PointerRelease 在按下与松开是同一命令时执行它。
func (m *SaveLoadMenu) PointerRelease(cmd uint8) {
	pressed := m.pressedCmd
	m.pressedCmd = 0
	if pressed != 0 && pressed == cmd {
		m.command(cmd)
	}
}

func (m *SaveLoadMenu) slotExists(i int) bool {
	return i >= 0 && i < len(m.Slots) && m.Slots[i].Exists
}

func (m *SaveLoadMenu) command(cmd uint8) {
	if m.Subdir {
		m.subdirCommand(cmd)
		return
	}
	switch {
	case cmd == 2:
		m.TurnPage(-1)
	case cmd == 3:
		m.TurnPage(1)
	case cmd == 4:
		m.state = 2
	case cmd == 5:
		if m.Selection >= 0 && m.slotExists(m.Selection) {
			abs := m.Page*10 + m.Selection
			m.PendingDelete = &abs
		}
	case cmd >= 100 && cmd < 110:
		i := int(cmd - 100)
		activate := m.Selection == i && m.doubleCmd == cmd
		m.Selection = i
		if activate && (m.Mode == 0 || m.slotExists(i)) {
			m.doubleCmd = 0
			abs := m.Page*10 + i
			if m.Mode == 0 {
				m.saveCommentRequest = &abs
				m.awaitingSaveComment = true
			} else {
				m.Pending = &abs
				m.state = 2
			}
		}
	}
}

// subdirCommand：点格子先弹原生确认框（保存/覆盖/读取），选“是”才执行。
func (m *SaveLoadMenu) subdirCommand(cmd uint8) {
	if m.Confirm != nil {
		switch cmd {
		case 200:
			c := *m.Confirm
			m.Confirm = nil
			if c.Kind == DlgLoad && c.Cmd >= 120 && c.Cmd < 125 {
				i := int(c.Cmd - 120)
				if i < len(m.Autos) {
					stem := m.Autos[i].Stem
					m.PendingFile = &stem
					m.state = 2
				}
			} else if c.Cmd >= 100 && c.Cmd < 108 {
				abs := m.AbsOf(int(c.Cmd - 100))
				m.Pending = &abs
				m.state = 2
			}
		case 201:
			m.Confirm = nil
		}
		return
	}
	switch {
	case cmd == 2:
		m.TurnPage(-1)
	case cmd == 3:
		m.TurnPage(1)
	case cmd == 4:
		m.state = 2
	case cmd == 60:
		target := 0
		if m.Page != SaveSubdirQuickPage {
			target = SaveSubdirQuickPage
		}
		m.JumpPage(target)
	case cmd >= 40 && cmd < 60:
		page := int(cmd - 40)
		if page <= m.LastPage() {
			m.JumpPage(page)
		}
	case cmd >= 100 && cmd < 108:
		i := int(cmd - 100)
		m.Selection = i
		exists := m.slotExists(i)
		if m.Mode == 0 {
			kind := DlgSave
			if exists {
				kind = DlgOverwrite
			}
			m.Confirm = &SaveConfirm{Kind: kind, Cmd: cmd}
		} else if exists {
			m.Confirm = &SaveConfirm{Kind: DlgLoad, Cmd: cmd}
		}
	case cmd >= 120 && cmd < 125:
		if m.Mode != 0 && int(cmd-120) < len(m.Autos) {
			m.Confirm = &SaveConfirm{Kind: DlgLoad, Cmd: cmd}
		}
	}
}

// ConfirmSelection 是回车/确认键：有确认框时选“是”，否则提交选中格。
func (m *SaveLoadMenu) ConfirmSelection() {
	if m.Subdir {
		if m.Confirm != nil {
			m.subdirCommand(200)
		} else if m.Selection >= 0 {
			m.subdirCommand(100 + uint8(m.Selection))
		}
		return
	}
	if m.Selection >= 0 {
		c := 100 + uint8(m.Selection)
		m.doubleCmd = c
		m.command(c)
	}
}

// Tick 推进一帧淡入或淡出。
func (m *SaveLoadMenu) Tick() {
	switch m.state {
	case 0:
		f := uint16(m.fade) + 4
		if f > 255 {
			f = 255
		}
		m.fade = uint8(f)
		if m.fade == 255 {
			m.state = 1
		}
	case 2:
		if m.fade >= 4 {
			m.fade -= 4
		} else {
			m.fade = 0
		}
		if m.fade == 0 {
			m.Dead = true
		}
	}
}

// Close 关闭菜单；确认框打开时先关确认框，输入注释时不关闭。
func (m *SaveLoadMenu) Close() {
	if m.Confirm != nil {
		m.Confirm = nil
		return
	}
	if !m.awaitingSaveComment {
		m.state = 2
	}
}

// IsActive 表示淡入完成且不在等注释输入。
func (m *SaveLoadMenu) IsActive() bool {
	return m.state == 1 && !m.awaitingSaveComment
}

// TakeDeleteRequest 取走待删除的槽位编号。
func (m *SaveLoadMenu) TakeDeleteRequest() *int {
	p := m.PendingDelete
	m.PendingDelete = nil
	return p
}

// RefreshSummary 重新统计最早、最新槽位并重读当前页。
func (m *SaveLoadMenu) RefreshSummary() {
	m.Oldest, m.Newest = saveLoadSummary(m.saveDir, m.storage)
	m.Rebuild()
}

// TakeSaveCommentRequest 取走等待输入注释的槽位编号。
func (m *SaveLoadMenu) TakeSaveCommentRequest() *int {
	p := m.saveCommentRequest
	m.saveCommentRequest = nil
	return p
}

// ResolveSaveComment 结束注释输入；comment 为 nil 表示取消。
// 不是保存模式或没有等待中的请求时返回 false。
func (m *SaveLoadMenu) ResolveSaveComment(abs int, comment *string) bool {
	if !m.awaitingSaveComment || m.Mode != 0 {
		return false
	}
	m.awaitingSaveComment = false
	if comment != nil {
		a := abs
		c := *comment
		m.Pending = &a
		m.PendingComment = &c
		m.state = 2
	}
	return true
}

// Alpha 是当前不透明度 0..1。
func (m *SaveLoadMenu) Alpha() float32 {
	return float32(m.fade) / 255
}
