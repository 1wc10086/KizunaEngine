package session

import (
	"fmt"
	"image"
	"strings"
	"time"
)

const camoMapProgram = 2

// Start.exe's destination table at 0x66ef70 gives the room sprite and
// up to four anchors. Script vars 40–44 choose the room, while prog_result
// returns the occupant's index independently of the room.
type mapDestination struct {
	name string
	anchors []image.Point
}

var camoMapPlaces = []mapDestination{
	{"居間", []image.Point{{631, 214}, {698, 172}}},
	{"俺の部屋", []image.Point{{965, 129}, {1032, 87}, {1032, 167}}},
	{"ゆか", []image.Point{{774, 501}, {774, 426}, {848, 426}}},
	{"彩葉の部屋", []image.Point{{577, 33}}},
	{"碧衣の家", []image.Point{{71, 558}, {71, 483}, {71, 633}}},
	{"透子の部屋", []image.Point{{478, 113}}},
	{"瑠奈の部屋", []image.Point{{808, 33}}},
	{"厨房", []image.Point{{312, 366}, {245, 408}}},
	{"蔵", []image.Point{{370, 119}}},
	{"店", []image.Point{{396, 498}, {322, 498}, {470, 498}}},
	{"外", []image.Point{{134, 266}, {208, 266}, {134, 341}}},
	{"浴場", []image.Point{{205, 41}, {205, 122}, {134, 86}}},
	{"廊下", []image.Point{{618, 307}, {618, 387}, {544, 307}}},
}

var camoMapPeople = [...]string{"彩葉", "琉奈", "碧衣", "透子", "ハーレム"}

func (s *Session) camoMapPosition(person int) (image.Point, bool) {
	places := s.camoDestinations()
	vars := s.machine.Variables()
	place := int(vars.Get(s.markerVariable(person)))
	if place < 0 || place >= len(places) {
		return image.Point{}, false
	}
	anchors := places[place].anchors
	slot := 0
	for other := 0; other < person; other++ {
		if vars.Get(s.markerVariable(other)) == int32(place) {
			slot++
		}
	}
	if len(anchors) == 0 || (s.summer || s.mapStyle != nil) && slot >= len(anchors) {
		return image.Point{}, false
	}
	at := anchors[slot%len(anchors)]
	at.X += slot/len(anchors)*66
	return at, true
}

func (s *Session) camoMapButtons() []vrmButton {
	if background, names, stem := s.legacyPickerArt(); background != "" {
		buttons := make([]vrmButton, len(names))
		for i, name := range names {
			buttons[i] = camoHot(fmt.Sprintf("map:%d", i), name, stem+name, "ターゲット", "クリック", true)
			if strings.HasSuffix(background, "バイト板.bmp") {
				buttons[i].mask = buttons[i].base
			}
		}
		return buttons
	}
	idle, menu := "map何もしない", "mapメニュー"
	if s.mapStyle == &teachersMap {
		idle = "mapボタン何もしない"
	}
	if s.mapStyle == &teachersMap || s.mapStyle == &littleSisterMap {
		menu = "mapボタンメニュー"
	}
	cursor, click, token := "cursor", "click", "mapコマ"
	switch s.mapStyle {
	case &officeMap:
		idle, token = "マップ欠勤", "マップコマ"
		cursor, click = "カーソル", "クリック"
	case &milkMap:
		menu = "mapメニュ－"
	case &innMap:
		cursor, click = "カーソル", "クリック"
	case &nieceMap:
		idle, menu, token = "ボタン選ばない", "ボタンメニュー", "コマ"
		cursor, click = "カーソル", "クリック"
	case &clinicMap:
		// The hover animation has no AP bounds. The pressed sprite is
		// the original hit target and shares its canvas position.
		cursor = "click"
	}
	buttons := []vrmButton{
		camoHot(fmt.Sprintf("map:%d", len(s.camoMapCast())), "何もしない", idle, cursor, click, true),
		camoHot("map-menu", "メニュー", menu, cursor, click, true),
	}
	if s.mapStyle == &officeMap {
		// 此版的系统菜单由右键打开，底图只有「欠勤」。
		buttons = buttons[:1]
	}
	for i, name := range s.camoMapCast() {
		if at, ok := s.camoMapPosition(i); ok {
			pressed := token + name + "click.alp"
			if s.mapStyle == &nieceMap || s.mapStyle == &officeMap {
				pressed = token + name + "クリック.alp"
			} else if s.mapStyle == &siblingsMap {
				pressed = ""
			}
			buttons = append(buttons, vrmButton{
				key: fmt.Sprintf("map:%d", i), label: name, enabled: true,
				click: pressed, drawAt: true,
				rect: s.markerBounds(name, at),
			})
		}
	}
	return buttons
}

