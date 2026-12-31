package classic

import (
	"bytes"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

func word(b []byte) int { return int(le.Uint16(b)) }
func num(b []byte) int  { return int(int32(le.Uint32(b))) }

// advKind 区分经典解释器的五个长度/语义家族。不能用单一的 layout.size
// 硬套全部作品：0x2cd4 同时属于 maho（WFL1）与 onnakyou_dvd（C 系）。
type advKind uint8

const (
	advGeneric  advKind = iota
	advMamotte          // plain 明文说话人 + 取反正文，layout 0x444
	advOchiyuku         // LIN2 / ADV02，layout 0x474
	advShokoujo         // Adv03，layout 0x488
	advOnna1            // adv06 初回版，layout 0x20b0
	advWFL1             // cosplay / scd1 / scd2 / maho
	advDVD              // onnakyou_dvd，cg 0x49aa80
	advSerina           // 瀬里奈，cg 0x4a9618 / layout 0x2de0
)

func (s *Session) advKind() advKind {
	if s.plain {
		return advMamotte
	}
	if s.book != nil {
		switch s.book.cg {
		case 0x49aa80:
			return advDVD
		case 0x4a9618:
			return advSerina
		case 0x42da48:
			if s.layout.size != 0 {
				return advOnna1
			}
		}
	}
	if s.wflSlots {
		return advSerina
	}
	switch s.layout.size {
	case 0x474:
		return advOchiyuku
	case 0x488:
		return advShokoujo
	case 0x20b0:
		return advOnna1
	case 0x2124, 0x2ca8:
		return advWFL1
	case 0x2cd4:
		return advWFL1
	case 0x2de0:
		return advSerina
	}
	if s.info.Version == "Kaguya WFL1" || s.info.Version == "Kaguya FL03" {
		return advSerina
	}
	return advGeneric
}

// extra 计算定长体 d 之后的变长尾串字节数。负值表示长度字段本身损坏，
// 调用方直接报 bad，避免 pc 回退或越界切片。
func (s *Session) extra(op, l, x, y int, d []byte) int {
	if s.rpgNative != nil {
		// RPG 家族（advRPG）变长尾规则来自 04/14 跳转表处理器核对：
		// 0x5e/0x70 尾长为 x（技能/链接参数串），0x0c 等尾长为 y。
		switch op {
		case 0x5e, 0x70:
			return x
		case 0x6c, 0x6d:
			return y
		case 0x15:
			if l == 8 {
				if len(d) < 4 {
					return -1
				}
				return num(d)
			}
			return y
		case 0x2f:
			if len(d) < 2 {
				return -1
			}
			return word(d)
		case 0x0a, 0x0c, 0x0f, 0x10, 0x12, 0x2c, 0x3d, 0x3e, 0x48, 0x49, 0x4a, 0x50, 0x52, 0x56:
			return y
		case 0x13:
			if y == 0xff {
				return 0
			}
			return y
		}
		return 0
	}
	if s.info.Version == "Kaguya WFL1" || s.info.Version == "Kaguya FL03" {
		switch op {
		case 0x5e, 0x70:
			return x
		case 0x6c, 0x6d:
			return y
		case 0x62:
			// 动画层附带资源名和扩展名，长度均含对齐填充。
			if len(d) != 8 { return -1 }
			return y + int(d[4]) + int(d[5]) + int(d[6]) + int(d[7])
		}
	}
	if op == 0x15 {
		if l == 8 {
			if len(d) < 4 {
				return -1
			}
			return num(d)
		}
		return y
	}
	if op == 0x2f {
		if len(d) < 2 {
			return -1
		}
		return word(d)
	}
	switch s.advKind() {
	case advMamotte:
		switch op {
		case 0x0a, 0x0c, 0x0f, 0x10, 0x12, 0x2c:
			return y
		case 0x13:
			if len(d) < 4 || num(d) < 0 {
				return -1
			}
			return (x | y<<8) + num(d)
		}
		return 0
	case advOchiyuku, advShokoujo, advOnna1:
		switch op {
		case 0x0c, 0x0f, 0x10, 0x12, 0x2c, 0x3e:
			return y
		case 0x49, 0x4a:
			if s.advKind() == advOnna1 {
				return y
			}
		}
		return 0
	case advWFL1:
		switch op {
		case 0x0c, 0x0f, 0x10, 0x12, 0x2c, 0x3d, 0x48, 0x49, 0x50, 0x52:
			return y
		case 0x56:
			if l == 4 {
				return x
			}
			return y
		case 0x13:
			if y == 0xff {
				return 0
			}
			return y
		}
		return 0
	case advDVD, advSerina:
		switch op {
		case 0x0c, 0x0f, 0x10, 0x12, 0x2c, 0x3d, 0x48, 0x49, 0x50, 0x52, 0x56:
			return y
		case 0x13:
			if y == 0xff {
				return 0
			}
			return y
		}
	}
	return 0
}

func (s *Session) adv() error {
	if s.pc < 0 || s.pc+4 > len(s.code) {
		return bad
	}
	if s.vars == nil {
		s.vars = make(map[int]int32)
	}
	b := s.code[s.pc:]
	op, l, x, y := int(b[0]), int(b[1]), int(b[2]), int(b[3])
	if l < 4 || l > len(b) {
		return bad
	}
	d := b[4:l]
	n := s.extra(op, l, x, y, d)
	if n < 0 || n > len(b)-l {
		return bad
	}
	raw := b[l : l+n]
	s.pc += l + n
	fam := s.advKind()
	name := func() string {
		if s.plain {
			return plain(raw)
		}
		return format.GameSysString(raw)
	}
	if s.parent!=nil && s.parent.panel.partsAlbum!=nil && len(s.stack)==0 && (op==0x0c || op==0x40 || op==0x54) {
		s.endReplay()
		return nil
	}
	switch op {
	case 0x5e, 0x70:
		if s.rpgNative != nil {
			// sub.sct 使用 label.scr 中的相对地址。0x71 只弹出这一层，
			// 外层地图保存的 0x54 续点必须留到探索结束。
			if s.rpgNative.dc2 && op==0x70 && len(d)==4 && strings.EqualFold(name(),"sub") {
				return s.wflTransfer(num(d),true)
			}
			break
		}
		if len(d) != 4 { return bad }
		return s.wflTransfer(num(d), op == 0x70)
	case 0x71:
		if s.rpgNative != nil {
			if n:=len(s.stack); s.file=="sub.scr" && n>0 {
				s.scenario=s.stack[n-1]
				s.stack[n-1]=scenario{}
				s.stack=s.stack[:n-1]
				break
			}
			s.leave()
			break
		}
		if s.file == "init.scr" && len(s.stack) == 0 && s.hasParts("ep_bg") {
			return s.episodePage()
		}
		s.leave()
	case 0, 1:
		if len(d) < 4 {
			return bad
		}
		if r := s.rpgNative; r != nil {
			if r.dc2 {
				if len(d) != 8 {
					return bad
				}
				// DC2 op0/op1（PE 0x437c0c/0x437cb4）：x&4 选择系统变量区，否则写局部变量表；
				// op1 为加法。值始终取自指令内 32 位立即数。
				idx := int(word(d[2:4]))
				v := int32(num(d[4:8]))
				if x&4 != 0 {
					if idx >= 0 {
						if op == 1 {
							v += s.vars[65536+idx]
						}
						s.vars[65536+idx] = v
					}
				} else if idx >= 0 {
					if op == 1 {
						v += s.vars[idx]
					}
					s.vars[idx] = v
				}
				break
			}
			key := x | y<<8
			v := int32(num(d))
			if op == 1 {
				v += s.vars[key]
			}
			s.vars[key] = v
			break
		}
		if s.wideVars && len(d) == 8 {
			// wideVars（12/14/15/16/18）：word(d[2:4]) 为下标，num(d[4:8]) 为值；
			// x&4 置位写全局区（下标 -1 忽略），否则写局部变量；op1 为加法。
			idx := int(word(d[2:4]))
			v := int32(num(d[4:8]))
			if x&4 != 0 {
				if idx >= 0 {
					if op == 1 {
						v += s.vars[65536+idx]
					}
					s.vars[65536+idx] = v
				}
			} else if idx >= 0 {
				if op == 1 {
					v += s.vars[idx]
				}
				s.vars[idx] = v
			}
			break
		}
		key := x | y<<8
		v := int32(num(d))
		if op == 1 {
			v += s.vars[key]
		}
		s.vars[key] = v
	case 2:
		if len(d) < 4 {
			return bad
		}
		return s.branch(num(d), 12)
	case 3, 4, 5, 6, 7, 8:
		if len(d) < 12 {
			return bad
		}
		a, c := num(d), num(d[4:])
		if r := s.rpgNative; r != nil {
			lv, rv := 0, 0
			if !r.dc2 {
				// DC1：x&1/x&2 非零为立即数，零为局部变量解引用。
				if x&1 != 0 {
					lv = int(int32(a))
				} else {
					lv = int(s.vars[a])
				}
				if x&2 != 0 {
					rv = int(int32(c))
				} else {
					rv = int(s.vars[c])
				}
			} else {
				// DC2：x&1/x&2 非零为变量解引用（x&4/x&8 选全局表），零为立即数。
				if x&4 != 0 {
					if int32(a) >= 0 {
						lv = int(s.vars[65536+int(a)])
					}
				} else if x&1 != 0 {
					lv = int(s.vars[a])
				} else {
					lv = int(int32(a))
				}
				if x&8 != 0 {
					if int32(c) >= 0 {
						rv = int(s.vars[65536+int(c)])
					}
				} else if x&2 != 0 {
					rv = int(s.vars[c])
				} else {
					rv = int(int32(c))
				}
			}
			if compare(op-2, lv, rv) {
				return s.branch(num(d[8:]), 12)
			}
			break
		}
		if s.wideVars {
			// x&4/x&8 表示左/右为全局变量下标；x&1/x&2 非零表示局部变量解引用，零为立即数。
			lv, rv := 0, 0
			if x&4 != 0 {
				if int(a) >= 0 {
					lv = int(s.vars[65536+a])
				}
			} else if x&1 != 0 {
				lv = int(s.vars[a])
			} else {
				lv = a
			}
			if x&8 != 0 {
				if int(c) >= 0 {
					rv = int(s.vars[65536+c])
				}
			} else if x&2 != 0 {
				rv = int(s.vars[c])
			} else {
				rv = c
			}
			if compare(op-2, lv, rv) {
				return s.branch(num(d[8:]), 12)
			}
			break
		}
		if x&1 == 0 {
			a = int(s.vars[a])
		}
		if x&2 == 0 {
			c = int(s.vars[c])
		}
		if compare(op-2, a, c) {
			return s.branch(num(d[8:]), 12)
		}
	case 9:
		s.resume = s.pc - l - n
		s.options = nil
		s.routes = nil
	case 10:
		label := ""
		if s.rpgNative != nil && len(d) >= 4 {
			// RPG 0x0a 选项文本位于 tblstr.arc 的 num(d) 偏移（原生 0x44e120 直接按字节偏移读取）。
			label = s.textAt(int(int32(num(d))), false)
		} else if s.plain {
			label = plain(raw)
		} else if len(d) >= 4 {
			label = s.textAt(num(d), false)
		}
		if label != "" {
			s.options = append(s.options, core.Choice{Name: label, Value: int32(x)})
		}
	case 11:
		// 结果寄存器在头部 x|y<<8：对四作 0x0b 后紧跟的 op4 变量下标 100% 吻合。
		s.dest = x | y<<8
		if len(s.options) > 0 {
			s.step = core.StepAwaitChoice
			s.dirty = true
		}
	case 12:
		if target := name(); target != "" {
			return s.enter(target, false)
		}
	case 0x0d:
		// 只有 shokoujo 的 MCI 轨道能通过 discTrack 精确切片（脚本轨道号 +1 跳过数据轨）。
		// ochiyuku 是 CD-DA 直轨号（扇区表不同）、mamotte/onna1 的 0x0d 是空桩；
		// 对这些作入队无法解析的 "bgmN" 会覆盖 s.bgm 且不发出停止事件，故直接忽略。
		if fam == advShokoujo && len(d) >= 4 {
			if track := num(d); track > 0 {
				s.queue(0, "bgm"+strconv.Itoa(track+1))
			}
		}
	case 0x0e:
		s.queue(3, "")
	case 0x52:
		// 原版 52 的 0 通道是环境循环音，1 通道是一次性效果。53/00 只停止前者。
		if x == 0 && (s.effectOffsets().loopSE != 0 || s.roomEdition() != "") {
			s.setLoopEffect(name())
		} else {
			s.queue(1, name())
		}
	case 0x53:
		if y == 0 {
			s.setLoopEffect("")
		}
	case 0x0f:
		// A 系 0x0f 是环境循环音（与 52 的 0 通道同类），不是一次性 SE。
		if fam == advMamotte || fam == advOchiyuku || fam == advShokoujo || fam == advOnna1 {
			s.setLoopEffect(name())
		} else {
			s.queue(1, name())
		}
	case 0x12:
		s.queue(1, name())
	case 0x10:
		if track := name(); track != "" {
			s.queue(0, track)
		}
	case 0x50:
		// 50 的第一个固定参数决定是否只播一次（WFL1 的 x=1 .mid / x=2 .bgm）。
		if track := name(); track != "" && track != s.bgm && !(fam == advWFL1 && x == 0) {
			s.queue(0, track)
			if len(d) > 0 && d[0] != 0 {
				s.sounds[len(s.sounds)-1].loop = false
			}
		}
	case 0x11, 0x55:
		s.queue(3, "")
	case 0x2c:
		if clip := name(); clip != "" {
			s.speak("", clip)
		}
	case 0x13:
		s.resume = s.pc - l - n
		if s.rpgNative != nil {
			if len(d) < 8 {
				return bad
			}
			// RPG 0x13：d[0:4] 为说话人 tblstr 偏移（-1 表示无说话人），d[4:8] 为正文索引（tblstr.ari 下标）。
			speaker := ""
			if spk := int(int32(num(d))); spk >= 0 {
				speaker = s.textAt(spk, false)
			}
			voice := ""
			if n > 0 {
				voice = name()
				s.speak(speaker, voice)
			}
			body := s.textAt(int(int32(num(d[4:]))), true)
			if body != "" {
				s.message(speaker, body)
			} else {
				s.step = core.StepContinue
				s.dirty = true
			}
		} else if fam == advMamotte {
			// mamotte：speaker 长度在头部 x|y<<8（明文），正文长度在 d[0:4]（取反）。
			if len(d) < 4 {
				return bad
			}
			spk := x | y<<8
			bodyLen := num(d)
			if spk < 0 || bodyLen < 0 || spk+bodyLen > len(raw) {
				return bad
			}
			bodyBytes := raw[spk : spk+bodyLen]
			if i := bytes.IndexByte(bodyBytes, 0); i >= 0 {
				bodyBytes = bodyBytes[:i]
			}
			body := strings.TrimRight(format.GameSysString(bodyBytes), "\r\n")
			s.message(plain(raw[:spk]), body)
		} else {
			if len(d) < 8 {
				return bad
			}
			speaker := ""
			if num(d) >= 0 {
				speaker = s.textAt(num(d), false)
			}
			voice := ""
			if n > 0 {
				voice = name()
				s.speak(speaker, voice)
			}
			s.message(speaker, s.textAt(num(d[4:]), true))
			if s.step == core.StepAwaitInput {
				s.logLine(d, voice)
			}
		}
	case 0x14:
		// 清消息窗只清文本与当前语音游标，绝不能碰变量或背景层。
		s.line = core.TextState{}
		s.clip = ""
		s.pendingLine = false
		s.dirty = true
	case 0x15:
		// 两款迷宫作品也使用 8 字节指令头。x 区分资源类型，
		// y 才是舞台通道，只有通道 8 存放转场遮罩。
		slot := x
		if l == 8 {
			slot = y
		}
		if slot == 8 {
			s.wipeName = name()
		} else {
			s.setADVLayer(slot, name())
		}
	case 0x16:
		s.beginEffect(x)
	case 0x17:
		s.setADVLayer(x, "")
	case 0x18:
		if len(d) < 4 {
			return bad
		}
		if ticks := num(d); ticks > 0 && fam != advMamotte {
			// mamotte 0x18 创建自动步进对象而非计时器；shokoujo 定时单位为 1000ms。
			if fam == advShokoujo {
				s.waitFor(time.Duration(ticks)*time.Second, 5*time.Second)
			} else {
				s.waitFor(time.Duration(ticks)*100*time.Millisecond, 3*time.Second)
			}
		}
	case 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f, 0x20:
		s.beginEffect(op)
	case 0x21, 0x22:
		// WFL1/A 系是 H/事件对象创建；DVD/Serina 是 2/5 帧全屏幕布对象。
		if s.rpgNative != nil {
			// RPG 中 0x21/0x22 出现在普通剧情过场（如战前对话），不能作为 H 回想场景标记。
			break
		}
		if s.wflBook != nil {
			s.hEvent = true
		} else if fam == advDVD || fam == advSerina {
			s.beginEffect(0x19)
		} else {
			s.hEvent = true
		}
	case 0x23:
		s.modeByte = int8(x)
	case 0x24, 0x2b, 0x32, 0x2a, 0x25:
		s.advMenu(op, fam, x, y)
	case 0x26, 0x29:
		s.hEvent = false
	case 0x2f:
		if slot := x | y<<8; slot >= 0 && slot < len(s.aliases) {
			s.aliases[slot] = name()
			if len(d) >= 4 {
				s.aliasVar[slot] = int16(word(d[2:4]))
			}
		}
	case 0x3d:
		s.voiceAlias = name()
	case 0x3e:
		if n > 0 {
			s.wipeName = name()
		}
	case 0x30:
		if s.book != nil && s.book.cg == 0x46c0a0 {
			s.cafePoints(x, y)
		}
	case 0x41:
		if s.parent == nil && s.book != nil && s.book.cg == 0x46c0a0 && s.book.story != nil && s.book.story.cafe != nil {
			return s.cafeCostumes()
		}
	case 0x3f:
		// 原版是按事件模式字段派发窗口，不是回想结束标记；后续 0x47/0x40/0x27
		// 自会完成解锁与返回，保持顺序执行即可。
		if s.rpgNative != nil {
			// RPG 0x3f：仅当场景状态为 2（或 DC2 为 5）时切回模式 0xd 地图并挂起脚本；
			// 否则原生返回 0 继续顺序执行后续 0x47/0x0c/0x27。
			mode := s.sceneMode
			if mode == 2 || s.rpgNative.dc2 && mode == 5 {
				s.sceneMode = 0xd
				s.hEvent = false
				if _, err := s.rpgLeaveExplore(false); err != nil {
					return err
				}
			}
		}
	case 0x40:
		if s.rpgNative != nil {
			// RPG 0x40 无条件切模式 0xd 并返回 1（阻塞当前脚本）。脚本退出探索时恢复 0x54 续点。
			s.sceneMode = 0xd
			s.hEvent = false
			done:=s.finishedFreeQuest()
			if done { s.rpgContPending=false }
			if chapter:=s.firstTownChapter();chapter>=0 { return s.firstInterlude(chapter) }
			if done { return s.showTown() }
			_, err := s.rpgLeaveExplore(false)
			return err
		}
		if s.wflSpec != nil && s.wflSpec.id == "06" {
			s.sceneMode = 0xd
			s.hEvent = false
			s.dirty = true
			return nil
		}
		// 第十一章中段的连续事件在 005 返回上层。006 和 007 仍是
		// 同一迷宫的独立地点，退出到标题会丢失探索和队伍状态。
		if s.parent == nil && s.dungeon != nil && !s.dungeon.sequel && s.file == "cha11_d11_005.scr" {
			return s.showDungeon()
		}
		if s.parent == nil && s.expedition != nil && !s.expedition.sequel && (strings.Contains(s.file, "int_") || s.file == "cha12_d12_004.scr") {
			e := s.expedition
			e.highest = max(e.highest, min(16, e.chapter+1))
			return s.showTown()
		}
		if s.parent == nil && s.arcs["scr"] != nil && s.arcs["scr"].Has("ev_end.scr") && s.arcs["scr"].Has("asu001.scr") {
			return s.schoolDayMap(-1)
		}
		if s.parent == nil && s.book != nil && s.book.story != nil {
			if s.book.story.cafe != nil {
				return s.cafeMap()
			}
			if s.book.story.dvd != nil {
				return s.dvdMap()
			}
			if s.book.story.first != nil {
				return s.firstRailMap()
			}
			if s.book.story.rail != nil {
				return s.railwayMap()
			}
			if s.book.cg == 0x4a43b8 {
				return s.academyMap()
			}
			if s.book.cg == 0x42da48 {
				// 原版 0x40 检查 engine+0x402c 后切回上层窗口对象：标题附加脚本回标题，
				// 地图事件脚本才回地图。不能仅凭 selArr[5]==2 一律回地图。
				if s.returnTarget == 1 {
					s.returnToTitle()
					return nil
				}
				if s.selArr[5] == 2 {
					return s.teacherMap()
				}
			}
		}
		s.advEventReturn(fam)
	case 0x42, 0x43:
		// adv06 的 0x42 是菜单 case9（脚本中 0 次），0x43 才是 selector load。
		if fam != advOnna1 || op == 0x43 {
			if len(d) < 4 {
				return bad
			}
			s.advSelector(op, x, d)
		}
	case 0x44:
		if fam == advOnna1 {
			if len(d) < 4 {
				return bad
			}
			s.advSelector(op, x, d)
		}
	case 0x45, 0x46:
		// adv06 0x45/0x46 是菜单 case 0xa/0xb（脚本未使用），不是外部地图。
	case 0x47:
		if s.rpgNative != nil {
			// RPG 0x47 仅向场景解锁表记录续点脚本名（原生 0x43cf90），不触发回想解锁。
			if s.parent==nil && s.finishedScenes!=nil { s.finishedScenes[s.file]=true }
			break
		}
		if s.parent==nil && s.finishedScenes!=nil { s.finishedScenes[s.file]=true }
		// 解锁当前脚本对应回想，绝不结束正在播放的回想会话。
		s.unlockReplay(s.file)
	case 0x48:
		if fam == advOnna1 || (fam == advGeneric && s.book != nil && s.book.cg == 0x42da48) {
			// onnakyou1 的 0x48 在原版是状态窗刷新，Kizuna 目录以其作解锁节点。
			s.unlockReplay(s.file)
		} else if n > 0 {
			s.queue(0, name())
		}
	case 0x49:
		if fam == advOnna1 {
			// adv06 sub_419f50 -> sub_411ae0 按名字播放语音/音效片段。
			if n > 0 {
				if clip := name(); clip != "" {
					s.queue(2, clip)
				}
			}
		} else if n > 0 {
			if key := name(); key != "" {
				s.unlockReplay(key)
			}
		}
	case 0x4a:
		if fam == advOnna1 {
			// adv06 sub_4091e0 按串在 dat_42ebd0 回想表中置 +0x1bd 解锁位。
			if key := name(); n > 0 && key != "" {
				s.unlockReplay(key)
			} else {
				s.unlockReplay(s.file)
			}
		} else if len(d) >= 6 {
			rng := num(d)
			dst := int(int16(word(d[4:6])))
			v := 0
			if rng > 0 {
				v = advRandN(rng)
			}
			s.vars[dst] = int32(v)
		}
	case 0x4b:
		if fam == advOnna1 && len(d) >= 6 {
			rng := num(d)
			dst := int(int16(word(d[4:6])))
			v := 0
			if rng > 0 {
				v = advRandN(rng)
			}
			s.vars[dst] = int32(v)
		} else if fam == advWFL1 {
			s.selFields[0] = 1
		}
	case 0x4c, 0x4d:
		// SCD2 子脚本返回优先于作品族判断，避免非 advWFL1 变体把 tcom/nakPlug 弹回标题。
		if s.leaveRailway2Script() {
			return nil
		}
		// WFL1 0x4c/0x4d 与 0x27 共用返回 -1 路线（cosplay 8/6 次）。
		if fam == advWFL1 {
			if op == 0x4c && s.book != nil && s.book.cg == 0x46c0a0 {
				if route := s.cafeRoute(); route != 0 {
					s.cafeSet(route-1, 1)
				}
			}
			s.leave()
		}
	case 0x4e, 0x4f:
		// 咖啡店服装保存在环境档，其余版本沿用各自的对象字段。
		if fam == advWFL1 && len(d) >= 2 {
			dst := int(int16(word(d[0:2])))
			idx := 16 + (x & 0x1f)
			if s.book != nil && s.book.cg == 0x46c0a0 {
				if x < 16 {
					j := cafeFirstCostume + x
					if op == 0x4e {
						s.vars[dst] = s.book.cafeGlobals[j]
					} else {
						s.cafeSet(j, s.vars[dst])
					}
				}
				break
			}
			if op == 0x4e {
				s.vars[dst] = s.selectorBank[idx]
			} else {
				s.selectorBank[idx] = s.vars[dst]
			}
		}
	case 0x6c, 0x6d:
		// 已进入脚本与已完成事件不同。只有脚本显式标记时才解锁下一步。
		if s.rpgNative != nil && s.rpgNative.dc2 {
			s.sequelStoryFlag(op, name())
		} else if !s.wideVars && (s.hasParts("chara_sel_lydia") || s.hasParts("chara_sel_marina")) {
			s.markWFL(op, name())
		}
	case 0x54:
		if s.rpgNative != nil {
			_, err := s.rpgRPGOpcode54(x, y)
			return err
		}
		if s.wflSpec != nil && s.parent == nil {
			switch s.wflSpec.id {
			case "10":
				if x == 99 && y == 0 {
					s.sceneMode = 0x1c
				} else if x == 2 && y == 0 {
					s.sceneMode = 0x15
				} else if x == 0 && y == 0 {
					s.sceneMode = 0xf
				} else if x == 0 && y == 1 {
					s.sceneMode = 0x11
				}
			case "12":
				if x == 99 && y == 0 {
					s.sceneMode = 0x1b
				} else if x == 0 && y == 1 {
					s.sceneMode = 0x11
				} else if x == 0 && y == 0 {
					s.sceneMode = 0xf
				}
			case "15":
				if x == 99 && y == 0 {
					s.sceneMode = 0x1e
				} else if x == 0 && y == 1 {
					s.sceneMode = 0xf
				} else if x == 0 && y == 0 {
					s.sceneMode = 0xd
				}
			case "06":
				if x == 2 && y == 0 {
					s.voiceAlias = s.file
					s.sceneMode = 0x11
				} else if x == 0 && y == 0 {
					s.voiceAlias = s.file
					s.sceneMode = 0xd
				}
			case "02":
				if x == 0 {
					s.voiceAlias = s.file
					s.sceneMode = 0x1b
				}
			}
			if x == 99 || s.wflSpec.id == "02" || s.wflSpec.id == "06" || x == 0 || x == 2 {
				s.hEvent = false
				s.dirty = true
				return nil
			}
		}
		if s.parent == nil && s.arcs["dan"] != nil {
			if x == 0 && y == 0 && s.hasParts("map_dungeon") && strings.HasPrefix(s.file, "cha") {
				return s.chapterDungeon()
			}
			if x == 0 && y == 1 && s.dungeon != nil {
				return s.showDungeon()
			}
			if x == 0 && s.dungeon != nil && (y == 2 || y == 3 && s.dungeon.sequel) {
				return s.beginEncounter(true)
			}
			if x == 1 && y == 1 && s.hasParts("town_dungeon_select_bg") {
				if s.file == "00_01_02.scr" {
					return s.dungeonEntrance()
				}
				if s.expedition != nil && s.dungeon != nil {
					return s.showTown()
				}
			}
		}
		if x == 0 && s.hasParts("chara_sel_lydia") {
			return s.tuneCommand(y)
		}
		if x == 0 && y == 0 && s.hasParts("chara_sel_marina") {
			return s.characterPage()
		}
		if s.book != nil && s.book.story != nil && s.book.story.first != nil {
			return s.beginTrain()
		}
		if s.book != nil && s.book.cg == 0x4a8790 {
			return s.startRailway2(x, y, d, raw)
		}
		if s.book != nil && s.book.special != nil {
			s.railwayEvent()
		} else if s.book != nil && s.book.cg == 0x4a43b8 && fam == advWFL1 {
			// MWA 原版 case 0x54：x==0 时保存脚本名并切回 ADV 根窗口（sub_4278f0 case 0x19）。
			if x == 0 {
				s.voiceAlias = s.file
				s.hEvent = false
				s.sceneMode = 1
				s.dirty = true
			}
		} else {
			s.voiceAlias = s.file
		}
	case 0x56:
		if fam == advDVD || fam == advSerina {
			if len(d) >= 3 {
				s.endingFlag(x, d, name())
			}
		} else if fam == advWFL1 && l == 4 {
			// scd2 的 0x56 l=4：y 为 nakama/item 下标（0..6），x 为尾长，
			// 尾串是 "nakama"/"item" 类别名；写入独立标志槽，不污染脚本 vars。
			if s.book != nil && s.book.cg == 0x4a8790 {
				s.railwayItem(name(), y)
			} else if y >= 0 {
				s.selFields[8+(y&0x1f)] = 1
			}
		} else if l == 8 {
			s.endingFlag(x, d, name())
		}
	case 0x57:
		if len(d) < 4 {
			return bad
		}
		if ticks := num(d); ticks > 0 && !s.skip && !s.auto {
			s.waitFor(time.Duration(ticks)*100*time.Millisecond, 5*time.Second)
		}
	case 0x58:
		s.applyADVColor(x, y, d)
	case 0x59:
		if len(d) >= 6 {
			s.scrollX = int(int16(word(d[0:2])))
			s.scrollY = int(int16(word(d[2:4]))) + int(int16(word(d[4:6])))
		}
		s.dirty = true
	case 0x5a:
		ox := int(int16(uint16(x) | uint16(y)<<8))
		oy := 0
		if len(d) >= 2 {
			oy = int(int16(word(d[0:2])))
		}
		s.scrollX, s.scrollY = ox, oy
		s.dirty = true
	case 0x5b:
		if r := s.rpgNative; r != nil {
			if r.dc2 {
				// PE 0x437c37：0x5b 是变量拷贝；d[0:2] 目标索引，d[2:4] 源索引。
				// x&4 选目标区（1=系统全局区 0x4306d0，0=局部变量表），x&8 选源区（1=系统全局区 0x4306b0，0=局部变量表）；
				// 索引 -1（0xffff）在原生中读 0、写忽略。
				if len(d) < 4 {
					return bad
				}
				dst, src := int(word(d[0:2])), int(word(d[2:4]))
				var val int32
				if x&8 != 0 {
					if src < 0xffff {
						val = s.vars[65536+src]
					}
				} else if src < 0xffff {
					val = s.vars[src]
				}
				if dst < 0xffff {
					if x&4 != 0 {
						s.vars[65536+dst] = val
					} else {
						s.vars[dst] = val
					}
				}
				break
			}
			// DC1 0x452b9d：vars[word(d[0:2])] = vars[word(d[2:4])]
			if len(d) < 4 {
				return bad
			}
			s.vars[word(d[0:2])] = s.vars[word(d[2:4])]
			break
		}
		if len(d) >= 4 {
			s.vars[word(d[0:2])] = s.vars[word(d[2:4])]
		}
	case 0x5c:
		if s.rpgNative != nil {
			break
		}
		s.advItemFlag(fam, x|y<<8)
	case 0x5d:
		s.modeByte = 0
		s.hEvent = false
	case 0x28, 0x31, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c:
		// A 系已核对的非阻塞状态/外观写入：渲染资源 5 槽选择子（0x28，切勿当成图层加载）、
		// 菜单按钮/转场样式、标志位与文本框偏移。
		// 它们的指令长度由 l 精确给出，跳过即可，不改变舞台图层也不暂停脚本。
	case 0x27:
		// 部分后期版本的 init 仅初始化两个变量区，正文入口来自标题命令表。
		// 先跑完初始化，再在同一会话进入对应脚本，不能清掉刚写好的值。
		if s.wideVars && s.file == "init.scr" && len(s.stack) == 0 {
			for _, first := range []string{"01_op01.scr", "st01_01.scr"} {
				if s.arcs["scr"].Has(first) {
					return s.enter(first, false)
				}
			}
		}
		if s.leaveRailway2Script() {
			return nil
		}
		if s.train != nil && s.train.response && len(s.stack) == 0 {
			return s.afterTrainRound()
		}
		s.leave()
	}
	return nil
}

func (s *Session) branch(offset, base int) error {
	if offset < 0 || offset > len(s.code)-base {
		return bad
	}
	s.pc = offset + base
	return nil
}

func compare(kind, a, b int) bool {
	switch kind {
	case 1:
		return a == b
	case 2:
		return a != b
	case 3:
		return a > b
	case 4:
		return a < b
	case 5:
		return a >= b
	case 6:
		return a <= b
	}
	return false
}
