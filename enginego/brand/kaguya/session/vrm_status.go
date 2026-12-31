package session

import (
	"fmt"
	"image"
)

func (s *Session) originalStatusButtons() []vrmButton {
	if s.edition != noPicker {
		return s.editionStatusButtons()
	}
	return []vrmButton{vrmStates("back", "戻る", "ステータス画面_戻るボタン_", "on", "target", "click", "", true)}
}

type statusDigits struct {
	variable            int32
	right, middle, left image.Point
	weight              bool
}

// The original digit origins are stored in Start.exe at 0x609188, in
// right-to-left order. The stock backdrop includes the decimal point and units.
var originalStatusDigits = [...]statusDigits{
	{58, image.Pt(304, 363), image.Pt(263, 363), image.Pt(241, 378), true},
	{62, image.Pt(297, 483), image.Pt(265, 483), image.Pt(238, 483), false},
	{63, image.Pt(297, 613), image.Pt(265, 613), image.Pt(238, 613), false},
	{64, image.Pt(545, 363), image.Pt(504, 363), image.Pt(482, 378), true},
	{68, image.Pt(538, 483), image.Pt(506, 483), image.Pt(479, 483), false},
	{69, image.Pt(538, 613), image.Pt(506, 613), image.Pt(479, 613), false},
	{70, image.Pt(784, 363), image.Pt(743, 363), image.Pt(721, 378), true},
	{74, image.Pt(778, 483), image.Pt(746, 483), image.Pt(719, 483), false},
	{75, image.Pt(778, 613), image.Pt(746, 613), image.Pt(719, 613), false},
	{77, image.Pt(1017, 483), image.Pt(985, 483), image.Pt(958, 483), false},
}

func (s *Session) drawOriginalStatus() {
	if s.machine == nil {
		return
	}
	if s.edition != noPicker {
		s.drawEditionStatus()
		return
	}
	vars := s.machine.Variables()
	kayokoAvailable := vars.Get(76) != 0
	base := "ステータス画面_ベース_未開放.bmp"
	if kayokoAvailable {
		base = "ステータス画面_ベース.bmp"
	}
	s.vrmSprite(base)
	digit := func(value int32, at image.Point) {
		s.vrmAt(fmt.Sprintf("ステータス_数字%d.alp", value), at.X, at.Y)
	}
	for _, field := range originalStatusDigits {
		if field.variable == 77 && !kayokoAvailable {
			continue
		}
		value := vars.Get(field.variable)
		if field.weight {
			magnitude := min(99, max(-99, value))
			if magnitude < 0 {
				s.vrmAt("ステータス_数字－.alp", field.left.X, field.left.Y)
				magnitude = -magnitude
			}
			digit(magnitude%10, field.right)
			digit(magnitude/10, field.middle)
			continue
		}
		value = min(100, max(0, value))
		digit(value%10, field.right)
		if value >= 10 {
			digit(value/10%10, field.middle)
		}
		if value == 100 {
			digit(1, field.left)
		}
	}
}
