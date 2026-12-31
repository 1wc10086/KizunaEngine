package classic

import (
	"fmt"
	"strings"

	"kizuna/enginego/core"
)

type dungeonStart struct{ x,y,dir int }

// 初代每个楼层的资源名之前是入口 X、Y、朝向。程序表以左下角
// 为原点，DAN 网格则从左上角开始。只在入场转换，楼梯保持原方向。
func (p program) dungeonStarts() map[string]dungeonStart {
	out:=make(map[string]dungeonStart)
	for at:=uint32(0x59dc38);at<=0x59df48;at+=16 {
		b:=p.at(at)
		if len(b)<16 { break }
		key:=strings.TrimPrefix(p.name(at+12),"dan/")
		if !strings.HasSuffix(key,"_00.dan") { continue }
		x,y,dir:=num(b),num(b[4:]),num(b[8:])
		if x>=0 && x<30 && y>=0 && y<30 && dir>=0 && dir<4 {
			out[key]=dungeonStart{x,29-y,dir}
		}
	}
	return out
}

// 12 号格保存的是启动时注册的事件序号。部分章节的连续剧情
// 占用单独的脚本编号，部分分支则使用字母后缀。
var dungeonEvents=map[int][]string{
	4:{"001","001b","002"},
	8:{"001","002","003","004","006","007"},
	9:{"002","004","005","007"},
	10:{"003","004"},
	11:{"001","002","003","006","007"},
	14:{"000a","000b","000c","001","001d","001e","001f","001g","002"},
	16:{"001","003"},
}

func (e *expedition) eventName(id int) string {
	if e.number >= 1 && e.number < len(dc1DungeonDefs) {
		ev := dc1DungeonDefs[e.number].events
		if id >= 0 && id < len(ev) { return ev[id] }
		return ""
	}
	tail:=fmt.Sprintf("%03d",id+1)
	list:=dungeonEvents[e.chapter]
	if list!=nil {
		if id<0 || id>=len(list) { return "" }
		tail=list[id]
		if tail=="" { return "free_15_00" }
	}
	return fmt.Sprintf("cha%02d_d%02d_%s",e.chapter,e.chapter,tail)
}

func (d *dungeonFloor) teleport(j int) bool {
	x,y,exit:=d.arg[j],d.target[j],byte(7)
	// 续作的第 3 个 DWORD 是标识，目的坐标在第 4、5 个 DWORD。
	if d.sequel {
		x, exit = d.event[j], 6
	}
	if x<0 || x>=30 || y<0 || y>=30 || d.cells[y*30+x]!=exit { return false }
	d.visited[j]=true
	d.x,d.y=x,y
	return true
}

// 无首领的迷宫也有 CLEAR 剧本。进入成功后才提交完成标记，失败
// 时保留出口的重试能力。胜利后的分支与直接通过出口共用同一处理。
func (s *Session) clearDungeon(file string) (core.Step,error) {
	d,e:=s.dungeon,s.expedition
	step,err:=s.chooseLinkPlace(storyButton{file:file})
	if err==nil {
		d.fired[d.y*30+d.x]=true
		maxMap := 34
		if e.sequel { maxMap = len(dc2MapDefs)-1 }
		e.highest=max(e.highest,min(maxMap,e.number+1))
	}
	return step,err
}

// 开关与门属于同一层。仅对存在反向验证的锁门启用碰撞，
// 避免把剧情门或普通门当成需要寻找开关的门。
func (d *dungeonFloor) bindSwitches() {
	for j, kind := range d.cells {
		if d.sequel && kind != 17 || !d.sequel && kind != 13 {
			continue
		}
		x, y, door := d.event[j], d.arg[j], byte(8)
		if d.sequel {
			y, door = d.target[j], 7
		}
		if x < 0 || x >= 30 || y < 0 || y >= 30 {
			continue
		}
		k := y*30 + x
		if d.cells[k] == door && d.arg[k] == 1 {
			d.locked[k] = true
			d.switchTo[j] = uint16(k+1)
		}
	}
}

func (d *dungeonFloor) activateSwitch(j int) {
	if dest := d.switchTo[j]; dest != 0 {
		// 两个标志随楼层的事件表一同保存，换层回来不会重新上锁。
		d.fired[j], d.fired[dest-1] = true, true
	}
}
