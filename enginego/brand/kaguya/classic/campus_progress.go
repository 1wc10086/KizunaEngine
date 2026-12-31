package classic

import "strings"

// Kyouin 的 R23..R34（item_list01..12）存的是物品 l 图资源的 F-NAME 下标
// （sub_416670 按名称查行，sub_453680 把行换回 l 名在名称向量中的序号再写回 R23..34）。
// 翻译版重排 F-NAME 时不能直接把编号当成物品表行号，必须经 s.names 查名再对表。
type campusItem struct {
	row    int
	owner  int
	points int32
	// base 是物品表 +12 的基础价值（sub_4165c0 读取，sub_45bb90 窃盗计分用），
	// 与 +16 的事件 9 养成点值（sub_4165e0，points 字段）是两个不同字段。
	base  int
	lname string // 小写 l normal 资源名（如 l65.vrm）
	mname string // 小写 m 场景图标资源名（如 m011.vrm，sub_416620(row,3)）
}

func (p program) campusInventory() map[string]campusItem {
	items := make(map[string]campusItem, 158)
	for row := range 158 {
		// a = 表行基址 + 4（0x4ff48c），物品表行 stride = 48（0x4ff488 起）。
		a := uint32(0x4ff48c + 48*row)
		b := p.at(a)
		if len(b) < 36 {
			break
		}
		lname := strings.ToLower(p.name(a + 20))
		if lname == "" {
			continue
		}
		if _, ok := items[lname]; !ok {
			items[lname] = campusItem{
				row:   row,
				owner: num(b[16:]), // a+16 = 行基址+20：归属角色 0..4 或 -1
				points: int32(num(b[12:])), // a+12 = 行基址+16：事件 9 点值
				base:  int(num(b[8:])), // a+8 = 行基址+12：基础价值分
				lname: lname,
				mname: strings.ToLower(p.name(a + 32)), // a+32 = 行基址+36：m normal 名
			}
		}
	}
	return items
}

func (s *Session) campusItemByFName(idx int32) (campusItem, bool) {
	if idx < 0 || s.book == nil {
		return campusItem{}, false
	}
	name := strings.ToLower(at(s.names, int(idx)))
	if name == "" {
		return campusItem{}, false
	}
	if v, ok := s.book.campusItems[name]; ok {
		return v, true
	}
	v, ok := s.book.campusItems[strings.TrimSuffix(name, ".vrm")]
	return v, ok
}

func (s *Session) campusSlotItem(slot int) (campusItem, bool) {
	if s.vars == nil || slot < 0 || slot >= 12 {
		return campusItem{}, false
	}
	return s.campusItemByFName(s.vars[23+slot])
}

// campusFNameOfItem 把物品行号换算回脚本 R23..34 使用的 F-NAME 下标
// （sub_453680 中 sub_4547c0 在线性名称表中查 l 名字符串下标的等价物）。
// 找不到对应 F-NAME 字符串时返回 -1，绝不写入错误的行号冒充索引。
func (s *Session) campusFNameOfItem(it campusItem) int32 {
	lname := strings.ToLower(it.lname)
	if lname == "" {
		lname = strings.ToLower(at(s.names, int(it.row)))
	}
	for i, n := range s.names {
		if strings.EqualFold(strings.ToLower(n), lname) {
			return int32(i)
		}
	}
	return -1
}

// 事件 10：统计 R23..R34 的物品写入 icnt/fuku/seiri。
// 原版 sub_4612e0 case 10 先全部清零再扫描（owner<0 的物品不计入角色件数）。
func (s *Session) campusRecount() {
	if s.vars == nil {
		s.vars = make(map[int]int32)
	}
	for j := 133; j <= 143; j++ {
		s.vars[j] = 0
	}
	for j := 23; j <= 34; j++ {
		if s.vars[j] < 0 {
			continue
		}
		v, ok := s.campusSlotItem(j - 23)
		if !ok || v.owner < 0 || v.owner >= 5 {
			continue
		}
		s.vars[133+v.owner]++
		switch {
		case v.row >= 10 && v.row <= 14:
			s.vars[138+v.owner] = 1
		case v.row >= 113 && v.row <= 115:
			s.vars[143] = 1
		}
	}
}

