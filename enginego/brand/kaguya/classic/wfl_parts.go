package classic

import (
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
)

// 早期 PARTS 保存的是源图矩形。目的坐标来自 CTitle 初始化的 POINT 表，
// APS3 才把它们放进每一帧。两种格式都只在打开游戏时裁出所需按钮。
func (s *Session) partFrames(name string, x, y int) []*format.Image {
	a := s.arcs["parts"]
	if a == nil || !a.Has(name+".parts") {
		return nil
	}
	b, err := a.Read(name+".parts")
	if err != nil || len(b) < 5 {
		return nil
	}
	frames, err := format.GameSysTiles(b)
	if err != nil {
		return nil
	}
	im, err := format.DecodeGameSysPicture(b)
	if err != nil {
		return nil
	}
	var result []*format.Image
	for _, f := range frames {
		if string(b[:5]) == "\x04APS3" {
			x, y = f.X, f.Y
		}
		if v := cut(im, f.Left, f.Top, f.Width, f.Height, x, y); v != nil {
			result = append(result, v)
			if len(result) == 3 && name != "tune_point" && name != "mode_percentage" && name != "mode_point" {
				break
			}
		}
	}
	return result
}

func (s *Session) partsTitle() bool {
	for _, k := range []string{"title_bg_01", "title_back", "title_back_01"} {
		f := s.partFrames(k, 0, 0)
		if len(f) == 0 || f[0].Width < 320 || f[0].Height < 240 {
			continue
		}
		v := f[0]
		s.info.Width, s.info.Height = v.Width, v.Height
		s.title = &gfx.Surface{W: v.Width, H: v.Height, Pix: v.Pix}
		return true
	}
	return false
}

type partsPoint struct{ x, y int }

