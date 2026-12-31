package session

// 原生菜单（chart/状态/图鉴/道具…）的宿主投影。
//
// SystemNNN 的原生菜单本来是 Java 界面绘制的；在 KizunaEngine 里由 Flutter 的
// SelectOverlay 按数据渲染。这里把 ScriptModal 的行翻成 core.SelectItem，
// 同时保留同一套几何用于命中测试，避免"画的位置"和"点的位置"各算一遍。

import (
	"strconv"

	"kizuna/enginego/brand/systemnnn/game"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/core"
)

const (
	menuRowHeight = 40
	menuPadding   = 16
	menuTextSize  = 18
)

// menuGeometry 计算当前 modal 每行的矩形（引擎坐标系）。
//
// 原版每个面板有自己的布局表；首版统一成居中竖排，保证所有菜单都可见、
// 可点。以后移植某个面板的精确坐标时，只需要替换这里的布局函数。
func (s *Session) menuGeometry() (items []core.SelectItem, rects [][4]int32, request int) {
	if s.engine == nil {
		return nil, nil, 0
	}
	frame := s.engine.State()
	if !frame.HasModal || len(frame.Modal.Rows) == 0 {
		return nil, nil, 0
	}
	width := s.info.Width
	height := s.info.Height
	panelWidth := min(max(width-160, 360), 760)
	rows := len(frame.Modal.Rows)
	total := rows*menuRowHeight + menuPadding*2
	startY := max((height-total)/2, 24)
	startX := (width - panelWidth) / 2
	items = make([]core.SelectItem, 0, rows)
	rects = make([][4]int32, 0, rows)
	for i, row := range frame.Modal.Rows {
		y := startY + menuPadding + i*menuRowHeight
		// core.SelectItem 没有 disabled 字段：锁定行仍显示，点击由
		// 引擎的 ActModal 校验并拒绝，不会误触发。
		items = append(items, core.SelectItem{
			Index:        uint32(row.ID),
			Text:         s.decodeGameText(row.Label),
			X:            int32(startX),
			Y:            int32(y),
			Width:        uint32(panelWidth),
			Height:       menuRowHeight,
			TextX:        menuPadding,
			TextY:        (menuRowHeight - menuTextSize) / 2,
			Alignment:    0,
			DefaultColor: 0xFFFFFFFF,
			SelectColor:  0xFF64C8FF,
		})
		rects = append(rects, [4]int32{int32(startX), int32(y), int32(panelWidth), menuRowHeight})
	}
	return items, rects, frame.Modal.Request
}

// SelectItems 实现 core.SelectItemExposer。
func (s *Session) SelectItems() []core.SelectItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.panel != nil {
		return nil
	}
	if s.hostMenu {
		return s.hostMenuItems()
	}
	if items, _, _ := s.menuGeometry(); len(items) > 0 {
		return items
	}
	items, _, _ := s.placeGeometry()
	return items
}

// placeLayout 记录一个可选择地点在列表里的位置和脚本用的 1 基编号。
type placeLayout struct {
	choice uint32
	rect   [4]int32
}

// placeGeometry 把 WAIT_PLACE 的地点投影成可点击列表。
//
// 原版是带角色头像的地图热区；首版没有面板图形，就用统一竖排列表，
// 但编号必须保留脚本的 1 基下标，否则提交的选择会错位。
func (s *Session) placeGeometry() (items []core.SelectItem, rects []placeLayout, waiting bool) {
	if s.engine == nil || s.engine.State().Wait != game.WaitPlace {
		return nil, nil, false
	}
	places := s.engine.Places()
	characters := s.engine.PlaceCharacters()
	width := s.info.Width
	height := s.info.Height
	panelWidth := min(max(width-160, 360), 760)
	selectable := 0
	for _, state := range places {
		if state == 2 {
			selectable++
		}
	}
	if selectable == 0 {
		return nil, nil, false
	}
	total := selectable*menuRowHeight + menuPadding*2
	startY := max((height-total)/2, 24)
	startX := (width - panelWidth) / 2
	row := 0
	for i, state := range places {
		if state != 2 {
			continue
		}
		label := "地点 " + strconv.Itoa(i+1)
		if i < len(characters) && characters[i] != 0 {
			label += " · " + strconv.Itoa(characters[i])
		}
		y := startY + menuPadding + row*menuRowHeight
		items = append(items, core.SelectItem{
			Index:        uint32(i + 1),
			Text:         label,
			X:            int32(startX),
			Y:            int32(y),
			Width:        uint32(panelWidth),
			Height:       menuRowHeight,
			TextX:        menuPadding,
			TextY:        (menuRowHeight - menuTextSize) / 2,
			DefaultColor: 0xFFFFFFFF,
			SelectColor:  0xFF64C8FF,
		})
		rects = append(rects, placeLayout{
			choice: uint32(i + 1),
			rect:   [4]int32{int32(startX), int32(y), int32(panelWidth), menuRowHeight},
		})
		row++
	}
	return items, rects, true
}

