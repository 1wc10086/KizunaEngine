package classic

import (
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// 初回版的灰色立绘已烘焙进 select。DVD 版的 bgselect 只有背景，
// 常态、选中态都由 vram03 提供。两版的原始按钮矩形相同。
type protagonistArt struct {
	idle, active [2]*format.Image
}

func (s *Session) chooseProtagonist(art string) {
	var sheet *format.Image
	if art == "bgselect" {
		sheet = s.art("vram03")
	} else {
		sheet = s.art("vram01")
	}
	if sheet == nil {
		return
	}
	var v protagonistArt
	for j := range 2 {
		y := 74 + j*190
		if art == "bgselect" {
			v.idle[j] = cut(sheet, 0, j*340, 574, 170, 33, y)
			v.active[j] = cut(sheet, 0, j*340+170, 574, 170, 33, y)
		} else {
			v.active[j] = cut(sheet, 0, 203+j*170, 574, 170, 33, y)
		}
		if v.active[j] == nil {
			return
		}
	}
	s.protagonists = &v
}
func (s *Session) protagonistItems() []core.TitleMenuItem {
	return []core.TitleMenuItem{button("choice:0", "", 33, 74, 574, 170), button("choice:1", "", 33, 264, 574, 170)}
}
func (s *Session) drawProtagonists(items []core.TitleMenuItem) {
	for j, r := range items {
		im := s.protagonists.idle[j]
		if s.focus == r.Key {
			im = s.protagonists.active[j]
		}
		s.stamp(im, int(r.X), int(r.Y), 256)
	}
}
