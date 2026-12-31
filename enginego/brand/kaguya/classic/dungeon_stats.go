package classic

import "strings"

type dungeonStats struct {
	groups *floorGroups
	items []dungeonGoods
	members []dungeonMember
	starts map[string]dungeonStart
	curves []dungeonGrowth
}

type dungeonGrowth struct {
	stats [7]int
	exp [52]int
}

// 原程序按角色保存累计经验值，索引 51 是 50 级以后的固定增量。
// 续作的九个指针指向同一张表，不能按相邻的初代遗留表顺序读取。
func (g *dungeonGrowth) threshold(level int) int {
	if level>=50 { return g.exp[50]+(level-49)*g.exp[51] }
	return g.exp[level+1]
}

func (s *Session) dungeonStatsFrom(p program) *dungeonStats {
	if s.arcs["dan"]==nil { return nil }
	base,delta,curves:=uint32(0x582348),uint32(0x582a18),uint32(0x582aa4)
	n,stride,step:=5,140,28
	if s.hasParts("town_dungeon_select_bg") {
		base,delta,curves=0x6863b8,0x6867a8,0x6868ec
		n,stride,step=9,112,36
	}
	ptrs:=p.at(curves)
	if len(ptrs)<4*n { return nil }
	t:=&dungeonStats{curves:make([]dungeonGrowth,n)}
	for j:=range n {
		at:=base+uint32(stride*j)
		r,d:=p.at(at),p.at(delta+uint32(step*j))
		xp:=p.at(le.Uint32(ptrs[4*j:]))
		if len(r)<stride || len(d)<step || len(xp)<208 { return nil }
		m:=dungeonMember{name:strings.TrimSpace(p.name(at)),level:num(r[4:]),xp:num(r[8:]),
			maxHP:num(r[16:]),maxMP:num(r[20:]),attack:num(r[24:]),defense:num(r[28:]),memberID:j,magicAttack:num(r[32:])}
		if m.name=="" || m.level<1 || m.level>99 || m.xp<0 { return nil }
		for _,v:=range []int{m.maxHP,m.maxMP,m.attack,m.defense} {
			if v<1 || v>9999 { return nil }
		}
		m.hp,m.mp=m.maxHP,m.maxMP
		g:=&t.curves[j]
		for i:=range g.stats {
			g.stats[i]=num(d[i*4:])
			if g.stats[i]<0 || g.stats[i]>999 { return nil }
		}
		for i:=range g.exp {
			g.exp[i]=num(xp[i*4:])
			if g.exp[i]<0 || i>=2 && i<=50 && g.exp[i]<=g.exp[i-1] { return nil }
		}
		if g.exp[51]==0 { return nil }
		t.members=append(t.members,m)
	}
	if n == 5 {
		t.starts = make(map[string]dungeonStart, len(dc1NativeStarts))
		for k, v := range dc1NativeStarts {
			t.starts[k] = v
		}
		t.items = dc1NativeItems
		t.groups = p.firstFloorGroups()
	} else {
		t.items = dc2NativeItems
	}
	return t
}

func (e *expedition) award(p *dungeonMember,xp int) {
	p.xp+=xp
	if e.stats==nil {
		for p.level<99 && p.xp>=p.level*35 {
			p.xp-=p.level*35
			p.level++
			p.maxHP+=9
			p.hp+=9
			p.maxMP+=2
			p.attack+=3
			p.defense++
		}
		return
	}
	g:=&e.stats.curves[p.memberID]
	for p.level<99 && p.xp>=g.threshold(p.level) {
		p.level++
		p.maxHP+=g.stats[0]
		p.hp+=g.stats[0]
		p.maxMP+=g.stats[1]
		p.mp+=g.stats[1]
		p.attack+=g.stats[2]
		p.defense+=g.stats[3]
	}
}
