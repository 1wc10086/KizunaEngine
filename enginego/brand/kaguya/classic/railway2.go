package classic

import (
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// 二代（最終痴漢電車2）mode 9 实时小游戏（op 0x54，sub_44b578）。
//
// 伪C 与机器码依据（GAME_SYS.EXE，VA 以 0x400000 为基址）：
//   状态分发 0x41b120 -> 表 0x4a5e64/0x4a5e68，字段 af8（0..13）对应 0x4a5e68 的 14 个状态函数：
//     0 41b140 读 vars[21](role) 与 vars[22+role](stage)，BGM chikan1/chikan2.bgm，
//       组 flags=0x1e0 | railFlags(0x11c+4i 置 bit 9+i；0x138+4i 置 bit 16+i)。
//       若 flags & roleMask[role] == roleMask[role]：vars[20]=slot+stage*4 并运行 nakPlug[role] 子脚本，
//       返回后进状态 1。背景为 vram02 与行表 res[variant]。
//     1 41b370 / 2 41b390：b24=0 命令层（列表 b50），b24=1 记录层（列表 b60）。
//       层0 确认建当前命令的子项列表并置 b24=1；层1 确认且选中有效：清子项、sub_41af90 更新 repeat、
//       sub_41aec0 改 flags，进状态 4。取消：层1 回层0 重建命令列表；层0 进状态 3。
//     3 41bad0 取消退出：普通模式写 env 0xe4+(stage+role*2)*4=1（markRailway），
//       vars[22+role] = min(stage+1, 1)，vars[2]++，再以保存的脚本名与保存位置恢复主剧本。
//       特殊回放模式（engine+0x19da8 != 0，对应 s.parent != nil）不改 env/stage/vars[2]。
//     4 41bc30：timer=rec.times[repeat]（无难度缩放；负值 positive=false 并取绝对值），
//       sub_419100 选预览 CG 与 b44，b44 非 0 进状态 5 否则直接进状态 6。
//     5 41bdf0：预览转场后进状态 6。
//     6 41bf20：vars[20]=rec.scores[repeat]，运行当前行 tcom 子脚本，返回后进状态 7。
//     7 41bf80：清场进状态 8。
//     8 41bfa0：每 1/60s 帧 timer--，positive 时 good=min(200,good+1) 否则 bad=min(200,bad+1)。
//       归零判升级：slot 0->1 需 good>49；1->2 需 good>99 且 flags&6==6；
//       2->3 需 good>149 且 (flags&6==6 || flags&0x18!=0)；slot 上限 3，无直接胜利跳出。
//       SE：positive 且升级 lvup.wav、positive 未升级 goodup.wav、negative badup.wav；对象 299/300 进状态 9。
//     9 41c340：结果精灵动画结束后进状态 10（Go 用固定帧数，点击可跳过）。
//    10 41c5b0：若本次升级，vars[20]=slot 并运行 tak001tcom 子脚本，然后进状态 11。
//    11 41c600：若 b44 或升级重画行背景 CG，进状态 12。
//    12 41c660：若升级且 flags&roleMask==roleMask，vars[20]=slot+stage*4 并运行 nakPlug[role]，
//       进状态 13。
//    13 41c6f0：bad<200 重建命令列表回状态 2；bad>=200 时 role 0..4 写 vars[3+role]=1、vars[1]=1
//       并退出小游戏运行 mis001，role 5 运行 yuz012e，role 6 运行 kyo011e（不写失败变量）。
//
// 行/表地址（PE 静态表，已逐条核对机器码）：
//   角色表 0x4a5e10（stride 0xc）：+0 rowsPtr，+4 roleMask，+8 nakPlug 名指针。
//   行地址 = rowsPtr + (stage*4+slot)*0x10；行 stride 0x10：
//     +0 cmdPtr，+4 resPtr（按 textIdx*8+variant 索引的字符串指针表，共 6*8=48 项），
//     +8 lblPtr，+0xc tcom 名指针。
//   命令项 stride 0x14：+0 recPtr，+4 objId（0xffffffff 结束，同时是菜单条精灵号），
//     +8 req1（1 通配，否则必需 flags 掩码），+0xc forbid（1 通配，否则全中即隐藏），
//     +0x10 req2（0 通配，否则必需掩码）。0x419519/0x419533/0x419548 已核实偏移。
//   记录 stride 0x48：+0 id（0xffffffff 结束，同时是子项菜单条精灵号），+4 cover 串（非空优先作 CG，
//     且 b44=rec.special(+8)），+0xc textIdx，+0x10 req1（1 通配必需），+0x14 req2（0 通配必需，
//     0x419a6e 机器码为 test/and/cmp/jne 必需判定），+0x18 times[6]，+0x30 scores[6]。
//   菜单条精灵裁片表 0x4930d8：dw(0x4930d8+id*4) 指向 16 字节 RECT（相邻 id 指针差 16），
//     在 vram01 图集上裁切命令/子项标签。

// cstrAt 读取 addr 处的内联 C 字符串。
// 与 p.name（入参为“指向字符串指针的地址”，内部多解引用一次）区分：
// railway2Table 各表项 dw() 读出的已经是字符串首地址，再用 p.name 会把字符串前 4 字节
// 当成指针去取，导致 tcom/nakPlug/res/cover/thumbs 全部变成空串（背景 CG 与子脚本丢失）。
func (p program) cstrAt(addr uint32) string {
	b := p.at(addr)
	if len(b) == 0 {
		return ""
	}
	if len(b) > 260 {
		b = b[:260]
	}
	return strings.ToLower(plain(b))
}

type railway2Record struct {
	id, textIdx, special     int
	cover                    string
	req1, req2               int
	times, scores            [6]int
}

type railway2Command struct {
	id, req1, forbid, req2 int
	recs                   []railway2Record
}

type railway2Row struct {
	cmds []railway2Command
	res  [48]string // resPtr 指针表：下标 textIdx*8 + variant
	tcom string
}

type railway2Table struct {
	rows     [7][2][4]railway2Row
	roleMask [7]uint32
	nakPlug  [7]string
	thumbs    [14]string
	rects     map[int]mapSprite
	bars      map[int]mapSprite // 菜单底框条 normal（0x11b..0x126，0x4930d8 第 0 帧）
	barsHover map[int]mapSprite // 菜单底框条 hover/selected（第 1 帧）
}

// 只做静态表解析，不接触磁盘；随 railwayTables 一次完成并缓存。
func (p program) railway2Table() *railway2Table {
	t := &railway2Table{rects: make(map[int]mapSprite), bars: make(map[int]mapSprite), barsHover: make(map[int]mapSprite)}
	// 原版 sub_4194c0/sub_4199f0 每个可见列表项用 key=0x11b+i 的精灵作底框条（第 0/1 帧分别为普通/选中），
	// 文字条 key 才是 cmd.obj 或 rec.id；两者都取自 vram02，不存在物品图标裁片。
	for i := 0; i < 12; i++ {
		id := 0x11b + i
		if rows := p.spriteRows(0x4930d8, id, 2); len(rows) > 0 {
			t.bars[id] = rows[0]
			if len(rows) > 1 {
				t.barsHover[id] = rows[1]
			}
		}
	}
	dw := func(a uint32) (uint32, bool) {
		b := p.at(a)
		if len(b) < 4 {
			return 0, false
		}
		return uint32(num(b)), true
	}
	first, ok := dw(0x4a5e10)
	if !ok || first == 0 || first < 0x1000 {
		return nil
	}
	for role := 0; role < 7; role++ {
		base := uint32(0x4a5e10 + role*0xc)
		rowsPtr, ok1 := dw(base)
		mask, ok2 := dw(base + 4)
		tcomPtr, ok3 := dw(base + 8)
		if !ok1 || !ok2 || !ok3 || rowsPtr == 0 {
			return nil
		}
		t.roleMask[role] = mask
		if tcomPtr != 0 {
			t.nakPlug[role] = p.cstrAt(tcomPtr)
		}
		slots := 8 // 角色 0..4：2 stage × 4 slot
		if role >= 5 {
			slots = 4 // yuz/kyo 只有 stage 0 的 4 行
		}
		for k := 0; k < slots; k++ {
			rowAddr := rowsPtr + uint32(k*0x10)
			cmdPtr, _ := dw(rowAddr)
			resPtr, _ := dw(rowAddr + 4)
			scrPtr, _ := dw(rowAddr + 0xc)
			r := railway2Row{}
			if scrPtr != 0 {
				r.tcom = p.cstrAt(scrPtr)
			}
			if resPtr != 0 {
				// 每个 textIdx 占 0x20 字节（8 个 variant 字符串指针），sub_419100 按 v6*0x20+... 取值。
				for j := 0; j < len(r.res); j++ {
					sp, ok := dw(resPtr + uint32(j*4))
					if ok && sp != 0 && sp >= 0x1000 {
						r.res[j] = p.cstrAt(sp)
					}
				}
			}
			if cmdPtr != 0 && cmdPtr >= 0x1000 {
				for ci := 0; ci < 32; ci++ {
					ea := cmdPtr + uint32(ci*0x14)
					obj, ok := dw(ea + 4)
					if !ok || obj == 0xffffffff {
						break
					}
					recPtr, _ := dw(ea)
					r1, _ := dw(ea + 8)
					fb, _ := dw(ea + 12)
					r2, _ := dw(ea + 16)
					cmd := railway2Command{id: int(obj), req1: int(r1), forbid: int(fb), req2: int(r2)}
					if _, seen := t.rects[int(obj)]; !seen {
						if rows := p.spriteRows(0x4930d8, int(obj), 1); len(rows) > 0 {
							t.rects[int(obj)] = rows[0]
						}
					}
					if recPtr != 0 && recPtr >= 0x1000 {
						for ri := 0; ri < 64; ri++ {
							ra := recPtr + uint32(ri*0x48)
							id, ok := dw(ra)
							if !ok || id == 0xffffffff {
								break
							}
							coverPtr, _ := dw(ra + 4)
							sp, _ := dw(ra + 8)
							ti, _ := dw(ra + 0xc)
							req1, _ := dw(ra + 0x10)
							req2, _ := dw(ra + 0x14)
							rec := railway2Record{id: int(id), special: int(sp), textIdx: int(ti), req1: int(req1), req2: int(req2)}
							if coverPtr != 0 && coverPtr >= 0x1000 {
								rec.cover = p.cstrAt(coverPtr)
							}
							for j := 0; j < 6; j++ {
								v, _ := dw(ra + 0x18 + uint32(j*4))
								rec.times[j] = int(int32(v))
								v2, _ := dw(ra + 0x30 + uint32(j*4))
								rec.scores[j] = int(int32(v2))
							}
							if _, seen := t.rects[int(id)]; !seen {
								if rows := p.spriteRows(0x4930d8, int(id), 1); len(rows) > 0 {
									t.rects[int(id)] = rows[0]
								}
							}
							cmd.recs = append(cmd.recs, rec)
						}
					}
					r.cmds = append(r.cmds, cmd)
				}
			}
			stage, slot := k/4, k%4
			if stage < 2 {
				t.rows[role][stage][slot] = r
			}
		}
	}
	for j := 0; j < 14; j++ {
		if sp, ok := dw(0x4a80d0 + uint32(j*4)); ok && sp != 0 && sp >= 0x1000 {
			t.thumbs[j] = p.cstrAt(sp)
		}
	}
	return t
}

// 原版 af8 状态编号（0x4a5e68 索引）。
const (
	rail2StInit       = 0
	rail2StMenuInit   = 1
	rail2StMenu       = 2
	rail2StAbort      = 3
	rail2StPrepare    = 4
	rail2StPreview    = 5
	rail2StTcom       = 6
	rail2StClear      = 7
	rail2StTiming     = 8
	rail2StEffect     = 9
	rail2StLevelUp    = 10
	rail2StRedraw     = 11
	rail2StPlugCheck  = 12
	rail2StRoundCheck = 13
)

type railway2Game struct {
	tab   *railway2Table
	role  int // b04
	stage int // b08
	slot  int // b0c

	state   int  // af8
	layer   int  // b24：0 命令层，1 记录层
	selCmd  int  // b14：在 visCmds 中的位置（原表 ci = visCmds[selCmd]）
	selRec  int  // b1c：在 visRecs 中的位置（原表 ri = visRecs[selRec]）

	visCmds []int // b50：存原表命令下标 ci
	visRecs []int // b60：当前命令下存原表记录下标 ri

	flags   uint32 // b10
	good    int    // b34
	bad     int    // b38
	timer   int    // b3c
	positive bool  // b40
	repeat  int    // b30
	lastCI  int    // b28：上一次的原表命令下标
	lastRI  int    // b2c：上一次的原表记录下标

	upgraded     bool // b48
	previewFlag  bool // b44
	curRec       railway2Record

	cgName string
	cg     *format.Image

	stateTimer int
	timerMax   int // 计时条长度比例的分母（原版计时初值，避免计时中缩放比例跳动）
	done       bool
	auto       bool

	// 子脚本压栈/恢复：小游戏进入时保存主 scenario（pc 指向 0x54 之后），
	// tcom/nakPlug 子脚本通过 s.enter(name, true) 压栈执行，0x27 或自然读完时拦截返回。
	resume           scenario
	stackBase        int
	inScript         bool
	scriptStackDepth int
	afterScript      int

	pendingPress bool
	pressIndex   int

	sheet  *format.Image // vram01（菜单条精灵图集）
	bg     *format.Image // vram02 / molestbg
	thumb  *format.Image // s_yun010 等角色头像

	origin, last time.Time
	acc          time.Duration
}

func (g *railway2Game) active() bool { return g != nil && !g.done }

// railway2Active 仅在子脚本不在前台时接管输入/计时/绘制；子脚本运行期间走普通 ADV 流程。
func (s *Session) railway2Active() bool {
	return s.rail2 != nil && s.rail2.active() && !s.rail2.inScript
}

func (s *Session) startRailway2(x, y int, d, raw []byte) error {
	// sub_44b578：y != 0 只返回，不进入 mode 9。
	if y != 0 {
		return nil
	}
	who := int(s.vars[21])
	if who < 0 || who >= 7 {
		return bad
	}
	stage := int(s.vars[22+who])
	if stage < 0 || who >= 5 || stage > 1 {
		stage = 0 // yuz/kyo 只有 stage 0 行表
	}
	var tab *railway2Table
	if s.book != nil && s.book.story != nil && s.book.story.rail != nil {
		tab = s.book.story.rail.r2
	}
	if tab == nil {
		return bad
	}
	if s.vars == nil {
		s.vars = make(map[int]int32)
	}
	g := &railway2Game{
		tab: tab, role: who, stage: stage, slot: 0,
		layer: 0, selCmd: -1, selRec: -1, lastCI: -1, lastRI: -1,
		flags: 0x1e0, auto: s.effectOptions.continueGame,
		afterScript: -1, resume: s.scenario, stackBase: len(s.stack),
		pressIndex: -1, origin: time.Now(), last: time.Now(),
	}
	for i := 0; i < 7; i++ {
		if s.book.railFlags[0x11c+4*i] {
			g.flags |= 1 << uint(9+i)
		}
	}
	for i := 0; i < 3; i++ {
		if s.book.railFlags[0x138+4*i] {
			g.flags |= 1 << uint(16+i)
		}
	}
	// sub_41b140（0x41b1de）通过虚函数 +0x54 把 vram02 加载进槽 1 作为菜单精灵图集；
	// molestbg 属于 0x41e0f0 回想角色选择类（sub_41cc60 的调用方），不是本小游戏的背景。
	g.sheet = s.art("vram02")
	g.bg = s.art("vram02")
	if idx := who*2 + min(1, g.stage); idx < len(tab.thumbs) {
		g.thumb = s.art(tab.thumbs[idx])
	}
	if g.thumb == nil && who*2 < len(tab.thumbs) {
		g.thumb = s.art(tab.thumbs[who*2])
	}
	s.rail2 = g
	s.options, s.routes, s.world = nil, nil, nil
	var layers [16]layer
	s.replaceLayers(layers)
	s.rail2SetBaseCG(g)

	// 状态 0（41b140）：BGM 与满角色掩码开场 nakPlug。
	bgm := "chikan1.bgm"
	if who >= 5 || stage != 0 {
		bgm = "chikan2.bgm"
	}
	s.queue(0, bgm)
	if m := tab.roleMask[who]; m != 0 && g.flags&m == m {
		s.vars[20] = int32(g.slot + g.stage*4)
		if s.runRail2Script(g, tab.nakPlug[who], rail2StMenuInit) {
			return nil
		}
	}
	s.rail2EnterState(g, rail2StMenuInit)
	s.startTimedGame(g.origin)
	return nil
}

func (s *Session) row2Current(g *railway2Game) railway2Row {
	st := g.stage
	if g.role >= 5 {
		st = 0
	}
	sl := min(3, max(0, g.slot))
	return g.tab.rows[g.role][st][sl]
}

// sub_418f00：背景 CG 取行表 res[variant]（下标直接是 0..7 的 variant，不是 textIdx*8+variant）。
func (s *Session) rail2SetBaseCG(g *railway2Game) {
	row := s.row2Current(g)
	name := row.res[rail2TextIndex(g.slot, g.flags)]
	g.cgName = name
	g.cg = s.loadCG(name)
}

// loadCG 解码 cg_ 组图片；stage.go 对 cg_ 组同样用 key=false（AP/AO 自带 alpha，不抠绿底）。
func (s *Session) loadCG(name string) *format.Image {
	if name == "" {
		return nil
	}
	b, err := s.resource(name, "cg_")
	if err != nil {
		return nil
	}
	return keyedPicture(b, false)
}

// runRail2Script 对应原版 sub_41b0e0(a0, name, 4, 0)：在 mode 9 内压栈运行子脚本并回到小游戏。
func (s *Session) runRail2Script(g *railway2Game, name string, after int) bool {
	if name == "" {
		return false
	}
	// 用干净的 g.resume 入栈，保证栈内帧就是恢复点本身。
	s.scenario = g.resume
	g.inScript = true
	g.afterScript = after
	g.scriptStackDepth = len(s.stack) + 1
	if err := s.enter(name, true); err != nil {
		g.inScript = false
		g.afterScript = -1
		s.scenario = g.resume
		return false
	}
	s.options, s.routes, s.world = nil, nil, nil
	s.step = core.StepContinue
	s.dirty = true
	return true
}

// leaveRailway2Script 在子脚本最外层 0x27 或自然读完字节时返回小游戏指定状态。
// 只拦截栈深等于 scriptStackDepth 的一层；子脚本内部再 CALL 的子脚本照常走 s.leave()。
func (s *Session) leaveRailway2Script() bool {
	g := s.rail2
	if g == nil || !g.inScript || len(s.stack) != g.scriptStackDepth {
		return false
	}
	s.stack[len(s.stack)-1] = scenario{}
	s.stack = s.stack[:len(s.stack)-1]
	s.scenario = g.resume
	g.inScript = false
	next := g.afterScript
	g.afterScript = -1
	now := time.Now()
	g.last, g.acc = now, 0
	s.rail2EnterState(g, next)
	if !g.done && !g.inScript {
		s.startTimedGame(now)
	}
	s.dirty = true
	return true
}

// rail2EnterState 执行原版 af8 各状态的单次入口/立即推进逻辑；常驻态（2、5、8、9）在此停住。
func (s *Session) rail2EnterState(g *railway2Game, st int) {
	if g == nil || g.done {
		return
	}
	switch st {
	case rail2StMenuInit, rail2StMenu:
		s.rail2BuildMenu(g)
	case rail2StPreview:
		g.state = rail2StPreview
		g.stateTimer = 18
		if b, err := s.resource(g.cgName, "cg_"); err == nil {
			g.cg = keyedPicture(b, false)
		}
		s.dirty = true
	case rail2StTcom:
		g.state = rail2StTcom
		s.vars[20] = int32(g.curRec.scores[g.repeat])
		tcom := s.row2Current(g).tcom
		if !s.runRail2Script(g, tcom, rail2StClear) {
			s.rail2EnterState(g, rail2StClear)
		}
	case rail2StClear, rail2StTiming:
		// 状态 7 清场后直接进入状态 8 计时。
		g.state = rail2StTiming
		g.timerMax = max(1, g.timer)
		g.last = time.Now()
		g.acc = 0
		s.dirty = true
	case rail2StEffect:
		g.state = rail2StEffect
		g.stateTimer = 30
		s.dirty = true
	case rail2StLevelUp:
		if g.upgraded {
			s.vars[20] = int32(g.slot)
			if s.runRail2Script(g, "tak001tcom", rail2StRedraw) {
				return
			}
		}
		s.rail2EnterState(g, rail2StRedraw)
	case rail2StRedraw:
		if g.previewFlag || g.upgraded {
			s.rail2SetBaseCG(g)
		}
		s.rail2EnterState(g, rail2StPlugCheck)
	case rail2StPlugCheck:
		if m := g.tab.roleMask[g.role]; m != 0 && g.upgraded && g.flags&m == m {
			s.vars[20] = int32(g.slot + g.stage*4)
			if s.runRail2Script(g, g.tab.nakPlug[g.role], rail2StRoundCheck) {
				return
			}
		}
		s.rail2EnterState(g, rail2StRoundCheck)
	case rail2StRoundCheck:
		if g.bad < 200 {
			s.rail2BuildMenu(g)
			return
		}
		s.rail2Fail(g)
	default:
		g.state = st
		s.dirty = true
	}
}

func (s *Session) rail2BuildMenu(g *railway2Game) {
	g.state = rail2StMenu
	g.layer = 0
	g.visCmds = g.visCmds[:0]
	row := s.row2Current(g)
	for ci, c := range row.cmds {
		if rail2Visible(c.req1, c.forbid, c.req2, g.flags) {
			g.visCmds = append(g.visCmds, ci)
		}
	}
	g.visRecs = g.visRecs[:0]
	// sub_41c6f0 回菜单时 b14/b1c/b20/b18 置 -1、b24=0。
	if g.selCmd >= len(g.visCmds) {
		g.selCmd = -1
	}
	g.selRec = -1
	s.dirty = true
}

func (s *Session) rail2EnterRecs(g *railway2Game) {
	if g.layer != 0 || g.selCmd < 0 || g.selCmd >= len(g.visCmds) {
		return
	}
	row := s.row2Current(g)
	ci := g.visCmds[g.selCmd]
	g.layer = 1
	g.visRecs = g.visRecs[:0]
	for ri, r := range row.cmds[ci].recs {
		// 记录可见性：req1(+0x10) 必需（1 通配），req2(+0x14) 必需（0 通配）；无 forbid 项（传 1）。
		if rail2Visible(r.req1, 1, r.req2, g.flags) {
			g.visRecs = append(g.visRecs, ri)
		}
	}
	g.selRec = -1
	s.dirty = true
}


func (s *Session) rail2CancelMenu(g *railway2Game) {
	if g.layer == 1 {
		g.layer = 0
		g.visRecs = g.visRecs[:0]
		g.selRec = -1
		s.dirty = true
		return
	}
	s.rail2Abort(g)
}

// sub_41bad0（状态 3）：层0 取消退出小游戏。
func (s *Session) rail2Abort(g *railway2Game) {
	if g == nil || g.done {
		return
	}
	g.done = true
	if s.parent != nil {
		// engine+0x19da8 != 0 的回放分支：不改 env/stage/vars[2]。
		s.rail2 = nil
		s.leaveTimedGame()
		return
	}
	s.markRailway(0xe4 + (g.stage + g.role*2)*4)
	nextStage := g.stage + 1
	if nextStage >= 2 {
		nextStage = 1
	}
	s.vars[22+g.role] = int32(nextStage)
	s.vars[2]++
	s.exitRail2To(g, g.resume, "")
}

// 状态 13 失败分支：bad>=200 退出小游戏并以 pos=0 运行 mis001/yuz012e/kyo011e。
func (s *Session) rail2Fail(g *railway2Game) {
	if g == nil || g.done {
		return
	}
	g.done = true
	name := rail2FinishScript(g.role, false)
	if g.role >= 0 && g.role <= 4 {
		s.vars[3+g.role] = 1
		s.vars[1] = 1
	}
	s.exitRail2To(g, scenario{}, name)
}

// exitRail2To 对应 sub_41b0e0(a0, script, 2, pos)：退出 mode 9，停止小游戏 BGM，
// 以新主剧本（fail）或保存的主剧本位置（abort）继续解释器。
func (s *Session) exitRail2To(g *railway2Game, resume scenario, failScript string) {
	g.inScript = false
	s.rail2 = nil
	s.options, s.routes, s.world = nil, nil, nil
	// 清理子脚本可能压入的栈帧（正常子脚本返回路径已弹净，此处兜底）。
	if len(s.stack) > g.stackBase {
		s.stack = s.stack[:g.stackBase]
	}
	s.queue(3, "")
	s.leaveTimedGame()
	if failScript != "" {
		// enter 内部 linkHeader 已按 [SCR-FILE]/[SCR-Ver2] 设置正确的首指令 pc（16/14），
		// 不可硬改回 12，否则会把头部 size 字段当成指令执行。
		if err := s.enter(failScript, false); err != nil {
			s.fail(err)
			return
		}
	} else {
		s.scenario = resume
	}
	s.step = core.StepContinue
	s.dirty = true
}

func (s *Session) tickRailway2(now time.Time) {
	g := s.rail2
	if g == nil || g.done || g.inScript {
		return
	}
	if g.last.IsZero() {
		g.last = now
	}
	dt := now.Sub(g.last)
	if dt < 0 {
		dt = 0
	}
	if dt > 100*time.Millisecond {
		dt = 100 * time.Millisecond
	}
	g.last = now
	g.acc += dt
	const frame = time.Second / 60
	for g.acc >= frame && !g.done && !g.inScript {
		g.acc -= frame
		s.rail2TickFrame(g)
	}
}

func (s *Session) rail2TickFrame(g *railway2Game) {
	if g.auto {
		s.rail2AutoStep(g)
		return
	}
	switch g.state {
	case rail2StPreview:
		g.stateTimer--
		if g.stateTimer <= 0 {
			s.rail2EnterState(g, rail2StTcom)
		}
	case rail2StTiming:
		g.timer--
		if g.positive {
			g.good = min(200, g.good+1)
		} else {
			g.bad = min(200, g.bad+1)
		}
		s.dirty = true
		if g.timer <= 0 {
			s.rail2FinishTiming(g)
		}
	case rail2StEffect:
		g.stateTimer--
		if g.stateTimer <= 0 {
			s.rail2EnterState(g, rail2StLevelUp)
		}
	}
}

// rail2FinishTiming（sub_41bfa0 归零段）：升级阈值不判 positive，SE 与 299/300 效果精灵判 positive。
func (s *Session) rail2FinishTiming(g *railway2Game) {
	newSlot, up := rail2Evaluate(g.slot, g.good, g.flags)
	if up {
		g.slot = newSlot // 上限 3，原版没有 slot>=4 直接结束
	}
	g.upgraded = up
	se := "badup.wav"
	if g.positive {
		if up {
			se = "lvup.wav"
		} else {
			se = "goodup.wav"
		}
	}
	s.queue(1, se)
	s.rail2EnterState(g, rail2StEffect)
}

// gameSkip（continueGame）自动通过：仍走原版状态与脚本链，不直接跳结局。
func (s *Session) rail2AutoStep(g *railway2Game) {
	switch g.state {
	case rail2StMenu:
		if g.layer == 0 {
			if len(g.visCmds) == 0 {
				s.rail2Abort(g)
				return
			}
			g.selCmd = 0
			s.rail2EnterRecs(g)
		} else if len(g.visRecs) > 0 {
			g.selRec = 0
			s.rail2ConfirmRec(g)
		} else {
			s.rail2CancelMenu(g)
		}
	case rail2StPreview:
		s.rail2EnterState(g, rail2StTcom)
	case rail2StTiming:
		g.timer = 0
		g.good = min(200, g.good+60)
		s.rail2FinishTiming(g)
	case rail2StEffect:
		s.rail2EnterState(g, rail2StLevelUp)
	}
}

func (s *Session) rail2ConfirmRec(g *railway2Game) {
	if g.layer != 1 || g.selCmd < 0 || g.selCmd >= len(g.visCmds) || g.selRec < 0 || g.selRec >= len(g.visRecs) {
		return
	}
	row := s.row2Current(g)
	ci := g.visCmds[g.selCmd]
	ri := g.visRecs[g.selRec]
	rec := row.cmds[ci].recs[ri]
	// sub_41af90 用 b50/b60 的原表下标 (ci, ri) 比较，不是视觉下标。
	g.repeat = rail2RepeatIndex(ci == g.lastCI && ri == g.lastRI, g.repeat)
	g.lastCI, g.lastRI = ci, ri
	g.flags = rail2ApplyRecordFlags(g.flags, rec.id, rec.req1)
	g.curRec = rec
	g.upgraded = false
	g.layer = 0
	g.visRecs = g.visRecs[:0]

	// 状态 4（41bc30）：原始 times[b30] 无难度缩放。
	t := rec.times[g.repeat]
	g.positive = t >= 0
	if t < 0 {
		t = -t
	}
	g.timer = t
	if g.timer < 1 {
		g.timer = 1
	}
	g.timerMax = g.timer
	// sub_419100：cover 非空直接用 cover 且 b44=rec.special；否则 res[textIdx*8+variant] 且 b44=0。
	variant := rail2TextIndex(g.slot, g.flags)
	if rec.cover != "" {
		g.cgName = rec.cover
		g.previewFlag = rec.special != 0
	} else {
		idx := rec.textIdx*8 + variant
		if rec.textIdx < 0 || rec.textIdx >= 6 || idx < 0 || idx >= len(row.res) {
			g.cgName = row.res[variant]
		} else {
			g.cgName = row.res[idx]
		}
		g.previewFlag = false
	}
	if b, err := s.resource(g.cgName, "cg_"); err == nil {
		g.cg = keyedPicture(b, false)
	} else {
		g.cg = nil
	}
	if g.previewFlag {
		s.rail2EnterState(g, rail2StPreview)
	} else {
		s.rail2EnterState(g, rail2StTcom)
	}
}

// ---- 原版规则纯函数 ----

// rail2Visible 对应 sub_4194c0（命令）与 sub_4199f0（记录）的显示判定：
// req1 为必需掩码（1 通配）；forbid 为禁止掩码（1 通配，全中隐藏；记录无禁止项时传 1）；
// req2 为第二组必需掩码（0 通配）。
func rail2Visible(req1, forbid, req2 int, flags uint32) bool {
	if req1 != 1 && flags&uint32(req1) != uint32(req1) {
		return false
	}
	if forbid != 1 && flags&uint32(forbid) == uint32(forbid) {
		return false
	}
	if req2 != 0 && flags&uint32(req2) != uint32(req2) {
		return false
	}
	return true
}

// sub_41aec0：id 0xe8/0xe9 按 rec+0x10(req1) 改写 b10；e9/0x100 清的是 0x104 两位。
func rail2ApplyRecordFlags(flags uint32, id, req1 int) uint32 {
	if id == 0xe8 {
		switch req1 {
		case 0x20:
			return flags&^0x20 | 2
		case 0x80:
			return flags&^0x82 | 8
		}
	}
	if id == 0xe9 {
		switch req1 {
		case 0x40:
			return flags&^0x40 | 4
		case 0x100:
			return flags&^0x104 | 0x10
		}
	}
	return flags
}

// 41bfa0：归零时按 b0c 与 b34 阈值判定升级（机器码未检查 b40）。
func rail2Evaluate(slot, good int, flags uint32) (int, bool) {
	switch slot {
	case 0:
		if good > 49 {
			return 1, true
		}
	case 1:
		if good > 99 && flags&6 == 6 {
			return 2, true
		}
	case 2:
		if good > 149 && (flags&6 == 6 || flags&0x18 != 0) {
			return 3, true
		}
	}
	return slot, false
}

func rail2TextIndex(slot int, flags uint32) int {
	if slot >= 2 {
		if flags&0x18 == 0x18 {
			return 7
		}
		if flags&8 != 0 {
			return 5
		}
		if flags&0x10 != 0 {
			return 6
		}
		return 4
	}
	if flags&6 == 6 {
		return 3
	}
	if flags&2 != 0 {
		return 1
	}
	if flags&4 != 0 {
		return 2
	}
	return 0
}

// 41c6f0：失败时 yuz/kyo 走专属失败脚本，其他走 mis001。
func rail2FinishScript(role int, success bool) string {
	if success {
		return ""
	}
	switch role {
	case 6:
		return "kyo011e"
	case 5:
		return "yuz012e"
	default:
		return "mis001"
	}
}

func rail2RepeatIndex(same bool, cur int) int {
	if !same {
		return 0
	}
	if cur < 5 {
		return cur + 1
	}
	return 5
}

func rail2Crop(im *format.Image, x, y, w, h int) *format.Image {
	if im == nil || im.Width <= 0 || im.Height <= 0 {
		return nil
	}
	if x < 0 || y < 0 || x >= im.Width || y >= im.Height {
		return nil
	}
	if x+w > im.Width {
		w = im.Width - x
	}
	if y+h > im.Height {
		h = im.Height - y
	}
	if w <= 0 || h <= 0 || len(im.Pix) < im.Width*im.Height*4 {
		return nil
	}
	out := &format.Image{Width: w, Height: h, Pix: make([]byte, w*h*4)}
	for j := 0; j < h; j++ {
		copy(out.Pix[j*w*4:(j+1)*w*4], im.Pix[((y+j)*im.Width+x)*4:((y+j)*im.Width+x+w)*4])
	}
	return out
}

func rail2ClipLeft(im *format.Image, w int) *format.Image {
	if im == nil || w <= 0 {
		return nil
	}
	return rail2Crop(im, 0, 0, min(w, im.Width), im.Height)
}

// rail2Strip 从图集裁出菜单条并把 24 位绿底抠成透明，避免绿块盖住立绘背景。
func rail2Strip(sheet *format.Image, r mapSprite, x, y int) *format.Image {
	if r.w <= 0 || r.h <= 0 {
		return nil
	}
	im := cut(sheet, r.x, r.y, r.w, r.h, x, y)
	if im == nil {
		return nil
	}
	for p := im.Pix; len(p) >= 4; p = p[4:] {
		if p[1] > 235 && p[0] < 30 && p[2] < 30 {
			p[3] = 0
		}
	}
	return im
}

// ---- 菜单几何与输入（Flutter pointer：move=0 press=1 release=2 tap=3 rightClick=4 cancelMapSelect=5 drag=6）----

// 原版 sub_4194c0（0x4194ff/0x419507 初值、0x4197aa/0x4197ad 步进）与 sub_4199f0 完全一致：
// 第 i 个可见项（只数可见项）左上角 = (0x7d + 0xa*i, 0x18 + 0x1b*i)，尺寸 = 底框 RECT(290,464,580,489) 的 290×25。
const (
	rail2MenuLeft = 0x7d // 125
	rail2MenuTop  = 0x18 // 24
	rail2ColW     = 0xa  // 10：每项向右偏移
	rail2RowH     = 0x1b // 27：每项向下步进
	rail2BoxW     = 290
	rail2BoxH     = 25
)

func rail2ItemBox(i int) (x, y, w, h int) {
	return rail2MenuLeft + i*rail2ColW, rail2MenuTop + i*rail2RowH, rail2BoxW, rail2BoxH
}

func rail2HitList(n, x, y int) int {
	for i := 0; i < n; i++ {
		bx, by, bw, bh := rail2ItemBox(i)
		if x >= bx && x < bx+bw && y >= by && y < by+bh {
			return i
		}
	}
	return -1
}

func (g *railway2Game) listLen() int {
	if g.layer == 1 {
		return len(g.visRecs)
	}
	return len(g.visCmds)
}

func (g *railway2Game) hoverIndex(idx int) {
	n := g.listLen()
	if idx < 0 || idx >= n {
		return
	}
	if g.layer == 0 {
		g.selCmd = idx
	} else {
		g.selRec = idx
	}
}

func (s *Session) rail2ConfirmAt(g *railway2Game, idx int) {
	if idx < 0 || idx >= g.listLen() {
		return
	}
	g.hoverIndex(idx)
	if g.layer == 0 {
		s.rail2EnterRecs(g)
	} else {
		s.rail2ConfirmRec(g)
	}
	s.dirty = true
}

func (s *Session) railway2Pointer(op uint32, x, y int32) bool {
	g := s.rail2
	if g == nil || g.done || g.inScript {
		return false
	}
	xi, yi := int(x), int(y)
	switch op {
	case 0, 6: // move / drag：只 hover 更新选中与预览，不确认
		if !g.auto {
			g.hoverIndex(rail2HitList(g.listLen(), xi, yi))
			s.dirty = true
		}
		return true
	case 1: // press：记录按下位置并 hover，等待 release 配对确认一次
		g.pendingPress = true
		g.pressIndex = rail2HitList(g.listLen(), xi, yi)
		g.hoverIndex(g.pressIndex)
		s.dirty = true
		return true
	case 2: // release：仅当本次按过且松开仍在同一项时确认一次
		pressed, idx := g.pendingPress, g.pressIndex
		g.pendingPress = false
		g.pressIndex = -1
		hit := rail2HitList(g.listLen(), xi, yi)
		if pressed && idx >= 0 && idx == hit {
			s.rail2ConfirmAt(g, hit)
		}
		return true
	case 3: // tap：普通点击直接确认（原版 sub_41b390 鼠标确认分支）
		g.pendingPress = false
		g.pressIndex = -1
		if g.state == rail2StTiming || g.state == rail2StPreview || g.state == rail2StEffect {
			// 计时中点击不当作菜单确认；效果/预览态点击跳过等待。
			if g.state != rail2StTiming {
				s.rail2SkipTransient(g)
			}
			return true
		}
		s.rail2ConfirmAt(g, rail2HitList(g.listLen(), xi, yi))
		return true
	case 4, 5: // rightClick / cancelMapSelect：取消（层1->层0，层0->退出），不再确认
		g.pendingPress = false
		s.rail2CancelMenu(g)
		return true
	case 7: // 系统取消手势：等同松开取消，不确认
		g.pendingPress = false
		g.pressIndex = -1
		return true
	}
	return true
}

func (s *Session) rail2SkipTransient(g *railway2Game) {
	switch g.state {
	case rail2StPreview:
		s.rail2EnterState(g, rail2StTcom)
	case rail2StEffect:
		s.rail2EnterState(g, rail2StLevelUp)
	}
}

func (s *Session) railway2Key(code uint32) bool {
	g := s.rail2
	if g == nil || g.done || g.inScript {
		return false
	}
	if g.auto {
		return code == 27 || code == 13 || code == 32 || (code >= 37 && code <= 40)
	}
	switch code {
	case 27:
		s.rail2CancelMenu(g)
		return true
	case 37, 38:
		s.rail2Move(g, -1)
		return true
	case 39, 40:
		s.rail2Move(g, 1)
		return true
	case 13, 32:
		if g.state == rail2StPreview || g.state == rail2StEffect {
			s.rail2SkipTransient(g)
		} else if g.layer == 0 {
			s.rail2ConfirmAt(g, max(0, g.selCmd))
		} else if g.selRec >= 0 {
			s.rail2ConfirmAt(g, g.selRec)
		}
		return true
	}
	return false
}

func (s *Session) rail2Move(g *railway2Game, d int) {
	n := g.listLen()
	if n == 0 {
		return
	}
	if g.layer == 0 {
		g.selCmd = (max(0, g.selCmd) + d + n) % n
	} else {
		g.selRec = (max(0, g.selRec) + d + n) % n
	}
	s.dirty = true
}

func (s *Session) drawRailway2(now time.Time) {
	g := s.rail2
	if g == nil || g.done || g.inScript || s.frame == nil {
		return
	}
	// 原版 mode 9 画面：清底后铺当前场景 CG（槽 2，sub_418f00），菜单叠加在 CG 之上。
	// 不能铺整张 vram02（那是含「覆盖存档确认框」「痴漢コマンド」标题等的精灵图集），
	// 也不能铺 molestbg（属于 0x41e0f0 回想角色选择窗口）。
	s.frame.Clear(0xff000000)
	if g.cg != nil {
		s.stamp(g.cg, 0, 0, 256)
	}
	if g.state == rail2StMenu {
		// 原版 sub_4194c0 / sub_4199f0：第 i 个可见项在 (x_i, y_i) 先画底框精灵 0x11b+i
		// （选中项用第 1 帧 RECT），再在同坐标叠文字条精灵 cmd.obj / rec.id，不自绘色块。
		drawItem := func(i, labelID int, selected bool) {
			x, y, _, _ := rail2ItemBox(i)
			barKey := 0x11b + i
			barRect := g.tab.bars[barKey]
			if selected {
				if hr, ok := g.tab.barsHover[barKey]; ok {
					barRect = hr
				}
			}
			if bar := cut(g.sheet, barRect.x, barRect.y, barRect.w, barRect.h, x, y); bar != nil {
				s.stamp(bar, x, y, 256)
			}
			if im := cut(g.sheet, g.tab.rects[labelID].x, g.tab.rects[labelID].y, g.tab.rects[labelID].w, g.tab.rects[labelID].h, x, y); im != nil {
				s.stamp(im, x, y, 256)
			}
		}
		row := s.row2Current(g)
		if g.layer == 0 {
			for i, ci := range g.visCmds {
				if ci < 0 || ci >= len(row.cmds) {
					continue
				}
				drawItem(i, row.cmds[ci].id, i == g.selCmd)
			}
		} else {
			var cmd railway2Command
			if g.selCmd >= 0 && g.selCmd < len(g.visCmds) {
				ci := g.visCmds[g.selCmd]
				if ci >= 0 && ci < len(row.cmds) {
					cmd = row.cmds[ci]
				}
			}
			for i, ri := range g.visRecs {
				if ri < 0 || ri >= len(cmd.recs) {
					continue
				}
				drawItem(i, cmd.recs[ri].id, i == g.selRec)
			}
		}
		return
	}
	if g.state == rail2StTiming {
		// good/bad 双条用原图集裁片作底与填充（不画自造文字占位）。
		if g.bg != nil {
			if bar := rail2Crop(g.bg, 0, 0, 300, 12); bar != nil {
				s.stamp(bar, 60, 424, 256)
				w := g.good * bar.Width / 200
				if w > 0 {
					s.stamp(rail2ClipLeft(bar, w), 60, 424, 256)
				}
				w2 := g.bad * bar.Width / 200
				if w2 > 0 {
					s.stamp(rail2ClipLeft(bar, w2), 60, 444, 256)
				}
				if g.timerMax > 0 {
					wt := max(0, g.timer) * bar.Width / g.timerMax
					if wt > 0 {
						s.stamp(rail2ClipLeft(bar, wt), 60, 464, 256)
					}
				}
			}
		}
	}
}
