package classic

import (
	"strings"

	"kizuna/enginego/core"
)

// 原生 RPG 的 0x54 调用返回点保存在 contScript/contPC（payload 内 260B 脚本名 + u32 PC），
// 保存的是指令之后的 body 相对偏移。探索/城镇/战斗结束后恢复该点并消费一次性续点，
// 使 boss → 探索 → 0x27 或多战连携脚本顺序衔接，而不会重复执行 0x54 自身。
func (s *Session) saveRPGContinuation() {
	if s.rpgNative == nil || s.parent != nil {
		return
	}
	bodyPC := max(0, s.pc-12)
	s.rpgContFile, s.rpgContPC = strings.ToLower(s.file), bodyPC
	s.rpgContPending = true
	s.resume = s.pc
}

func (s *Session) persistRPGContinuationToPayload(p []byte) {
	r := s.rpgNative
	if r == nil || !s.rpgContPending || r.contScript <= 0 || r.contPC <= 0 || r.contScript+260 > len(p) || r.contPC+4 > len(p) {
		return
	}
	_ = putName(p[r.contScript:r.contScript+260], s.rpgContFile)
	le.PutUint32(p[r.contPC:], uint32(max(0, s.rpgContPC)))
}

func (s *Session) loadRPGContinuationFromPayload(p []byte) {
	r := s.rpgNative
	if r == nil || r.contScript <= 0 || r.contPC <= 0 || r.contScript+260 > len(p) || r.contPC+4 > len(p) {
		return
	}
	name := normalizeRPGScript(plain(p[r.contScript : r.contScript+260]))
	if name == ".scr" || s.arcs["scr"] == nil || !s.arcs["scr"].Has(name) {
		return
	}
	pcBody := int(int32(num(p[r.contPC:])))
	if pcBody < 0 {
		return
	}
	s.rpgContFile, s.rpgContPC, s.rpgContPending = name, pcBody, true
}

func (s *Session) resumeRPGContinuation() bool {
	if s.rpgNative == nil || s.parent != nil || !s.rpgContPending {
		return false
	}
	name, pcBody := s.rpgContFile, s.rpgContPC
	s.rpgContFile, s.rpgContPC, s.rpgContPending = "", 0, false
	if name == "" {
		return false
	}
	// 恢复脚本位置时保留活动队伍、地图和用户设置。下一条指令
	// 由常规 Run 执行，避免以新会话试跑时提前消耗事件或打开第二次战斗。
	next := s.scenario
	if name != next.file || len(next.code) == 0 {
		if s.arcs["scr"] == nil {
			return false
		}
		code, err := s.read("scr", name)
		if err != nil || len(code) < 12 {
			return false
		}
		if string(code[:8]) != "[SCRIPT]" && string(code[:8]) != "\x01\x0c\x0d\x0a\x0c\x3b\x03\x05" {
			return false
		}
		next = scenario{file: name, code: code, pc: 12}
	}
	pc := 12 + pcBody
	check := *s
	check.scenario = next
	if pcBody < 0 || pc < 12 || pc > len(next.code)-4 || check.advBoundary(pc) != nil {
		return false
	}
	s.scenario = next
	s.pc = pc
	s.line = core.TextState{}
	s.world, s.options = nil, nil
	s.idle = 0
	s.step, s.dirty = core.StepContinue, true
	return true
}

func (s *Session) rpgRPGOpcode54(x, y int) (core.Step, error) {
	r := s.rpgNative
	if r == nil || s.parent != nil {
		return s.step, nil
	}
	if !r.dc2 {
		switch {
		case x == 0 && y == 0:
			// 模式 1：按当前迷宫探索（e4c=-1）；已身处该迷宫则直接显示地图，否则打开对应迷宫。
			s.saveRPGContinuation()
			return s.rpgEnterExplore(false)
		case x == 0 && y == 1:
			// 模式 2：继续探索（e4c=-1），没有强制遇敌；退出探索时恢复续点。
			s.saveRPGContinuation()
			return s.rpgEnterExplore(false)
		case x == 0 && (y == 2 || y == 3):
			// 模式 2 强制遭遇 e4c=Vars[13]：0x59d518 表索引（0..37 为剧情遇敌组）。
			s.saveRPGContinuation()
			return s.beginRPGRowBattle(int(s.vars[13]))
		case x == 1:
			// 城镇/商店模式（0x14/0x15）：保存续点并打开城镇，玩家退出商店/城镇脚本时从续点恢复。
			s.saveRPGContinuation()
			if s.expedition == nil {
				s.initExpedition(false)
			}
			s.sceneMode = 0x14
			if err := s.showTown(); err != nil { return s.fail(err) }
			return s.step, nil
		case x == 2 && y == 0:
			// 模式 0x11：非阻塞 UI 宏切换，脚本继续执行后续指令。
			s.sceneMode = 0x11
			s.dirty = true
			return s.step, nil
		}
		return s.step, nil
	}
	switch {
	case x == 0 && (y == 0 || y == 1):
		// DC2 (0,0) 场景 0x19 新进地下城继续探索；(0,1) 场景 0x1a 继续探索。
		// 214 处 (0,1) 全部紧跟 0x27：脚本在探索器挂起，退出探索后再恢复 0x27 之后的脚本。
		s.saveRPGContinuation()
		return s.rpgEnterExplore(y == 0)
	case x == 0 && (y == 2 || y == 3):
		bossNo := int(s.vars[85])
		if bossNo < 0 || bossNo >= len(dc2BossEncounters) {
			return s.step, nil
		}
		s.saveRPGContinuation()
		return s.beginRPGForceBoss(bossNo)
	case x == 1 && (y == 0 || y == 1 || y == 2):
		s.saveRPGContinuation()
		return s.rpgReturnToMap(y == 1 || y == 2, y == 1)
	case x == 2:
		// (2,0..9) 在原生执行 sub.scr；非剧情入口时返回模式 0xd 地图（0x3f 的跳转目标）。
		if s.file == "sub.scr" {
			s.sequelCommand(y)
			s.dirty = true
			return s.step, nil
		}
		return s.step, nil
	case x == 3 && y == 0:
		s.sceneMode = 0x11
		s.dirty = true
		return s.step, nil
	case x == 99:
		// logo.scr / test.scr：非调试流程不进入测试脚本。
		return s.step, nil
	}
	return s.step, nil
}

