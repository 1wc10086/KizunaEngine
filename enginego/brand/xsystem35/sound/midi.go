// 本文件是 MIDI 通道状态与播放时钟，对应上游 midi.c（设备包装）、
// midi.portmidi.c（音序器线程与 System3.x 自定义命令）和 music_midi.c
// （musmidi_* 管理逻辑）。
//
// 实现范围：
//   - midiPlayer：在注入时钟上推进事件表，维护当前事件下标、tick、
//     tempo、播放位置和循环次数；
//   - flag/variable 各 128 个，语义与 portmidi 的 `flags.midi_flag` /
//     `flags.midi_variable` 相同（char 数组，赋值/自减按 8 位截断）；
//   - 标签跳转、flag 跳转、变量减一并跳转；
//   - 暂停/恢复。
//
// 不做的部分：真实发 MIDI 消息（Pm_WriteShort）、音符开/关（allnotesoff）。
// 宿主按物化的 .mid 文件播放；本层只负责"脚本可见的状态"。
//
// 与其它文件的边界：midifile.go 解析文件，manager.go 调用本文件的
// midiPlayer 并产生宿主事件。
package sound

// midiPlayer 是一台"虚拟 MIDI 设备"。
//
// 字段对应 midi.portmidi.c 的静态状态：flags 是全局的（跨曲保留，
// reset/stop 不清空），index/ctick/tempo 是播放线程的局部变量。
type midiPlayer struct {
	info *MidiInfo

	index int // 下一个待处理事件
	ctick int // 当前 MIDI tick
	tempo int // 微秒/四分音符

	// lastMS 是 ctick 对应的"音乐时间"（毫秒，不含暂停时长）。
	lastMS int64
	// startMS 是墙上时钟的起播时刻；MidiPlayState.Time 与上游一样
	// 直接返回 now-startMS（上游注释里承认暂停时没有修正，保留该行为）。
	startMS int64

	playing bool
	paused  bool
	pauseAt int64
	// pausedTotal 是累计暂停时长，用于事件推进（音乐时间 = now - pausedTotal）。
	pausedTotal int64

	// playsLeft 是还剩下的播放遍数；-1 表示无限循环。
	playsLeft int

	// flag/variable 对应 char midi_flag[128] / midi_variable[128]。
	flag     [128]int8
	variable [128]int8

	path string
}

// start 对应 midi_start：从头播放，保留 flag/variable。
func (p *midiPlayer) start(info *MidiInfo, loop int, now int64) {
	p.info = info
	p.index = 0
	p.ctick = 0
	p.tempo = 500000
	p.lastMS = now
	p.startMS = now
	p.playing = true
	p.paused = false
	p.pauseAt = 0
	p.pausedTotal = 0
	if loop <= 0 {
		p.playsLeft = -1 // 无限
	} else {
		p.playsLeft = loop
	}
}

// stop 对应 midi_stop：停止播放，但不清空 flag/variable。
func (p *midiPlayer) stop() {
	p.playing = false
	p.paused = false
	p.info = nil
}

// pause 对应 midi_pause。返回是否真的进入了暂停。
func (p *midiPlayer) pause(now int64) bool {
	if !p.playing || p.paused {
		return false
	}
	p.paused = true
	p.pauseAt = now
	return true
}

// unpause 对应 midi_unpause。
func (p *midiPlayer) unpause(now int64) bool {
	if !p.paused {
		return false
	}
	if now > p.pauseAt {
		p.pausedTotal += now - p.pauseAt
	}
	p.paused = false
	return true
}

// elapsed 返回播放位置（毫秒）。上游在暂停时不修正 start_time，这里保留。
func (p *midiPlayer) elapsed(now int64) int {
	if !p.playing {
		return 0
	}
	d := now - p.startMS
	if d < 0 {
		return 0
	}
	return int(d)
}

// ticks2ms 对应 ticks2ms：tick 数按 tempo 换算成毫秒。
func ticks2ms(ticks, division, tempo int) int64 {
	if division <= 0 {
		return 0
	}
	return int64(ticks) * int64(tempo) / int64(division) / 1000
}

