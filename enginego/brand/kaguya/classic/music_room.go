package classic

import (
	"fmt"
	"image"
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

type musicButton struct {
	normal, over, press, playing, activeOver *format.Image
}
type musicRoom struct {
	items   []core.TitleMenuItem
	buttons []musicButton
}

// AP-2 按钮的偏移已经是屏幕坐标，旧 AP 和 BMP 的坐标则来自程序表。
// 原底图常已印有歌名，此时普通状态留空，避免再叠一层文件名和文字。
func (s *Session) newMusicRoom() *musicRoom {
	if s.book == nil || len(s.book.music) == 0 || s.panel.background == nil {
		return nil
	}
	a := &musicRoom{}
	cg := s.book.cg
	var sheet *format.Image
	switch cg {
	case 0x49c158:
		sheet = s.art("vram02")
	case 0x42da48:
		sheet = s.art("vram03")
	case 0x46c0a0, 0x4a8790, 0x4a9618, 0x4a43b8, 0x49aa80:
		sheet = s.art("vram01")
	}
	add := func(key string, m musicRow, b musicButton) bool {
		im := b.over
		if im == nil {
			im = b.normal
		}
		if im == nil {
			return false
		}
		if m.w == 0 {
			m.w, m.h = im.Width, im.Height
		}
		if m.x < 0 || m.y < 0 || m.w <= 0 || m.h <= 0 || m.x > s.info.Width-m.w || m.y > s.info.Height-m.h {
			return false
		}
		a.items = append(a.items, button(key, "", m.x, m.y, m.w, m.h))
		a.buttons = append(a.buttons, b)
		return true
	}
	art := s.slotArt
	for i, m := range s.book.music {
		var b musicButton
		switch cg {
		case 0x4e65f8, 0x4d7b50:
			stem := fmt.Sprintf("音楽%02d", i+1)
			b.over, b.press, b.playing = art(stem+"重なり"), art(stem+"クリック"), art(stem+"決定")
			if cg == 0x4e65f8 {
				b.activeOver = art(stem + "決定重なり")
			}
		case 0x49ed18:
			stem := fmt.Sprintf("音楽室%02d", i+1)
			b.over, b.press, b.playing = art(stem+"カーソル"), art(stem+"クリック"), art(stem+"再生中")
		case 0x4cc410:
			stem := fmt.Sprintf("音画%c", 'a'+i)
			b.over, b.press, b.playing = art(stem+"1"), art(stem+"2"), art(stem+"3")
		case 0x4fd300:
			stem := fmt.Sprintf("mus%02d", i+1)
			b.normal, b.over, b.playing = art(stem), art(stem+"on"), art("mus_onp")
		case 0x51a3e0:
			b.over, b.playing = art(fmt.Sprintf("mus%02don", i)), art("musmk")
		case adv03Table:
			b.normal, b.over = art(m.file+"off"), art(m.file+"on")
		case 0x46c0a0:
			b.over = cut(sheet, 0, 479, 179, 23, 0, 0)
		case 0x4a43b8:
			b.over = cut(sheet, 360, 522, 373, 40, -41, 0)
			b.playing = cut(sheet, 0, 573, 330, 30, 0, 0)
		default:
			r := m.tiles[0]
			b.normal = cut(sheet, r[0], r[1], r[2], r[3], 0, 0)
			if b.normal == nil {
				return nil
			}
			if m.tiles[0] != m.tiles[1] {
				r = m.tiles[1]
				b.over = cut(sheet, r[0], r[1], r[2], r[3], 0, 0)
			} else if cg == 0x49c158 {
				b.over = cut(sheet, 0, 240, 267, 22, 0, 0)
			} else {
				b.over = cut(sheet, 300, 166, 267, 22, 0, 0)
			}
			if m.w == 0 {
				m.w, m.h = b.normal.Width, b.normal.Height
			}
		}
		if b.over == nil {
			return nil
		}
		if s.vfs != nil && cg != 0x4fd300 && cg != 0x51a3e0 {
			m.x, m.y = b.over.OffsetX, b.over.OffsetY
		}
		if !add(fmt.Sprintf("track:%d", i), m, b) {
			return nil
		}
	}
	var ok bool
	pair := func(key string, x, y int, normal, over string) bool {
		return add(key, musicRow{x: x, y: y}, musicButton{normal: art(normal), over: art(over)})
	}
	tile := func(key string, x, y, l, t, w, h, dx, dy int) bool {
		return add(key, musicRow{x: x, y: y}, musicButton{normal: cut(sheet, l, t, w, h, 0, 0), over: cut(sheet, l+dx, t+dy, w, h, 0, 0)})
	}
	switch cg {
	case 0x4e65f8, 0x4d7b50, 0x49ed18, 0x4cc410:
		keys := map[uint32][2]string{0x4e65f8: {"ボタン戻る重", "ボタン戻るクリック"}, 0x4d7b50: {"戻る重なり", "戻るクリック"}, 0x49ed18: {"ボタン戻るon1", "ボタン戻るon2"}, 0x4cc410: {"戻1", "戻2"}}[cg]
		im := art(keys[0])
		if im == nil {
			return nil
		}
		ok = add("back", musicRow{x: im.OffsetX, y: im.OffsetY}, musicButton{over: im, press: art(keys[1])})
	case 0x4fd300:
		ok = pair("back", 575, 444, "", "cg_rtn_on")
	case 0x51a3e0:
		ok = pair("back", 399, 379, "", "mus戻on")
	case adv03Table:
		ok = pair("back", 211, 416, "sbac_off", "sbac_on") && pair("stop", 378, 34, "stop_off", "stop_on")
	case 0x49c158, 0x4a8790:
		x, y := 0, 262
		if cg == 0x4a8790 {
			x, y = 300, 188
		}
		ok = tile("back", 582, 438, 423, 0, 47, 31, 47, 0) && tile("stop", 274, 418, x, y, 89, 14, 89, 0)
	case 0x4a9618:
		ok = tile("back", 580, 439, 364, 0, 50, 33, 50, 0) && tile("stop", 258, 398, 364, 120, 127, 34, 127, 0)
	case 0x49aa80:
		ok = tile("back", 546, 411, 524, 0, 87, 47, 0, 47) && tile("stop", 220, 419, 324, 140, 200, 39, 0, 39)
	case 0x4a43b8:
		ok = tile("back", 702, 548, 500, 60, 90, 44, 90, 0) && tile("stop", 602, 550, 682, 60, 88, 44, 0, 44)
	case 0x42da48:
		ok = tile("back", 547, 411, 494, 94, 87, 47, 0, 47) && tile("stop", 54, 409, 340, 137, 77, 27, 77, 0)
	case 0x46c0a0:
		ok = tile("back", 569, 421, 448, 0, 64, 49, 64, 0) && tile("stop", 43, 411, 280, 450, 79, 32, 79, 0)
	}
	if !ok {
		return nil
	}
	return a
}

func (s *Session) drawMusic() {
	s.panelBase()
	a := s.panel.music
	// 光标有时比按钮宽，先铺完全部普通态，避免相邻按钮截断光标。
	for i, r := range a.items {
		s.stamp(a.buttons[i].normal, int(r.X), int(r.Y), 256)
	}
	for i, r := range a.items {
		b := a.buttons[i]
		x, y := int(r.X), int(r.Y)
		active := i == s.panel.selected
		if active {
			im := b.playing
			if im == nil {
				im = b.over
			}
			if im != nil {
				s.stamp(im, x, y, 256)
			}
		}
		if (active || r.Key == s.focus) && b.playing == nil && b.over == nil {
			s.frame.FillRect(x,y+int(r.Height)-2,int(r.Width),2,0xfff6c956)
		}
		if r.Key != s.focus {
			continue
		}
		im := b.over
		if active && b.activeOver != nil {
			im = b.activeOver
		}
		if s.down && b.press != nil {
			im = b.press
		}
		if im != nil {
			if s.book != nil && s.book.cg == 0x4a43b8 && i < len(s.book.music) {
				x += im.OffsetX
			}
			s.stamp(im, x, y, 256)
		}
	}
}

func (s *Session) panelPart(name string) *format.Image {
	if frames := s.partFrames(name, 0, 0); len(frames) > 0 {
		return frames[0]
	}
	return s.dungeonImage("parts", name)
}

// A PARTS playlist can be used when every installed track has a corresponding
// positioned tile. Refuse incomplete layouts so a missing title cannot produce
// a silent choice or place controls on top of one another.
func (s *Session) partsMusicRoom() *musicRoom {
	if s.linkAlbum != nil { return s.link3MusicRoom() }
	if len(s.panel.labels) == 0 {
		return nil
	}
	id := s.roomEdition()
	tracks := roomTracks[id]
	if len(tracks) == 0 { tracks = s.panel.labels }
	if arc := s.arcs["bgm"]; arc != nil {
		for _, name := range tracks {
			if !arc.Has(name) { return nil }
		}
	}
	if id != "" && id != "09" && id != "12" && id != "15" && id != "18" {
		return s.printedMusicRoom(id, tracks)
	}
	bg := s.panelPart("mode_music")
	if bg == nil || bg.Width != s.info.Width || bg.Height != s.info.Height {
		return nil
	}
	a := &musicRoom{}
	var hitboxes []image.Rectangle
	bounds := image.Rect(0, 0, bg.Width, bg.Height)
	add := func(key string, frames []*format.Image) bool {
		if len(frames) == 0 {
			return false
		}
		base := frames[0]
		r := image.Rect(base.OffsetX, base.OffsetY, base.OffsetX+base.Width, base.OffsetY+base.Height)
		if r.Empty() || !r.In(bounds) {
			return false
		}
		for _, box := range hitboxes {
			if r.Overlaps(box) {
				return false
			}
		}
		hitboxes = append(hitboxes, r)
		b := musicButton{normal: base}
		if len(frames) > 1 {
			b.over = frames[1]
		}
		if len(frames) > 2 {
			b.playing = frames[2]
		}
		a.items = append(a.items, button(key, "", r.Min.X, r.Min.Y, r.Dx(), r.Dy()))
		a.buttons = append(a.buttons, b)
		return true
	}
	for i := range tracks {
		frames := s.partFrames(fmt.Sprintf("mode_music_title_%02d", i+1), 0, 0)
		if id == "09" {
			for _, frame := range frames {
				frame.OffsetX, frame.OffsetY = 70+230*(i/10), 125+30*(i%10)
			}
		}
		if !add(fmt.Sprintf("track:%d", i), frames) {
			return nil
		}
	}
	if !add("stop", s.partFrames("mode_music_stop", 330, 455)) {
		return nil
	}
	back := s.partFrames("menu_back", 0, 0)
	for _, frame := range back {
		frame.OffsetX, frame.OffsetY = bg.Width-frame.Width-16, bg.Height-frame.Height-16
	}
	if !add("back", back) {
		return nil
	}
	s.panel.background, s.panel.labels = bg, tracks
	return a
}

// 早期 WFL 把曲名烘焙进背景，只有选择框和播放标记是独立图层。
// 图层通常比热区窄，同一张图可以复用到整列，不能把它的宽度当作可点击宽度。
func (s *Session) printedMusicRoom(id string, tracks []string) *musicRoom {
	var bg *format.Image
	var back, stop musicButton
	var bx, by, sx, sy int
	var x,y,dx,dy,w,h,rows int
	stem, backName := "mode_music", "menu_back"
	switch id {
	case "02","20":
		bg = s.panel.background
		v := s.art("vram01")
		back = legacyBack(id,v)
		if id=="02" {
			x,y,dx,dy,w,h,rows = 54,122,392,30,330,25,11
			bx,by,sx,sy = 710,542,602,545
			stop = musicButton{normal:cut(v,524,167,88,44,0,0),over:cut(v,524,211,88,44,0,0)}
		} else {
			x,y,dx,dy,w,h,rows = 54,116,392,30,330,30,13
			bx,by,sx,sy = 702,548,602,550
			stop = musicButton{normal:cut(v,682,60,88,44,0,0),over:cut(v,682,104,88,44,0,0)}
		}
	case "04":
		x,y,dx,dy,w,h,rows = 40,10,365,31,354,29,17
		bx,by,sx,sy = 711,546,600,546
	case "06":
		x,y,dx,dy,w,h,rows = 41,108,366,41,350,25,10
		bx,by,sx,sy = 711,546,600,546
	case "07":
		x,y,dx,dy,w,h,rows = 108,91,0,22,550,22,17
		bx,by,sx,sy = 723,543,330,494
	case "10":
		bg = s.panelPart("mode_music_01")
		x,y,dx,dy,w,h,rows = 60,91,370,22,310,22,15
		bx,by,sx,sy = 723,543,330,494
	case "14":
		stem,backName = "gallery_sound","back_button"
		bg = s.panelPart("gallery_sound_1")
		x,y,dx,dy,w,h,rows = 20,57,401,24,362,24,17
		bx,by,sx,sy = 683,548,5,5
	case "16":
		stem = "gallery_sound"
		x,y,dx,dy,w,h,rows = 20,140,401,30,361,26,10
		bx,by,sx,sy = 683,552,15,536
	default:
		return nil
	}
	if bg==nil { bg=s.panelPart(stem) }
	if bg==nil || bg.Width!=s.info.Width || bg.Height!=s.info.Height { return nil }
	pair := func(name string) musicButton {
		f:=s.partFrames(name,0,0)
		var b musicButton
		if len(f)>0 { b.normal=f[0] }
		if len(f)>1 { b.over=f[1] }
		return b
	}
	if back.normal==nil { back=pair(backName) }
	if stop.normal==nil { stop=pair(stem+"_stop") }
	if back.normal==nil || stop.normal==nil { return nil }
	a:=&musicRoom{}
	sel, play := pair(stem+"_sel"), pair(stem+"_play")
	for i:=range tracks {
		left,top:=x+dx*(i/rows),y+dy*(i%rows)
		if id=="06" { top=[]int{108,150,191,232,273,313,355,395,437,477}[i%rows] }
		if left+w>bg.Width || top+h>bg.Height { return nil }
		a.items=append(a.items,button(fmt.Sprintf("track:%d",i),"",left,top,w,h))
		a.buttons=append(a.buttons,musicButton{over:sel.normal,playing:play.normal})
	}
	a.items=append(a.items,button("stop","",sx,sy,stop.normal.Width,stop.normal.Height),
		button("back","",bx,by,back.normal.Width,back.normal.Height))
	a.buttons=append(a.buttons,stop,back)
	s.panel.background,s.panel.labels=bg,tracks
	return a
}

func legacyBack(id string, v *format.Image) musicButton {
	switch id {
	case "02":
		return musicButton{normal:cut(v,524,0,80,44,0,0),over:cut(v,604,0,80,44,0,0)}
	case "20":
		return musicButton{normal:cut(v,500,60,87,42,0,0),over:cut(v,587,60,87,42,0,0)}
	}
	return musicButton{}
}
