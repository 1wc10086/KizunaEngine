package classic

import (
	"fmt"
	"strconv"
	"strings"

	"kizuna/enginego/core"
)

// 探索记录跟随迷宫和层号，图像及光栅缓存只保留当前层。跨层后不可
// 重建队伍，否则返回上一层时会重复触发剧情、宝箱及已经完成的战斗。
type floorMemory struct {
	visited, fired [900]bool
}

type expedition struct {
	sequel bool
	stats *dungeonStats
	file, page string
	number, chapter, highest, last, mapPage int
	maps []string
	levels map[string]floorMemory
	storyFlags map[string]bool
	text []core.TextRun
	party, allMembers []dungeonMember
	purse, potions, selected, steps int
	inventory [272]int
	quests [len(sequelQuests)]questState
	interludes [81]bool
	goodsPage int
	fight *encounter
}

func (e *expedition) begin(page string) {
	e.page = page
	e.text = e.text[:0]
}

func (s *Session) initExpedition(sequel bool) *expedition {
	if e := s.expedition; e != nil {
		return e
	}
	e := &expedition{stats:s.partyData,sequel:sequel, highest:1, levels:make(map[string]floorMemory)}
	s.expedition = e
	e.initParty()
	if sequel {
		// 原生地图注册表下标 1..68（0 为占位项）；e.maps[n-1] 对应 DUNGEON_NO=n。
		for n := 1; n < len(dc2MapDefs); n++ {
			e.maps = append(e.maps, dc2MapDefs[n].file)
		}
	} else {
		e.chapter = 1
		e.number = 1
	}
	return e
}

func (s *Session) chapterDungeon() error {
	var chapter int
	if _,err:=fmt.Sscanf(s.file,"cha%02d_",&chapter); err!=nil || chapter<1 || chapter>16 {
		return bad
	}
	e := s.initExpedition(false)
	e.highest = max(e.highest,chapter)
	return s.openDungeon(chapter)
}

func (e *expedition) floorKey(level int) string {
	return e.file+"#"+strconv.Itoa(level)
}

func (s *Session) rememberFloor() {
	if d:=s.dungeon; d!=nil {
		e:=s.expedition
		e.levels[e.floorKey(d.level)] = floorMemory{d.visited,d.fired}
	}
}

// Each edition has its own registration table. Sequel quest and extra
// maps can have IDs larger than the entire first game's table.
func dungeonEntryFile(sequel bool, n int) string {
	if n < 1 {
		return ""
	}
	if sequel {
		if n < len(dc2MapDefs) {
			return dc2MapDefs[n].file
		}
	} else if n < len(dc1DungeonDefs) && len(dc1DungeonDefs[n].files) > 0 {
		return dc1DungeonDefs[n].files[0]
	}
	return ""
}

