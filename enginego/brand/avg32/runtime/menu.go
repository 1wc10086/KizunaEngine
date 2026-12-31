// AVG32 引擎内菜单与对话框(对应 Rust crates/avg32/src/menu.rs):
// 右键系统菜单(#SYSCOM 项:存档、读档、文字速度、窗口背景与边框、快进、
// 隐藏窗口、回标题、退出)、脚本驱动的读档选择器(0x58:04)和改名输入(0x61)。
// 菜单和文字绘制在 RGBA 呈现帧上，关闭菜单后可直接显示原有 PDT。

package runtime

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"kizuna/enginego/brand/avg32/nls"
)

// MenuKind 是当前打开的菜单页。
type MenuKind int

const (
	menuKindRoot MenuKind = iota
	menuKindSave
	menuKindLoad
	menuKindLoadPicker
	menuKindSpeed
	menuKindBackground
	menuKindFrame
	menuKindVolume
	menuKindConfirmMenu
	menuKindConfirmQuit
)

// MenuAction 是菜单项的动作。
//
// Rust 用带参数的枚举;Go 侧把参数放进 MenuItem 的附加字段
// (Kind/Slot/Speed/Flag/Style/VolumeChannel/VolumeDelta/FullscreenOn)。
type MenuAction int

const (
	menuActionOpen MenuAction = iota
	menuActionSave
	menuActionLoad
	menuActionPick
	menuActionSpeed
	menuActionBackground
	menuActionFrame
	menuActionVolume
	menuActionFastForward
	menuActionHideWindow
	menuActionFullscreen
	menuActionReturnToMenu
	menuActionQuit
	menuActionClose
)

// SystemAction 是菜单交给引擎、需要剧本配合完成的工作。
type SystemAction int

const (
	SystemActionSave SystemAction = iota
	SystemActionLoad
	SystemActionReturnToMenu
)

// MenuItem 是一行菜单。
type MenuItem struct {
	Label   string
	Action  MenuAction
	Enabled bool
	// 以下是 MenuAction 的参数。
	Kind          MenuKind
	Slot          int32
	Speed         int32
	Flag          int32
	Style         int32
	VolumeChannel int
	VolumeDelta   int32
	FullscreenOn  bool
}

// MenuState 是一个打开的菜单。Parents 是返回栈(Esc/右键逐层退回)。
type MenuState struct {
	Kind     MenuKind
	Title    string
	Items    []MenuItem
	Selected int
	Parents  []MenuKind
}

const (
	menuPanelWidth int32 = 360
	menuRowHeight  int32 = 22
	menuTextSize   int32 = 16
	menuWideText   int32 = 22
)