// placeHit 找到坐标下的地点编号。
func (s *Session) placeHit(x, y int32) (uint32, bool) {
	_, rects, waiting := s.placeGeometry()
	if !waiting {
		return 0, false
	}
	for _, item := range rects {
		if x >= item.rect[0] && x < item.rect[0]+item.rect[2] && y >= item.rect[1] && y < item.rect[1]+item.rect[3] {
			return item.choice, true
		}
	}
	return 0, false
}

// modalHit 找到坐标下的行 id。
func (s *Session) modalHit(x, y int32) (int, bool) {
	_, rects, _ := s.menuGeometry()
	for i, rect := range rects {
		if x >= rect[0] && x < rect[0]+rect[2] && y >= rect[1] && y < rect[1]+rect[3] {
			rows := s.engine.State().Modal.Rows
			if i < len(rows) {
				return rows[i].ID, true
			}
		}
	}
	return 0, false
}

// actModal 是宿主对 modal 的统一操作入口：完成后推进一帧，让状态反射到
// FrameState（例如关闭菜单、把选择写回脚本变量）。
func (s *Session) actModal(action game.ModalAction, value int) core.Step {
	if s.engine == nil {
		return s.step
	}
	frame := s.engine.State()
	if !frame.HasModal {
		return s.step
	}
	result := s.engine.ActModal(frame.Modal.Request, int(action), value)
	switch game.ModalResult(result) {
	case game.ModalEnterStory:
		s.galleryModal = false
		s.retireTitle()
		s.step = s.stepLocked(s.input)
	case game.ModalUpdated, game.ModalChangedMode, game.ModalExit, game.ModalLeaveReady:
		if s.restoreGalleryModal() {
			return s.step
		}
		if s.title != nil && !s.engine.State().HasModal {
			s.step = core.StepAwaitTitle
		} else {
			s.step = mapWait(s.engine.State().Wait)
		}
		s.presentOriginalView()
	}
	return s.step
}

// SubmitName 实现 core.NamePrompter：把 IME 文本提交给 NameInput 模态。
func (s *Session) SubmitName(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return false
	}
	frame := s.engine.State()
	if !frame.HasModal {
		return false
	}
	ok := s.engine.CompleteModal(frame.Modal.Request, true, 0, []string{name})
	if ok && !s.restoreGalleryModal() {
		s.step = s.stepLocked(s.input)
	}
	return ok
}

// SubmitYesNo 实现 core.YesNoPrompter：只接受"是/否"，不接受任意字符串。
func (s *Session) SubmitYesNo(yes bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return false
	}
	frame := s.engine.State()
	if !frame.HasModal {
		return false
	}
	ok := s.engine.CompleteModal(frame.Modal.Request, yes, 0, nil)
	if ok && !s.restoreGalleryModal() {
		s.step = s.stepLocked(s.input)
	}
	return ok
}

var systemMenuCommands = [...]struct {
	key, label string
}{
	{"save", "存档"}, {"load", "读档"}, {"settings", "设置"},
	{"window", "切换消息窗"}, {"skip", "跳过"}, {"backlog", "回想"},
	{"auto", "自动"}, {"cancel", "返回"}, {"title", "返回标题"},
}

func (s *Session) hostMenuItems() []core.SelectItem {
	width := min(350, s.info.Width)
	height := min(38, s.info.Height/len(systemMenuCommands))
	left, top := (s.info.Width-width)/2, (s.info.Height-height*len(systemMenuCommands))/2
	items := make([]core.SelectItem, len(systemMenuCommands))
	for i, entry := range systemMenuCommands {
		items[i] = core.SelectItem{Index: uint32(i), Text: entry.label, X: int32(left),
			Y: int32(top + i*height), Width: uint32(width), Height: uint32(height),
			TextX: 12, TextY: 8, DefaultColor: 0xffffffff, SelectColor: 0xff64c8ff}
	}
	return items
}

func (s *Session) closeHostMenu() core.Step {
	s.hostMenu = false
	s.step = mapWait(s.engine.State().Wait)
	return s.step
}

func (s *Session) chooseHostMenu(index int) core.Step {
	if index < 0 || index >= len(systemMenuCommands) {
		return s.step
	}
	s.closeHostMenu()
	switch command := systemMenuCommands[index].key; command {
	case "window":
		s.messageHidden = !s.messageHidden
	case "skip":
		s.engine.SetSkipActive(!s.engine.SkipActive())
	case "auto":
		context := s.engine.Runtime()
		context.SetSystemParameter(nnnruntime.ParamAutoMode, int32(flag(context.GetSystemParameter(nnnruntime.ParamAutoMode) == 0)))
	case "title":
		s.returnToTitle()
	case "settings":
		s.openSettings()
	case "backlog":
		s.openBacklog()
	case "save", "load":
		s.openSlots(command == "save")
	case "cancel":
	default:
		s.requestHost(command)
	}
	return s.step
}