func (s *Session) openDungeon(n int) error {
	e:=s.expedition
	file := dungeonEntryFile(e.sequel, n)
	if file == "" || e.sequel && s.rpgNative == nil && n > e.highest {
		return bad
	}
	chapter := n
	data,err:=s.read("dan",file)
	if err!=nil { return err }
	level:=0
	if e.sequel {
		// 21 号入口带有朝向，-1 是反向出口。物理记录常从最高层开始。
		if len(data)<44 || num(data[8:])<1 || num(data[8:])>(len(data)-44)/36328 { return bad }
		level=-1
		for h:=0; h<num(data[8:]) && level<0; h++ {
			for j:=0;j<900;j++ {
				r:=data[12+36040*h+40*j:]
				if r[0]==21 && num(r[12:])>=0 && num(r[12:])<4 { level=h; break }
			}
		}
		if level<0 { return bad }
	}
	d,err:=parseDungeonFloor(data,e.sequel,level)
	if err!=nil { return fmt.Errorf("kaguya: %s: %w",file,err) }
	if !e.sequel {
		if start,ok:=dc1NativeStarts[file];ok && !d.blocked(start.x,start.y) {
			d.x,d.y,d.dir=start.x,start.y,start.dir
		}
	} else if e.sequel {
		// 两张支线图把标志留在外墙之外。仅校正这两个孤立标志，
		// 落在同一行唯一相邻走廊的端点，不改变墙体通行属性。
		switch file {
		case "map_main_09_01.dan":
			if d.x == 22 && d.y == 27 && d.cells[830] == 2 {
				d.x, d.dir = 20, 3
			}
		case "map_main_11_01.dan":
			if d.x == 0 && d.y == 5 && d.cells[152] == 2 {
				d.x, d.dir = 2, 1
			}
		}
	}
	if err=s.equipDungeonView(d,chapter);err!=nil { return err }
	s.rememberFloor()
	if s.vars==nil { s.vars=make(map[int]int32) }
	if e.sequel { s.vars[37] = int32(n) } else { s.vars[16]=int32(n-1) }
	e.file,e.number,e.chapter,e.steps=file,n,chapter,0
	if !e.sequel && n<=16 { e.highest = max(e.highest, n) }
	// 从城镇重新进入时首领会刷新。楼梯往返与营地继续探索
	// 不经过这里，已经取得的宝箱和探索范围也不重置。
	if e.sequel && s.arcs["scr"].Has(fmt.Sprintf("boss_d_%03d.scr", n)) {
		for h := 0; h < num(data[8:]); h++ {
			key := e.floorKey(h)
			m, ok := e.levels[key]
			if !ok { continue }
			for cell, fired := range m.fired {
				if !fired { continue }
				row := data[12+36040*h+40*cell:]
				if row[0] == 21 && num(row[12:]) == -1 || n == 20 && h == 0 && row[0] == 14 {
					m.fired[cell] = false
				}
			}
			e.levels[key] = m
		}
	}
	m:=e.levels[e.floorKey(level)]
	d.visited,d.fired=m.visited,m.fired
	s.dungeon=d
	return s.showDungeon()
}

// 初代落穴显式记录目标层与落点，续作使用下一层同一坐标。
// 落点允许宝箱与机关。楼梯则必须与反方向的楼梯配对。
func (d *dungeonFloor) landing(next *dungeonFloor, cell int) (int, bool) {
	if cell < 0 || cell >= len(d.cells) || next.sequel != d.sequel {
		return 0, false
	}
	switch d.cells[cell] {
	case 9:
		return cell, next.level == d.level-1 && next.cells[cell] == 10
	case 10:
		return cell, next.level == d.level+1 && next.cells[cell] == 9
	case 3:
		if next.level != d.level+1 {
			return 0, false
		}
		if !d.sequel {
			x, y := d.arg[cell], d.target[cell]
			if d.event[cell] != next.level || next.blocked(x, y) {
				return 0, false
			}
			cell = y*30 + x
		}
		switch next.cells[cell] {
		case 2, 11, 12:
			return cell, true
		}
	}
	return 0, false
}

func (s *Session) changeLevel(to,cell int) error {
	e,d:=s.expedition,s.dungeon
	if to<0 { return s.showTown() }
	file:=e.file
	if !d.sequel {
		if e.number >= 1 && e.number < len(dc1DungeonDefs) && to >= 0 && to < len(dc1DungeonDefs[e.number].files) {
			file = dc1DungeonDefs[e.number].files[to]
		} else {
			file=fmt.Sprintf("%s_%02d.dan",strings.TrimSuffix(file,"_00.dan"),to)
		}
	}
	b,err:=s.read("dan",file)
	if err!=nil { return err }
	next,err:=parseDungeonFloor(b,d.sequel,to)
	if err!=nil { return err }
	dest, ok := d.landing(next, cell)
	if !ok {
		return fmt.Errorf("kaguya: %s: invalid floor transition at %d", file, cell)
	}
	d.visited[cell] = true
	s.rememberFloor()
	m:=e.levels[e.floorKey(to)]
	next.visited,next.fired=m.visited,m.fired
	next.x, next.y, next.dir = dest%30, dest/30, d.dir
	next.texture,next.markers,next.tiles=d.texture,d.markers,d.tiles
	next.symbols = d.symbols
	next.controls,next.view=d.controls,d.view
	s.dungeon=next
	return s.showDungeon()
}

