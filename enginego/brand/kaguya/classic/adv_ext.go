package classic

import (
	"math/rand/v2"
	"time"

	"kizuna/enginego/core"
)

func advRandN(n int) int {
	if n <= 0 {
		return 0
	}
	return rand.IntN(n)
}

// waitFor 是不带画面转场的纯计时等待。不占用 s.transition，避免 finishEffect
// 误把纯色 stageColor 提交覆盖舞台；State() 用 WaitMs 让宿主到点唤醒 Run。
func (s *Session) waitFor(d, capDur time.Duration) {
	if s.skip || d <= 0 {
		return
	}
	if capDur > 0 && d > capDur {
		d = capDur
	}
	s.waitUntil = time.Now().Add(d)
	s.transition = stageEffect{}
	s.step = core.StepWait
	s.dirty = true
}

// openScriptPanel 由脚本指令打开模态系统窗口（存读档、设置、画廊等）。
// 面板停留在舞台上时 Run 暂停 VM，玩家关回舞台后从当前 PC 继续执行，
// 因此 title.scr 的 0x24/0x2b 分支结束后能自然跳回菜单循环。
func (s *Session) openScriptPanel(page string) {
	s.openPanel(page)
	s.scriptMenu = true
	s.step = core.StepWait
	s.dirty = true
}

func (s *Session) titleChoices(values []int32, labels []string) {
	s.options = s.options[:0]
	s.routes = nil
	s.dest = 0
	for i, v := range values {
		label := ""
		if i < len(labels) {
			label = labels[i]
		}
		s.options = append(s.options, core.Choice{Name: label, Value: v})
	}
	if len(s.options) > 0 {
		s.step = core.StepAwaitChoice
		s.dirty = true
	}
}

func (s *Session) advMenu(op int, fam advKind, x, y int) {
	switch op {
	case 0x25:
		// 原版 WM_CLOSE 在 title.scr 等价于回标题；游戏内打开退出确认框，
		// 由玩家二次确认，绝不直接杀掉 Android 进程。
		if s.file == "title.scr" {
			s.Start(0)
			s.movie = ""
			s.step = core.StepAwaitTitle
			s.dirty = true
		} else {
			s.openScriptPanel("exit")
		}
	case 0x24:
		switch fam {
		case advMamotte, advOchiyuku, advShokoujo, advOnna1, advWFL1:
			s.openScriptPanel("load")
		default:
			if s.parent == nil {
				s.advMap()
			}
		}
	case 0x2b:
		if fam == advShokoujo {
			s.openScriptPanel("gallery")
		} else {
			s.openScriptPanel("settings")
		}
	case 0x32:
		// 只有 shokoujo 的 0x32 是声音画廊菜单；ochiyuku 的 0x32（l=12）是变量写回，不能弹面板。
		if fam == advShokoujo {
			s.openScriptPanel("music")
		}
	case 0x2a:
		if s.file == "title.scr" {
			switch fam {
			case advMamotte, advOchiyuku:
				s.titleChoices([]int32{0, 1, 2, 3}, []string{"はじめから", "セーブ／ロード", "環境設定", "終了する"})
			case advShokoujo:
				// shokoujo 标题脚本按 vars[0] 的 0,1,3,4,5,6 分支（c=2 空缺是原版真实布局）。
				s.titleChoices([]int32{0, 1, 3, 4, 5, 6}, []string{"はじめから", "セーブ／ロード", "終了する", "ギャラリー", "サウンドギャラリー", "オープニング"})
			default:
				// 其余作品原生标题窗口由引擎自绘标题替代，停在这里而不落入 0x27。
				s.step = core.StepAwaitTitle
				s.dirty = true
			}
			return
		}
		if len(s.options) > 0 {
			s.dest = x | y<<8
			s.step = core.StepAwaitChoice
			s.dirty = true
		} else if fam == advOnna1 {
			s.openScriptPanel("menu")
		}
	}
}

// advEventReturn 处理 0x40。多数 ADV 在事件段落末尾用它返回地图/日程选择；
// 回想会话中不弹地图选项，让脚本自然走到 0x27/leave 退出回想。
func (s *Session) advEventReturn(fam advKind) {
	if s.parent != nil {
		return
	}
	if fam == advOnna1 {
		// onnakyou1 的 0x40 常位于条件分支末端，其后紧跟 0x48 解锁与 0x0c 下一场景。
		// 原程序在这里派发模式菜单对象并返回 1 继续执行脚本；因此保持非阻塞，
		// 不弹伪地图、不中断脚本，让 0x48/0x0c 依次完成回想解锁和场景切换。
		s.hEvent = false
		s.dirty = true
		return
	}
	if fam == advGeneric && s.book != nil && s.book.cg == 0x42da48 {
		// 兼容裸 Session 测试：0x40 后紧跟非 0x27 的 0x48 解锁标记时不进地图。
		if s.pc < len(s.code) && s.code[s.pc] != 0x27 {
			return
		}
	}
	s.advMap()
}

