package session

import "image"

// Win32 对话框按内容大小居中，设置页则以整张 1280×720 设计稿为基准。
// 只变换桌面控件，原生 ALP 素材已经带有相应分辨率的坐标。
func (s *Session) desktopSize() image.Point {
	if s.shortTitle { return image.Pt(800,600) }
	if s.params != nil && s.params.Width == 1024 {
		return image.Pt(1024, 600)
	}
	return image.Pt(1280, 720)
}

func (s *Session) dialogOffset() image.Point {
	if !s.desktopDialogs() && !(s.earlyTitle && s.screen == menuName) {
		return image.Point{}
	}
	return s.desktopSize().Sub(image.Pt(1280, 720)).Div(2)
}

func (s *Session) settingsPoint(x, y int) image.Point {
	size := s.desktopSize()
	return image.Pt((x*size.X+640)/1280, (y*size.Y+360)/720)
}

func (s *Session) settingsRect(r image.Rectangle) image.Rectangle {
	return image.Rectangle{Min: s.settingsPoint(r.Min.X, r.Min.Y), Max: s.settingsPoint(r.Max.X, r.Max.Y)}
}

func (s *Session) settingsText(label string, x, y, size int, color uint32) {
	p := s.settingsPoint(x, y)
	s.vrmText(label, p.X, p.Y, max(12, size*s.desktopSize().Y/720), color)
}

func (s *Session) desktopButtons(buttons []vrmButton) []vrmButton {
	if !s.desktopDialogs() && !(s.earlyTitle && s.screen == menuName) {
		return buttons
	}
	switch {
	case s.vrmConfirm != "", (s.screen == menuSave || s.screen == menuLoad) && s.slotMenu.confirm,
		s.screen == menuStartupName || s.screen == menuName:
		d := s.dialogOffset()
		for i := range buttons {
			buttons[i].rect = buttons[i].rect.Add(d)
		}
	case s.screen == menuSettings:
		for i := range buttons {
			buttons[i].rect = s.settingsRect(buttons[i].rect)
		}
	}
	return buttons
}

// 滑块的点击、拖动与松手都沿用原来 200 像素的值域，换算只发生在输入边界。
func (s *Session) settingsInputX(x int32) int32 {
	if s.desktopDialogs() && s.screen == menuSettings {
		w := s.desktopSize().X
		return int32((int(x)*1280 + w/2) / w)
	}
	return x
}
