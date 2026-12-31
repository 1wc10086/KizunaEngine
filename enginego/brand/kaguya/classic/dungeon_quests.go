package classic

import (
	"fmt"

	"kizuna/enginego/core"
)

// DC2 在 0x6c28e0 保存任务状态和 NEW 标记，每项两个 DWORD。
// 存档映像始于 0x6b8008，编号 0 为占位项。不要占用脚本变量存储任务状态。
const questOffset = 0xa8d8

type questState struct {
	phase, fresh int
}

type questDef struct {
	gold, item, count, flag int
	after string
}

// 0xd028b0 的每行是 40 字节。报酬中的 0 是有效物品，-1 才表示无物品。
// flag 是 value.scr 的局部变量编号，依赖同一个地区的支线共用地区开关。
var sequelQuests = [...]questDef{
	{},
	{300,0,1,100,""},
	{500,212,1,101,""},
	{600,4,1,102,""},
	{1500,209,1,103,""},
	{3000,-1,0,104,"06_004_01"},
	{800,128,1,0,""},
	{1000,12,1,0,""},
	{5000,39,1,0,""},
	{3500,-1,0,109,""},
	{3800,232,1,110,""},
	{6000,42,1,111,""},
	{9000,103,1,112,""},
	{7200,-1,0,105,"06_004_02"},
	{10000,-1,0,106,"06_003_02"},
	{12000,165,1,113,""},
	{5500,171,1,0,""},
	{7500,65,1,0,""},
	{13000,17,1,0,""},
	{15000,171,1,0,""},
	{19500,106,1,114,""},
	{21000,68,1,115,"06_002_02"},
	{18000,177,1,0,""},
	{19000,21,1,0,""},
	{20000,36,1,0,""},
	{20500,24,1,0,""},
	{26000,112,1,0,""},
	{23000,-1,0,167,"06_003_01"},
	{22500,10,1,169,"06_006_01"},
	{26000,194,1,118,""},
	{27500,191,1,119,"06_007_02"},
	{30000,148,1,120,""},
	{35000,115,1,121,""},
	{36000,155,1,107,"06_005_01"},
	{10,231,1,122,"06_007_01"},
	{42000,196,1,123,"06_008_01"},
	{32000,22,1,0,""},
	{48000,121,1,0,""},
	{28500,173,1,170,"06_001_02"},
	{39000,-1,0,168,"06_001_01"},
	{48000,3,1,124,""},
	{50000,198,1,116,""},
	{100000,123,1,125,""},
}

func (e *expedition) questData(p []byte, save bool) {
	for id:=1; id<len(e.quests); id++ {
		at:=questOffset+id*8
		q:=&e.quests[id]
		if save {
			le.PutUint32(p[at:],uint32(q.phase))
			le.PutUint32(p[at+4:],uint32(q.fresh))
		} else if v:=num(p[at:]); v>=0 && v<=4 {
			q.phase,q.fresh=v,num(p[at+4:])
		}
	}
}

func (e *expedition) changeStock(id, amount int) bool {
	if id<0 || id>=len(e.inventory) || amount < -e.inventory[id] || amount > 99-e.inventory[id] {
		return false
	}
	e.inventory[id]+=amount
	if id==e.potionID() { e.potions=e.inventory[id] }
	return true
}

func (s *Session) questReward(id int) {
	e:=s.expedition
	def:=sequelQuests[id]
	if def.item>=0 { e.changeStock(def.item,min(def.count,99-e.inventory[def.item])) }
	e.purse=min(99999999,e.purse+def.gold)
	s.vars[95]=int32(e.purse)
	e.quests[id]=questState{phase:4}
}

// label.scr 中 39..48 跳到 sub.scr 内不同的 0x54(2,y)。
// 原程序 RESULT_VAL 用 0 代表成功，返回 1 时由剧本选择失败对白。
func (s *Session) sequelCommand(y int) {
	if s.vars==nil { s.vars=make(map[int]int32) }
	e:=s.initExpedition(true)
	id,item,n:=int(s.vars[92]),int(s.vars[93]),int(s.vars[94])
	result:=func(ok bool) {
		s.vars[126]=1
		if ok { s.vars[126]=0 }
	}
	switch y {
	case 0,1,5,9:
		if id<1 || id>=len(e.quests) { result(false);return }
		q:=&e.quests[id]
		switch y {
		case 0:
			if q.phase==0 { *q=questState{1,1} }
		case 1:
			if q.phase==3 { s.questReward(id) }
		case 5:
			if q.phase==1 || q.phase==2 { *q=questState{phase:3} }
		case 9:
			result(q.phase==4)
		}
	case 2,3:
		if n<=0 || item<0 || item>=len(e.inventory) { return }
		if y==2 { e.changeStock(item,min(n,99-e.inventory[item])) } else { e.changeStock(item,-n) }
	case 4:
		cost:=int(s.vars[96])
		ok:=cost>=0 && cost<=e.purse
		if ok { e.purse-=cost; s.vars[95]=int32(e.purse) }
		result(ok)
	case 6:
		for j:=range e.party {
			p:=&e.party[j]
			p.hp,p.mp=p.maxHP,p.maxMP
		}
	case 7:
		result(item>=0 && item<len(e.inventory) && n>0 && e.inventory[item]>=n)
	case 8:
		result(s.sequelExplored())
	}
}

