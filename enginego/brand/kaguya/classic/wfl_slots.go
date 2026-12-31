package classic

import (
	"fmt"
	"strconv"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

func (s *Session) roomEdition() string {
	if s.rpgNative != nil {
		if s.rpgNative.dc2 {
			return "14"
		}
		return "04"
	}
	if s.hasParts("title_start_s") { return "07" }
	if s.wflSpec != nil {
		return s.wflSpec.id
	}
	return ""
}

// 旧版菜单的 POINT 表按列排列。格数同时决定文件编号、翻页步长和
// 可点击范围，不能从存档文件是否已存在推算。APS3 的页签自带目的坐标。
type wflSlotLayout struct {
	grid slotGrid
	pageX, pageY, step int
}

var wflSlotLayouts = map[string]wflSlotLayout{
	"04": {slotGrid{2,5,33,99,350,54,276,54,711,546,80,0,0,0,0},111,374,29},
	"06": {slotGrid{2,5,33,99,350,54,276,54,711,546,80,0,0,0,0},125,372,38},
	"07": {slotGrid{2,5,35,101,350,54,272,52,723,543,64,0,0,0,0},111,374,29},
	"09": {slotGrid{2,5,19,99,280,55,276,52,700,540,80,0,0,0,0},155,380,35},
	"10": {slotGrid{2,4,19,84,390,70,361,60,723,543,64,0,0,0,0},136,377,52},
	"12": {slotGrid{2,5,60,225,300,55,285,50,705,530,79,0,0,0,0},77,187,35},
	"14": {slotGrid{1,5,80,55,0,100,626,95,683,548,100,0,0,0,0},325,562,19},
	"15": {slotGrid{1,5,50,30,0,100,460,75,700,535,63,0,0,0,0},577,482,20},
	"16": {slotGrid{2,5,40,57,368,97,368,77,683,552,69,0,0,0,0},158,21,52},
	"18": {slotGrid{1,5,50,30,0,100,460,75,700,535,63,0,0,0,0},577,482,20},
}

func (s *Session) wflSlotLayout() (wflSlotLayout, bool) {
	id := s.roomEdition()
	l, ok := wflSlotLayouts[id]
	return l, ok
}

type slotArtwork struct {
	items []core.TitleMenuItem
	frames map[string][]*format.Image
}

// 每次打开面板解码一次，绘制与触控使用同一份矩形。缺图时保留文字按钮。
func (s *Session) prepareSlotArtwork() *slotArtwork {
	l, ok := s.wflSlotLayout()
	if !ok || s.panel.background == nil {
		return nil
	}
	a := &slotArtwork{frames: make(map[string][]*format.Image)}
	prefix, back, cursor := "menu_", "menu_back", "menu_sel"
	if s.roomEdition() == "14" {
		prefix, back, cursor = "data_", "back_button", "data_slot_select"
		a.frames["base"] = s.partFrames("data_slot",0,0)
	}
	a.frames["cursor"] = s.partFrames(cursor,0,0)
	add := func(key, name, label string, x,y,w,h int, anchor bool) {
		f := s.partFrames(name,x,y)
		if len(f)>0 {
			im := f[0]
			if anchor {
				x,y = im.OffsetX,im.OffsetY
			}
			w,h = im.Width,im.Height
			label = ""
			a.frames[key] = f
		}
		x,y = max(0,min(x,s.info.Width-w)),max(0,min(y,s.info.Height-h))
		a.items = append(a.items,button(key,label,x,y,w,h))
	}
	for j:=0;j<10;j++ {
		add("slotpage:"+strconv.Itoa(j),fmt.Sprintf("%sp%02d",prefix,j+1),strconv.Itoa(j+1),l.pageX+j*l.step,l.pageY,l.step,22,true)
	}
	for _,key := range []string{"back","next"} {
		if name := prefix+"page_"+key; s.hasParts(name) {
			action := key
			if key=="back" { action="prev" }
			add(action,name,"",0,0,20,16,true)
		}
	}
	add("back",back,"戻る",l.grid.navX,l.grid.navY,l.grid.navW,38,false)
	return a
}

func (s *Session) drawSlotArtwork(a *slotArtwork, items []core.TitleMenuItem) {
	page := s.panel.offset / s.slotSpec().span
	for _,r := range items {
		x,y := int(r.X),int(r.Y)
		if len(r.Key)>=5 && r.Key[:5]=="cell:" {
			if f:=a.frames["base"];len(f)>0 { s.stamp(f[0],x,y,256) }
			if r.Key==s.focus {
				if f:=a.frames["cursor"];len(f)>0 { s.stamp(f[len(f)-1],x,y,256) }
			}
			continue
		}
		f := a.frames[r.Key]
		if len(f)==0 { continue }
		state := 0
		if r.Key=="slotpage:"+strconv.Itoa(page) {
			state=len(f)-1
		} else if r.Key==s.focus && len(f)>1 {
			state=1
		}
		s.stamp(f[state],x,y,256)
	}
}
