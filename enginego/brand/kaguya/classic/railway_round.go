package classic

import (
	"strconv"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// leaveTrainResponseScript 在响应脚本未以 0x27 结束而自然读完字节时兜底返回回合结算。
func (s *Session) leaveTrainResponseScript() bool {
	if s.train != nil && s.train.response && len(s.stack) == 0 {
		return s.afterTrainRound() == nil
	}
	return false
}

// 0x54 小游戏状态。字段对应伪C struct_121：
// 0xfec=flags、0x1044=tools、0x1010=hits、0x1008=special、
// 0x100c=剩余回合(Go 用 round 已完成数表示)、0xff0=score、0xff4=risk。
// 菜单/选区是交互态，三轨计时只在 start 非零时推进；response 是结算前剧本。
type trainRound struct {
	who, stage, cmd, zone, round, score, risk, lane, index, hits, special int
	// momentumScore/momentumRisk 对应原版 field_0xff8 / field_0xffc（回合内连动累计，
	// 回合开始由 sub_41b400 读取分档后清零）。原版在 speed 分档参与判定，默认每帧步进恒为 1。
	momentumScore, momentumRisk int
	flags, tools                uint32
	scene                                                                       int
	sheet                                                                       *format.Image
	board, cursor                                                               *format.Image
	icons                                                                       [9]*format.Image
	bars                                                                        [2]*format.Image
	track                                                                       [][3]int
	start                                                                       time.Time
	response, picking, roundDone                                                bool
	// tier 对应原版 +0x1014 轨道速度档（sub_41b3d0 初值 3，sub_41b400 每次上轨前重算）。
	// 放在结构末尾以保持 s1mem.py 等只读内存诊断脚本依赖的既有字段偏移不变。
	tier int
}

func (s *Session) trainRunning() bool { return s.train != nil && !s.train.start.IsZero() }

func (s *Session) beginTrain() error {
	who, stage := int(s.vars[11]), int(s.vars[10])
	if who < 0 || who >= 6 || stage < 0 || stage >= 3 {
		return bad
	}
	// sub_41cae0 末尾 sub_417dd0 取 sceneSets[who][stage][1] 作为初始立绘（sub_417d50 行偏移 +4）。
	// sub_41b3d0 初始化：+0x1014(tier)=3，+0x1018/+0x1010/+0xff0/+0xff4/+0xff8/+0xffc 均清零。
	g := &trainRound{who: who, stage: stage, cmd: -1, flags: 1, scene: 1, tier: 3, sheet: s.art("vram01")}
	// 属性页的「ミニゲームをスキップ」：直接按普通成功结果进入结果脚本。
	if s.effectOptions.continueGame {
		s.train = g
		_, err := s.finishFirstRail(true)
		return err
	}
	if g.sheet == nil {
		return bad
	}
	g.board = s.mapPart(g.sheet, 71, 0, 0, 0)
	g.cursor = s.mapPart(g.sheet, 75, 0, 0, 0)
	for i := range g.icons {
		g.icons[i] = s.mapPart(g.sheet, 76, i, 0, 0)
	}
	for i := range g.bars {
		g.bars[i] = s.mapPart(g.sheet, 69+i, 0, 0, 0)
	}
	s.train = g
	return s.trainMenu()
}

// 0x4196e0 菜单五项启用条件：
// 0=常开；1=field_0x1008(special)>0；2..4=tools 对应位已取得且 restrictions 未禁止。
func (g *trainRound) commandEnabled(q *firstRail, j int) bool {
	if j == 0 {
		return true
	}
	if j == 1 {
		return g.special > 0
	}
	if j < 2 || j > 4 || q == nil {
		return false
	}
	bit := uint32(0x80000000) >> uint(j-2)
	return g.tools&bit != 0 && q.restrictions[g.who][g.stage]&bit == 0
}

func (s *Session) trainMenu() error {
	g := s.train
	q := s.book.story.first
	// 原版回菜单状态（0x41d330/0x41d490）复位选中命令与 zone（fd8=-1、fe4=0），
	// 但不重新调用 sub_41b150 改背景，保留上一次动作留下的衣装/动作场景。
	g.cmd, g.zone = -1, 0
	var layers [16]layer
	name := q.scenes[g.who][g.stage]
	if g.scene >= 0 && g.scene < len(q.sceneSets[g.who][g.stage]) && q.sceneSets[g.who][g.stage][g.scene] != "" {
		name = q.sceneSets[g.who][g.stage][g.scene]
	}
	layers[0] = layer{group: "cg_", name: name}
	s.replaceLayers(layers)
	s.options, s.routes = nil, nil
	s.world = &storyMap{sheet: g.sheet}
	g.response, g.picking, g.start = false, false, time.Time{}
	for j := range 5 {
		if !g.commandEnabled(q, j) {
			continue
		}
		x, y := 125+10*j, 24+27*j
		im := s.mapPart(g.sheet, 73, j, x, y)
		if im == nil {
			continue
		}
		s.addMapButton(storyButton{normal: im, over: s.mapPart(g.sheet, 73, 5+j, x, y), who: j}, "command"+strconv.Itoa(j))
	}
	if len(s.options) == 0 {
		return bad
	}
	digit := max(0, min(9, 6-g.round))
	s.world.decor = append(s.world.decor, s.mapPart(g.sheet, 68, digit, 583, 19))
	s.focus, s.down, s.step, s.dirty = "", false, core.StepAwaitChoice, true
	return nil
}

// 0x41b150 场景索引：flags 的 bit2/4 决定衣装层 level(0..3)，zone 决定左右动作 side(1/2)；
// 0x6a 为 level*3+side（原版 v7+v5*3，v7 是 zone 的 1/2 而不是 stage），
// 0x6c 为 level*3，0x6d=索引12、0x6e=索引13；菜单命令 0x6b 不改场景。
// cmd 显式传入，避免 trainMenu 在 cmd 复位后误改场景。
func (s *Session) trainScene(cmd int) {
	g := s.train
	if g == nil {
		return
	}
	level := 0
	switch {
	case g.flags&6 == 6:
		level = 3
	case g.flags&4 != 0:
		level = 2
	case g.flags&2 != 0:
		level = 1
	}
	idx := g.scene
	switch cmd {
	case 0:
		side := 1
		if g.zone == 1 {
			side = 2
		}
		idx = level*3 + side
	case 2:
		idx = level * 3
	case 3:
		idx = 12
	case 4:
		idx = 13
	default:
		return
	}
	if idx < 0 || idx >= 15 {
		idx = 0
	}
	g.scene = idx
}

func (s *Session) chooseTrain(b storyButton) (core.Step, error) {
	g := s.train
	if g == nil {
		return s.step, nil
	}
	if g.picking {
		g.zone = max(0, min(1, b.who))
		g.picking = false
		if g.cmd == 2 {
			// 0x41b060/0x41d020：0x6c 记录 zone 位并立即重置菜单（0x41d330），不进入三轨。
			g.flags |= uint32(2) << uint(g.zone)
			g.tools &^= uint32(0x80000000)
			s.options, s.world = nil, nil
			s.trainScene(2)
			if err := s.trainMenu(); err != nil {
				return s.fail(err)
			}
			return s.step, nil
		}
		s.trainScene(g.cmd)
		if err := s.startTrainTrack(); err != nil {
			return s.fail(err)
		}
		return s.step, nil
	}
	g.cmd = b.who
	if g.cmd == 1 {
		// 原版状态 9/10（sub_41d370/sub_41d3d0）：0x6b 启动特殊脚本，
		// 脚本返回（0x27）后由 sub_41d3d0 结算 score += special*5、special=0，再进回合结算。
		// 脚本内不能提前清零 special，否则脚本演出与结算读到的值不一致。
		keep := g.special
		q := s.book.story.first
		idx := g.stage + keep*3
		file := ""
		if idx >= 0 && idx < len(q.specials[g.who]) {
			file = q.specials[g.who][idx]
		}
		if file != "" && s.arcs["scr"] != nil && s.arcs["scr"].Has(file+".scr") {
			if err := s.playTrainResponse(file); err != nil {
				return s.fail(err)
			}
			return s.step, nil
		}
		if err := s.afterTrainRound(); err != nil {
			return s.fail(err)
		}
		return s.step, nil
	}
	if g.cmd == 0 || g.cmd == 2 {
		s.pickTrainZone()
		return s.step, nil
	}
	s.options, s.world = nil, nil
	s.trainScene(g.cmd)
	if err := s.startTrainTrack(); err != nil {
		return s.fail(err)
	}
	return s.step, nil
}

// 0x41c2b0 选择 patterns 列。zone bit1 与 flags bit2、zone bit2 与 flags bit4 配对；
// 0x6d/0x6e 固定第 4/5 列。
func (g *trainRound) column() int {
	if g.cmd >= 3 {
		return g.cmd + 1
	}
	col := max(0, min(1, g.zone)) * 2
	bit := uint32(2) << uint(max(0, min(1, g.zone)))
	if g.flags&bit != 0 {
		col++
	}
	return col
}

func (s *Session) startTrainTrack() error {
	g := s.train
	q := s.book.story.first
	row := 2 + g.round
	if row < 0 {
		row = 0
	}
	if row > 8 {
		row = 8
	}
	col := max(0, min(5, g.column()))
	pat := q.patterns[g.who][row][col]
	if pat < 0 || pat >= len(q.tracks) {
		return bad
	}
	// sub_41b400 上轨速度档结算（在清零 +0xff8 之前读取连动累计 momentumScore）：
	// 原版 +0x100c 为剩余回合初值 6（对应 6-g.round）；flags 位 2/4 经 vtable+0x50 返回。
	// 注意机器码分支：remaining>3 时 flags&6==6 落到 tier=2，仅 flags&2 或 flags&4 单置才是 tier=3。
	rem := 6 - g.round
	if rem > 3 {
		if g.flags&6 == 6 {
			g.tier = 2
		} else if g.flags&2 != 0 || g.flags&4 != 0 {
			g.tier = 3
		} else if g.momentumScore > 30 {
			g.tier = 2
		}
		if g.cmd == 3 || g.cmd == 4 {
			g.tier = 1
		}
	} else {
		if g.flags&6 == 6 {
			g.tier = 1
		} else if g.flags&2 != 0 || g.flags&4 != 0 {
			g.tier = 2
		} else if g.momentumScore > 30 {
			g.tier = 1
		}
		if g.cmd == 3 || g.cmd == 4 {
			g.tier = 0
		}
	}
	g.momentumScore = 0
	g.track = q.tracks[pat]
	g.index, g.lane = 0, 0
	g.response, g.picking, g.start = false, false, time.Now()
	s.startTimedGame(g.start)
	return nil
}

// raw 轨迹值 -> 实际 marker 类型。依据 0x41c330：
// 5: restriction 0x10000000 已设则降为1；6: 未设0x80000000且 flags&6!=6 且 hits>=3；
// 7/8: 需 flags&4 且对应 restriction 位未设，否则降为4。
func (g *trainRound) marker(raw int, mask uint32) int {
	switch raw {
	case 5:
		if mask&0x10000000 != 0 {
			return 1
		}
		return 5
	case 6:
		if mask&0x80000000 != 0 || g.flags&6 == 6 || g.hits < 3 {
			return 4
		}
		return 6
	case 7:
		if mask&0x40000000 != 0 || g.flags&4 == 0 {
			return 4
		}
		return 7
	case 8:
		if mask&0x20000000 != 0 || g.flags&4 == 0 {
			return 4
		}
		return 8
	}
	return raw
}

// 原程序每帧推进 1（60Hz 下 60 单位/秒），32 单位为一格。用单调时钟追赶漏帧。
func (g *trainRound) progress(now time.Time) int {
	if g.start.IsZero() {
		return 0
	}
	d := now.Sub(g.start)
	if d <= 0 {
		return 0
	}
	return int(int64(d) * 60 / int64(time.Second))
}

// 0x41c500：zone1(Go 下标0) 与 flags&4 配对，zone2(Go 下标1) 与 flags&2 配对。
// 原版 field_0x100c 初值 6，每次非终局结算（sub_41d490）后减 1，下一次结算才检查 <=0：
// 第 6 次结算把 1 减到 0 仍回菜单（菜单显示 0、pattern 行 8-0=8），第 7 次结算才判失败。
func (g *trainRound) exhausted() bool { return g.round >= 7 }

func (g *trainRound) matched() int {
	if max(0, min(1, g.zone)) == 0 {
		if g.flags&4 != 0 {
			return 1
		}
		return 0
	}
	if g.flags&2 != 0 {
		return 1
	}
	return 0
}

func trainCap(v int) int { return max(0, min(350, v)) }

// applyMarker 还原 0x41c500（跳表 0x41c784）单次碰撞结算：
//   - flags&2 与 flags&4 的置位数 fc 与 zone 匹配 match 相加（不是 2*match）；
//   - marker 1 / 2,4 / 3 分别加 (1/2/3 + fc + match) * mult，同时累加连动计数 ff8；
//   - marker 5 加 special（0x1008，上限 10）；
//   - marker 6/7/8 加 (1+fc+match)*mult 得分，并分别授予 tools 位
//     0x80000000(0x6c) / 0x40000000(0x6d) / 0x20000000(0x6e)（sub_41c6f8/41c720/41c744），
//     这三项绝不是风险惩罚！此前 Go 把 6/7/8 当风险且不置 tools，导致命令 2..4 永久不可用。
//   - marker 9 才是风险：(10+fc+match)*mult，累加 ffc；score/risk 上限均为 350。
func (g *trainRound) applyMarker(v int) {
	if v <= 0 {
		return
	}
	g.hits++
	mult := 2
	if g.cmd == 3 {
		mult = 3
	} else if g.cmd == 4 {
		mult = 4
	}
	fc := 0
	if g.flags&2 != 0 {
		fc++
	}
	if g.flags&4 != 0 {
		fc++
	}
	match := g.matched()
	switch v {
	case 1:
		g.score = trainCap(g.score + (1+fc+match)*mult)
		g.momentumScore = trainCap(g.momentumScore + 1)
	case 2, 4:
		g.score = trainCap(g.score + (2+fc+match)*mult)
		g.momentumScore = trainCap(g.momentumScore + 1)
	case 3:
		g.score = trainCap(g.score + (3+fc+match)*mult)
		g.momentumScore = trainCap(g.momentumScore + 1)
	case 5:
		g.special = min(10, g.special+1)
	case 6:
		g.score = trainCap(g.score + (1+fc+match)*mult)
		g.tools |= 0x80000000
	case 7:
		g.score = trainCap(g.score + (1+fc+match)*mult)
		g.tools |= 0x40000000
	case 8:
		g.score = trainCap(g.score + (1+fc+match)*mult)
		g.tools |= 0x20000000
	case 9:
		g.risk = trainCap(g.risk + (10+fc+match)*mult)
		g.momentumRisk = trainCap(g.momentumRisk + 1)
	}
}

func (g *trainRound) advance(now time.Time, mask uint32) bool {
	// 每个 32px 格只结算一次，掉帧时按格追赶，绘制和触控不会重复计分。
	target := min(len(g.track), g.progress(now)/32)
	lane := max(0, min(2, g.lane))
	for g.index < target && g.score < 350 && g.risk < 350 {
		raw := g.track[g.index][lane]
		g.index++
		g.applyMarker(g.marker(raw, mask))
	}
	if g.score >= 350 || g.risk >= 350 {
		return true
	}
	return g.index >= len(g.track)
}

// trainPart 对应 sub_41b2e0 的 hits 分档。原版汇编在 hits=23..26 区间
// 没有给 part 赋 4（局部变量保持 0），>=27 才进 part 4；按二进制如实保留。
func trainPart(hits int) int {
	switch {
	case hits < 8:
		return 0
	case hits < 13:
		return 1
	case hits < 18:
		return 2
	case hits < 23:
		return 3
	case hits < 27:
		return 0
	default:
		return 4
	}
}

// playTrainResponse 进入电车小游戏内部的演出脚本（0x6a/0x6b/0x6d/0x6e 动作或特殊 cutin）。
// 原版此时小游戏对象仍在运行，脚本引擎由状态 9（sub_41d370）接管执行 SCR；
// 因此 Go 必须：
//  1. 清空 options/world/routes 避免旧菜单残留；
//  2. 调 leaveTimedGame() 把 s.step 从 StepWait/StepAwaitChoice 切回 StepContinue 并清 next，
//     否则 Run 主循环（要求 s.step == StepContinue）永远不会执行刚 enter 的脚本，
//     而 Choose 又因 options 为空报 invalid choice —— 这正是 command1 卡死根因；
//  3. 置 g.response=true，脚本末尾 0x27 据此调 afterTrainRound 回到小游戏状态 10/13。
func (s *Session) playTrainResponse(file string) error {
	g := s.train
	if g == nil {
		return nil
	}
	s.options, s.routes, s.world = nil, nil, nil
	g.picking = false
	g.roundDone = false
	g.response = false
	g.start = time.Time{}
	s.leaveTimedGame()
	if err := s.enter(file, false); err != nil {
		return err
	}
	g.response = true
	return nil
}

func (s *Session) tickTrain(now time.Time) {
	g := s.train
	if g == nil || g.start.IsZero() {
		return
	}
	q := s.book.story.first
	s.next, s.dirty = now.Add(time.Second/60), true
	if !g.advance(now, q.restrictions[g.who][g.stage]) {
		return
	}
	g.start = time.Time{}
	part := trainPart(g.hits)
	col := max(0, min(5, g.column()))
	file := q.actions[g.who][g.stage][part][col]
	if file != "" && s.arcs["scr"] != nil && s.arcs["scr"].Has(file+".scr") {
		if err := s.playTrainResponse(file); err != nil {
			s.fail(err)
		}
		return
	}
	s.leaveTimedGame()
	if err := s.afterTrainRound(); err != nil {
		s.fail(err)
	}
}

// 回合结算 (0x41d490)。胜负/回合耗尽进入结果脚本，否则清工具、回合+1、回菜单。
// roundDone 保证响应剧本 0x27 与 tick/menu 路径不会重复推进同一回合。
func (s *Session) afterTrainRound() error {
	g := s.train
	if g == nil || g.roundDone {
		return nil
	}
	g.roundDone = true
	g.response = false
	g.start = time.Time{}
	s.next = time.Time{}
	s.dirty = true
	// 原版状态 10（sub_41d3d0）：0x6b 特殊脚本播完后才结算 score += special*5 并清 special。
	if g.cmd == 1 {
		g.score = trainCap(g.score + g.special*5)
		g.special = 0
	}
	g.round++
	if g.score >= 350 || g.risk >= 350 || g.exhausted() {
		_, err := s.finishFirstRail(g.score >= 350)
		return err
	}
	if g.cmd >= 2 && g.cmd <= 4 {
		g.tools &^= uint32(0x80000000) >> uint(g.cmd-2)
	}
	return s.trainMenu()
}

func (s *Session) drawTrain(now time.Time) {
	g := s.train
	if g == nil {
		return
	}
	const x, y = 93, 330
	s.stamp(g.board, x, y, 256)
	offset := g.progress(now)
	mask := s.book.story.first.restrictions[g.who][g.stage]
	for i := offset / 32; i < min(len(g.track), offset/32+7); i++ {
		for lane, v := range g.track[i] {
			k := g.marker(v, mask)
			if k > 0 && k <= len(g.icons) {
				s.stamp(g.icons[k-1], x+77+32*i-offset, y+77-31*lane, 256)
			}
		}
	}
	s.stamp(g.cursor, x+77, y+77-31*max(0, min(2, g.lane)), 256)
	for j, n := range [...]int{g.score, g.risk} {
		// 进度条来自 VRAM 的裁片，逐行取前缀，避免每帧复制整张图集。
		im := g.bars[j]
		if im == nil || n <= 0 {
			continue
		}
		width := min(n, im.Width)
		if width <= 0 {
			continue
		}
		row := format.Image{Width: width, Height: 1}
		for k := range im.Height {
			row.Pix = im.Pix[k*im.Width*4 : (k*im.Width+width)*4]
			s.stamp(&row, x+52, 277+23*j+k, 256)
		}
	}
}

// 0x499ba0 指向启动时才初始化的 RECT，磁盘的 .bss 没有坐标。
// sub_417310 到 sub_417910 共初始化十五对，末两位角色会复用同一对。
var trainZones = [...][8]int{
	{194, 154, 396, 315, 56, 317, 258, 478}, {183, 166, 343, 346, 383, 98, 639, 394}, {255, 96, 463, 260, 282, 310, 522, 480},
	{148, 170, 342, 340, 0, 345, 148, 482}, {247, 150, 421, 320, 34, 285, 244, 481}, {293, 65, 426, 267, 427, 249, 637, 477},
	{203, 219, 397, 389, 410, 344, 558, 481}, {298, 160, 514, 344, 14, 310, 296, 480}, {354, 171, 515, 318, 33, 126, 301, 389},
	{245, 105, 465, 353, 24, 274, 244, 480}, {135, 209, 382, 423, 386, 316, 636, 482}, {190, 120, 480, 328, 35, 332, 238, 480},
	{265, 222, 513, 422, 72, 282, 262, 448}, {214, 114, 344, 264, 369, 220, 633, 478}, {187, 163, 367, 385, 10, 292, 183, 481},
}

func (s *Session) pickTrainZone() {
	g := s.train
	g.picking = true
	g.response = false
	g.start = time.Time{}
	idx := g.who*3 + g.stage
	if g.who == 4 {
		idx = min(idx, 13)
	} else if g.who == 5 {
		idx = 14
	}
	z := trainZones[idx]
	s.world = &storyMap{sheet: g.sheet}
	s.options = nil
	for i := range 2 {
		p := z[4*i:]
		x, y, w, h := p[0], p[1], p[2]-p[0], min(480, p[3])-p[1]
		b := storyButton{item: button("choice:"+strconv.Itoa(i), "", x, y, w, h), who: i}
		b.over = s.mapPart(g.sheet, 74, i, x+w/2-43, y+h/2-34)
		s.world.buttons = append(s.world.buttons, b)
		s.options = append(s.options, core.Choice{Name: "zone" + strconv.Itoa(i), Value: int32(i)})
	}
	s.focus, s.down, s.dirty = "", false, true
}

// 取消走 op4/7；Zone 选择时回菜单，其余结束本局并进入失败结果。
// 三轨触摸/拖动按 y 映射到 0..2 轨，同帧重复手势幂等。
func (s *Session) trainPointer(op uint32, y int32) (core.Step, error) {
	g := s.train
	if g == nil {
		return s.step, nil
	}
	if op == 4 || op == 7 {
		if g.picking {
			g.picking = false
			if err := s.trainMenu(); err != nil {
				return s.fail(err)
			}
			return s.step, nil
		}
		if g.response {
			return s.step, nil
		}
		return s.finishFirstRail(false)
	}
	if op == 1 || op == 3 || op == 6 {
		g.lane = max(0, min(2, (432-int(y))/31))
	}
	return s.step, nil
}