// tick 推进音序器。now 是墙上时钟（毫秒）。
//
// 与上游线程的区别：上游在播放循环里阻塞等待，这里由宿主每帧调用，
// 只处理"已经到点"的事件，绝不阻塞。
func (p *midiPlayer) tick(now int64) {
	if !p.playing || p.paused || p.info == nil {
		return
	}
	musicNow := now - p.pausedTotal
	// 防御畸形文件里的"零时间跳转死循环"：上游线程会卡死，这里设预算。
	const budget = 1 << 16
	for steps := 0; steps < budget && p.index < len(p.info.Event); steps++ {
		ev := &p.info.Event[p.index]
		if ev.CTime > p.ctick {
			target := p.lastMS + ticks2ms(ev.CTime-p.ctick, p.info.Division, p.tempo)
			if musicNow < target {
				return
			}
			p.lastMS = target
			p.ctick = ev.CTime
		}
		switch ev.Type {
		case MidiEventNormal:
			p.index++
		case MidiEventTempo:
			if ev.Data > 0 {
				p.tempo = int(ev.Data)
			}
			p.index++
		case MidiEventSys35:
			p.stepSys35(musicNow)
		default:
			p.index++
		}
	}
	if p.index >= len(p.info.Event) {
		p.endPass(musicNow)
	}
}

// stepSys35 执行一条 System3.x 自定义命令。
//
// 事件布局（见 midifile.c）：[命令首条事件][RPN LSB][data MSB][data LSB]
// [RPN 清零][RPN 清零]，因此命令号是 index+1 的 data2，参数是 index+2/3 的 data2。
func (p *midiPlayer) stepSys35(musicNow int64) {
	if p.index+MidiSys35EventSize > len(p.info.Event) {
		p.index++ // 截断的命令：上游会越界读，这里按普通事件跳过
		return
	}
	cmd := pmMessageData2(p.info.Event[p.index+1].Data)
	val1 := pmMessageData2(p.info.Event[p.index+2].Data)
	val2 := pmMessageData2(p.info.Event[p.index+3].Data)
	switch cmd {
	case MidiSys35LabelDefinition:
		p.index += MidiSys35EventSize
	case MidiSys35LabelJump:
		p.jump(p.label(val1), musicNow)
	case MidiSys35FlagSet:
		p.flag[val1&0x7f] = int8(val2)
		p.index += MidiSys35EventSize
	case MidiSys35FlagJump:
		if p.flag[val1&0x7f] == 1 {
			p.jump(p.label(val2), musicNow)
		} else {
			p.index += MidiSys35EventSize
		}
	case MidiSys35VariableSet:
		p.variable[val1&0x7f] = int8(val2)
		p.index += MidiSys35EventSize
	case MidiSys35VariableJump:
		p.variable[val1&0x7f]--
		if p.variable[val1&0x7f] == 0 {
			p.jump(p.label(val2), musicNow)
		} else {
			p.index += MidiSys35EventSize
		}
	default:
		p.index += MidiSys35EventSize
	}
}

// label 返回标签对应的事件下标。未定义（0）与上游一致；越界时回到 0，
// 避免 Go 的切片越界 panic（上游是未定义行为）。
func (p *midiPlayer) label(no int) int {
	if p.info == nil || no < 0 || no >= len(p.info.Sys35Label) {
		return 0
	}
	idx := p.info.Sys35Label[no]
	if idx < 0 || idx >= len(p.info.Event) {
		return 0
	}
	return idx
}

// jump 跳到事件下标 target。
//
// 对应上游 `i = label; ctick = event[i].ctime;`：跳转是瞬时的，之后从目标
// 事件的 tick 继续按 delta 计时。
func (p *midiPlayer) jump(target int, musicNow int64) {
	if p.info == nil || target < 0 || target >= len(p.info.Event) {
		target = 0
	}
	if len(p.info.Event) == 0 {
		return
	}
	p.index = target
	p.ctick = p.info.Event[target].CTime
	p.lastMS = musicNow
}

// endPass 处理一遍播完：无限循环从头再来，有限次数递减。
func (p *midiPlayer) endPass(musicNow int64) {
	if p.playsLeft < 0 {
		p.restart(musicNow)
		return
	}
	p.playsLeft--
	if p.playsLeft <= 0 {
		p.playing = false
		return
	}
	p.restart(musicNow)
}

func (p *midiPlayer) restart(musicNow int64) {
	p.index = 0
	p.ctick = 0
	p.tempo = 500000
	p.lastMS = musicNow
}

// setFlag 对应 portmidi 的 midi_setflag。mode 0 = flag，其它 = variable。
// 越界在 Go 里必须拒绝（上游由调用方 &0x7f 保证）。
func (p *midiPlayer) setFlag(mode, index, val int) bool {
	if index < 0 || index >= 128 {
		return false
	}
	if mode == 0 {
		p.flag[index] = int8(val)
	} else {
		p.variable[index] = int8(val)
	}
	return true
}

// getFlag 对应 portmidi 的 midi_getflag。
func (p *midiPlayer) getFlag(mode, index int) int {
	if index < 0 || index >= 128 {
		return 0
	}
	if mode == 0 {
		return int(p.flag[index])
	}
	return int(p.variable[index])
}