const (
	dcQuestBoard=30
	dcTownVisit=40
	dcQuestRow=900
)

var townScripts = [...][]string{
	{"town_01_01","town_01_02","town_01_03"},
	{"town_02_01","town_02_02"},
	{"town_03_01"},
}

func (s *Session) townDistrict() int {
	return max(0,min(2,int(s.vars[38])))
}

func (s *Session) questBoard() error {
	e:=s.expedition
	if err:=s.dungeonPage("quests","town_tower_bg"); err!=nil { return err }
	e.label(42,50,22,"クエスト")
	empty:=true
	for id,q:=range e.quests {
		if q.phase==0 || id==0 { continue }
		empty=false
		x,y:=32+250*((id-1)/14),68+33*((id-1)%14)
		status:=[...]string{"","受注","進行中","報告","完了"}[q.phase]
		if item:=questDelivery[id];item>0 && q.phase==2 {
			status=fmt.Sprintf("納品 %d/10",e.inventory[item])
		}
		if q.fresh==1 { status+=" NEW" }
		s.dungeonButton(dcQuestRow+id,"",fmt.Sprintf("%02d %s  %d G",id,status,sequelQuests[id].gold),x,y,238,31)
	}
	if empty { e.label(42,110,19,"受注できるクエストはありません") }
	s.dungeonButton(dcTown,"back_button","戻る",704,540,80,44)
	return nil
}

func (s *Session) handleQuest(id int) (core.Step,error) {
	e:=s.expedition
	if e.page!="quests" || id<1 || id>=len(e.quests) { return s.step,nil }
	q,def:=&e.quests[id],sequelQuests[id]
	switch q.phase {
	case 1:
		*q=questState{phase:2}
		switch f:=def.flag; {
		case f>=100 && f<=125:
			s.vars[99+9*((f-100)/9)]=1
			s.vars[f]=1
		case f>0:
			s.vars[f]=1
		}
	case 2:
		// 六个收集任务的脚本先检查数量，再删除十件材料并登记成功。
		// 在任务板交付时没有探索续点，不执行脚本末尾的 0x54(0,1)。
		if item:=questDelivery[id]; item>0 && e.changeStock(item,-10) {
			// 收集任务与地图脚本共用 FG_CHECK_ITEM_01..06。
			s.vars[134+item-262]=1
			*q=questState{phase:3}
		}
	case 3:
		s.questReward(id)
		if def.after!="" && s.arcs["scr"].Has(def.after+".scr") {
			return s.chooseLinkPlace(storyButton{file:def.after})
		}
	}
	if err:=s.questBoard();err!=nil { return s.fail(err) }
	return s.step,nil
}

// 额外迷宫由 ed_03_06 设置 FG_EX_DUN_01。三个区域各有八个支线
// 入口，区域开关在各自的八个分支开关之前。剧情强制进入不经过菜单。
func (s *Session) sequelMapAvailable(n int) bool {
	switch {
	case n==38:
		return s.vars[57]!=0
	case n==39:
		return s.vars[98]!=0
	case n>=40 && n<=63:
		// 菜单按城镇排列，地图按章节注册，两个顺序从 45 起不同。
		flags := [...]int{100,101,102,103,104,109,110,111,112,105,106,113,114,115,118,119,120,121,107,122,123,124,116,125}
		return s.vars[flags[n-40]]!=0
	case n>=64:
		// 64、67 由 town_01_02，65、66 由 town_02_02 在检查
		// FG_PLACE 与 RESULT 后直接转入 Q 脚本。68 只在终章使用。
		return false
	}
	return true
}

func (e *expedition) questComplete(stem string) bool {
	var chapter,n int
	if _,err:=fmt.Sscanf(stem,"q%02d_%02d",&chapter,&n); err!=nil || chapter<1 || chapter>5 { return false }
	id:=[...]int{0,0,8,19,28,39}[chapter]+n
	return id>0 && id<len(e.quests) && e.quests[id].phase>=3
}

// q01_06、q01_07、q02_08、q02_09、q03_03、q03_04 的 ITEM_COUNT_CHEK 参数。
var questDelivery = [len(sequelQuests)]int{6:262, 7:263, 16:264, 17:265, 22:266, 23:267}

// COMPLETE_100 对整座迷宫计数。0x4bc578 的分派表排除墙、门、
// 楼梯和出入口。仅在脚本查询时读取地图，行走时无需扫描其他楼层。
func (s *Session) sequelExplored() bool {
	e, d := s.expedition, s.dungeon
	if d == nil || e == nil || !d.sequel { return false }
	data, err := s.read("dan", e.file)
	if err != nil || len(data) < 12 { return false }
	count := num(data[8:])
	if count < 1 || count > (len(data)-12)/36040 || d.level < 0 || d.level >= count { return false }
	for h := 0; h < count; h++ {
		seen := e.levels[e.floorKey(h)].visited
		if h == d.level { seen = d.visited }
		floor := data[12+h*36040:]
		for j, ok := range seen {
			kind := floor[j*40]
			if !ok && (kind >= 2 && kind <= 6 || kind >= 11 && kind <= 19) {
				return false
			}
		}
	}
	return true
}
