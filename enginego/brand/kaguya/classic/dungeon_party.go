package classic

import (
	"fmt"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// 移动键占用 0..5，窗口命令不复用这个区间。CAPI 的选择序号
// 只索引当前按钮列表，不用它推算物品或地图编号。
const (
	dcTown = 10+iota
	dcCamp
	dcRest
	dcShop
	dcMaps
	dcResume
	dcNext
	dcRecover
	dcBack
	dcRetry
	dcTitle
	dcMapPrev
	dcMapNext
	dcGoodsPrev
	dcGoodsNext
	dcBuy = 100
	dcWear = 400
	dcFloor = 700
	dcFight = 800
	dcUse = 1000
)

type dungeonMember struct {
	name string
	hp, maxHP, mp, maxMP int
	level, xp, attack, defense, memberID int
	magicAttack int
	gear [6]int
}

type dungeonGoods struct {
	name, image string
	price, slot, attack, defense, members int
}

var sequelGoods = []dungeonGoods{
	{"回復薬Ⅰ", "", 10, -1, 0, 0, 0},
	{"腕輪Ⅰ", "i_a_bracelet_01", 50, 0, 3, 0, 0},
	{"腕輪Ⅱ", "i_a_bracelet_02", 120, 0, 6, 0, 0},
	{"護符Ⅰ", "i_a_charm_01", 50, 1, 0, 2, 0},
	{"護符Ⅱ", "i_a_charm_02", 120, 1, 0, 5, 0},
	{"護符Ⅲ", "i_a_charm_03", 240, 1, 0, 9, 0},
}

var basicGoods = []dungeonGoods{
	{"ポーション", "i_portion_00", 50, -1, 0, 0, 0},
	{"ブロンズソード", "i_sword_00", 100, 0, 8, 0, 7},
	{"ダガー", "i_dagger_01", 400, 0, 8, 0, 31},
	{"クロースアーマー", "i_l_armor_00", 200, 1, 0, 6, 15},
}

func (e *expedition) potionID() int {
	if e.sequel {
		return dc2PotionItem
	}
	return 0
}

func (e *expedition) goods() []dungeonGoods {
	if e.sequel { return dc2NativeItems }
	if e.stats != nil { return dc1NativeItems }
	return basicGoods
}

func (e *expedition) initParty() {
	if e.stats!=nil {
		count:=5
		for i:=0;i<count && i<len(e.stats.members);i++ {
			m:=e.stats.members[i]
			if !e.sequel {
				for k, v := range dc1InitGear[i] {
					if v > 0 { m.gear[k] = v }
				}
			}
			e.party=append(e.party,m)
		}
		if e.sequel {
			e.allMembers=append(e.allMembers,e.stats.members[:min(9,len(e.stats.members))]...)
			e.purse=1000
			e.inventory[dc2PotionItem]=3
		} else {
			// 初代原生初始金钱为 0，队伍为模板全部 5 名成员。
			e.purse=0
		}
		e.potions=e.inventory[e.potionID()]
		return
	}
	names:=[]string{"クリフ","セシリア","アヤメ","エリカ","イリス"}
	if e.sequel { names=[]string{"アリオン","エンデ","カバネ","グリシーヌ","ミリア"}; e.purse=1000 } else { e.purse=0 }
	for i,name:=range names {
		p:=dungeonMember{name:name,level:1,maxHP:90-7*i,maxMP:12+2*i,attack:16-i,defense:6-i,memberID:i}
		p.hp,p.mp=p.maxHP,p.maxMP
		e.party=append(e.party,p)
	}
	e.potions=0
}

func (e *expedition) buy(id int) {
	items:=e.goods()
	if id<0 || id>=len(items) || items[id].price<=0 || e.purse<items[id].price { return }
	if e.changeStock(id,1) { e.purse-=items[id].price }
}

func (e *expedition) wear(id int) {
	items:=e.goods()
	if id<1 || id>=len(items) || e.selected>=len(e.party) { return }
	p:=&e.party[e.selected]
	if mask := items[id].members; mask != 0 && mask&(1<<p.memberID) == 0 {
		return
	}
	slot:=items[id].slot
	if slot < 0 || slot >= len(p.gear) { return }
	old:=p.gear[slot]
	if id!=old && e.inventory[id]<1 { return }
	// 同一物件再点一次卸下。先验证库存再交还旧物件，不能复制装备。
	if old>0 && !e.changeStock(old,1) { return }
	if e.sequel && slot==4 {
		if id==old { p.changeAccessory(0) } else { e.changeStock(id,-1); p.changeAccessory(id) }
		return
	}
	if id==old {
		p.gear[slot]=0
	} else {
		e.inventory[id]--
		p.gear[slot]=id
	}
}

func (e *expedition) heal(id int) bool {
	pid:=e.potionID()
	if id<0 || id>=len(e.party) || pid>=len(e.inventory) { return false }
	e.potions=e.inventory[pid]
	if e.potions<=0 { return false }
	p:=&e.party[id]
	amount:=100
	if !e.sequel { amount=50 }
	if p.hp<=0 || p.hp>=p.maxHP { return false }
	p.hp=min(p.maxHP,p.hp+amount)
	e.inventory[pid]--
	e.potions=e.inventory[pid]
	return true
}

func (e *expedition) label(x,y,size int, value string) {
	if value!="" {
		e.text=append(e.text,core.TextRun{X:int32(x), Y:int32(y), Size:int32(size), Text:value, Color:0xffffffff, Outline:0xff131522})
	}
}

func (s *Session) dungeonPage(page,bg string) error {
	e:=s.expedition
	if err:=s.partsPage(bg);err!=nil {
		if s.dungeon==nil { return err }
		if err=s.directPage(s.dungeon.view);err!=nil { return err }
	}
	e.begin(page)
	s.world.dungeon=true
	return nil
}

func (s *Session) dungeonButton(id int,key,label string,x,y,width,height int) {
	var normal,over *format.Image
	if key!="" && s.hasParts(key) {
		if frames:=s.partFrames(key,0,0);len(frames)>0 {
			normal=placed(frames[0],x,y)
			if len(frames)>1 { over=placed(frames[1],x,y) }
		} else if im:=s.dungeonImage("parts",key); im!=nil && im.Width<=800-x && im.Height<=600-y {
			normal=placed(im,x,y)
		}
	}
	if normal==nil {
		// 文本选项由宿主绘制，透明热区本身不填充第二层按钮。
		normal=&format.Image{OffsetX:x,OffsetY:y,Width:width,Height:height}
		s.expedition.label(x+6,y+height/2+7,18,label)
	}
	s.addMapButton(storyButton{normal:normal,over:over,place:id},label)
}

func (s *Session) walkText() {
	e,d:=s.expedition,s.dungeon
	if d.sequel {
		e.label(15,28,18,fmt.Sprintf("%02d   %d階",e.number,d.floorLabel))
	} else {
		e.label(15,28,18,fmt.Sprintf("%02d   B%dF",e.number,d.level+1))
	}
	for i,p:=range e.party {
		e.label(15,60+i*23,15,fmt.Sprintf("%s  HP %d/%d",p.name,p.hp,p.maxHP))
	}
	if e.sequel {
		e.label(689,585,18,"街に戻る")
	} else {
		e.label(22,570,18,"ステータス")
		e.label(663,570,18,"街に戻る")
	}
}

func (s *Session) dungeonHUD() {
	e:=s.expedition
	if e.sequel {
		s.dungeonButton(dcCamp,"menu_camp","キャンプ",572,567,94,30)
		s.dungeonButton(dcRecover,"menu_item","アイテム",132,567,94,30)
		s.addMapButton(storyButton{normal:&format.Image{OffsetX:683,OffsetY:558,Width:116,Height:40},place:dcTown},"街に戻る")
	} else {
		for i,x:=range []int{16,657} {
			s.addMapButton(storyButton{normal:&format.Image{OffsetX:x,OffsetY:540,Width:125,Height:48},place:[]int{dcCamp,dcTown}[i]},[]string{"ステータス","街に戻る"}[i])
		}
	}
	s.walkText()
}

func (s *Session) dungeonEntrance() error {
	e:=s.initExpedition(true)
	return s.dungeonList(max(0,e.mapPage))
}

func (s *Session) dungeonList(page int) error {
	e:=s.expedition
	count, perPage, bg := len(e.maps), 30, "town_dungeon_select_bg"
	if !e.sequel {
		count, perPage, bg = len(dc1DungeonDefs)-1, 12, "map_dungeon"
		// 0x5a5350 只有十六个章节按钮。自由任务由城镇脚本调度。
		if s.rpgNative!=nil {
			count=max(1,min(16,int(s.vars[10])+1))
			if s.vars[1]==1 { count=16 }
		}
	}
	// 用实际开放的入口分页。按钮仍携带原始地图编号，解锁顺序不影响存档。
	var visible [100]int
	total:=0
	for n:=1;n<=count;n++ {
		if e.sequel && !s.sequelMapAvailable(n) { continue }
		file:=dungeonEntryFile(e.sequel,n)
		if file!="" && s.arcs["dan"]!=nil && s.arcs["dan"].Has(file) {
			visible[total]=n
			total++
		}
	}
	count=total
	page=max(0,min(page,(count-1)/perPage))
	e.mapPage=page
	if err:=s.dungeonPage("maps",bg);err!=nil { return err }
	for i:=page*perPage;i<min(count,(page+1)*perPage);i++ {
		n:=visible[i]
		label:=fmt.Sprintf("%02d",n)
		var key string
		if e.sequel {
			key=fmt.Sprintf("town_dungeon_s_%03d",n)
			s.dungeonButton(dcFloor+n,key,label,32+386*(i%30/15),44+34*(i%15),270,30)
		} else {
			if n < len(dc1DungeonDefs) && dc1DungeonDefs[n].label != "" { label = dc1DungeonDefs[n].label + fmt.Sprintf(" (%02d)", n) }
			s.dungeonButton(dcFloor+n,fmt.Sprintf("dungeon_sel_%02d",n),label,50+175*(i%perPage%4),90+80*(i%perPage/4),160,60)
		}
	}
	if page>0 { s.dungeonButton(dcMapPrev,"","前へ",40,555,96,37) }
	if (page+1)*perPage<count { s.dungeonButton(dcMapNext,"","次へ",440,555,96,37) }
	if e.highest==1 && count<=15 && e.sequel {
		for _,key:=range []string{"town_dungeon_l_001","town_dungeon_data_001"} {
			if im:=s.dungeonImage("parts",key);im!=nil {
				s.world.decor=append(s.world.decor,placed(im,400,60+len(s.world.decor)*90))
			}
		}
	}
	if s.dungeon!=nil || e.sequel { s.dungeonButton(dcTown,"menu_back","戻る",692,550,100,42) }
	return nil
}

func (s *Session) showTown() error {
	e:=s.expedition
	bg:="map_town"
	if e.sequel { bg=[...]string{"town_tower_bg","town_glaciest_bg","town_dream_bg"}[s.townDistrict()] }
	if err:=s.dungeonPage("town",bg);err!=nil { return err }
	if e.sequel {
		s.dungeonButton(dcQuestBoard,"","クエスト",80,390,260,48)
		for i:=range townScripts[s.townDistrict()] {
			s.dungeonButton(dcTownVisit+i,"",fmt.Sprintf("街のイベント %d",i+1),395,130+i*65,296,48)
		}
		for i,k:=range []int{dcMaps,dcShop,dcRest,dcCamp} {
			s.dungeonButton(k,"",[]string{"迷宮","ショップ","休息","キャンプ"}[i],80,130+i*65,260,48)
		}
	} else {
		s.dungeonButton(dcMaps,"map_dungeongo","迷宮",45,495,190,70)
		s.dungeonButton(dcShop,"map_shop","ショップ",592,232,163,116)
		s.dungeonButton(dcRest,"map_break","休息",298,495,190,70)
		s.dungeonButton(dcCamp,"map_status","ステータス",550,495,190,70)
		if s.vars[10]==15 { s.addOptionalTownEvent() }
	}
	e.label(30,60,20,fmt.Sprintf("%d G    HP %d/%d",e.purse,e.party[0].hp,e.party[0].maxHP))
	if s.dungeon!=nil { s.dungeonButton(dcResume,"","探索に戻る",566,32,194,44) }
	return nil
}

func wornFlag(p *dungeonMember, id int) bool {
	for _, g := range p.gear { if g == id { return true } }
	return false
}

func (s *Session) equipmentPage(shop bool) error {
	e:=s.expedition
	page,bg:="camp","status_cliff"
	if e.sequel { bg="camp_bg" } else if e.selected==1 { bg="status_cecilia" }
	if shop {
		page,bg="shop","shop_cliff"
		if e.sequel { bg="shop_tower_item_bg" } else if e.selected==1 { bg="shop_cecilia" }
	}
	if err:=s.dungeonPage(page,bg);err!=nil { return err }
	p:=&e.party[e.selected]
	items:=e.goods()
	e.label(32,44,20,fmt.Sprintf("%s  LV%d  HP %d/%d   MP %d/%d   %d G",p.name,p.level,p.hp,p.maxHP,p.mp,p.maxMP,e.purse))
	attack, defense := p.equippedStats(items)
	e.label(32,78,18,fmt.Sprintf("ATK %d    DEF %d", attack, defense))
	if e.stats!=nil && p.level<99 {
		next:=e.stats.curves[p.memberID].threshold(p.level)
		e.label(375,78,18,fmt.Sprintf("EXP %d   NEXT %d",p.xp,max(0,next-p.xp)))
	}
	// 商店按图鉴类别排列。装备页只列库存和当前成员穿戴的物品，
	// 翻页或换人时保留原始 ID，避免把行号当成库存下标。
	var rows [272]int
	n := 0
	pid:=e.potionID()
	for id := range items {
		if items[id].name=="" || shop && items[id].price<=0 { continue }
		worn:=id>0 && wornFlag(p,id)
		if shop || id == pid || e.inventory[id] > 0 || worn {
			if n < len(rows) { rows[n] = id; n++ }
		}
	}
	e.goodsPage = min(max(e.goodsPage, 0), max(0,(n-1))/6)
	start := min(e.goodsPage*6, n)
	for row, id := range rows[start:min(n, start+6)] {
		it := items[id]
		q:=e.inventory[id]
		action:=dcWear+id
		label:=fmt.Sprintf("%s  ×%d",it.name,q)
		if shop {
			action=dcBuy+id
			label+=fmt.Sprintf("   %d G",it.price)
		} else if it.slot < 0 {
			action=dcUse+id
		} else if wornFlag(p, id) {
			label+="   E"
		}
		if e.sequel && it.slot==4 {
			hp,mp:=accessoryVitals(id)
			if hp>0 { label+=fmt.Sprintf(" HP+%d",hp) }
			if mp>0 { label+=fmt.Sprintf(" MP+%d",mp) }
			if magic:=accessoryMagic(id);magic!=0 { label+=fmt.Sprintf(" MATK+%d",magic) }
			label+=accessoryLabel(id)
			if it.attack>0 { label+=fmt.Sprintf(" ATK+%d",it.attack) }
			if it.defense>0 { label+=fmt.Sprintf(" DEF+%d",it.defense) }
		}
		if it.members != 0 && it.members&(1<<p.memberID) == 0 {
			label += "  ×"
		}
		y:=106+row*60
		if it.image!="" {
			if f:=s.partFrames(it.image,0,0);len(f)>0 {
				s.world.decor=append(s.world.decor,placed(f[0],185,y))
			}
		}
		s.dungeonButton(action,"",label,233,y,510,52)
	}
	if n > 6 {
		e.label(92, 498, 17, fmt.Sprintf("%d / %d", e.goodsPage+1, (n+5)/6))
		if start > 0 { s.dungeonButton(dcGoodsPrev, "", "前へ", 30, 510, 80, 44) }
		if start+6 < n { s.dungeonButton(dcGoodsNext, "", "次へ", 136, 510, 80, 44) }
	}
	if !shop { s.dungeonButton(dcNext,"","次のメンバー",240,510,180,50) }
	s.dungeonButton(dcBack,"menu_back","戻る",674,535,110,48)
	return nil
}

func (s *Session) dungeonBack() (core.Step,error) {
	e:=s.expedition
	switch e.page {
	case "walk": return s.expeditionAction(dcCamp)
	case "skills": return s.skillPage(99)
	case "interlude","battle","defeat": return s.step,nil
	case "maps":
		if e.sequel { return s.expeditionAction(dcTown) }
		if s.dungeon==nil { s.returnToTitle();return s.step,nil }
	case "camp":
		if e.last==dcResume { return s.expeditionAction(dcResume) }
	case "town":
		if s.rpgNative != nil && s.rpgContPending {
			return s.rpgLeaveExplore(true)
		}
		if s.dungeon==nil { s.returnToTitle();return s.step,nil }
		return s.expeditionAction(dcResume)
	}
	return s.expeditionAction(dcTown)
}

func (s *Session) expeditionAction(id int) (core.Step,error) {
	e:=s.expedition
	if e==nil { return s.fail(bad) }
	var err error
	switch {
	case id==dcOptional:
		return s.selectOptionalTownEvent()
	case id>=dcInterlude:
		return s.selectInterlude(id-dcInterlude)
	case id>=dcSkill && id<dcSkill+100:
		return s.skillPage(id-dcSkill)
	case id>=dcUse && id<dcUse+len(e.inventory):
		e.useRecovery(id-dcUse)
		err=s.equipmentPage(false)
	case id==dcQuestBoard && e.sequel:
		err=s.questBoard()
	case id>=dcQuestRow && e.sequel:
		return s.handleQuest(id-dcQuestRow)
	case e.sequel && id>=dcTownVisit && id<dcTownVisit+len(townScripts[s.townDistrict()]):
		return s.chooseLinkPlace(storyButton{file:townScripts[s.townDistrict()][id-dcTownVisit]})
	case id>=dcTarget && id<dcQuestRow:
		return s.selectTarget(id-dcTarget)
	case id>=dcFight:
		return s.battleCommand(id-dcFight)
	case id>dcFloor:
		n:=id-dcFloor
		if e.sequel && !s.sequelMapAvailable(n) { return s.step,nil }
		if !e.sequel && n>e.chapter && n<=15 {
			chapter:=n
			if n==15 { return s.chooseLinkPlace(storyButton{file:firstNextScript[13]}) }
			tails:=[]string{"000","000_1"}
			if n==10 { tails=[]string{"001"} }
			for _,tail:=range tails {
				name:=fmt.Sprintf("cha%02d_d%02d_%s",chapter,chapter,tail)
				if s.arcs["scr"].Has(name+".scr") { return s.chooseLinkPlace(storyButton{file:name}) }
			}
		}
		err=s.openDungeon(n)
	case id>=dcWear:
		e.wear(id-dcWear)
		err=s.equipmentPage(false)
	case id>=dcBuy:
		e.buy(id-dcBuy)
		if e.sequel { s.vars[95]=int32(e.purse) }
		err=s.equipmentPage(true)
	case id == dcGoodsPrev || id == dcGoodsNext:
		if e.page != "shop" && e.page != "camp" { return s.fail(bad) }
		if id == dcGoodsPrev { e.goodsPage-- } else { e.goodsPage++ }
		err = s.equipmentPage(e.page == "shop")
	case id==dcBack: return s.dungeonBack()
	case id==dcMapPrev: err=s.dungeonList(e.mapPage-1)
	case id==dcMapNext: err=s.dungeonList(e.mapPage+1)
	case id == dcTown:
		// 回城按钮与脚本要求退出探索的 0x40 是两个入口。回城
		// 购物后还可继续当前地图，所以这里保留 0x54 的剧情续点。
		err = s.showTown()
	case id==dcMaps:
		e.mapPage = 0
		err=s.dungeonList(0)
	case id==dcResume: err=s.showDungeon()
	case id==dcRest:
		for i:=range e.party { p:=&e.party[i];p.hp,p.mp=p.maxHP,p.maxMP }
		err=s.showTown()
	case id==dcCamp:
		e.goodsPage = 0
		e.last=dcTown
		if e.page=="walk" { e.last=dcResume }
		err=s.equipmentPage(false)
	case id==dcShop: e.goodsPage=0;err=s.equipmentPage(true)
	case id==dcNext: e.selected=(e.selected+1)%len(e.party);err=s.equipmentPage(false)
	case id==dcRecover:
		e.heal(e.selected)
		if e.page=="walk" { err=s.showDungeon() } else { err=s.equipmentPage(false) }
	case id==dcRetry: err=s.retryBattle()
	case id==dcTitle: s.returnToTitle()
	default: err=bad
	}
	if err!=nil { return s.fail(err) }
	return s.step,nil
}