// buildMenu 按 #SYSCOM 配置和当前状态生成一页菜单。
func buildMenu(s *System, kind MenuKind) *MenuState {
	// #SYSCOM 项在旧作品里可能缺失、被禁用或没有名字:逐项回退到内置标签,
	// 而不是整张菜单失败。编号是原版固定的项号,不是数组下标。
	syscom := func(index int, fallback string) string {
		entry, ok := s.Ini().Syscom[index]
		if ok && entry.Enabled && entry.Name != "" {
			return entry.Name
		}
		return fallback
	}
	// sub 取某个 #SYSCOM 项下的子标签(如确认框里的按钮)。
	sub := func(index, item int, fallback string) string {
		if entry, ok := s.Ini().Syscom[index]; ok {
			if text, ok := entry.Items[item]; ok && text != "" {
				return text
			}
		}
		return fallback
	}
	// slotLabel 是存档槽位摘要;空槽用 #SAVE_NO_TITLE,再空就画 "--"。
	slotLabel := func(slot int) string {
		summary := s.Slots[slot]
		if summary.Valid {
			return fmt.Sprintf("%02d/%02d(%02d:%02d) %s",
				summary.Month, summary.Day, summary.Hour, summary.Minute,
				nls.Decode(summary.Title))
		}
		empty := strings.TrimSpace(s.Ini().SaveNoTitle)
		if empty == "" {
			return "--"
		}
		return empty
	}

	var items []MenuItem
	var title string
	switch kind {
	case menuKindRoot:
		// has 只决定"这一项是否出现在菜单里";enabled 另由菜单可用性(0x74:04)决定。
		has := func(index int) bool {
			entry, ok := s.Ini().Syscom[index]
			return !ok || entry.Enabled
		}
		if has(0) {
			items = append(items, MenuItem{Label: syscom(0, "セーブ"), Action: menuActionOpen, Enabled: s.MenuEnabled(0), Kind: menuKindSave})
		}
		if has(1) {
			items = append(items, MenuItem{Label: syscom(1, "ロード"), Action: menuActionOpen, Enabled: s.MenuEnabled(1), Kind: menuKindLoad})
		}
		if has(2) {
			items = append(items, MenuItem{Label: syscom(2, "文字速度"), Action: menuActionOpen, Enabled: s.MenuEnabled(2), Kind: menuKindSpeed})
		}
		if has(3) {
			items = append(items, MenuItem{Label: syscom(3, "ウィンドウ背景"), Action: menuActionOpen, Enabled: s.MenuEnabled(3), Kind: menuKindBackground})
		}
		if has(4) {
			items = append(items, MenuItem{Label: syscom(4, "音量の設定"), Action: menuActionOpen, Enabled: s.MenuEnabled(4), Kind: menuKindVolume})
		}
		if has(5) {
			items = append(items, MenuItem{Label: syscom(5, "画面モード"), Action: menuActionFullscreen, Enabled: s.MenuEnabled(5), FullscreenOn: true})
		}
		if has(12) {
			items = append(items, MenuItem{Label: syscom(12, "ウィンドウ枠"), Action: menuActionOpen, Enabled: s.MenuEnabled(12), Kind: menuKindFrame})
		}
		if has(25) {
			label := syscom(25, "メッセージ早送り")
			if s.SkipMode {
				label += " ✓"
			}
			items = append(items, MenuItem{Label: label, Action: menuActionFastForward, Enabled: s.MenuEnabled(25)})
		}
		if has(31) {
			// 没有显示消息窗时"隐藏窗口"没有意义。
			items = append(items, MenuItem{Label: syscom(31, "ウィンドウを消す"), Action: menuActionHideWindow, Enabled: s.MenuEnabled(31) && s.Mes.Shown})
		}
		if has(28) {
			items = append(items, MenuItem{Label: syscom(28, "メニューに戻る"), Action: menuActionOpen, Enabled: s.MenuEnabled(28), Kind: menuKindConfirmMenu})
		}
		if has(29) {
			items = append(items, MenuItem{Label: syscom(29, "ゲームを終わる"), Action: menuActionOpen, Enabled: true, Kind: menuKindConfirmQuit})
		}
		items = append(items, MenuItem{Label: syscom(30, "ゲームに戻る"), Action: menuActionClose, Enabled: true})
		title = s.Ini().Caption

	case menuKindSave, menuKindLoad, menuKindLoadPicker:
		for slot := 0; slot < s.SlotCount(); slot++ {
			entry := MenuItem{Label: fmt.Sprintf("%2d: %s", slot+1, slotLabel(slot))}
			switch kind {
			case menuKindSave:
				entry.Action = menuActionSave
				entry.Slot = int32(slot)
			case menuKindLoad:
				entry.Action = menuActionLoad
				entry.Slot = int32(slot)
				entry.Enabled = s.Slots[slot].Valid
			default:
				// 选择器给脚本返回值:槽位 1 起,0 表示取消。
				entry.Action = menuActionPick
				entry.Slot = int32(slot) + 1
				entry.Enabled = s.Slots[slot].Valid
			}
			if kind == menuKindSave {
				entry.Enabled = true
			}
			items = append(items, entry)
		}
		cancel := MenuItem{Label: sub(menuCancelSyscom(kind), 1, "キャンセル"), Enabled: true}
		if kind == menuKindLoadPicker {
			cancel.Action = menuActionPick
			cancel.Slot = 0
		} else {
			cancel.Action = menuActionClose
		}
		items = append(items, cancel)
		if kind == menuKindSave {
			title = syscom(0, "セーブ")
		} else {
			title = syscom(1, "ロード")
		}

	case menuKindSpeed:
		current := s.Ini().MesWait
		// 原版把 #MSG_SPEED 加 8ms 偏置保存;0 表示瞬间。
		for _, choice := range []struct {
			speed int32
			label string
		}{
			{0, "瞬間"},
			{20, "速い"},
			{40, "普通"},
			{70, "遅い"},
			{110, "とても遅い"},
		} {
			wait := choice.speed
			if choice.speed != 0 {
				wait += 8
			}
			mark := ""
			if wait == current {
				mark = " ✓"
			}
			items = append(items, MenuItem{Label: choice.label + mark, Action: menuActionSpeed, Enabled: true, Speed: choice.speed})
		}
		title = syscom(2, "文字速度")

	case menuKindBackground:
		opaque := s.Ini().WinColorFlag != 0
		halfMark, opaqueMark := " ✓", ""
		if opaque {
			halfMark, opaqueMark = "", " ✓"
		}
		items = append(items,
			MenuItem{Label: "半透明" + halfMark, Action: menuActionBackground, Enabled: true, Flag: 0},
			MenuItem{Label: "不透明" + opaqueMark, Action: menuActionBackground, Enabled: true, Flag: 1})
		title = syscom(3, "ウィンドウ背景")

	case menuKindFrame:
		current := s.Mes.Style
		for style := int32(1); style <= 3; style++ {
			label := sub(12, int(style)-1, fmt.Sprintf("パターン%d", style))
			if style == current {
				label += " ✓"
			}
			items = append(items, MenuItem{Label: label, Action: menuActionFrame, Enabled: true, Style: style})
		}
		title = syscom(12, "ウィンドウ枠")

	case menuKindVolume:
		names := [3]string{sub(4, 0, "BGM"), sub(4, 1, "効果音"), "音声"}
		for channel, name := range names {
			volume := s.Sound.Volumes[channel]
			percent := volume * 100 / 255
			items = append(items,
				MenuItem{Label: fmt.Sprintf("%s %d%%  ‐", name, percent), Action: menuActionVolume, Enabled: true, VolumeChannel: channel, VolumeDelta: -32},
				MenuItem{Label: fmt.Sprintf("%s %d%%  ＋", name, percent), Action: menuActionVolume, Enabled: true, VolumeChannel: channel, VolumeDelta: 32})
		}
		title = syscom(4, "音量の設定")

	case menuKindConfirmMenu:
		title = syscom(28, "メニューに戻る")
		items = append(items,
			MenuItem{Label: sub(28, 0, "やっぱり続ける"), Action: menuActionClose, Enabled: true},
			MenuItem{Label: sub(28, 1, "メニューに戻る"), Action: menuActionReturnToMenu, Enabled: true})

	case menuKindConfirmQuit:
		title = syscom(29, "ゲームを終わる")
		items = append(items,
			MenuItem{Label: sub(29, 0, "やっぱり続ける"), Action: menuActionClose, Enabled: true},
			MenuItem{Label: sub(29, 1, "ゲームを終わる"), Action: menuActionQuit, Enabled: true})
	}

	// 初始高亮第一项可用项;全不可用时停在 0(与原版一致)。
	selected := 0
	for index := range items {
		if items[index].Enabled {
			selected = index
			break
		}
	}
	return &MenuState{Kind: kind, Title: title, Items: items, Selected: selected}
}

