package classic

import (
	"fmt"

	"kizuna/enginego/core"
)

// 这两版尚未使用 PARTS，标题和消息板分别在 VRAM01 和 VRAM02。
// 第六行只有一张锁定图，不能将其右侧透明区域当作高亮图。
func (s *Session) earlyWFLArtwork() bool {
	bg := s.arcs["bg_"]
	if bg == nil || s.arcs["parts"] != nil || !bg.Has("vram01.bg_") || !bg.Has("vram02.bg_") {
		return false
	}
	x,y,w,dy,exit := 22,362,200,30,180
	cw,ch := 521,36
	u := &s.ui
	switch {
	case bg.Has("bgcgasu.bg_") && bg.Has("mapbg.bg_"):
		u.gallery,u.replay = "bgcg000","bghscene000"
	case bg.Has("bgcg_nat.bg_") && bg.Has("bgh_nat.bg_"):
		x,y,w,dy,exit = 513,354,262,31,210
		cw,ch = 530,45
		u.gallery,u.replay = "bgcg_nat","bgh_nat"
	default:
		return false
	}
	title,window := s.art("vram01"),s.art("vram02")
	u.load,u.save,u.music = "loadbg","savebg","soundbg"
	for j,k := range []string{"start","load","gallery","replay","music","bonus","exit"} {
		top := j*30
		if k=="exit" {
			top = exit
		}
		normal := cut(title,0,top,w,30,x,y+j*dy)
		over := cut(title,w,top,w,30,x,y+j*dy)
		if k=="bonus" {
			over = nil
		}
		s.addTitle(k,normal,over,nil)
		if k=="bonus" && normal!=nil && len(u.main)>0 && u.main[len(u.main)-1].Key==k {
			u.main[len(u.main)-1].Enabled = false
		}
	}
	u.message = cut(window,0,0,800,120,0,480)
	u.choice = cut(window,0,265+ch,cw,ch,0,0)
	u.highlight = cut(window,0,265,cw,ch,0,0)
	u.textX,u.textY,u.textW,u.fontSize = 133,518,548,18
	for j,k := range []string{"skip","back","auto","voice","qsave","qload"} {
		sx,sy := j%2*51,166+j/2*33
		s.addTool(k,cut(window,sx,sy,51,33,0,0),cut(window,sx+102,sy,51,33,0,0),nil,696+sx,490+j/2*33)
	}
	return true
}

// MEDOREI 的时段由脚本写回。第 0、3 时段分别从两组日常事件中抽取，
// 第 2 时段按三个独立进度槽查地点。同一地点的角色由第二次选择决定。
var schoolVisits = [...][]struct{
	room int
	file string
}{
	{{1,"asu001"},{3,"asu002"},{0,"asu003"},{3,"asu004"}},
	{{1,"min001"},{1,"min002"},{5,"min004"},{3,"min005"},{3,"min007"}},
	{{1,"rum001"},{2,"rum002"},{4,"rum003"},{3,"rum005"}},
}

func (s *Session) schoolDayMap(room int) error {
	// 日程结束时进入 ev_end.scr，其末尾会自行推进或回标题。
	if s.vars[4] >= 12 {
		return s.enter("ev_end", false)
	}
	switch s.vars[5] {
	case 0:
		return s.enter(fmt.Sprintf("ev0%d", advRandN(5)+1), false)
	case 3:
		return s.enter(fmt.Sprintf("ev1%d", advRandN(5)+1), false)
	case 1:
		s.vars[5]++
	}
	return s.schoolLocations(room)
}

func (s *Session) schoolLocations(room int) error {
	var files [6][3]string
	var open [6]bool
	for i,events := range schoolVisits {
		n := int(s.vars[6+i])
		if n < 0 || n >= len(events) {
			continue
		}
		e := events[n]
		files[e.room][i],open[e.room] = e.file,true
	}
	if err := s.directPage(s.art("mapbg")); err != nil {
		return err
	}
	s.world.schoolDay = true
	sheet := s.art("vram03")
	for j,p := range [...]partsPoint{{293,84},{102,195},{85,387},{341,202},{571,147},{511,43}} {
		base := cut(sheet,130,310+j*40,130,40,p.x,p.y)
		over := cut(sheet,260,310+j*40,130,40,p.x,p.y)
		if room < 0 && open[j] {
			s.addMapButton(storyButton{normal:base,over:over,place:j},fmt.Sprint(j+1))
		} else if room==j {
			s.world.decor = append(s.world.decor,over)
		} else {
			s.world.decor = append(s.world.decor,base)
		}
	}
	for j := 0; j<3; j++ {
		x := 394+j*134
		if room >= 0 && room<len(files) && files[room][j]!="" {
			s.addMapButton(storyButton{normal:cut(sheet,130*j,0,130,310,x,283),over:cut(sheet,390+j*130,0,130,310,x,283),file:files[room][j]},files[room][j])
		} else {
			s.world.decor = append(s.world.decor,cut(sheet,0,310,130,310,x,283))
		}
	}
	// 角色页的返回只关闭第二层，不推进时间。
	if room>=0 {
		s.addMapButton(storyButton{normal:cut(sheet,390,310,201,75,136,503),over:cut(sheet,591,310,201,75,136,503),place:-1},"戻る")
	}
	// 主地图即使没有开放房间按钮也保持等待态（玩家可返回标题或存档），不报错中断会话。
	s.step = core.StepAwaitChoice
	s.dirty = true
	return nil
}
