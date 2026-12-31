package classic

import "kizuna/enginego/core"

// 播放器的菜单键发送 VK_ESCAPE。光盘程序的菜单属于窗口而非游戏画布，
// 不在标题、对白和回想图上补画按钮，也不留下看不见的点击区域。
func (s *Session) systemMenuAvailable() bool {
	return s.step == core.StepAwaitTitle || s.step == core.StepAwaitInput || s.step == core.StepFinished
}

func (s *Session) PressKey(code uint32) (core.Step, error) {
	if s.railway2Active() && s.railway2Key(code) {
		return s.step, nil
	}
	// 原版模态窗口（窃盗/職員室/角色信息/结局 CG）吞掉键盘输入，ESC 仅按原版返回规则处理。
	if s.campusModalActive() && s.panel.page == "" {
		return s.campusWindowKey(code)
	}
	switch code {
	case 27:
		s.menuDrag = menuGesture{}
		switch {
		case s.panel.page == "extras" || s.panel.page == "backlog":
			s.openPanel("")
		case s.panel.page == "settings" && s.panel.deleteConfirm != "":
			// ESC 在删除确认框上对应原版 MessageBox 的取消（IDNO），不能顺带关掉属性页。
			_ = s.panelAction("delete:cancel")
			return s.step, nil
		case s.panel.page != "":
			page := s.panel.page
			st, err := s.SelectTitleItem("back")
			// 没有 back 项的面板兜底关闭，避免 ESC 卡在死页。
			if s.panel.page == page {
				return s.ClosePanel()
			}
			return st, err
		case s.world != nil && s.world.stationOpen:
			s.railwayFaces(-1)
		case s.town != nil && s.town.place >= 0:
			s.setClinicPlace(-1)
		case s.parent != nil:
			held := s.gameHeld
			s.endReplay()
			s.discardGameUp = held
		case s.camera.active || s.clinic.active || s.train != nil && !s.train.response:
			return s.Pointer(4, -1, -1)
		case s.systemMenuAvailable():
			return s.SelectTitleItem("menu")
		}
	case 0x25, 0x26, 0x27, 0x28: // VK_LEFT/UP/RIGHT/DOWN：在当前菜单项间移动焦点，不弹历史
		var keys []string
		for _, it := range s.TitleMenu() {
			if it.Enabled {
				keys = append(keys, it.Key)
			}
		}
		if len(keys) == 0 {
			return s.step, nil
		}
		dir := 1
		if code == 0x25 || code == 0x26 {
			dir = -1
		}
		cur := -1
		for i, k := range keys {
			if k == s.focus {
				cur = i
				break
			}
		}
		next := (cur + dir) % len(keys)
		if next < 0 {
			next += len(keys)
		}
		if s.focus != keys[next] || s.down {
			s.focus, s.down = keys[next], false
			s.dirty = true
		}
	case 13:
		if (s.panel.page != "" || s.step == core.StepAwaitChoice || s.step == core.StepAwaitTitle) && s.focus != "" {
			return s.SelectTitleItem(s.focus)
		}
		if s.step == core.StepAwaitInput && s.panel.page == "" {
			return s.advanceFromInput()
		}
	case 32:
		if s.step == core.StepAwaitInput && s.panel.page == "" {
			return s.advanceFromInput()
		}
	}
	return s.step, nil
}

type menuGesture struct {
	active bool
	x, y   int32
	step   core.Step
	pc     int
}

// 全屏没有侧边栏时，从画面上沿向下拖动也能使用窗口菜单。
// 必须在同一页松手才执行，避免拖动经过新弹出的设置滑块时修改音量。
func (s *Session) menuGesture(op uint32, x, y int32) bool {
	g := &s.menuDrag
	switch op {
	case 1:
		*g = menuGesture{}
		if (s.panel.page == "" || s.panel.page == "extras") && s.systemMenuAvailable() && x >= 0 && y >= 0 && int(y) < s.info.Height/8 {
			*g = menuGesture{true, x, y, s.step, s.pc}
		}
	case 2:
		if !g.active {
			return false
		}
		g.active = false
		if s.step != g.step || s.pc != g.pc || (s.panel.page != "" && s.panel.page != "extras") {
			return false
		}
		dy, dx := int64(y)-int64(g.y), int64(x)-int64(g.x)
		return dy >= int64(s.info.Height/6) && dx >= -dy && dx <= dy
	case 3, 4, 7:
		g.active = false
	}
	return false
}