// menuCancelSyscom 返回取消项该读哪个 #SYSCOM 的子标签。
func menuCancelSyscom(kind MenuKind) int {
	if kind == menuKindSave {
		return 0
	}
	return 1
}

// geometry 返回面板左上角与高度:水平居中,垂直尽量居中但不贴顶。
func (menu *MenuState) geometry() (left, top, height int32) {
	height = int32(len(menu.Items)+1)*menuRowHeight + 12
	left = (640 - menuPanelWidth) / 2
	top = (480 - height) / 2
	if top < 4 {
		top = 4
	}
	return left, top, height
}

// itemAt 把指针位置换算成菜单行;标题栏和面板外都不算。
func (menu *MenuState) itemAt(x, y int32) (int, bool) {
	left, top, _ := menu.geometry()
	if x < left || x >= left+menuPanelWidth {
		return 0, false
	}
	// Rust 用 div_euclid;Go 的 / 向零截断,指针在标题栏上方时会把
	// 负数行错算成 0,所以自己取 floor。
	row := menuFloorDiv(y-top-menuRowHeight-6, menuRowHeight)
	if row >= 0 && row < int32(len(menu.Items)) {
		return int(row), true
	}
	return 0, false
}

// menuFloorDiv 是向负无穷取整的整数除法。
func menuFloorDiv(a, b int32) int32 {
	quotient := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		quotient--
	}
	return quotient
}