func (s *Session) drawCamoMap(now time.Time) {
	if background, _, _ := s.legacyPickerArt(); background != "" {
		s.vrmSprite(background)
		return
	}
	places := s.camoDestinations()
	if s.mapStyle == &nieceMap {
		s.drawRoomList(now)
		return
	}
	prefix, token, hover := "map", "mapコマ", "cursor.anm"
	if s.mapStyle == &officeMap {
		prefix, token, hover = "マップ場所", "マップコマ", "カーソル.anm"
		s.vrmSprite("マップ画面.bmp")
	} else {
		s.vrmSprite("mapベース.bmp")
	}
	key := "mapキーノーマル.alp"
	if _, group := s.camoMapPosition(len(s.camoMapCast())-1); group {
		key = "mapキーみんな.alp"
	}
	if s.mapStyle != &officeMap && s.mapStyle != &milkMap {
		s.vrmSprite(key)
	}
	for i := range s.camoMapCast() {
		button := fmt.Sprintf("map:%d", i)
		place := int(s.machine.Variables().Get(s.markerVariable(i)))
		if s.menuHover == button && place >= 0 && place < len(places) {
			suffix := "cursor"
			if s.vrmPressed == button {
				suffix = "click"
			}
			if s.mapStyle == &innMap || s.mapStyle == &officeMap {
				suffix = "カーソル"
				if s.vrmPressed == button {
					suffix = "クリック"
				}
			}
			s.vrmSprite(prefix + places[place].name + suffix + ".alp")
			if s.mapStyle == &milkMap {
				s.vrmSprite(prefix + places[place].name + "name.alp")
			}
			break
		}
	}
	for i, name := range s.camoMapCast() {
		if at, ok := s.camoMapPosition(i); ok {
			if s.mapStyle != &siblingsMap && s.vrmPressed == fmt.Sprintf("map:%d", i) {
				continue
			}
			suffix := ".anm"
			if s.menuHover == fmt.Sprintf("map:%d", i) {
				suffix = hover
			}
			s.drawAnimated(s.frame, s.res.load("vrm:"+token+name+suffix), s.messageStarted, now, at.X, at.Y, 0, nil)
		}
	}
}

// This release lists locations in rows. Several actors can share one
// location, but only the hovered actor owns the portrait on the right.
func (s *Session) drawRoomList(now time.Time) {
	s.vrmSprite("マップ画面.bmp")
	var occupied [8]bool
	for i, name := range nieceMap.people {
		at, ok := s.camoMapPosition(i)
		if !ok {
			continue
		}
		room := s.machine.Variables().Get(nieceMap.first + int32(i))
		stem := nieceMap.places[room].name
		if !occupied[room] {
			s.vrmSprite(stem+"選択可能.alp")
			occupied[room] = true
		}
		key, suffix := fmt.Sprintf("map:%d", i), ".anm"
		if s.menuHover == key {
			suffix = "カーソル.anm"
			s.vrmSprite("マップ"+name+".alp")
			if s.vrmPressed == key {
				s.vrmSprite(stem+"クリック.alp")
				s.vrmSprite("マップ"+name+"クリック顔.alp")
				continue
			}
			s.vrmSprite(stem+"カーソル.alp")
			if i < 4 {
				s.drawAnimated(s.frame, s.res.load("vrm:マップ"+name+"めぱち.anm"), s.messageStarted, now, 0, 0, 0, nil)
			}
		}
		s.drawAnimated(s.frame, s.res.load("vrm:コマ"+name+suffix), s.messageStarted, now, at.X, at.Y, 0, nil)
	}
}

// 同一个地图指令也用于整屏选项。图层和命中区域必须一起切换，
// 否则背景里的选项可见，却只能点到另一款作品的房间坐标。
func (s *Session) legacyPickerArt() (string, []string, string) {
	if s.vfs != nil && s.vfs.HasEntry("vrm.arc", "キャラ選野宿ターゲット.alp") {
		return "キャラ選択.bmp", []string{"優", "柚子葉", "皐月", "みゆき", "野宿"}, "キャラ選"
	}
	if s.vfs != nil && s.vfs.HasEntry("vrm.arc", "朝バイト板.bmp") {
		// マップ処理.scr 的三次调用共用变量，返回地址区分班次。
		shift := "朝"
		if s.pc() >= 1388 {
			shift = "夜"
		} else if s.pc() >= 697 {
			shift = "昼"
		}
		return shift+"バイト板.bmp", []string{"上", "下"}, shift+"選択ボタン"
	}
	return "", nil, ""
}

// いじらレンタル 的下一条指令是 jump(var3)。事件编号由路线和该路线
// 的进度共同决定，直接写 prog_result 会重新进入上次调用的脚本。
func (s *Session) selectLegacyEvent(index int) error {
	prefix := "G010"
	vars := s.machine.Variables()
	if index < 4 {
		stage := vars.Get(24+int32(index))
		if stage < 0 || stage > 4 {
			return fmt.Errorf("kaguya: invalid map stage %d for route %d", stage, index)
		}
		prefix = fmt.Sprintf("%c%02d0", 'B'+index, stage)
	}
	for id, file := range s.params.PatternFiles {
		if strings.HasPrefix(file, prefix+"　") && strings.HasSuffix(file, ".scr") {
			vars.Set(3, int32(id))
			return nil
		}
	}
	return fmt.Errorf("kaguya: missing map event %s", prefix)
}
