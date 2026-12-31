package classic

import (
	"fmt"
	"strings"
)

// 未指定名字时，0x6c/0x6d 使用当前剧本名。独立事件还可以显式传入
// 一个与脚本文件名无关的名字。查询结果必须包括未完成时的零值。
func (s *Session) markWFL(op int, name string) {
	if name == "" {
		name = s.file
	}
	name = strings.TrimSuffix(strings.ToLower(name), ".scr")
	if op == 0x6c {
		if s.completedWFL == nil {
			s.completedWFL = make(map[string]bool)
		}
		s.completedWFL[name] = true
		return
	}
	s.vars[0] = 0
	if s.completedWFL[name] {
		s.vars[0] = 1
	}
}

var tuneActors = [...]struct {
	key, prefix string
	level [12]int32
}{
	{"lydia","01_リディア",[12]int32{0,1,2,1,1,2,2,3,3,2,3,3}},
	{"hilda","02_ヒルダ",[12]int32{0,1,1,1,2,3,2,2,3,2,3,3}},
	{"eleanor","03_エレノア",[12]int32{0,1,2,1,2,2,1,2,3,3,3,3}},
}

func tuneFile(actor, index int) string {
	return fmt.Sprintf("%s_調教_%02d",tuneActors[actor].prefix,index+1)
}

// 每一行首项继承上一行首项，其余项继承左邻。等级由章节脚本写回，
// 不能用完成数代替，尤其是三人各自的第二、第三章解锁条件不同。
func (s *Session) tuneAvailable(actor, index int) bool {
	if s.completedWFL[tuneFile(actor,index)] || s.vars[12+actor] < tuneActors[actor].level[index] {
		return false
	}
	if index == 0 {
		return true
	}
	prev := index-1
	if index%3 == 0 {
		prev = index-3
	}
	return s.completedWFL[tuneFile(actor,prev)]
}

func (s *Session) tuneCommand(mode int) error {
	switch mode {
	case 0:
		if err := s.partsPage("character_sel_bg"); err != nil {
			return err
		}
		s.world.tune = 1
		for i,a := range tuneActors {
			frames := s.partFrames("chara_sel_"+a.key,31+i*259,0)
			if len(frames)<2 {
				return bad
			}
			available := false
			for j := range a.level {
				if s.tuneAvailable(i,j) {
					available = true
					break
				}
			}
			if available {
				s.addMapButton(storyButton{normal:frames[0],over:frames[1],who:i},a.prefix)
			} else {
				s.world.decor = append(s.world.decor,frames[0])
			}
		}
	case 1:
		i := int(s.vars[15])
		if i < 0 || i >= len(tuneActors) {
			return bad
		}
		a := tuneActors[i]
		if err := s.partsPage("tune_bg_"+a.key); err != nil {
			return err
		}
		s.world.tune = 2
		for j := range a.level {
			name := fmt.Sprintf("tune_%s_com_%c%d",a.key,'a'+j/3,1+j%3)
			f := s.partFrames(name,280+160*(j%3),40+120*(j/3))
			if len(f)<2 {
				return bad
			}
			file := tuneFile(i,j)
			if s.completedWFL[file] && len(f)>2 {
				s.world.decor = append(s.world.decor,f[2])
			} else if s.tuneAvailable(i,j) {
				s.addMapButton(storyButton{normal:f[0],over:f[1],place:j,file:file},file)
			}
		}
		if point := int(s.vars[18]); point >= 0 && point < 100 {
			f := s.partFrames("tune_point",761,521)
			if len(f) == 10 {
				s.world.decor = append(s.world.decor,f[point%10])
				if point >= 10 {
					tens := *f[point/10]
					tens.OffsetX -= tens.Width
					s.world.decor = append(s.world.decor,&tens)
				}
			}
		}
	case 2,3:
		actor, level := int(s.vars[16]),int32(-1)
		if mode == 3 {
			level = s.vars[17]
		}
		s.vars[0] = 0
		for i, a := range tuneActors {
			if actor >= 0 && actor != i {
				continue
			}
			for j, v := range a.level {
				if (level < 0 || level == v) && s.completedWFL[tuneFile(i,j)] {
					s.vars[0]++
				}
			}
		}
		return nil
	default:
		return nil
	}
	if len(s.options)==0 {
		return fmt.Errorf("kaguya: no available command at %s, actor %d levels %d/%d/%d",s.file,s.vars[15],s.vars[12],s.vars[13],s.vars[14])
	}
	return nil
}