// menuActivate 执行一行菜单。
func (s *System) menuActivate(index int) {
	menu := s.Menu
	if menu == nil || index < 0 || index >= len(menu.Items) {
		return
	}
	item := menu.Items[index]
	if !item.Enabled {
		return
	}
	s.PlaySE(1)
	switch item.Action {
	case menuActionOpen:
		next := buildMenu(s, item.Kind)
		parents := append([]MenuKind(nil), menu.Parents...)
		parents = append(parents, menu.Kind)
		next.Parents = parents
		s.Menu = next

	case menuActionSave, menuActionLoad:
		action := SystemActionSave
		if item.Action == menuActionLoad {
			action = SystemActionLoad
		}
		// SystemAction 保持无参枚举;槽位号单独携带,引擎 Tick 时两者一起消费。
		s.PendingSlot = item.Slot
		s.PendingAction = &action
		s.Menu = nil

	case menuActionPick:
		result := item.Slot
		s.MenuResult = &result
		s.Menu = nil

	case menuActionSpeed:
		wait := item.Speed
		if item.Speed != 0 {
			wait += 8
		}
		s.IniMut().MesWait = wait
		s.Menu = nil

	case menuActionBackground:
		s.SetWindowColour(item.Flag, s.Ini().WinColor)
		s.Menu = nil

	case menuActionFrame:
		s.MesSetup(item.Style)
		s.Menu = nil

	case menuActionVolume:
		s.Sound.SetVolume(item.VolumeChannel, s.Sound.Volumes[item.VolumeChannel]+item.VolumeDelta)
		// 原地重建同一页刷新百分比,并保留高亮行,免得指针跳回第一项。
		parents := append([]MenuKind(nil), menu.Parents...)
		next := buildMenu(s, menuKindVolume)
		next.Selected = index
		next.Parents = parents
		s.Menu = next

	case menuActionFastForward:
		s.SkipMode = !s.SkipMode
		s.Menu = nil

	case menuActionHideWindow:
		s.Menu = nil
		if s.Mes.Shown {
			s.HideWindow = true
			s.MesHideTemp()
		}

	case menuActionFullscreen:
		s.Requests = append(s.Requests, HostRequest{Fullscreen: item.FullscreenOn, IsToggle: true})
		s.Menu = nil

	case menuActionReturnToMenu:
		action := SystemActionReturnToMenu
		s.PendingAction = &action
		s.Menu = nil

	case menuActionQuit:
		s.Requests = append(s.Requests, HostRequest{Quit: true})
		s.Running = false
		s.Menu = nil

	case menuActionClose:
		s.Menu = nil
	}
}

// menuBack 返回上一页。
//
// 读档选择器例外:它是脚本 0x58:04 同步等待的结果,取消时必须回写
// menu_result=0;只把菜单关掉会让剧本永远等下去。
func (s *System) menuBack() {
	menu := s.Menu
	if menu == nil {
		return
	}
	s.Menu = nil
	if menu.Kind == menuKindLoadPicker {
		result := int32(0)
		s.MenuResult = &result
		return
	}
	if len(menu.Parents) > 0 {
		parent := menu.Parents[len(menu.Parents)-1]
		parents := menu.Parents[:len(menu.Parents)-1]
		previous := buildMenu(s, parent)
		previous.Parents = parents
		s.Menu = previous
	}
}

