package classic

import (
	"math/rand/v2"

	"kizuna/enginego/core"
)

func (s *Session) startNativeRPGFight(boss bool, facts []*rpgEnemyFact, row, bossNo int) error {
	e:=s.initExpedition(s.rpgNative.dc2)
	f:=&encounter{boss:boss,id:row,row:row,bossNo:bossNo,
		before:append([]dungeonMember(nil),e.party...),potions:e.potions}
	f.populate(facts)
	if len(f.enemies)==0 { return bad }
	s.arrangeEnemies(f)
	for i, key := range []string{"attack", "skill", "defence", "item", "escape", "auto"} {
		if e.sequel {
			v := s.partFrames("battle_command_"+key, 0, 0)
			if len(v) == 0 {
				continue
			}
			b := storyButton{place: dcFight + i, normal: placed(v[0], 16, 260+i*30)}
			if len(v) > 1 {
				b.over = placed(v[1], 16, 260+i*30)
			}
			f.commands = append(f.commands, b)
		}
	}
	e.fight = f
	return s.battlePage()
}

func (s *Session) beginRPGRowBattle(row int) (core.Step, error) {
	e := s.expedition
	if e == nil {
		e = s.initExpedition(false)
	}
	if row < 0 || row >= len(dc1StoryEncRows) {
		return s.fail(bad)
	}
	err:=s.startNativeRPGFight(true,firstFormation(dc1StoryEncRows[row]),row,-1)
	return s.step, err
}

func (s *Session) beginRPGForceBoss(bossNo int) (core.Step, error) {
	e := s.expedition
	if e == nil {
		e = s.initExpedition(true)
	}
	if bossNo < 0 || bossNo >= len(dc2BossEncounters) {
		return s.fail(bad)
	}
	err:=s.startNativeRPGFight(true,secondFormation(dc2BossEncounters[bossNo]),bossNo,bossNo)
	return s.step, err
}

func (s *Session) beginRPGFloorBattle(boss bool, mode int) (core.Step, error) {
	e := s.expedition
	if e == nil {
		e = s.initExpedition(s.rpgNative.dc2)
	}
	if !e.sequel {
		var picks []dc1EncPick
		if e.stats!=nil && e.stats.groups!=nil && e.number>0 && e.number<len(e.stats.groups.index) {
			g:=e.stats.groups
			if mode<0 && s.dungeon!=nil && s.dungeon.level>=0 && s.dungeon.level<len(g.index[e.number]) {
				mode=g.index[e.number][s.dungeon.level]
			}
			if mode>=0 && mode<len(g.rows) { picks=g.rows[mode] }
		}
		if len(picks)==0 {
			picks=dc1EncounterModes[min(len(dc1EncounterModes)-1,max(0,mode))]
		}
		total := 0
		for _, p := range picks {
			if p.weight > 0 {
				total += p.weight
			}
		}
		if total <= 0 {
			return s.beginRPGRowBattle(0)
		}
		r := rand.IntN(total)
		chosen := picks[len(picks)-1]
		for _, p := range picks {
			if p.weight <= 0 {
				continue
			}
			if r < p.weight {
				chosen = p
				break
			}
			r -= p.weight
		}
		err:=s.startNativeRPGFight(boss,firstFormation(chosen.triples),-1,-1)
		return s.step, err
	}

	// DC2：从当前地图的 floor_data 中选一组遇敌权重和组号，再经 0x68e610 视觉组映射到敌人记录。
	mapIdx := e.number
	if v := int(s.vars[37]); v >= 1 && v < len(dc2MapDefs) {
		mapIdx = v
	}
	if mapIdx < 1 || mapIdx >= len(dc2MapDefs) || len(dc2MapDefs[mapIdx].floors) == 0 {
		return s.beginRPGForceBoss(1)
	}
	fls := dc2MapDefs[mapIdx].floors
	fi := -1
	if s.dungeon != nil {
		if s.dungeon.level >= 0 && s.dungeon.level < len(fls) {
			fi = s.dungeon.level
		} else if s.dungeon.floorLabel-1 >= 0 && s.dungeon.floorLabel-1 < len(fls) {
			fi = s.dungeon.floorLabel - 1
		}
	}
	if fi < 0 {
		fi = 0
	}
	fl := fls[fi]
	// 第 26 图的五组全部是 -1。事件专用楼层走满步数后仍留在
	// 探索界面，不能进入空战斗，也不能消费挂起的剧情续点。
	if !fl.hasEncounter() && !boss && s.dungeon!=nil {
		if err:=s.showDungeon(); err!=nil { return s.fail(err) }
		return s.step,nil
	}
	// weights 为前 5 个累计百分比阈值（若非单调则回退到非负权重和）。
	monotonic := true
	prev := 0
	for k := 0; k < 5; k++ {
		if fl.weights[k] < prev {
			monotonic = false
		}
		prev = max(prev, fl.weights[k])
	}
	pick := -1
	if monotonic {
		r := rand.IntN(100) + 1
		for k := 0; k < 5; k++ {
			w := min(100, max(0, fl.weights[k]))
			if w > 0 && r <= w {
				pick = k
				break
			}
		}
	}
	if pick < 0 {
		pick = rand.IntN(5)
	}
	for offset:=0;offset<5;offset++ {
		g:=fl.groups[(pick+offset)%5]
		if g<0 || g>=len(dc2VisualGroups) { continue }
		facts:=secondFormation(dc2VisualGroups[g])
		if len(facts)==0 { continue }
		err:=s.startNativeRPGFight(boss,facts,g,-1)
		return s.step,err
	}
	return s.fail(bad)
}

func (fl dc2FloorEnc) hasEncounter() bool {
	for i,g:=range fl.groups {
		if fl.weights[i]>0 && g>=0 && g<len(dc2VisualGroups) { return true }
	}
	return false
}
