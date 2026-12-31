package classic

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// 原版的环境块始于主窗口 +0xbc。四条路线、16 件服装和两个追加事件
// 紧邻 CG 区。它们跨周目共享，读取单个存档不能回滚这些字段。
const cafeGlobalsBase = 0x70
const cafeFirstCostume = 4

func cafeGlobalIndex(sel int) int {
	switch {
	case sel >= 19 && sel <= 22:
		return sel - 19
	case sel == 18:
		return 20
	case sel == 23:
		return 21
	}
	return -1
}
func (s *Session) cafeSet(index int, v int32) {
	c := s.book
	if s.parent != nil || index < 0 || index >= len(c.cafeGlobals) || c.cafeGlobals[index] == v {
		return
	}
	// 0=未获得，1=新获得，2=穿过。重复取得不能恢复 NEW。
	if index >= 4 && index < 20 && c.cafeGlobals[index] >= 2 {
		return
	}
	c.cafeGlobals[index] = v
	c.mark(cafeGlobalsBase+index*4, 0)
}

func (s *Session) cafePoints(who, delta int) {
	// sub_41aed0 同时负责状态栏刷新和数值写回。chk_bad 在对应值达到
	// 85 时放行。只跳过动画而忽略写回，会令所有路线进入相同的坏结局。
	if delta <= 0 || who < 0 || who > 4 {
		return
	}
	for i := range 4 {
		if who == 4 || i == who {
			s.selectorBank[7+i] = int32(min(99, int64(s.selectorBank[7+i])+int64(delta)))
		}
	}
}
func (s *Session) cafeRoute() int {
	for i := range 4 {
		if s.selectorBank[11+i] == 1 {
			return i + 1
		}
	}
	return 0
}

type cafeWardrobe struct {
	selected int
	marker   *format.Image
	marks    []*format.Image
}

func (s *Session) cafeCostumes() error {
	s.beginWorld("cos", "vram04")
	w := s.world
	w.wardrobe = &cafeWardrobe{}
	for i, flag := range s.book.cafeGlobals[4:16] {
		if flag <= 0 {
			continue
		}
		x, y := 49+i%4*72, 86+i/4*80
		s.addMapButton(storyButton{who: i, normal: s.mapPart(w.sheet, 75, 2*i, x, y), over: s.mapPart(w.sheet, 75, 2*i+1, x, y)}, "costume:"+strconv.Itoa(i))
		if flag == 1 {
			w.wardrobe.marks = append(w.wardrobe.marks, s.mapPart(w.sheet, 76, 0, x+28, y-8))
		}
	}
	// sub_404450 的剧情模式只开放前三行，其余四件由另一模式使用。
	w.decor = append(w.decor, s.mapPart(w.sheet, 77, 0, 37, 357))
	for j, x := range [...]int{70, 198} {
		s.addMapButton(storyButton{who: -1 - j, normal: s.mapPart(w.sheet, 78+j, 0, x, 428), over: s.mapPart(w.sheet, 78+j, 1, x, 428)}, [...]string{"confirm", "cancel"}[j])
	}
	if len(w.buttons) == 0 {
		return bad
	}
	s.cafePreview(0)
	s.focus, s.down = "", false
	return nil
}

func (s *Session) cafePreview(i int) {
	w := s.world
	w.wardrobe.selected = i
	w.wardrobe.marker = s.mapPart(w.sheet, 80, 0, 40+i%4*72, 77+i/4*80)
	q := s.book.story.cafe
	stage := min(2, max(0, int(s.selectorBank[17])/2))
	name := q.costumes[stage][i]
	if i == 0 && s.cafeRoute() > 0 {
		name = q.defaults[stage][s.cafeRoute()-1]
	}
	name = strings.TrimSuffix(name, ".sp_")
	layers := [16]layer{{group: "bg_", name: "cos"}}
	if name != "" {
		body, face := s.spriteParts(name)
		layers[2] = layer{group: "sp_", name: name, bodyName: body, faceName: face, dx: 280}
	}
	s.replaceLayers(layers)
}

func (s *Session) chooseCostume(b storyButton) (core.Step, error) {
	if b.who >= 0 {
		s.cafePreview(b.who)
		s.focus, s.down = "", false
		return s.step, nil
	}
	i := s.world.wardrobe.selected
	file := "chk_day"
	if b.who == -1 {
		if i == 0 {
			file = [...]string{"chk_day", "akicdtop", "ryocdtop", "seicdtop", "kancdtop"}[s.cafeRoute()]
		} else {
			file = s.book.story.cafe.outfitEvent[i]
		}
	}
	if err := s.enter(file, false); err != nil {
		return s.fail(err)
	}
	if b.who == -1 {
		s.selectorBank[16] = int32(i)
		s.selectorBank[17]++
		s.cafeSet(cafeFirstCostume+i, 2)
	}
	s.world, s.options = nil, nil
	s.focus, s.step, s.dirty = "", core.StepContinue, true
	return s.step, nil
}
