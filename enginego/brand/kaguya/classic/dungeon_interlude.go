package classic

import (
	"fmt"
	"kizuna/enginego/core"
)

// 初代 0x5a4d88 的十四个指针分别指向一组 12 字节的城镇事件。
// +4 是独立完成位，+8 是脚本名。原表有空洞，不能按选项序号写回。
type townEvent struct {
	flag int
	file string
}

var firstTownEvents = [...][]townEvent{
	{{0,"cha01_d01int_a001"},{1,"cha01_d01int_a002"},{2,"cha01_d01int_a003"},{3,"cha01_d01int_a004"},{4,"cha01_d01int_a005"},{5,"cha01_d01int_a006"}},
	{{6,"cha02_d02int_b001"},{7,"cha02_d02int_b002"},{8,"cha02_d02int_b003"}},
	{{9,"cha03_d03int_c001"},{10,"cha03_d03int_c002"},{11,"cha03_d03int_c003"},{12,"cha03_d03int_c004"},{13,"cha03_d03int_c005"}},
	{{14,"cha04_d04int_d001"},{15,"cha04_d04int_d002"},{16,"cha04_d04int_d003"},{17,"cha04_d04int_d004"},{18,"cha04_d04int_d005"},{19,"cha04_d04int_d006"},{20,"cha04_d04int_d007"}},
	{{21,"cha05_d05int_e002"},{22,"cha05_d05int_e003"}},
	{{24,"cha06_d06int_f002"},{25,"cha06_d06int_f003"},{26,"cha06_d06int_f004"},{27,"cha06_d06int_f005"},{28,"cha06_d06int_f006"}},
	{{29,"cha07_d07int_g001"},{30,"cha07_d07int_g002"},{31,"cha07_d07int_g003"},{32,"cha07_d07int_g004"},{33,"cha07_d07int_g005"},{34,"cha07_d07int_g006"}},
	{{35,"cha08_d08int_h001"},{36,"cha08_d08int_h002"},{37,"cha08_d08int_h003"},{38,"cha08_d08int_h004"},{39,"cha08_d08int_h005"}},
	{{40,"cha09_d09int_i002"},{41,"cha09_d09int_i003"},{42,"cha09_d09int_i004"},{43,"cha09_d09int_i005"}},
	{{45,"cha10_d10int_j002"},{46,"cha10_d10int_j003"},{47,"cha10_d10int_j004"},{48,"cha10_d10int_j005"},{49,"cha10_d10int_j006"}},
	{{50,"cha11_d11int_k004"},{51,"cha11_d11int_k005"},{52,"cha11_d11int_k006"},{53,"cha11_d11int_k007"},{54,"cha11_d11int_k008"},{55,"cha11_d11int_k009"},{56,"cha11_d11int_k010"},{57,"cha11_d11int_k011"}},
	{{58,"cha12_d12int_l000"},{59,"cha12_d12int_l001"},{60,"cha12_d12int_l002"},{61,"cha12_d12int_l003"},{62,"cha12_d12int_l004"}},
	{{63,"cha13_d13int_m001"},{64,"cha13_d13int_m002"},{65,"cha13_d13int_m003"},{66,"cha13_d13int_m004"},{67,"cha13_d13int_m005"},{68,"cha13_d13int_m006"},{69,"cha13_d13int_m007"}},
	{{70,"cha14_d14int_n002"},{72,"cha14_d14int_n004"},{73,"cha14_d14int_n005"},{75,"cha14_d14int_n007"},{76,"cha14_d14int_n008"}},
}

// 0x5a4dc0 将第十四章接到终章，随后由终章调用字幕与追加章节。
var firstNextScript = [...]string{
	"cha02_d02_000",
	"cha03_d03_000",
	"cha04_d04_000_1",
	"cha05_d05_000",
	"cha06_d06_000",
	"cha07_d07_000",
	"cha08_d08_000",
	"cha09_d09_000",
	"cha10_d10_001",
	"cha11_d11_000",
	"cha12_d12_000",
	"cha13_d13_000",
	"cha14_d14_000",
	"cha15_d15_000",
}

const dcInterlude = 1600

func (s *Session) firstTownChapter() int {
	if s.rpgNative==nil || s.rpgNative.dc2 || s.vars[17]!=1 { return -1 }
	n:=int(s.vars[10])
	if n<0 || n>=len(firstTownEvents) { return -1 }
	return n
}

// 原程序 在事件全部结束后才消费变量 17。切换失败时保留进度，
// 让玩家可以重新打开城镇，不把缺失的脚本记为已看。
func (s *Session) firstInterlude(chapter int) error {
	e:=s.initExpedition(false)
	s.rpgContFile,s.rpgContPC,s.rpgContPending="",0,false
	remaining:=false
	for _,v:=range firstTownEvents[chapter] {
		if !e.interludes[v.flag] { remaining=true; break }
	}
	if !remaining {
		if err:=s.enter(firstNextScript[chapter],false); err!=nil { return err }
		s.vars[17]=0
		s.world,s.options=nil,nil
		s.step,s.dirty=core.StepContinue,true
		return nil
	}
	if err:=s.dungeonPage("interlude","map_town");err!=nil { return err }
	e.label(60,70,22,fmt.Sprintf("第%d章　街のイベント",chapter+1))
	for j,v:=range firstTownEvents[chapter] {
		if e.interludes[v.flag] { continue }
		s.dungeonButton(dcInterlude+j,"",fmt.Sprintf("イベント %02d",j+1),80+j%2*340,96+j/2*76,300,60)
	}
	s.addOptionalTownEvent()
	return nil
}

func (s *Session) selectInterlude(j int) (core.Step,error) {
	ch:=s.firstTownChapter()
	if ch<0 || j<0 || j>=len(firstTownEvents[ch]) { return s.step,nil }
	v:=firstTownEvents[ch][j]
	if s.expedition.interludes[v.flag] { return s.step,nil }
	step,err:=s.chooseLinkPlace(storyButton{file:v.file})
	if err==nil { s.expedition.interludes[v.flag]=true }
	return step,err
}
