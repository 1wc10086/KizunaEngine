package classic

import (
	"fmt"
	"math/rand/v2"

	"kizuna/enginego/core"
)

const dcSkill = 1400

// 两代的目标编码不同，在入表时统一为初代的单人、全队、单体、同组和全体。
type combatSkill struct {
	name string
	mp, kind, target, power, spread int
}

type skillChoice struct {
	caster, ally, rank int
	spell combatSkill
}

func (e *expedition) skillCost(p *dungeonMember, v combatSkill) int {
	if e.sequel && p.gear[4]==192 { return max(1,v.mp-v.mp/2) }
	return v.mp
}

func (e *expedition) magic(p *dungeonMember) int {
	id:=p.memberID
	value:=p.attack
	if e.stats!=nil && id>=0 && id<len(e.stats.curves) && id<len(e.stats.members) {
		base:=e.stats.members[id]
		value=base.magicAttack+max(0,p.level-base.level)*e.stats.curves[id].stats[4]
	}
	if e.sequel { return min(999,max(0,value+accessoryMagic(p.gear[4]))) }
	return value
}

// 施法和选择目标分开。取消、MP 不足、复活选到活人时都不推进回合。
func (s *Session) skillPage(id int) (core.Step,error) {
	e:=s.expedition
	f:=e.fight
	if f==nil { return s.step,nil }
	c:=&f.choice
	var buf [20]combatSkill
	switch {
	case id==99:
		if err:=s.battlePage();err!=nil { return s.fail(err) }
		s.dirty=true
		return s.step,nil
	case id==0:
		*c=skillChoice{caster:e.weakest(),ally:-1}
	case id>=1 && id<=5:
		if id>len(e.party) || e.party[id-1].hp<=0 { return s.step,nil }
		c.caster=id-1
		c.spell=combatSkill{}
	case id>=70 && id<80 && e.sequel:
		c.rank=id-70
		c.spell=combatSkill{}
	case id>=10 && id<60:
		spells:=e.availableMoves(c,buf[:0])
		if id-10>=len(spells) { return s.step,nil }
		c.spell=spells[id-10]
		c.ally=-1
		if c.spell.target!=1 { return s.battleCommand(6) }
	case id>=60 && id<65 && c.spell.target==1:
		c.ally=id-60
		return s.battleCommand(6)
	default:
		return s.step,nil
	}
	if c.caster<0 { return s.step,nil }
	e.begin("skills")
	s.options,s.world.buttons,s.world.decor=nil,nil,nil
	for i,p:=range e.party {
		mark:=""
		if i==c.caster { mark="▶" }
		s.dungeonButton(dcSkill+1+i,"",fmt.Sprintf("%s%s %dMP",mark,p.name,p.mp),i*158,4,158,40)
	}
	if c.spell.target==1 {
		for i,p:=range e.party {
			s.dungeonButton(dcSkill+60+i,"",fmt.Sprintf("%s HP %d/%d",p.name,p.hp,p.maxHP),240,80+i*60,320,48)
		}
	} else {
		for i,v:=range e.availableMoves(c,buf[:0]) {
			s.dungeonButton(dcSkill+10+i,"",fmt.Sprintf("%s  %d",v.name,e.skillCost(&e.party[c.caster],v)),5+265*(i/14),52+i%14*34+skillOffset(e.sequel,i),263,33)
		}
		if e.sequel {
			for i:=range 10 {
				mark:=""
				if i==c.rank { mark="▶" }
				s.dungeonButton(dcSkill+70+i,"",fmt.Sprintf("%sLv.%d",mark,i+1),330+i%5*90,80+i/5*48,89,44)
			}
		}
	}
	s.dungeonButton(dcSkill+99,"","戻る",620,540,160,44)
	s.dirty=true
	return s.step,nil
}

