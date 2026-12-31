package classic

import (
	"math/rand/v2"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// 本文件实现 Kyouin（cg=0x4fd300）LINK op16 触发的原版子窗口：
//   - type14 结局/回想 CG 窗口（表 0x508a88，staff.bgm，33 张表项）
//   - type19 窃盗窗口（sub_4511c0 外层状态机 + 内层物品/计分/计时对象）
//   - type20 角色信息窗口（sub_43c450，stbg1..5 + stj/st i 原图）
//   - type21 職員室窗口（sub_43e270，g0/bar/syoku + 8 个原版按钮）
//
// 硬性边界：
//   - 全部界面元素只用原盘 vrm/bgd 贴图按原版坐标贴图，不画自造的 FillRect 面板、
//     物品栏/装备栏窗口或字段名文字。
//   - 阻塞脚本的方式是把 s.step 置为 core.StepWait 并保持 s.campus.active；
//     Run 循环在 StepContinue 上运行，因此会停在 LINK 指令之后。关窗时清空
//     s.campus/s.routes/s.options 并恢复 StepContinue，脚本从 s.pc 继续。
//   - 剧本变量只按机器码位置写：職員室退出写 R69=1；窃盗退出写 R6/R15/
//     塗る变量，计时到点写 R23..34 与 kgTheftTimer1Vars；CG 窗与角色信息窗不写变量。

// 原版贴图名（来自 Start.exe 字符串池）：
//   0x4e33f4 n_bg / 0x4e33e8 n_ren / 0x4e33dc n_c1 / 0x4e32e0.. n_c5..n_c2
//   0x4e2d40..0x4e2d70 keika5..keika1 / 0x4e2df4..0x4e2d7c n_nan00..n_nan10 / 0x4e2eb4 n_nanm
//   0x4e3334..0x4e3310 n_door0..n_door3 / 0x4e21f0 tai / 0x4e2220..0x4e227c g5on..g1
//   0x4e2e9c owarion / 0x4e2ea8 sen01on
var kgTheftKeika = [...]string{"keika1.vrm", "keika2.vrm", "keika3.vrm", "keika4.vrm", "keika5.vrm"}

var kgTheftDigits = [...]string{"n_nan00.vrm", "n_nan01.vrm", "n_nan02.vrm", "n_nan03.vrm", "n_nan04.vrm", "n_nan05.vrm", "n_nan06.vrm", "n_nan07.vrm", "n_nan08.vrm", "n_nan09.vrm"}

// 窃盗内层初始位置：n_c1 / n_c2..5 两条横条从右侧 0x251(593) 向左滑动，
// timer1 阈值 0x4f(79)、timer2 阈值 0x197(407)（sub_4530e0）。
const (
	theftTimerStart = 593
	theftTimer1Low  = 0x4f
	theftTimer2Low  = 0x197
)

// 12 个「塗る」flag 在 I+0x14c 数组中的下标（字段偏移换算：(off-0x14c)/4），
// 顺序与 kgPaintSlots 一一对应（sub_4519f0）。
var kgPaintFlagIdx = [12]int{5, 6, 7, 21, 46, 27, 28, 48, 36, 37, 38, 39}

type kgTheftState struct {
	stage      int // 0=主菜单 1=二级选物 2=结算计时HUD 3=结束倒计时(60帧)
	bgIdx      int // 0..9，进 stage2 使用 kgTheftBgEnd
	kaoIdx     int // 0..9，kgTheftKao
	mainIdx    int // 0..3 主按钮
	sub        int // 0..1 二级子页
	score      int
	acc        int // O+0x360：主按钮点击累计（每次 +10）
	slots      [12]int
	slotKind   [12]int
	slotOn     [12]bool
	flags      [49]int // I+0x14c 起 49 个标志
	group      int     // 当前候选组（写入 flag 规则时的组条件）
	timer1     int
	timer2     int
	t2Cool     int
	t1Done     bool
	t2Done     bool
	variant    int
	result     int
	flag248    bool // O+0x248：初始槽含 l65 时置 1（sub_457200 初始化，之后不变）
	flag24c    bool // O+0x24c：初始槽含 l30/l30m/l30mm 时置 1
	countdown  int
	frames     int
	difficulty int
}

// campusModalActive 判断是否有非地图的原版子窗口正在阻塞脚本。
func (s *Session) campusModalActive() bool {
	return s.campus.active && s.campus.mode != "" && s.campus.mode != "map"
}

// campusSprite 缓存原盘贴图。s.resource 在 vfs/arcs 都为空时返回 not exist，
// 所以无资源单测里也安全地返回 nil。
func (s *Session) campusSprite(name string) *format.Image {
	if name == "" {
		return nil
	}
	key := strings.ToLower(strings.TrimSuffix(name, ".vrm"))
	key = strings.TrimSuffix(key, ".bgd")
	if s.campus.cache == nil {
		s.campus.cache = make(map[string]*format.Image)
	}
	if im, ok := s.campus.cache[key]; ok {
		return im
	}
	im := s.art(name)
	s.campus.cache[key] = im
	return im
}

func (s *Session) campusPut(name string, x, y int) *format.Image {
	im := s.campusSprite(name)
	if im != nil {
		s.stamp(im, x, y, 256)
	}
	return im
}

// campusPutClipped 只画前 w 像素宽（職員室 bar 与角色信息 stbar 的进度裁剪）。
func (s *Session) campusPutClipped(name string, x, y, w int) {
	im := s.campusSprite(name)
	if im == nil || w <= 0 {
		return
	}
	w = min(w, im.Width)
	if w <= 0 {
		return
	}
	c := cut(im, 0, 0, w, im.Height, x, y)
	s.stamp(c, x, y, 256)
}

// closeCampusWindow 是 interspersed 窗口的统一退出：清理窗口并回到脚本继续状态。
func (s *Session) closeCampusWindow() {
	s.campus = campusPage{}
	s.routes = nil
	s.options = nil
	s.step = core.StepContinue
	s.dirty = true
	s.stageChanged = true
	s.next = time.Time{}
}

// ---------------------------------------------------------------------------
// type14 结局 CG 窗口（表 0x508a88，33 项，class ctor 0x434200 播放 staff.bgm）
// ---------------------------------------------------------------------------

func (s *Session) openCampusEndCG() {
	if s.campus.mode == "endcg" {
		return
	}
	s.campus = campusPage{active: true, mode: "endcg", lastTick: time.Now()}
	s.routes = nil
	s.options = nil
	s.step = core.StepWait
	s.dirty = true
	s.stageChanged = true
	// 0x4e1b0c 字符串即 "staff.bgm"（bgm.arc 中 staff.mid），原版类构造即开始播放。
	s.queue(0, "staff.bgm")
}

func (s *Session) stepCampusEndCG() {
	if s.campus.cgIdx >= len(kgEndCGTable) {
		s.closeCampusWindow()
		return
	}
	e := kgEndCGTable[s.campus.cgIdx]
	if s.campus.cgPhase == 0 {
		s.campus.cgAlpha += e.fade
		if s.campus.cgAlpha >= 256 {
			s.campus.cgAlpha = 256
			s.campus.cgPhase = 1
			s.campus.cgFrames = 0
		}
		return
	}
	s.campus.cgFrames++
	if s.campus.cgFrames < e.delay {
		return
	}
	s.campus.cgIdx++
	if s.campus.cgIdx >= len(kgEndCGTable) {
		// 最后一张是 bg_black.bgd（delay 0, fade 4）：淡黑后关窗，脚本从 s.pc 继续。
		s.closeCampusWindow()
		return
	}
	s.campus.cgAlpha = 0
	s.campus.cgPhase = 0
	s.campus.cgFrames = 0
}

func (s *Session) drawCampusEndCG() {
	s.frame.Clear(0xff000000)
	if s.campus.cgIdx < 0 || s.campus.cgIdx >= len(kgEndCGTable) {
		return
	}
	e := kgEndCGTable[s.campus.cgIdx]
	im := s.campusSprite(e.name)
	if im != nil {
		s.stamp(im, 0, 0, max(0, min(256, s.campus.cgAlpha)))
	}
}

// ---------------------------------------------------------------------------
// type21 職員室（sub_43e270 / 0x43e150）与 type20 角色信息（sub_43c450）
// ---------------------------------------------------------------------------

func (s *Session) openCampusOffice() {
	if s.campus.mode == "office" || s.campus.mode == "officechar" {
		return
	}
	s.campus = campusPage{active: true, mode: "office", hover: -1, press: -1, lastTick: time.Now()}
	s.routes = nil
	s.options = nil
	s.step = core.StepWait
	s.dirty = true
	s.stageChanged = true
}

func (s *Session) campusOfficeFinish() {
	if s.vars == nil {
		s.vars = make(map[int]int32)
	}
	// 職員室フラグ R69=1：職員室.scr@50 后续 ENTER map.scr 用该标志区分初次进入。
	s.vars[69] = 1
	s.closeCampusWindow()
}

func (s *Session) campusOfficeBackground() string {
	if s.vars == nil {
		return "bg11_0.bgd"
	}
	// 0x43e304..0x43e3a2：houre==14 && minute==50 或 houre==15 用 bg11_1，其余 bg11_0。
	if (s.vars[5] == 14 && s.vars[6] == 50) || s.vars[5] == 15 {
		return "bg11_1.bgd"
	}
	return "bg11_0.bgd"
}

// campusOfficeButtons 返回職員室 8 个按钮的命中矩形（左右按贴图尺寸，缺图用 118×26）。
func (s *Session) campusOfficeRect(i int) (x, y, w, h int) {
	b := kgOfficeButtons[i]
	w, h = 118, 26
	key := strings.ToLower(strings.TrimSuffix(b.off, ".vrm"))
	if s.campus.cache != nil {
		if im := s.campus.cache[key]; im != nil {
			w, h = im.Width, im.Height
		}
	}
	return b.x, b.y, w, h
}

func (s *Session) drawCampusOffice() {
	s.frame.Clear(0xff000000)
	s.campusPut(s.campusOfficeBackground(), 0, 0)
	// 5 行进度：g0 164×39 于 (476, 7+41*i)，bar 150×5 于 (490, 34+41*i)，宽 = min(150, tassei*3)。
	var r [5]int32
	if s.vars != nil {
		r = [5]int32{s.vars[128], s.vars[129], s.vars[130], s.vars[131], s.vars[132]}
	}
	for i := 0; i < 5; i++ {
		s.campusPut("g0.vrm", 476, 7+41*i)
		s.campusPutClipped("bar.vrm", 490, 34+41*i, int(r[i])*3)
	}
	if s.vars == nil || s.vars[69] == 0 {
		// 职員室未通过时不显示「就職」按钮（0x43ea1d 读 職員室フラグ）。
		s.campusPut("syoku.vrm", 334, 415)
	}
	for i := range kgOfficeButtons {
		b := kgOfficeButtons[i]
		name := b.off
		if s.campus.hover == i || s.campus.press == i {
			name = b.on
		}
		s.campusPut(name, b.x, b.y)
	}
}

func (s *Session) drawCampusOfficeChar() {
	s.frame.Clear(0xff000000)
	p := max(0, min(4, s.campus.character))
	var v kgCharInfoVarSet
	if p < len(kgCharInfoVars) {
		v = kgCharInfoVars[p]
	}
	s.campusPut(kgCharInfoBg[p], 0, 0)
	if s.vars == nil {
		return
	}
	if s.vars[v.ryou3] != 0 {
		s.campusPut("k_kan.vrm", 14, 228)
	}
	if t := s.vars[v.tassei]; t != 0 {
		s.campusPutClipped("stbar.vrm", 76, 62, int(t)*10)
	}
	// 前 7 个坐标是 charN_item1..7（i 图），后 6 个是 charN_info1..6（j 图）。
	for k := 0; k < 7; k++ {
		if v.item[k] < 0 || s.vars[v.item[k]] == 0 {
			continue
		}
		name := "st" + itoa(p+1) + "i" + itoa(k+1) + ".vrm"
		s.campusPut(name, kgCharInfoCoords[k][0], kgCharInfoCoords[k][1])
	}
	for k := 0; k < 6; k++ {
		if v.info[k] < 0 || s.vars[v.info[k]] == 0 {
			continue
		}
		name := "st" + itoa(p+1) + "j" + itoa(k+1) + ".vrm"
		s.campusPut(name, kgCharInfoCoords[7+k][0], kgCharInfoCoords[7+k][1])
	}
}

func itoa(n int) string {
	if n >= 0 && n < 10 {
		return string(rune('0' + n))
	}
	return ""
}

// ---------------------------------------------------------------------------
// type19 窃盗窗口
// ---------------------------------------------------------------------------

func (s *Session) openCampusTheft() {
	if s.campus.mode == "theft" {
		return
	}
	t := &kgTheftState{difficulty: s.difficulty, result: -1}
	for i := range 12 {
		t.slots[i] = -1
	}
	t.slots = s.theftInitSlots()
	// 0x457200 初始化：flag248/flag24c 在进入窗口时按初始 12 槽一次性计算，
	// 之后放入/移除不改变（原版两个字段此后无写入）。
	for _, row := range t.slots {
		if row < 0 {
			continue
		}
		if it, ok := s.campusItemByRow(row); ok {
			switch strings.ToLower(it.lname) {
			case "l65.vrm":
				t.flag248 = true
			case "l30.vrm", "l30m.vrm", "l30mm.vrm":
				t.flag24c = true
			}
		}
	}
	t.timer1 = theftTimerStart
	t.timer2 = theftTimerStart
	mode := s.theftMode()
	t.bgIdx = max(0, min(len(kgTheftBgInit)-1, mode))
	t.kaoIdx = t.bgIdx
	s.campus = campusPage{active: true, mode: "theft", hover: -1, press: -1, theft: t, lastTick: time.Now()}
	s.routes = nil
	s.options = nil
	s.step = core.StepWait
	s.dirty = true
	s.stageChanged = true
}

func (s *Session) theftInitSlots() [12]int {
	var slots [12]int
	for i := range slots {
		slots[i] = -1
		if s.vars == nil || s.vars[23+i] < 0 {
			continue
		}
		if it, ok := s.campusSlotItem(i); ok {
			slots[i] = it.row
		}
	}
	return slots
}

// theftMode 等价于 sub_456350：場所（R20）映射场景号，12 番地/傍晚再按 study（R35）。
func (s *Session) theftMode() int {
	if s.vars == nil {
		return 0
	}
	var place, study, evening int32
	if s.vars != nil {
		place, study, evening = s.vars[20], s.vars[35], s.vars[36]
	}
	switch place {
	case 1:
		return 3
	case 2:
		return 2
	case 3:
		return 0
	case 4:
		return 1
	case 8:
		return 8
	case 18:
		return 9
	case 12:
		if evening != 0 {
			switch study {
			case 1:
				return 7
			case 2:
				return 6
			case 3:
				return 4
			case 4:
				return 5
			}
		}
	}
	return 0
}

// theftPageInfo 计算 sub_456db0 的候选表参数：
//
//	bit   = page & 1
//	group: mode 0 时 page<4 -> 0，否则 2；mode 1 -> 1；mode 2 -> 3；mode 3 -> 4；
//	       mode 4 时 page<2 -> 0，否则 2（0x456ec5..0x456ed4 实测）；
//	       mode>=5 按 5/9->1、6->3、7->4、8->0、其余 0。
//	within = ptn[page/2]（mode>=5 固定 ptn[0]）
//	candRow = (group*19 + within)*2 + bit（0x506c08，190 行）。
func (s *Session) theftPageInfo() (mode, page, group, bit, candRow int, ok bool) {
	t := s.campus.theft
	if t == nil || s.vars == nil {
		return 0, 0, 0, 0, 0, false
	}
	mode = s.theftMode()
	page = max(0, min(7, 2*t.mainIdx+t.sub))
	valid := 2
	if mode == 0 {
		valid = 8
	} else if mode >= 1 && mode <= 4 {
		valid = 4
	}
	if page >= valid {
		return mode, page, 0, 0, 0, false
	}
	ptn := [4]int{int(s.vars[58]), int(s.vars[59]), int(s.vars[60]), int(s.vars[61])}
	bit = page & 1
	switch {
	case mode == 0:
		if page < 4 {
			group = 0
		} else {
			group = 2
		}
		group = group // within 仍取 ptn[page/2]
	case mode == 1:
		group = 1
	case mode == 2:
		group = 3
	case mode == 3:
		group = 4
	case mode == 4:
		if page < 2 {
			group = 0
		} else {
			group = 2
		}
	case mode >= 5:
		switch mode {
		case 5, 9:
			group = 1
		case 6:
			group = 3
		case 7:
			group = 4
		case 8:
			group = 0
		default:
			group = 0
		}
	}
	within := ptn[0]
	if mode < 5 {
		within = ptn[page/2]
	}
	if group < 0 || group > 4 || within < 0 || within > 18 {
		return mode, page, group, bit, 0, false
	}
	candRow = (group*19+within)*2 + bit
	if candRow < 0 || candRow >= len(kgTheftCandTable) {
		return mode, page, group, bit, 0, false
	}
	return mode, page, group, bit, candRow, true
}

// theftMFilterNames 对应 0x509f30 的 4 个字符串指针，与 kgTheftMFilterVars 一一对应。
var kgTheftMFilterNames = [4]string{"m67.vrm", "m68.vrm", "m69.vrm", "m70.vrm"}

type kgTheftCand struct {
	name string
	x, y int
	row  int // 对应物品表行号
}

// theftCandidates 计算当前二级页可放置的候选物（sub_456f40）：
//   - 取 kgTheftCandTable[candRow] 的非空 m 名；
//   - 去掉已经放进 12 槽的物品（同 m 名）；
//   - 角色道具标志 R198/R184/R185/R187 非零时分别去掉 m67/m68/m69/m70；
//   - 坐标按 name 匹配 kgTheftCoordRows[mode*8+page]，未匹配时找第一个空 coord 槽；
//     无坐标可落的候选不显示也不可点击。
func (s *Session) theftCandidates() []kgTheftCand {
	mode, page, group, _, candRow, ok := s.theftPageInfo()
	if !ok || s.campus.theft == nil {
		return nil
	}
	t := s.campus.theft
	t.group = group
	coordIdx := mode*8 + page
	if coordIdx < 0 || coordIdx >= len(kgTheftCoordRows) {
		return nil
	}
	coords := kgTheftCoordRows[coordIdx]
	var used [15]bool
	out := make([]kgTheftCand, 0, 15)
	for _, raw := range kgTheftCandTable[candRow] {
		if raw == "" {
			continue
		}
		name := strings.ToLower(raw)
		if s.theftMFiltered(name) || s.theftPlaced(name) {
			continue
		}
		it, ok := s.campusItemByMName(name)
		if !ok {
			continue
		}
		slot := -1
		for j, c := range coords {
			if used[j] || c.name == "" {
				continue
			}
			if strings.EqualFold(c.name, name) {
				slot = j
				break
			}
		}
		if slot < 0 {
			for j, c := range coords {
				if !used[j] && c.name == "" {
					slot = j
					break
				}
			}
		}
		if slot < 0 {
			continue
		}
		c := coords[slot]
		if c.x == 0 && c.y == 0 {
			// 空坐标槽在 (0,0)：原版同样不显示，也不给有效点击区域。
			continue
		}
		used[slot] = true
		out = append(out, kgTheftCand{name: name, x: c.x, y: c.y, row: it.row})
	}
	return out
}

func (s *Session) theftMFiltered(name string) bool {
	if s.vars == nil {
		return false
	}
	for k, fname := range kgTheftMFilterNames {
		if s.vars[kgTheftMFilterVars[k]] != 0 && name == fname {
			return true
		}
	}
	return false
}

func (s *Session) theftPlaced(name string) bool {
	t := s.campus.theft
	if t == nil {
		return false
	}
	it, ok := s.campusItemByMName(name)
	if !ok {
		return false
	}
	for _, row := range t.slots {
		if row == it.row {
			return true
		}
	}
	return false
}

// campusItemByRow / campusItemByMName 通过已解析的物品表反查（158 行小表）。
func (s *Session) campusItemByRow(row int) (campusItem, bool) {
	if s.book == nil {
		return campusItem{}, false
	}
	for _, it := range s.book.campusItems {
		if it.row == row {
			return it, true
		}
	}
	return campusItem{}, false
}

func (s *Session) campusItemByMName(mname string) (campusItem, bool) {
	if s.book == nil {
		return campusItem{}, false
	}
	mname = strings.ToLower(strings.TrimSuffix(mname, ".vrm"))
	for _, it := range s.book.campusItems {
		if strings.ToLower(strings.TrimSuffix(it.mname, ".vrm")) == mname {
			return it, true
		}
	}
	return campusItem{}, false
}

// theftApplyFlagRules 实现 sub_45b1e0 的 flag 规则表 0x503008（kgTheftFlagRules）：
//
//	branch 0（放入）：val>=2 时写 0（val<2 写 val）；
//	branch 1（移除）：val<2 时写 val^1，否则写 val-1。
//
// idx 为 45/46 的条目只在当前候选组 group==2 时生效，47/48 只在 group==3 时生效。
func (s *Session) theftApplyFlagRules(mname string, branch, group int) {
	t := s.campus.theft
	if t == nil {
		return
	}
	mname = strings.ToLower(mname)
	if branch == 1 && mname == "m134.vrm" {
		// 0x45b3d5..0x45b424：移除 m134 走特殊分支，不查 0x503008 表：
		// group==1 置 flag[4]=1；group==8 置 flag[20]=1；总是清 flag[30]=0。
		if group == 1 {
			t.flags[4] = 1
		}
		if group == 8 {
			t.flags[20] = 1
		}
		t.flags[30] = 0
		return
	}
	for _, r := range kgTheftFlagRules {
		if strings.ToLower(r.name) != mname {
			continue
		}
		for k, idx := range r.idx {
			if idx < 0 || idx >= len(t.flags) {
				continue
			}
			if (idx == 45 || idx == 46) && group != 2 {
				continue
			}
			if (idx == 47 || idx == 48) && group != 3 {
				continue
			}
			v := r.val[k]
			if branch == 0 {
				if v >= 2 {
					v = 0
				}
			} else {
				if v < 2 {
					v ^= 1
				} else {
					v--
				}
			}
			t.flags[idx] = v
		}
		return
	}
}

// theftApplyToggle 实现 sub_45b1e0 branch 2/3 的 14 行开关表 0x503b08：
// 命中时把对应 idx 写成常量 1（branch 2）或 2（branch 3）。
func (s *Session) theftApplyToggle(mname string, branch, group int) {
	t := s.campus.theft
	if t == nil {
		return
	}
	mname = strings.ToLower(mname)
	val := 1
	if branch == 3 {
		val = 2
	}
	for _, r := range kgTheftToggleRules {
		if strings.ToLower(r.name) != mname {
			continue
		}
		for _, idx := range r.idx {
			if idx < 0 || idx >= len(t.flags) {
				continue
			}
			// 0x45b589 分支 2/3 不比较 group，直接写所有非负 idx。
			t.flags[idx] = val
		}
		return
	}
}

// theftItemScore 实现 sub_45bb90 的计分（add=true 放入，add=false 移除）：
//   - 基础分为物品表 +12（campusItem.base）；
//   - l65.vrm 取 {50,-10}[flag248]（槽中是否已有 l65）；
//   - l30/l30m/l30mm 在 flag24c 非零（槽中已有 l30 系）时取负；
//   - 移除时整体再取负；点数为负时分数下限夹 0。
func (s *Session) theftItemScore(it campusItem, add bool) int {
	v := it.base
	lname := strings.ToLower(it.lname)
	t := s.campus.theft
	if t == nil {
		return 0
	}
	if lname == "l65.vrm" {
		// [ebx+0x248] 索引 0x503000 的 {50,-10}。
		if t.flag248 {
			v = -10
		} else {
			v = 50
		}
	}
	if (lname == "l30.vrm" || lname == "l30m.vrm" || lname == "l30mm.vrm") && t.flag24c {
		v = -v
	}
	if !add {
		v = -v
	}
	return v
}

func (s *Session) theftPlaceCandidate(idx int) {
	t := s.campus.theft
	if t == nil {
		return
	}
	cands := s.theftCandidates()
	if idx < 0 || idx >= len(cands) {
		return
	}
	c := cands[idx]
	it, ok := s.campusItemByMName(c.name)
	if !ok {
		return
	}
	slot := -1
	for i := range 12 {
		if t.slots[i] < 0 {
			slot = i
			break
		}
	}
	if slot < 0 {
		return
	}
	t.score = max(0, t.score+s.theftItemScore(it, true))
	t.slots[slot] = it.row
	t.slotKind[slot] = 0
	t.slotOn[slot] = true
	s.theftApplyFlagRules(c.name, 0, t.group)
	s.dirty = true
}

func (s *Session) theftRemoveSlot(slot int) {
	t := s.campus.theft
	if t == nil || slot < 0 || slot >= 12 || t.slots[slot] < 0 {
		return
	}
	it, ok := s.campusItemByRow(t.slots[slot])
	if ok {
		t.score = max(0, t.score+s.theftItemScore(it, false))
		if it.mname != "" {
			s.theftApplyFlagRules(it.mname, 1, t.group)
		}
	}
	t.slots[slot] = -1
	t.slotKind[slot] = 0
	t.slotOn[slot] = false
	s.dirty = true
}

// theftTimer1Writeback 对应 sub_453680：只在计时到点/玩家在 HUD 点击成功时调用。
// 把本地 12 槽紧凑后转成 F-NAME 索引写入 R23..34（空位写 -1），
// 再按 kgTheftTimer1Vars 条件写计时变量。普通退出不写 R23..34。
func (s *Session) theftTimer1Writeback() {
	t := s.campus.theft
	if t == nil || t.t1Done {
		return
	}
	t.t1Done = true
	if s.vars == nil {
		s.vars = make(map[int]int32)
	}
	j := 0
	for i := 0; i < 12; i++ {
		if t.slots[i] < 0 {
			continue
		}
		idx := int32(-1)
		if it, ok := s.campusItemByRow(t.slots[i]); ok {
			idx = s.campusFNameOfItem(it)
		}
		s.vars[23+j] = idx
		j++
	}
	for ; j < 12; j++ {
		s.vars[23+j] = -1
	}
	for _, rule := range kgTheftTimer1Vars {
		flagIdx, reg, val := rule[0], rule[1], rule[2]
		if flagIdx >= 0 && flagIdx < len(t.flags) && t.flags[flagIdx] != 0 {
			s.vars[reg] = int32(val)
		}
	}
}

// theftStopHUD 进入 60 帧结束倒计时：result=1 走成功写出，result=2 走被抓获（2+variant）。
func (s *Session) theftStopHUD(result int) {
	t := s.campus.theft
	if t == nil || t.stage != 2 {
		return
	}
	if result == 1 {
		s.theftTimer1Writeback()
	} else {
		t.t2Done = true
	}
	t.result = result
	t.stage = 3
	t.countdown = 60
	s.queue(1, "se03.sed")
	s.dirty = true
}

// theftEndButton 对应主菜单/二级页的小按钮或終了按钮：
// score==0 直接以结果 0 退出（prog_result=0 → 窃盗.scr 跳 next1.scr）；
// 否则抽 variant（0..39/40..64/65..89/90..99 → 0..3）进入 HUD 计时阶段。
func (s *Session) theftEndButton() {
	t := s.campus.theft
	if t == nil || t.stage > 1 {
		return
	}
	if t.score == 0 {
		t.result = 0
		s.theftFinish(0)
		return
	}
	n := rand.IntN(100)
	switch {
	case n < 40:
		t.variant = 0
	case n < 65:
		t.variant = 1
	case n < 90:
		t.variant = 2
	default:
		t.variant = 3
	}
	t.stage = 2
	t.timer1 = theftTimerStart
	t.timer2 = theftTimerStart
	t.t2Cool = 0
	t.t1Done = false
	t.t2Done = false
	t.frames = 0
	t.result = -1
	s.queue(0, "tousatu.bgm")
	s.dirty = true
}

// theftFinish 外层状态机 state 10 的统一出口：
//   - result==2 时改写为 2+variant（2..5，被抓获分支 c_g4_01..04）；
//   - R6(minute) += acc!=0 ? acc-10 : 0；
//   - R15(prog_result) = result；
//   - 12 个塗る flag 非零时按 kgPaintSlots 写入对应变量（sub_4519f0）；
//   - 关窗回 StepContinue，竊盗.scr@576 依 R15 分流。
func (s *Session) theftFinish(result int) {
	t := s.campus.theft
	if t == nil {
		return
	}
	if result == 2 {
		result = 2 + max(0, min(3, t.variant))
	}
	if s.vars == nil {
		s.vars = make(map[int]int32)
	}
	if t.acc != 0 {
		s.vars[6] += int32(t.acc - 10)
	}
	s.vars[15] = int32(result)
	for i, f := range kgPaintFlagIdx {
		if f < 0 || f >= len(t.flags) {
			continue
		}
		if v := t.flags[f]; v != 0 {
			s.vars[kgPaintSlots[i][1]] = int32(v)
		}
	}
	s.closeCampusWindow()
}

// stepTheftFrame 按 60fps 帧推进 HUD 计时（stage 2）与 60 帧倒计时（stage 3）。
func (s *Session) stepTheftFrame() {
	t := s.campus.theft
	if t == nil {
		return
	}
	switch t.stage {
	case 2:
		t.frames++
		// 每 10 帧（约 6Hz）推进一次计时条，兼顾原版难度差（kgTimer1Rates）与可视时长。
		// 原版 sub_4530e0 的逐帧递减依赖窗口定时器事件，这里用固定节拍，变量语义不变。
		if t.frames%10 == 0 {
			rate := 12
			if d := max(0, min(2, t.difficulty)); d < len(kgTimer1Rates) {
				rate = kgTimer1Rates[d]
			}
			t.timer1 -= rate
			if t.timer1 < theftTimer1Low {
				t.timer1 = theftTimer1Low
				s.theftStopHUD(1)
				return
			}
			// timer2 仅在 timer1 尚未触发时递减（0x453338 之后分支）。
			if t.t2Cool > 0 {
				t.t2Cool--
			} else {
				pair := kgTimer2Pairs[max(0, min(3, t.variant))]
				t.timer2 -= max(1, pair[0])
				t.t2Cool = pair[1]
				if t.timer2 < theftTimer2Low {
					t.timer2 = theftTimer2Low
					s.theftStopHUD(2)
					return
				}
			}
		}
	case 3:
		t.countdown--
		if t.countdown <= 0 {
			res := t.result
			if res < 0 {
				res = 1
			}
			s.theftFinish(res)
		}
	}
}

func (s *Session) drawTheftDigits(score, x, y int) {
	if score < 0 {
		return
	}
	if score == 0 {
		s.campusPut(kgTheftDigits[0], x, y)
		return
	}
	var digits [12]int
	n := 0
	for v := score; v > 0 && n < len(digits); v /= 10 {
		digits[n] = v % 10
		n++
	}
	cx := x
	for i := n - 1; i >= 0; i-- {
		s.campusPut(kgTheftDigits[digits[i]], cx, y)
		cx += 28
	}
}

func (s *Session) drawCampusTheft() {
	t := s.campus.theft
	if t == nil {
		return
	}
	s.frame.Clear(0xff000000)
	bg := kgTheftBgInit[max(0, min(len(kgTheftBgInit)-1, t.bgIdx))]
	if t.stage >= 2 {
		bg = kgTheftBgEnd[max(0, min(len(kgTheftBgEnd)-1, t.bgIdx))]
	}
	s.campusPut(bg, 0, 0)
	switch t.stage {
	case 0:
		// 主菜单：dai 大面板 + kao 立绘 + 4 个主按钮卡(470, 62+67*i) + 小结束按钮(523,353)。
		s.campusPut(kgTheftDai[0], 0, 0)
		s.campusPut(kgTheftKao[max(0, min(len(kgTheftKao)-1, t.kaoIdx))], 20, 40)
		for i := 0; i < 4 && i < len(kgTheftSenBG); i++ {
			name := kgTheftSenBG[i]
			if s.campus.hover == i || s.campus.press == i {
				// sen01on 是原盘唯一带高亮的主按钮图，悬停第一张时用它提亮。
				if i == 0 {
					name = "sen01on.vrm"
				}
			}
			s.campusPut(name, 470, 62+67*i)
		}
		s.campusPut(kgTheftSenBG[min(4, len(kgTheftSenBG)-1)], 470, 350)
		s.drawTheftDigits(t.score, 24, 24)
	case 1:
		mode := s.theftMode()
		page := max(0, min(7, 2*t.mainIdx+t.sub))
		coordIdx := max(0, min(len(kgTheftCoordRows)-1, mode*8+page))
		// 场景原图：整行坐标物都画出来（候选可点，其余为布景）。
		for _, c := range kgTheftCoordRows[coordIdx] {
			if c.name == "" || (c.x == 0 && c.y == 0) {
				continue
			}
			s.campusPut(c.name, c.x, c.y)
		}
		// 12 槽：原盘 l 图贴入 kgRaw503d70 的三列四行坐标（156/261/366 × 285..386）。
		for i := 0; i < 12; i++ {
			if t.slots[i] < 0 {
				continue
			}
			if it, ok := s.campusItemByRow(t.slots[i]); ok {
				s.campusPut(it.lname, kgRaw503d70[2*i], kgRaw503d70[2*i+1])
			}
		}
		// 右上两张二级页切换大按钮（kgTheftSubBtns 的 sen 组）：
		cur := (2 * t.mainIdx) % len(kgTheftSubBtns)
		for k := 0; k < 2; k++ {
			btn := kgTheftSubBtns[(cur+k)%len(kgTheftSubBtns)]
			name := btn.normal
			if (k == 0 && t.sub == 0) || (k == 1 && t.sub == 1) {
				name = btn.click
			}
			if s.campus.hover == 100+k || s.campus.press == 100+k {
				name = btn.click
			}
			s.campusPut(name, 470, 10+105*k)
		}
		// 終了按钮（原盘 owarion.vrm）。
		s.campusPut("owarion.vrm", 498, 350)
		s.drawTheftDigits(t.score, 16, 16)
	default:
		// 结算 HUD：n_bg / n_ren(33,214) / 抓获立绘 n_c2..5 / keika 图标 / 数字。
		s.campusPut("n_bg.vrm", 0, 0)
		if c := kgTheftCaught[max(0, min(len(kgTheftCaught)-1, t.variant))]; c != "" {
			s.campusPut(c, 0, 0)
		}
		s.campusPut("n_c1.vrm", max(0, min(640, t.timer1)), 214)
		s.campusPut("n_ren.vrm", 33, 214)
		for i := 0; i < 4 && i < len(kgTheftKeika); i++ {
			s.campusPut(kgTheftKeika[i], 500, 120+25*i)
		}
		s.drawTheftDigits(t.score, 20, 20)
	}
}

// campusTheftHit 在 x,y 处命中控件，返回 (kind, idx)：
// kind: -1 无，0 主按钮(0..3)，1 小结束按钮，2 二级页按钮(0/1)，3 候选物，4 槽位。
func (s *Session) campusTheftHit(x, y int) (kind, idx int) {
	t := s.campus.theft
	if t == nil {
		return -1, -1
	}
	inside := func(l, top, r, b int) bool { return x >= l && x <= r && y >= top && y <= b }
	switch t.stage {
	case 0:
		for i := 0; i < 4; i++ {
			if inside(470, 62+67*i, 640, 100+67*i) {
				return 0, i
			}
		}
		if inside(523, 353, 640, 379) || inside(470, 350, 640, 446) {
			return 1, 0
		}
	case 1:
		if inside(470, 10, 640, 106) {
			return 2, 0
		}
		if inside(470, 115, 640, 211) {
			return 2, 1
		}
		if inside(523, 353, 640, 379) || inside(498, 350, 640, 400) {
			return 1, 0
		}
		for i := 0; i < 12; i++ {
			sx, sy := kgRaw503d70[2*i], kgRaw503d70[2*i+1]
			if t.slots[i] >= 0 && inside(sx, sy, sx+103, sy+23) {
				return 4, i
			}
		}
		cands := s.theftCandidates()
		for i := len(cands) - 1; i >= 0; i-- {
			c := cands[i]
			if inside(c.x, c.y, c.x+155, c.y+103) {
				return 3, i
			}
		}
	}
	return -1, -1
}

func (s *Session) campusTheftPointer(op uint32, x, y int) {
	t := s.campus.theft
	if t == nil {
		return
	}
	kind, idx := s.campusTheftHit(x, y)
	if op == 5 || op == 6 || op == 0 {
		hover := -1
		if kind == 0 || kind == 2 {
			hover = idx
			if kind == 2 {
				hover = 100 + idx
			}
		}
		if hover != s.campus.hover {
			s.campus.hover = hover
			s.dirty = true
		}
		return
	}
	if op == 2 || op == 7 {
		s.campus.press = -1
		return
	}
	if op == 4 {
		// 右键：二级页退回主菜单；其余阶段不改变进度。
		if t.stage == 1 {
			t.stage = 0
			s.campus.hover = -1
			s.dirty = true
		}
		return
	}
	if op != 1 && op != 3 {
		return
	}
	// stage 2(HUD) 点击=在计时到位时停手（成功分支 result=1）；stage 3 倒计时点击立即结束。
	if t.stage == 2 {
		if op == 1 {
			s.discardGameUp = true
		}
		s.theftStopHUD(1)
		return
	}
	if t.stage == 3 {
		if op == 1 {
			s.discardGameUp = true
		}
		res := t.result
		if res < 0 {
			res = 1
		}
		s.theftFinish(res)
		return
	}
	if kind < 0 {
		return
	}
	if op == 1 {
		// 按下即触发动作，并由 Session.Pointer 入口吞掉随后的松开/取消事件，
		// 避免一次点击在新阶段或新窗口里重复触发。op3 单独 tap 路径不设置该标记，
		// 以便无按下态的 CAPI 客户端可以连续发送多次 tap。
		s.discardGameUp = true
	}
	s.campus.press = idx
	switch kind {
	case 0:
		// 主按钮只决定二级页组（mainIdx 0..3），场景背景/立绘仍按 場所 对应的 mode。
		t.mainIdx = idx
		t.sub = 0
		t.acc += 10
		t.stage = 1
		s.campus.hover = -1
		s.campus.press = -1
	case 1:
		s.campus.press = -1
		s.theftEndButton()
	case 2:
		t.sub = idx & 1
		s.campus.press = -1
	case 3:
		s.campus.press = -1
		s.theftPlaceCandidate(idx)
	case 4:
		s.campus.press = -1
		s.theftRemoveSlot(idx)
	}
	s.dirty = true
}

// ---------------------------------------------------------------------------
// 非地图窗口的统一分流与绘制
// ---------------------------------------------------------------------------

// campusWindowAnimating 供 State() 设置 16ms 唤醒：只有结局 CG 淡入与窃盗倒计时需要逐帧推进；
// 職員室/角色信息是纯静态贴图窗口，点击由 Pointer 事件即时刷新，不空转轮询。
func (s *Session) campusWindowAnimating() bool {
	return s.campusModalActive() && (s.campus.mode == "endcg" || s.campus.mode == "theft")
}

// tickCampusWindow 按真实时间推进 CG/倒计时/窃盗计时（由 Run/Advance 经 tickTimedGame 调用）。
func (s *Session) tickCampusWindow(now time.Time) bool {
	if !s.campusModalActive() || s.panel.page != "" {
		return false
	}
	if s.campus.mode == "office" || s.campus.mode == "officechar" {
		return false
	}
	if s.campus.lastTick.IsZero() {
		s.campus.lastTick = now
		return false
	}
	elapsed := now.Sub(s.campus.lastTick)
	if elapsed < 16*time.Millisecond {
		return false
	}
	frames := int(elapsed / (16 * time.Millisecond))
	if frames > 6 {
		frames = 6
		// 宿主卡顿后不补帧，避免一次跨过多个结束状态。
		s.campus.lastTick = now
	} else {
		s.campus.lastTick = s.campus.lastTick.Add(time.Duration(frames) * 16 * time.Millisecond)
	}
	s.stepCampusFrames(frames)
	return true
}

// stepCampusFrames 推进 n 帧（单测直接调用，输入不经过真实时间）。
func (s *Session) stepCampusFrames(n int) {
	for ; n > 0 && s.campusModalActive(); n-- {
		switch s.campus.mode {
		case "endcg":
			s.stepCampusEndCG()
		case "theft":
			s.stepTheftFrame()
		}
	}
	s.dirty = true
}

func (s *Session) drawCampusWindow() {
	switch s.campus.mode {
	case "endcg":
		s.drawCampusEndCG()
	case "office":
		s.drawCampusOffice()
	case "officechar":
		s.drawCampusOfficeChar()
	case "theft":
		s.drawCampusTheft()
	}
}

func (s *Session) campusWindowPointer(op uint32, x, y int32) (core.Step, error) {
	switch s.campus.mode {
	case "endcg":
		// CG 窗任意点击/右键结束并从 s.pc 继续（不改写 replay 或任何脚本变量）。
		if op == 1 || op == 3 || op == 4 {
			if op == 1 {
				s.discardGameUp = true
			}
			s.closeCampusWindow()
		}
		return s.step, nil
	case "office":
		if op == 4 || op == 7 {
			if op == 4 {
				s.discardGameUp = true
			}
			s.campusOfficeFinish()
			return s.step, nil
		}
		hit := -1
		for i := range kgOfficeButtons {
			bx, by, bw, bh := s.campusOfficeRect(i)
			if int(x) >= bx && int(x) < bx+bw && int(y) >= by && int(y) < by+bh {
				hit = i
				break
			}
		}
		switch op {
		case 5, 6, 0:
			if hit != s.campus.hover {
				s.campus.hover = hit
				s.dirty = true
			}
		case 2:
			s.campus.press = -1
			s.dirty = true
		case 1:
			s.campus.press = hit
			if hit >= 0 {
				s.discardGameUp = true
				s.campusOfficeClick(hit)
			}
			s.dirty = true
		case 3:
			// 无按下态的 tap（CAPI 兼容）：按下态刚被 op1 消费过时不重复触发。
			if s.campus.press < 0 && hit >= 0 {
				s.campusOfficeClick(hit)
			}
			s.campus.press = -1
			s.dirty = true
		}
		return s.step, nil
	case "officechar":
		if op == 1 || op == 3 || op == 4 {
			if op == 1 {
				s.discardGameUp = true
			}
			s.campus.mode = "office"
			s.campus.hover = -1
			s.campus.press = -1
			s.dirty = true
		}
		return s.step, nil
	case "theft":
		s.campusTheftPointer(op, int(x), int(y))
		return s.step, nil
	}
	return s.step, nil
}

func (s *Session) campusOfficeClick(hit int) {
	switch {
	case hit >= 0 && hit < 5:
		s.campus.mode = "officechar"
		s.campus.character = hit
		s.campus.hover = -1
		s.campus.press = -1
	case hit == 5:
		// 原版「保存」按钮：打开存读档面板覆盖在職員室上，取消后仍回職員室。
		s.openPanel("save")
	case hit == 6:
		s.openPanel("load")
	case hit == 7:
		s.campusOfficeFinish()
	}
}

func (s *Session) campusWindowKey(code uint32) (core.Step, error) {
	switch s.campus.mode {
	case "endcg":
		s.closeCampusWindow()
	case "office":
		if code == 27 {
			s.campusOfficeFinish()
		}
	case "officechar":
		switch code {
		case 27, 13, 32, 37, 38, 39, 40:
			s.campus.mode = "office"
			s.campus.hover = -1
			s.campus.press = -1
			s.dirty = true
		}
	case "theft":
		t := s.campus.theft
		if t == nil {
			return s.step, nil
		}
		switch t.stage {
		case 0:
			// 主菜单 ESC 不退出（必须点小结束按钮，保持 prog_result 判定路径）。
		case 1:
			if code == 27 || code == 37 {
				t.stage = 0
				s.campus.hover = -1
				s.dirty = true
			}
		case 2:
			if code == 27 || code == 13 || code == 32 {
				s.theftStopHUD(1)
			}
		case 3:
			if code == 27 || code == 13 || code == 32 || code == 4 || code == 6 {
				res := t.result
				if res < 0 {
					res = 1
				}
				s.theftFinish(res)
			}
		}
	}
	return s.step, nil
}
