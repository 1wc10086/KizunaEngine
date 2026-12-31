package classic

// 初代每个地图的楼层记录是一对 DWORD，后者索引遇敌表。
// 同一迷宫可以跨层共用编组，也可每层不同，不能按章节线性推算。
type floorGroups struct {
	index [35][]int
	rows [42][]dc1EncPick
}

func (p program) firstFloorGroups() *floorGroups {
	t:=new(floorGroups)
	for id:=1;id<len(t.index);id++ {
		r:=p.at(0x59e088+28*uint32(id-1))
		if len(r)<16 { return nil }
		n:=num(r)
		data:=p.at(le.Uint32(r[12:]))
		if n<1 || n>32 || len(data)<8*n { return nil }
		for i:=0;i<n;i++ {
			mode:=num(data[i*8+4:])
			if mode<0 || mode>=len(t.rows) { return nil }
			t.index[id]=append(t.index[id],mode)
		}
	}
	for mode:=range t.rows {
		// 0x59ce08 是首条记录末尾的指针，前面十项才是本组的权重。
		r:=p.at(0x59cde0+44*uint32(mode))
		if len(r)<44 { return nil }
		data:=p.at(le.Uint32(r[40:]))
		for i:=0;i<10;i++ {
			w:=num(r[4*i:])
			if w==0 { continue }
			if w<0 || w>100 || len(data)<44*(i+1) { return nil }
			v:=dc1EncPick{weight:w}
			for j:=range v.triples {
				b:=data[i*44+j*12:]
				id,lo,hi:=num(b),num(b[4:]),num(b[8:])
				if id < -1 || id>=len(dc1NativeEnemies) || lo<0 || hi<lo || hi>8 { return nil }
				v.triples[j]=[3]int{id,lo,hi}
			}
			t.rows[mode]=append(t.rows[mode],v)
		}
		if len(t.rows[mode])==0 { return nil }
	}
	return t
}
