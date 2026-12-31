package classic

import (
	"fmt"
	"strings"

	"kizuna/enginego/core"
)

const dcOptional = 1700

// 城镇事件分派器 先尝试 0x5a5250 的三段城镇事件，再查 0x5a5278。
// 每一行的门槛是从零开始的章节号。编号 03 早于 02，14 早于 11，
// 因此不能用任务进度直接拼脚本名。变量 15 由完成脚本递增。
var freeRoutes = [...]struct{ chapter, script int }{
	{6,0},{7,1},{7,3},{8,2},{8,4},{8,5},{8,6},{8,7},
	{8,8},{8,9},{8,10},{9,14},{9,11},{9,12},{11,13},{14,20},
}

func (s *Session) optionalTownEvent() townEvent {
	ch:=int(s.vars[10])
	if s.vars[17]!=1 || s.vars[19]==1 || ch==8 || s.expedition==nil { return townEvent{} }
	i:=int(s.vars[14])
	if i>=0 && i<3 && (ch==2 || ch>=4) && ch>=[...]int{2,4,5}[i] && !s.expedition.interludes[78+i] {
		return townEvent{78+i,[...]string{"cha03_d03int_c006","cha05_d05int_e004","cha06_d06int_f007"}[i]}
	}
	j:=int(s.vars[15])
	if j>=0 && j<len(freeRoutes) && ch>=freeRoutes[j].chapter {
		return townEvent{-1,fmt.Sprintf("free_%02d_00",freeRoutes[j].script)}
	}
	return townEvent{}
}

func (s *Session) addOptionalTownEvent() {
	v:=s.optionalTownEvent()
	if v.file=="" || !s.arcs["scr"].Has(v.file+".scr") { return }
	label:="街のサブイベント"
	if v.flag<0 { label=fmt.Sprintf("フリー %02d",freeRoutes[s.vars[15]].script) }
	y:=500
	if s.expedition.page=="town" { y=385 }
	s.dungeonButton(dcOptional,"",label,240,y,290,48)
}

func (s *Session) selectOptionalTownEvent() (core.Step,error) {
	e:=s.expedition
	if e.sequel || (e.page!="interlude" && e.page!="town") { return s.step,nil }
	v:=s.optionalTownEvent()
	if v.file=="" { return s.step,nil }
	step,err:=s.chooseLinkPlace(storyButton{file:v.file})
	if err==nil && v.flag>=0 { e.interludes[v.flag]=true }
	return step,err
}

// 自由任务结束后，0x40 回到同一章的城镇；不能消费进入支线时留下的
// 探索续点，否则会重新执行入口脚本中的返回对话。
func (s *Session) finishedFreeQuest() bool {
	return s.rpgNative!=nil && !s.rpgNative.dc2 && s.vars[17]==1 &&
		strings.HasPrefix(s.file,"free_") && (strings.HasSuffix(s.file,"_02.scr") || s.file=="free_20_00a.scr" || s.file=="free_15_00.scr")
}