func (s *Session) partsUI() {
	u, a := &s.ui, s.arcs["parts"]
	var title [7]partsPoint
	var tools [6]partsPoint
	var closeButton partsPoint
	// Prima 的 AP3 锚点相对于消息层。原版为整组控件设置了相同的父层偏移。
	originY := 0
	window := partsPoint{0,480}
	earlyTools := [6]partsPoint{{697,551},{697,519},{746,551},{746,519},{697,487},{746,487}}
	// _@MessageStr 和 _@MessWinName 是两个独立文字对象。
	// 说话人不占正文第一行，名字为空时也不能改变正文的基线。
	message := func(x, y, width, nameX, nameY, size int) {
		u.textX, u.textY, u.textW, u.fontSize = x, y, width, size
		u.speakerX, u.speakerY = nameX, nameY
	}
	// 标题的第六个按钮仅在有追加模式的版本存在。退出始终用最后的坐标。
	switch {
	case a.Has("dungeon_name_01.parts"):
		tools, closeButton = earlyTools, partsPoint{784,583}
		message(100, 518, 520, 100, 489, 20)
		title = [7]partsPoint{{0,320},{0,360},{0,400},{0,440},{0,480},{},{0,520}}
	case a.Has("１０日目.parts"):
		tools, closeButton = earlyTools, partsPoint{784,583}
		message(133, 520, 520, 133, 488, 20)
		title = [7]partsPoint{{249,315},{249,360},{249,404},{249,450},{249,494},{},{249,540}}
	case a.Has("title_start_s.parts"):
		closeButton = partsPoint{695,482}
		message(101, 512, 520, 101, 480, 20)
		title = [7]partsPoint{{569,291},{569,331},{569,371},{569,411},{569,451},{},{569,491}}
		window = partsPoint{53,472}
		tools = [6]partsPoint{{478,479},{430,479},{636,479},{583,479},{382,479},{528,479}}
	case a.Has("title_back_03.parts"):
		closeButton = partsPoint{785,484}
		message(102, 491, 572, 78, 455, 22)
		title = [7]partsPoint{{536,256},{536,296},{536,336},{536,376},{536,416},{},{536,456}}
		window = partsPoint{0,450}
		tools = [6]partsPoint{{546,572},{490,572},{714,572},{658,572},{434,572},{602,572}}
	case a.Has("chara_sel_marina.parts"):
		closeButton = partsPoint{783,582}
		message(140, 520, 520, 110, 492, 20)
		title = [7]partsPoint{{550,230},{550,280},{550,330},{550,380},{550,430},{550,480},{600,530}}
		window = partsPoint{0,375}
		tools = [6]partsPoint{{705,435},{755,470},{755,415},{730,375},{700,500},{750,530}}
	case s.layout.size == 0x3650:
		originY = 350
		message(135, 522, 520, 65, 483, 20)
	case a.Has("dungeon_minimap_base.parts") || a.Has("town_tower_bg.parts"):
		message(102, 496, 572, 78, 456, 22)
	case s.layout.size == 0x3658 && a.Has("avg_message_window.parts"):
		message(102, 491, 572, 80, 444, 22)
	case s.layout.size == 0x3658 && a.Has("ep_bg.parts"):
		message(130, 505, 520, 95, 470, 20)
	case s.layout.size == 0x3658:
		message(170, 505, 520, 80, 470, 20)
	}
	frames := func(p partsPoint, names ...string) [3]*format.Image {
		var out [3]*format.Image
		for _, name := range names {
			if f := s.partFrames(name,p.x,p.y); len(f)>0 {
				copy(out[:],f)
				break
			}
		}
		return out
	}
	add := func(key string, p partsPoint, names ...string) {
		f := frames(p,names...)
		s.addTitle(key,f[0],f[1],f[2])
	}
	add("start",title[0],"title_start")
	add("load",title[1],"title_load","title_continue")
	if a.Has("title_visual.parts") {
		add("extras",title[2],"title_gallery")
		add("extra.gallery",title[2],"title_visual")
		add("extra.replay",title[3],"title_scene")
		add("extra.music",title[4],"title_sound")
		add("extra.back",title[5],"title_back")
	} else {
		add("gallery",title[2],"title_gallery","title_cg")
		add("replay",title[3],"title_event","title_scene")
		add("music",title[4],"title_music")
	}
	add("exit",title[6],"title_exit")
	u.message = frames(window,"message_window","avg_message_window")[0]
	if u.message != nil {
		u.message.OffsetY += originY
	}
	if m:=u.message; m!=nil && u.textW == 0 {
		u.textX,u.textY,u.textW,u.fontSize = m.OffsetX+20,m.OffsetY+25,m.Width-40,20
	}
	choice := frames(partsPoint{},"sel_window","avg_sel_window")
	u.choice,u.highlight = choice[0],choice[1]
	for j,k := range []string{"auto","back","qload","qsave","skip","voice","x"} {
		p := partsPoint{}
		if j < len(tools) { p=tools[j] }
		key := "button_"+k
		if k=="back" && !a.Has(key+".parts") { key="button_log" }
		if k=="x" { key, p = "close", closeButton }
		f:=frames(p,key,"avg_"+key)
		if n:=f[0]; n!=nil && (n.OffsetX != 0 || n.OffsetY != 0) {
			s.addTool(k,n,f[1],f[2],n.OffsetX,n.OffsetY+originY)
		}
	}
}

type wflLabel struct {
	file string
	pc int
}

// label.scr 是未编译的标签索引。包含自动生成的条件标签，不能筛掉任何行。
// 0x70 保存下一条指令，0x5e 只跳转，两者使用相同的行号。
func (s *Session) wflTransfer(id int, call bool) error {
	if s.labels == nil {
		b, err := s.read("scr","label.scr")
		if err != nil { return err }
		var labels []wflLabel
		for len(b)>0 {
			if len(b)<12 { return bad }
			n:=num(b)
			if n<1 || n>len(b)-12 || n>4096 { return bad }
			name:=strings.ToLower(plain(b[4:4+n]))
			b=b[4+n:]
			n=num(b)
			if n<0 || n>len(b)-8 { return bad }
			labels=append(labels,wflLabel{strings.TrimSuffix(name,".sct")+".scr", num(b[4+n:])})
			b=b[n+8:]
		}
		s.labels=labels
	}
	if id<0 || id>=len(s.labels) { return bad }
	target:=s.labels[id]
	if err:=s.enter(target.file,call); err!=nil { return err }
	return s.branch(target.pc,12)
}
