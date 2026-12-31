package classic

import (
	"time"

	"kizuna/enginego/core"
)

// linkSEChannel 把 SCR op9 的组号 v2 映射为独立播放通道（0x3000+组号）。
// 原程序 CmdSound 用通道 v2（停止时停组 v2+3，sub_460fa0），Flutter 按 Channel 定位声道，
// 用独立高位段避免与 BGM(默认槽位)、循环环境音(0x1001)、语音(0x2000)互相误停。
func linkSEChannel(group int) uint32 {
	if group < 0 {
		group = 0
	}
	return 0x3000 + uint32(group)
}

// linkVarAssign 实现 op1（Kyouin sub_460a70）：
// 源值 d[0]&2 时取 vars[num(d[4:])]，目标寄存器为 uint16(d[2:])；
// d[1] 是按位测试的运算掩码（&2 加、&4 减、&8 乘、&0x10 除、&0x20 模、&0x40 与、&0x80 或，其余直接赋值）。
func (s *Session) linkVarAssign(d []byte) bool {
	if len(d) < 8 {
		return false
	}
	if s.vars == nil {
		s.vars = make(map[int]int32)
	}
	dst, v := int(word(d[2:])), int32(num(d[4:]))
	if d[0]&2 != 0 {
		v = s.vars[int(v)]
	}
	mode := d[1]
	switch {
	case mode&2 != 0:
		s.vars[dst] += v
	case mode&4 != 0:
		s.vars[dst] -= v
	case mode&8 != 0:
		s.vars[dst] *= v
	case mode&0x10 != 0:
		if v != 0 {
			s.vars[dst] /= v
		}
	case mode&0x20 != 0:
		if v != 0 {
			s.vars[dst] %= v
		}
	case mode&0x40 != 0:
		s.vars[dst] &= v
	case mode&0x80 != 0:
		s.vars[dst] |= v
	default:
		s.vars[dst] = v
	}
	return true
}

// linkBgm 对应 sub_460db0：int16(d[2:]) == -1 停 BGM，否则播放 F-NAME 表中的 .bgm。
// queue(0,...) 内部已按 s.bgm 去重，因此消息/菜单重复携带当前 BGM 编号不会重开音乐。
func (s *Session) linkBgm(id int) {
	if int16(id) < 0 || id == 0xffff {
		s.queue(3, "")
		return
	}
	s.linkMusic(id)
}

// linkAmbience 对应 sub_460e80：int16(d[4:]) == -1 停环境循环音，否则循环播放对应音效。
// 同名环境音已在播放时不重发停止/启动事件，避免每条对白都把雨声/室内声从头重放。
func (s *Session) linkAmbience(id int) {
	if int16(id) < 0 || id == 0xffff {
		if s.loopEffect != "" {
			s.setLoopEffect("")
		}
		return
	}
	name := at(s.names, id)
	if name != "" && name != s.loopEffect {
		s.setLoopEffect(name)
	}
}

// linkAudioHeader 是 op6/7/8 公共头里的 BGM(d[2:4]) 与环境循环音(d[4:6]) 处理。
func (s *Session) linkAudioHeader(d []byte) {
	if len(d) < 4 {
		return
	}
	s.linkBgm(int(word(d[2:])))
	if len(d) >= 6 {
		s.linkAmbience(int(word(d[4:])))
	}
}

// linkWait 实现 op5 CWait（sub_45f510 设定 mode/val，sub_433840 每帧判定）：
//   - flags&0x40 → mode 0：不递减 val 的点击等待；宿主点击会经 Advance 立即清除 waitUntil，
//     无点击时给有界超时（auto/skip 下更短），保证回归脚本与坏资源都不会死等。
//   - flags&0x80 → mode 2：等待音效通道 val 播完（val=2/3 对应 op9 的组 val-2）；
//     val 是声道号而非毫秒数，时长优先取刚入队 SE 的文件头长度，点击可提前结束。
//   - 默认 → mode 1：val*20ms 倒计时（上限 1.5s），val==0 立即让出。
func (s *Session) linkWait(d []byte) bool {
	if len(d) < 4 {
		return false
	}
	flags, val := d[0], int(word(d[2:]))
	if s.skip {
		return true
	}
	now := time.Now()
	var dur time.Duration
	switch {
	case flags&0x40 != 0:
		dur = 1500 * time.Millisecond
		if s.auto {
			dur = 250 * time.Millisecond
		}
	case flags&0x80 != 0:
		dur = s.linkChannelWaitDuration(val, now)
	default:
		if val == 0 {
			return true
		}
		dur = time.Duration(val) * 20 * time.Millisecond
		if dur > 1500*time.Millisecond {
			dur = 1500 * time.Millisecond
		}
	}
	s.waitUntil = now.Add(dur)
	s.transition = stageEffect{}
	s.step = core.StepWait
	return true
}

func (s *Session) linkChannelWaitDuration(val int, now time.Time) time.Duration {
	const fallback = 2500 * time.Millisecond
	// 原版通道换算：val==0→0、val==1→1、其余→val+1，对应 op9 组号 val-2（组播放在 v2+3）。
	group := val - 2
	for i := len(s.sounds) - 1; i >= 0; i-- {
		p := s.sounds[i]
		if p.kind != 1 {
			continue
		}
		match := (group >= 0 && p.ch == linkSEChannel(group)) || (group < 0 && p.ch == 0)
		if !match {
			continue
		}
		if path := s.audioPath(sound{kind: 1, name: p.name}); path != "" {
			if d := voiceLength(path); d > 0 {
				if d > 15*time.Second {
					d = 15 * time.Second
				}
				return d + 80*time.Millisecond
			}
		}
		// 找到对应通道最近一次的 SE 但读不到时长（尚未解包/静音跳过）：用兜底时长。
		return fallback
	}
	return fallback
}

// linkSound 实现 op9 CmdSound（sub_460fa0）：
// d[2:4] 是 int16 音效名索引（s.names），d[0:2] 是组号 v2；
// id==-1 且 v2==0xffff 为音频复位（停 BGM/环境循环音/语音），否则停止组 v2 对应的 SE 通道。
func (s *Session) linkSound(d []byte) bool {
	if len(d) < 4 {
		return false
	}
	ch, id := word(d[0:]), int(int16(word(d[2:])))
	if id >= 0 {
		if name := at(s.names, id); name != "" {
			prev := len(s.sounds)
			s.queue(1, name)
			if len(s.sounds) > prev {
				s.sounds[len(s.sounds)-1].ch = linkSEChannel(ch)
			}
		}
		return true
	}
	if ch == 0xffff {
		// 用三个既有停止原语替代 stopAll，未在播放的通道不会入队，保持空会话零副作用。
		s.queue(3, "")
		if s.loopEffect != "" {
			s.setLoopEffect("")
		}
		s.queue(4, "")
		return true
	}
	if len(s.sounds) >= 32 {
		s.sounds = s.sounds[1:]
	}
	s.sounds = append(s.sounds, sound{kind: 5, ch: linkSEChannel(ch)})
	return true
}
