package gamesys

import (
	"fmt"
	"image"
	"strings"
)

// 旧版的页签按 eventfg.tbl 的顺序排列，文件名却按读音命名。
// 不能用目录排序推断角色，否则选中 A 会打开 B 的缩略图。
func (s *Session) legacyGroup(i int) string {
	var names []string
	sep := "_"
	switch s.progress.product {
	case "old-kiriya":
		names = []string{"nad","aix","kur","smr","sum","bot","aya","ryo","lyu","oth"}
	case "old-splash":
		names = []string{"nanami","minamo","rin","oth"}
	case "old-quartet":
		names, sep = []string{"sakura","ui","ayano","momoka","oth"}, " "
	}
	if i < 0 || i >= len(names) {
		return ""
	}
	return sep + names[i]
}

func (s *Session) legacyMenuBack(names ...string) {
	name := s.firstArt(append(names, "system/menu_back", "save_load/menu_back")...)
	c := s.menuButton("close", name)
	if isLegacyBoard(s.progress.product) && c.bounds.Min == (image.Point{}) {
		x,y := s.info.Width-c.bounds.Dx()-10, s.info.Height-c.bounds.Dy()-6
		c.frames = positioned(c.frames, x, y)
		c.bounds = c.bounds.Add(image.Pt(x, y))
	}
}

func (s *Session) legacyThumbnail(name string) string {
	a := s.archives["parts"]
	for _, dir := range []string{"sum/", "cg_event/", ""} {
		if a.Has(dir+name+".prs") {
			return dir+name
		}
	}
	return "sum/"+name
}

func (s *Session) legacyTrack(track string, index int) (int, string) {
	n := musicTrackNumber(s.progress.product, strings.TrimPrefix(strings.TrimPrefix(track, "bgm"), "m"))
	if n == 0 {
		n = index+1
	}
	if s.progress.product == "old-splash" {
		return n, fmt.Sprintf("music/mode_music_title_%02d", n)
	}
	return n, fmt.Sprintf("music/menu_sound_m%02d", n)
}
