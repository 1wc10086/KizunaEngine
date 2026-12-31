package classic

import (
	"fmt"
	"math/rand/v2"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

const dcTarget = 820

type battleEnemy struct {
	fact *rpgEnemyFact
	hp, weak, melt int
	image *format.Image
	x,y,width,height int
}

// 初代一行最多三种敌人，每种各抽一次数量。续作四个位置分别引用
// 敌人编号，重复编号共用图片，但血量和行动必须独立。
func firstFormation(row [3][3]int) []*rpgEnemyFact {
	var out []*rpgEnemyFact
	for _,v:=range row {
		if v[0]<0 || v[0]>=len(dc1NativeEnemies) || v[1]<1 { continue }
		n:=v[1]
		if v[2]>n { n+=rand.IntN(v[2]-n+1) }
		for range n { out=append(out,&dc1NativeEnemies[v[0]]) }
	}
	return out
}

func secondFormation(row [4]int) []*rpgEnemyFact {
	var out []*rpgEnemyFact
	for _,id:=range row {
		if id>=0 && id<len(dc2NativeEnemies) { out=append(out,&dc2NativeEnemies[id]) }
	}
	return out
}

func (f *encounter) populate(facts []*rpgEnemyFact) {
	for _,v:=range facts {
		if v==nil || v.hp<=0 { continue }
		f.enemies=append(f.enemies,battleEnemy{fact:v,hp:v.hp})
		f.maxHP+=v.hp
		f.rewardGold+=max(0,v.gold)
		f.rewardExp+=max(0,v.exp)
	}
	f.hp=f.maxHP
}

func (s *Session) arrangeEnemies(f *encounter) {
	cols:=min(4,len(f.enemies))
	rows:=(len(f.enemies)+cols-1)/cols
	height:=436/rows
	cache:=make(map[string]*format.Image)
	for j:=range f.enemies {
		v:=&f.enemies[j]
		row:=j/cols
		width:=606/min(cols,len(f.enemies)-row*cols)
		v.x,v.y,v.width,v.height=182+j%cols*width,28+row*height,width,height
		key:=v.fact.image
		if key=="" { continue }
		if im:=cache[key];im!=nil && im.Width<=width { v.image=im; continue }
		var im *format.Image
		if a:=s.partFrames(key,0,0); len(a)>0 { im=a[0] } else { im=s.dungeonImage("parts",key) }
		if im==nil || im.Width<1 || im.Height<1 { continue }
		scale:=min(1000,(width-6)*1000/im.Width,(height-40)*1000/im.Height)
		if scale<1000 {
			src:=gfx.Surface{W:im.Width,H:im.Height,Pix:im.Pix}
			dst:=src.Scale(max(1,im.Width*scale/1000),max(1,im.Height*scale/1000),true)
			im=&format.Image{Width:dst.W,Height:dst.H,Pix:dst.Pix}
		}
		v.image,cache[key]=im,im
	}
}

// 场景只保存活着的敌人。固定阵位保留空位，避免击倒一个目标后
// 后面的目标突然移到手指下面。选择目标本身不消耗回合。
func (s *Session) drawFormation(f *encounter) {
	for i,v:=range f.enemies {
		if v.hp==0 { continue }
		if v.image!=nil {
			im:=*v.image
			im.OffsetX,im.OffsetY=v.x+(v.width-im.Width)/2,v.y+v.height-im.Height
			s.world.decor=append(s.world.decor,&im)
		}
		s.dungeonButton(dcTarget+i,"",v.fact.name,v.x,v.y,v.width,v.height)
	}
}

func (s *Session) selectTarget(i int) (core.Step,error) {
	f:=s.expedition.fight
	if f!=nil && i>=0 && i<len(f.enemies) && f.enemies[i].hp>0 {
		f.target=i
		s.battleText()
		s.dirty=true
	}
	return s.step,nil
}

func (e *expedition) enemyText() {
	f:=e.fight
	for i,v:=range f.enemies {
		if v.hp<=0 { continue }
		mark:=""
		if f.target==i { mark="▶ " }
		e.label(v.x,v.y,14,mark+v.fact.name)
		e.label(v.x,v.y+18,14,fmt.Sprintf("HP %d/%d",v.hp,v.fact.hp))
	}
}

func (f *encounter) strike(power int) {
	v:=&f.enemies[f.target]
	damage:=min(v.hp,max(1,power-max(0,v.fact.def*(100-v.melt)/400)+rand.IntN(5)-2))
	v.hp-=damage
	f.hp-=damage
	if v.hp==0 && f.hp>0 {
		for i,next:=range f.enemies {
			if next.hp>0 { f.target=i; break }
		}
	}
}

// 续作 0x47b430 的随机单体分支先查魔呼び，再从剩余目标中等概率抽取。
// 两次遍历不能合并，否则排在前面的魔除け会提前消耗随机数。
// 每个敌人行动时重新选人，上一击倒下的队员不能继续吸引攻击。
func (e *expedition) retaliationTarget(draw func(int) int) int {
	if len(e.party)==0 { return -1 }
	if !e.sequel {
		first:=draw(len(e.party))
		for i:=range e.party {
			j:=(first+i)%len(e.party)
			if e.party[j].hp>0 { return j }
		}
		return -1
	}
	var candidates [5]int
	active:=e.party[:min(len(e.party),len(candidates))]
	for i:=range active {
		p:=&active[i]
		if p.hp>0 && p.gear[4]==195 && draw(100)<30 { return i }
	}
	n:=0
	for i:=range active {
		p:=&active[i]
		if p.hp<=0 || (p.gear[4]==194 && draw(100)<30) { continue }
		candidates[n]=i
		n++
	}
	// 0x47b6d2 保留初始值 -1，不能重新抽回刚被排除的目标。
	if n==0 { return -1 }
	return candidates[draw(n)]
}

func (e *expedition) retaliate(power int,guard bool) {
	i:=e.retaliationTarget(rand.IntN)
	if i<0 { return }
	p:=&e.party[i]
	_,defense:=p.equippedStats(e.goods())
	defense+=defense*e.fight.boost[i][4]/100
	damage:=max(1,power+rand.IntN(5)-2-defense/2)
	if guard { damage=(damage+1)/2 }
	damage=e.fight.protectedDamage(i,damage)
	p.hp=max(0,p.hp-damage)
}

// 0x46b690、0x46b7a0 读取本人的上限，按 10% 恢复，不能复活。
func (e *expedition) pendantRecovery() {
	if !e.sequel { return }
	for i:=range e.party {
		p:=&e.party[i]
		if p.hp<=0 { continue }
		switch p.gear[4] {
		case 200: p.hp=min(p.maxHP,p.hp+p.maxHP/10)
		case 201: p.mp=min(p.maxMP,p.mp+p.maxMP/10)
		}
	}
}