// advSelector 实现 0x42/0x43（及 onnakyou1 的 0x44）的外部选择器读写。
// 方向已核对伪 C：onnakyou1 的 0x43 与 WFL1/DVD 的 0x42 是「选择器 → vars」，
// 0x44（仅 onnakyou1）与 0x43（其它作品）是「vars → 选择器」。
func (s *Session) advSelector(op, sel int, d []byte) {
	if len(d) < 2 || sel < 0 || sel >= len(s.selectorBank) {
		return
	}
	if s.book != nil && s.book.cg == 0x46c0a0 {
		if j := cafeGlobalIndex(sel); j >= 0 {
			idx := int(int16(word(d)))
			if op == 0x42 {
				s.vars[idx] = s.book.cafeGlobals[j]
			} else {
				s.cafeSet(j, s.vars[idx])
			}
			return
		}
	}
	if s.book != nil && s.book.cg == 0x46c0a0 && sel == 5 {
		who := int(s.selectorBank[4])
		if who < 0 || who >= 7 {
			return
		}
		sel = 64 + who
	}
	onna := s.advKind() == advOnna1
	if onna && (sel == 0 || sel >= 0x1b) {
		// adv06 selector 仅 1..0x1a 有效，0 与 >=0x1b 在原版是 no-op。
		return
	}
	varIdx := int(int16(word(d[0:2])))
	load := (op == 0x42) || (op == 0x43 && onna)
	useArr := onna && sel == 5
	arrIdx := 0
	if useArr {
		arrIdx = int(s.selectorBank[4]) // selector 4 是 engine+0x4010，兼作 5 号数组下标
	}
	if load {
		v := s.selectorBank[sel]
		if useArr && arrIdx >= 0 && arrIdx < len(s.selArr) {
			v = s.selArr[arrIdx]
		}
		s.vars[varIdx] = v
		return
	}
	v := s.vars[varIdx]
	s.selectorBank[sel] = v
	// 1..6 属于本局。7..26 直接映射 env.ini，回想子会话不得修改周目进度。
	if c := s.book; onna && sel >= 7 && c != nil && c.cg == 0x42da48 && s.parent == nil {
		j := sel - 7
		if c.onnaGlobals[j] != v {
			c.onnaGlobals[j] = v
			c.mark(onnaFlags, j)
		}
	}
	if useArr && arrIdx >= 0 && arrIdx < len(s.selArr) {
		s.selArr[arrIdx] = v
	}
}

func boolInt32(v bool) int32 {
	if v {
		return 1
	}
	return 0
}

// advItemFlag 还原 DVD 的 0x5c 全局物品/路线表与 maho 的 0x5c 事件 flag。
// DVD 跨周目数据属于环境档。剧本通过专用指令复制到本局寄存器。
func (s *Session) advItemFlag(fam advKind, id int) {
	if fam == advDVD {
		c := s.book
		if c == nil {
			return
		}
		if s.parent != nil {
			return
		}
		if s.vars == nil {
			s.vars = make(map[int]int32)
		}
		g := c.dvdGlobals
		switch {
		case id == 0 || id == 2:
			s.vars[2+id/2] = boolInt32(g[0x4b26a8+2*id] != 0)
		case id == 1 || id == 3:
			c.dvdSet(0x4b26a8+2*(id-1), boolInt32(s.vars[2+id/2] == 1))
		case id >= 4 && id <= 15:
			c.dvdSet(0x4b3a24+(id-4)/3*4, int32((id-4)%3+1))
		case id >= 16 && id <= 19:
			c.dvdSet(0x4b3a34+(id-16)*4, 1)
		case id >= 20 && id <= 22:
			c.dvdSet(0x4b3a44, int32(id-19))
		case id >= 23 && id <= 45:
			c.dvdSet(0x4b3a48+(id-23)*4, 1)
		case id >= 46 && id <= 64:
			// 19 个 getter 都写 game+0x1c54。编号选择读取源，不改变返回寄存器。
			s.vars[31] = g[0x4b3a24+(id-46)*4]
		case id >= 65 && id <= 68:
			c.dvdSet(0x4b2714+(id-65)*4, 1)
		case id == 69:
			c.dvdSet(0x4b3a40, 2)
		}
		return
	}
	if s.book != nil && s.book.cg == 0x4a43b8 {
		// 原版 sub_434f20：id0/id1 在全局 dat_4c1140 与 engine+0x1ba8 之间复制；
		// id2 置 dat_4c11a0=1（控制语音设置 0x3f6 ツカサ项显示与启用）；id3..8 写六个结局 DWORD。
		c := s.book
		switch {
		case id == 0:
			s.academyScratch = boolInt32(c.academyGlobal1140 != 0)
		case id == 1:
			c.academyGlobal1140 = boolInt32(s.academyScratch == 1)
		case id == 2:
			if !c.academyMenuEnabled {
				c.academyMenuEnabled = true
				s.dirty = true
			}
		case id >= 3 && id <= 8:
			s.endingFlag(0, []byte{0, 0, 1}, endingKeys[id-3])
		}
	}}

// 0x58 按平面设置明度着色。背景和事件图共用显示面，但存档分别记色。
// 替换资源时 setADVLayer 创建新 layer，自然丢弃上张图的颜色。
func (s *Session) applyADVColor(mode, red int, d []byte) {
	if len(d) < 2 {
		return
	}
	tone := uint32(1<<24) | uint32(byte(red)) | uint32(d[0])<<8 | uint32(d[1])<<16
	switch mode {
	case 0, 1:
		s.layers[0].tone = tone
	case 7:
		s.layers[1].tone = tone
	case 2, 3, 4:
		s.layers[mode].tone = tone
	case 5:
		for i := 2; i <= 4; i++ {
			s.layers[i].tone = tone
		}
	default:
		return
	}
	s.stageChanged, s.dirty = true, true
}