// rpgEnterExplore 打开或显示当前迷宫的探索地图；新地图加载后令脚本挂起（StepAwaitChoice），
// 直到玩家退出迷宫（回城/出口）时由 rpgLeaveExplore 消费一次性续点。
func (s *Session) rpgEnterExplore(fresh bool) (core.Step, error) {
	r := s.rpgNative
	e := s.initExpedition(r.dc2)
	if r.dc2 {
		dno := int(s.vars[37])
		if dno < 1 || dno >= len(dc2MapDefs) || dc2MapDefs[dno].file == "" {
			dno = max(1, e.number)
		}
		if s.dungeon != nil && e.number == dno && !fresh {
			s.sceneMode = 0x1a
			if err := s.showDungeon(); err != nil { return s.fail(err) }
			return s.step, nil
		}
		if err := s.openDungeon(dno); err != nil {
			return s.fail(err)
		}
		s.sceneMode = 0x19
		return s.step, nil
	}
	dno := s.firstDungeonNumber()
	if dno < 1 || dno > 34 {
		if s.dungeon != nil && e.number >= 1 && e.number <= 34 {
			dno = e.number
		} else {
			dno = max(1, min(34, e.chapter))
		}
	}
	if s.dungeon != nil && e.number == dno && !fresh {
		s.sceneMode = 2
		if err := s.showDungeon(); err != nil { return s.fail(err) }
			return s.step, nil
	}
	if err := s.openDungeon(dno); err != nil {
		return s.fail(err)
	}
	s.sceneMode = 2
	return s.step, nil
}

// rpgLeaveExplore 在退出探索（回城/离开迷宫/剧情事件请求返回）时消费 0x54 续点。
// 没有待恢复续点时才执行普通的城镇或上层脚本返回。
func (s *Session) rpgLeaveExplore(toTown bool) (core.Step, error) {
	if s.rpgNative == nil {
		return s.step, nil
	}
	if s.resumeRPGContinuation() {
		return s.step, nil
	}
	if s.expedition == nil {
		s.initExpedition(s.rpgNative.dc2)
	}
	if !toTown && s.dungeon != nil {
		s.sceneMode = 0xd
		if err := s.showDungeon(); err != nil { return s.fail(err) }
		return s.step, nil
	}
	if err := s.showTown(); err != nil { return s.fail(err) }
	return s.step, nil
}

func (s *Session) rpgReturnToMap(clearTown bool, townFlag bool) (core.Step, error) {
	s.sceneMode = 0xd
	if s.rpgNative.dc2 {
		s.sceneMode = 0x1c
		if townFlag {
			s.expeditionClearMap = clearTown
		}
	}
	if s.expedition == nil {
		s.initExpedition(s.rpgNative.dc2)
	}
	// 0x54(1,0/1/2) 在原生中切到城镇场景并挂起脚本；玩家离开城镇界面时消费续点。
	if err := s.showTown(); err != nil { return s.fail(err) }
	return s.step, nil
}

// initRPGMapForFile 在剧情脚本尚未创建迷宫上下文时，依据当前脚本或地图变量打开对应迷宫。
func (s *Session) initRPGMapForFile() (core.Step, error) {
	r := s.rpgNative
	e := s.initExpedition(r.dc2)
	if r.dc2 {
		dno := int(s.vars[37])
		if dno <= 0 {
			dno = e.highest
		}
		if dno < 1 || dno >= len(dc2MapDefs) || dc2MapDefs[dno].file == "" {
			dno = 1
		}
		e.highest = max(e.highest, dno)
		err := s.openDungeon(dno)
		return s.step, err
	}
	n := s.firstDungeonNumber()
	if n < 1 || n > 34 {
		n = max(1, min(34, e.chapter))
	}
	if n < 1 {
		n = 1
	}
	e.highest = max(e.highest, n)
	err := s.openDungeon(n)
	return s.step, err
}

// DC1 的变量 10 是章节进度，16 是当前地图。旧存档缺失后者时按章节恢复。
func (s *Session) firstDungeonNumber() int {
	id:=int(s.vars[10])+1
	if n,ok:=s.vars[16];ok && n>=0 && n<34 && (n>=16 || n==s.vars[10]) { id=int(n)+1 }
	if id<1 || id>=len(dc1DungeonDefs) { return 0 }
	return id
}
