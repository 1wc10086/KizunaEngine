package classic

import (
	"strconv"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// 这些版本由窗口直接请求脚本，文件不一定出现在 params 的字符串表里。
// 等待输入时保留当前脚本的变量和返回栈，选择后仅替换正在执行的脚本。
func (s *Session) directPage(bg *format.Image) error {
	if bg == nil {
		return bad
	}
	s.world = &storyMap{direct: true, decor: []*format.Image{bg}}
	s.options, s.routes = nil, nil
	s.focus, s.down, s.dirty, s.step = "", false, true, core.StepAwaitChoice
	return nil
}

func (s *Session) hasParts(name string) bool {
	return s.arcs["parts"] != nil && s.arcs["parts"].Has(name+".parts")
}

func (s *Session) partsPage(name string) error {
	bg := s.partFrames(name, 0, 0)
	if len(bg) == 0 {
		return bad
	}
	return s.directPage(bg[0])
}

func (s *Session) partsRoute(name, file string, x, y int) error {
	f := s.partFrames(name, x, y)
	if len(f) == 0 || !s.arcs["scr"].Has(file+".scr") {
		return bad
	}
	b := storyButton{normal: f[0], file: file}
	if len(f) > 1 {
		b.over = f[1]
	}
	s.addMapButton(b, name)
	return nil
}

func (s *Session) episodePage() error {
	if err := s.partsPage("ep_bg"); err != nil {
		return err
	}
	for _, t := range [][2]string{
		{"miyabi", "miy_01"}, {"mahiru", "mah_01"}, {"otama", "ota01"},
		{"prima", "pri01"}, {"sasara", "ssr_01"}, {"yuu", "yuu01"}, {"kimiko", "kim_op"},
	} {
		if err := s.partsRoute("ep_"+t[0], t[1], 0, 0); err != nil {
			return err
		}
	}
	return nil
}

func (s *Session) characterPage() error {
	if err := s.partsPage("character_sel_bg"); err != nil {
		return err
	}
	for _, c := range []struct {
		name, prefix string
		x, reg       int
	}{{"marina", "mar", 0, 15}, {"sumire", "sum", 280, 14}, {"tobari", "tob", 540, 16}} {
		// 选择次数索引的是七个入口，而非三组事件的组号。
		init := [...]string{"01_01","01_02","01_03","02_01","02_02","03_01","03_02"}
		n := int(s.vars[c.reg])
		if n < 0 || n >= len(init) {
			continue
		}
		if err := s.partsRoute("chara_sel_"+c.name, c.prefix+"_init"+init[n], c.x, 100); err != nil {
			return err
		}
	}
	if len(s.options) == 0 {
		return bad
	}
	return nil
}

func (s *Session) ver3Map() error {
	if s.vfs.HasEntry("vrm.arc", "作戦選択ベース.bmp") {
		return s.strategyMap()
	}
	return s.houseMap()
}

func (s *Session) strategyMap() error {
	if err := s.directPage(s.art("作戦選択ベース")); err != nil {
		return err
	}
	add := func(label, file string) {
		y := 127 + len(s.options)*60
		base := "作戦項目"+label
		if file != "" {
			s.addMapButton(storyButton{normal: placed(s.art(base+"通常"),85,y), over: placed(s.art(base+"重"),85,y), file:file},label)
		}
	}
	for i, name := range []string{"小桃","蛍","遥","雫"} {
		n := int(s.vars[20+i])
		if n < 0 || n > 7 {
			continue
		}
		// PE 的四组各八项中，有些入口只出现在 SCR.ARC，params 仅登记
		// 脚本内部引用的文件。因此不能从参数字典推导可达性。
		code := string("bcde"[i])
		file := code+"00"+strconv.Itoa(n)+"　"+name+"　イベント"+string('１'+rune(n))+".scr"
		if n == 7 {
			file = code+"100　"+name+"　個人ルート①.scr"
		}
		if s.vfs.HasEntry("scr.arc",file) {
			add(name+strconv.Itoa(n+1),file)
		}
	}
	if s.vars[24]==1 {
		add("共同","f001　共通　イベント②.scr")
	}
	if s.vars[25]==1 {
		add("すみれ","g000　特殊　イベント①.scr")
	}
	add("しない","h100　今日は何もしない.scr")
	if len(s.options) == 0 {
		return bad
	}
	return nil
}

func (s *Session) houseMap() error {
	if err := s.directPage(s.art("マップ画面")); err != nil {
		return err
	}
	// 行为角色，列为事件进度。每个日程的最低位表示星期一。
	mask := [...]byte{127,119,59,125,118,47,94}
	day := uint32(s.vars[4])%7
	places := [...]string{"自分の部屋","恭子の部屋","涼子の部屋","杏子の部屋","一階廊下","二階廊下","階段","洗面所","風呂","リビング","ダイニング","ベランダ","庭"}
	points := [...]partsPoint{{422,9},{378,221},{331,40},{502,383},{573,356},{300,126},{643,315},{674,255},{674,199},{531,276},{519,181},{175,247},{614,91}}
	for i, row := range [3][7]int{{5,6,1,1,0,0,1},{2,0,4,12,2,2,4},{9,6,3,3,10,11,7}} {
		n := int(s.vars[19+i])
		if n < 0 || n >= len(row) || mask[[]string{"AEADBGF","DCAFDEB","FGAGAFD"}[i][n]-'A'] & (1<<day) == 0 {
			continue
		}
		j := row[n]
		actor := []string{"恭子","涼子","杏子"}[i]
		file := string("bcd"[i])+"00"+string("0234578"[n])+"　"+actor+"　"+[]string{"汁集めゲーム①","会話①","会話②","会話③","汁集めゲーム②","会話④","汁集めゲーム③"}[n]
		base := s.art(places[j]+"重")
		if data, err := s.resource("駒"+actor, "vrm"); err == nil {
			if anim, err := format.DecodeANM(data); err == nil && len(anim.Frames)>0 {
				base = placed(anim.Frames[0],points[j].x,points[j].y)
			}
		}
		s.addMapButton(storyButton{normal:base, over:s.art(places[j]+"重"), file:file},actor)
	}
	s.addMapButton(storyButton{normal:s.art("しない重"), over:s.art("しないク"), file:"i000　今日は何もしない.scr"},"しない")
	if len(s.options) == 0 {
		return bad
	}
	return nil
}