// menuClick 处理菜单上的鼠标松开。
func (s *System) menuClick(right bool) {
	if right {
		s.menuBack()
		return
	}
	if s.Menu == nil {
		return
	}
	index, ok := s.Menu.itemAt(s.Mouse.X, s.Mouse.Y)
	if !ok {
		return
	}
	s.menuActivate(index)
}

// menuKey 处理菜单上的按键:上下左右在选择项间移动,回车/空格确认,
// Esc/退格返回。
func (s *System) menuKey(key Key) {
	menu := s.Menu
	if menu == nil {
		return
	}
	count := len(menu.Items)
	if count == 0 {
		return
	}
	switch key {
	case KeyUp, KeyLeft:
		for step := 1; step <= count; step++ {
			index := (menu.Selected + count - step) % count
			if menu.Items[index].Enabled {
				menu.Selected = index
				break
			}
		}
	case KeyDown, KeyRight:
		for step := 1; step <= count; step++ {
			index := (menu.Selected + step) % count
			if menu.Items[index].Enabled {
				menu.Selected = index
				break
			}
		}
	case KeyEnter, KeySpace:
		s.menuActivate(menu.Selected)
	case KeyEscape, KeyBackspace:
		s.menuBack()
	}
}

// menuHover 让高亮行跟随鼠标(只在可用项上)。
func (s *System) menuHover() {
	if s.Menu == nil {
		return
	}
	if index, ok := s.Menu.itemAt(s.Mouse.X, s.Mouse.Y); ok {
		if s.Menu.Items[index].Enabled {
			s.Menu.Selected = index
		}
	}
}

// ---- 改名输入 -----------------------------------------------------------------

// nameInputClamp 把名字限制在 12 个 Shift-JIS 字节内。
//
// 必须按编码后的字节数而不是字符数:一个汉字占 2 字节,若按 12 个字符
// 限制,最多会写出 24 字节,越过存档里名字字段的宽度。
func nameInputClamp(text string) string {
	out := ""
	for _, character := range text {
		candidate := out + string(character)
		if len(nls.Encode(candidate)) > 12 {
			break
		}
		out = candidate
	}
	return out
}

// nameInputText 把输入法文字追加到当前字段。
func (s *System) nameInputText(text string) {
	input := s.NameInput
	if input == nil {
		return
	}
	// 场景内文本框(0x61:01)若没有目标变量,只显示不接受输入。
	if input.InlineBox != nil && input.InlineBox.Target == nil {
		return
	}
	focus := input.Focus
	if focus > 1 {
		focus = 1
	}
	cleaned := strings.NewReplacer("\r", "", "\n", "").Replace(text)
	input.Values[focus] = nameInputClamp(input.Values[focus] + cleaned)
}

// nameInputKey 处理改名框按键。
func (s *System) nameInputKey(key Key) {
	input := s.NameInput
	if input == nil {
		return
	}
	inline := input.InlineBox != nil
	switch key {
	case KeyBackspace:
		focus := input.Focus
		if focus > 1 {
			focus = 1
		}
		runes := []rune(input.Values[focus])
		if len(runes) > 0 {
			input.Values[focus] = string(runes[:len(runes)-1])
		}
	case KeyUp, KeyDown:
		if !inline && input.Indices[1] > 0 && input.Indices[0] > 0 {
			focus := input.Focus
			if focus > 1 {
				focus = 1
			}
			input.Focus = 1 - focus
		}
	case KeyEnter:
		if inline {
			// 场景内输入框由脚本(0x61:02)在看到确认点击后读回,
			// 所以这里投递一次脚本可见的左键点击,而不是提交名字。
			s.Mouse.Flush()
			s.MouseClickForScript()
			return
		}
		s.NameInput = nil
		for field := 0; field < 2; field++ {
			value := strings.TrimSpace(input.Values[field])
			if input.Indices[field] > 0 && value != "" {
				s.SetName(input.Indices[field]-1, nls.Encode(value))
			}
		}
		s.SaveGlobalFlags()
	case KeyEscape:
		if !inline {
			s.NameInput = nil
		}
	}
}

// ---- 历史回想 -----------------------------------------------------------------