func (e *expedition) cast(c skillChoice) bool {
	f,v:=e.fight,c.spell
	if c.caster<0 || c.caster>=len(e.party) || v.mp<=0 { return false }
	p:=&e.party[c.caster]
	cost:=e.skillCost(p,v)
	if p.hp<=0 || p.mp<cost { return false }
	applied:=false
	if v.target<=3 {
		for j:=range e.party {
			if v.target==3 && j!=c.caster || v.target==1 && j!=c.ally { continue }
			a:=&e.party[j]
			if (a.hp==0)!=(v.kind==19) { continue }
			switch v.kind {
			case 24:
				f.protect[j]=protection{v.power,max(1,v.spread)}
			case 1,3,4,7:
				f.boost[j][v.kind]=v.power
			case 17:
				if a.hp>=a.maxHP { continue }
				h:=v.power
				if e.sequel {
					// 0x46bf79 将 9999 当作满回复标志，低魔攻时也应补满。
					if h>=9999 { h=a.maxHP } else { h=h*e.magic(p)/100 }
				}
				if v.spread>0 { h+=rand.IntN(2*v.spread+1)-v.spread }
				if h<0 { h=a.maxHP }
				a.hp=min(a.maxHP,a.hp+max(1,h))
			case 19:
				a.hp=max(1,a.maxHP*v.power/100)
				if e.sequel && v.spread>0 { a.mp=min(a.maxMP,a.mp+a.maxMP*v.spread/100) }
			default:
				continue
			}
			applied=true
		}
	} else if len(f.enemies)>0 {
		// 先固定本次施法的目标。击杀时自动移向下一个敌人不能扩大范围。
		target:=f.target
		group:=f.enemies[target].fact
		atk,_:=p.equippedStats(e.goods())
		for j:=range f.enemies {
			b:=&f.enemies[j]
			if b.hp==0 || v.target==4 && j!=target || v.target==5 && b.fact!=group { continue }
			switch v.kind {
			case 9: b.weak=v.power
			case 10: b.melt=v.power
			default:
				hit:=e.magic(p)*(100+f.boost[c.caster][3])/100
				if v.kind==23 { hit=atk*(100+f.boost[c.caster][1])/100 }
				if e.sequel { hit+=hit*v.power/100 } else { hit+=v.power }
				f.target=j
				f.strike(hit)
			}
			applied=true
		}
		if f.enemies[target].hp>0 { f.target=target }
	}
	if applied { p.mp-=cost }
	return applied
}

func (e *expedition) autoCast(i int) bool {
	p:=&e.party[i]
	c:=skillChoice{caster:i}
	if !e.sequel {
		// 首领战优先降低敌方攻击。效果记录在阵位上，同组施法一次
		// 即可，避免五名成员在同一回合重复消耗 MP。
		f:=e.fight
		if f.boss && len(f.enemies)>0 && f.enemies[f.target].weak==0 {
			c.spell=firstSpells[8]
			if e.cast(c) { return true }
		}
		for j,a:=range e.party {
			if a.hp==0 {
				c.ally,c.spell=j,firstSpells[16]
				if e.cast(c) { return true }
			}
		}
	}
	if !e.sequel && e.fight.boss && e.fight.boost[i][1]==0 {
		c.spell=firstSpells[1]
		if e.cast(c) { return true }
	}
	c.ally=e.weakest()
	if c.ally>=0 && e.party[c.ally].hp*2<e.party[c.ally].maxHP {
		c.spell=firstSpells[11]
		if e.sequel { c.spell=secondSpells[0][4] }
		if e.cast(c) { return true }
	}
	n:=0
	for _,v:=range e.fight.enemies { if v.hp>0 { n++ } }
	atk,_:=p.equippedStats(e.goods())
	if !e.sequel {
		if n>1 { c.spell=firstSpells[19] } else { c.spell=firstSpells[17] }
		if n==1 && e.magic(p)+c.spell.power<=atk*(100+e.fight.boost[i][1])/100 { return false }
	} else {
		k:=0
		if e.magic(p)>atk { k=2 }
		if n>1 && p.mp>=e.skillCost(p,secondSpells[0][k+1]) { k++ }
		c.spell=secondSpells[0][k]
	}
	return e.cast(c)
}

// 续作右栏上方是两排等级按钮。避开它们，避免技能热区吞掉等级切换。
func skillOffset(sequel bool, index int) int {
	if sequel && index>=14 { return 132 }
	return 0
}
