package classic

import (
	"fmt"
	"math/rand/v2"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// encounter 占有等待选择状态。只有结算胜利才允许解释器越过
// 0x54 的阻塞点，逃走和战败不能落入 CLEAR 或下一场首领脚本。
type encounter struct {
	choice skillChoice
	boost [9][8]int
	protect [9]protection
	enemies []battleEnemy
	target int
	boss bool
	id, hp, maxHP, power, defense, turn int
	row, bossNo, rewardExp, rewardGold int
	art *format.Image
	commands []storyButton
	before []dungeonMember
	potions int
}

func (s *Session) beginEncounter(boss bool) error {
	if s.rpgNative != nil {
		if boss {
			if !s.rpgNative.dc2 {
				_, err := s.beginRPGRowBattle(int(s.vars[13]))
				return err
			}
			_, err := s.beginRPGForceBoss(int(s.vars[85]))
			return err
		}
		_, err := s.beginRPGFloorBattle(false, -1)
		return err
	}
	e:=s.expedition
	f:=&encounter{boss:boss, before:append([]dungeonMember(nil),e.party...),potions:e.potions}
	// 剧情战编号由战前赋值指令传入。两代使用不同变量区。
	f.id=e.number
	resource:=""
	if boss && e.sequel {
		f.id=int(s.vars[85])
		if f.id<=0 { f.id=e.number }
		resource=fmt.Sprintf("en_b_%03d",f.id)
	} else if boss {
		f.id=int(s.vars[13])+1
		resource=fmt.Sprintf("enemy_%02d",f.id)
	} else if e.sequel {
		prefix:=fmt.Sprintf("en_%03d_",min(100,(e.number-1)*3+rand.IntN(3)+1))
		for _,name:=range s.arcs["parts"].Names() {
			if strings.HasPrefix(strings.ToLower(name),prefix) {
				resource=strings.TrimSuffix(strings.ToLower(name),".parts")
				break
			}
		}
	} else {
		resource=fmt.Sprintf("enemy_%02d",min(134,7+4*(e.chapter-1)+rand.IntN(3)))
	}
	// 战斗对象与剧情脚本隔离。攻击与成长系数仍待逐版核对，
	// 不把演算用的临时数值写入剧情寄存器或原盘 ENV。
	f.maxHP=(18+e.number*5)*len(e.party)
	f.power=9+e.number*2
	if boss { f.maxHP*=5;f.power+=5 }
	f.hp=f.maxHP
	if art:=s.partFrames(resource,0,0);len(art)>0 {
		f.art=placed(art[0],(800-art[0].Width)/2,max(0,(500-art[0].Height)/2))
	}
	for i,key:=range []string{"attack","skill","defence","item","escape","auto"} {
		if e.sequel {
			v:=s.partFrames("battle_command_"+key,0,0)
			if len(v)==0 { continue }
			b:=storyButton{place:dcFight+i,normal:placed(v[0],16,260+i*30)}
			if len(v)>1 { b.over=placed(v[1],16,260+i*30) }
			f.commands=append(f.commands,b)
		}
	}
	e.fight=f
	return s.battlePage()
}

func (s *Session) retryBattle() error {
	e:=s.expedition
	if e.fight==nil { return bad }
	f:=e.fight
	copy(e.party,f.before)
	e.potions=f.potions
	e.inventory[e.potionID()]=f.potions
	f.hp,f.turn,f.target=f.maxHP,0,0
	f.boost=[9][8]int{}
	f.protect=[9]protection{}
	for i:=range f.enemies {
		f.enemies[i].weak,f.enemies[i].melt=0,0
		f.enemies[i].hp=f.enemies[i].fact.hp }
	return s.battlePage()
}

func (s *Session) battlePage() error {
	e:=s.expedition
	f:=e.fight
	if s.dungeon != nil {
		if err:=s.directPage(s.dungeon.view);err!=nil { return err }
	} else {
		// 剧情内直接触发的战斗没有迷宫底图时，用战斗背景部件或素色底创建页面。
		var bg *format.Image
		for _, key := range []string{"battle_bg", "battle_back", "map_dungeon"} {
			if v := s.partFrames(key, 0, 0); len(v) > 0 {
				bg = v[0]
				break
			}
		}
		if bg == nil {
			bg = &format.Image{Width: s.info.Width, Height: s.info.Height, Pix: make([]byte, max(1, s.info.Width*s.info.Height*4))}
		}
		if err := s.directPage(bg); err != nil {
			return err
		}
	}
	s.world.dungeon=true
	e.begin("battle")
	if f.art!=nil { s.world.decor=append(s.world.decor,f.art) }
	if e.sequel {
		if w:=s.partFrames("battle_command_window",0,0);len(w)>0 {
			s.world.decor=append(s.world.decor,placed(w[0],8,233))
		}
	}
	labels:=[]string{"攻撃","スキル","防御","アイテム","逃走","オート"}
	if len(f.commands)==len(labels) {
		for i,b:=range f.commands { s.addMapButton(b,labels[i]) }
	} else {
		for i,label:=range labels { s.dungeonButton(dcFight+i,"",label,30,218+39*i,135,36) }
	}
	s.drawFormation(f)
	s.battleText()
	return nil
}

func (s *Session) battleText() {
	e:=s.expedition
	f:=e.fight
	e.text=e.text[:0]
	if len(f.commands)!=6 {
		for i,label:=range []string{"攻撃","スキル","防御","アイテム","逃走","オート"} {
			e.label(36,244+39*i,18,label)
		}
	}
	if len(f.enemies)>0 { e.enemyText() } else { e.label(300,42,20,fmt.Sprintf("HP %d / %d",f.hp,f.maxHP)) }
	e.label(30,195,17,fmt.Sprintf("TURN %d",f.turn+1))
	for j,p:=range e.party {
		x:=20+155*j
		e.label(x,508,17,p.name)
		e.label(x,538,16,fmt.Sprintf("HP %d/%d",p.hp,p.maxHP))
		e.label(x,563,16,fmt.Sprintf("MP %d/%d",p.mp,p.maxMP))
	}
}

func (e *expedition) weakest() int {
	best:=-1
	for i,p:=range e.party {
		if p.hp>0 && (best<0 || p.hp*e.party[best].maxHP<e.party[best].hp*p.maxHP) {
			best=i
		}
	}
	return best
}

func (e *expedition) round(command int) {
	f:=e.fight
	items:=e.goods()
	spent:=-1
	if command==3 {
		spent=e.weakest()
		if spent<0 || !e.heal(spent) { return }
	}
	if command==6 { spent=f.choice.caster }
	f.turn++
	for i:=range e.party {
		if f.hp==0 { return }
		p:=&e.party[i]
		if p.hp<=0 || command==2 || i==spent { continue }
		if command==5 && e.autoCast(i) { continue }
		hit, _ := p.equippedStats(items)
		hit+=hit*f.boost[i][1]/100
		crit:=f.boost[i][7]
		if e.sequel && p.gear[4]==193 { crit+=20 }
		if crit>0 && rand.IntN(100)<crit { hit*=2 }
		if len(f.enemies)>0 {
			f.strike(hit)
			if f.hp==0 { return }
			continue
		}
		f.hp=max(0,f.hp-max(1,hit-max(0,f.defense/4)+rand.IntN(5)-2))
		if f.hp==0 { return }
	}
	if len(f.enemies)>0 {
		for _,v:=range f.enemies {
			if v.hp>0 { e.retaliate(v.fact.atk*(100-v.weak)/100,command==2) }
		}
	} else { e.retaliate(f.power,command==2) }
	// 防御持续时间按整轮扣减，多个敌人的反击共享同一轮。
	for i:=range f.protect {
		if f.protect[i].rounds>0 { f.protect[i].rounds-- }
	}
	e.pendantRecovery()
}

func (s *Session) battleCommand(cmd int) (core.Step,error) {
	e:=s.expedition
	f:=e.fight
	if f==nil || cmd<0 || cmd>6 { return s.fail(bad) }
	if cmd==1 { return s.skillPage(0) }
	if cmd==6 && !e.cast(f.choice) { return s.step,nil }
	if cmd==4 {
		if f.boss { return s.step,nil }
		e.fight=nil
		// 逃离普通遇敌后继续探索，探索本身的脚本续点仍有效。
		return s.expeditionAction(dcResume)
	}
	for n:=0;n<128;n++ {
		e.round(cmd)
		if f.hp==0 { return s.battleWon() }
		if e.weakest()<0 {
			e.begin("defeat")
			s.options=nil
			s.world.buttons=nil
			s.dungeonButton(dcRetry,"","再挑戦",230,400,150,48)
			s.dungeonButton(dcTitle,"","タイトル",416,400,150,48)
			s.dirty=true
			return s.step,nil
		}
		if cmd!=5 { break }
	}
	if err:=s.battlePage();err!=nil { return s.fail(err) }
	s.dirty=true
	return s.step,nil
}

func (s *Session) battleWon() (core.Step,error) {
	e,d:=s.expedition,s.dungeon
	f:=e.fight
	if f==nil || f.hp!=0 { return s.fail(bad) }
	e.fight=nil
	gold, xp := f.rewardGold, f.rewardExp
	if len(f.enemies)==0 && gold <= 0 { gold = f.maxHP/3 }
	if len(f.enemies)==0 && xp <= 0 { xp = f.maxHP / max(1, len(e.party)) }
	e.purse += gold
	if s.rpgNative != nil && s.rpgNative.dc2 { s.vars[95] = int32(e.purse) }
	for i:=range e.party {
		p:=&e.party[i]
		if p.hp==0 { continue }
		e.award(p,xp)
	}
	// 24 个独立出口脚本在战斗后只有 0x54(0,1) 和结束指令。
	// 已站在出口时再恢复该探索续点会反复触发同一个首领。
	// 连战剧情和普通事件不匹配这组文件名，仍恢复原调用点。
	if f.boss && e.sequel && d!=nil && s.file==fmt.Sprintf("boss_d_%03d.scr",e.number) {
		file:=fmt.Sprintf("clear_d_%03d",e.number)
		if arc:=s.arcs["scr"]; arc!=nil && arc.Has(file+".scr") {
			step,err:=s.clearDungeon(file)
			if err==nil {
				s.rpgContFile,s.rpgContPC,s.rpgContPending="",0,false
			}
			return step,err
		}
	}
	if s.rpgNative != nil {
		if f.boss && s.resumeRPGContinuation() {
			s.dirty = true
			return s.step, nil
		}
		if !f.boss {
			if s.dungeon != nil { return s.expeditionAction(dcResume) }
			if err := s.showTown(); err != nil { return s.fail(err) }
			return s.step, nil
		}
	}
	if !f.boss { return s.expeditionAction(dcResume) }
	if d != nil {
		d.fired[d.y*30+d.x]=true
	}
	// 初代的胜利后续写在调用指令之后，可能紧接第二次剧情战。
	s.world,s.options=nil,nil
	s.step,s.dirty=core.StepContinue,true
	return s.step,nil
}
