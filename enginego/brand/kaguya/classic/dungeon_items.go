package classic

// DC2 初始化表从 0xceef44 开始，每行 0x80 字节。第 2、3 项是
// HP、MP 上限，物攻和物防在第 5、6 项。成员存档独立保存基础值，
// 换装时只应用差额，否则多次读档会不断叠加上限。
func accessoryVitals(id int) (hp,mp int) {
	health:=[...]int{10,30,50,80,120,200,300,500}
	mana:=[...]int{5,10,25,50,75,100,150,300}
	switch {
	case id>=127 && id<=134:
		hp=health[id-127]
	case id>=135 && id<=142:
		mp=mana[id-135]
	case id>=143 && id<=150:
		hp,mp=health[id-143],mana[id-143]
	case id>=151 && id<=156:
		hp=[...]int{10,30,50,80,120,300}[id-151]
	case id>=157 && id<=162:
		mp=[...]int{10,25,50,75,100,200}[id-157]
	}
	return
}

func (p *dungeonMember) changeAccessory(id int) {
	oldHP,oldMP:=accessoryVitals(p.gear[4])
	hp,mp:=accessoryVitals(id)
	p.maxHP=max(1,p.maxHP+hp-oldHP)
	p.maxMP=max(0,p.maxMP+mp-oldMP)
	p.hp,p.mp=min(p.hp,p.maxHP),min(p.mp,p.maxMP)
	p.gear[4]=id
}

// 只有实际恢复了至少一名队员才扣库存。剧情物品和未实现的效果
// 不能落入普通药水分支，否则点击钥匙也会消耗一瓶回复药。
func (e *expedition) useRecovery(id int) bool {
	if id<0 || id>=len(e.inventory) || e.inventory[id]==0 || e.selected<0 || e.selected>=len(e.party) { return false }
	if !e.sequel {
		if id==e.potionID() { return e.heal(e.selected) }
		return false
	}
	if id<205 || id>215 { return false }
	amount:=[...]int{100,250,500,0,200,400,0,50,150,300,0}[id-205]
	changed:=false
	for i:=range e.party {
		if i!=e.selected && (id<209 || id>211) { continue }
		p:=&e.party[i]
		if p.hp<=0 { continue }
		value,limit:=&p.hp,p.maxHP
		if id>=212 { value,limit=&p.mp,p.maxMP }
		if *value>=limit { continue }
		if amount==0 { *value=limit } else { *value=min(limit,*value+amount) }
		changed=true
	}
	return changed && e.changeStock(id,-1)
}

// 0x467c00 逐项加算，戒指和耳环均有魔攻，只有耳环同时有物攻。
// 装备加成不写回角色基础值，避免换装及读取存档时再次叠加。
func accessoryMagic(id int) int {
	if id<157 || id>168 { return 0 }
	return [...]int{5,10,20,40,60,80}[(id-157)%6]
}

func accessoryLabel(id int) string {
	switch id {
	case 192: return " MP消費半減"
	case 193: return " CRI+20"
	case 194: return " 単体攻撃の候補から30%で外れる"
	case 195: return " 単体攻撃を30%で引きつける"
	case 200: return " 毎ターンHP10%回復"
	case 201: return " 毎ターンMP10%回復"
	}
	return ""
}
