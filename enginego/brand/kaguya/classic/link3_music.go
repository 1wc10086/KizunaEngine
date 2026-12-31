package classic

import (
	"fmt"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
)

// LINK3 的曲名已经画在底图上。AP-2 覆盖层自带坐标，曲序从 01
// 开始，BGM 文件则从 00 开始。两版最后一列长度不同，不能按网格推算。
func (s *Session) link3MusicRoom() *musicRoom {
	if s.linkAlbum == nil || s.vfs == nil { return nil }
	bg, hover, count := "音楽bg", "重なり", 25
	if s.linkAlbum.wide { bg,hover,count = "音楽ｂｇ","重",21 }
	base := s.art(bg)
	if base == nil || base.Width != 800 || base.Height != 600 { return nil }
	tracks := make([]string,count)
	for _,file := range s.panel.labels {
		var index int
		if _,err:=fmt.Sscanf(strings.ToLower(file),"bgm%02d",&index); err==nil && index>=0 && index<count {
			tracks[index]=file
		}
	}
	room:=new(musicRoom)
	add:=func(key string, b musicButton) bool {
		v:=b.press
		if v==nil || v.OffsetX<0 || v.OffsetY<0 || v.OffsetX+v.Width>800 || v.OffsetY+v.Height>600 { return false }
		room.items=append(room.items,button(key,"",v.OffsetX,v.OffsetY,v.Width,v.Height))
		room.buttons=append(room.buttons,b)
		return true
	}
	for i,file:=range tracks {
		if file=="" { return nil }
		stem:=fmt.Sprintf("音楽%02d",i+1)
		frame:=func(suffix string)*format.Image { return s.art(stem+suffix) }
		if !add(fmt.Sprintf("track:%d",i),musicButton{press:frame("クリック"),over:frame("重なり"),
			playing:frame("決定"),activeOver:frame("決定重")}) { return nil }
	}
	for _,v:=range [][2]string{{"music-cg","ｃｇ"},{"music-replay","再生"},{"back","ｔｏｐ"}} {
		stem:="ボタン"+v[1]
		if !add(v[0],musicButton{press:s.art(stem+"クリック"),over:s.art(stem+hover)}) { return nil }
	}
	s.panel.background,s.panel.labels=base,tracks
	return room
}