// 事件 4/8/9/10 是同步执行的原版进度结算（不弹窗、不阻塞脚本）：
//   - 事件 4：信頼度 R18 = clamp(0, 100, R18+R19)。
//   - 事件 8：机器码 0x461704..0x461734 为空循环（0x461709 or ecx,0xffffffff 后循环
//     并未移动或压缩任何元素），原样保留 R23..R34，严禁压缩槽位。
//   - 事件 9：先 tassei_ritu_1..5 = min(50, R128+i + R144+i)，再扫描非 -1 槽，
//     owner<0 的槽跳过且不清除；owner 有效则累加点值（封顶 50）并清该槽为 -1。
//   - 事件 10：campusRecount 重算 icnt/fuku/seiri。
//
// 事件 0/1/2/3/5/6/7/11 由 linkKyouinEvent 处理，不在此返回 true。
func (s *Session) campusProgress(id int) bool {
	if id != 4 && id != 8 && id != 9 && id != 10 {
		return false
	}
	if s.vars == nil {
		s.vars = make(map[int]int32)
	}
	r := s.vars
	switch id {
	case 4:
		r[18] = int32(max(0, min(100, int64(r[18])+int64(r[19]))))
	case 8:
		// 原版空循环：不改变槽位顺序或内容。
	case 9:
		for j := range 5 {
			r[128+j] = min(50, r[128+j]+r[144+j])
		}
		for j := 23; j <= 34; j++ {
			if r[j] < 0 {
				continue
			}
			v, ok := s.campusSlotItem(j - 23)
			if !ok || v.owner < 0 || v.owner >= 5 {
				continue
			}
			r[128+v.owner] = min(50, r[128+v.owner]+v.points)
			r[j] = -1
		}
	case 10:
		s.campusRecount()
	}
	return true
}

// linkKyouinEvent 按 Start.exe（cg=0x4fd300）LINK op16 的事件号分发。
// 关键原则：
//   - 阻塞型窗口（type14 结局 CG、type19 窃盗、type21 職員室）打开时把 s.step 置为
//     StepWait，使 link() 返回后 Run 循环立即停下；关窗时清 campus 并恢复 StepContinue，
//     脚本从 s.pc（LINK 指令之后一条）继续，不重进脚本也不改写剧情 flag。
//   - 回想子会话（s.parent != nil）不弹窗、不改写本篇进度。
func (s *Session) linkKyouinEvent(id int) {
	if s.vars == nil {
		s.vars = make(map[int]int32)
	}
	switch id {
	case 0:
		// x_ryou*.scr 在 EVENT 0 前把回想脚本名索引写入 R9（replay_file）。
		if name := at(s.names, int(s.vars[9])); name != "" {
			s.unlockReplay(name)
		}
		// replay（R10）非零时事件 0 不播结局 CG，直接返回继续脚本。
		if s.vars[10] == 0 && s.parent == nil {
			s.openCampusEndCG()
		}
	case 1:
		// e_rankou.scr / エンディング.scr 在 EVENT 1 之后自行写 game_end（R11=2）并 RET，
		// 因此关窗后绝不能清 replay 或重进脚本，只能从 s.pc 继续。
		if s.vars[10] == 0 && s.parent == nil {
			s.openCampusEndCG()
		}
	case 2:
		// prologue_flag（R12）= 1，同步写变量后继续。回想子会话不改写本篇进度。
		if s.parent == nil {
			s.vars[12] = 1
		}
	case 3:
		// 原版校园地图（地图协议 campusButtons/campusSelect 保持不变）。
		if s.parent == nil {
			s.campusMap(0)
		}
	case 4, 8, 9, 10:
		// 养成结算只改本篇寄存器；回想脚本重演这些事件时不能影响本篇数值。
		if s.parent == nil {
			s.campusProgress(id)
		}
	case 5:
		// 盗撮１（对焦）小游戏：startFocus 内部校验文件名/资源并置 StepAwaitChoice，
		// 结束时写 R15（prog_result）并恢复 StepContinue。未启动则不阻塞继续脚本。
		if s.parent == nil && s.vfs != nil && s.startFocus() {
			return
		}
	case 6:
		// 盗撮２（连拍）小游戏：startCamera 内部走 startTimedGame（StepWait），
		// finishCamera 写 R37/R38 后 leaveTimedGame 恢复 StepContinue。
		if s.parent == nil && s.vfs != nil && s.startCamera() {
			return
		}
	case 7:
		// 窃盗事件：原版 sub_4511c0 type19 窗口，阻塞至关窗写 prog_result。
		if s.parent == nil {
			s.openCampusTheft()
		}
	case 11:
		// 職員室事件：原版 sub_44c060 type21 窗口，关闭时写職員室フラグ R69=1（不写 prog_result），
		// 随后 職員室.scr@50 的 ENTER map.scr 按原脚本逻辑执行。
		if s.parent == nil {
			s.openCampusOffice()
		}
	}
}