// backlogKey 处理回想页按键。
func (s *System) backlogKey(key Key) {
	switch key {
	case KeyPageUp, KeyUp:
		s.Wheel(true)
	case KeyPageDown, KeyDown:
		s.Wheel(false)
	case KeyEscape, KeyBackspace:
		s.BacklogView = nil
	case KeyEnter, KeySpace:
		s.backlogClick(false)
	}
}

// backlogClick 处理回想页点击:该页有语音就重播,否则关闭。
func (s *System) backlogClick(right bool) {
	if right {
		s.BacklogView = nil
		return
	}
	if s.BacklogView != nil {
		index := *s.BacklogView
		if index >= 0 && index < len(s.Backlog) && s.Backlog[index].Voice != nil {
			s.ReplayVoice(*s.Backlog[index].Voice)
			return
		}
	}
	s.BacklogView = nil
}

// menuBacklogLines 把一页消息缓冲拆成显示行:0xFE/0xFF/0x00 是控制字节,
// 0x0D 换行,其余按当前编码逐字符解码,并按显示宽度折行。
func menuBacklogLines(page []byte, width int) []string {
	lines := []string{""}
	at := 0
	for at < len(page) {
		switch page[at] {
		case 0xfe, 0xff, 0x00:
			at++
		case 0x0d:
			lines = append(lines, "")
			at++
		default:
			character, length := nls.CharAt(page[at:])
			if length < 1 {
				length = 1
			}
			last := len(lines) - 1
			if utf8.RuneCountInString(lines[last]) >= width {
				lines = append(lines, "")
				last++
			}
			lines[last] += string(character)
			at += length
		}
	}
	return lines
}

// ---- 绘制 ---------------------------------------------------------------------

// menuFill 把颜色按 alpha 混进 RGBA 帧(与 Rust fill 相同的整数公式)。
func menuFill(rgba []byte, x1, y1, x2, y2 int32, colour [3]byte, alpha uint32) {
	for y := max(y1, 0); y < min(y2, 480); y++ {
		for x := max(x1, 0); x < min(x2, 640); x++ {
			at := (int(y)*640 + int(x)) * 4
			for channel := 0; channel < 3; channel++ {
				under := uint32(rgba[at+channel])
				rgba[at+channel] = byte((uint32(colour[channel])*alpha + under*(255-alpha)) / 255)
			}
		}
	}
}

// menuText 用同一字模画菜单、回想和改名框。菜单文字合成到临时帧，
// 关闭菜单后可直接显示原有的 PDT。普通标签按参考实现限制面板宽度。
func (s *System) menuText(rgba []byte, x, baseline int32, label string, colour [3]byte, size int32) {
	pen := x
	for _, character := range label {
		if glyph := s.font.Glyph(character, size); glyph != nil {
			left := pen + int32(glyph.Left)
			top := baseline + int32(glyph.Top)
			for row := 0; row < glyph.Height; row++ {
				y := top + int32(row)
				if y < 0 || y >= 480 {
					continue
				}
				for col := 0; col < glyph.Width; col++ {
					x := left + int32(col)
					alpha := uint32(glyph.Coverage[row*glyph.Width+col])
					if alpha == 0 || x < 0 || x >= 640 {
						continue
					}
					at := (int(y)*640 + int(x)) * 4
					for channel, component := range colour {
						under := uint32(rgba[at+channel])
						rgba[at+channel] = byte((uint32(component)*alpha + under*(255-alpha)) / 255)
					}
				}
			}
		}
		if character < 0x80 {
			pen += size/2 + 1
		} else {
			pen += size
		}
		if size == menuTextSize && pen > x+menuPanelWidth-24 {
			break
		}
	}
}

// menuColourBytes 把 INI 的 int32 通道截到 0..255。
func menuColourBytes(colour [3]int32) [3]byte {
	var out [3]byte
	for index, value := range colour {
		out[index] = byte(clamp32(value, 0, 255))
	}
	return out
}

// drawOverlays 把回想页、菜单和改名框画到呈现帧上。