func (s *Session) enterCell(j int) (core.Step,error) {
	e,d:=s.expedition,s.dungeon
	kind:=d.cells[j]
	d.activateSwitch(j)
	if kind == 3 || kind == 9 || kind == 10 {
		to:=d.level-1
		if kind != 9 { to = d.level+1 }
		if err:=s.changeLevel(to,j);err!=nil { return s.fail(err) }
		if kind == 3 {
			dst := s.dungeon.y*30 + s.dungeon.x
			if s.dungeon.cells[dst] != 2 {
				return s.enterCell(dst)
			}
		}
		return s.step,nil
	}
	if (d.sequel && kind==5 || !d.sequel && kind==6) && d.teleport(j) {
		j=d.y*30+d.x
		kind=d.cells[j]
	}
	// 两张支线图没有反向出口，顶层唯一的事件格承担通关调度。
	exit := kind == 21 && d.event[j] == -1 ||
		kind == 14 && d.level == 0 && (e.number == 20 || e.number == 27)
	if d.sequel && (kind == 21 || exit) && (!exit || d.fired[j]) {
		return s.expeditionAction(dcTown)
	}
	if !d.fired[j] {
		var script string
		if d.sequel {
			switch {
			case e.number>=40 && e.number<=63 && exit:
				// 地图名中的章号和任务号与 Q 脚本对应。双事件格的第二段
				// 也可能在反向出口上，不能按普通迷宫的 boss_d 编号查找。
				stem:="q"+strings.TrimSuffix(strings.TrimPrefix(e.file,"map_quest_"),".dan")
				script=stem+"_02"
				if !s.arcs["scr"].Has(script+".scr") || e.questComplete(stem) {
					return s.expeditionAction(dcTown)
				}
			case exit:
				script = fmt.Sprintf("boss_d_%03d", e.number)
				if !s.arcs["scr"].Has(script+".scr") {
					script = fmt.Sprintf("clear_d_%03d", e.number)
					if e.number == 37 { script = "d_037_02" }
					if s.arcs["scr"].Has(script+".scr") { return s.clearDungeon(script) }
					return s.expeditionAction(dcTown)
				}
			case kind==13 || kind==14:
				script=sequelCellScript(e.number,d.target[j])
				// 主线的 BOSS/CLEAR 是相邻的两个调度点，统一在出口
				// 走带续点的结算路径。追加迷宫没有这种出口，13 号格
				// 直接调用 EX 战斗脚本，战斗胜利后在原地继续。
				if strings.HasPrefix(script,"boss_d_") || strings.HasPrefix(script,"clear_d_") {
					script=""
				}
				if strings.HasPrefix(script,"q") && e.number<40 {
					// 主地图也有附属任务点，未接取前不触发交付。
					var ch,task int
					if _,err:=fmt.Sscanf(script,"q%02d_%02d_",&ch,&task);err==nil && ch>=1 && ch<=5 {
						id:=[...]int{0,0,8,19,28,39}[ch]+task
						if id>=len(e.quests) || e.quests[id].phase!=2 { script="" }
					}
				}
			case kind == 11:
				if d.target[j]>=0 && e.changeStock(d.target[j],1) { d.fired[j]=true }
			}
		} else {
			switch kind {
			case 12:
				if !strings.Contains(e.file,"r_") {
					script=e.eventName(d.event[j])
				}
			case 4:
				for i:=range e.party {
					p:=&e.party[i]
					if p.hp>0 { p.hp=max(1,p.hp-d.event[j]) }
				}
			}
		}
		if script!="" && s.arcs["scr"].Has(script+".scr") {
			if !strings.HasPrefix(script,"boss_d_") && !(d.sequel && d.arg[j]==3) { d.fired[j]=true }
			return s.chooseLinkPlace(storyButton{file:script})
		}
	}
	e.steps++
	if e.steps>=24 && kind==2 {
		e.steps=0
		if err:=s.beginEncounter(false);err!=nil { return s.fail(err) }
		return s.step,nil
	}
	d.render()
	e.text=e.text[:0]
	s.walkText()
	s.down,s.focus,s.dirty=false,"",true
	return s.step,nil
}