func (s *System) drawOverlays(rgba []byte) {
	if s.BacklogView != nil {
		menuFill(rgba, 0, 0, 640, 480, [3]byte{0, 0, 16}, 200)
		total := len(s.Backlog)
		index := *s.BacklogView
		if index >= 0 && index < total {
			page := s.Backlog[index]
			marker := ""
			if page.Voice != nil {
				marker = "  ♪"
			}
			header := fmt.Sprintf("BACKLOG  %d/%d%s", index+1, total, marker)
			s.menuText(rgba, 24, 36, header, [3]byte{160, 176, 255}, menuTextSize)
			baseline := int32(80)
			for _, line := range menuBacklogLines(page.Text, 36) {
				s.menuText(rgba, 40, baseline, line, [3]byte{255, 255, 255}, menuWideText)
				baseline += 28
				if baseline > 450 {
					break
				}
			}
		}
		s.menuText(rgba, 24, 468, "↑↓:page  click:voice  R:close", [3]byte{128, 128, 160}, menuTextSize)
		return
	}

	if s.Menu != nil {
		menu := s.Menu
		left, top, height := menu.geometry()
		menuFill(rgba, left, top, left+menuPanelWidth, top+height, [3]byte{16, 24, 48}, 220)
		menuFill(rgba, left, top, left+menuPanelWidth, top+menuRowHeight+4, [3]byte{48, 64, 112}, 255)
		s.menuText(rgba, left+10, top+menuRowHeight-4, menu.Title, [3]byte{255, 255, 255}, menuTextSize)
		for index, item := range menu.Items {
			rowTop := top + menuRowHeight + 6 + int32(index)*menuRowHeight
			if index == menu.Selected {
				menuFill(rgba, left+4, rowTop, left+menuPanelWidth-4, rowTop+menuRowHeight, [3]byte{96, 128, 208}, 200)
			}
			colour := [3]byte{255, 255, 255}
			if !item.Enabled {
				colour = [3]byte{128, 128, 128}
			}
			s.menuText(rgba, left+14, rowTop+menuRowHeight-5, item.Label, colour, menuTextSize)
		}
	}

	if s.NameInput != nil {
		input := s.NameInput
		if inline := input.InlineBox; inline != nil {
			if inline.Target == nil {
				return
			}
			background := menuColourBytes(inline.Background)
			foreground := menuColourBytes(inline.Foreground)
			menuFill(rgba, inline.Rect[0], inline.Rect[1], inline.Rect[2]+1, inline.Rect[3]+1, background, 255)
			caret := input.Values[0] + "_"
			s.menuText(rgba, inline.Rect[0]+2, inline.Rect[3]-4, caret, foreground, menuTextSize)
			return
		}
		rows := int32(0)
		for _, index := range input.Indices {
			if index > 0 {
				rows++
			}
		}
		if rows < 1 {
			rows = 1
		}
		height := rows*menuRowHeight*2 + menuRowHeight + 16
		left := (640 - menuPanelWidth) / 2
		top := (480 - height) / 2
		menuFill(rgba, left, top, left+menuPanelWidth, top+height, [3]byte{16, 24, 48}, 230)
		row := top + 8
		focus := input.Focus
		if focus > 1 {
			focus = 1
		}
		for field := 0; field < 2; field++ {
			if input.Indices[field] <= 0 {
				continue
			}
			s.menuText(rgba, left+12, row+menuRowHeight-5, input.Titles[field], [3]byte{200, 200, 255}, menuTextSize)
			row += menuRowHeight
			focused := field == focus
			box := [3]byte{40, 48, 80}
			if focused {
				box = [3]byte{64, 80, 140}
			}
			menuFill(rgba, left+12, row, left+menuPanelWidth-12, row+menuRowHeight, box, 255)
			value := input.Values[field]
			if focused {
				value += "_"
			}
			s.menuText(rgba, left+16, row+menuRowHeight-5, value, [3]byte{255, 255, 255}, menuTextSize)
			row += menuRowHeight
		}
		s.menuText(rgba, left+12, row+menuRowHeight-2, "Enter: OK", [3]byte{160, 160, 160}, menuTextSize)
	}
}
